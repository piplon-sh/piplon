package main

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/piplon-sh/piplon/internal/probe"
	"github.com/piplon-sh/piplon/internal/store"
)

// The goldens below are the outputs docs/OUTPUTS.md shows, drawn by the
// code that draws them in piplon run.

// TestRunScreenGolden is one frame of the live table: the header, a blank
// line, the table, as a terminal 100 columns wide shows it.
func TestRunScreenGolden(t *testing.T) {
	var buf bytes.Buffer
	l := &liveTable{w: &buf, width: func() int { return 100 }}
	rows := compareRows()
	l.start(func() string { return runHeader("standard-v2", len(rows), 5*time.Minute, 0.0124, 5) }, nil, 2, nil)
	for _, r := range rows {
		l.rows[r.Target] = &r
	}
	l.draw(tableNow)
	checkTableGolden(t, "run_screen.golden.txt", strings.TrimSuffix(buf.String(), "\n"), 100)
}

// logTime is the time field of a JSON log line.
var logTime = regexp.MustCompile(`"time":"[^"]*"`)

// TestLogLinesGolden is what piplon run writes when stdout is not a
// terminal: one JSON line per probe, here one that passed, one that failed
// and one skipped for the budget. Only the time is fixed.
func TestLogLinesGolden(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "piplon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	at := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	ok := func(ttft time.Duration, read int) probe.Turn {
		return probe.Turn{Start: at, TTFT: ttft, Total: ttft + 120*time.Millisecond, InputTokens: 22, OutputTokens: 5,
			CacheReadTokens: read, HTTPStatus: 200, ExpectOK: true}
	}
	var buf bytes.Buffer
	log := newLogger(&buf)
	for _, o := range []probe.Outcome{
		{Target: "anthropic-direct", ProbeID: "anthropic-direct-1793696400000000000", Scenario: "standard-v2", Start: at,
			Turns: []probe.Turn{ok(412*time.Millisecond, 0), ok(380*time.Millisecond, 1992), ok(390*time.Millisecond, 1992)}, CostUSD: 0.0003},
		{Target: "openai-direct", ProbeID: "openai-direct-1793696400000000000", Scenario: "standard-v2", Start: at,
			Turns: []probe.Turn{{Start: at, Total: 183 * time.Millisecond, HTTPStatus: 401, ProviderError: "invalid_api_key",
				Error: "http 401: invalid_api_key: Incorrect API key provided"}}},
		{Target: "bedrock-eu-west-1", Scenario: "standard-v2", Start: at, Skipped: probe.SkipBudget},
	} {
		record(t.Context(), db, log, o)
	}
	got := logTime.ReplaceAllString(strings.TrimSuffix(buf.String(), "\n"), `"time":"2026-11-03T09:00:00.000000000Z"`)
	checkTableGolden(t, "log_lines.golden.txt", got, 1000) // a log line has no width to fit
}
