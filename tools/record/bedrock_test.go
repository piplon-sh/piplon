package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const bedrockModel = "eu.anthropic.claude-sonnet-4-5-20250929-v1:0"

// eventStream encodes a .jsonl fixture of internal/probe/testdata/bedrock
// into AWS event-stream frames, as the probe tests do.
func eventStream(t *testing.T, jsonl []byte) []byte {
	t.Helper()
	str := func(name, value string) []byte {
		b := append([]byte{byte(len(name))}, name...) //nolint:gosec // short test names
		b = append(b, 7)
		b = binary.BigEndian.AppendUint16(b, uint16(len(value))) //nolint:gosec // short test values
		return append(b, value...)
	}
	var out bytes.Buffer
	sc := bufio.NewScanner(bytes.NewReader(jsonl))
	for sc.Scan() {
		var l struct {
			Event   string          `json:"event"`
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		headers := bytes.Join([][]byte{str(":event-type", l.Event), str(":message-type", "event")}, nil)
		var f bytes.Buffer
		_ = binary.Write(&f, binary.BigEndian, uint32(12+len(headers)+len(l.Payload)+4)) //nolint:gosec // tiny frames
		_ = binary.Write(&f, binary.BigEndian, uint32(len(headers)))                     //nolint:gosec // idem
		_ = binary.Write(&f, binary.BigEndian, crc32.ChecksumIEEE(f.Bytes()))
		f.Write(headers)
		f.Write(l.Payload)
		_ = binary.Write(&f, binary.BigEndian, crc32.ChecksumIEEE(f.Bytes()))
		out.Write(f.Bytes())
	}
	return out.Bytes()
}

func bedrockFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "internal", "probe", "testdata", "bedrock", name)) //nolint:gosec // test fixtures
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasSuffix(name, ".jsonl") {
		return eventStream(t, data)
	}
	return data
}

