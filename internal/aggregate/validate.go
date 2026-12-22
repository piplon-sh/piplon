package aggregate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Endpoints are the public services a target may be reported for. The list
// may grow within v1; a value is never renamed or removed.
var Endpoints = []string{"anthropic", "bedrock", "openai", "openrouter"}

// ErrorClasses are the classes a failed probe is counted under. The list may
// grow within v1; a value is never renamed or removed.
var ErrorClasses = []string{
	"auth",            // 401 or 403: the key was rejected
	"gone",            // the model is not found
	"network",         // no HTTP answer: DNS, TLS or the network
	"other",           // none of the others
	"overloaded",      // 529 or overloaded_error
	"rate_limit",      // 429
	"reasoning_limit", // the output tokens were all spent reasoning
	"refused",         // the model declined the scenario
	"rejected",        // 400 or 422: the request was not accepted
	"server",          // another 5xx
	"stream_cut",      // the stream stopped before the end of the answer
	"timeout",         // no complete answer within the timeout
	"tool_call",       // a tool call came instead of text
	"unexpected",      // the answer did not have the expected shape
}

// IncidentStates are the states an incident can be in: every state of
// piplon but ok.
var IncidentStates = []string{"cache_miss", "slow", "refused", "errors", "down", "gone"}

// Limits on one report. A hub refuses a body over MaxBytes before reading
// it.
const (
	MaxBytes     = 256 << 10
	MaxTargets   = 64
	MaxIncidents = 16
	maxTTFT      = 10 * 60 * 1000 // ms
)

// ValidCity reports whether s is a city name a report may carry.
func ValidCity(s string) bool { return cityRE.MatchString(s) }

// ValidCountry reports whether s is an ISO 3166-1 alpha-2 code as a report
// carries it: two upper-case letters.
func ValidCountry(s string) bool { return countryRE.MatchString(s) }

var (
	versionRE  = regexp.MustCompile(`^[0-9A-Za-z.+()-]{1,64}$`)
	cityRE     = regexp.MustCompile(`^\p{L}[\p{L} .'-]{0,63}$`)
	countryRE  = regexp.MustCompile(`^[A-Z]{2}$`)
	modelRE    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@-]{0,127}$`)
	regionRE   = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-[0-9]$`)
	scenarioRE = regexp.MustCompile(`^[a-z][a-z0-9-]*-v[0-9]+$`)
)

