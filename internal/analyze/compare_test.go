package analyze

import (
	"fmt"
	"testing"
	"time"

	"github.com/piplon-sh/piplon/internal/probe"
	"github.com/piplon-sh/piplon/internal/store"
)

// hit is a probe whose turns 2 and 3 read the cache, all answering in ttft;
// miss one whose turns read none, answering in 500 ms.
func hit(ttft time.Duration) []probe.Turn {
	return []probe.Turn{turn(ttft, 0), turn(ttft, 1990), turn(ttft, 1990)}
}

func miss() []probe.Turn {
	return []probe.Turn{turn(500*ms, 0), turn(500*ms, 0), turn(500*ms, 0)}
}

// direct is the direct target "d" as the analyzer judged it in the cycle.
func direct(state State, cache, cause string, ttft, usual time.Duration, incident int64) Peer {
	return Peer{Target: "d", Verdict: Verdict{State: state, Cache: cache, Cause: cause}, TTFT: ttft, Usual: usual, Incident: incident}
}

func TestCompare(t *testing.T) {
	learnedSlow := Stats{Probes: 100, TTFT50: 500 * ms, TTFT95: 600 * ms, CacheShare: 0}
	keyCause := cause(Down, badKey)
	tests := []struct {
		name          string
		turns         []probe.Turn
		base          Stats
		learned       bool
		peer          Peer
		state         State
		cause, detail string
	}{
		{
			name:  "direct hit, gateway miss, no history yet: cache_miss at once",
			turns: miss(), peer: direct(OK, "hit", "", 400*ms, 0, 0),
			state:  CacheMiss,
			cause:  "the gateway drops the prompt-cache markers or rewrites the prompt: d read the cache in the same cycle",
			detail: "cache not read, d read it in the same cycle",
		},
		{
			name:  "both miss, on a gateway that usually reads it: the provider",
			turns: miss(), base: Stats{Probes: 100, TTFT50: 500 * ms, TTFT95: 900 * ms, CacheShare: 0.95}, learned: true,
			peer:  direct(OK, "miss", "", 400*ms, 0, 0),
			state: CacheMiss, cause: "the provider did not cache on the direct path either",
			detail: "cache not read, usually read by 95 % of probes",
		},
		{
			name:  "both miss, neither ever cached: nothing to say",
			turns: miss(), peer: direct(OK, "miss", "", 400*ms, 0, 0), state: OK,
		},
		{
			name: "both hit", turns: hit(500 * ms), peer: direct(OK, "hit", "", 400*ms, 0, 0), state: OK,
		},
		{
			name: "only the gateway fails", turns: []probe.Turn{badKey}, peer: direct(OK, "hit", "", 400*ms, 0, 0),
			state: Down, cause: "only the gateway path fails: d answered in the same cycle (" + keyCause + ")",
			detail: "turn 1: " + badKey.Error,
		},
		{
			name: "both fail, the direct target in an incident", turns: []probe.Turn{turn(400*ms, 0), overloaded},
			peer:  direct(Errors, "-", "the provider is overloaded", 400*ms, 0, 12),
			state: Errors, cause: "the provider fails on the direct path too (d, incident #12): the provider is overloaded",
			detail: "turn 2: " + overloaded.Error,
		},
		{
			name: "both fail, no incident yet on the direct target", turns: []probe.Turn{badKey},
			peer:  direct(Down, "-", keyCause, 0, 0, 0),
			state: Down, cause: "the provider fails on the direct path too (d): " + keyCause,
			detail: "turn 1: " + badKey.Error,
		},
		{
			name: "only the gateway is slow", turns: hit(1500 * ms), base: learnedSlow, learned: true,
			peer:  direct(OK, "hit", "", 400*ms, 380*ms, 0),
			state: Slow, cause: "the gateway adds 1100 ms over the direct path, usually 120 ms",
			detail: "TTFT 1500 ms, usually 500 ms",
		},
		{
			name: "only the gateway is slow, the direct target without history", turns: hit(1500 * ms), base: learnedSlow, learned: true,
			peer:  direct(OK, "hit", "", 400*ms, 0, 0),
			state: Slow, cause: "the gateway adds 1100 ms over the direct path",
			detail: "TTFT 1500 ms, usually 500 ms",
		},
		{
			name: "both slow", turns: hit(1500 * ms), base: learnedSlow, learned: true,
			peer:  direct(Slow, "hit", causeSlow, 1400*ms, 380*ms, 0),
			state: Slow, cause: "the provider is slow on the direct path too",
			detail: "TTFT 1500 ms, usually 500 ms",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := Classify(outcome(tt.turns...), tt.base, tt.learned, 2)
			usual := time.Duration(0)
			if tt.learned {
				usual = tt.base.TTFT50
			}
			v = Compare(v, tt.turns, usual, tt.peer)
			if v.State != tt.state || v.Cause != tt.cause || v.Detail != tt.detail {
				t.Errorf("got %s\n  cause  %q\n  detail %q\nwant %s\n  cause  %q\n  detail %q", v.State, v.Cause, v.Detail, tt.state, tt.cause, tt.detail)
			}
		})
	}
}

