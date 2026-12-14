# Bedrock fixtures

These files are **synthetic**: written by hand from the documented
ConverseStream format, not recorded from a live API. They contain no
credentials, account ids or real request ids.

A ConverseStream answer is a binary AWS event stream, which cannot be written
by hand. Each `.jsonl` file therefore holds one message per line, and the test
server encodes every line into an event-stream frame as it sends it:

- `{"event": "<:event-type>", "payload": {...}}` an event
- `{"exception": "<:exception-type>", "payload": {"message": "..."}}` an exception
- `{"error": "<:error-code>", "message": "<:error-message>"}` an event-stream error

The `p` fields are the random padding Bedrock adds to events; piplon ignores
them.

| File | What it stands for |
|---|---|
| `turn1.jsonl` | turn 1 answers READY in two deltas, writes the prompt cache |
| `turn2.jsonl` | turn 2 answers STILL, reads the prompt cache |
| `turn3.jsonl` | turn 3 answers DONE, reads the prompt cache |
| `wrong_answer.jsonl` | a complete stream whose text fails the turn's expectation |
| `output_limit.jsonl` | the answer is cut by `stopReason: max_tokens` at 20 output tokens before the expected word |
| `output_limit_met.jsonl` | the answer is cut the same way after the expected word |
| `stream_exception.jsonl` | a `throttlingException` in the middle of a stream |
| `stream_error.jsonl` | an event-stream error (`InternalFailure`) in the middle of a stream |
| `stream_cut.jsonl` | a stream that ends without `messageStop` |
| `no_metadata.jsonl` | a stream that ends after `messageStop`, without the usage |
| `tool_use.jsonl` | the model calls a tool instead of answering in text |
| `guardrail.jsonl` | a guardrail replaces the answer: `stopReason: guardrail_intervened` |
| `reasoning_limit.jsonl` | a reasoning model runs out of output tokens before answering |
| `throttling_429.json` | the error body sent with HTTP 429; the test adds `X-Amzn-ErrorType: ThrottlingException` |
| `model_not_ready_429.json` | the same for `ModelNotReadyException` |
| `access_denied_403.json` | an error named only by the body's `__type`, with no header |
| `request_turn1.golden.json` | the exact request body of turn 1 |
| `request_turn3.golden.json` | the exact request body of turn 3, with history |

Regenerate the two golden files with `go test ./internal/probe -run Golden -update`
only when the request format is meant to change.

The event-stream decoder itself is tested on frames built byte by byte in
`eventstream_test.go`. Recorded answers from a real Bedrock endpoint will
check both against real bytes.

## Recorded answers

`recorded/turnN.eventstream` are real ConverseStream answers of
`eu.anthropic.claude-sonnet-4-6` to `standard-v2` (eu-west-1), saved byte for byte by a development tool that is not part of the piplon
binary. Response headers are never saved. A frame cannot be scrubbed without
breaking its checksums, so the tool writes nothing if one holds a provider id
or an ARN, or if any body contains the AWS credentials it signed with. Error
bodies are JSON: their AWS account IDs and caller names (role, user, session)
are replaced.

The tool signs as piplon does: AWS credentials from the default chain, or
from `--profile`. The identity needs `bedrock:InvokeModel` and
`bedrock:InvokeModelWithResponseStream` on the foundation model and the
inference profile, and the account needs access to the model in the region.
One recording costs one real probe, a few cents.

What the recording shows, and the adapter relies on:

- Every frame has three string headers, `:event-type`, `:content-type`
  (`application/json`) and `:message-type` (`event`), as in the synthetic
  fixtures. A text answer has no `contentBlockStart`: `messageStart`, one
  `contentBlockDelta` per piece of text, `contentBlockStop`, `messageStop`,
  then `metadata`.
- Every payload carries `p`, padding of variable length (`abc…`), which the
  adapter ignores.
- Turn 1 writes 1 870 tokens to the cache and turns 2 and 3 read them;
  `inputTokens` (3, 21, 39) leaves them out, as `totalTokens` confirms
  (1 879 = 3 + 6 + 1 870). `usage` also has `cacheReadInputTokenCount` and
  `cacheWriteInputTokenCount`, copies of the fields the adapter reads, and on
  a write `cacheDetails`, the write broken down by TTL
  (`[{"inputTokens":1870,"ttl":"5m"}]`), not an input count.
- `metrics.latencyMs` (625 to 765 ms) is Bedrock's own figure; piplon measures
  TTFT and total itself and does not read it.

```sh
R=eu-west-1 P=piplon-probe
M=eu.anthropic.claude-sonnet-4-6

# Three turns: a cache write, then two cache reads.
go run ./tools/record --format bedrock --region $R --profile $P --model $M

# Errors, saved next to recorded/; the tool prints the error type, which
# comes in a header it does not save.
go run ./tools/record --format bedrock --region $R --profile $P \
  --model anthropic.piplon-no-such-model-v1:0 --save-error model_invalid_400.json
go run ./tools/record --format bedrock --region $R --profile $P \
  --model anthropic.claude-sonnet-4-5-20250929-v1:0 --save-error on_demand_unsupported_400.json
go run ./tools/record --format bedrock --region $R --profile <a profile without bedrock access> \
  --model $M --save-error denied_403.json
```

Recorded on eu-west-1, with the types the tool printed:

| File | Type | What it stands for |
|---|---|---|
| `model_legacy_404.json` | `ResourceNotFoundException` | a model Bedrock marks Legacy, served only to accounts that used it in the last 30 days (`eu.anthropic.claude-sonnet-4-5-20250929-v1:0`, listed ACTIVE by `list-inference-profiles`); the message starts with "Access denied." |
| `use_case_missing_404.json` | `ResourceNotFoundException` | an account that has not submitted Anthropic's use case form (`eu.anthropic.claude-sonnet-4-6`): the model exists, so not gone; turn 1 answered and turn 2 got this |
| `model_not_available_403.json` | `AccessDeniedException` | a model the account is not entitled to (`eu.` and `global.anthropic.claude-sonnet-5-5`), although `get-foundation-model-availability` reports it AVAILABLE and AUTHORIZED; the message points to AWS Sales |
| `temperature_deprecated_400.json` | `ValidationException` | `temperature` sent to a model that no longer takes it (`eu.anthropic.claude-sonnet-5-5`, before standard-v2 dropped it) |

`go test ./internal/probe -run BedrockRecorded` replays them; each case is
skipped until its file exists. The success replay also checks that
`inputTokens` leaves out the tokens read from the cache, as the adapter
assumes, and the error replays that each message holds what `analyze` looks
for to tell a retired model from a request to fix.