// Decode reads one report and validates it. Unknown fields, trailing data
// and a body over MaxBytes are errors, so a probe cannot send more than the
// contract names.
func Decode(r io.Reader) (Report, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return Report{}, fmt.Errorf("aggregate: %w", err)
	}
	if len(data) > MaxBytes {
		return Report{}, fmt.Errorf("%w: over %d bytes", ErrInvalid, MaxBytes)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var rep Report
	if err := dec.Decode(&rep); err != nil {
		return Report{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if dec.More() {
		return Report{}, fmt.Errorf("%w: data after the report", ErrInvalid)
	}
	if err := rep.Validate(); err != nil {
		return Report{}, err
	}
	return rep, nil
}

// Validate checks every rule of the contract and reports every field that
// breaks one, each wrapped in ErrInvalid.
func (r Report) Validate() error {
	var errs []error
	bad := func(field, format string, a ...any) {
		errs = append(errs, fmt.Errorf("%w: %s: %s", ErrInvalid, field, fmt.Sprintf(format, a...)))
	}
	if r.Schema != Schema {
		bad("schema", "%q, want %q", r.Schema, Schema)
	}
	if !versionRE.MatchString(r.Agent.Version) {
		bad("agent.version", "%q is not a version", r.Agent.Version)
	}
	if !cityRE.MatchString(r.Agent.City) {
		bad("agent.city", "%q is not a city name", r.Agent.City)
	}
	if !countryRE.MatchString(r.Agent.Country) {
		bad("agent.country", "%q is not an ISO 3166-1 alpha-2 code", r.Agent.Country)
	}
	if r.Hour.IsZero() || !r.Hour.Equal(r.Hour.Truncate(time.Hour)) {
		bad("hour", "%s is not the start of an hour", r.Hour.UTC().Format(time.RFC3339))
	}
	switch n := len(r.Targets); {
	case n == 0:
		bad("targets", "none")
	case n > MaxTargets:
		bad("targets", "%d, at most %d", n, MaxTargets)
	}
	seen := map[string]int{}
	for i, t := range r.Targets {
		f := fmt.Sprintf("targets[%d]", i)
		key := strings.Join([]string{t.Endpoint, t.Model, t.Region, t.Scenario}, "\x00")
		if j, dup := seen[key]; dup {
			bad(f, "the same endpoint, model, region and scenario as targets[%d]", j)
		}
		seen[key] = i
		t.validate(f, r.Hour.Time, bad)
	}
	return errors.Join(errs...)
}

func (t Target) validate(f string, hour time.Time, bad func(field, format string, a ...any)) {
	if !slices.Contains(Endpoints, t.Endpoint) {
		bad(f+".endpoint", "%q is not a public endpoint", t.Endpoint)
	}
	switch {
	case !modelRE.MatchString(t.Model) || strings.Contains(t.Model, "://"):
		bad(f+".model", "%q is not a model name", t.Model)
	case strings.HasPrefix(t.Model, "ft:") || strings.Contains(t.Model, "arn:"):
		// A fine-tuned model or an ARN names an organisation or an account.
		bad(f+".model", "%q names a private model", t.Model)
	}
	switch {
	case t.Endpoint == "bedrock" && !regionRE.MatchString(t.Region):
		bad(f+".region", "%q is not a cloud region", t.Region)
	case t.Endpoint != "bedrock" && t.Region != "":
		bad(f+".region", "set for endpoint %q, which has none", t.Endpoint)
	}
	if !scenarioRE.MatchString(t.Scenario) {
		bad(f+".scenario", "%q is not a scenario id", t.Scenario)
	}
	if t.Probes < 1 {
		bad(f+".probes", "%d, at least 1", t.Probes)
	}
	failed := 0
	for class, n := range t.Errors {
		if !slices.Contains(ErrorClasses, class) {
			bad(f+".errors", "%q is not an error class", class)
		}
		if n < 1 {
			bad(f+".errors."+class, "%d, at least 1 or left out", n)
		}
		failed += n
	}
	if t.OK < 0 || t.OK+failed != t.Probes {
		bad(f+".ok", "%d ok and %d failed do not add up to %d probes", t.OK, failed, t.Probes)
	}
	if l := t.TTFT; l != nil && (l.P50 < 0 || l.P50 > l.P90 || l.P90 > maxTTFT) {
		bad(f+".ttft_ms", "p50 %d and p90 %d are not 0 <= p50 <= p90 <= %d", l.P50, l.P90, maxTTFT)
	}
	if c := t.Cache; c != nil && (c.Hit < 0 || c.Hit > c.Expected || c.Expected > t.Probes) {
		bad(f+".cache", "hit %d of expected %d is not 0 <= hit <= expected <= probes", c.Hit, c.Expected)
	}
	if len(t.Incidents) > MaxIncidents {
		bad(f+".incidents", "%d, at most %d", len(t.Incidents), MaxIncidents)
	}
	end := hour.Add(time.Hour)
	in := func(at time.Time) bool { return !at.Before(hour) && at.Before(end) }
	for i, inc := range t.Incidents {
		g := fmt.Sprintf("%s.incidents[%d]", f, i)
		if !slices.Contains(IncidentStates, inc.State) {
			bad(g+".state", "%q is not an incident state", inc.State)
		}
		switch {
		case inc.Closed == nil && !in(inc.Opened.Time):
			bad(g+".opened", "an open incident must open in the hour")
		case inc.Closed != nil && !in(inc.Closed.Time):
			bad(g+".closed", "not in the hour")
		case inc.Closed != nil && inc.Closed.Before(inc.Opened.Time):
			bad(g+".closed", "before it opened")
		}
	}
}
