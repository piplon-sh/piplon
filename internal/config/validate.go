package config

import (
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/piplon-sh/piplon/scenarios"
)

const (
	minInterval    = 10 * time.Second
	maxInterval    = time.Hour
	minTimeout     = time.Second
	maxTimeout     = 5 * time.Minute
	maxConcurrency = 64
	maxOutput      = 4096 // max_output_tokens; the budget estimate prices every turn at it
	minRetention   = 24 * time.Hour
)

// namePattern keeps target names safe as metric labels and file names.
var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

// formatRule says which fields a wire format needs.
type formatRule struct {
	needsURL, needsKey, needsRegion, noKey bool
}

// reasoningEfforts are the reasoning_effort values OpenAI-compatible APIs
// accept; which ones a model takes is the provider's to say.
var reasoningEfforts = []string{"none", "minimal", "low", "medium", "high"}

var formatNames = []string{"anthropic", "openai", "bedrock", "google", "ollama"}

var formats = map[string]formatRule{
	"anthropic": {needsURL: true, needsKey: true},
	"openai":    {needsURL: true},
	"bedrock":   {needsRegion: true, noKey: true},
	"google":    {needsURL: true, needsKey: true},
	"ollama":    {needsURL: true},
}

func required(format string, args ...any) error {
	return &kindError{ErrRequired, fmt.Sprintf(format, args...)}
}

func invalid(format string, args ...any) error {
	return &kindError{ErrInvalid, fmt.Sprintf(format, args...)}
}

// fieldErr prefixes err with where it happened: "target x: key: ...".
func fieldErr(scope, field string, err error) error {
	if scope == "" {
		return fmt.Errorf("%s: %w", field, err)
	}
	return fmt.Errorf("%s: %s: %w", scope, field, err)
}

// targetScope names a target in errors, falling back to its index when the
// name is missing.
func targetScope(i int, name string) string {
	switch {
	case name == "":
		return fmt.Sprintf("targets[%d]", i)
	case namePattern.MatchString(name):
		return "target " + name
	default:
		return fmt.Sprintf("target %q", name)
	}
}

// validate checks cfg. dropped are targets left out by ParseTargets: they
// still count as names, nothing else.
func validate(cfg *Config, dropped []Target) []error {
	var errs []error
	add := func(scope, field string, err error) { errs = append(errs, fieldErr(scope, field, err)) }

	if _, err := fs.Stat(scenarios.FS, cfg.Scenario+".yaml"); err != nil {
		add("", "scenario", invalid("%q is not a shipped scenario", cfg.Scenario))
	}
	if err := checkInterval(cfg.Interval); err != nil {
		add("", "interval", err)
	}
	if cfg.Timeout < minTimeout || cfg.Timeout > maxTimeout {
		add("", "timeout", invalid("%v is outside 1s..5m", cfg.Timeout))
	}
	if cfg.Jitter < 0 || cfg.Jitter >= cfg.Interval {
		add("", "jitter", invalid("%v must be at least 0 and below interval %v", cfg.Jitter, cfg.Interval))
	}
	if cfg.Concurrency < 1 || cfg.Concurrency > maxConcurrency {
		add("", "concurrency", invalid("%d is outside 1..%d", cfg.Concurrency, maxConcurrency))
	}
	if cfg.Budget.DailyUSD <= 0 {
		add("", "budget.daily_usd", invalid("must be greater than 0"))
	}
	if cfg.Store.Path == "" {
		add("", "store.path", required("is required"))
	}
	if time.Duration(cfg.Store.Retention) < minRetention {
		add("", "store.retention", invalid("must be at least 1d"))
	}
	for _, n := range []struct {
		field string
		value Secret
	}{{"slack", cfg.Notify.Slack}, {"discord", cfg.Notify.Discord}, {"webhook", cfg.Notify.Webhook}} {
		if n.value != "" && !isHTTPURL(n.value.Reveal()) {
			add("notify", n.field, invalid("must be an http or https URL with a host"))
		}
	}
	if cfg.Serve.Listen != "" {
		if err := CheckListen(cfg.Serve.Listen); err != nil {
			add("", "serve.listen", err)
		}
	}
	if a := cfg.Agent; a.City != "" && !cityRE.MatchString(a.City) {
		add("", "agent.city", invalid("%q is not a city name: letters, spaces, . ' and -, up to 64", a.City))
	}
	if a := cfg.Agent; a.Country != "" && !countryRE.MatchString(a.Country) {
		add("", "agent.country", invalid("%q is not a country code: two upper-case letters, such as DE", a.Country))
	}
	if a := cfg.Agent; (a.City == "") != (a.Country == "") {
		add("", "agent.city", invalid("agent.city and agent.country go together: set both, or neither for the hub to detect them"))
	}
	if !isHubURL(cfg.Agent.Hub) {
		add("", "agent.hub", invalid("must be an https URL, or http to a loopback host"))
	}
	if len(cfg.Targets) == 0 {
		add("", "targets", required("at least one target is required"))
	}
	return append(errs, validateTargets(cfg, dropped)...)
}

