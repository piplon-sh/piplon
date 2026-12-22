# Configuration

piplon reads one YAML file, `piplon.yaml` by default (`-c` to choose another). This page lists every field it accepts. A test checks that the list matches the code, field for field, and that the defaults below are the ones piplon applies.

The smallest config probes one local model, with no key and no cost:

```yaml
targets:
  - name: local
    format: ollama
    model: llama3.2
```

A fuller one, with a direct target, a gateway compared with it and a Bedrock target, is [`examples/piplon.yaml`](../examples/piplon.yaml).

## Start with piplon init

`piplon init` writes `piplon.yaml` (`-c` to choose another path) with a target for each key it finds in the environment, and prints what to run next:

| Found in the environment | Target written |
|---|---|
| `ANTHROPIC_API_KEY` | `anthropic-direct`: `claude-haiku-5-5` on the Anthropic API, with its price |
| `OPENROUTER_API_KEY` | `openrouter`: `anthropic/claude-haiku-5.5` with `cache_markers: true`, and `compare_with: anthropic-direct` when the Anthropic key is set too; priced as `claude-haiku-5-5` on the Anthropic API |
| AWS credentials (`AWS_PROFILE`, `AWS_ACCESS_KEY_ID`, a web identity or a container role) and an EU region in `AWS_REGION` or `AWS_DEFAULT_REGION` | `bedrock-<region>`: the EU inference profile `eu.anthropic.claude-sonnet-4-6`, every 15 minutes, with its price, the same in every EU region |

These are the targets piplon has real recordings of, and tests keep them so: `anthropic-direct` and the Bedrock target are the ones in [`examples/piplon.yaml`](../examples/piplon.yaml); `openrouter` is the one in OpenRouter's recording, whose `usage.cost` on each turn is what its `price` block gives for the same tokens. A target piplon cannot write active stays in the file, commented out: uncomment it once its variables are set.

- **Values are never written**: the file names each key as `${VAR}`. Nothing under `~/.aws` is read.
- **An existing file is never overwritten**: `piplon init` exits 1 and leaves it as it was.
- **OpenAI** stays commented out, even with `OPENAI_API_KEY` set, until piplon has a recording of OpenAI's API.
- **Bedrock outside the EU** stays commented out: the inference profile written is an EU one. The model must be enabled for the account; `piplon check` says so if it is not.
- **With no key found**, every target is commented out and `piplon init` lists the variables to set. It exits 0; the file does not load until a target is uncommented.

### In a terminal, piplon init asks

When its input and its output are both a terminal, `piplon init` first asks, in this order:

1. Which of the three targets above to probe, those whose keys it found already chosen (Enter keeps them), and for Bedrock without an EU region found, which EU region. Each comes with the one model piplon has a recording of.
2. Whether to compare `openrouter` with `anthropic-direct`, when both are chosen.
3. A gateway of your own, OpenAI-compatible: its URL (empty for none), the variable holding its key, the model's name at the gateway, and whether to compare it with `anthropic-direct`, which adds `cache_markers: true`. It is written as the target `gateway`.
4. Where to send alerts, `slack`, `discord`, `webhook` or none, and the variable holding its URL.

It asks for no key, only variable names, and asks again when an answer looks like anything else. It refuses a URL with credentials in it, and stops at once if the file exists. It then writes the same file as without questions, the targets not chosen commented out, plus the gateway and the alerts, and offers to run `piplon check` once. In CI or through a pipe, it asks nothing.

Without a config, `piplon run`, `piplon check` and `piplon serve` say to run `piplon init`.

## How piplon reads it

- **Environment variables.** `${VAR}` is replaced by the variable's value in these fields only: a target's `url`, `model`, `region`, `profile` and `key`, the three `notify` URLs, and `store.path`. Only the `${VAR}` form is read, never `$VAR`. A variable that is unset or empty is an error: piplon never probes with an empty key.
- **Unknown fields are refused**, so a typo never silently turns a setting off.
- **Every problem is reported at once**, each naming the target and the field:

  ```
  target anthropic-direct: key: environment variable ANTHROPIC_API_KEY is not set
  ```

- **Keys and webhook URLs are secrets.** piplon never logs them, never stores them, and replaces them with `[redacted]` wherever a config is printed back.
- `piplon check --target NAME` reads only the named targets: the others need no environment variable, and only their names are checked.

## Reference

Durations use Go units (`90s`, `5m`, `1h`). Prices are in USD per million tokens.

