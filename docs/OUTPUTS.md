# Outputs

Everything piplon writes, what each field means, and what it looks like. Every example on this page is a golden file that piplon's own tests draw with the code that draws it in production, and a test fails when this page and those files differ: what you see here is what piplon writes.

## `piplon run`

### On a terminal

`piplon run` redraws a table every second:

<!-- golden: cmd/piplon/testdata/run_screen.golden.txt -->
```text
piplon dev · standard-v2 · 5 targets · every 5m · 0.0124 of 5.00 USD today

TARGET                   STATE       TTFT p50  ERR 1h   CACHE  LAST      NOTE
anthropic-direct         ok          412 ms    0.0 %    hit    3 s ago
↳ anthropic-openrouter   ok          530 ms    25.0 %   hit    3 s ago   +118 ms · gateway only: 3 …
↳ anthropic-via-gateway  cache_miss  751 ms    0.0 %    miss   3 s ago   +339 ms · direct hit
bedrock-eu-west-1        ok          690 ms    0.0 %    hit    2 m ago
openai-direct            down        -         100.0 %  -      41 s ago  turn 1: http 401: authenti…
```

The header gives the version, the scenario, how many targets, the interval, and the day's spend against `budget.daily_usd`. Then, per target:

| Column | What it shows |
|---|---|
| TARGET | the target's name; a target compared with another (`compare_with`) sits under it, marked `↳` |
| STATE | `ok`, `cache_miss`, `slow`, `refused`, `errors`, `down` or `gone`, after three probes in a row agree; `budget` while the day's budget stops probing; `…` before the first probe |
| TTFT p50 | the median time to first token over the last hour |
| ERR 1h | the share of the last hour's probes that failed; a refusal is not counted as an error |
| CACHE | the latest probe: `hit` when turns 2 and 3 read the prompt cache, `miss` when they did not, `n/a` for a target that read no cache all hour, `-` when unknown |
| LAST | how long ago the latest probe started |
| NOTE | why the target is not ok, or the state it may be moving to (`errors 1/3`); for a compared target, what the last hour of shared cycles shows: the TTFT it adds, the cycles only one side failed, a cache the direct path read more often |

On a narrow terminal NOTE, then LAST, are hidden; when a target is compared, LAST goes first, so its comparison stays.

### Logs

Anywhere else (systemd, Docker, a pipe), `piplon run` writes one JSON line per probe instead of the table, here for a probe that passed, one that failed and one the budget skipped:

<!-- golden: cmd/piplon/testdata/log_lines.golden.txt -->
```json
{"time":"2026-11-03T09:00:00.000000000Z","level":"INFO","msg":"probe done","target":"anthropic-direct","scenario":"standard-v2","probe_id":"anthropic-direct-1793696400000000000","turns":3,"expect_ok":true,"ttft_ms":412,"cost_usd":0.0003,"cost_reported":false}
{"time":"2026-11-03T09:00:00.000000000Z","level":"WARN","msg":"probe failed","target":"openai-direct","scenario":"standard-v2","probe_id":"openai-direct-1793696400000000000","turns":1,"expect_ok":false,"ttft_ms":0,"cost_usd":0,"cost_reported":false,"turn":1,"http_status":401,"err":"http 401: invalid_api_key: Incorrect API key provided"}
{"time":"2026-11-03T09:00:00.000000000Z","level":"WARN","msg":"probe skipped","target":"bedrock-eu-west-1","scenario":"standard-v2","reason":"budget"}
```

`probe done` and `probe failed` carry the probe's ID, its turns, whether every answer met its expectation, the TTFT of turn 1, what the probe cost, and `cost_reported`: true when the gateway reported what every turn cost (OpenRouter's `usage.cost`), false when the cost was priced from the tokens at the target's `price`; `probe failed` adds the failing turn, its HTTP status (0 when no answer came) and the error. `probe skipped` gives the reason, `budget` or `overlap`. State changes and incident events are logged too. Keys never appear in a log.

## `piplon check`

`piplon check` probes every target once and exits `0` when every target passed, `1` when a threshold was crossed, and `2` when the pass could not be judged (config, flags, a format piplon cannot probe, an interruption). Its text output:

<!-- golden: cmd/piplon/testdata/check.golden.txt -->
```text
piplon check · standard-v2 · 3 targets · max TTFT 2s · cache required

TARGET             RESULT  STATE  TTFT p50  CACHE  COST        NOTE
anthropic-direct   pass    ok     390 ms    hit    0.0071 USD
anthropic-gateway  FAIL    ok     2840 ms   hit    0.0071 USD  TTFT 2840 ms above 2000 ms
openai-direct      FAIL    down   -         -      0.0000 USD  the key was rejected · turn 1: http 401: authentication_error: invalid x-api-key

2 of 3 targets failed · 0.0142 USD · exit 1
```

With `--json`, the same pass as a `piplon.check.v1` document: the thresholds, the verdict, the cost, and per target its state, cause, TTFT, cache, cost, attempts, failures and every turn. `cost_reported` says whether a target's `cost_usd` is what its gateway reported for every turn or was priced, at least in part, from tokens; each turn's `reported_cost_usd` is the gateway's figure, null when it gave none.

<details>
<summary>The JSON document</summary>

<!-- golden: cmd/piplon/testdata/check.golden.json -->
```json
{
  "schema": "piplon.check.v1",
  "scenario": "standard-v2",
  "started_at": "2026-11-03T09:10:00Z",
  "finished_at": "2026-11-03T09:10:04Z",
  "thresholds": {
    "max_ttft_seconds": 2,
    "max_errors": 0,
    "require_cache": true,
    "retries": 0
  },
  "passed": false,
  "exit_code": 1,
  "cost_usd": 0.0142,
  "targets": [
    {
      "name": "anthropic-direct",
      "format": "anthropic",
      "model": "claude-haiku-5-5",
      "passed": true,
      "state": "ok",
      "cause": null,
      "detail": null,
      "ttft_seconds": 0.39,
      "cache": "hit",
      "cost_usd": 0.0071,
      "cost_reported": false,
      "attempts": 1,
      "failures": [],
      "turns": [
        {
          "turn": 1,
          "http_status": 200,
          "ttft_seconds": 0.412,
          "total_seconds": 0.712,
          "input_tokens": 10,
          "output_tokens": 3,
          "cache_read_tokens": 0,
          "cache_write_tokens": 0,
          "stream_cut": false,
          "expect_ok": true,
          "reported_cost_usd": null,
          "error": null
        },
        {
          "turn": 2,
          "http_status": 200,
          "ttft_seconds": 0.38,
          "total_seconds": 0.68,
          "input_tokens": 10,
          "output_tokens": 3,
          "cache_read_tokens": 1990,
          "cache_write_tokens": 0,
          "stream_cut": false,
          "expect_ok": true,
          "reported_cost_usd": null,
          "error": null
        },
        {
          "turn": 3,
          "http_status": 200,
          "ttft_seconds": 0.39,
          "total_seconds": 0.69,
          "input_tokens": 10,
          "output_tokens": 3,
          "cache_read_tokens": 1990,
          "cache_write_tokens": 0,
          "stream_cut": false,
          "expect_ok": true,
          "reported_cost_usd": null,
          "error": null
        }
      ]
    },
    {
      "name": "anthropic-gateway",
      "format": "anthropic",
      "model": "claude-haiku-5-5",
      "passed": false,
      "state": "ok",
      "cause": null,
      "detail": null,
      "ttft_seconds": 2.84,
      "cache": "hit",
      "cost_usd": 0.0071,
      "cost_reported": false,
      "attempts": 1,
      "failures": [
        "TTFT 2840 ms above 2000 ms"
      ],
      "turns": [
        {
          "turn": 1,
          "http_status": 200,
          "ttft_seconds": 2.84,
          "total_seconds": 3.14,
          "input_tokens": 10,
          "output_tokens": 3,
          "cache_read_tokens": 0,
          "cache_write_tokens": 0,
          "stream_cut": false,
          "expect_ok": true,
          "reported_cost_usd": null,
          "error": null
        },
        {
          "turn": 2,
          "http_status": 200,
          "ttft_seconds": 2.7,
          "total_seconds": 3,
          "input_tokens": 10,
          "output_tokens": 3,
          "cache_read_tokens": 1990,
          "cache_write_tokens": 0,
          "stream_cut": false,
          "expect_ok": true,
          "reported_cost_usd": null,
          "error": null
        },
        {
          "turn": 3,
          "http_status": 200,
          "ttft_seconds": 2.9,
          "total_seconds": 3.2,
          "input_tokens": 10,
          "output_tokens": 3,
          "cache_read_tokens": 1990,
          "cache_write_tokens": 0,
          "stream_cut": false,
          "expect_ok": true,
          "reported_cost_usd": null,
          "error": null
        }
      ]
    },
    {
      "name": "openai-direct",
      "format": "anthropic",
      "model": "claude-haiku-5-5",
      "passed": false,
      "state": "down",
      "cause": "the key was rejected: check its value, its permissions and the account's billing",
      "detail": "turn 1: http 401: authentication_error: invalid x-api-key",
      "ttft_seconds": null,
      "cache": null,
      "cost_usd": 0,
      "cost_reported": false,
      "attempts": 1,
      "failures": [
        "down: the key was rejected"
      ],
      "turns": [
        {
          "turn": 1,
          "http_status": 401,
          "ttft_seconds": null,
          "total_seconds": 0.183,
          "input_tokens": 0,
          "output_tokens": 0,
          "cache_read_tokens": 0,
          "cache_write_tokens": 0,
          "stream_cut": false,
          "expect_ok": false,
          "reported_cost_usd": null,
          "error": "http 401: authentication_error: invalid x-api-key"
        }
      ]
    }
  ]
}
```