func validateTargets(cfg *Config, dropped []Target) []error {
	var errs []error
	seen := make(map[string]int, len(cfg.Targets)+len(dropped))
	for _, t := range dropped {
		if _, dup := seen[t.Name]; dup && t.Name != "" {
			errs = append(errs, fieldErr(targetScope(0, t.Name), "name", invalid("duplicate of another target")))
		}
		seen[t.Name] = -1
	}
	for i, t := range cfg.Targets {
		if j, dup := seen[t.Name]; dup && t.Name != "" {
			if j < 0 {
				errs = append(errs, fieldErr(targetScope(i, t.Name), "name", invalid("duplicate of another target")))
				continue
			}
			errs = append(errs, fieldErr(targetScope(i, t.Name), "name", invalid("duplicate of targets[%d]", j)))
			continue
		}
		seen[t.Name] = i
	}
	all := make(map[string]Target, len(seen))
	for _, t := range slices.Concat(cfg.Targets, dropped) {
		if _, dup := all[t.Name]; !dup {
			if t.Interval == 0 { // a dropped target is not expanded: inherit as Parse does
				t.Interval = cfg.Interval
			}
			all[t.Name] = t
		}
	}
	for i, t := range cfg.Targets {
		scope := targetScope(i, t.Name)
		for _, e := range checkTarget(t, cfg, all) {
			errs = append(errs, fieldErr(scope, e.field, e.err))
		}
	}
	return append(errs, checkCycles(cfg)...)
}

// checkCycles checks that concurrency lets every target probed in the same
// cycle as a direct target run at once, so the comparison is not skewed by
// one waiting for a slot.
func checkCycles(cfg *Config) []error {
	size := map[string]int{}
	for _, t := range cfg.Targets {
		if t.CompareWith != "" {
			size[t.CompareWith]++
		}
	}
	var errs []error
	for _, t := range cfg.Targets {
		if n := size[t.Name] + 1; n > 1 && cfg.Concurrency >= 1 && cfg.Concurrency < n {
			errs = append(errs, fieldErr("", "concurrency",
				invalid("%d is below the %d targets probed in the same cycle as %q", cfg.Concurrency, n, t.Name)))
		}
	}
	return errs
}

type problem struct {
	field string
	err   error
}

