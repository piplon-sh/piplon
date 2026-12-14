# Anthropic fixtures

These files are **synthetic**: written by hand from the documented Messages API
streaming format, not recorded from a live API. They contain no keys, account
ids or real message ids. Real answers live
next to them in `recorded/`, see below.

| File | What it stands for |
|---|---|
| `turn1.sse` | turn 1 answers READY in two deltas, writes the prompt cache |
| `turn2.sse` | turn 2 answers STILL, reads the prompt cache |
| `turn3.sse` | turn 3 answers DONE, reads the prompt cache |
| `wrong_answer.sse` | a complete stream whose text fails the turn's expectation |
| `output_limit.sse` | the answer is cut by `stop_reason: max_tokens` at 20 output tokens before the expected word |
| `output_limit_met.sse` | the answer is cut the same way after the expected word |
| `stream_error.sse` | an `error` event (overloaded) in the middle of a stream |
| `tool_use.sse` | the model calls a tool instead of answering in text |
| `stream_cut.sse` | a stream that ends without `message_stop` |
| `refusal_bio.sse` | **recorded**, not synthetic: claude-sonnet-4-5 refusing the earlier random-word padding. No content block at all; `message_delta` carries `stop_reason: refusal` and `stop_details` with `type: refusal` and `category: bio` |
| `overloaded_529.json` | the error body returned with HTTP 529 |
| `request_turn1.golden.json` | the exact request body of turn 1 |
| `request_turn3.golden.json` | the exact request body of turn 3, with history |

Regenerate the two golden files with `go test ./internal/probe -run Golden -update`
only when the request format is meant to change.

## Recorded answers

`recorded/turnN.sse` are real streamed answers of `claude-haiku-5-5` to
`standard-v2`: turn 1 writes 1 992 tokens to the prompt cache, turns 2 and 3
read them back, and no output token goes to thinking. They are saved by a
development tool that is not part of the piplon binary. Response headers are
never saved, provider ids are replaced with `…scrubbed`, and the tool writes
nothing if a turn fails or a body contains the key. One recording costs one
real probe, a few cents:

```sh
ANTHROPIC_API_KEY=... go run ./tools/record --format anthropic --model claude-haiku-5-5
```

The replay test (`go test ./internal/probe -run Recorded`) is skipped until
recordings exist. It checks what any real success must show and logs the
numbers rather than pinning them.