// bedrockServer answers requests in order with the given bodies and status,
// and keeps each request's Authorization header.
func bedrockServer(t *testing.T, status int, bodies ...[]byte) (string, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var auth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		i := len(auth)
		auth = append(auth, r.Header.Get("Authorization"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/vnd.amazon.eventstream")
		if status != http.StatusOK {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		_, _ = w.Write(bodies[i])
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &auth
}

// awsEnv isolates the AWS credential chain and sets credentials in the
// environment; it returns the shared config file, empty, for profiles.
func awsEnv(t *testing.T, keyID, secret string) string {
	t.Helper()
	for _, v := range []string{"AWS_SESSION_TOKEN", "AWS_PROFILE", "AWS_DEFAULT_PROFILE", "AWS_WEB_IDENTITY_TOKEN_FILE",
		"AWS_ROLE_ARN", "AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "AWS_CONTAINER_CREDENTIALS_FULL_URI"} {
		t.Setenv(v, "")
	}
	t.Setenv("AWS_ACCESS_KEY_ID", keyID)
	t.Setenv("AWS_SECRET_ACCESS_KEY", secret)
	dir := t.TempDir()
	config := filepath.Join(dir, "config")
	if err := os.WriteFile(config, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", config)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(dir, "credentials"))
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	return config
}

func noEnv(string) string { return "" }

func turns(t *testing.T) [][]byte {
	return [][]byte{bedrockFixture(t, "turn1.jsonl"), bedrockFixture(t, "turn2.jsonl"), bedrockFixture(t, "turn3.jsonl")}
}

func TestBedrockWritesTheFramesAsReceived(t *testing.T) {
	awsEnv(t, "ENV-FIXTURE-KEY-ID", "env-secret")
	bodies := turns(t)
	url, auth := bedrockServer(t, http.StatusOK, bodies...)
	out := t.TempDir()
	var stdout bytes.Buffer
	err := run([]string{"--format", "bedrock", "--region", "eu-west-1", "--model", bedrockModel, "--url", url, "--out", out}, noEnv, &stdout, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range bodies {
		got, err := os.ReadFile(filepath.Join(out, fmt.Sprintf("turn%d.eventstream", i+1))) //nolint:gosec // temp dir
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("turn %d: the frames were not kept byte for byte (%v)", i+1, err)
		}
	}
	if !strings.HasPrefix((*auth)[0], "AWS4-HMAC-SHA256 Credential=ENV-FIXTURE-KEY-ID/") {
		t.Errorf("request not signed with the environment's credentials: %q", (*auth)[0])
	}
	if !strings.Contains(stdout.String(), "turn3.eventstream") {
		t.Errorf("stdout: %s", stdout.String())
	}
}

func TestBedrockSignsWithTheProfile(t *testing.T) {
	config := awsEnv(t, "ENV-FIXTURE-KEY-ID", "env-secret")
	profile := "[profile piplon]\naws_access_key_id = PROFILE-FIXTURE-KEY-ID\naws_secret_access_key = profile-secret\n" //nolint:gosec // fake
	if err := os.WriteFile(config, []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	url, auth := bedrockServer(t, http.StatusOK, turns(t)...)
	err := run([]string{"--format", "bedrock", "--region", "eu-west-1", "--profile", "piplon", "--model", bedrockModel, "--url", url,
		"--out", t.TempDir()}, noEnv, &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix((*auth)[0], "AWS4-HMAC-SHA256 Credential=PROFILE-FIXTURE-KEY-ID/") {
		t.Errorf("request not signed with the profile's credentials: %q", (*auth)[0])
	}
}

func TestBedrockNeedsARegionAndCredentials(t *testing.T) {
	awsEnv(t, "", "")
	out := t.TempDir()
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--format", "bedrock", "--model", "m"}, "--region is required for bedrock"},
		{[]string{"--format", "bedrock", "--region", "eu-west-1", "--model", "m", "--out", out}, "no AWS credentials from the default chain"},
		{[]string{"--format", "bedrock", "--region", "eu-west-1", "--model", "m", "--reasoning-effort", "low"}, "only sent by the openai adapter"},
		{[]string{"--format", "groq", "--model", "m", "--profile", "p"}, "--profile and --region are for bedrock only"},
	} {
		if err := run(tt.args, func(string) string { return "k" }, &bytes.Buffer{}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%v: got %v, want %q", tt.args, err, tt.want)
		}
	}
	if entries, _ := os.ReadDir(out); len(entries) != 0 {
		t.Errorf("wrote %d files without credentials", len(entries))
	}
}

func TestBedrockRefusesToWriteCredentials(t *testing.T) {
	// The fixture's message stands in for a secret an answer would quote.
	awsEnv(t, "ENV-FIXTURE-KEY-ID", "Too many requests")
	url, _ := bedrockServer(t, http.StatusTooManyRequests, bedrockFixture(t, "throttling_429.json"))
	dir := t.TempDir()
	err := run([]string{"--format", "bedrock", "--region", "eu-west-1", "--model", "m", "--url", url, "--out", filepath.Join(dir, "recorded"),
		"--save-error", "e.json"}, noEnv, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "contains AWS credentials") {
		t.Errorf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "e.json")); !os.IsNotExist(err) {
		t.Error("a body quoting a credential was written")
	}
}

func TestBedrockErrorBodiesLoseTheCaller(t *testing.T) {
	awsEnv(t, "ENV-FIXTURE-KEY-ID", "env-secret")
	body := `{"message":"User: arn:aws:sts::123456789012:assumed-role/PiplonProbe/jane.doe@example.com is not authorized to perform: ` +
		`bedrock:InvokeModelWithResponseStream on resource: arn:aws:bedrock:eu-west-1:123456789012:inference-profile/eu.m"}`
	url, _ := bedrockServer(t, http.StatusForbidden, []byte(body))
	dir := t.TempDir()
	var stdout bytes.Buffer
	err := run([]string{"--format", "bedrock", "--region", "eu-west-1", "--model", "m", "--url", url, "--out", filepath.Join(dir, "recorded"),
		"--save-error", "denied_403.json"}, noEnv, &stdout, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "denied_403.json")) //nolint:gosec // temp dir
	for _, leak := range []string{"123456789012", "jane.doe", "PiplonProbe"} {
		if bytes.Contains(got, []byte(leak)) {
			t.Errorf("saved body keeps %q: %s", leak, got)
		}
	}
	if !bytes.Contains(got, []byte("arn:aws:sts::000000000000:assumed-role/scrubbed is not authorized")) ||
		!bytes.Contains(got, []byte("arn:aws:bedrock:eu-west-1:000000000000:inference-profile/eu.m")) {
		t.Errorf("saved body: %s", got)
	}
}

func TestBedrockRefusesToRewriteFrames(t *testing.T) {
	awsEnv(t, "ENV-FIXTURE-KEY-ID", "env-secret")
	withID := eventStream(t, []byte(`{"event":"messageStart","payload":{"id":"msg_01Abc","role":"assistant"}}`+"\n"))
	url, _ := bedrockServer(t, http.StatusOK, append(withID, turns(t)[0]...), turns(t)[1], turns(t)[2])
	out := t.TempDir()
	err := run([]string{"--format", "bedrock", "--region", "eu-west-1", "--model", "m", "--url", url, "--out", out}, noEnv, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "cannot be scrubbed") {
		t.Errorf("got %v", err)
	}
	if entries, _ := os.ReadDir(out); len(entries) != 0 {
		t.Errorf("wrote %d files", len(entries))
	}
}

func TestBedrockDebugQuotesTheFrames(t *testing.T) {
	awsEnv(t, "ENV-FIXTURE-KEY-ID", "env-secret")
	url, _ := bedrockServer(t, http.StatusOK, bedrockFixture(t, "stream_cut.jsonl"))
	var stderr bytes.Buffer
	err := run([]string{"--format", "bedrock", "--region", "eu-west-1", "--model", "m", "--url", url, "--out", t.TempDir(), "--debug"},
		noEnv, &bytes.Buffer{}, &stderr)
	if err == nil || !strings.Contains(stderr.String(), `contentBlockDelta`) || strings.ContainsRune(stderr.String(), 0) {
		t.Errorf("got %v, stderr %q: want the frames quoted, readable and without raw bytes", err, stderr.String())
	}
}
