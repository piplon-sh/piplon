package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/piplon-sh/piplon/internal/analyze"
	"github.com/piplon-sh/piplon/internal/config"
	"github.com/piplon-sh/piplon/internal/probe"
	"github.com/piplon-sh/piplon/internal/store"
)

func TestApply(t *testing.T) {
	start := time.Date(2026, 10, 28, 9, 0, 0, 0, time.UTC)
	down := analyze.Verdict{State: analyze.Down, Cache: "-", Detail: "turn 1: http 401: authentication_error: invalid x-api-key"}
	tests := []struct {
		name               string
		o                  probe.Outcome
		st                 analyze.Status
		state, cache, note string
	}{
		{"ok", probe.Outcome{}, analyze.Status{State: analyze.OK, Last: analyze.Verdict{State: analyze.OK, Cache: "hit"}}, "ok", "hit", ""},
		{"confirmed", probe.Outcome{}, analyze.Status{State: analyze.Down, Last: down}, "down", "-", down.Detail},
		{"pending", probe.Outcome{}, analyze.Status{State: analyze.OK, Pending: analyze.Down, Count: 1, Last: down}, "ok", "-", "down 1/3 · " + down.Detail},
		{"closing", probe.Outcome{}, analyze.Status{State: analyze.Down, Pending: analyze.OK, Count: 2, Last: analyze.Verdict{State: analyze.OK, Cache: "hit"}}, "down", "hit", "ok 2/3"},
		{"budget", probe.Outcome{Skipped: probe.SkipBudget}, analyze.Status{State: analyze.Errors}, "budget", "-", "daily budget reached"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.o.Start = start
			r := row{State: statePending, Cache: "-"}
			r.apply(tt.o, tt.st)
			if r.State != tt.state || r.Cache != tt.cache || r.Note != tt.note || !r.Last.Equal(start) {
				t.Errorf("got state=%q cache=%q note=%q last=%v, want %q %q %q", r.State, r.Cache, r.Note, r.Last, tt.state, tt.cache, tt.note)
			}
		})
	}
}

func TestOverlapKeepsTheLastState(t *testing.T) {
	r := row{State: "errors", Cache: "miss"}
	r.apply(probe.Outcome{Skipped: probe.SkipOverlap}, analyze.Status{State: analyze.Errors})
	if r.State != "errors" || r.Cache != "miss" || r.Note != "previous probe still running" {
		t.Errorf("got %+v", r)
	}
}

func TestApplyStats(t *testing.T) {
	ms := time.Millisecond
	var r row
	r.applyStats([]store.Sample{
		{ProbeID: "a", TTFT: 965 * ms, ExpectOK: true}, {ProbeID: "a", TTFT: 1100 * ms, ExpectOK: true},
		{ProbeID: "b", TTFT: 2088 * ms, ExpectOK: true}, {ProbeID: "b", Error: "overloaded_error: Overloaded"},
		{ProbeID: "c", Error: "refused: bio"},
		{ProbeID: "d", TTFT: 1300 * ms}, // wrong answer
	})
	if r.Probes != 4 || r.ErrPct != 50 {
		t.Errorf("got %d probes and %.1f %% errors, want 4 and 50 (the refusal is not an error)", r.Probes, r.ErrPct)
	}
	if r.TTFT != 1300*ms {
		t.Errorf("TTFT p50: got %v, want 1.3s", r.TTFT)
	}
}

func TestCacheNeverReadIsNotAMiss(t *testing.T) {
	r := row{Cache: "miss"}
	r.applyStats([]store.Sample{{ProbeID: "a", ExpectOK: true}, {ProbeID: "a", ExpectOK: true}})
	if r.Cache != "n/a" {
		t.Errorf("never cached: got %q, want n/a", r.Cache)
	}
	r = row{Cache: "miss"}
	r.applyStats([]store.Sample{{ProbeID: "a", CacheReadTokens: 2000, ExpectOK: true}, {ProbeID: "b", ExpectOK: true}})
	if r.Cache != "miss" {
		t.Errorf("stopped caching: got %q, want miss", r.Cache)
	}
}