</details>

## `piplon serve`

`piplon serve` reads the store and serves, by default on `127.0.0.1:9464` (see [CONFIG.md](CONFIG.md) for `serve.listen`):

- `/`: the dashboard, rendered on the server and refreshed every 10 s: a banner naming each target not ok with its probable cause, the targets table, a Direct vs gateway card when the config has `compare_with`, and the incidents of the last 7 days. Nothing is loaded from elsewhere.
- `/healthz`: 200 while the process runs.
- `/readyz`: 200 when the store is readable, 503 otherwise.
- `/metrics`: Prometheus, below.
- `/api/v1/targets` and `/api/v1/incidents`: JSON, below.

### JSON API

The v1 contract only grows: fields are added, never renamed, removed or retyped, and every field is present, `null` when it has no value. Times are RFC 3339 in UTC. `/api/v1/targets`, with a gateway compared with its direct target:

<!-- golden: internal/serve/testdata/api_targets_compare.golden.json -->
```json
{
  "api_version": "v1",
  "generated_at": "2026-11-03T09:30:00Z",
  "budget": {
    "daily_usd": 5,
    "spent_today_usd": 0.126495
  },
  "targets": [
    {
      "name": "d",
      "format": "anthropic",
      "model": "claude-haiku-5-5",
      "scenario": "standard-v2",
      "state": "ok",
      "since": "2026-11-03T09:00:00Z",
      "cause": null,
      "incident_id": null,
      "last_probe": {
        "at": "2026-11-03T09:20:00Z",
        "state": "ok",
        "detail": null
      },
      "last_hour": {
        "probes": 4,
        "error_ratio": 0,
        "ttft_p50_seconds": 0.4,
        "cache": "hit"
      },
      "compare": null
    },
    {
      "name": "g",
      "format": "openai",
      "model": "claude-haiku-5-5",
      "scenario": "standard-v2",
      "state": "cache_miss",
      "since": "2026-11-03T09:15:00Z",
      "cause": "the gateway drops the prompt-cache markers or rewrites the prompt: d read the cache in the same cycle",
      "incident_id": null,
      "last_probe": {
        "at": "2026-11-03T09:20:00Z",
        "state": "errors",
        "detail": "turn 2: http 529: overloaded_error: Overloaded"
      },
      "last_hour": {
        "probes": 4,
        "error_ratio": 0.25,
        "ttft_p50_seconds": 0.65,
        "cache": null
      },
      "compare": {
        "with": "d",
        "cycles": 4,
        "ttft_overhead_p50_seconds": 0.25,
        "gateway_only_errors": 1,
        "direct_only_errors": 0,
        "direct_cache_ratio": 1,
        "gateway_cache_ratio": 0
      }
    }
  ]
}
```

