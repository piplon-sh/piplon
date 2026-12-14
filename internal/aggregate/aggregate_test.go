package aggregate

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/piplon-sh/piplon/internal/analyze"
)

var update = flag.Bool("update", false, "rewrite golden files in testdata/")

func at(s string) Time {
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return Time{v}
}

// example is the report docs/AGENT.md shows: a direct Anthropic target with
// an incident that opened and closed in the hour, and the same model on
// Bedrock.
func example() Report {
	closed := at("2026-12-14T10:41:00Z")
	return Report{
		Schema: Schema,
		Agent:  Agent{Version: "0.4.0", City: "Frankfurt", Country: "DE"},
		Hour:   at("2026-12-14T10:00:00Z"),
		Targets: []Target{
			{
				Endpoint: "anthropic", Model: "claude-sonnet-4-6", Scenario: "standard-v2",
				Probes: 12, OK: 10, Errors: map[string]int{"overloaded": 2},
				TTFT:      &Latency{P50: 612, P90: 1048},
				Cache:     &Cache{Expected: 12, Hit: 12},
				Incidents: []Incident{{State: "errors", Opened: at("2026-12-14T10:23:00Z"), Closed: &closed}},
			},
			{
				Endpoint: "bedrock", Model: "eu.anthropic.claude-sonnet-4-6", Region: "eu-central-1", Scenario: "standard-v2",
				Probes: 12, OK: 12,
				TTFT:  &Latency{P50: 704, P90: 931},
				Cache: &Cache{Expected: 12, Hit: 11},
			},
		},
	}
}

const golden = "testdata/report.golden.json"

