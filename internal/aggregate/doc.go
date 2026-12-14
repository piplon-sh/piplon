// Package aggregate is the contract between a probe and the public map: the
// only thing piplon agent --join will send, and the only thing the hub will
// accept. docs/AGENT.md says the same for a reader and shows the golden
// report from testdata/.
//
// A Report covers one hour of one probe, schema piplon.aggregate.v1. For
// each public provider and model it probed, it counts the probes sent, the
// ones that passed, and the failed ones by class, and gives the TTFT p50 and
// p90, how often the prompt cache was read, and the incidents the probe
// opened or closed in the hour, with their state and times.
//
// What is not in a Report is the point of the package. There is no key, no
// prompt, no answer, no raw sample, no URL, no target name, no cause sentence
// and no provider error text: every string is an identifier from a closed
// list or checked against a narrow pattern. Endpoint is one of Endpoints, so
// a target behind a private host has nothing it can be reported as. A model
// whose name points at an organisation or an account, a fine-tuned one or an
// ARN, is refused. TestFieldsAreTheContract fails when a field is added, so
// a new field cannot ship without a new look at what it reveals.
//
// Decode reads a report the way the hub will: at most MaxBytes, no unknown
// field, nothing after it, then Validate. Validate returns every broken rule
// at once, each wrapping ErrInvalid. Times are UTC to the second.
package aggregate
