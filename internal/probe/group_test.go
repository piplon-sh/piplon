package probe

import (
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/piplon-sh/piplon/internal/config"
)

// pair is a direct target d and a gateway g compared with it, every minute.
// g comes first, as nothing requires a config to list d first.
func pair(d, g Prober) []Job {
	return []Job{
		{Target: "g", CompareWith: "d", Interval: time.Minute, Price: config.DefaultPrice, Prober: g},
		{Target: "d", Interval: time.Minute, Price: config.DefaultPrice, Prober: d},
	}
}

// alone is a target e compared with nothing, every minute.
func alone(e Prober) Job {
	return Job{Target: "e", Interval: time.Minute, Price: config.DefaultPrice, Prober: e}
}

func TestComparedTargetsAreProbedInTheSameCycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &recorder{}
		s := newScheduler(t, r, append(pair(&fakeProber{took: 2 * time.Second}, &fakeProber{took: 5 * time.Second}), alone(&fakeProber{took: time.Second}))...)
		s.Jitter = 5 * time.Second
		runFor(t, s, 3*time.Minute-time.Second)

		var d, g []Outcome
		for _, o := range r.outcomes() {
			switch o.Target {
			case "d":
				d = append(d, o)
			case "g":
				g = append(g, o)
			case "e":
				if o.Cycle != "" || o.Peer != nil {
					t.Errorf("e is compared with nothing: cycle %q, peer %v", o.Cycle, o.Peer)
				}
			}
		}
		if len(d) != 3 || len(g) != 3 {
			t.Fatalf("got %d probes of d and %d of g, want 3 each", len(d), len(g))
		}
		for i := range d {
			if d[i].Cycle == "" || g[i].Cycle != d[i].Cycle || d[i].Cycle != d[i].ProbeID {
				t.Errorf("cycle %d: d %q, g %q, want both d's probe ID %q", i, d[i].Cycle, g[i].Cycle, d[i].ProbeID)
			}
			if !g[i].Start.Equal(d[i].Start) {
				t.Errorf("cycle %d: ticks %v and %v, want one", i, d[i].Start, g[i].Start)
			}
			if a, b := d[i].Turns[0].Start, g[i].Turns[0].Start; !a.Equal(b) {
				t.Errorf("cycle %d: sent at %v and %v, want together after one jitter delay", i, a, b)
			}
			if d[i].Peer != nil {
				t.Errorf("cycle %d: the direct target has a peer", i)
			}
			if g[i].Peer == nil || g[i].Peer.ProbeID != d[i].ProbeID {
				t.Errorf("cycle %d: g's peer is %+v, want d's outcome", i, g[i].Peer)
			}
		}
	})
}

func TestDirectTargetIsReportedBeforeItsGateways(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &recorder{}
		// d answers last, and is still reported first.
		runFor(t, newScheduler(t, r, pair(&fakeProber{took: 9 * time.Second}, &fakeProber{took: time.Second})...), 30*time.Second)
		var order []string
		for _, o := range r.outcomes() {
			order = append(order, o.Target)
		}
		if !slices.Equal(order, []string{"d", "g"}) {
			t.Errorf("reported %v, want d then g", order)
		}
	})
}

func TestBudgetSkipsTheWholeCycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &recorder{}
		d, g := &fakeProber{took: time.Second}, &fakeProber{took: time.Second}
		s := newScheduler(t, r, pair(d, g)...)
		// Room for one estimated probe, not for the two of a cycle.
		s.Budget = NewBudget(1.5 * estimate(config.DefaultPrice, loadScenario(t), 0))
		runFor(t, s, 30*time.Second)
		if d.calls.Load()+g.calls.Load() != 0 || r.count(SkipBudget) != 2 {
			t.Errorf("%d probes sent and %d budget skips, want none sent and both skipped", d.calls.Load()+g.calls.Load(), r.count(SkipBudget))
		}
	})
}

func TestOverlapSkipsTheWholeCycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &recorder{}
		d, g := &fakeProber{took: 25 * time.Second}, &fakeProber{took: time.Second}
		jobs := []Job{
			{Target: "d", Interval: 10 * time.Second, Price: config.DefaultPrice, Prober: d},
			{Target: "g", CompareWith: "d", Interval: 10 * time.Second, Price: config.DefaultPrice, Prober: g},
		}
		s := newScheduler(t, r, jobs...)
		s.Timeout = time.Minute
		runFor(t, s, 29*time.Second) // d runs until 25: the ticks at 10 and 20 overlap
		if g.calls.Load() != 1 || r.count(SkipOverlap) != 4 {
			t.Errorf("g probed %d times, %d overlap skips; want 1 and 4 (2 ticks × 2 targets)", g.calls.Load(), r.count(SkipOverlap))
		}
	})
}

func TestConfirmProbesTheWholeCycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &recorder{}
		d, g := &fakeProber{took: time.Second}, &fakeProber{took: time.Second}
		s := newScheduler(t, r, pair(d, g)...)
		var asked atomic.Int32
		s.Confirm = func(o Outcome) bool { return o.Target == "g" && asked.Add(1) == 1 } // g's first probe failed
		runFor(t, s, 59*time.Second)
		if d.calls.Load() != 2 || g.calls.Load() != 2 {
			t.Errorf("d probed %d times, g %d; want 2 each: the confirmation keeps the pair", d.calls.Load(), g.calls.Load())
		}
	})
}

func TestRunRejectsBadComparisons(t *testing.T) {
	r := &recorder{}
	job := func(name, with string, every time.Duration) Job {
		return Job{Target: name, CompareWith: with, Interval: every, Prober: &fakeProber{}}
	}
	tests := []struct {
		name string
		jobs []Job
	}{
		{"unknown target", []Job{job("g", "d", time.Minute)}},
		{"itself", []Job{job("d", "d", time.Minute)}},
		{"chain", []Job{job("d", "", time.Minute), job("m", "d", time.Minute), job("g", "m", time.Minute)}},
		{"other interval", []Job{job("d", "", time.Minute), job("g", "d", 2*time.Minute)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := newScheduler(t, r, tt.jobs...).Run(t.Context()); !errors.Is(err, ErrSetup) {
				t.Fatalf("got %v, want ErrSetup", err)
			}
		})
	}
}

// A probe that is not sent gives its reservation back: cancelled during the
// jitter delay (before reserving) or while waiting for a slot (after).
func TestUnsentProbeKeepsNoReservation(t *testing.T) {
	t.Run("cancelled during jitter", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := &recorder{}
			p := &fakeProber{took: time.Second}
			s := newScheduler(t, r, pair(p, p)...)
			s.Jitter = time.Minute
			runFor(t, s, 0) // cancelled at once, inside the jitter delay
			if p.calls.Load() != 0 || s.Budget.Spent() != 0 {
				t.Errorf("%d probes sent, %v USD spent; want none and 0", p.calls.Load(), s.Budget.Spent())
			}
		})
	})
	t.Run("cancelled waiting for a slot", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := &recorder{}
			// One slot for a cycle of two sent at once: either may take it,
			// and it runs until cancelled, which reports no tokens with its
			// error, so costs 0. The other waits for the slot until shutdown.
			d, g := &fakeProber{took: time.Hour}, &fakeProber{took: time.Hour}
			s := newScheduler(t, r, pair(d, g)...)
			s.Concurrency, s.Timeout = 1, 2*time.Hour
			runFor(t, s, 10*time.Second)
			if sent := d.calls.Load() + g.calls.Load(); sent != 1 {
				t.Fatalf("%d probes sent, want 1: the other one waits for the slot", sent)
			}
			if got := s.Budget.Spent(); got != 0 {
				t.Errorf("spent %v USD after shutdown, want 0: the waiting probe's reservation of %v must be released",
					got, estimate(config.DefaultPrice, loadScenario(t), 0))
			}
		})
	})
}