func TestGolden(t *testing.T) {
	got, err := json.MarshalIndent(example(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if *update {
		if err := os.WriteFile(golden, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run go test -update once to create it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the example report is not %s:\n%s", golden, got)
	}
	rep, err := Decode(bytes.NewReader(want))
	if err != nil {
		t.Fatalf("the golden report does not decode: %v", err)
	}
	if again, _ := json.MarshalIndent(rep, "", "  "); !bytes.Equal(append(again, '\n'), want) {
		t.Errorf("the golden report does not survive a decode and an encode:\n%s", again)
	}
}

// contract is every JSON path a Report can carry. Adding a field breaks this
// test on purpose: say in docs/AGENT.md what the field reveals, then add it
// here.
var contract = []string{
	"schema",
	"agent", "agent.version", "agent.city", "agent.country",
	"hour",
	"targets[]",
	"targets[].endpoint", "targets[].model", "targets[].region", "targets[].scenario",
	"targets[].probes", "targets[].ok", "targets[].errors{}",
	"targets[].ttft_ms", "targets[].ttft_ms.p50", "targets[].ttft_ms.p90",
	"targets[].cache", "targets[].cache.expected", "targets[].cache.hit",
	"targets[].incidents[]",
	"targets[].incidents[].state", "targets[].incidents[].opened", "targets[].incidents[].closed",
}

func TestFieldsAreTheContract(t *testing.T) {
	var got []string
	var walk func(prefix string, typ reflect.Type)
	walk = func(prefix string, typ reflect.Type) {
		for typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
		}
		switch {
		case typ == reflect.TypeFor[Time]():
		case typ.Kind() == reflect.Slice:
			got = append(got, prefix+"[]")
			walk(prefix+"[]", typ.Elem())
		case typ.Kind() == reflect.Map:
			got = append(got, prefix+"{}")
		case typ.Kind() == reflect.Struct:
			if prefix != "" && !strings.HasSuffix(prefix, "[]") {
				got = append(got, prefix)
			}
			for i := range typ.NumField() {
				f := typ.Field(i)
				name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
				if name == "" || name == "-" {
					t.Errorf("%s.%s has no JSON name", typ.Name(), f.Name)
					continue
				}
				p := name
				if prefix != "" {
					p = prefix + "." + name
				}
				switch {
				case f.Type == reflect.TypeFor[Time]() || f.Type == reflect.TypeFor[*Time]():
					got = append(got, p)
				case slices.Contains([]reflect.Kind{reflect.Struct, reflect.Pointer, reflect.Slice, reflect.Map}, f.Type.Kind()):
					walk(p, f.Type)
				default:
					got = append(got, p)
				}
			}
		}
	}
	walk("", reflect.TypeFor[Report]())
	slices.Sort(got)
	want := slices.Clone(contract)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("a Report carries\n  %v\nthe contract is\n  %v", got, want)
	}
}

func TestIncidentStatesAreEveryStateButOK(t *testing.T) {
	var want []string
	for _, s := range analyze.States {
		if s != analyze.OK {
			want = append(want, string(s))
		}
	}
	if !slices.Equal(IncidentStates, want) {
		t.Errorf("IncidentStates = %v, analyze has %v", IncidentStates, want)
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name   string
		change func(r *Report)
		field  string // the field the error names, empty for a valid report
	}{
		{"example", func(*Report) {}, ""},
		{"no cache expected", func(r *Report) { r.Targets[0].Cache = nil }, ""},
		{"no TTFT", func(r *Report) {
			r.Targets[0].TTFT, r.Targets[0].OK, r.Targets[0].Errors = nil, 0, map[string]int{"timeout": 12}
		}, ""},
		{"incident still open", func(r *Report) { r.Targets[0].Incidents[0].Closed = nil }, ""},
		{"incident opened the hour before", func(r *Report) { r.Targets[0].Incidents[0].Opened = at("2026-12-14T09:50:00Z") }, ""},
		{"other schema", func(r *Report) { r.Schema = "piplon.aggregate.v0" }, "schema"},
		{"city with digits", func(r *Report) { r.Agent.City = "10 rue de la Paix" }, "agent.city"},
		{"lower-case country", func(r *Report) { r.Agent.Country = "de" }, "agent.country"},
		{"hour not on the hour", func(r *Report) { r.Hour = at("2026-12-14T10:05:00Z") }, "hour"},
		{"no target", func(r *Report) { r.Targets = nil }, "targets"},
		{"too many targets", func(r *Report) {
			for len(r.Targets) <= MaxTargets {
				tg := r.Targets[0]
				tg.Model = "claude-" + strings.Repeat("x", len(r.Targets))
				r.Targets = append(r.Targets, tg)
			}
		}, "targets"},
		{"duplicate target", func(r *Report) { r.Targets[1] = r.Targets[0] }, "targets[1]"},
		{"private host", func(r *Report) { r.Targets[0].Endpoint = "vllm.internal.example" }, "targets[0].endpoint"},
		{"URL as model", func(r *Report) { r.Targets[0].Model = "https://llm.example.com/v1" }, "targets[0].model"},
		{"fine-tuned model", func(r *Report) { r.Targets[0].Model = "ft:gpt-4o-mini:acme-corp::abc123" }, "targets[0].model"},
		{"ARN as model", func(r *Report) {
			r.Targets[1].Model = "arn:aws:bedrock:eu-central-1:123456789012:inference-profile/x"
		}, "targets[1].model"},
		{"bedrock without region", func(r *Report) { r.Targets[1].Region = "" }, "targets[1].region"},
		{"region off bedrock", func(r *Report) { r.Targets[0].Region = "eu-central-1" }, "targets[0].region"},
		{"bad scenario", func(r *Report) { r.Targets[0].Scenario = "my secret test" }, "targets[0].scenario"},
		{"no probe", func(r *Report) { r.Targets[1].Probes, r.Targets[1].OK = 0, 0 }, "targets[1].probes"},
		{"unknown error class", func(r *Report) { r.Targets[0].Errors = map[string]int{"invalid x-api-key sk-ant-…": 2} }, "targets[0].errors"},
		{"zero error count", func(r *Report) { r.Targets[1].Errors = map[string]int{"timeout": 0} }, "targets[1].errors.timeout"},
		{"counts do not add up", func(r *Report) { r.Targets[0].OK = 11 }, "targets[0].ok"},
		{"p50 over p90", func(r *Report) { r.Targets[0].TTFT.P50 = 2000 }, "targets[0].ttft_ms"},
		{"more hits than expected", func(r *Report) { r.Targets[0].Cache.Hit = 13 }, "targets[0].cache"},
		{"unknown incident state", func(r *Report) { r.Targets[0].Incidents[0].State = "ok" }, "targets[0].incidents[0].state"},
		{"incident closed later", func(r *Report) {
			c := at("2026-12-14T11:00:00Z")
			r.Targets[0].Incidents[0].Closed = &c
		}, "targets[0].incidents[0].closed"},
		{"open incident from before", func(r *Report) {
			r.Targets[0].Incidents[0].Opened, r.Targets[0].Incidents[0].Closed = at("2026-12-14T09:50:00Z"), nil
		}, "targets[0].incidents[0].opened"},
		{"closed before opened", func(r *Report) { r.Targets[0].Incidents[0].Opened = at("2026-12-14T10:50:00Z") }, "targets[0].incidents[0].closed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := example()
			tt.change(&r)
			err := r.Validate()
			switch {
			case tt.field == "" && err != nil:
				t.Fatalf("Validate() = %v, want nil", err)
			case tt.field == "":
			case err == nil:
				t.Fatalf("Validate() = nil, want an error on %s", tt.field)
			case !errors.Is(err, ErrInvalid):
				t.Errorf("Validate() = %v, does not wrap ErrInvalid", err)
			case !strings.Contains(err.Error(), ": "+tt.field+": "):
				t.Errorf("Validate() = %v, want an error on %s", err, tt.field)
			}
		})
	}
}

func TestDecodeRefuses(t *testing.T) {
	good, err := os.ReadFile(filepath.Join("testdata", "report.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		body []byte
	}{
		{"unknown field", bytes.Replace(good, []byte(`"probes": 12,`), []byte(`"probes": 12, "prompt": "hello",`), 1)},
		{"unknown agent field", bytes.Replace(good, []byte(`"city": "Frankfurt",`), []byte(`"city": "Frankfurt", "ip": "203.0.113.7",`), 1)},
		{"trailing data", append(slices.Clone(good), []byte(`{}`)...)},
		{"time without zone", bytes.Replace(good, []byte(`"2026-12-14T10:00:00Z"`), []byte(`"2026-12-14 10:00"`), 1)},
		{"too large", append(slices.Clone(good), bytes.Repeat([]byte(" "), MaxBytes)...)},
		{"not JSON", []byte("schema=piplon.aggregate.v1")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Decode(bytes.NewReader(tt.body)); !errors.Is(err, ErrInvalid) {
				t.Errorf("Decode() = %v, want ErrInvalid", err)
			}
		})
	}
}