func TestRenderFitsTheWidth(t *testing.T) {
	now := time.Date(2026, 10, 28, 9, 0, 0, 0, time.UTC)
	rows := []row{
		{Target: "anthropic-via-gateway", State: "errors", Cache: "-", Last: now.Add(-41 * time.Second), TTFT: 2088 * time.Millisecond, ErrPct: 8.3, Probes: 12,
			Note: "turn 1: overloaded_error: Overloaded, the server is temporarily unable to handle the request"},
		{Target: "anthropic-direct", State: "ok", Cache: "hit", Last: now.Add(-3 * time.Second), TTFT: 1240 * time.Millisecond, Probes: 12},
	}
	for _, tt := range []struct {
		width      int
		note, last bool
	}{{140, true, true}, {100, true, true}, {80, false, true}, {60, false, false}} {
		out := render(rows, tt.width, now)
		for _, l := range strings.Split(out, "\n") {
			if w := lipgloss.Width(l); w > tt.width {
				t.Errorf("width %d: line is %d wide: %q", tt.width, w, l)
			}
		}
		head := strings.SplitN(out, "\n", 2)[0]
		if strings.Contains(head, "NOTE") != tt.note || strings.Contains(head, "LAST") != tt.last {
			t.Errorf("width %d: header %q, want NOTE=%v LAST=%v", tt.width, head, tt.note, tt.last)
		}
	}
	if out := render(rows, 100, now); !strings.Contains(out, "…") || !strings.HasPrefix(strings.Split(out, "\n")[1], "anthropic-direct") {
		t.Errorf("want the long note cut with an ellipsis and rows sorted by target:\n%s", out)
	}
}

func TestShort(t *testing.T) {
	for d, want := range map[time.Duration]string{10 * time.Second: "10s", time.Minute: "1m", 90 * time.Second: "1m30s", time.Hour: "1h", 5 * time.Minute: "5m"} {
		if got := short(d); got != want {
			t.Errorf("%v: got %q, want %q", d, got, want)
		}
	}
}

func TestLiveTableRedrawsInPlace(t *testing.T) {
	var out syncBuffer
	l := &liveTable{w: &out, width: func() int { return 80 }}
	l.start(func() string { return "piplon dev · standard-v2 · 1 targets" }, []config.Target{{Name: "fake"}}, 2, nil)
	now := time.Now()
	l.draw(now)
	if got := out.String(); !strings.Contains(got, "fake") || !strings.Contains(got, statePending) || strings.Contains(got, "\x1b[") {
		t.Fatalf("first frame:\n%q", got)
	}
	l.logger().Error("store insert failed", "err", "disk full")
	l.draw(now)
	got := out.String()
	if !strings.Contains(got, "\x1b[4F\x1b[J") {
		t.Errorf("second frame does not move back over the 4 lines of the first:\n%q", got)
	}
	if !strings.Contains(got, "! ") || !strings.Contains(got, "disk full") {
		t.Errorf("the error is not shown under the table:\n%q", got)
	}
	l.logger().Warn("probe failed")
	if strings.Contains(l.lastErr, "probe failed") {
		t.Error("warnings belong in the table, not on the error line")
	}
}

// tableNow is the instant the table goldens are drawn at.
var tableNow = time.Date(2026, 10, 28, 9, 0, 0, 0, time.UTC)

// plainRows are targets compared with nothing.
func plainRows() []row {
	return []row{
		{Target: "openai-direct", State: "down", Cache: "-", Last: tableNow.Add(-41 * time.Second), Probes: 12, ErrPct: 100,
			Note: "turn 1: http 401: authentication_error: invalid x-api-key"},
		{Target: "anthropic-direct", State: "ok", Cache: "hit", Last: tableNow.Add(-3 * time.Second), TTFT: 412 * time.Millisecond, Probes: 12},
		{Target: "bedrock-eu-west-1", State: "ok", Cache: "hit", Last: tableNow.Add(-2 * time.Minute), TTFT: 690 * time.Millisecond, Probes: 4},
	}
}

