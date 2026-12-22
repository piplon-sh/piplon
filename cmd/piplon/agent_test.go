package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/piplon-sh/piplon/internal/aggregate"
	"github.com/piplon-sh/piplon/internal/config"
	"github.com/piplon-sh/piplon/internal/store"
)

func TestAgentNeedsAPlaceAndAToken(t *testing.T) {
	path, _ := writeConfig(t, "anthropic", "https://api.anthropic.com", 5)
	if _, err := execute(t, "agent", "-c", path); err == nil || !strings.Contains(err.Error(), "agent.city and agent.country are not set") {
		t.Errorf("%v", err)
	}
	path, _ = writeConfig(t, "anthropic", "https://api.anthropic.com", 5, "agent: {city: Falkenstein, country: DE}")
	if _, err := execute(t, "agent", "-c", path); err == nil || !strings.Contains(err.Error(), "run piplon agent --join") {
		t.Errorf("%v", err)
	}
	path, _ = writeConfig(t, "anthropic", "https://api.anthropic.com", 5, "agent: {city: Falkenstein, country: DE, hub: 'http://hub.example'}")
	if _, err := execute(t, "agent", "-c", path); err == nil || !strings.Contains(err.Error(), "agent.hub") {
		t.Errorf("an http hub that is not loopback was accepted: %v", err)
	}
}

func TestAgentJoinKeepsTheToken(t *testing.T) {
	const token = "pt_0123456789abcdefghijklmnopqrstuvwxyzABCDEFG"
	var asked map[string]string
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/enroll" || json.NewDecoder(r.Body).Decode(&asked) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"agent":"ag_0123456789abcdef","token":%q}`, token)
	}))
	t.Cleanup(hub.Close)
	cfg := &config.Config{Agent: config.Agent{City: "Falkenstein", Country: "DE", Hub: hub.URL}}
	path := filepath.Join(t.TempDir(), "piplon-agent.token")
	var out bytes.Buffer
	got, err := agentToken(t.Context(), cfg, path, true, &out)
	if err != nil || got != token || asked["city"] != "Falkenstein" || asked["country"] != "DE" {
		t.Fatalf("%q %v %v", got, err, asked)
	}
	if strings.Contains(out.String(), token) || !strings.Contains(out.String(), "ag_0123456789abcdef") {
		t.Errorf("printed:\n%s", out.String())
	}
	// Joined: the token is read, the hub is not asked again.
	hub.Close()
	if again, err := agentToken(t.Context(), cfg, path, true, &out); err != nil || again != token {
		t.Errorf("%q %v", again, err)
	}
}

// --dry-run prints the report of the last hour that ended, as it would be
// sent, and the targets that are never reported.
func TestAgentDryRun(t *testing.T) {
	t.Setenv("PIPLON_TEST_KEY", "sk-test-key")
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "piplon.db")
	path := filepath.Join(dir, "piplon.yaml")
	cfg := `targets:
  - {name: fake, format: anthropic, url: 'https://api.anthropic.com', model: m, key: '${PIPLON_TEST_KEY}'}
  - {name: private, format: openai, url: 'https://gw.internal.example/v1', model: m, key: '${PIPLON_TEST_KEY}'}
store: {path: ` + dbPath + `}
agent: {city: São Paulo, country: BR}
`
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	hour := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	for i := range 3 {
		for turn := 1; turn <= 3; turn++ {
			s := store.Sample{ProbeID: fmt.Sprint("p", i), Time: hour.Add(time.Duration(10*i+turn) * time.Minute), Target: "fake",
				Scenario: "standard-v2", Turn: turn, TTFT: time.Duration(300+100*i) * time.Millisecond, Total: time.Second,
				HTTPStatus: 200, ExpectOK: true, CacheReadTokens: 100}
			if err := db.Insert(t.Context(), s); err != nil {
				t.Fatal(err)
			}
		}
	}
	_ = db.Close()
	out, err := execute(t, "agent", "--dry-run", "-c", path)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, "target private: not a public endpoint, never reported") {
		t.Errorf("no hint about the private target:\n%s", out)
	}
	rep, err := aggregate.Decode(strings.NewReader(out[strings.Index(out, "{"):]))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if rep.Agent.City != "São Paulo" || !rep.Hour.Equal(hour) || len(rep.Targets) != 1 {
		t.Fatalf("%+v", rep)
	}
	if tg := rep.Targets[0]; tg.Endpoint != "anthropic" || tg.Model != "m" || tg.Probes != 3 || tg.OK != 3 ||
		tg.TTFT.P50 != 400 || tg.Cache == nil || tg.Cache.Hit != 3 {
		t.Errorf("%+v", tg)
	}
	for _, never := range []string{"fake", "sk-test-key", "gw.internal", "private"} {
		if strings.Contains(out[strings.Index(out, "{"):], never) {
			t.Errorf("the report carries %q", never)
		}
	}
}
