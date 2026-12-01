package main

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/lipgloss/table"

	"github.com/piplon-sh/piplon/internal/analyze"
	"github.com/piplon-sh/piplon/internal/probe"
	"github.com/piplon-sh/piplon/internal/store"
)

// Display states besides the analyze ones: no probe yet, or probing paused
// by the daily budget, which is not an outage.
const (
	statePending = "…"
	stateBudget  = "budget"
)

// row is one target's line in the live table.
type row struct {
	Target string
	State  string
	Cache  string        // hit, miss or - for the last probe; n/a if it never cached
	Note   string        // why the target is not ok, or the state it may be moving to
	Last   time.Time     // zero before the first tick
	TTFT   time.Duration // p50 over the last hour; 0 when unknown
	ErrPct float64       // share of failed probes over the last hour
	Probes int           // probes over the last hour
	// CompareWith names the direct target this one is compared with, empty
	// for none; Pair is what their shared cycles of the last hour say.
	CompareWith string
	Pair        string
}

// apply sets State, Cache, Note and Last from one outcome and the target's
// status after it. While another state is pending, NOTE says which and how
// many probes in a row have seen it.
func (r *row) apply(o probe.Outcome, st analyze.Status) {
	r.Last = o.Start
	switch o.Skipped {
	case probe.SkipBudget:
		r.State, r.Cache, r.Note = stateBudget, "-", "daily budget reached"
		return
	case probe.SkipOverlap:
		r.Note = "previous probe still running"
		return
	}
	r.State, r.Cache, r.Note = string(st.State), st.Last.Cache, st.Last.Detail
	if st.Pending != "" {
		r.Note = fmt.Sprintf("%s %d/%d", st.Pending, st.Count, analyze.Confirm)
		if st.Last.Detail != "" {
			r.Note += " · " + st.Last.Detail
		}
	}
}

// applyStats sets TTFT, ErrPct and Probes from the last hour of samples,
// summed up as the dashboard does. A miss on a target that read no cache all
// hour shows as n/a: it never cached, it did not stop.
func (r *row) applyStats(samples []store.Sample) {
	sum := analyze.Summarize(samples, 0)
	r.Probes, r.ErrPct, r.TTFT = sum.Probes, sum.ErrPct, sum.TTFT
	if r.Cache == "miss" && !sum.Cached {
		r.Cache = "n/a"
	}
}

var (
	green  = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	yellow = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	red    = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))

	stateStyles = map[string]lipgloss.Style{
		string(analyze.OK):        green,
		string(analyze.CacheMiss): yellow,
		string(analyze.Slow):      yellow,
		string(analyze.Refused):   yellow,
		string(analyze.Errors):    red,
		string(analyze.Down):      red,
		string(analyze.Gone):      red,
		stateBudget:               yellow,
	}
)

// minNote is the narrowest NOTE column worth showing; minCompareNote the
// narrowest when a compared target makes LAST go first, enough for the TTFT a
// gateway adds (+339 ms); gap is the space between two columns.
const (
	minNote        = 20
	minCompareNote = 10
	gap            = 2
)

// render draws the table within width columns, targets sorted by name and
// each gateway under its direct target, marked ↳, its comparison after its
// note. NOTE takes what is left and is truncated to it; below minNote it is
// hidden, then LAST. When a target is compared, NOTE carries the comparison,
// so LAST is hidden first to keep it, down to minCompareNote columns.
func render(rows []row, width int, now time.Time) string {
	sort.Slice(rows, func(i, j int) bool { return rows[i].Target < rows[j].Target })
	names := make([]string, len(rows))
	for i, r := range rows {
		names[i] = r.Target
	}
	order, under := grouped(names, func(i int) string { return rows[i].CompareWith })
	shown := make([]row, len(order))
	for k, i := range order {
		r := rows[i]
		if under[k] {
			r.Target = "↳ " + r.Target
		}
		if r.Pair != "" {
			r.Note = strings.TrimPrefix(r.Note+" · "+r.Pair, " · ")
		}
		shown[k] = r
	}
	rows = shown
	six := renderCols(rows, colsLast, now)
	if lipgloss.Width(six) > width {
		return renderCols(rows, colsBase, now)
	}
	if !slices.ContainsFunc(rows, func(r row) bool { return r.Note != "" }) {
		return six
	}
	if room := width - lipgloss.Width(six) - gap; room >= minNote {
		return renderCols(cutNotes(rows, room), colsAll, now)
	}
	if slices.ContainsFunc(rows, func(r row) bool { return r.CompareWith != "" }) {
		if room := width - lipgloss.Width(renderCols(rows, colsBase, now)) - gap; room >= minCompareNote {
			return renderCols(cutNotes(rows, room), colsNote, now)
		}
	}
	return six
}