`/api/v1/incidents` lists the incidents open at `?since=` or after (an RFC 3339 time or a duration such as `24h` or `7d`; 7 days by default), newest first; `?state=open` keeps the open ones:

<!-- golden: internal/serve/testdata/api_incidents_open.golden.json -->
```json
{
  "api_version": "v1",
  "generated_at": "2026-11-03T09:10:12Z",
  "since": "2026-10-27T09:10:12Z",
  "incidents": [
    {
      "id": 4,
      "target": "b",
      "scenario": "standard-v2",
      "status": "open",
      "state": "down",
      "cause": "the key was rejected: check its value, its permissions and the account's billing",
      "detail": "turn 1: http 401: invalid x-api-key",
      "opened_at": "2026-11-03T08:48:00Z",
      "updated_at": "2026-11-03T08:48:00Z",
      "closed_at": null,
      "close_cause": null,
      "duration_seconds": 1332
    }
  ]
}
```

A bad parameter is a 400 and an unreadable store a 503, both as `{"error": "..."}`. No response contains a key or a target's URL.

### Prometheus

Counters and histograms follow the probes stored since the previous scrape; gauges are reread from the store on every scrape. Labels are `target` and `scenario`, plus:

| Series | Type | What it counts |
|---|---|---|
| `piplon_probes_total{result}` | counter | probes, `ok` when every turn completed and met its expectation, else `failed` |
| `piplon_responses_total{turn, code}` | counter | turns by HTTP status, `none` when no HTTP answer came |
| `piplon_stream_cuts_total{turn}` | counter | turns whose stream closed before its end |
| `piplon_refusals_total{turn}` | counter | turns the model declined to answer |
| `piplon_cache_turns_total{result}` | counter | completed turns expected to read the cache, `hit` or `miss` |
| `piplon_tokens_total{kind}` | counter | tokens by kind: `input` (uncached), `output`, `cache_read`, `cache_write` |
| `piplon_ttft_seconds{turn}` | histogram | time to first token |
| `piplon_turn_duration_seconds{turn}` | histogram | time to the end of the turn |
| `piplon_last_probe_timestamp_seconds` | gauge | when the latest probe started |
| `piplon_last_probe_success` | gauge | 1 when the latest probe passed, else 0 |
| `piplon_target_state{state}` | gauge | 1 for the target's current state, 0 for every other |
| `piplon_target_state_since_seconds` | gauge | when the current state began |
| `piplon_incident_open{state}` | gauge | 1 per open incident |
| `piplon_notifications{channel, status}` | gauge | notifications `pending`, `delivered` or `abandoned`, by channel; no `target` label |
| `piplon_notification_oldest_pending_seconds{channel}` | gauge | age of the oldest notification not delivered yet |
| `piplon_budget_daily_usd`, `piplon_budget_spent_usd` | gauge | the budget and the day's spend; no labels |
| `piplon_build_info{version}` | gauge | always 1 |
| `piplon_compare_ttft_overhead_seconds{target, compare_with}` | gauge | for a target compared with another, the median over the last hour of its probe TTFT minus the other's in the same cycle; no `scenario` label |

No label carries an error message or an incident ID, so the number of series stays bounded. The Go runtime and process series are exported too.

<details>
<summary>A scrape, piplon series only</summary>

