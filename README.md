<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/piplon-mark-light-256.png">
    <img src="assets/piplon-mark-dark-256.png" width="72" alt="">
  </picture>
</p>

<h1 align="center">piplon</h1>

<p align="center">
  Independent blackbox probe for LLM provider APIs.<br>
  <em>It measures what your users actually get, not what the status page says.</em>
</p>

<p align="center">
  <a href="https://github.com/piplon-sh/piplon/actions/workflows/ci.yml"><img src="https://github.com/piplon-sh/piplon/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/piplon-sh/piplon/releases"><img src="https://img.shields.io/github/v/release/piplon-sh/piplon?include_prereleases" alt="Release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-blue" alt="License"></a>
</p>

---

> **Status: pre-alpha, v0.1.1.** The config and the outputs may still change between minor versions. Watch the repo or follow [@piplon_sh](https://x.com/piplon_sh) for the next release.

## The problem

You run production on LLM APIs, often through a gateway. When "the AI is slow", you find out from users. The provider's status page is green. You cannot tell whether it is the provider, the region, the gateway, or your prompt cache silently missing and tripling your bill.

## What piplon does

On a fixed interval (every 5 minutes by default), from wherever it runs, piplon sends the **same real request** (a 3-turn conversation with tools, streamed) to every provider, model, region and path you configure, and records what came back:

- **time to first token**, total latency, and throughput when replies are long enough to time
- **errors**: 429, 529, throttling, 5xx, timeouts
- **cut streams** and truncated answers
- **prompt-cache hits vs misses** on turns 2 and 3
- **model deprecations**: a model that answered yesterday and 404s today
- **direct vs gateway**: the same request down both paths, side by side

It learns a baseline per hour and weekday, opens and closes incidents, and tells you on Slack, Discord or a webhook, with the probable cause.

```
$ piplon run

piplon 0.1.0 · standard-v2 · 3 targets · every 5m · 0.0527 of 5.00 USD today

TARGET                   STATE       TTFT p50  ERR 1h  CACHE  LAST      NOTE
anthropic-direct         ok          412 ms    0.0 %   hit    3 s ago
↳ anthropic-via-gateway  cache_miss  751 ms    0.0 %   miss   3 s ago   +339 ms · direct hit
bedrock-eu-west-1        errors      690 ms    25.0 %  -      41 s ago  turn 2: ThrottlingException: Too many requests
```

The first probe sets STATE, so a bad key shows as `down` at once; after that STATE changes only when three probes in a row agree, to open as well as to close, and until then NOTE shows the state on its way, such as `errors 1/3`. After a hard failure (`gone`, `down`, `errors`, `refused`) the next probes follow 30 s apart instead of waiting for the interval, until three in a row confirm it or one comes back ok, so at a 5-minute interval an outage is confirmed in about a minute. `slow` and `cache_miss` are judged against what the target usually does at that hour and weekday, so they appear after 24 h of history. On a terminal the table redraws every second; on a narrow one NOTE, then LAST, are hidden, LAST first when a target is compared (see [Direct vs gateway](#direct-vs-gateway)). Anywhere else (systemd, Docker, a pipe) `piplon run` writes one JSON log line per probe instead. A Claude Haiku 5.5 probe costs about 0.0003 USD when it writes the prompt cache and 0.00007 USD when it reads it.

## Install

With Homebrew, on macOS or Linux:

```sh
brew install --cask piplon-sh/tap/piplon
```

Naming the cask in full is what makes Homebrew trust it: `brew install --cask piplon` alone needs `brew trust --cask piplon-sh/tap/piplon` first. piplon is a cask since 0.2.0, so it needs no Command Line Tools. If you installed 0.1 with Homebrew, run `brew uninstall --formula piplon` first: with the formula still there, Homebrew installs the cask but keeps the 0.1 binary on your PATH.

As a container image, for linux/amd64 and linux/arm64:

```sh
docker pull ghcr.io/piplon-sh/piplon:0.1.1
```

As a binary for Linux or macOS, amd64 or arm64, from the [releases page](https://github.com/piplon-sh/piplon/releases). Each archive can be checked against the release's signed checksums, with [cosign](https://docs.sigstore.dev/cosign/system_config/installation/); here for macOS on Apple silicon:

```sh
curl -LO https://github.com/piplon-sh/piplon/releases/download/v0.1.1/piplon_0.1.1_darwin_arm64.tar.gz
curl -LO https://github.com/piplon-sh/piplon/releases/download/v0.1.1/checksums.txt
curl -LO https://github.com/piplon-sh/piplon/releases/download/v0.1.1/checksums.txt.sig
curl -LO https://github.com/piplon-sh/piplon/releases/download/v0.1.1/checksums.txt.pem
cosign verify-blob \
  --certificate-identity-regexp '^https://github\.com/piplon-sh/piplon/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --signature checksums.txt.sig --certificate checksums.txt.pem checksums.txt
shasum -a 256 --ignore-missing -c checksums.txt   # Linux: sha256sum --ignore-missing -c checksums.txt
tar xzf piplon_0.1.1_darwin_arm64.tar.gz piplon && ./piplon version
```

An archive downloaded with a browser is quarantined by macOS, which then refuses to run `piplon`: the binary is not notarized by Apple. After checking it as above, lift the quarantine with `xattr -d com.apple.quarantine piplon`. `curl` and Homebrew do not set it.

The container images are not signed: [SECURITY.md](SECURITY.md) says what the signature covers.

From source, with Go 1.26 or later:

```sh
go install github.com/piplon-sh/piplon/cmd/piplon@latest
```

Then write a config with `piplon init`: see the [Quick start](#quick-start). To run piplon as a service, with systemd, Docker or Kubernetes, see [docs/RUNNING.md](docs/RUNNING.md).

## Quick start

```sh
piplon init    # write piplon.yaml for the keys in your environment
piplon check   # probe each target once
piplon run     # probe on a schedule
```

`piplon init` writes a target for each key it finds: `ANTHROPIC_API_KEY`, `OPENROUTER_API_KEY` (compared with the Anthropic target when both are set) and, for Bedrock, AWS credentials with an EU `AWS_REGION`. In a terminal it first asks which targets to probe, a gateway of your own to compare with the direct path, and where to send alerts. The file names the variables, never their values, and an existing file is never overwritten: [docs/CONFIG.md](docs/CONFIG.md#start-with-piplon-init) says what it writes. With the container image, write `piplon.yaml` where piplon is installed, or by hand, and mount it as [docs/RUNNING.md](docs/RUNNING.md#docker) shows.

A fuller config, with a gateway of your own, is [`examples/piplon.yaml`](examples/piplon.yaml): copy it, then edit the targets. Every field, its default and its limits are in [docs/CONFIG.md](docs/CONFIG.md).

```yaml
# piplon.yaml
scenario: standard-v2
interval: 5m           # default for every target; 10s to 1h, your call
budget:
  daily_usd: 5.00      # circuit breaker: probing stops when reached
targets:
  - name: anthropic-direct
    format: anthropic
    url: https://api.anthropic.com
    model: claude-haiku-5-5
    key: ${ANTHROPIC_API_KEY}
    price: {input: 0.10, output: 0.50, cache_read: 0.01, cache_write: 0.125}  # USD per Mtok
  - name: anthropic-via-gateway
    format: openai
    url: https://litellm.internal/v1
    model: claude-haiku-5-5
    key: ${LITELLM_KEY}
    compare_with: anthropic-direct   # same request, same cycle: what the gateway changes
    cache_markers: true              # mark the prompt for caching, as anthropic-direct does
    price: {input: 0.10, output: 0.50, cache_read: 0.01, cache_write: 0.125}
  - name: bedrock-eu-west-1
    format: bedrock
    region: eu-west-1
    model: eu.anthropic.claude-sonnet-4-6   # an inference profile ID
    profile: piplon-probe  # optional: a profile of ~/.aws/config, else the default AWS chain
    interval: 15m        # per-target override: probe this one less often
    price: {input: 3.30, output: 16.50, cache_read: 0.33, cache_write: 4.125}  # USD per Mtok, the EU profile: 10 % over global
notify:
  slack: ${SLACK_WEBHOOK}
```

```sh
piplon run                 # probe forever, print a live table, store in ./piplon.db
piplon serve               # local dashboard + /metrics for Prometheus
piplon check --max-ttft 2s # one shot, exit 1 on failure. For CI and pre-deploy gates
```

## Direct vs gateway

Most production traffic reaches a model through a gateway. To see what the gateway changes, give its target `compare_with: <direct target>`, as `anthropic-via-gateway` does in the example. piplon then sends the same request down both paths in the same cycle: one tick, one jitter delay, one budget reservation, both requests sent at once, so a difference is the gateway's, not the clock's. The compared target needs the same interval as its direct target and no `compare_with` of its own, and `concurrency` must let both run at once; piplon refuses the config otherwise.

The gateway keeps its own state, what its users get. Its probable cause says which hop is at fault:

| In the same cycle | Probable cause of the gateway |
|---|---|
| the direct path reads the prompt cache, the gateway does not | the gateway drops the prompt-cache markers or rewrites the prompt; it is `cache_miss` at once, without waiting for 24 h of history |
| neither reads a cache the gateway usually reads | the provider did not cache on the direct path either |
| only the gateway fails | only the gateway path fails, followed by the gateway's own error |
| both fail | the provider fails on the direct path too, naming the direct target's open incident |
| only the gateway is slow | the gateway adds so many ms over the direct path, and how many it usually adds |
| both are slow | the provider is slow on the direct path too |

When both paths fail, both open an incident, the gateway's naming the direct one's; a single alert for the two is [#63](https://github.com/piplon-sh/piplon/issues/63).

**Cache markers through a gateway.** The `anthropic` and `bedrock` targets mark the prompt for caching. An `openai`-format gateway in front of a provider that caches only what is marked, such as Anthropic models behind LiteLLM or OpenRouter, needs the same markers, or it misses the cache whatever the gateway does. Set `cache_markers: true` on that target: the system prompt and the first user turn then go as text parts marked `cache_control: {type: ephemeral}`, where the `anthropic` target puts its markers. A recording through OpenRouter shows them going through: turn 1 writes 1 992 tokens to the cache, turns 2 and 3 read them, as on the direct path. Leave it off for OpenAI itself, which caches without markers, and for any server that does not accept them; it is refused on any format but `openai`. At start, `piplon run` warns about an `openai` target compared with an `anthropic` or `bedrock` one without it:

```
target anthropic-via-gateway: compared with anthropic-direct, which marks the prompt for caching, but sends no cache markers: set cache_markers: true, or its cache misses will not be the gateway's
```

**Where it shows.** In the `piplon run` table the gateway sits under its direct target, marked `↳`, and NOTE says what their shared cycles of the last hour show: the TTFT it adds (`+339 ms`), the cycles only one side failed (`gateway only: 3 of 12`), and a cache the direct path read more often (`direct hit`). `piplon check` groups its text output the same way. The local dashboard adds a **Direct vs gateway** card with the TTFT p50 overhead, the errors on one side only and the cache share on each side over the last hour; `/api/v1/targets` adds a `compare` object to the gateway; Prometheus gets `piplon_compare_ttft_overhead_seconds{target, compare_with}`.

## What it costs

Probes are real requests, so they cost tokens. Measured over 24 hours on 7 and 8 December 2026, with `standard-v2` every 5 minutes (the default) on Claude Haiku 5.5, 294 probes per target, a target costs about **0.02 USD per day**:

| Target | USD per day | Checked against |
|---|---|---|
| Anthropic API, direct | 0.021 | the token counts the Anthropic Console shows for the same key: equal within 0.3 %, the difference being one `piplon check`, which piplon does not store |
| Through OpenRouter | 0.024 | the spend OpenRouter shows for the same key: 0.0249 USD over the two days, within 2 % of piplon's own estimate |

It is that low because about 1 990 of the 2 000 or so input tokens of each turn are a prefix read from the prompt cache, at a tenth of the input price. On the direct path each read restarts the cache's 5-minute lifetime, so at a 5-minute interval it never expired in 24 hours: no cache write at all. Through OpenRouter the same requests wrote the cache 15 times in 294 probes, which is most of its extra cost.

Other intervals were not measured. Computed from the same token counts at Anthropic's list prices for Claude Haiku 5.5, a target costs about 0.03 to 0.06 USD per day every 15 minutes, where the cache can expire between probes, and about 0.11 USD every 60 s. Without prompt caching, for example through a gateway that drops cache markers, it costs up to 0.18 USD per day every 5 minutes and 0.88 USD every 60 s. Amazon Bedrock and other platforms set their own prices: check them on their pricing pages. The example's Bedrock price is Claude Sonnet 4.6 through the `eu.` inference profile, read from AWS's price list on 22 December 2026: the same in every EU region, and 10 % over the global profile.

A Haiku-class model is enough to watch availability, latency and prompt caching: the recording shows Claude Haiku 5.5 reading the cache on turns 2 and 3. A target that never cached shows its cache as `n/a`, not as a miss. Everything that drives cost is yours to set: the interval globally and per target, the scenario, the number of targets, and the budget cap.

`budget.daily_usd` is a circuit breaker, not a forecast. When the estimated daily spend reaches it, piplon stops probing and reports that as its own state rather than overspending. The default of 5.00 USD per day covers the example above with a wide margin: piplon counts about 0.95 USD per day for it, about 0.91 of it for the Bedrock target, a Sonnet-class model probed every 15 minutes, where the prompt cache expires between probes and is written again each time (computed from its recording's token counts at its price, not measured). Set `price` on each target, in USD per million tokens (for Claude Haiku 5.5 on the Anthropic API, `price: {input: 0.10, output: 0.50, cache_read: 0.01, cache_write: 0.125}`), so the estimate matches what you pay: without it, piplon assumes Sonnet-class prices.

## Outputs

piplon does not come with its own dashboard product. It feeds the tools you already run.

- **Prometheus**: `/metrics` endpoint, scrape it with Prometheus, VictoriaMetrics, Grafana Agent, Datadog, New Relic, anything that speaks the format
- **JSON logs**: one line per probe, pipe them into Loki, Elastic, Splunk, CloudWatch, or `jq`
- **Webhook**: every incident opening, update and close as a JSON POST (`piplon.incident.v1`), so a custom system or a workflow engine can react; delivery is at least once, so deduplicate on its `id`
- **SQLite**: every sample is a row in a file you own; query it with `sqlite3`, DuckDB, a notebook, or your own script
- **Notifications**: Slack, Discord, generic webhook
- **Terminal and local dashboard**: `run` and `serve`, when you want to look without wiring anything

If your stack is not in that list and it can read Prometheus, JSON or a webhook, it is covered. Every output, field by field and as piplon writes it, is in [docs/OUTPUTS.md](docs/OUTPUTS.md).

## Planned

None of this exists yet; it is the plan, in [docs/ROADMAP.md](docs/ROADMAP.md), and may change.

- **Windows binaries**, once piplon is tested on Windows, before v0.3.
- **A Helm chart**.
- **More notification channels**: email and PagerDuty.
- **More providers**: Google Gemini ([#66](https://github.com/piplon-sh/piplon/issues/66)).
- **OpenTelemetry export** (OTLP) and a Grafana dashboard, in v0.3.
- **The public map**: piplon.sh, a world map of probes, provider reliability and incidents, in v0.2. `piplon agent --join` already sends it hourly aggregates, never keys, prompts or raw samples ([docs/AGENT.md](docs/AGENT.md)); the map itself is not online yet.

## Roadmap

See [docs/ROADMAP.md](docs/ROADMAP.md) and [docs/ENGINEERING.md](docs/ENGINEERING.md). Short version: v0.1 is the probe, the store, the alerts and the CI check. v0.2 makes every number measured or checked, and brings the public map and community probes. v0.3 adds depth: model mismatch, cache expiry, deprecations, more scenarios.

## Contributing

Issues and PRs welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) first; it is short. Questions go in [Discussions](https://github.com/piplon-sh/piplon/discussions).

## License

Apache-2.0. See [LICENSE](LICENSE).