// Column sets, as indexes into the table's columns: TARGET, STATE, TTFT p50,
// ERR 1h, CACHE, LAST, NOTE.
var (
	colsBase = []int{0, 1, 2, 3, 4}
	colsLast = []int{0, 1, 2, 3, 4, 5}
	colsNote = []int{0, 1, 2, 3, 4, 6}
	colsAll  = []int{0, 1, 2, 3, 4, 5, 6}
)

// cutNotes is rows with each NOTE truncated to n runes.
func cutNotes(rows []row, n int) []row {
	cut := slices.Clone(rows)
	for i := range cut {
		cut[i].Note = truncate(cut[i].Note, n)
	}
	return cut
}

// grouped orders targets so that each one compared with another (with)
// comes right after that one, in the order given; a target whose direct
// target is not among them keeps its place. under reports, in the new order,
// which ones are placed under their direct target.
func grouped(names []string, with func(i int) string) (order []int, under []bool) {
	present := make(map[string]bool, len(names))
	for _, n := range names {
		present[n] = true
	}
	for i := range names {
		if present[with(i)] {
			continue // placed under its direct target
		}
		order, under = append(order, i), append(under, false)
		for j := range names {
			if with(j) == names[i] {
				order, under = append(order, j), append(under, true)
			}
		}
	}
	return order, under
}

// pairNote is the NOTE a gateway gets from its last hour of cycles shared
// with its direct target: the TTFT it adds, the cycles only one side failed,
// and a cache the direct path read more often.
func pairNote(p analyze.PairRecent) string {
	var parts []string
	if p.Compared > 0 {
		parts = append(parts, fmt.Sprintf("%+d ms", p.Overhead.Milliseconds()))
	}
	if p.GatewayOnly > 0 {
		parts = append(parts, fmt.Sprintf("gateway only: %d of %d", p.GatewayOnly, p.Cycles))
	}
	if p.DirectOnly > 0 {
		parts = append(parts, fmt.Sprintf("direct only: %d of %d", p.DirectOnly, p.Cycles))
	}
	if p.DirectKnown > 0 && p.GatewayKnown > 0 && p.GatewayHits*p.DirectKnown < p.DirectHits*p.GatewayKnown {
		if p.GatewayHits == 0 {
			parts = append(parts, "direct hit")
		} else {
			parts = append(parts, fmt.Sprintf("cache %d/%d, direct %d/%d", p.GatewayHits, p.GatewayKnown, p.DirectHits, p.DirectKnown))
		}
	}
	return strings.Join(parts, " · ")
}

// truncate cuts s to n runes, ending with an ellipsis when it was longer.
func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n && n > 0 {
		return string(r[:n-1]) + "…"
	}
	return s
}

// renderCols draws the columns cols, indexes into the table's columns; STATE
// must be the second.
func renderCols(rows []row, cols []int, now time.Time) string {
	pick := func(all []string) []string {
		out := make([]string, len(cols))
		for i, c := range cols {
			out[i] = all[c]
		}
		return out
	}
	headers := pick([]string{"TARGET", "STATE", "TTFT p50", "ERR 1h", "CACHE", "LAST", "NOTE"})
	cells := make([][]string, len(rows))
	for i, r := range rows {
		cells[i] = pick([]string{r.Target, r.State, ms(r.TTFT), pct(r), r.Cache, ago(r.Last, now), r.Note})
	}
	t := table.New().Headers(headers...).Rows(cells...).
		Border(lipgloss.HiddenBorder()).BorderTop(false).BorderBottom(false).
		BorderLeft(false).BorderRight(false).BorderHeader(false).
		StyleFunc(func(r, c int) lipgloss.Style {
			s := lipgloss.NewStyle().PaddingRight(1)
			if r >= 0 && c == 1 {
				return stateStyles[rows[r].State].PaddingRight(1)
			}
			return s
		})
	lines := strings.Split(t.Render(), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

func ms(d time.Duration) string {
	if d <= 0 {
		return "-"
	}
	return fmt.Sprintf("%d ms", d.Milliseconds())
}

func pct(r row) string {
	if r.Probes == 0 {
		return "-"
	}
	return fmt.Sprintf("%.1f %%", r.ErrPct)
}

func ago(t, now time.Time) string {
	switch d := now.Sub(t); {
	case t.IsZero():
		return "-"
	case d < time.Minute:
		return fmt.Sprintf("%d s ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d m ago", int(d.Minutes()))
	default:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
}