<!-- golden: internal/serve/testdata/metrics.golden.txt -->
```text
# HELP piplon_budget_daily_usd The daily probing budget, budget.daily_usd.
# TYPE piplon_budget_daily_usd gauge
piplon_budget_daily_usd 5
# HELP piplon_budget_spent_usd What stored probes cost since 00:00 UTC.
# TYPE piplon_budget_spent_usd gauge
piplon_budget_spent_usd 0.058801
# HELP piplon_build_info Always 1, labelled with the piplon version.
# TYPE piplon_build_info gauge
piplon_build_info{version="test"} 1
# HELP piplon_cache_turns_total Completed turns expected to read the prompt cache, by result.
# TYPE piplon_cache_turns_total counter
piplon_cache_turns_total{result="hit",scenario="standard-v2",target="a"} 3
# HELP piplon_incident_open 1 for each open incident, labelled with its state.
# TYPE piplon_incident_open gauge
piplon_incident_open{scenario="standard-v2",state="down",target="b"} 1
# HELP piplon_last_probe_success 1 when every turn of the target's latest probe completed and met its expectation, else 0.
# TYPE piplon_last_probe_success gauge
piplon_last_probe_success{scenario="standard-v2",target="a"} 0
piplon_last_probe_success{scenario="standard-v2",target="b"} 0
# HELP piplon_last_probe_timestamp_seconds When the target's latest probe started, in Unix seconds.
# TYPE piplon_last_probe_timestamp_seconds gauge
piplon_last_probe_timestamp_seconds{scenario="standard-v2",target="a"} 1.79369664e+09
piplon_last_probe_timestamp_seconds{scenario="standard-v2",target="b"} 1.79369658e+09
# HELP piplon_notification_oldest_pending_seconds Age of the oldest notification not delivered yet, 0 when none is pending.
# TYPE piplon_notification_oldest_pending_seconds gauge
piplon_notification_oldest_pending_seconds{channel="slack"} 0
piplon_notification_oldest_pending_seconds{channel="webhook"} 900
# HELP piplon_notifications Notifications in the outbox, by channel and status.
# TYPE piplon_notifications gauge
piplon_notifications{channel="slack",status="abandoned"} 0
piplon_notifications{channel="slack",status="delivered"} 1
piplon_notifications{channel="slack",status="pending"} 0
piplon_notifications{channel="webhook",status="abandoned"} 0
piplon_notifications{channel="webhook",status="delivered"} 0
piplon_notifications{channel="webhook",status="pending"} 1
# HELP piplon_probes_total Probes completed, by result: ok when every turn completed and met its expectation.
# TYPE piplon_probes_total counter
piplon_probes_total{result="failed",scenario="standard-v2",target="a"} 2
piplon_probes_total{result="failed",scenario="standard-v2",target="b"} 2
piplon_probes_total{result="ok",scenario="standard-v2",target="a"} 1
# HELP piplon_refusals_total Turns the model declined to answer.
# TYPE piplon_refusals_total counter
piplon_refusals_total{scenario="standard-v2",target="a",turn="2"} 1
# HELP piplon_responses_total Turns by HTTP status of the answer, none when no HTTP answer arrived.
# TYPE piplon_responses_total counter
piplon_responses_total{code="200",scenario="standard-v2",target="a",turn="1"} 3
piplon_responses_total{code="200",scenario="standard-v2",target="a",turn="2"} 3
piplon_responses_total{code="200",scenario="standard-v2",target="a",turn="3"} 2
piplon_responses_total{code="401",scenario="standard-v2",target="b",turn="1"} 1
piplon_responses_total{code="none",scenario="standard-v2",target="b",turn="1"} 1
# HELP piplon_stream_cuts_total Turns whose stream closed before its end.
# TYPE piplon_stream_cuts_total counter
piplon_stream_cuts_total{scenario="standard-v2",target="a",turn="3"} 1
# HELP piplon_target_state 1 for the target's current state, 0 for the others, as piplon run judges it after hysteresis.
# TYPE piplon_target_state gauge
piplon_target_state{scenario="standard-v2",state="cache_miss",target="a"} 0
piplon_target_state{scenario="standard-v2",state="cache_miss",target="b"} 0
piplon_target_state{scenario="standard-v2",state="down",target="a"} 0
piplon_target_state{scenario="standard-v2",state="down",target="b"} 1
piplon_target_state{scenario="standard-v2",state="errors",target="a"} 0
piplon_target_state{scenario="standard-v2",state="errors",target="b"} 0
piplon_target_state{scenario="standard-v2",state="gone",target="a"} 0
piplon_target_state{scenario="standard-v2",state="gone",target="b"} 0
piplon_target_state{scenario="standard-v2",state="ok",target="a"} 1
piplon_target_state{scenario="standard-v2",state="ok",target="b"} 0
piplon_target_state{scenario="standard-v2",state="refused",target="a"} 0
piplon_target_state{scenario="standard-v2",state="refused",target="b"} 0
piplon_target_state{scenario="standard-v2",state="slow",target="a"} 0
piplon_target_state{scenario="standard-v2",state="slow",target="b"} 0
# HELP piplon_target_state_since_seconds When the target's current state began, in Unix seconds.
# TYPE piplon_target_state_since_seconds gauge
piplon_target_state_since_seconds{scenario="standard-v2",target="a"} 1.7936928e+09
piplon_target_state_since_seconds{scenario="standard-v2",target="b"} 1.79369568e+09
# HELP piplon_tokens_total Tokens reported by the provider, by kind; input counts uncached input only.
# TYPE piplon_tokens_total counter
piplon_tokens_total{kind="cache_read",scenario="standard-v2",target="a"} 7600
piplon_tokens_total{kind="cache_read",scenario="standard-v2",target="b"} 0
piplon_tokens_total{kind="cache_write",scenario="standard-v2",target="a"} 5700
piplon_tokens_total{kind="cache_write",scenario="standard-v2",target="b"} 3800
piplon_tokens_total{kind="input",scenario="standard-v2",target="a"} 6500
piplon_tokens_total{kind="input",scenario="standard-v2",target="b"} 4000
piplon_tokens_total{kind="output",scenario="standard-v2",target="a"} 24
piplon_tokens_total{kind="output",scenario="standard-v2",target="b"} 3
# HELP piplon_ttft_seconds Time from the request being written to the first content delta.
# TYPE piplon_ttft_seconds histogram
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="0.1"} 0
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="0.25"} 0
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="0.5"} 3
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="1"} 3
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="2"} 3
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="4"} 3
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="8"} 3
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="15"} 3
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="30"} 3
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="+Inf"} 3
piplon_ttft_seconds_sum{scenario="standard-v2",target="a",turn="1"} 1.2000000000000002
piplon_ttft_seconds_count{scenario="standard-v2",target="a",turn="1"} 3
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="0.1"} 0
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="0.25"} 0
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="0.5"} 3
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="1"} 3
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="2"} 3
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="4"} 3
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="8"} 3
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="15"} 3
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="30"} 3
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="+Inf"} 3
piplon_ttft_seconds_sum{scenario="standard-v2",target="a",turn="2"} 1.2000000000000002
piplon_ttft_seconds_count{scenario="standard-v2",target="a",turn="2"} 3
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="0.1"} 0
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="0.25"} 0
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="0.5"} 2
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="1"} 2
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="2"} 2
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="4"} 2
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="8"} 2
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="15"} 2
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="30"} 2
piplon_ttft_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="+Inf"} 2
piplon_ttft_seconds_sum{scenario="standard-v2",target="a",turn="3"} 0.8
piplon_ttft_seconds_count{scenario="standard-v2",target="a",turn="3"} 2
# HELP piplon_turn_duration_seconds Time from the request being written to the end of the turn.
# TYPE piplon_turn_duration_seconds histogram
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="0.25"} 0
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="0.5"} 0
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="1"} 3
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="2"} 3
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="4"} 3
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="8"} 3
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="15"} 3
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="30"} 3
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="60"} 3
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="1",le="+Inf"} 3
piplon_turn_duration_seconds_sum{scenario="standard-v2",target="a",turn="1"} 2.7
piplon_turn_duration_seconds_count{scenario="standard-v2",target="a",turn="1"} 3
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="0.25"} 0
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="0.5"} 0
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="1"} 3
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="2"} 3
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="4"} 3
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="8"} 3
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="15"} 3
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="30"} 3
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="60"} 3
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="2",le="+Inf"} 3
piplon_turn_duration_seconds_sum{scenario="standard-v2",target="a",turn="2"} 2.7
piplon_turn_duration_seconds_count{scenario="standard-v2",target="a",turn="2"} 3
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="0.25"} 0
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="0.5"} 0
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="1"} 2
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="2"} 2
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="4"} 2
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="8"} 2
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="15"} 2
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="30"} 2
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="60"} 2
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="a",turn="3",le="+Inf"} 2
piplon_turn_duration_seconds_sum{scenario="standard-v2",target="a",turn="3"} 1.8
piplon_turn_duration_seconds_count{scenario="standard-v2",target="a",turn="3"} 2
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="b",turn="1",le="0.25"} 0
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="b",turn="1",le="0.5"} 0
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="b",turn="1",le="1"} 1
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="b",turn="1",le="2"} 1
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="b",turn="1",le="4"} 1
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="b",turn="1",le="8"} 1
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="b",turn="1",le="15"} 1
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="b",turn="1",le="30"} 2
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="b",turn="1",le="60"} 2
piplon_turn_duration_seconds_bucket{scenario="standard-v2",target="b",turn="1",le="+Inf"} 2
piplon_turn_duration_seconds_sum{scenario="standard-v2",target="b",turn="1"} 30.9
piplon_turn_duration_seconds_count{scenario="standard-v2",target="b",turn="1"} 2
```

