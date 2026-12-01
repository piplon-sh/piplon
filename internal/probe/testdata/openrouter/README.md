# OpenRouter fixtures

Real answers from OpenRouter, an OpenAI-format gateway, to
`anthropic/claude-haiku-5.5`, replayed through the openai adapter with
`cache_markers: true`. They are **recorded**, not synthetic, by a development
tool that is not part of the piplon binary: response headers are never saved,
provider ids (`gen-`) are replaced with `gen-scrubbed`, and the tool writes
nothing if a body contains the key.

| File | What it stands for |
|---|---|
| `recorded/turnN.sse` | the three turns of `standard-v2`, all served by the provider OpenRouter names "Claude Platform on AWS" |

What the recording shows:

- **The cache markers go through.** Turn 1 writes 1 992 tokens to the cache,
  turns 2 and 3 read them: the same counts as a direct call to the Anthropic
  API (`../anthropic/recorded`).
- **Writes have their own field.** OpenRouter reports them in
  `usage.prompt_tokens_details.cache_write_tokens`, next to `cached_tokens`
  for reads, and `prompt_tokens` includes both. The adapter reads both and
  leaves them out of the input tokens.
- **OpenRouter returns what each turn cost.** `usage.cost` (and
  `usage.cost_details`) is the price OpenRouter charged, in USD:
  0.0002514, 0.00002462 and 0.00002662 here. piplon does not read it yet; it
  prices tokens itself.
- `completion_tokens_details.reasoning_tokens` is 0: no output token goes to
  thinking.

One recording costs one real probe, a fraction of a cent. With an OpenRouter
key in `OPENROUTER_API_KEY`:

```sh
go run ./tools/record --format openai --url https://openrouter.ai/api/v1 \
  --key-env OPENROUTER_API_KEY --model anthropic/claude-haiku-5.5 \
  --cache-markers --out internal/probe/testdata/openrouter/recorded
```

OpenRouter may route a request to another provider (Anthropic, Bedrock,
Vertex): check in its activity log that the three turns went to the same one,
or the cache may miss for that reason alone.

The replay test (`go test ./internal/probe -run OpenRouterRecorded`) checks
what any real success must show, that turn 1 reports its cache write, and
that turns 2 and 3 read the cache.
