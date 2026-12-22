// Package probe sends scenarios to targets on a schedule and measures what
// comes back.
//
// A Prober runs one scenario against one target and returns a Result with one
// Turn per conversation turn it attempted. Probers never return an error:
// every failure is recorded in the failing Turn (HTTPStatus, ProviderError,
// Error), so a failure is a measurement like any other. Provider adapters
// implement Prober. Turn.InputTokens counts uncached input only; adapters
// normalize providers that include cached tokens in their input count.
//
// Anthropic is the adapter for the Anthropic Messages API. It streams every
// turn, puts prompt-cache markers on the system prompt and the first user
// turn, and replays the real answers as history. Per turn it records TTFT
// from the request being fully written to the first content delta, usage and
// cache tokens, HTTP and provider errors, and a cut stream (closed before
// message_stop). A transport, HTTP or stream failure ends the conversation; an
// answer that misses its expectation does not, so cache reads on later turns
// are still measured. A reply that is a tool call with no text is recorded as
// "tool call instead of text" and ends the conversation. A reply that stops
// with stop_reason "refusal" is recorded as "refused", or "refused: <category>"
// from stop_details.category, never as an empty reply; it ends the
// conversation too. Errors never contain the key: the target's own key, when
// it has at least 8 characters, and anything key-like (sk-, sk-ant-, gsk_,
// xai-, AIza prefixes, and masked fragments such as ****Ab12) are replaced
// with [redacted], in provider messages before they are cut to length and in
// transport errors. A transport error names its cause (DNS, TLS, refused
// connection), never the request URL, whose path may carry a gateway's
// account or token.
//
// OpenAI is the adapter for OpenAI-compatible Chat Completions endpoints
// (OpenAI, OpenRouter, Groq, Together, LiteLLM, vLLM, Ollama's OpenAI API).
// It follows the same turn and stopping rules. Caching is automatic on OpenAI
// itself, so by default it sends no cache markers and the request is the
// plain one. With CacheMarkers, for a gateway in front of a provider that
// caches only what is marked, the system prompt and the first user turn go
// as one text part each, marked cache_control ephemeral, where the anthropic
// adapter puts its markers; every other message stays a string.
// prompt_tokens_details.cached_tokens becomes CacheReadTokens and
// prompt_tokens_details.cache_write_tokens, which a gateway such as
// OpenRouter reports, CacheWriteTokens; both are subtracted from InputTokens,
// since prompt_tokens includes them. usage.cost, the USD a gateway such as
// OpenRouter says the request cost, becomes CostUSD with CostReported set;
// with the user's own provider key (is_byok) it is the gateway's fee alone,
// so cost_details.upstream_inference_cost is added to it. It asks for a final usage
// chunk with stream_options.include_usage, sends no Authorization header when
// the key is empty, and treats a stream without data: [DONE] as cut. A
// finish_reason of "content_filter" is recorded as "refused", followed by the
// filtered categories when the server lists them in content_filter_results.
// Reasoning deltas (reasoning, reasoning_content) are not the first token: an
// application waits for the answer. A stream that stops on finish_reason
// "length" having only reasoned is recorded as "output limit reached while
// reasoning: N of M output tokens", from completion_tokens_details, so a
// reasoning model short of output tokens is not taken for an empty reply.
// Turn.ReasoningLimit reports it.
//
// Bedrock is the adapter for the Amazon Bedrock ConverseStream API, one
// request shape for every model Bedrock serves. It follows the same turn and
// stopping rules, and puts cache points ({"cachePoint":{"type":"default"}})
// where Anthropic puts its cache markers. The model or inference profile ID
// is percent-encoded in the path, colon included, as AWS signs it. A Signer
// authenticates each finished request just before it is sent; without one,
// or when it fails, nothing is sent and the turn records "sign request: …";
// Turn.SigningFailed reports it.
// The answer is an AWS event stream (binary frames with CRC32 checksums),
// read by readEventStream: the first text delta is the first token
// (reasoningContent deltas are not), messageStop gives the stop reason and
// the metadata event after it the usage, cacheReadInputTokens and
// cacheWriteInputTokens included. A stream that ends before messageStop or
// before metadata, or inside a frame, is cut; a frame that fails its checks
// is a transport error. An exception event (throttlingException…) or an
// event-stream error records its name as ProviderError, capitalized like the
// HTTP error (ThrottlingException), which comes from the X-Amzn-ErrorType
// header or the body's __type. A stop reason of guardrail_intervened or
// content_filtered is "refused: <reason>"; max_tokens with only reasoning is
// errReasoningLimit.
//
// An answer with text that stops on the output limit (stop_reason
// "max_tokens" on Anthropic, finish_reason "length" on OpenAI-compatible
// APIs, stopReason "max_tokens" on Bedrock) is judged like any other: when it
// met its expectation it is a success. When it missed it, the turn records
// "output limit reached: N of M output tokens", N written of the M the
// request allowed, instead of a bare missed expectation, and the conversation
// ends, since a cut answer is no history to replay. Turn.OutputLimit reports
// it.
//
// All adapters take MaxOutputTokens, which replaces the scenario's output
// limit, and OpenAI takes ReasoningEffort, sent as reasoning_effort; zero
// values send the scenario's request unchanged. The Budget estimate prices a
// Job at its own MaxOutputTokens.
//
// AWSSigner is the Signer of a configured bedrock target: SigV4 from the AWS
// SDK, with credentials from the shared config profile the target names, or
// else the default chain (environment, shared files, SSO, web identity,
// container and instance roles). Only the signer and the credential chain
// come from the SDK; requests go through piplon's HTTP client. The payload
// hash is the body's SHA-256. Credential errors name no secret and fit on one
// line, AWS access key IDs (AKIA…, ASIA…) redacted like provider keys.
//
// ForTarget returns the adapter for a configured target's format; formats the
// config accepts but no adapter implements yet (google) wrap ErrUnsupported.
// For bedrock it loads the AWS config without fetching anything. A Prober
// that is also a Checker can say before its first probe whether a probe can
// be sent at all: Bedrock.Check retrieves the credentials once, so piplon run
// and piplon check stop at start, in one line per target, rather than fail
// every probe. ollama uses the OpenAI adapter.
//
// Scheduler runs one Job per target until its context is cancelled. A Job
// whose CompareWith names another Job is probed in the same cycle as it: the
// direct Job and every Job compared with it share one tick, one jitter delay
// and one budget reservation, and are sent at the same time, each in its own
// slot. Their Outcomes share Cycle (the direct Job's ProbeID); the direct
// one is reported first, and each other one carries it as Peer. Everything
// below applies to such a cycle as a whole: one skip skips all its Jobs, and
// a probe to confirm probes them all again, so every probe of a compared
// target has its peer, unless shutdown abandoned the peer before it was
// sent. A Job compared with nothing is a cycle of one, with
// no Cycle and no Peer. The Jobs of a cycle must share their Interval, and
// a Job compared with another cannot itself be compared with.
//
//   - a probe at start, then one per Job.Interval;
//   - when Confirm is set and says a probe sent needs confirming, one more
//     probe fires 30 s after it, if that comes before the next regular tick;
//     the regular ticks keep their schedule, and the budget still applies;
//   - each probe waits a random delay in [0, Jitter), then a slot among
//     Concurrency, then runs under Timeout;
//   - a tick that arrives while the previous probe of the same target is
//     still pending is skipped and reported as SkipOverlap;
//   - after the jitter, the cycle reserves its estimated cost in the Budget,
//     before waiting for a slot; if it does not fit, its probes are reported
//     as SkipBudget instead of running. After each probe the reservation is replaced by the actual cost,
//     or kept when a completed turn reported no token usage at all.
//
// Every tick produces exactly one Outcome through Scheduler.Report, except a
// tick abandoned at shutdown before it was sent. Report is
// called from many goroutines. Outcome.Samples converts an Outcome to store rows.
//
// Budget is a daily USD cap that resets at 00:00 UTC. The estimate prices
// every turn as uncached input at the scenario's target size plus maximum
// output, so it errs high; a gateway's reported cost is known only once the
// probe is sent, so the reservation is always this estimate. What a probe
// actually cost is, per turn, the cost the turn reported, else its tokens at
// the target's price. Seed restores the day's spend after a restart;
// SamplesCost prices stored samples for it. A probe charged its estimate for
// lack of usage is priced from its samples alone after a restart.
package probe