</details>

## Notifications

Each incident event, opened, updated (its state changed) or closed, is sent to every channel of `notify`. A closed incident says whether it was resolved, or closed without resolution, for example when its target left the config. Delivery is at least once: a crash between a send and its record sends it again.

The webhook receives a `piplon.incident.v1` document, indented here; its `id` is stable across retries, so deduplicate on it:

<!-- golden: internal/notify/testdata/webhook_opened.golden.json -->
```json
{
  "version": "piplon.incident.v1",
  "id": 7,
  "event": "opened",
  "at": "2026-11-03T09:02:00Z",
  "text": "piplon · anthropic-direct is down\nProbable cause: the key was rejected: check its value, its permissions and the account's billing\nMeasured: turn 1: http 401: authentication_error: invalid x-api-key\nIncident #12 · standard-v2 · opened 2026-11-03 09:02 UTC",
  "incident": {
    "id": 12,
    "target": "anthropic-direct",
    "scenario": "standard-v2",
    "state": "down",
    "cause": "the key was rejected: check its value, its permissions and the account's billing",
    "detail": "turn 1: http 401: authentication_error: invalid x-api-key",
    "opened": "2026-11-03T09:02:00Z",
    "updated": "2026-11-03T09:02:00Z",
    "closed": null,
    "close_cause": "",
    "resolved": false
  }
}
```

