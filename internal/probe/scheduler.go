package probe

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"github.com/piplon-sh/piplon/internal/config"
	"github.com/piplon-sh/piplon/internal/scenario"
)

// Job is one target to probe on its own interval.
type Job struct {
	Target          string
	Interval        time.Duration
	Price           config.Price
	MaxOutputTokens int // the target's output limit when not 0, for the cost estimate
	Prober          Prober
	// CompareWith names the Job this one is probed with in the same cycle,
	// empty for none. Both must have the same Interval.
	CompareWith string
}

// Scheduler probes every Job until its context is cancelled. See the package
// documentation for the exact rules.
type Scheduler struct {
	Scenario    *scenario.Scenario
	Jobs        []Job
	Timeout     time.Duration
	Jitter      time.Duration
	Concurrency int
	Budget      *Budget
	Report      func(Outcome) // called from many goroutines
	// Confirm, when set, is asked after each probe sent whether to probe the
	// target again after confirmAfter instead of waiting for the next tick.
	Confirm func(Outcome) bool
}

// confirmAfter is how soon a probe confirming a failure follows it. A target
// whose interval is shorter keeps its interval.
const confirmAfter = 30 * time.Second

func (s *Scheduler) check() error {
	switch {
	case s.Scenario == nil:
		return fmt.Errorf("%w: no scenario", ErrSetup)
	case len(s.Jobs) == 0:
		return fmt.Errorf("%w: no jobs", ErrSetup)
	case s.Concurrency < 1:
		return fmt.Errorf("%w: concurrency %d", ErrSetup, s.Concurrency)
	case s.Budget == nil:
		return fmt.Errorf("%w: no budget", ErrSetup)
	case s.Report == nil:
		return fmt.Errorf("%w: no report function", ErrSetup)
	}
	for _, j := range s.Jobs {
		if j.Interval <= 0 || j.Prober == nil {
			return fmt.Errorf("%w: job %s needs an interval and a prober", ErrSetup, j.Target)
		}
	}
	_, err := groups(s.Jobs)
	return err
}

// Run blocks until ctx is cancelled and every in-flight probe has returned.
// It returns an error only when the Scheduler is not set up correctly.
func (s *Scheduler) Run(ctx context.Context) error {
	if err := s.check(); err != nil {
		return err
	}
	gs, _ := groups(s.Jobs) // checked above
	slots := make(chan struct{}, s.Concurrency)
	var wg sync.WaitGroup
	for _, g := range gs {
		wg.Go(func() { s.loop(ctx, g, slots, &wg) })
	}
	wg.Wait()
	return nil
}

// loop fires the jobs of g together at start and every Interval after,
// skipping ticks that overlap. When Confirm asks for it about any of them, an
// extra tick fires confirmAfter after the probes, if that comes before the
// next regular one; the regular ticks keep their schedule.
func (s *Scheduler) loop(ctx context.Context, g []Job, slots chan struct{}, wg *sync.WaitGroup) {
	every := g[0].Interval
	regular := time.Now()
	next := regular
	timer := time.NewTimer(0)
	defer timer.Stop()
	done := make(chan []Outcome, 1) // one cycle in flight at most, so never blocks
	pending := false
	for {
		select {
		case <-ctx.Done():
			return
		case outs := <-done:
			pending = false
			if s.Confirm != nil && slices.ContainsFunc(outs, func(o Outcome) bool { return len(o.Turns) > 0 && s.Confirm(o) }) {
				if soon := time.Now().Add(confirmAfter); soon.Before(next) {
					next = soon
					timer.Reset(time.Until(next))
				}
			}
		case <-timer.C:
			tick := time.Now()
			if pending {
				for _, j := range g {
					s.Report(Outcome{Target: j.Target, Scenario: s.Scenario.ID(), Start: tick, Skipped: SkipOverlap})
				}
			} else {
				pending = true
				wg.Go(func() { done <- s.once(ctx, g, tick, slots) })
			}
			if !tick.Before(regular) {
				regular = regular.Add(every)
			}
			next = regular
			timer.Reset(time.Until(next))
		}
	}
}

// once runs one cycle: jitter, budget for every job of g at once, then each
// job in its own slot, all at the same time. It reports the direct job first
// and gives the others its outcome as Peer, and returns what it reported;
// only a probe sent has turns. A probe abandoned at shutdown before it was
// sent is not reported.
func (s *Scheduler) once(ctx context.Context, g []Job, tick time.Time, slots chan struct{}) []Outcome {
	if s.Jitter > 0 && !sleep(ctx, rand.N(s.Jitter)) { //nolint:gosec // spreading load needs no crypto randomness
		return nil
	}
	outs := make([]Outcome, len(g))
	reserved := make([]float64, len(g))
	var total float64
	for i, j := range g {
		outs[i] = Outcome{
			Target:   j.Target,
			ProbeID:  fmt.Sprintf("%s-%d", j.Target, tick.UnixNano()),
			Scenario: s.Scenario.ID(),
			Start:    tick,
		}
		if len(g) > 1 {
			outs[i].Cycle = fmt.Sprintf("%s-%d", g[0].Target, tick.UnixNano())
		}
		reserved[i] = estimate(j.Price, s.Scenario, j.MaxOutputTokens)
		total += reserved[i]
	}
	if !s.Budget.Reserve(total) { // a cycle is probed whole or not at all
		for i := range outs {
			outs[i].ProbeID, outs[i].Cycle, outs[i].Skipped = "", "", SkipBudget
			s.Report(outs[i])
		}
		return outs
	}

	var wg sync.WaitGroup
	for i, j := range g {
		wg.Go(func() { s.probe(ctx, j, &outs[i], reserved[i], slots) })
	}
	wg.Wait()
	sent := outs[:0:0]
	for i, o := range outs {
		if len(o.Turns) == 0 {
			continue
		}
		if i > 0 && len(outs[0].Turns) > 0 {
			peer := outs[0]
			o.Peer = &peer
		}
		s.Report(o)
		sent = append(sent, o)
	}
	return sent
}

// probe waits for a slot and sends one probe for j into o, then replaces
// the reservation with its cost. Abandoned at shutdown before it was sent, o
// keeps no turns and the reservation is released.
func (s *Scheduler) probe(ctx context.Context, j Job, o *Outcome, reserved float64, slots chan struct{}) {
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		s.Budget.Settle(reserved, 0)
		return
	}
	pctx, cancel := context.WithTimeout(ctx, s.Timeout)
	res := j.Prober.Probe(pctx, s.Scenario)
	cancel()
	o.Turns = res.Turns
	if len(o.Turns) == 0 {
		o.Turns = []Turn{{Start: time.Now(), Error: "prober returned no turns"}}
	}
	o.CostUSD = cost(j.Price, o.Turns)
	if missingUsage(o.Turns) {
		o.CostUSD = max(o.CostUSD, reserved) // unknown usage is charged the high estimate
	}
	s.Budget.Settle(reserved, o.CostUSD)
}

// missingUsage reports whether a turn completed without reporting any token,
// as servers that ignore stream_options.include_usage do.
func missingUsage(turns []Turn) bool {
	for _, t := range turns {
		if t.Error == "" && t.InputTokens+t.OutputTokens+t.CacheReadTokens+t.CacheWriteTokens == 0 {
			return true
		}
	}
	return false
}

// sleep waits d or until ctx is done, and reports whether d fully elapsed.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
