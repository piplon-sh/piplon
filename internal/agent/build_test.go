package agent

import (
	"fmt"
	"testing"
	"time"

	"github.com/piplon-sh/piplon/internal/aggregate"
	"github.com/piplon-sh/piplon/internal/config"
	"github.com/piplon-sh/piplon/internal/probe"
	"github.com/piplon-sh/piplon/internal/store"
)

var hour = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

var targets = []config.Target{
	{Name: "anthropic-direct", Format: "anthropic", URL: "https://api.anthropic.com", Model: "claude-haiku-5-5"},
	{Name: "openrouter", Format: "openai", URL: "https://openrouter.ai/api/v1", Model: "anthropic/claude-haiku-5.5"},
	{Name: "bedrock-eu", Format: "bedrock", Region: "eu-central-1", Model: "eu.anthropic.claude-sonnet-4-6"},
	{Name: "internal-gw", Format: "openai", URL: "https://litellm.corp.example/v1", Model: "claude-haiku-5-5"},
	{Name: "tuned", Format: "openai", URL: "https://api.openai.com/v1", Model: "ft:gpt-4o:acme::abc"},
}

// probeOf is one probe of target at, its turns as given.
func probeOf(id, target string, at time.Time, turns ...store.Sample) []store.Sample {
	for i := range turns {
		turns[i].ProbeID, turns[i].Target, turns[i].Scenario = id, target, "standard-v2"
		turns[i].Turn, turns[i].Time = i+1, at.Add(time.Duration(i)*time.Second)
	}
	return turns
}

func good(ttft time.Duration, cacheRead int) store.Sample {
	return store.Sample{HTTPStatus: 200, TTFT: ttft, Total: 2 * ttft, ExpectOK: true, CacheReadTokens: cacheRead}
}

func TestBuildCountsTheHour(t *testing.T) {
	var samples []store.Sample
	for i := range 10 {
		samples = append(samples, probeOf(fmt.Sprint("a", i), "anthropic-direct", hour.Add(time.Duration(i)*5*time.Minute),
			good(time.Duration(500+10*i)*time.Millisecond, 0), good(400*time.Millisecond, 100), good(400*time.Millisecond, 100))...)
	}
	// Two failures: an overload on turn 1, a cut stream on turn 2.
	samples = append(samples, probeOf("a-over", "anthropic-direct", hour.Add(51*time.Minute),
		store.Sample{HTTPStatus: 529, ProviderError: "overloaded_error", Error: "http 529: overloaded_error: Overloaded"})...)
	samples = append(samples, probeOf("a-cut", "anthropic-direct", hour.Add(52*time.Minute),
		good(500*time.Millisecond, 0), store.Sample{HTTPStatus: 200, StreamCut: true, Error: "stream cut"})...)
	// Outside the hour, a private host, a private model: never counted.
	samples = append(samples, probeOf("before", "anthropic-direct", hour.Add(-time.Second), good(time.Second, 0))...)
	samples = append(samples, probeOf("after", "anthropic-direct", hour.Add(time.Hour), good(time.Second, 0))...)
	samples = append(samples, probeOf("gw", "internal-gw", hour.Add(time.Minute), good(time.Second, 0))...)
	samples = append(samples, probeOf("ft", "tuned", hour.Add(time.Minute), good(time.Second, 0))...)
	samples = append(samples, probeOf("b1", "bedrock-eu", hour.Add(3*time.Minute), good(700*time.Millisecond, 0))...)

	opened := hour.Add(51 * time.Minute)
	closedBefore := hour.Add(-10 * time.Minute)
	incidents := []store.Incident{
		{Target: "anthropic-direct", Scenario: "standard-v2", State: "errors", Opened: opened},
		{Target: "anthropic-direct", Scenario: "standard-v2", State: "down", Opened: hour.Add(-2 * time.Hour), Closed: hour.Add(5*time.Minute + 300*time.Millisecond)},
		{Target: "anthropic-direct", Scenario: "standard-v2", State: "slow", Opened: hour.Add(-3 * time.Hour), Closed: closedBefore},
		{Target: "internal-gw", Scenario: "standard-v2", State: "down", Opened: opened},
	}
	rep := Build(Input{Hour: hour.Add(17 * time.Minute), Version: "0.2.0", City: "Falkenstein", Country: "DE",
		Targets: targets, Samples: samples, Incident: incidents, CacheFrom: 2})
	if err := rep.Validate(); err != nil {
		t.Fatal(err)
	}
	if !rep.Hour.Equal(hour) || len(rep.Targets) != 2 {
		t.Fatalf("hour %v, %d targets: %+v", rep.Hour, len(rep.Targets), rep.Targets)
	}
	a := rep.Targets[0]
	if a.Endpoint != "anthropic" || a.Probes != 12 || a.OK != 10 || a.Errors["overloaded"] != 1 || a.Errors["stream_cut"] != 1 {
		t.Errorf("anthropic: %+v", a)
	}
	// The TTFT of a probe is the median of its turns: 400 ms for the ten
	// good ones, 500 for the cut one; the overloaded one has none.
	if a.TTFT == nil || a.TTFT.P50 != 400 || a.TTFT.P90 != 400 {
		t.Errorf("ttft %+v", a.TTFT)
	}
	if a.Cache == nil || a.Cache.Expected != 10 || a.Cache.Hit != 10 {
		t.Errorf("cache %+v", a.Cache)
	}
	if len(a.Incidents) != 2 || a.Incidents[0].State != "down" || a.Incidents[0].Closed == nil ||
		a.Incidents[1].State != "errors" || a.Incidents[1].Closed != nil {
		t.Errorf("incidents %+v", a.Incidents)
	}
	b := rep.Targets[1]
	if b.Endpoint != "bedrock" || b.Region != "eu-central-1" || b.Probes != 1 || b.OK != 1 {
		t.Errorf("bedrock: %+v", b)
	}
}