// pairAt is one cycle n minutes after monday: d then g, g carrying d as its
// peer, as the scheduler reports them.
func pairAt(d, g []probe.Turn, n int) (probe.Outcome, probe.Outcome) {
	do, gO := at(outcome(d...), n), at(outcome(g...), n)
	do.Target, gO.Target = "d", "g"
	peer := do
	gO.Peer = &peer
	return do, gO
}

func TestObserveComparesInTheSameCycle(t *testing.T) {
	a := New(openStore(t), "standard-v2", 2, nil)
	// No history at all: the comparison is enough for cache_miss, and three
	// cycles in a row open the incident with the comparison as its cause.
	var st Status
	for i := range Confirm {
		d, g := pairAt(hit(400*ms), miss(), i)
		if _, err := a.Observe(t.Context(), d); err != nil {
			t.Fatal(err)
		}
		var err error
		if st, err = a.Observe(t.Context(), g); err != nil {
			t.Fatal(err)
		}
	}
	want := "the gateway drops the prompt-cache markers or rewrites the prompt: d read the cache in the same cycle"
	if st.State != CacheMiss || st.Event != Opened || st.Incident.Cause != want {
		t.Fatalf("got %s, event %q, incident cause %q", st.State, st.Event, st.Incident.Cause)
	}
	// A probe of g with no peer is judged on its own, as before.
	alone := at(outcome(miss()...), 10)
	alone.Target = "g"
	if st, _ := a.Observe(t.Context(), alone); st.Last.State != OK {
		t.Errorf("without a peer: got %s, want ok (no baseline, so no learned cache_miss)", st.Last.State)
	}
}

func TestObserveCitesTheDirectIncident(t *testing.T) {
	a := New(openStore(t), "standard-v2", 2, nil)
	var dSt, gSt Status
	for i := range Confirm {
		d, g := pairAt([]probe.Turn{badKey}, []probe.Turn{badKey}, i)
		dSt, _ = a.Observe(t.Context(), d)
		gSt, _ = a.Observe(t.Context(), g)
	}
	if dSt.Incident.ID == 0 || gSt.Incident.ID == 0 || gSt.Incident.ID == dSt.Incident.ID {
		t.Fatalf("want two incidents, got d #%d and g #%d", dSt.Incident.ID, gSt.Incident.ID)
	}
	want := "the provider fails on the direct path too (d, incident #" + fmt.Sprint(dSt.Incident.ID) + "): " + cause(Down, badKey)
	if gSt.Incident.Cause != want {
		t.Errorf("g's incident cause:\n got %q\nwant %q", gSt.Incident.Cause, want)
	}
}

// cycleProbe is one probe of target in cycle as stored samples: three turns
// answering in ttft, turns 2 and 3 reading read tokens, turn 2 failing if
// failed.
func cycleProbe(target, cycle string, ttft time.Duration, read int, failed bool) []store.Sample {
	id := target + "-" + cycle
	out := make([]store.Sample, 3)
	for i := range out {
		out[i] = store.Sample{ProbeID: id, Cycle: cycle, Target: target, Turn: i + 1, TTFT: ttft, ExpectOK: true, Scenario: "standard-v2"}
		if i > 0 {
			out[i].CacheReadTokens = read
		}
	}
	if failed {
		out[1].Error, out[1].ExpectOK, out[1].TTFT = "http 529: overloaded_error: Overloaded", false, 0
		out = out[:2]
	}
	return out
}

func TestSummarizePair(t *testing.T) {
	var d, g []store.Sample
	add := func(cycle string, dTTFT, gTTFT time.Duration, dRead, gRead int, dFail, gFail bool) {
		d = append(d, cycleProbe("d", cycle, dTTFT, dRead, dFail)...)
		g = append(g, cycleProbe("g", cycle, gTTFT, gRead, gFail)...)
	}
	add("c1", 400*ms, 500*ms, 1990, 0, false, false)    // +100 ms, gateway misses the cache
	add("c2", 400*ms, 520*ms, 1990, 0, false, false)    // +120 ms
	add("c3", 400*ms, 700*ms, 1990, 1990, false, false) // +300 ms, both read it
	add("c4", 400*ms, 500*ms, 1990, 0, false, true)     // only the gateway fails
	add("c5", 400*ms, 500*ms, 0, 0, true, false)        // only the direct path fails
	add("c6", 400*ms, 500*ms, 0, 0, true, true)         // both fail: neither side alone
	// A probe of g alone, and one of d in a cycle g did not take part in, count for nothing.
	g = append(g, cycleProbe("g", "", 9000*ms, 0, false)...)
	d = append(d, cycleProbe("d", "c7", 400*ms, 1990, false)...)

	p := SummarizePair(d, g, 2)
	want := PairRecent{Cycles: 6, Compared: 3, Overhead: 120 * ms, GatewayOnly: 1, DirectOnly: 1,
		DirectHits: 4, DirectKnown: 4, GatewayHits: 1, GatewayKnown: 4}
	if p != want {
		t.Errorf("got  %+v\nwant %+v", p, want)
	}
	if empty := SummarizePair(nil, g, 2); empty != (PairRecent{}) {
		t.Errorf("no direct samples: got %+v, want zero", empty)
	}
}
