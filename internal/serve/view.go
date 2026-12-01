package serve

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/piplon-sh/piplon/internal/analyze"
	"github.com/piplon-sh/piplon/internal/store"
)

// snapshot is what the dashboard and the API show, read once from the store:
// the dashboard formats it, the API encodes it.
type snapshot struct {
	Now                time.Time
	DailyUSD, SpentUSD float64
	Targets            []targetSnap // in config order
	Since              time.Time    // the incidents are those open at Since or after
	Incidents          []store.Incident
	Pairs              []pairSnap // in config order; none without compare_with
}

// targetSnap is one configured target. It holds only what may be shown:
// never the key nor the URL.
type targetSnap struct {
	Name, Format, Model string
	State               *store.TargetState // nil before its first probe
	Recent              analyze.Recent     // the last hour
}

// view is what the dashboard shows. Every string is final text; the
// templates only lay it out, and html/template escapes it.
type view struct {
	Clock        string // 14:31 UTC
	Updated      string // updated 12 s ago, from the latest probe of any target
	Probed       bool   // some target has been probed; until then the banner waits
	Spent, Daily string // USD today, and budget.daily_usd
	Problems     []problem
	Targets      []targetRow
	Pairs        []pairRow // the Direct vs gateway card, drawn only when not empty
	Incidents    []incidentRow
}

// pairRow is one gateway in the Direct vs gateway card: its last hour of
// cycles shared with its direct target.
type pairRow struct {
	Gateway, Direct, Overhead, GatewayOnly, DirectOnly, Cache string
}

// pairRowOf shows a pair: the gateway's TTFT p50 overhead, the cycles only
// one side failed out of those shared, and the share of cycles each side
// read the cache in, direct first.
func pairRowOf(p pairSnap) pairRow {
	r := p.Recent
	row := pairRow{Gateway: p.Gateway, Direct: p.Direct, Overhead: "-", GatewayOnly: "-", DirectOnly: "-", Cache: "-"}
	if r.Compared > 0 {
		row.Overhead = fmt.Sprintf("%+d ms", r.Overhead.Milliseconds())
	}
	if r.Cycles > 0 {
		row.GatewayOnly = fmt.Sprintf("%d of %d", r.GatewayOnly, r.Cycles)
		row.DirectOnly = fmt.Sprintf("%d of %d", r.DirectOnly, r.Cycles)
	}
	if r.DirectKnown > 0 || r.GatewayKnown > 0 {
		row.Cache = share(r.DirectHits, r.DirectKnown) + " / " + share(r.GatewayHits, r.GatewayKnown)
	}
	return row
}

// share is hits out of known as a whole percentage, - when none is known.
func share(hits, known int) string {
	if known == 0 {
		return "-"
	}
	return fmt.Sprintf("%.0f %%", 100*float64(hits)/float64(known))
}

// problem is one line of the banner: a target not ok.
type problem struct {
	Target, State, Class, Cause, Since string
}

type targetRow struct {
	Name, State, Class, TTFT, Err, Cache, Last string
}

type incidentRow struct {
	ID, When, Target, Cause, Detail, Duration, State, Class string
}

// class is the colour family of a state: ok, warn or bad.
func class(state string) string {
	switch analyze.State(state) {
	case analyze.OK:
		return "ok"
	case analyze.Slow, analyze.CacheMiss, analyze.Refused:
		return "warn"
	default:
		return "bad"
	}
}

// incidentRowOf shows an incident: its state while open, then resolved, or
// closed for an administrative close, which is never shown as resolved. The
// cause is cut before its colon, as in the resolved notifications: the
// advice after it is left to the banner while the incident is open.
func incidentRowOf(inc store.Incident, now time.Time) incidentRow {
	cause, _, _ := strings.Cut(inc.Cause, ": ")
	row := incidentRow{ID: fmt.Sprintf("#%d", inc.ID), When: stamp(inc.Opened), Target: inc.Target, Cause: cause, Detail: inc.Detail}
	switch {
	case inc.Closed.IsZero():
		row.Duration = span(now.Sub(inc.Opened)) + " · ongoing"
		row.State, row.Class = inc.State, class(inc.State)
	case inc.Resolved:
		row.Duration = span(inc.Closed.Round(time.Minute).Sub(inc.Opened.Round(time.Minute)))
		row.State, row.Class = "resolved", "ok"
	default:
		row.Duration = span(inc.Closed.Round(time.Minute).Sub(inc.Opened.Round(time.Minute)))
		row.State, row.Class = "closed", "muted"
	}
	return row
}

// stamp is a time to the minute in UTC: 2026-11-03 09:02 UTC.
func stamp(t time.Time) string { return t.UTC().Round(time.Minute).Format("2006-01-02 15:04 UTC") }

// since is 09:02 UTC today, else the full stamp.
func since(t, now time.Time) string {
	if t.UTC().Round(time.Minute).Format(time.DateOnly) == now.UTC().Format(time.DateOnly) {
		return t.UTC().Round(time.Minute).Format("15:04 UTC")
	}
	return stamp(t)
}

// span is a duration read at a glance: 40 s, 14 min, 2 h 05 min.
func span(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	default:
		return fmt.Sprintf("%d h %02d min", int(d.Hours()), int(d.Minutes())%60)
	}
}

// ago is how long before now t was, as the terminal table shows it.
func ago(t, now time.Time) string {
	switch d := max(now.Sub(t), 0); {
	case d < time.Minute:
		return fmt.Sprintf("%d s ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d m ago", int(d.Minutes()))
	default:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
}

func millis(d time.Duration) string {
	if d <= 0 {
		return "-"
	}
	return fmt.Sprintf("%d ms", d.Milliseconds())
}

func percent(r analyze.Recent) string {
	if r.Probes == 0 {
		return "-"
	}
	return fmt.Sprintf("%.1f %%", r.ErrPct)
}

// viewOf formats a snapshot for the dashboard.
func viewOf(snap snapshot) view {
	now := snap.Now
	v := view{Clock: now.UTC().Format("15:04") + " UTC", Updated: "no probe yet",
		Spent: fmt.Sprintf("%.2f", snap.SpentUSD), Daily: fmt.Sprintf("%.2f", snap.DailyUSD)}
	var latest time.Time
	for _, t := range snap.Targets {
		ts := t.State
		if ts == nil {
			v.Targets = append(v.Targets, targetRow{Name: t.Name, State: "…", Class: "pending",
				TTFT: "-", Err: "-", Cache: "-", Last: "-"})
			continue
		}
		if ts.Last.After(latest) {
			latest = ts.Last
		}
		v.Targets = append(v.Targets, targetRow{Name: t.Name, State: ts.State, Class: class(ts.State),
			TTFT: millis(t.Recent.TTFT), Err: percent(t.Recent), Cache: t.Recent.Cache, Last: ago(ts.Last, now)})
		if ts.State != string(analyze.OK) {
			v.Problems = append(v.Problems, problem{Target: t.Name, State: ts.State, Class: class(ts.State),
				Cause: ts.Cause, Since: "since " + since(ts.Since, now)})
		}
	}
	if v.Probed = !latest.IsZero(); v.Probed {
		v.Updated = "updated " + ago(latest, now)
	}
	slices.SortStableFunc(v.Problems, func(a, b problem) int {
		return slices.Index(analyze.States, analyze.State(b.State)) - slices.Index(analyze.States, analyze.State(a.State))
	})
	for _, p := range snap.Pairs {
		v.Pairs = append(v.Pairs, pairRowOf(p))
	}
	for _, inc := range snap.Incidents {
		v.Incidents = append(v.Incidents, incidentRowOf(inc, now))
	}
	return v
}
