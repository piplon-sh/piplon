// Package agent is piplon agent: the hourly report this host sends to the
// map, built from the local store, and the client that enrols with the hub
// and pushes it. What a report holds is fixed by internal/aggregate and
// docs/AGENT.md; this package only fills it.
package agent

import (
	"cmp"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/piplon-sh/piplon/internal/aggregate"
	"github.com/piplon-sh/piplon/internal/analyze"
	"github.com/piplon-sh/piplon/internal/config"
	"github.com/piplon-sh/piplon/internal/probe"
	"github.com/piplon-sh/piplon/internal/store"
)

// publicHosts are the hosts a target is reported for, by format. A target
// behind any other host, a private gateway or an internal server, has no
// endpoint and is left out of every report.
var publicHosts = map[string]map[string]string{
	"anthropic": {"api.anthropic.com": "anthropic"},
	"openai":    {"api.openai.com": "openai", "openrouter.ai": "openrouter"},
}

// Endpoint is the public endpoint a target is reported as, and false when it
// is not reported.
func Endpoint(t config.Target) (string, bool) {
	if t.Format == "bedrock" {
		return "bedrock", true
	}
	u, err := url.Parse(t.URL)
	if err != nil || u.Scheme != "https" || u.Port() != "" || u.User != nil {
		return "", false
	}
	e, ok := publicHosts[t.Format][strings.ToLower(u.Hostname())]
	return e, ok
}

// Input is what one hour's report is built from.
type Input struct {
	Hour     time.Time // the start of the hour, UTC
	Version  string
	City     string
	Country  string
	Targets  []config.Target
	Samples  []store.Sample   // at least the samples of the probes that started in the hour
	Incident []store.Incident // at least those open at the start of the hour or after
	// CacheFrom is the scenario's first turn expected to read the cache; 0
	// when it expects none.
	CacheFrom int
}

// key is what a report counts a target under: two configured targets with
// the same key, two keys on one endpoint, count as one.
type key struct{ endpoint, model, region, scenario string }

type tally struct {
	probes, ok   int
	errors       map[string]int
	ttft         []time.Duration
	expected     int
	hit          int
	incidents    []aggregate.Incident
	cacheCounted bool
}

// Build is the report of in.Hour: every reported target that sent at least
// one probe in the hour. A report with no target is not sent: the caller
// checks len(Targets).
func Build(in Input) aggregate.Report {
	hour := in.Hour.UTC().Truncate(time.Hour)
	end := hour.Add(time.Hour)
	keys := map[string]key{}
	for _, t := range in.Targets {
		e, ok := Endpoint(t)
		if !ok || private(t.Model) {
			continue
		}
		k := key{endpoint: e, model: t.Model}
		if e == "bedrock" {
			k.region = t.Region
		}
		keys[t.Name] = k
	}

	tallies := map[key]*tally{}
	get := func(k key) *tally {
		if tallies[k] == nil {
			tallies[k] = &tally{errors: map[string]int{}}
		}
		return tallies[k]
	}
	for _, p := range byProbe(in.Samples) {
		first := p[0]
		k, ok := keys[first.Target]
		if !ok || first.Time.Before(hour) || !first.Time.Before(end) {
			continue
		}
		k.scenario = first.Scenario
		t := get(k)
		turns := asTurns(p)
		t.probes++
		if class, failed := failedClass(turns); failed {
			t.errors[class]++
		} else {
			t.ok++
		}
		if ttft := analyze.TTFT(turns); ttft > 0 {
			t.ttft = append(t.ttft, ttft)
		}
		if in.CacheFrom >= 1 {
			t.cacheCounted = true
			switch analyze.CacheState(turns, in.CacheFrom) {
			case "hit":
				t.expected++
				t.hit++
			case "miss":
				t.expected++
			}
		}
	}

	for _, inc := range in.Incident {
		k, ok := keys[inc.Target]
		if !ok {
			continue
		}
		k.scenario = inc.Scenario
		t, ok := tallies[k]
		if !ok {
			continue // no probe in the hour: the target is not in the report
		}
		if e, ok := incidentIn(inc, hour, end); ok {
			t.incidents = append(t.incidents, e)
		}
	}

	rep := aggregate.Report{
		Schema: aggregate.Schema,
		Agent:  aggregate.Agent{Version: in.Version, City: in.City, Country: in.Country},
		Hour:   aggregate.Time{Time: hour},
	}
	for k, t := range tallies {
		out := aggregate.Target{Endpoint: k.endpoint, Model: k.model, Region: k.region, Scenario: k.scenario,
			Probes: t.probes, OK: t.ok}
		if len(t.errors) > 0 {
			out.Errors = t.errors
		}
		if len(t.ttft) > 0 {
			slices.Sort(t.ttft)
			out.TTFT = &aggregate.Latency{P50: ms(percentile(t.ttft, 50)), P90: ms(percentile(t.ttft, 90))}
		}
		if t.cacheCounted {
			out.Cache = &aggregate.Cache{Expected: t.expected, Hit: t.hit}
		}
		slices.SortFunc(t.incidents, func(a, b aggregate.Incident) int { return a.Opened.Compare(b.Opened.Time) })
		if len(t.incidents) > aggregate.MaxIncidents {
			t.incidents = t.incidents[len(t.incidents)-aggregate.MaxIncidents:]
		}
		out.Incidents = t.incidents
		rep.Targets = append(rep.Targets, out)
	}
	slices.SortFunc(rep.Targets, func(a, b aggregate.Target) int {
		return cmp.Or(cmp.Compare(a.Endpoint, b.Endpoint), cmp.Compare(a.Model, b.Model),
			cmp.Compare(a.Region, b.Region), cmp.Compare(a.Scenario, b.Scenario))
	})
	if len(rep.Targets) > aggregate.MaxTargets {
		rep.Targets = rep.Targets[:aggregate.MaxTargets]
	}
	return rep
}