func TestBuildWithNoProbeHasNoTarget(t *testing.T) {
	rep := Build(Input{Hour: hour, Version: "0.2.0", City: "Paris", Country: "FR", Targets: targets})
	if len(rep.Targets) != 0 {
		t.Errorf("%+v", rep.Targets)
	}
}

func TestEndpoint(t *testing.T) {
	for _, tc := range []struct {
		t    config.Target
		want string
	}{
		{config.Target{Format: "anthropic", URL: "https://api.anthropic.com"}, "anthropic"},
		{config.Target{Format: "anthropic", URL: "https://API.anthropic.com/"}, "anthropic"},
		{config.Target{Format: "openai", URL: "https://api.openai.com/v1"}, "openai"},
		{config.Target{Format: "openai", URL: "https://openrouter.ai/api/v1"}, "openrouter"},
		{config.Target{Format: "bedrock", Region: "eu-west-1"}, "bedrock"},
		{config.Target{Format: "anthropic", URL: "http://api.anthropic.com"}, ""},
		{config.Target{Format: "anthropic", URL: "https://api.anthropic.com:8443"}, ""},
		{config.Target{Format: "openai", URL: "https://api.anthropic.com"}, ""},
		{config.Target{Format: "openai", URL: "https://gateway.example/v1"}, ""},
	} {
		if got, _ := Endpoint(tc.t); got != tc.want {
			t.Errorf("%s %s: %q, want %q", tc.t.Format, tc.t.URL, got, tc.want)
		}
	}
}

func TestEveryClassIsInTheContract(t *testing.T) {
	turns := []probe.Turn{
		{HTTPStatus: 404, ProviderError: "not_found_error", Error: "http 404"},
		{HTTPStatus: 200, Error: "refused: bio"},
		{HTTPStatus: 200, Error: "output limit reached while reasoning"},
		{HTTPStatus: 200, Error: "tool call instead of text"},
		{HTTPStatus: 200, StreamCut: true, Error: "stream cut"},
		{Error: "timeout"},
		{Error: "dial tcp: lookup api.anthropic.com: no such host"},
		{HTTPStatus: 401, Error: "http 401"},
		{HTTPStatus: 429, Error: "http 429"},
		{HTTPStatus: 529, Error: "http 529"},
		{HTTPStatus: 400, Error: "http 400"},
		{HTTPStatus: 503, Error: "http 503"},
		{HTTPStatus: 200},
		{HTTPStatus: 200, Error: "output limit reached: 64 of 64 output tokens"},
	}
	want := []string{"gone", "refused", "reasoning_limit", "tool_call", "stream_cut", "timeout", "network", "auth",
		"rate_limit", "overloaded", "rejected", "server", "unexpected", "other"}
	for i, tt := range turns {
		got := class(tt)
		if got != want[i] {
			t.Errorf("%+v: %s, want %s", tt, got, want[i])
		}
		rep := aggregate.Report{Schema: aggregate.Schema, Agent: aggregate.Agent{Version: "0.2.0", City: "Paris", Country: "FR"},
			Hour: aggregate.Time{Time: hour}, Targets: []aggregate.Target{{Endpoint: "anthropic", Model: "m", Scenario: "standard-v2",
				Probes: 1, Errors: map[string]int{got: 1}}}}
		if err := rep.Validate(); err != nil {
			t.Errorf("class %s: %v", got, err)
		}
	}
}

// config checks agent.city and agent.country with copies of the rules of a
// report: they must agree.
func TestConfigPlaceRulesAreTheReportRules(t *testing.T) {
	for _, s := range []string{"Falkenstein", "São Paulo", "St. John's", "Frankfurt am Main", "x", "", "1city", "Paris!",
		"Tōkyō", "A-very-long-name-that-goes-on-and-on-and-on-and-on-and-on-and-on-and-on"} {
		if config.ValidCity(s) != aggregate.ValidCity(s) {
			t.Errorf("city %q: config %v, report %v", s, config.ValidCity(s), aggregate.ValidCity(s))
		}
	}
	for _, s := range []string{"DE", "de", "DEU", "", "D1"} {
		if config.ValidCountry(s) != aggregate.ValidCountry(s) {
			t.Errorf("country %q disagrees", s)
		}
	}
}
