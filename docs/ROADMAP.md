# Roadmap

Weeks are rough. This is a direction, not a promise.

Rule: ship something runnable every two weeks. An item is done when it is merged, tested, documented, and demoable in ten seconds.

## v0.1: the probe (shipped)

Goal: a stranger installs piplon, points it at two providers and a gateway, and within two minutes sees a table, a Prometheus endpoint, and gets a Slack message when a key is wrong.

Released as `v0.1.0` and `v0.1.1` on 2 December 2026.

### Week 1: foundations
- [x] Repo hygiene: CI, lint, release pipeline, templates
- [x] `cmd/piplon` with cobra: `version`, `run`, `scenario show`
- [x] `internal/config`: load `piplon.yaml`, `${VAR}` expansion, validation with precise errors
- [x] `internal/scenario`: parse the scenario file, typed struct, golden test (`standard-v2`, which replaced `standard-v1`)
- [x] `internal/store`: SQLite open/migrate, `samples` table, insert + query, retention job

### Week 2: the probe
- [x] `internal/probe`: Probe interface, scheduler with jitter and concurrency limit, budget estimator
- [x] Adapters: `anthropic` (Messages API, streaming), `openai` (chat completions, streaming; covers OpenAI, OpenRouter, Groq, Together, LiteLLM, vLLM, Ollama-OpenAI)
- [x] Measurements: TTFT (first content delta), tokens/s, total, status, provider error code, stream cut detection, cache fields on turns 2-3
- [x] Replay tests from recorded fixtures, no network in tests
- [x] `piplon run` prints a live table (lipgloss)

### Week 3: cache, analysis, alerts
- [x] `compare_with`: direct vs gateway diff on cache and TTFT
- [x] `internal/analyze`: baseline per target × hour × weekday (needs 24 h; hard failures alert immediately), states `ok | slow | errors | down | cache_miss | gone`, incident open/close with hysteresis (3 samples), probable-cause strings
- [x] `internal/notify`: Slack, Discord and a generic webhook, each incident event queued once per channel
- [x] Adapter: `bedrock` (SigV4, converse-stream)

### Week 4: v0.1 release
- [x] `piplon serve`: `/metrics`, `/healthz`, `/readyz`, `/api/v1/targets`, `/api/v1/incidents`, minimal HTML dashboard (server-rendered, htmx)
- [x] `piplon check`: one-shot, thresholds, exit codes, JSON output: the CI gate
- [x] `piplon init`: writes a `piplon.yaml` for the keys found in the environment
- [x] Docs: README, `docs/CONFIG.md`, `docs/OUTPUTS.md`, `docs/RUNNING.md` (laptop, systemd, Docker, Kubernetes Deployment + ServiceMonitor)
- [x] Release: goreleaser, Homebrew tap `piplon-sh/homebrew-tap`, cosign, SBOM, container image on GHCR

## v0.2: numbers you can trust, and the map

Goal: every number piplon shows is measured, explained or checked, never assumed, and piplon.sh shows those numbers from probes around the world.

### Numbers you can trust

Each item ends with something a reader sees in ten seconds: a figure, a table line, an alert.

- [x] Measured costs: a day of real probing replaces the computed costs in the README
- [x] Check the Bedrock price of `eu.anthropic.claude-sonnet-4-6` on the AWS pricing page ([#81](https://github.com/piplon-sh/piplon/issues/81))
- [x] Read the cost a gateway returns (`usage.cost`) instead of estimating it ([#75](https://github.com/piplon-sh/piplon/issues/75))
- [x] Say when an answer stopped on the output token limit ([#103](https://github.com/piplon-sh/piplon/issues/103))
- [x] One alert when a direct target and its gateway fail together ([#63](https://github.com/piplon-sh/piplon/issues/63))
- [x] Interactive `piplon init` ([#92](https://github.com/piplon-sh/piplon/issues/92))
- [x] Release pipeline: release notes after an `-rc` tag ([#91](https://github.com/piplon-sh/piplon/issues/91))
- [ ] Release pipeline: `homebrew_casks` instead of `brews` ([#93](https://github.com/piplon-sh/piplon/issues/93))

### The map

piplon.sh shows a world map with 3 official probes and the first community probes. The numbers above are checked first, so the map shows numbers already trusted. What a probe sends is fixed before the code that sends it.

- [x] The report a probe sends, `piplon.aggregate.v1`: no keys, no prompts, no raw samples ([AGENT.md](AGENT.md))
- [x] `piplon agent --join`: outbound-only push of hourly aggregates (no keys, no prompts, no raw samples), token enrolment, city label, detected by the hub when not set
- [x] Central: a Cloudflare Worker with D1 ([hub/](../hub/)), ingest API, one report per probe and hour, abuse limits, country check at enrolment
- [x] piplon.sh: map, provider table with 90-day bars, incidents, weekly reliability ranking, open dataset (CSV + JSON, CC-BY-4.0)
- [ ] 3 official probes: Nuremberg is running; Ashburn and Singapore to come (≈5 €/month VPS each)
- [ ] Sponsors button, Open Collective, "sponsor a probe city"
- [ ] light-v1 scenario: 1 turn, ~300 tokens, availability and latency only, about 1 USD/month per target on a Haiku-class model every 15 min

## v0.3: depth

- [ ] Alert when the served model differs from the requested one ([#102](https://github.com/piplon-sh/piplon/issues/102))
- [ ] Measure what an expired prompt cache costs: a cache TTL scenario ([#101](https://github.com/piplon-sh/piplon/issues/101))
- [ ] Deprecation watch: model list diffing per provider, "sunset in N days" in the table
- [ ] More scenarios: `long-context-v1`, `tools-heavy-v1`, `vision-v1`; scenario versioning rules documented
- [ ] OTLP export, Grafana dashboard JSON in `contrib/`
- [ ] Helm chart in `piplon-sh/charts`
- [ ] Hosted option design doc (team alerts, retention, SSO): the first thing that could be paid; code stays Apache-2.0

## Not yet scheduled

- [ ] Email and PagerDuty notifications ([#53](https://github.com/piplon-sh/piplon/issues/53), [#52](https://github.com/piplon-sh/piplon/issues/52))
- [ ] Adapter: `google` (Gemini generateContent stream) ([#66](https://github.com/piplon-sh/piplon/issues/66))

## Explicitly not planned

- A gateway, a router, a cache, a proxy of any kind
- Model quality evaluation
- A JavaScript SPA dashboard
- Windows as a first-class target before v0.3 (no binaries until it is tested)
