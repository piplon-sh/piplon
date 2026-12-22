package analyze

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/piplon-sh/piplon/internal/probe"
	"github.com/piplon-sh/piplon/internal/store"
)

func openStore(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "piplon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

var (
	badKey     = probe.Turn{Error: "http 401: authentication_error: invalid x-api-key", HTTPStatus: 401, ProviderError: "authentication_error"}
	overloaded = probe.Turn{Error: "http 529: overloaded_error: Overloaded", HTTPStatus: 529, ProviderError: "overloaded_error"}
)

// at is the probe n minutes after monday.
func at(o probe.Outcome, n int) probe.Outcome {
	o.Start = monday.Add(time.Duration(n) * time.Minute)
	return o
}

func TestIncidentLifecycle(t *testing.T) {
	db := openStore(t)
	a := New(db, "standard-v1", 2, []string{"slack"})
	ok := outcome(turn(1000*ms, 0), turn(900*ms, 4000), turn(900*ms, 4000))
	steps := []struct {
		o     probe.Outcome
		state State
		event Event
	}{
		{outcome(badKey), Down, ""}, // down at once, but no incident on one probe
		{outcome(badKey), Down, ""},
		{outcome(badKey), Down, Opened},
		{outcome(turn(1000*ms, 0), overloaded), Down, ""},
		{outcome(turn(1000*ms, 0), overloaded), Down, ""},
		{outcome(turn(1000*ms, 0), overloaded), Errors, Updated},
		{ok, Errors, ""},
		{ok, Errors, ""},
		{ok, OK, Closed},
		{ok, OK, ""},
	}
	var id int64
	for i, s := range steps {
		st, err := a.Observe(t.Context(), at(s.o, i))
		if err != nil {
			t.Fatal(err)
		}
		if st.State != s.state || st.Event != s.event {
			t.Fatalf("probe %d: got state %s event %q, want %s %q", i+1, st.State, st.Event, s.state, s.event)
		}
		switch st.Event {
		case Opened:
			id = st.Incident.ID
			if st.Incident.State != "down" || st.Incident.Cause != cause(Down, badKey) || !st.Incident.Opened.Equal(monday.Add(2*time.Minute)) {
				t.Errorf("opened: %+v", st.Incident)
			}
		case Updated:
			if st.Incident.ID != id || st.Incident.State != "errors" || st.Incident.Cause != "the provider is overloaded" {
				t.Errorf("updated: %+v", st.Incident)
			}
		case Closed:
			if st.Incident.ID != id || !st.Incident.Resolved || st.Incident.CloseCause != closeRecovered {
				t.Errorf("closed: %+v", st.Incident)
			}
		}
	}
	if open, _ := db.OpenIncidents(t.Context()); len(open) != 0 {
		t.Errorf("still open in the store: %+v", open)
	}
	// The outbox gives an incident's events one at a time, each once the
	// previous one is delivered.
	var got []string
	for {
		due, _ := db.Due(t.Context(), monday.Add(time.Hour), 10)
		if len(due) == 0 {
			break
		}
		got = append(got, due[0].Event)
		_ = db.Delivered(t.Context(), due[0].ID, monday)
	}
	if len(got) != 3 || got[0] != store.EventOpened || got[1] != store.EventUpdated || got[2] != store.EventClosed {
		t.Errorf("outbox: got %v, want opened, updated, closed for slack", got)
	}
}

func TestRestoreResumesAndClosesRemovedTargets(t *testing.T) {
	db := openStore(t)
	for _, target := range []string{"t", "old"} {
		if _, err := db.OpenIncident(t.Context(), store.Incident{Target: target, Scenario: "standard-v1", State: "down", Opened: monday}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	a := New(db, "standard-v1", 2, []string{"slack"})
	closed, err := a.Restore(t.Context(), []string{"t"}, monday.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(closed) != 1 || closed[0].Target != "old" || closed[0].Resolved || closed[0].CloseCause != "target removed from config" {
		t.Fatalf("administrative closes: got %+v", closed)
	}
	if due, _ := db.Due(t.Context(), monday.Add(time.Hour), 10); len(due) != 1 || due[0].Event != store.EventClosed || due[0].Incident.Resolved {
		t.Errorf("outbox: got %+v, want one administrative close, not resolved", due)
	}

	st, _ := a.Observe(t.Context(), at(outcome(badKey), 61))
	if st.State != Down || st.Event != "" || st.Incident.Target != "t" {
		t.Errorf("after restart: got %+v, want the incident resumed, not a new one", st)
	}
	ok := outcome(turn(1000*ms, 0), turn(900*ms, 4000), turn(900*ms, 4000))
	for i := range Confirm {
		st, _ = a.Observe(t.Context(), at(ok, 62+i))
	}
	if st.Event != Closed || !st.Incident.Resolved {
		t.Errorf("after 3 ok: got %+v", st)
	}
	if open, _ := db.OpenIncidents(t.Context()); len(open) != 0 {
		t.Errorf("still open: %+v", open)
	}
}

func TestCauses(t *testing.T) {
	for _, tt := range []struct {
		s    State
		t    probe.Turn
		want string
	}{
		{Down, badKey, "the key was rejected: check its value, its permissions and the account's billing"},
		{Errors, overloaded, "the provider is overloaded"},
		{Down, probe.Turn{Error: "http 429: rate_limit_error: slow down", HTTPStatus: 429}, "rate limit or quota reached for this key"},
		{Down, probe.Turn{Error: "timeout"}, "no complete answer within the timeout: the provider or the network is slow"},
		{Down, probe.Turn{Error: "dial tcp: lookup api.example.com: no such host"}, "no HTTP answer: DNS, TLS or the network between this host and the provider"},
		{Errors, probe.Turn{Error: "stream ended before message_stop", HTTPStatus: 200, StreamCut: true}, "the stream was cut before the end of the answer"},
		{Down, probe.Turn{Error: "http 502", HTTPStatus: 502}, "the provider or a gateway returned a server error"},
		{Gone, probe.Turn{Error: "http 404", HTTPStatus: 404}, "the model is not found: retired, renamed, or not enabled for this key or region"},
		{Refused, probe.Turn{Error: "refused: bio"}, "the model declined the scenario (category bio)"},
		{Refused, probe.Turn{Error: "refused"}, "the model declined the scenario"},
		{Errors, probe.Turn{}, "the answer did not have the expected shape"},
		{Errors, probe.Turn{Error: "output limit reached while reasoning: 18 of 20 output tokens", HTTPStatus: 200},
			"the model spent its output tokens reasoning: set reasoning_effort or max_output_tokens for this target"},
		{Errors, probe.Turn{Error: "output limit reached: 20 of 20 output tokens", HTTPStatus: 200},
			"the answer was cut at the output token limit before it was complete: raise max_output_tokens for this target"},
	} {
		if got := cause(tt.s, tt.t); got != tt.want {
			t.Errorf("%s %q: got %q, want %q", tt.s, tt.t.Error, got, tt.want)
		}
	}
}

// outbox drains the notifications due, delivering each, and returns them as
// "target event".
func outbox(t *testing.T, db *store.DB) []string {
	t.Helper()
	var got []string
	for {
		due, err := db.Due(t.Context(), monday.Add(24*time.Hour), 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(due) == 0 {
			return got
		}
		for _, n := range due {
			got = append(got, n.Incident.Target+" "+n.Event)
			_ = db.Delivered(t.Context(), n.ID, monday)
		}
	}
}

// cycle observes the direct target's probe, then the gateway's compared with
// it in the same cycle, n minutes after monday.
func cycle(t *testing.T, a *Analyzer, n int, direct, gateway probe.Outcome) Status {
	t.Helper()
	direct.Target, gateway.Target = "direct", "gateway"
	direct, gateway = at(direct, n), at(gateway, n)
	gateway.Peer = &direct
	if _, err := a.Observe(t.Context(), direct); err != nil {
		t.Fatal(err)
	}
	st, err := a.Observe(t.Context(), gateway)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestAnOutageOnBothPathsIsNotifiedOnce(t *testing.T) {
	db := openStore(t)
	a := New(db, "standard-v1", 2, []string{"slack"})
	ok := outcome(turn(1000*ms, 0), turn(900*ms, 4000), turn(900*ms, 4000))
	down := outcome(overloaded)
	for i := range Confirm {
		cycle(t, a, i, down, down)
	}
	if got := outbox(t, db); len(got) != 1 || got[0] != "direct opened" {
		t.Fatalf("outbox: got %v, want the direct incident only", got)
	}
	if open, _ := db.OpenIncidents(t.Context()); len(open) != 2 {
		t.Errorf("got %d open incidents, want both: the gateway's stays in the store", len(open))
	}
	for i := range Confirm {
		cycle(t, a, Confirm+i, ok, ok)
	}
	if got := outbox(t, db); len(got) != 1 || got[0] != "direct closed" {
		t.Errorf("outbox: got %v, want the direct close only", got)
	}
}

func TestAGatewayStillDownAfterTheDirectPathRecoversIsNotified(t *testing.T) {
	db := openStore(t)
	a := New(db, "standard-v1", 2, []string{"slack"})
	ok := outcome(turn(1000*ms, 0), turn(900*ms, 4000), turn(900*ms, 4000))
	down := outcome(overloaded)
	n := 0
	for range Confirm {
		cycle(t, a, n, down, down)
		n++
	}
	_ = outbox(t, db)
	var st Status
	for range Confirm {
		st = cycle(t, a, n, ok, down)
		n++
	}
	// The gateway's outage is news from the first cycle the direct path
	// answers, before the direct incident closes.
	got := outbox(t, db)
	if len(got) != 2 || got[0] != "gateway updated" || got[1] != "direct closed" {
		t.Fatalf("outbox: got %v, want the gateway's own outage, then the direct close", got)
	}
	if st.Incident.Cause == "" || st.Last.Covered != 0 {
		t.Errorf("gateway: %+v, want its own cause, no longer covered", st.Incident)
	}
	for range Confirm {
		cycle(t, a, n, ok, ok)
		n++
	}
	if got := outbox(t, db); len(got) != 1 || got[0] != "gateway closed" {
		t.Errorf("outbox: got %v, want the gateway close, now that it was notified", got)
	}
}