// checkTableGolden compares a rendered table with testdata/<file>, every
// line within width.
func checkTableGolden(t *testing.T, file, got string, width int) {
	t.Helper()
	for _, l := range strings.Split(got, "\n") {
		if w := lipgloss.Width(l); w > width {
			t.Errorf("%s: line is %d wide, over %d: %q", file, w, width, l)
		}
	}
	path := filepath.Join("testdata", file)
	if *update {
		if err := os.WriteFile(path, []byte(got+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path) //nolint:gosec // a fixed test file
	if err != nil {
		t.Fatalf("%v (run go test -update once to create it)", err)
	}
	if got+"\n" != string(want) {
		t.Errorf("%s differs:\n%s", file, got)
	}
}

// Targets compared with nothing draw as they always have.
func TestTablePlainGolden(t *testing.T) {
	for _, width := range []int{100, 80} {
		checkTableGolden(t, fmt.Sprintf("table_plain_%d.golden.txt", width), render(plainRows(), width, tableNow), width)
	}
}

// Gateways sit under their direct target, marked ↳, with what the last hour
// of shared cycles says in NOTE; the other rows keep their order.
// compareRows are plainRows with two gateways compared with
// anthropic-direct.
func compareRows() []row {
	return append(plainRows(),
		row{Target: "anthropic-via-gateway", CompareWith: "anthropic-direct", State: "cache_miss", Cache: "miss",
			Last: tableNow.Add(-3 * time.Second), TTFT: 751 * time.Millisecond, Probes: 12, Pair: "+339 ms · direct hit"},
		row{Target: "anthropic-openrouter", CompareWith: "anthropic-direct", State: "ok", Cache: "hit",
			Last: tableNow.Add(-3 * time.Second), TTFT: 530 * time.Millisecond, Probes: 12, ErrPct: 25, Pair: "+118 ms · gateway only: 3 of 12"},
	)
}

func TestTableCompareGolden(t *testing.T) {
	rows := compareRows()
	for _, width := range []int{100, 80} {
		out := render(rows, width, tableNow)
		checkTableGolden(t, fmt.Sprintf("table_compare_%d.golden.txt", width), out, width)
		// With a compared target, LAST goes before NOTE, which carries the
		// comparison: at 80 columns NOTE stays.
		head := strings.SplitN(out, "\n", 2)[0]
		if !strings.Contains(head, "NOTE") || strings.Contains(head, "LAST") != (width == 100) {
			t.Errorf("width %d: header %q", width, head)
		}
		var order []string
		for _, l := range strings.Split(out, "\n")[1:] {
			order = append(order, strings.Join(strings.Fields(l)[:2], " "))
		}
		want := []string{"anthropic-direct ok", "↳ anthropic-openrouter", "↳ anthropic-via-gateway", "bedrock-eu-west-1 ok", "openai-direct down"}
		if !slices.Equal(order, want) {
			t.Errorf("width %d: rows %q, want %q", width, order, want)
		}
	}
}

// A gateway whose direct target is not in the table stays in its place,
// without the mark.
func TestTableGatewayWithoutItsDirectTarget(t *testing.T) {
	rows := []row{{Target: "gw", CompareWith: "gone", State: "ok", Cache: "-", Pair: "+5 ms"}, {Target: "a", State: "ok", Cache: "-"}}
	if out := render(rows, 100, tableNow); strings.Contains(out, "↳") || !strings.Contains(out, "+5 ms") {
		t.Errorf("got\n%s", out)
	}
}

func TestPairNote(t *testing.T) {
	for _, tt := range []struct {
		p    analyze.PairRecent
		want string
	}{
		{analyze.PairRecent{}, ""},
		{analyze.PairRecent{Cycles: 12, Compared: 12, Overhead: 339 * time.Millisecond, DirectHits: 12, DirectKnown: 12, GatewayKnown: 12},
			"+339 ms · direct hit"},
		{analyze.PairRecent{Cycles: 12, Compared: 9, Overhead: -12 * time.Millisecond, GatewayOnly: 3, DirectHits: 9, DirectKnown: 9,
			GatewayHits: 9, GatewayKnown: 9}, "-12 ms · gateway only: 3 of 12"},
		{analyze.PairRecent{Cycles: 12, DirectOnly: 12}, "direct only: 12 of 12"},
		{analyze.PairRecent{Cycles: 12, Compared: 12, Overhead: 40 * time.Millisecond, DirectHits: 12, DirectKnown: 12,
			GatewayHits: 4, GatewayKnown: 12}, "+40 ms · cache 4/12, direct 12/12"},
	} {
		if got := pairNote(tt.p); got != tt.want {
			t.Errorf("%+v: got %q, want %q", tt.p, got, tt.want)
		}
	}
}

// The live table works the note out from the store, for a gateway on its
// own probe and for every gateway of a direct target on the direct one's.
func TestLiveTablePairNotes(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "piplon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	now := time.Now()
	var samples []store.Sample
	for i := range 4 {
		cycle := fmt.Sprintf("d-%d", i)
		at := now.Add(-time.Duration(4-i) * time.Minute)
		for turn := 1; turn <= 3; turn++ {
			read := 0
			if turn > 1 {
				read = 1990
			}
			samples = append(samples,
				store.Sample{ProbeID: cycle, Cycle: cycle, Time: at, Target: "d", Scenario: "standard-v2", Turn: turn,
					TTFT: 400 * time.Millisecond, Total: time.Second, CacheReadTokens: read, ExpectOK: true},
				store.Sample{ProbeID: "g" + cycle, Cycle: cycle, Time: at, Target: "g", Scenario: "standard-v2", Turn: turn,
					TTFT: 650 * time.Millisecond, Total: time.Second, ExpectOK: true})
		}
	}
	if err := db.Insert(t.Context(), samples...); err != nil {
		t.Fatal(err)
	}
	l := &liveTable{w: io.Discard, width: func() int { return 120 }}
	l.start(func() string { return "" }, []config.Target{{Name: "d"}, {Name: "g", CompareWith: "d"}}, 2, db)
	l.update(t.Context(), probe.Outcome{Target: "d", Start: now}, analyze.Status{State: analyze.OK, Last: analyze.Verdict{State: analyze.OK, Cache: "hit"}})
	if got := l.rows["g"].Pair; got != "+250 ms · direct hit" {
		t.Errorf("after the direct target's probe: g's note %q, want %q", got, "+250 ms · direct hit")
	}
	if got := l.rows["d"].Pair; got != "" {
		t.Errorf("the direct target has no note of its own, got %q", got)
	}
}

// Narrower, a table with a compared target keeps NOTE while it has
// minCompareNote columns, then drops it too, and always fits.
func TestTableCompareNarrow(t *testing.T) {
	rows := append(plainRows(), row{Target: "anthropic-via-gateway", CompareWith: "anthropic-direct", State: "ok", Cache: "hit", Pair: "+339 ms"})
	for _, tt := range []struct {
		width int
		note  bool
	}{{70, true}, {60, false}} {
		out := render(rows, tt.width, tableNow)
		for _, l := range strings.Split(out, "\n") {
			if w := lipgloss.Width(l); w > tt.width {
				t.Errorf("width %d: line is %d wide: %q", tt.width, w, l)
			}
		}
		if head := strings.SplitN(out, "\n", 2)[0]; strings.Contains(head, "NOTE") != tt.note || strings.Contains(head, "LAST") {
			t.Errorf("width %d: header %q, want NOTE=%v and no LAST", tt.width, head, tt.note)
		}
	}
}