| Field | Type | Default | Rules |
|---|---|---|---|
| `scenario` | name | `standard-v2` | a shipped scenario; `piplon scenario show` prints it |
| `interval` | duration | `5m` | 10s to 1h; how often each target is probed |
| `timeout` | duration | `30s` | 1s to 5m; bounds one whole probe, all turns |
| `jitter` | duration | `5s` | at least 0 and below `interval`; a random delay before each probe, to spread the load |
| `concurrency` | integer | `4` | 1 to 64; probes in flight at once; at least the number of targets in one `compare_with` cycle |
| `budget.daily_usd` | number | `5.00` | greater than 0; probing stops for the day once the estimated spend reaches it |
| `targets[].name` | text | required | unique; lower case letters, digits, `.`, `_` and `-`, starting with a letter or a digit, up to 63 characters; it labels metrics |
| `targets[].format` | name | required | `anthropic`, `openai`, `ollama` or `bedrock`; `google` is accepted but `piplon run` refuses it until its adapter exists; see [Formats](#formats) |
| `targets[].url` | URL | depends on the format | an http or https URL with a host |
| `targets[].model` | text | required | the model or, on Bedrock, the inference profile ID |
| `targets[].key` | secret | none | the API key, usually `${VAR}`; see [Formats](#formats) |
| `targets[].region` | text | none | the AWS region, `bedrock` only and required there |
| `targets[].profile` | text | none | a profile of the shared AWS config, `bedrock` only; without it, the default AWS credential chain |
| `targets[].interval` | duration | the global `interval` | 10s to 1h, and greater than `jitter` |
| `targets[].compare_with` | name | none | another target, probed in the same cycle; see [Comparing a gateway](#comparing-a-gateway) |
| `targets[].price.input` | number | depends on the format | at least 0; uncached input |
| `targets[].price.output` | number | depends on the format | at least 0 |
| `targets[].price.cache_read` | number | depends on the format | at least 0 |
| `targets[].price.cache_write` | number | depends on the format | at least 0 |
| `targets[].reasoning_effort` | name | none | `openai` only: `none`, `minimal`, `low`, `medium` or `high`, sent as `reasoning_effort` |
| `targets[].cache_markers` | true or false | `false` | `openai` only: marks the prompt for caching; see [Comparing a gateway](#comparing-a-gateway) |
| `targets[].max_output_tokens` | integer | the scenario's limit (20) | up to 4096; replaces the scenario's output limit, for a reasoning model that needs room to answer |
| `notify.slack` | secret URL | none | a Slack incoming webhook |
| `notify.discord` | secret URL | none | a Discord webhook |
| `notify.webhook` | secret URL | none | any endpoint that takes a `piplon.incident.v1` JSON POST |
| `store.path` | path | `./piplon.db` | the SQLite file, created if missing |
| `store.retention` | duration or days | `90d` | at least 1 day; samples older than this are deleted; whole days are written `90d` |
| `serve.listen` | host:port | none | when set, `piplon run` also serves `/metrics`, `/healthz`, `/readyz` and the dashboard there; see [Serving](#serving) |
| `agent.city` | text | none | for `piplon agent` only: the city the map shows; letters, spaces, `.`, `'` and `-`, up to 64; set with `agent.country`, or neither for the hub to detect both. See [Joining the map](#joining-the-map) |
| `agent.country` | code | none | for `piplon agent` only: ISO 3166-1 alpha-2, upper case, such as `DE` |
| `agent.hub` | URL | `https://piplon.sh` | where `piplon agent` sends its reports; https, or http to a loopback host for a hub run locally |
| `agent.token_file` | path | `piplon-agent.token` next to `store.path` | the token `piplon agent --join` got from the hub, written once with mode 0600 |

## Formats

| Format | `url` | `key` | `region` | Notes |
|---|---|---|---|---|
| `anthropic` | required | required | not used | the Anthropic Messages API, streamed, with prompt-cache markers |
| `openai` | required, including the version (`https://api.openai.com/v1`) | optional | not used | any OpenAI-compatible Chat Completions endpoint: OpenAI, a gateway, vLLM; without a key no `Authorization` header is sent |
| `ollama` | optional, `http://localhost:11434/v1` by default | optional | not used | Ollama's OpenAI-compatible API; free unless it has a `price` block |
| `bedrock` | optional, for a VPC endpoint; the regional endpoint by default | **refused** | required | Amazon Bedrock ConverseStream, signed with AWS credentials from `profile` or the default chain |
| `google` | required | required | not used | not probed yet: `piplon run` and `piplon check` refuse it |

A `bedrock` target takes no `key`: its credentials come from the AWS chain (environment, shared config and credentials files, SSO, web identity, container and instance roles), or from the profile named by `profile`. `piplon run` and `piplon check` retrieve them once at start and stop, in one line per target, if they cannot.

## Prices and budget

Without a `price` block, a target is priced at a deliberately high default, so a missing price overestimates the cost rather than overspends: `input: 3.00`, `output: 15.00`, `cache_read: 0.30`, `cache_write: 3.75`. An `ollama` target without one is free, so a local model never stops at the budget. Inside a `price` block, a field left out is 0.

The budget counts what each probe cost, and reserves a high estimate at these prices before each probe is sent. A gateway that reports what a request cost, as OpenRouter does in `usage.cost`, is counted at that figure, gateway fees included, and its `price` block then only sizes the reservation; any other target is counted at its price. When the day's spend would pass `budget.daily_usd`, probes are skipped until 00:00 UTC and reported as a budget skip, never as an outage.

## Comparing a gateway

`compare_with` names the target a gateway is compared with, usually the direct path to the same model. Both are then probed in the same cycle, and the gateway's probable causes say which hop is at fault; when the provider fails on both paths, only the direct target's incident is notified, and the gateway's is notified once it fails on its own; the README's [Direct vs gateway](../README.md#direct-vs-gateway) shows what they say. piplon refuses:

- a target compared with itself, or with a name that is not a target;
- a target compared with one that is itself compared with another;
- a different `interval` on the two targets;
- a `concurrency` below the number of targets probed in one cycle.

`cache_markers: true` belongs on an `openai` target that is a gateway in front of a provider that caches only what is marked, such as Anthropic models: the system prompt and the first user turn are then sent marked `cache_control: {type: ephemeral}`. Leave it off for OpenAI itself and for any server that does not accept it.

At start, `piplon run` logs a warning, and goes on, for an `openai` target compared with an `anthropic` or `bedrock` target without `cache_markers`:

```
target gw: compared with direct, which marks the prompt for caching, but sends no cache markers: set cache_markers: true, or its cache misses will not be the gateway's
```

## Serving

`serve.listen` is empty by default: `piplon run` then serves nothing. Set it, for example to `127.0.0.1:9464`, or `:9464` in a container, and `piplon run` serves `/metrics`, `/healthz`, `/readyz` and the dashboard itself, with no second process.

`piplon serve` reads the same store and serves the same endpoints on its own. It listens on `--listen`, else `serve.listen`, else `127.0.0.1:9464`: loopback by default, on purpose.

## Joining the map

`piplon agent` probes exactly as `piplon run` does and, once an hour, sends the map on piplon.sh the counts and percentiles of the hour that ended. [AGENT.md](AGENT.md) lists every field it sends, and what it never sends: no key, prompt, answer, URL or target name. With your targets in the config, join once and leave it running:

```sh
piplon agent --join      # ask the hub for a token, keep it, then probe and send
piplon agent --dry-run   # later: print the report of the last hour, send nothing
```

The hub finds the city and country of the host from the address it joins from, and the agent keeps them next to its token. To show another city, a larger one or the one of a host behind a VPN, set it beside your targets before joining:

```yaml
targets:
  - name: anthropic-direct
    format: anthropic
    url: https://api.anthropic.com
    model: claude-haiku-5-5
    key: ${ANTHROPIC_API_KEY}
agent:
  city: Falkenstein
  country: DE
```

The hub checks that this country is the one the host connects from. When it is not, the probe still joins and reports, but the map leaves it out until the maintainers verify it: open an issue that says why, a VPN or a host abroad for instance.

Only targets of a public endpoint are reported: the Anthropic API, OpenAI, OpenRouter and Bedrock. A target behind any other host stays on your machine. The token is kept in `agent.token_file`; a host that has it runs `piplon agent` without `--join`. A report the hub cannot take is retried every 5 minutes, and an agent that was stopped sends the hours it missed, up to a day. The map shows a new probe after 24 hours of reports.

## Settled choices

These were decided on purpose; they are not oversights.

- `budget.daily_usd: 0` is refused. It does not mean "no limit".
- A `key` on a `bedrock` target is refused: its credentials come from the AWS chain, and an API key there is not supported.
- `openai` and `ollama` targets may have no `key`, for a local server.
- `jitter` is a duration, not a percentage, and stays below `interval`.
- An `ollama` target defaults to the local Ollama URL, and is free without a `price` block, so piplon can be tried with no key and no cost.
- `serve.listen` is off by default, and `piplon serve` listens on loopback by default.
- `profile` is accepted on `bedrock` targets only.