Slack and Discord get the same information, laid out for each: the state's colour, a title, the probable cause, what was measured, and a footer with the incident number, scenario and time. Slack's `fallback` is the plain text above. Discord gets one embed and no message text, and mentions are disabled, so an `@everyone` quoted in a provider's error never pings anyone.

## The store

Every probe turn is a row of the `samples` table in the SQLite file `store.path`, kept for `store.retention`. Durations are in microseconds (`ttft_us`, `total_us`; `ttft_us` is NULL when no token came), times in UTC milliseconds (`ts_ms`). `probe_id` groups the turns of one probe and `cycle` the probes of a target and the targets compared with it. Incidents are in the `incidents` table, never deleted.

```sql
-- TTFT p50 per target over the last 24 hours, turn 1 only
SELECT target, ttft_us / 1000 AS ttft_ms
FROM samples
WHERE turn = 1 AND ttft_us IS NOT NULL AND ts_ms > (strftime('%s', 'now') - 86400) * 1000
ORDER BY target, ttft_ms;
```

```sh
sqlite3 -readonly piplon.db < query.sql
```

## `piplon version`

`piplon -v` and `piplon --version` print the version alone:

<!-- golden: internal/version/testdata/version_flag.golden.txt -->
```text
piplon 0.1.0
```

`piplon version` prints the full line a bug report asks for: the version, the commit, the commit date and the platform.

<!-- golden: internal/version/testdata/version.golden.txt -->
```text
piplon 0.1.0 (ad4aca5) 2026-12-02T12:56:05Z darwin/arm64
```

A binary built with `go install …@v0.1.0` knows its version but not its commit or date, which show as `none` and `unknown`; a build from a git checkout knows all three.
