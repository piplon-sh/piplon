package serve

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/piplon-sh/piplon/internal/config"
	"github.com/piplon-sh/piplon/internal/store"
)

// pairProbe is one probe of target in cycle at at: three turns answering in
// ttft, turns 2 and 3 reading the cache when cached, turn 2 failing when
// failed.
func pairProbe(target, cycle string, at time.Time, ttft time.Duration, cached, failed bool) []store.Sample {
	p := healthy(target, at)
	for i := range p {
		p[i].ProbeID, p[i].Cycle, p[i].Scenario, p[i].TTFT = target+"-"+cycle, cycle, "standard-v2", ttft
		if !cached {
			p[i].CacheReadTokens, p[i].CacheWriteTokens, p[i].InputTokens = 0, 0, 2000
		}
	}
	if failed {
		p[1].HTTPStatus, p[1].Error, p[1].ExpectOK, p[1].TTFT = 529, "http 529: overloaded_error: Overloaded", false, 0
		p = p[:2]
	}
	return p
}

// compareStore holds a direct target d and a gateway g compared with it,
// over four cycles of the last hour: g adds 250 ms, never reads the cache d
// reads, and fails alone once.
func compareStore(t *testing.T) (*store.DB, time.Time) {
	t.Helper()
	db := openStore(t)
	now := t0.Add(30 * time.Minute)
	for i, cycle := range []string{"c1", "c2", "c3", "c4"} {
		at := t0.Add(time.Duration(5*(i+1)) * time.Minute)
		insert(t, db, pairProbe("d", cycle, at, 400*time.Millisecond, true, false),
			pairProbe("g", cycle, at, 650*time.Millisecond, false, cycle == "c4"))
	}
	for _, ts := range []store.TargetState{
		{Target: "d", Scenario: "standard-v2", State: "ok", Since: t0, LastState: "ok", Last: t0.Add(20 * time.Minute)},
		{Target: "g", Scenario: "standard-v2", State: "cache_miss", Since: t0.Add(15 * time.Minute),
			Cause:     "the gateway drops the prompt-cache markers or rewrites the prompt: d read the cache in the same cycle",
			LastState: "errors", LastDetail: "turn 2: http 529: overloaded_error: Overloaded", Last: t0.Add(20 * time.Minute)},
	} {
		if err := db.SaveTargetState(t.Context(), ts); err != nil {
			t.Fatal(err)
		}
	}
	return db, now
}

func compareHandler(t *testing.T, db store.Store, now *time.Time) http.Handler {
	t.Helper()
	opts := options(now)
	opts.Targets = []config.Target{
		{Name: "d", Format: "anthropic", Model: "claude-haiku-5-5", Price: &config.DefaultPrice},
		{Name: "g", Format: "openai", Model: "claude-haiku-5-5", CompareWith: "d", Price: &config.DefaultPrice},
	}
	h, err := Handler(t.Context(), db, opts)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestDashboardCompareGolden(t *testing.T) {
	db, now := compareStore(t)
	code, got := get(t, compareHandler(t, db, &now), "/")
	if code != http.StatusOK {
		t.Fatalf("got %d: %s", code, got)
	}
	golden(t, "dashboard_compare.golden.html", strings.ReplaceAll(got, assetVersion, "VERSION"))
	// html/template writes + as &#43;; the browser shows +250 ms.
	for _, want := range []string{"Direct vs gateway", "&#43;250 ms", "1 of 4", "100 % / 0 %"} {
		if !strings.Contains(got, want) {
			t.Errorf("the card lacks %q", want)
		}
	}
}

// Without compare_with the card is not drawn, and the page is the one the
// dashboard golden pins.
func TestNoCompareCardWithoutCompareWith(t *testing.T) {
	db, now := dashboardStore(t)
	if _, got := get(t, dashboardHandler(t, db, &now), "/"); strings.Contains(got, "Direct vs gateway") {
		t.Error("the card is drawn for a config without compare_with")
	}
}

func TestAPICompareGolden(t *testing.T) {
	db, now := compareStore(t)
	rec := getRecorder(t, compareHandler(t, db, &now), "/api/v1/targets")
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d", rec.Code)
	}
	golden(t, "api_targets_compare.golden.json", rec.Body.String())
}

func TestCompareOverheadGauge(t *testing.T) {
	db, now := compareStore(t)
	_, body := get(t, compareHandler(t, db, &now), "/metrics")
	if want := `piplon_compare_ttft_overhead_seconds{compare_with="d",target="g"} 0.25`; !strings.Contains(body, want) {
		t.Errorf("no %s in:\n%s", want, piplonLines(t, body))
	}
	// A config without compare_with has no such series at all.
	db2, now2 := dashboardStore(t)
	if _, body := get(t, dashboardHandler(t, db2, &now2), "/metrics"); strings.Contains(body, "piplon_compare_") {
		t.Error("a compare series without compare_with")
	}
}
