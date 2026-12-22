package analyze

import (
	"fmt"
	"slices"
	"time"

	"github.com/piplon-sh/piplon/internal/probe"
	"github.com/piplon-sh/piplon/internal/store"
)

// Peer is the direct target probed in the same cycle as a target compared
// with it (compare_with), as the analyzer judged it.
type Peer struct {
	Target   string
	Verdict  Verdict
	TTFT     time.Duration // its probe TTFT in the cycle
	Usual    time.Duration // its usual TTFT p50 at this time, 0 without a baseline
	Incident int64         // its open incident, 0 when none
}

// Probable causes the comparison gives.
const (
	causeCacheDropped  = "the gateway drops the prompt-cache markers or rewrites the prompt: %s read the cache in the same cycle"
	causeNoCacheEither = "the provider did not cache on the direct path either"
	causeSlowEither    = "the provider is slow on the direct path too"
)

// Compare refines v, the verdict of a gateway's probe made of turns, with
// the direct target probed in the same cycle. usual is the gateway's own
// usual TTFT p50, 0 without a baseline. The state stays the gateway's, what
// its users get, with one exception: a cache the direct path read and the
// gateway did not is cache_miss at once, without a baseline, since the
// cycle itself is the reference. Otherwise only the cause changes, to say
// which hop is at fault:
//
//   - the gateway fails hard: alone, or with the direct path, whose cause and
//     open incident it cites;
//   - the gateway is slow: by how much over the direct path, or the direct
//     path is slow too;
//   - the gateway misses a cache the direct path missed too: the provider.
func Compare(v Verdict, turns []probe.Turn, usual time.Duration, p Peer) Verdict {
	d := p.Verdict
	switch {
	case v.State.Hard() && d.State.Hard():
		ref := p.Target
		if p.Incident != 0 {
			ref += fmt.Sprintf(", incident #%d", p.Incident)
		}
		v.Cause = fmt.Sprintf("the provider fails on the direct path too (%s): %s", ref, d.Cause)
		v.Covered = p.Incident
	case v.State.Hard():
		v.Cause = fmt.Sprintf("only the gateway path fails: %s answered in the same cycle (%s)", p.Target, v.Cause)
	case v.State == Slow && d.State == Slow:
		v.Cause = causeSlowEither
	case v.State == Slow && !d.State.Hard():
		if over := TTFT(turns) - p.TTFT; over > 0 {
			v.Cause = fmt.Sprintf("the gateway adds %d ms over the direct path", over.Milliseconds())
			if usual > 0 && p.Usual > 0 {
				v.Cause += fmt.Sprintf(", usually %d ms", (usual - p.Usual).Milliseconds())
			}
		}
	case v.State == Slow:
	case v.Cache == "miss" && d.Cache == "hit":
		v.State, v.Cause = CacheMiss, fmt.Sprintf(causeCacheDropped, p.Target)
		v.Detail = fmt.Sprintf("cache not read, %s read it in the same cycle", p.Target)
	case v.State == CacheMiss && d.Cache == "miss":
		v.Cause = causeNoCacheEither
	}
	return v
}

// PairRecent sums up the cycles a gateway and its direct target shared over
// a short window, the last hour for the live table and the dashboard.
type PairRecent struct {
	Cycles   int           // cycles both were probed in
	Compared int           // cycles both answered in full, behind Overhead
	Overhead time.Duration // median of the gateway's probe TTFT minus the direct one's; 0 when none compared
	// Cycles where only one side failed; a cycle both failed in counts for
	// neither.
	GatewayOnly, DirectOnly int
	// Cycles whose cache was known on that side (a turn from the scenario's
	// first cache turn completed), and those that read it.
	DirectHits, DirectKnown, GatewayHits, GatewayKnown int
}

// SummarizePair sums up the samples of a direct target and of a gateway
// compared with it, cycle by cycle; samples outside a cycle the other side
// shares are left out. cacheFrom is the scenario's first turn expected to
// read the cache.
func SummarizePair(direct, gateway []store.Sample, cacheFrom int) PairRecent {
	d, g := byCycle(direct), byCycle(gateway)
	var p PairRecent
	var over []time.Duration
	for cycle, dt := range d {
		gt, ok := g[cycle]
		if !ok {
			continue
		}
		p.Cycles++
		switch dOK, gOK := answered(dt), answered(gt); {
		case dOK && gOK:
			p.Compared++
			over = append(over, TTFT(gt)-TTFT(dt))
		case dOK:
			p.GatewayOnly += boolInt(failed(gt))
		case gOK:
			p.DirectOnly += boolInt(failed(dt))
		}
		count(cacheState(dt, cacheFrom), &p.DirectHits, &p.DirectKnown)
		count(cacheState(gt, cacheFrom), &p.GatewayHits, &p.GatewayKnown)
	}
	if len(over) > 0 {
		slices.Sort(over)
		p.Overhead = over[(len(over)-1)/2]
	}
	return p
}

// byCycle groups samples into probe turns by cycle.
func byCycle(samples []store.Sample) map[string][]probe.Turn {
	out := map[string][]probe.Turn{}
	for _, s := range samples {
		if s.Cycle != "" {
			out[s.Cycle] = append(out[s.Cycle], probe.Turn{TTFT: s.TTFT, Error: s.Error, ExpectOK: s.ExpectOK,
				CacheReadTokens: s.CacheReadTokens})
		}
	}
	return out
}

// answered reports whether every turn completed and met its expectation.
func answered(turns []probe.Turn) bool {
	for i, t := range turns {
		if s, _ := failure(i, t); s != OK {
			return false
		}
	}
	return true
}

// failed reports whether a turn failed as Summarize counts it: a refusal is
// a state of its own, not an error.
func failed(turns []probe.Turn) bool {
	for _, t := range turns {
		if (t.Error != "" && !t.Refused()) || (t.Error == "" && !t.ExpectOK) {
			return true
		}
	}
	return false
}

func count(cache string, hits, known *int) {
	if cache != "-" {
		*known++
		*hits += boolInt(cache == "hit")
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
