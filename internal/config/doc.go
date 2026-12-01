// Package config loads and validates piplon.yaml.
//
// Load reads a file and Parse reads bytes; both return a fully resolved
// *Config: defaults applied, ${VAR} references expanded from the environment,
// per-target intervals inherited from the global one, and every field
// validated. All problems are reported at once, each naming the target and the
// field, for example:
//
//	target anthropic-direct: key: environment variable ANTHROPIC_API_KEY is not set
//
// LoadTargets and ParseTargets keep only the named targets, for piplon
// check --target: the others need no environment variable, and only their
// names are checked.
//
// Errors wrap ErrMissingEnv, ErrRequired or ErrInvalid. Unknown fields are
// rejected so a typo never silently disables a setting.
//
// Only ${VAR} is expanded (never $VAR), and only in string fields: target url,
// model, region, profile and key, notify URLs and store.path. A variable that is unset
// or empty is an error. Keys and webhook URLs are held as Secret, which renders
// as [redacted] in fmt, slog and YAML; error messages never echo user values.
//
// Defaults: scenario standard-v2, interval 5m (10s..1h, overridable per
// target), timeout 30s (1s..5m), jitter 5s (below interval), concurrency 4
// (1..64), budget.daily_usd 5.00 (> 0), store.path ./piplon.db,
// store.retention 90d (>= 1d). serve.listen is empty by default: piplon run
// serves its HTTP endpoints only when it is set, and piplon serve then uses
// DefaultListen (127.0.0.1:9464).
//
// Each target may set price (USD per million tokens: input, output,
// cache_read, cache_write, all >= 0). Without a price block a target gets
// DefaultPrice, deliberately high; inside a block, omitted fields are 0.
// A target may set max_output_tokens (1..4096) to replace the scenario's
// output limit, and, with format openai, reasoning_effort (none, minimal,
// low, medium, high), sent as is: a reasoning model spends its reasoning in
// its output tokens and would otherwise have none left to answer with. Also
// with format openai only, cache_markers: true marks the system prompt and
// the first user turn for prompt caching, for a gateway in front of a
// provider that caches only what is marked.
//
// Warnings lists what is valid but likely a mistake, for piplon run to log
// at start: an openai target compared with an anthropic or bedrock target,
// which always marks its prompt, without cache_markers of its own, whose
// cache misses would then be blamed on the gateway.
//
// A bedrock target takes no key: its AWS credentials come from the default
// chain (environment, shared config and credentials files, SSO, web identity,
// container and instance roles), or from the shared config profile named by
// profile. Only bedrock targets take a profile.
//
// A target may set compare_with to another target's name, typically a
// gateway compared with the direct path to the same model. Both are then
// probed in the same cycle, so the compared target must have the same
// interval and no compare_with of its own, and concurrency must let every
// target of a cycle run at once. Dropped targets still count for these rules.
//
// An ollama target without a url probes OllamaURL (a local Ollama), and
// without a price block it is free, so a local model never hits the budget.
package config