// checkTarget checks one kept target. all holds every target of the file by
// name, dropped ones included, for compare_with.
func checkTarget(t Target, cfg *Config, all map[string]Target) []problem {
	var ps []problem
	add := func(field string, err error) { ps = append(ps, problem{field, err}) }

	switch {
	case t.Name == "":
		add("name", required("is required"))
	case !namePattern.MatchString(t.Name):
		add("name", invalid("must match %s", namePattern))
	}
	if t.Model == "" {
		add("model", required("is required"))
	}
	if err := checkInterval(t.Interval); err != nil {
		add("interval", err)
	} else if t.Interval <= cfg.Jitter {
		add("interval", invalid("%v must be greater than jitter %v", t.Interval, cfg.Jitter))
	}
	for _, f := range []struct {
		field string
		usd   float64
	}{
		{"price.input", t.Price.Input}, {"price.output", t.Price.Output},
		{"price.cache_read", t.Price.CacheRead}, {"price.cache_write", t.Price.CacheWrite},
	} {
		if f.usd < 0 {
			add(f.field, invalid("must be at least 0"))
		}
	}
	switch peer, ok := all[t.CompareWith]; {
	case t.CompareWith == "":
	case t.CompareWith == t.Name:
		add("compare_with", invalid("cannot compare a target with itself"))
	case !ok:
		add("compare_with", invalid("no target named %q", t.CompareWith))
	case peer.CompareWith != "":
		add("compare_with", invalid("%q is itself compared with %q: compare with a target that has no compare_with",
			peer.Name, peer.CompareWith))
	case peer.Interval != t.Interval:
		add("compare_with", invalid("interval %v differs from %v on %q: both are probed in the same cycle",
			t.Interval, peer.Interval, peer.Name))
	}

	if t.MaxOutputTokens < 0 || t.MaxOutputTokens > maxOutput {
		add("max_output_tokens", invalid("%d is outside 1..%d", t.MaxOutputTokens, maxOutput))
	}
	if t.CacheMarkers && t.Format != "openai" {
		add("cache_markers", invalid("is only sent by format openai"))
	}
	switch {
	case t.ReasoningEffort == "":
	case t.Format != "openai":
		add("reasoning_effort", invalid("is only sent by format openai"))
	case !slices.Contains(reasoningEfforts, t.ReasoningEffort):
		add("reasoning_effort", invalid("%q is not one of %s", t.ReasoningEffort, strings.Join(reasoningEfforts, ", ")))
	}

	if t.Format == "" {
		return append(ps, problem{"format", required("is required")})
	}
	rule, ok := formats[t.Format]
	if !ok {
		return append(ps, problem{"format", invalid("%q is not one of %s", t.Format, strings.Join(formatNames, ", "))})
	}
	switch {
	case rule.needsURL && t.URL == "":
		add("url", required("is required for format %s", t.Format))
	case t.URL != "" && !isHTTPURL(t.URL):
		add("url", invalid("must be an http or https URL with a host"))
	}
	switch {
	case rule.needsKey && t.Key == "":
		add("key", required("is required for format %s", t.Format))
	case rule.noKey && t.Key != "":
		add("key", invalid("is not used by format %s", t.Format))
	}
	if rule.needsRegion && t.Region == "" {
		add("region", required("is required for format %s", t.Format))
	}
	if t.Profile != "" && t.Format != "bedrock" {
		add("profile", invalid("is not used by format %s", t.Format))
	}
	return ps
}

// CheckListen accepts a host:port to listen on, such as 127.0.0.1:9464 or
// :9464; the --listen flag goes through it too.
func CheckListen(addr string) error {
	if _, port, err := net.SplitHostPort(addr); err != nil || port == "" {
		return invalid("%q is not a host:port address", addr)
	}
	return nil
}

func checkInterval(d time.Duration) error {
	if d < minInterval || d > maxInterval {
		return invalid("%v is outside 10s..1h", d)
	}
	return nil
}

// The place rules of a report, from internal/aggregate, which config cannot
// import: internal/agent tests that both agree.
var (
	cityRE    = regexp.MustCompile(`^\p{L}[\p{L} .'-]{0,63}$`)
	countryRE = regexp.MustCompile(`^[A-Z]{2}$`)
)

// ValidCity and ValidCountry are the place rules config applies.
func ValidCity(s string) bool    { return cityRE.MatchString(s) }
func ValidCountry(s string) bool { return countryRE.MatchString(s) }

// isHubURL accepts https, and http only to a loopback host: reports carry
// the agent's token.
func isHubURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return u.Scheme == "http" && (u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback()))
}

func isHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
