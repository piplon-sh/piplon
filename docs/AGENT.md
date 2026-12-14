# What a probe sends to the map

`piplon agent --join` is planned for v0.2 ([ROADMAP.md](ROADMAP.md)) and does not exist yet. This page is its contract: the exact report a probe will push to piplon.sh once an hour, and everything it will never push. The code that checks a report, `internal/aggregate`, exists today, so the hub and the agent can be built against it and this promise cannot drift: a test fails when a field is added to the report without being added here.

## The short version

A report is counts and percentiles for one hour, per public provider and model. It holds no key, no prompt, no answer, no raw sample, no URL, no target name, no cause sentence and no provider error text. Every string in it is either one value from a closed list or checked against a narrow pattern, so there is no free-text field a secret could slip into.

## A report

Schema `piplon.aggregate.v1`. This is the golden report the tests of `internal/aggregate` encode and decode:

<!-- golden: internal/aggregate/testdata/report.golden.json -->
```json
{
  "schema": "piplon.aggregate.v1",
  "agent": {
    "version": "0.2.0",
    "city": "Frankfurt",
    "country": "DE"
  },
  "hour": "2026-12-14T10:00:00Z",
  "targets": [
    {
      "endpoint": "anthropic",
      "model": "claude-sonnet-4-6",
      "scenario": "standard-v2",
      "probes": 12,
      "ok": 10,
      "errors": {
        "overloaded": 2
      },
      "ttft_ms": {
        "p50": 612,
        "p90": 1048
      },
      "cache": {
        "expected": 12,
        "hit": 12
      },
      "incidents": [
        {
          "state": "errors",
          "opened": "2026-12-14T10:23:00Z",
          "closed": "2026-12-14T10:41:00Z"
        }
      ]
    },
    {
      "endpoint": "bedrock",
      "model": "eu.anthropic.claude-sonnet-4-6",
      "region": "eu-central-1",
      "scenario": "standard-v2",
      "probes": 12,
      "ok": 12,
      "ttft_ms": {
        "p50": 704,
        "p90": 931
      },
      "cache": {
        "expected": 12,
        "hit": 11
      }
    }
  ]
}
```

## Every field

| Field | What it is | What it reveals |
|---|---|---|
| `schema` | `piplon.aggregate.v1` | nothing |
| `agent.version` | the piplon version that measured the hour | which release you run |
| `agent.city`, `agent.country` | the place you write in the agent block of your config, a city name and an ISO 3166-1 alpha-2 code; the map shows the city, never more | the city you chose to show; write a larger one if you prefer |
| `hour` | the start of the hour, UTC | when you probe |
| `targets[].endpoint` | the public service called: `anthropic`, `bedrock`, `openai` or `openrouter` | which providers you use |
| `targets[].model` | the model name as the provider knows it | which models you use |
| `targets[].region` | the cloud region, `bedrock` only | which region you use |
| `targets[].scenario` | the scenario id, for example `standard-v2` | nothing beyond the shipped scenario |
| `targets[].probes`, `targets[].ok` | probes sent in the hour, and those whose every turn completed and met its expectation | how often you probe |
| `targets[].errors` | the failed probes by class, each probe once, under the class of its first failed turn | the same, per class |
| `targets[].ttft_ms` | TTFT p50 and p90 in ms, over the probes that got a first content delta; `null` when none did | your latency to the provider |
| `targets[].cache` | of the probes where the scenario expected a prompt cache read, how many read it; `null` when none is expected | nothing beyond the provider's behaviour |
| `targets[].incidents` | the incidents this probe opened or closed in the hour: state, opened, closed (absent while still open), to the second | when the provider failed for you |

The error classes are `auth`, `gone`, `network`, `other`, `overloaded`, `rate_limit`, `reasoning_limit`, `refused`, `rejected`, `server`, `stream_cut`, `timeout`, `tool_call` and `unexpected`. The incident states are those of piplon but `ok`: `cache_miss`, `slow`, `refused`, `errors`, `down` and `gone`. Both lists, and the list of endpoints, may grow within v1; a value is never renamed or removed. Any other change is a new schema.

## What is never sent

- **Keys and tokens.** The agent's own enrolment token travels in the `Authorization` header, never in the report.
- **Prompts, answers and raw samples.** A report has counts and percentiles, never one probe.
- **URLs and hosts.** A target counts only when its host is a known public endpoint. A target behind any other host, an internal vLLM or a private gateway, has no endpoint it can be reported as, and is left out.
- **Your names.** Target names, `compare_with` and notification channels stay on your host. The hub knows a probe by the token it sent the report with, not by a name in it.
- **Cause sentences and provider error text.** A cause can name one of your targets, and an error message can echo part of a request: the report carries the state and the class instead.
- **Private models.** A fine-tuned model (`ft:…`) names an organisation and an ARN names an account: the report is refused if one appears.
- **Costs, budget, prices.** They describe your account, not the provider.

## How the hub reads a report

The hub will call `aggregate.Decode`, the same function the tests use. It refuses a report over 256 KiB, a field it does not know, anything after the report, a time without a zone, and every rule below, all at once with the field that breaks it:

- `hour` is the start of an hour; `agent.city` is letters, spaces, `.`, `'` and `-`; `agent.country` is two upper-case letters.
- 1 to 64 targets, no two with the same endpoint, model, region and scenario.
- `region` is set for `bedrock` and only for it.
- `ok` plus every error count is `probes`; an error count is at least 1.
- `0 <= p50 <= p90 <= 600000`; `0 <= hit <= expected <= probes`.
- At most 16 incidents per target. An open incident opened in the hour; a closed one closed in the hour, after it opened.

The agent will run `Validate` before it sends, so a report the hub would refuse never leaves the host, and `piplon agent --join --dry-run` will print the exact JSON instead of sending it.
