package aggregate

import (
	"time"
)

// Schema names this version of the contract. A change to any field is a new
// schema, never an edit of this one.
const Schema = "piplon.aggregate.v1"

// Report is what one probe sends for one hour: every target it probed in that
// hour, measured by its own clock. The probe itself is not named here; the
// hub knows it by the token the report was sent with.
type Report struct {
	Schema  string   `json:"schema"`
	Agent   Agent    `json:"agent"`
	Hour    Time     `json:"hour"` // the start of the hour, UTC
	Targets []Target `json:"targets"`
}

// Agent places a probe on the map. City and Country are what the operator
// wrote in the agent block of the config: the hub resolves them to a point,
// and never sees an address.
type Agent struct {
	Version string `json:"version"` // the piplon version that measured the hour
	City    string `json:"city"`
	Country string `json:"country"` // ISO 3166-1 alpha-2, upper case
}

// Target is one public provider and model, probed through one public
// endpoint, in one hour. None of its fields is a name the operator chose.
type Target struct {
	// Endpoint is the public service the probe called, from a closed list:
	// see Endpoints. A target behind any other host is never reported.
	Endpoint string `json:"endpoint"`
	Model    string `json:"model"`
	Region   string `json:"region,omitempty"` // a cloud region, for bedrock only
	Scenario string `json:"scenario"`

	Probes int `json:"probes"` // probes sent in the hour
	OK     int `json:"ok"`     // probes whose every turn completed and met its expectation
	// Errors counts the failed probes by class, each probe once, under the
	// class of its first failed turn: see ErrorClasses. Classes with no
	// probe are left out, so OK plus every count is Probes.
	Errors map[string]int `json:"errors,omitempty"`

	// TTFT is over the probes that got a first content delta; nil when none
	// did.
	TTFT *Latency `json:"ttft_ms"`
	// Cache is nil for a scenario that expects no cache read.
	Cache *Cache `json:"cache"`

	// Incidents are the state changes this probe confirmed in the hour, in
	// the order they happened. They carry no cause: a cause is a sentence
	// that can name the operator's own targets.
	Incidents []Incident `json:"incidents,omitempty"`
}

// Latency holds percentiles in milliseconds.
type Latency struct {
	P50 int `json:"p50"`
	P90 int `json:"p90"`
}

// Cache says how often the prompt cache was read when the scenario expected
// it: Hit of Expected probes.
type Cache struct {
	Expected int `json:"expected"`
	Hit      int `json:"hit"`
}

// Incident is an incident this probe opened or closed in the hour. Closed is
// nil while it is still open at the end of the hour.
type Incident struct {
	State  string `json:"state"`
	Opened Time   `json:"opened"`
	Closed *Time  `json:"closed,omitempty"`
}

// Time is a UTC instant written in RFC 3339 to the second, the precision a
// public page needs and no more.
type Time struct{ time.Time }

// MarshalJSON writes t in UTC, to the second.
func (t Time) MarshalJSON() ([]byte, error) {
	return []byte(`"` + t.UTC().Truncate(time.Second).Format(time.RFC3339) + `"`), nil
}

// UnmarshalJSON reads RFC 3339 and refuses anything else.
func (t *Time) UnmarshalJSON(b []byte) error {
	if len(b) < 2 || b[0] != '"' || b[len(b)-1] != '"' {
		return errNotTime
	}
	v, err := time.Parse(time.RFC3339, string(b[1:len(b)-1]))
	if err != nil {
		return errNotTime
	}
	t.Time = v
	return nil
}
