package probe

import (
	"testing"
	"time"

	"github.com/piplon-sh/piplon/internal/config"
	"github.com/piplon-sh/piplon/internal/scenario"
	"github.com/piplon-sh/piplon/internal/store"
)

func TestCost(t *testing.T) {
	p := config.Price{Input: 3, Output: 15, CacheRead: 0.30, CacheWrite: 3.75}
	turns := []Turn{
		{InputTokens: 100, CacheWriteTokens: 1900, OutputTokens: 3},
		{InputTokens: 120, CacheReadTokens: 1900, OutputTokens: 3},
	}
	// (220*3 + 6*15 + 1900*0.30 + 1900*3.75) / 1e6
	want := (220*3.0 + 6*15.0 + 1900*0.30 + 1900*3.75) / 1e6
	if got := cost(p, turns); !near(got, want) {
		t.Errorf("cost: got %v, want %v", got, want)
	}
}

func TestCostTakesTheReportedCost(t *testing.T) {
	p := config.Price{Input: 3, Output: 15}
	turns := []Turn{
		{InputTokens: 100, OutputTokens: 3, CostUSD: 0.0002514, CostReported: true},
		{InputTokens: 100, OutputTokens: 3, CostReported: true}, // a free model: 0, not priced
		{InputTokens: 100, OutputTokens: 3},                     // nothing reported: priced
	}
	want := 0.0002514 + (100*3.0+3*15.0)/1e6
	if got := cost(p, turns); !near(got, want) {
		t.Errorf("cost: got %v, want %v", got, want)
	}
	if got := SamplesCost(p, Outcome{Target: "t", Turns: turns}.Samples()); !near(got, want) {
		t.Errorf("SamplesCost: got %v, want %v", got, want)
	}
	if CostReported(turns) || !CostReported(turns[:2]) || CostReported(nil) {
		t.Error("CostReported: want true only when every turn, and at least one, reported its cost")
	}
}

func TestEstimateIsPricedAsUncached(t *testing.T) {
	s, err := scenario.Load("standard-v2")
	if err != nil {
		t.Fatal(err)
	}
	p := config.Price{Input: 1, Output: 10}
	turns := float64(len(s.Turns))
	want := (turns*float64(s.Limits.InputTokens)*1 + turns*float64(s.Limits.MaxOutputTokens)*10) / 1e6
	if got := estimate(p, s, 0); !near(got, want) {
		t.Errorf("estimate: got %v, want %v", got, want)
	}
	// A target's own output limit is what the estimate prices.
	want += turns * float64(200-s.Limits.MaxOutputTokens) * 10 / 1e6
	if got := estimate(p, s, 200); !near(got, want) {
		t.Errorf("estimate at 200 output tokens: got %v, want %v", got, want)
	}
}

func TestOutcomeSamples(t *testing.T) {
	start := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	o := Outcome{
		Target: "t", ProbeID: "t-1", Cycle: "d-1", Scenario: "standard-v1",
		Turns: []Turn{
			{Start: start, TTFT: time.Second, Total: 2 * time.Second, HTTPStatus: 200, ExpectOK: true, OutputTokens: 3},
			{Start: start.Add(2 * time.Second), HTTPStatus: 529, ProviderError: "overloaded_error", Error: "overloaded"},
		},
	}
	got := o.Samples()
	if len(got) != 2 {
		t.Fatalf("got %d samples, want 2", len(got))
	}
	want := store.Sample{
		ProbeID: "t-1", Cycle: "d-1", Time: start.Add(2 * time.Second), Target: "t", Scenario: "standard-v1", Turn: 2,
		HTTPStatus: 529, ProviderError: "overloaded_error", Error: "overloaded",
	}
	if got[1] != want {
		t.Errorf("turn 2:\n got %+v\nwant %+v", got[1], want)
	}
	if got[0].Turn != 1 || got[0].TTFT != time.Second || !got[0].ExpectOK {
		t.Errorf("turn 1: got %+v", got[0])
	}
	if (Outcome{Skipped: SkipBudget}).Samples() != nil {
		t.Error("a skipped probe has no samples")
	}
}
