package probe

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// bedrockModel is an inference profile ID: its colon must be escaped in the
// request path.
const bedrockModel = "eu.anthropic.claude-sonnet-4-5-20250929-v1:0"

// bedrockReply is one canned Bedrock response. A .jsonl fixture holds one
// event-stream message per line, encoded into frames as it is sent; any
// other fixture is an error body sent with status.
type bedrockReply struct {
	status    int
	fixture   string        // file under testdata/bedrock/
	errorType string        // x-amzn-ErrorType header of an error reply
	pause     time.Duration // wait after the first message before sending the rest
	cut       bool          // drop the last bytes of the stream, inside its last frame
}

// fixtureLine is one line of a .jsonl fixture: an event, an exception, or
// an event-stream error.
type fixtureLine struct {
	Event     string          `json:"event"`
	Exception string          `json:"exception"`
	Error     string          `json:"error"`
	Message   string          `json:"message"`
	Payload   json.RawMessage `json:"payload"`
}

// encodeFixture turns a .jsonl fixture into event-stream frames, one per
// line, with the headers Bedrock sends.
func encodeFixture(t *testing.T, data []byte) [][]byte {
	t.Helper()
	var frames [][]byte
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		var l fixtureLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatalf("fixture line %q: %v", sc.Text(), err)
		}
		switch {
		case l.Event != "":
			frames = append(frames, frame(headers(str(":event-type", l.Event), str(":content-type", "application/json"),
				str(":message-type", "event")), l.Payload))
		case l.Exception != "":
			frames = append(frames, frame(headers(str(":exception-type", l.Exception), str(":content-type", "application/json"),
				str(":message-type", "exception")), l.Payload))
		default:
			frames = append(frames, frame(headers(str(":error-code", l.Error), str(":error-message", l.Message),
				str(":message-type", "error")), nil))
		}
	}
	return frames
}

// fakeBedrock serves replies in order and records every request.
type fakeBedrock struct {
	t       *testing.T
	mu      sync.Mutex
	replies []bedrockReply
	bodies  [][]byte
	headers []http.Header
	paths   []string // method and escaped path
}

