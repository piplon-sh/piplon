// Package analyze learns what a target's probes usually look like and, from
// there, which state the target is in.
//
// Learn builds a Baseline from a target's samples over the last Window (28
// days). Samples are grouped into probes by ProbeID; only probes of the given
// scenario count, so a new scenario version is never compared with an old
// one. A probe is healthy when every turn completed and met its expectation;
// its TTFT is the median of its turns. Its cache is known when a turn from
// the scenario's first cache turn completed, and a hit when all of those read
// the cache.
//
// A Baseline holds Stats per weekday and hour of the day in UTC, per hour on
// any weekday, and for the whole window: healthy probe count, TTFT p50 and
// p95, and the share of probes that read the cache. Baseline.At picks the
// narrowest of the three with at least 20 healthy probes, and reports nothing
// until the target's oldest probe in the window is MinHistory (24 h) old.
//
// Classify judges one probe into a Verdict: a State, a detail naming the
// failing turn or the figure behind a learned state, and the cache result
// (hit, miss or -). Failures need no baseline and rank gone (404, model not
// found, and on Bedrock ResourceNotFoundException, a Legacy model included,
// or a ValidationException for an invalid model identifier or a model past
// its end of life; never Bedrock's 404 for an account without Anthropic's
// use case form, where the model exists), down (turn 1 got no answer), errors (a later turn failed, any
// answer missed its expectation, or a reasoning model ran out of output tokens
// before answering, or an answer was cut by the output limit before it met
// its expectation, both of which are answers, so never down), then refused (the model declined: its own
// state, neither errors nor down). A probe with no failure is slow when its
// TTFT exceeds both the usual p95 and 1.5 times the usual p50, else
// cache_miss when it missed the cache on a target that usually read it in at
// least 80 % of probes. A target that never reads the cache is never a miss.
// Without a baseline neither learned state is given. TTFT is the probe TTFT
// these use: the median of its turns.
//
// Every non-ok Verdict carries a probable cause, one sentence an operator can
// act on. A provider error whose name says the cause decides first, before the
// state and the HTTP status, its message deciding where Bedrock uses one name
// for several situations: throttling, a model not ready, access denied by IAM,
// an account still being verified or a model the account is not entitled to,
// AWS credentials rejected or expired, a rejected signature, a Legacy model, a
// missing use case form, a model that needs an inference profile, a parameter
// the model no longer takes, a model timeout or failure, a server error (also
// mid-stream, with status 200), and a guardrail that replaced the answer; a
// turn that could not be signed has its own cause, not a network one.
// Otherwise the cause is a rejected key (401, 403), a rate limit (429), an
// overloaded provider (529), a server error, a timeout, a cut stream, no HTTP
// answer (DNS, TLS, network), a model not found, a refusal with its category,
// a reasoning model out of output tokens (set reasoning_effort or
// max_output_tokens), or a slower than usual or no longer cached path.
//
// Compare refines the verdict of a target compared with a direct one
// (compare_with), with the direct target's probe of the same cycle, which
// Observe gets as Outcome.Peer and judges as the direct target's own Observe
// did. No new state: the state stays what the gateway's users get, and the
// cause says which hop is at fault. A gateway that fails hard fails alone, or
// with the direct path, whose cause and open incident it cites; a slow
// gateway adds so many milliseconds over the direct path (and usually so
// many, from both baselines), or the direct path is slow too; a gateway that
// misses a cache the direct path missed too points at the provider. One
// exception to the 24 h rule: a cache the direct path read and the gateway
// did not, in the same cycle, makes the gateway cache_miss at once, with no
// baseline, since the cycle is its own reference.
//
// SummarizePair sums up the cycles a gateway and its direct target shared
// over a window: how many, the median TTFT overhead of the gateway over the
// cycles both answered in full, the cycles only one side failed, and, on
// each side, the cycles whose cache was known and read.
//
// Status applies hysteresis. The first probe's verdict sets State at once, so
// a bad key shows as down after one probe; after that, State changes only
// after Confirm (3) probes in a row agree on the new one, to open as well as
// to close, and until then the candidate is Pending with its Count. Since is
// when State began: the first probe, or the first of the Confirm probes that
// confirmed it. Cause is the probable cause from the latest probe judged
// State. The first
// State is not reported as a change. Hard reports the failure states.
// Failing counts hard failures in a row, of any state; Confirming is true
// while it is between 1 and Confirm, when the scheduler probes again after
// 30 s rather than waiting for the interval.
//
// Analyzer keeps a Status per target. Observe learns the target's baseline
// from the store on its first probe and every hour after, from the samples
// before that probe, then classifies and applies hysteresis. Skipped ticks
// (budget, overlap) leave the status unchanged. A store error keeps the
// previous baseline and is returned for the caller to log. Confirming tells
// the scheduler whether a target's latest probe needs confirming.
//
// Observe also keeps one incident per episode in the store. It opens once the
// target has been in a non-ok State for Confirm probes in a row, including
// right after start, where the first probe already set the State. While open,
// a confirmed change of state updates its state and cause; back to ok, it is
// closed as resolved. Status.Event and Status.Incident report what the latest
// probe did. Each event is queued, in the same transaction, for the channels
// given to New, with one exception, so that one provider outage sends one
// alert: a gateway incident that opens while the direct target's incident
// reports the same outage (Verdict.Covered) is quiet. It is stored and shown
// like any other, but its events are queued for no channel until the gateway
// fails on its own, when its next event, an update, is notified; a quiet
// incident closes unnotified. Quiet is not kept across a restart: a resumed
// incident is notified. A store error leaves the incident as it was and the next
// probe tries again.
//
// Every probe also saves the target's state in the store: State, Since and
// Cause, the latest probe's verdict and detail, and the open incident. When
// the probe changes the incident, that write is in the same transaction.
//
// Restore, at start, resumes what the store kept. A configured target with a
// stored state starts in it, Since included, so a restart does not reset it;
// its streak starts over, so an incident still waits for Confirm probes in a
// row. Open incidents of configured targets resume, and a target with one but
// no stored state starts in the incident's state. The other targets'
// incidents are closed as "target removed from config", never resolved, and
// their states deleted.
package analyze