// private reports whether a model names an organisation or an account,
// which a report never carries.
func private(model string) bool {
	return strings.HasPrefix(model, "ft:") || strings.Contains(model, "arn:")
}

// incidentIn is the entry of inc in the hour [hour, end): opened in it, and
// still open at its end, or closed in it.
func incidentIn(inc store.Incident, hour, end time.Time) (aggregate.Incident, bool) {
	in := func(t time.Time) bool { return !t.IsZero() && !t.Before(hour) && t.Before(end) }
	sec := func(t time.Time) aggregate.Time { return aggregate.Time{Time: t.UTC().Truncate(time.Second)} }
	switch {
	case in(inc.Closed):
		c := sec(inc.Closed)
		o := sec(inc.Opened)
		if !o.Before(c.Time) {
			o = aggregate.Time{Time: c.Add(-time.Second)}
		}
		return aggregate.Incident{State: inc.State, Opened: o, Closed: &c}, true
	case in(inc.Opened) && (inc.Closed.IsZero() || !inc.Closed.Before(end)):
		return aggregate.Incident{State: inc.State, Opened: sec(inc.Opened)}, true
	}
	return aggregate.Incident{}, false
}

// byProbe groups samples into probes, each probe's turns in order, probes
// in the order of their first turn.
func byProbe(samples []store.Sample) [][]store.Sample {
	idx := map[string]int{}
	var out [][]store.Sample
	for _, s := range samples {
		i, ok := idx[s.ProbeID]
		if !ok {
			i = len(out)
			idx[s.ProbeID] = i
			out = append(out, nil)
		}
		out[i] = append(out[i], s)
	}
	for _, p := range out {
		slices.SortFunc(p, func(a, b store.Sample) int { return cmp.Compare(a.Turn, b.Turn) })
	}
	slices.SortStableFunc(out, func(a, b []store.Sample) int { return a[0].Time.Compare(b[0].Time) })
	return out
}

func asTurns(p []store.Sample) []probe.Turn {
	turns := make([]probe.Turn, len(p))
	for i, s := range p {
		turns[i] = probe.Turn{Start: s.Time, TTFT: s.TTFT, Total: s.Total, InputTokens: s.InputTokens,
			OutputTokens: s.OutputTokens, CacheReadTokens: s.CacheReadTokens, CacheWriteTokens: s.CacheWriteTokens,
			HTTPStatus: s.HTTPStatus, ProviderError: s.ProviderError, Error: s.Error, StreamCut: s.StreamCut,
			ExpectOK: s.ExpectOK}
	}
	return turns
}

// failedClass is the class of a probe's first failed turn, and false when
// every turn completed and met its expectation.
func failedClass(turns []probe.Turn) (string, bool) {
	for i, t := range turns {
		if analyze.Failed(i, t) {
			return class(t), true
		}
	}
	return "", false
}

// class is the error class of a failed turn, from aggregate.ErrorClasses.
func class(t probe.Turn) string {
	switch {
	case analyze.ModelGone(t):
		return "gone"
	case t.Refused():
		return "refused"
	case t.ReasoningLimit():
		return "reasoning_limit"
	case t.ToolCall():
		return "tool_call"
	case t.StreamCut:
		return "stream_cut"
	case t.HTTPStatus == 0 && t.Error == "timeout":
		return "timeout"
	case t.HTTPStatus == 0 && t.Error != "" && !t.SigningFailed():
		return "network"
	case t.HTTPStatus == 401 || t.HTTPStatus == 403:
		return "auth"
	case t.HTTPStatus == 429:
		return "rate_limit"
	case t.HTTPStatus == 529 || t.ProviderError == "overloaded_error":
		return "overloaded"
	case t.HTTPStatus == 400 || t.HTTPStatus == 422:
		return "rejected"
	case t.HTTPStatus >= 500:
		return "server"
	case t.Error == "" && !t.ExpectOK:
		return "unexpected"
	}
	return "other"
}

// percentile is the nearest-rank p-th percentile of sorted, which is not
// empty.
func percentile(sorted []time.Duration, p int) time.Duration {
	i := (p*len(sorted)+99)/100 - 1
	return sorted[max(0, min(i, len(sorted)-1))]
}

func ms(d time.Duration) int { return int(d.Round(time.Millisecond) / time.Millisecond) }