func (f *fakeBedrock) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	n := len(f.bodies)
	f.bodies = append(f.bodies, body)
	f.headers = append(f.headers, r.Header.Clone())
	f.paths = append(f.paths, r.Method+" "+r.URL.EscapedPath())
	f.mu.Unlock()
	if n >= len(f.replies) {
		f.t.Errorf("unexpected request %d", n+1)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	rep := f.replies[n]
	data, err := os.ReadFile(filepath.Join("testdata", "bedrock", rep.fixture))
	if err != nil {
		f.t.Error(err)
		return
	}
	if rep.status != http.StatusOK {
		w.Header().Set("Content-Type", "application/json")
		if rep.errorType != "" {
			w.Header().Set("X-Amzn-Errortype", rep.errorType+":http://internal.amazon.com/coral/com.amazon.bedrock/")
		}
		w.WriteHeader(rep.status)
		_, _ = w.Write(data)
		return
	}
	if strings.HasSuffix(rep.fixture, ".eventstream") { // recorded frames, sent as they came
		w.Header().Set("Content-Type", "application/vnd.amazon.eventstream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}
	frames := encodeFixture(f.t, data)
	rest := bytes.Join(frames[1:], nil)
	if rep.cut {
		rest = rest[:len(rest)-5]
	}
	w.Header().Set("Content-Type", "application/vnd.amazon.eventstream")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(frames[0])
	w.(http.Flusher).Flush()
	time.Sleep(rep.pause)
	_, _ = w.Write(rest)
}

// fakeSigner stands in for SigV4: it records the bodies it signs and adds
// an Authorization header, or fails with err.
type fakeSigner struct {
	mu     sync.Mutex
	bodies [][]byte
	err    error
}

func (s *fakeSigner) Sign(r *http.Request, body []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.bodies = append(s.bodies, bytes.Clone(body))
	r.Header.Set("Authorization", "AWS4-HMAC-SHA256 fake")
	return nil
}

func newFakeBedrock(t *testing.T, replies ...bedrockReply) (*fakeBedrock, *Bedrock, *fakeSigner) {
	t.Helper()
	f := &fakeBedrock{t: t, replies: replies}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	signer := &fakeSigner{}
	return f, &Bedrock{URL: srv.URL + "/", Region: "eu-west-1", Model: bedrockModel, Signer: signer}, signer
}

func bedrockOK() []bedrockReply {
	return []bedrockReply{{status: 200, fixture: "turn1.jsonl"}, {status: 200, fixture: "turn2.jsonl"}, {status: 200, fixture: "turn3.jsonl"}}
}

func TestBedrockRequestGolden(t *testing.T) {
	f, b, signer := newFakeBedrock(t, bedrockOK()...)
	b.Probe(t.Context(), loadScenario(t))
	if len(f.bodies) != 3 {
		t.Fatalf("got %d requests, want 3", len(f.bodies))
	}
	for i, h := range f.headers {
		if want := "POST /model/eu.anthropic.claude-sonnet-4-5-20250929-v1%3A0/converse-stream"; f.paths[i] != want {
			t.Errorf("request %d: got %s, want %s", i+1, f.paths[i], want)
		}
		if h.Get("Content-Type") != "application/json" || h.Get("Authorization") != "AWS4-HMAC-SHA256 fake" ||
			!strings.HasPrefix(h.Get("User-Agent"), "piplon/") {
			t.Errorf("request %d: headers %v", i+1, h)
		}
		if !bytes.Equal(signer.bodies[i], f.bodies[i]) {
			t.Errorf("request %d: the signed body is not the body sent", i+1)
		}
	}
	checkGolden(t, "bedrock", "request_turn1.golden.json", f.bodies[0])
	checkGolden(t, "bedrock", "request_turn3.golden.json", f.bodies[2])
}

func TestBedrockDefaultEndpoint(t *testing.T) {
	b := &Bedrock{Region: "eu-west-1", Model: bedrockModel}
	want := "https://bedrock-runtime.eu-west-1.amazonaws.com/model/eu.anthropic.claude-sonnet-4-5-20250929-v1%3A0/converse-stream"
	if got := b.endpoint(); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestBedrockModelIDEscaping(t *testing.T) {
	for id, want := range map[string]string{
		"anthropic.claude-v2:1":                     "anthropic.claude-v2%3A1",
		"arn:aws:bedrock:eu-west-1:1:inference/x_y": "arn%3Aaws%3Abedrock%3Aeu-west-1%3A1%3Ainference%2Fx_y",
		"amazon.nova-micro-v1.0~a":                  "amazon.nova-micro-v1.0~a",
	} {
		if got := escapeModelID(id); got != want {
			t.Errorf("%s: got %s, want %s", id, got, want)
		}
	}
}

func TestBedrockReplayOK(t *testing.T) {
	_, b, _ := newFakeBedrock(t, bedrockOK()...)
	res := b.Probe(t.Context(), loadScenario(t))
	if len(res.Turns) != 3 {
		t.Fatalf("got %d turns, want 3: %+v", len(res.Turns), res.Turns)
	}
	want := []struct{ in, read, write int }{{23, 0, 1990}, {31, 1990, 0}, {39, 1990, 0}}
	for i, turn := range res.Turns {
		if turn.Error != "" || turn.StreamCut || !turn.ExpectOK || turn.HTTPStatus != 200 {
			t.Errorf("turn %d: not a clean success: %+v", i+1, turn)
		}
		if turn.InputTokens != want[i].in || turn.CacheReadTokens != want[i].read || turn.CacheWriteTokens != want[i].write {
			t.Errorf("turn %d: tokens in=%d read=%d write=%d, want %+v",
				i+1, turn.InputTokens, turn.CacheReadTokens, turn.CacheWriteTokens, want[i])
		}
		if turn.OutputTokens != 3 {
			t.Errorf("turn %d: output tokens %d, want 3", i+1, turn.OutputTokens)
		}
		if turn.TTFT <= 0 || turn.Total < turn.TTFT || turn.Start.IsZero() {
			t.Errorf("turn %d: timing start=%v ttft=%v total=%v", i+1, turn.Start, turn.TTFT, turn.Total)
		}
	}
}

func TestBedrockTTFTWaitsForFirstText(t *testing.T) {
	r := bedrockOK()
	r[0].pause = 80 * time.Millisecond
	_, b, _ := newFakeBedrock(t, r...)
	res := b.Probe(t.Context(), loadScenario(t))
	if got := res.Turns[0].TTFT; got < 80*time.Millisecond {
		t.Errorf("TTFT %v counts messageStart; want at least the 80ms pause before the first text", got)
	}
}

func TestBedrockFailures(t *testing.T) {
	tests := []struct {
		name          string
		replies       []bedrockReply
		turns         int
		status        int
		providerError string
		errContains   string
		cut           bool
	}{
		{
			name:    "throttled, type in the header",
			replies: []bedrockReply{{status: 429, fixture: "throttling_429.json", errorType: "ThrottlingException"}},
			turns:   1, status: 429, providerError: "ThrottlingException", errContains: "http 429: ThrottlingException: Too many requests",
		},
		{
			name:    "model not ready",
			replies: []bedrockReply{{status: 429, fixture: "model_not_ready_429.json", errorType: "ModelNotReadyException"}},
			turns:   1, status: 429, providerError: "ModelNotReadyException", errContains: "not ready",
		},
		{
			name:    "access denied, type in the body only",
			replies: []bedrockReply{{status: 403, fixture: "access_denied_403.json"}},
			turns:   1, status: 403, providerError: "AccessDeniedException", errContains: "don't have access",
		},
		{
			name:    "exception mid-stream",
			replies: []bedrockReply{{status: 200, fixture: "stream_exception.jsonl"}},
			turns:   1, status: 200, providerError: "ThrottlingException", errContains: "ThrottlingException: Too many requests",
		},
		{
			name:    "event-stream error mid-stream",
			replies: []bedrockReply{{status: 200, fixture: "stream_error.jsonl"}},
			turns:   1, status: 200, providerError: "InternalFailure", errContains: "unknown error",
		},
		{
			name:    "stream ends without messageStop",
			replies: []bedrockReply{{status: 200, fixture: "stream_cut.jsonl"}},
			turns:   1, status: 200, errContains: "stream ended before messageStop", cut: true,
		},
		{
			name:    "stream ends without metadata",
			replies: []bedrockReply{{status: 200, fixture: "no_metadata.jsonl"}},
			turns:   1, status: 200, errContains: "stream ended before metadata", cut: true,
		},
		{
			name:    "stream cut inside a frame",
			replies: []bedrockReply{{status: 200, fixture: "turn1.jsonl", cut: true}},
			turns:   1, status: 200, errContains: "unexpected EOF", cut: true,
		},
		{
			name:    "model calls a tool instead of answering",
			replies: []bedrockReply{{status: 200, fixture: "tool_use.jsonl"}},
			turns:   1, status: 200, errContains: "tool call instead of text",
		},
		{
			name:    "guardrail intervened",
			replies: []bedrockReply{{status: 200, fixture: "guardrail.jsonl"}},
			turns:   1, status: 200, errContains: "refused: guardrail_intervened",
		},
		{
			name:    "output limit reached while reasoning",
			replies: []bedrockReply{{status: 200, fixture: "reasoning_limit.jsonl"}},
			turns:   1, status: 200, errContains: "output limit reached while reasoning",
		},
		{
			name: "second turn fails after a good first",
			replies: []bedrockReply{{status: 200, fixture: "turn1.jsonl"},
				{status: 429, fixture: "throttling_429.json", errorType: "ThrottlingException"}},
			turns: 2, status: 429, providerError: "ThrottlingException", errContains: "Too many requests",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, b, _ := newFakeBedrock(t, tt.replies...)
			res := b.Probe(t.Context(), loadScenario(t))
			if len(res.Turns) != tt.turns {
				t.Fatalf("got %d turns, want %d: %+v", len(res.Turns), tt.turns, res.Turns)
			}
			last := res.Turns[len(res.Turns)-1]
			if last.HTTPStatus != tt.status || last.ProviderError != tt.providerError || last.StreamCut != tt.cut {
				t.Errorf("last turn: status=%d provider=%q cut=%v, want %d %q %v",
					last.HTTPStatus, last.ProviderError, last.StreamCut, tt.status, tt.providerError, tt.cut)
			}
			if last.ExpectOK || !strings.Contains(last.Error, tt.errContains) {
				t.Errorf("last turn: ExpectOK=%v Error=%q, want false and %q", last.ExpectOK, last.Error, tt.errContains)
			}
		})
	}
}

func TestBedrockReasoningIsNotTheFirstToken(t *testing.T) {
	_, b, _ := newFakeBedrock(t, bedrockReply{status: 200, fixture: "reasoning_limit.jsonl"})
	res := b.Probe(t.Context(), loadScenario(t))
	if turn := res.Turns[0]; turn.TTFT != 0 || !turn.ReasoningLimit() {
		t.Errorf("got TTFT %v, ReasoningLimit %v; want 0 and true: reasoning is not an answer", turn.TTFT, turn.ReasoningLimit())
	}
}

func TestBedrockWrongAnswerKeepsGoing(t *testing.T) {
	r := bedrockOK()
	r[0].fixture = "wrong_answer.jsonl"
	_, b, _ := newFakeBedrock(t, r...)
	res := b.Probe(t.Context(), loadScenario(t))
	if len(res.Turns) != 3 {
		t.Fatalf("got %d turns, want 3: a wrong answer must not stop cache measurement", len(res.Turns))
	}
	if res.Turns[0].ExpectOK || res.Turns[0].Error != "" || !res.Turns[1].ExpectOK {
		t.Errorf("turns: %+v", res.Turns)
	}
}

func TestBedrockSigningFailureSendsNothing(t *testing.T) {
	f, b, signer := newFakeBedrock(t)
	signer.err = errors.New("no AWS credentials found")
	res := b.Probe(t.Context(), loadScenario(t))
	if len(res.Turns) != 1 || len(f.bodies) != 0 {
		t.Fatalf("got %d turns and %d requests, want 1 and none", len(res.Turns), len(f.bodies))
	}
	if turn := res.Turns[0]; turn.Error != "sign request: no AWS credentials found" || turn.HTTPStatus != 0 || !turn.SigningFailed() {
		t.Errorf("got %+v", turn)
	}

	b.Signer = nil
	if turn := b.Probe(t.Context(), loadScenario(t)).Turns[0]; turn.Error != "sign request: no signer" || len(f.bodies) != 0 {
		t.Errorf("without a signer: got %+v, %d requests", turn, len(f.bodies))
	}
}

func TestBedrockTimeout(t *testing.T) {
	b := &Bedrock{URL: hangingServer(t), Region: "eu-west-1", Model: "m", Signer: &fakeSigner{}}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	res := b.Probe(ctx, loadScenario(t))
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Probe returned after %v, want shortly after the 100ms deadline", elapsed)
	}
	if len(res.Turns) != 1 {
		t.Fatalf("got %d turns, want 1", len(res.Turns))
	}
	if turn := res.Turns[0]; turn.Error != "timeout" || turn.HTTPStatus != 0 || turn.StreamCut || turn.ExpectOK {
		t.Errorf("got %+v, want a timeout with no status", turn)
	}
}

func TestBedrockMaxOutputTokensReachesTheRequest(t *testing.T) {
	f, b, _ := newFakeBedrock(t, bedrockOK()...)
	b.MaxOutputTokens = 200
	b.Probe(t.Context(), loadScenario(t))
	if !strings.Contains(string(f.bodies[0]), `"maxTokens":200`) {
		t.Errorf("request: %s", f.bodies[0])
	}
}

func TestBedrockOutputLimit(t *testing.T) {
	_, b, _ := newFakeBedrock(t, bedrockReply{status: 200, fixture: "output_limit.jsonl"})
	res := b.Probe(t.Context(), loadScenario(t))
	if len(res.Turns) != 1 {
		t.Fatalf("got %d turns, want 1: a cut answer is no history to replay", len(res.Turns))
	}
	turn := res.Turns[0]
	if want := "output limit reached: 20 of 20 output tokens"; turn.Error != want || !turn.OutputLimit() || turn.ReasoningLimit() || turn.ExpectOK {
		t.Errorf("got Error %q, OutputLimit %v, ExpectOK %v; want %q, true, false", turn.Error, turn.OutputLimit(), turn.ExpectOK, want)
	}
}

func TestBedrockOutputLimitAfterTheExpectationIsASuccess(t *testing.T) {
	r := bedrockOK()
	r[0].fixture = "output_limit_met.jsonl"
	_, b, _ := newFakeBedrock(t, r...)
	res := b.Probe(t.Context(), loadScenario(t))
	if len(res.Turns) != 3 || res.Turns[0].Error != "" || !res.Turns[0].ExpectOK {
		t.Fatalf("want 3 turns, turn 1 a success, got %+v", res.Turns)
	}
}
