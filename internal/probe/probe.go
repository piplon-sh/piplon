package probe

import (
	"context"
	"time"

	"github.com/piplon-sh/piplon/internal/config"
	"github.com/piplon-sh/piplon/internal/scenario"
	"github.com/piplon-sh/piplon/internal/store"
)

// Prober runs one scenario against one target. It honors ctx and records
// every failure in the Result instead of returning an error.
type Prober interface {
	Probe(ctx context.Context, s *scenario.Scenario) Result
}

// Result is what one probe measured.
type Result struct {
	Turns []Turn // one per attempted turn; stops at the first failed turn
}

// Turn is the measurement of one conversation turn.
type Turn struct {
	Start            time.Time
	TTFT             time.Duration // 0 when no content delta arrived
	Total            time.Duration
	InputTokens      int // uncached input only
	OutputTokens     int
	CacheReadTokens  int
	CacheWriteTokens int
	// CostUSD is what the provider or gateway said the turn cost, when
	// CostReported; otherwise the turn is priced from its tokens.
	CostUSD       float64
	CostReported  bool
	HTTPStatus    int // 0 when no HTTP response arrived
	ProviderError string
	Error         string
	StreamCut     bool
	ExpectOK      bool
}

// SkipReason says why a tick did not send a probe; empty means it did.
type SkipReason string

// Reasons a tick is skipped.
const (
	SkipOverlap SkipReason = "overlap" // the previous probe of this target was still pending
	SkipBudget  SkipReason = "budget"  // the daily budget cannot cover the estimate
)

// Outcome is what one tick of one target produced.
type Outcome struct {
	Target   string
	ProbeID  string
	Cycle    string // shared by the probes of one cycle of compared targets, empty for a target on its own
	Scenario string
	Start    time.Time // when the tick fired
	Skipped  SkipReason
	Turns    []Turn
	CostUSD  float64
	// Peer is the outcome of the target this one is compared with, sent in
	// the same cycle; nil for a target compared with nothing.
	Peer *Outcome
}

// Samples converts the outcome to store rows, one per turn. A skipped tick
// has none.
func (o Outcome) Samples() []store.Sample {
	if len(o.Turns) == 0 {
		return nil
	}
	out := make([]store.Sample, len(o.Turns))
	for i, t := range o.Turns {
		out[i] = store.Sample{
			ProbeID:          o.ProbeID,
			Cycle:            o.Cycle,
			Time:             t.Start,
			Target:           o.Target,
			Scenario:         o.Scenario,
			Turn:             i + 1,
			TTFT:             t.TTFT,
			Total:            t.Total,
			InputTokens:      t.InputTokens,
			OutputTokens:     t.OutputTokens,
			HTTPStatus:       t.HTTPStatus,
			ProviderError:    t.ProviderError,
			Error:            t.Error,
			StreamCut:        t.StreamCut,
			CacheReadTokens:  t.CacheReadTokens,
			CacheWriteTokens: t.CacheWriteTokens,
			ExpectOK:         t.ExpectOK,
			CostUSD:          t.CostUSD,
			CostReported:     t.CostReported,
		}
	}
	return out
}

// CostReported reports whether every turn's cost was reported by the
// provider or gateway, so the cost is what it billed rather than an
// estimate from tokens. False when there is no turn.
func CostReported(turns []Turn) bool {
	for _, t := range turns {
		if !t.CostReported {
			return false
		}
	}
	return len(turns) > 0
}

const perMillion = 1e6

// cost is what turns actually cost: the cost a turn reported, else its
// tokens at price p.
func cost(p config.Price, turns []Turn) float64 {
	var usd float64
	for _, t := range turns {
		usd += turnCost(p, t.CostReported, t.CostUSD, t.InputTokens, t.OutputTokens, t.CacheReadTokens, t.CacheWriteTokens)
	}
	return usd
}

// SamplesCost is what stored samples cost: the cost a sample reported, else
// its tokens at price p. It seeds the Budget with today's spend after a
// restart, for example.
func SamplesCost(p config.Price, samples []store.Sample) float64 {
	var usd float64
	for _, s := range samples {
		usd += turnCost(p, s.CostReported, s.CostUSD, s.InputTokens, s.OutputTokens, s.CacheReadTokens, s.CacheWriteTokens)
	}
	return usd
}

func turnCost(p config.Price, reported bool, reportedUSD float64, in, out, cacheRead, cacheWrite int) float64 {
	if reported {
		return reportedUSD
	}
	return (float64(in)*p.Input + float64(out)*p.Output +
		float64(cacheRead)*p.CacheRead + float64(cacheWrite)*p.CacheWrite) / perMillion
}

// estimate is the worst-case cost of one probe of s: every turn at full
// measured input size, uncached, with maximum output, maxOut when not 0.
func estimate(p config.Price, s *scenario.Scenario, maxOut int) float64 {
	turns := float64(len(s.Turns))
	in := turns * float64(s.Limits.InputTokens)
	out := turns * float64(maxOutput(maxOut, s))
	return (in*p.Input + out*p.Output) / perMillion
}

// maxOutput is a target's output limit: override when not 0, else the
// scenario's.
func maxOutput(override int, s *scenario.Scenario) int {
	if override > 0 {
		return override
	}
	return s.Limits.MaxOutputTokens
}
