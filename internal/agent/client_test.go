package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/piplon-sh/piplon/internal/aggregate"
)

const testToken = "pt_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// hub is a fake hub: it answers each path with the status given, and records
// what it received.
type hub struct {
	mu      sync.Mutex
	status  map[string]int
	auth    []string
	reports []aggregate.Report
}

func newHub(t *testing.T, status map[string]int) (*hub, *Client) {
	h := &hub{status: status}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		code := h.status[r.URL.Path]
		switch r.URL.Path {
		case "/v1/enroll":
			if code == http.StatusCreated {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(code)
				_ = json.NewEncoder(w).Encode(map[string]string{"agent": "ag_0123456789abcdef", "token": testToken})
				return
			}
		case "/v1/reports":
			h.auth = append(h.auth, r.Header.Get("Authorization"))
			rep, err := aggregate.Decode(r.Body)
			if err != nil {
				code = http.StatusBadRequest
			} else if code == http.StatusAccepted {
				h.reports = append(h.reports, rep)
			}
		}
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "no"})
	}))
	t.Cleanup(srv.Close)
	return h, NewClient(srv.URL + "/")
}

func TestEnrolKeepsTheToken(t *testing.T) {
	_, c := newHub(t, map[string]int{"/v1/enroll": http.StatusCreated})
	id, token, err := c.Enrol(t.Context(), "Falkenstein", "DE")
	if err != nil || id != "ag_0123456789abcdef" || token != testToken {
		t.Fatalf("%q %q %v", id, token, err)
	}
	path := filepath.Join(t.TempDir(), "piplon-agent.token")
	if err := WriteToken(path, token); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	if err := WriteToken(path, token); err == nil {
		t.Error("an existing token file was overwritten")
	}
	if got, err := ReadToken(path); err != nil || got != token {
		t.Errorf("%q %v", got, err)
	}
	if _, err := ReadToken(filepath.Join(t.TempDir(), "none")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%v", err)
	}
}

func TestEnrolRefused(t *testing.T) {
	_, c := newHub(t, map[string]int{"/v1/enroll": http.StatusTooManyRequests})
	if _, _, err := c.Enrol(t.Context(), "Falkenstein", "DE"); err == nil || !strings.Contains(err.Error(), "http 429: no") {
		t.Errorf("%v", err)
	}
}

func report() aggregate.Report {
	return aggregate.Report{Schema: aggregate.Schema, Agent: aggregate.Agent{Version: "0.2.0", City: "Falkenstein", Country: "DE"},
		Hour: aggregate.Time{Time: hour}, Targets: []aggregate.Target{{Endpoint: "anthropic", Model: "claude-haiku-5-5",
			Scenario: "standard-v2", Probes: 1, OK: 1}}}
}

func TestPushAnswers(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   error
	}{{202, nil}, {401, ErrRevoked}, {403, ErrRevoked}, {413, ErrRefused}, {429, nil}, {503, nil}} {
		h, c := newHub(t, map[string]int{"/v1/reports": tc.status})
		err := c.Push(t.Context(), testToken, report())
		switch {
		case tc.status == 202 && err != nil, tc.want != nil && !errors.Is(err, tc.want),
			tc.status >= 429 && (err == nil || errors.Is(err, ErrRefused) || errors.Is(err, ErrRevoked)):
			t.Errorf("status %d: %v", tc.status, err)
		}
		if h.auth[0] != "Bearer "+testToken {
			t.Errorf("auth %q", h.auth[0])
		}
	}
}

// The pusher sends each hour once, catches up with the hours it missed, up
// to a day, and keeps the last one sent across restarts.
func TestPusherSendsEachHourOnce(t *testing.T) {
	h, c := newHub(t, map[string]int{"/v1/reports": http.StatusAccepted})
	state := filepath.Join(t.TempDir(), "last")
	now := hour.Add(3*time.Hour + 5*time.Minute) // 13:05: 10:00, 11:00 and 12:00 have ended
	var built []time.Time
	p := &Pusher{Client: c, Token: testToken, StateFile: state, Log: slog.New(slog.DiscardHandler),
		Now: func() time.Time { return now },
		Build: func(_ context.Context, at time.Time) (aggregate.Report, error) {
			built = append(built, at)
			r := report()
			r.Hour = aggregate.Time{Time: at}
			return r, nil
		}}
	if err := os.WriteFile(state, []byte(hour.Add(-time.Hour).Format(time.RFC3339)), 0o600); err != nil {
		t.Fatal(err)
	}
	wait, err := p.Once(t.Context())
	if err != nil || len(h.reports) != 3 || !h.reports[0].Hour.Equal(hour) || !h.reports[2].Hour.Equal(hour.Add(2*time.Hour)) {
		t.Fatalf("%v: %d reports", err, len(h.reports))
	}
	if wait < 57*time.Minute || wait > 60*time.Minute {
		t.Errorf("waits %v until the next hour has settled", wait)
	}
	if _, err := p.Once(t.Context()); err != nil || len(h.reports) != 3 {
		t.Errorf("sent again: %v, %d", err, len(h.reports))
	}
	// Stopped for two days: only the last day is sent.
	now = now.Add(48 * time.Hour)
	if _, err := p.Once(t.Context()); err != nil || len(h.reports) != 3+24 {
		t.Errorf("%v, %d reports", err, len(h.reports))
	}
}

func TestPusherRetriesLaterAndStopsWhenRevoked(t *testing.T) {
	h, c := newHub(t, map[string]int{"/v1/reports": http.StatusServiceUnavailable})
	p := &Pusher{Client: c, Token: testToken, StateFile: filepath.Join(t.TempDir(), "last"), Log: slog.New(slog.DiscardHandler),
		Now:   func() time.Time { return hour.Add(time.Hour + 5*time.Minute) },
		Build: func(context.Context, time.Time) (aggregate.Report, error) { return report(), nil }}
	if wait, err := p.Once(t.Context()); err != nil || wait != retryAfter {
		t.Errorf("%v %v", wait, err)
	}
	if _, ok := p.last(); ok {
		t.Error("an hour that was not sent is recorded as sent")
	}
	h.status["/v1/reports"] = http.StatusForbidden
	done := make(chan struct{})
	go func() { p.Run(t.Context()); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run kept going with a refused token")
	}
}
