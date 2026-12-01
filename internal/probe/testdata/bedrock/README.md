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
