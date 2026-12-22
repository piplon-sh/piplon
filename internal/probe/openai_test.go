package probe

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/piplon-sh/piplon/internal/config"
)

const openaiFixtureKey = "sk-openai-fixture-not-a-real-key"

func newFakeOpenAI(t *testing.T, key string, replies ...reply) (*fakeAPI, *OpenAI) {
	t.Helper()
	f, url := newFakeServer(t, "openai", replies...)
	return f, &OpenAI{URL: url + "/v1/", Model: "gpt-fixture", Key: config.Secret(key)}
}

func openaiOK() []reply {
	return []reply{{status: 200, fixture: "turn1.sse"}, {status: 200, fixture: "turn2.sse"}, {status: 200, fixture: "turn3.sse"}}
}

func TestOpenAIRequestGolden(t *testing.T) {
	f, o := newFakeOpenAI(t, openaiFixtureKey, openaiOK()...)
	o.Probe(t.Context(), loadScenario(t))
	if len(f.bodies) != 3 {
		t.Fatalf("got %d requests, want 3", len(f.bodies))
	}
	for i, h := range f.headers {
		if f.paths[i] != "POST /v1/chat/completions" {
			t.Errorf("request %d: got %s, want POST /v1/chat/completions", i+1, f.paths[i])
		}
		if got := h.Get("Authorization"); got != "Bearer "+openaiFixtureKey {
			t.Errorf("request %d: Authorization %q", i+1, got)
		}
		if got := h.Get("Content-Type"); got != "application/json" {
			t.Errorf("request %d: Content-Type %q", i+1, got)
		}
		if !strings.HasPrefix(h.Get("User-Agent"), "piplon/") {
			t.Errorf("request %d: User-Agent %q", i+1, h.Get("User-Agent"))
		}
	}
	checkGolden(t, "openai", "request_turn1.golden.json", f.bodies[0])
	checkGolden(t, "openai", "request_turn3.golden.json", f.bodies[2])
}

func TestOpenAIWithoutKeySendsNoAuthorization(t *testing.T) {
	f, o := newFakeOpenAI(t, "", openaiOK()...)
	o.Probe(t.Context(), loadScenario(t))
	for i, h := range f.headers {
		if _, ok := h["Authorization"]; ok {
			t.Errorf("request %d: Authorization header sent without a key", i+1)
		}
	}
}

func TestOpenAIReplayOK(t *testing.T) {
	_, o := newFakeOpenAI(t, openaiFixtureKey, openaiOK()...)
	res := o.Probe(t.Context(), loadScenario(t))
	if len(res.Turns) != 3 {
		t.Fatalf("got %d turns, want 3: %+v", len(res.Turns), res.Turns)
	}
	// prompt_tokens includes cached ones; InputTokens must not.
	want := []struct{ in, read int }{{2013, 0}, {2021 - 1920, 1920}, {2029 - 1920, 1920}}
	for i, turn := range res.Turns {
		if turn.Error != "" || turn.StreamCut || !turn.ExpectOK || turn.HTTPStatus != 200 {
			t.Errorf("turn %d: not a clean success: %+v", i+1, turn)
		}
		if turn.InputTokens != want[i].in || turn.CacheReadTokens != want[i].read || turn.CacheWriteTokens != 0 {
			t.Errorf("turn %d: tokens in=%d read=%d write=%d, want %+v",
				i+1, turn.InputTokens, turn.CacheReadTokens, turn.CacheWriteTokens, want[i])
		}
		if turn.OutputTokens != 3 {
			t.Errorf("turn %d: output tokens %d, want 3", i+1, turn.OutputTokens)
		}
		if turn.TTFT <= 0 || turn.Total < turn.TTFT {
			t.Errorf("turn %d: ttft=%v total=%v", i+1, turn.TTFT, turn.Total)
		}
	}
}

func TestOpenAITTFTSkipsTheRoleOnlyChunk(t *testing.T) {
	_, o := newFakeOpenAI(t, openaiFixtureKey,
		reply{status: 200, fixture: "turn1.sse", pause: 80 * time.Millisecond},
		reply{status: 200, fixture: "turn2.sse"}, reply{status: 200, fixture: "turn3.sse"})
	res := o.Probe(t.Context(), loadScenario(t))
	if got := res.Turns[0].TTFT; got < 80*time.Millisecond {
		t.Errorf("TTFT %v counts the empty role chunk; want at least the 80ms pause before content", got)
	}
}

func TestOpenAIFailures(t *testing.T) {
	tests := []struct {
		name          string
		replies       []reply
		turns         int
		status        int
		providerError string
		errContains   string
		cut           bool
	}{
		{
			name:    "http 429 prefers the error code",
			replies: []reply{{status: 429, fixture: "rate_limited_429.json"}},
			turns:   1, status: 429, providerError: "rate_limit_exceeded", errContains: "Rate limit reached",
		},
		{
			name:    "http 401 quotes a masked key, which is redacted",
			replies: []reply{{status: 401, fixture: "invalid_key_401.json"}},
			turns:   1, status: 401, providerError: "invalid_api_key", errContains: "Incorrect API key provided: [redacted]. You can find",
		},
		{
			name:    "error chunk mid-stream falls back to the error type",
			replies: []reply{{status: 200, fixture: "stream_error.sse"}},
			turns:   1, status: 200, providerError: "server_error", errContains: "had an error",
		},
		{
			name:    "model calls a tool instead of answering",
			replies: []reply{{status: 200, fixture: "tool_call.sse"}},
			turns:   1, status: 200, errContains: "tool call instead of text",
		},
		{
			name:    "content filter without a category",
			replies: []reply{{status: 200, fixture: "content_filter.sse"}},
			turns:   1, status: 200, errContains: "refused",
		},
		{
			name:    "content filter names its categories, partial text ignored",
			replies: []reply{{status: 200, fixture: "content_filter_categories.sse"}},
			turns:   1, status: 200, errContains: "refused: self_harm,violence",
		},
		{
			name:    "a reasoning model spends its output limit reasoning (recorded, Groq gpt-oss-20b)",
			replies: []reply{{status: 200, fixture: "reasoning_length.sse"}},
			turns:   1, status: 200, errContains: "output limit reached while reasoning: 18 of 20 output tokens",
		},
		{
			name:    "stream ends without [DONE]",
			replies: []reply{{status: 200, fixture: "stream_cut.sse"}},
			turns:   1, status: 200, errContains: "stream ended before [DONE]", cut: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, o := newFakeOpenAI(t, openaiFixtureKey, tt.replies...)
			res := o.Probe(t.Context(), loadScenario(t))
			if len(res.Turns) != tt.turns {
				t.Fatalf("got %d turns, want %d", len(res.Turns), tt.turns)
			}
			last := res.Turns[len(res.Turns)-1]
			if last.HTTPStatus != tt.status || last.ProviderError != tt.providerError || last.StreamCut != tt.cut {
				t.Errorf("last turn: status=%d provider=%q cut=%v, want %d %q %v",
					last.HTTPStatus, last.ProviderError, last.StreamCut, tt.status, tt.providerError, tt.cut)
			}
			if last.ExpectOK || !strings.Contains(last.Error, tt.errContains) {
				t.Errorf("last turn: ExpectOK=%v Error=%q, want false and %q", last.ExpectOK, last.Error, tt.errContains)
			}
			if strings.Contains(last.Error, openaiFixtureKey) {
				t.Errorf("key leaked into %q", last.Error)
			}
		})
	}
}

func TestOpenAIWrongAnswerKeepsGoing(t *testing.T) {
	_, o := newFakeOpenAI(t, openaiFixtureKey, reply{status: 200, fixture: "wrong_answer.sse"},
		reply{status: 200, fixture: "turn2.sse"}, reply{status: 200, fixture: "turn3.sse"})
	res := o.Probe(t.Context(), loadScenario(t))
	if len(res.Turns) != 3 || res.Turns[0].ExpectOK || res.Turns[0].Error != "" || !res.Turns[1].ExpectOK {
		t.Fatalf("want 3 turns with only turn 1 failing its expectation, got %+v", res.Turns)
	}
}

func TestOpenAIReportedCost(t *testing.T) {
	r := openaiOK()
	r[0].fixture = "cost_byok.sse"
	_, o := newFakeOpenAI(t, openaiFixtureKey, r...)
	turn := o.Probe(t.Context(), loadScenario(t)).Turns[0]
	// With the user's own provider key, usage.cost is the gateway's fee:
	// the provider's charge is added to it.
	if want := 0.0000125 + 0.00025; !turn.CostReported || !near(turn.CostUSD, want) {
		t.Errorf("got cost %v reported %v, want %v", turn.CostUSD, turn.CostReported, want)
	}
	_, o = newFakeOpenAI(t, openaiFixtureKey, openaiOK()...)
	if turn := o.Probe(t.Context(), loadScenario(t)).Turns[0]; turn.CostReported || turn.CostUSD != 0 {
		t.Errorf("OpenAI itself reports no cost; got %v reported %v", turn.CostUSD, turn.CostReported)
	}
}

func TestOpenAITimeout(t *testing.T) {
	o := &OpenAI{URL: hangingServer(t), Model: "m"}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	res := o.Probe(ctx, loadScenario(t))
	if len(res.Turns) != 1 || res.Turns[0].Error != "timeout" || res.Turns[0].HTTPStatus != 0 {
		t.Fatalf("want one timed-out turn with no status, got %+v", res.Turns)
	}
}

func TestOpenAIReasoningIsNotTheFirstToken(t *testing.T) {
	_, o := newFakeOpenAI(t, openaiFixtureKey, reply{status: 200, fixture: "reasoning_length.sse"})
	turn := o.Probe(t.Context(), loadScenario(t)).Turns[0]
	if turn.TTFT != 0 || !turn.ReasoningLimit() || turn.OutputTokens != 20 || turn.InputTokens != 1177 {
		t.Errorf("got %+v, want no TTFT (no answer came), the limit named, usage read", turn)
	}
}

func TestOpenAITargetOptionsReachTheRequest(t *testing.T) {
	f, o := newFakeOpenAI(t, openaiFixtureKey, openaiOK()...)
	o.MaxOutputTokens, o.ReasoningEffort = 200, "low"
	o.Probe(t.Context(), loadScenario(t))
	var body map[string]any
	if err := json.Unmarshal(f.bodies[0], &body); err != nil {
		t.Fatal(err)
	}
	if body["max_tokens"] != 200.0 || body["reasoning_effort"] != "low" {
		t.Errorf("got max_tokens=%v reasoning_effort=%v, want 200 and low", body["max_tokens"], body["reasoning_effort"])
	}
	// Without them the request is the golden one: no reasoning_effort at all.
	f, o = newFakeOpenAI(t, openaiFixtureKey, openaiOK()...)
	o.Probe(t.Context(), loadScenario(t))
	if strings.Contains(string(f.bodies[0]), "reasoning_effort") {
		t.Errorf("reasoning_effort sent without being set: %s", f.bodies[0])
	}
}

// TestOpenAICacheMarkers: with CacheMarkers, the system prompt and the first
// user turn become content parts marked cache_control ephemeral, where the
// anthropic adapter puts its markers; every other message stays a string.
func TestOpenAICacheMarkers(t *testing.T) {
	f, o := newFakeOpenAI(t, openaiFixtureKey, openaiOK()...)
	o.CacheMarkers = true
	o.Probe(t.Context(), loadScenario(t))
	if len(f.bodies) != 3 {
		t.Fatalf("got %d requests, want 3", len(f.bodies))
	}
	checkGolden(t, "openai", "request_turn1_cache_markers.golden.json", f.bodies[0])
	checkGolden(t, "openai", "request_turn3_cache_markers.golden.json", f.bodies[2])

	var req struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(f.bodies[2], &req); err != nil {
		t.Fatal(err)
	}
	if len(req.Messages) != 6 {
		t.Fatalf("turn 3 sends %d messages, want 6", len(req.Messages))
	}
	for i, m := range req.Messages {
		marked := i <= 1 // the system prompt and the first user turn
		var parts []struct {
			Type         string `json:"type"`
			Text         string `json:"text"`
			CacheControl *struct {
				Type string `json:"type"`
			} `json:"cache_control"`
		}
		isParts := json.Unmarshal(m.Content, &parts) == nil
		switch {
		case marked && (!isParts || len(parts) != 1 || parts[0].Type != "text" || parts[0].Text == "" ||
			parts[0].CacheControl == nil || parts[0].CacheControl.Type != "ephemeral"):
			t.Errorf("message %d (%s): want one text part marked ephemeral, got %s", i, m.Role, m.Content)
		case !marked && isParts:
			t.Errorf("message %d (%s): want a plain string, got %s", i, m.Role, m.Content)
		}
	}
}

// Without CacheMarkers the request is the one TestOpenAIRequestGolden pins:
// the markers change nothing for a target that does not ask for them.
func TestOpenAIWithoutCacheMarkersSendsNoCacheControl(t *testing.T) {
	f, o := newFakeOpenAI(t, openaiFixtureKey, openaiOK()...)
	o.Probe(t.Context(), loadScenario(t))
	for i, body := range f.bodies {
		if strings.Contains(string(body), "cache_control") {
			t.Errorf("request %d sends cache_control without CacheMarkers", i+1)
		}
	}
}

// A gateway in front of Anthropic reports the tokens written to the cache in
// prompt_tokens_details.cache_write_tokens (OpenRouter), included in
// prompt_tokens like the cached ones: both leave InputTokens, so each is
// priced as what it is.
func TestOpenAICacheWriteTokens(t *testing.T) {
	_, o := newFakeOpenAI(t, openaiFixtureKey, reply{status: 200, fixture: "cache_write.sse"},
		reply{status: 200, fixture: "turn2.sse"}, reply{status: 200, fixture: "turn3.sse"})
	res := o.Probe(t.Context(), loadScenario(t))
	if turn := res.Turns[0]; turn.CacheWriteTokens != 1990 || turn.InputTokens != 23 || turn.CacheReadTokens != 0 {
		t.Errorf("turn 1: in=%d read=%d write=%d, want 23, 0 and 1990", turn.InputTokens, turn.CacheReadTokens, turn.CacheWriteTokens)
	}
}

func TestOpenAIOutputLimit(t *testing.T) {
	_, o := newFakeOpenAI(t, openaiFixtureKey, reply{status: 200, fixture: "output_limit.sse"})
	res := o.Probe(t.Context(), loadScenario(t))
	if len(res.Turns) != 1 {
		t.Fatalf("got %d turns, want 1: a cut answer is no history to replay", len(res.Turns))
	}
	turn := res.Turns[0]
	if want := "output limit reached: 20 of 20 output tokens"; turn.Error != want || !turn.OutputLimit() || turn.ReasoningLimit() || turn.ExpectOK {
		t.Errorf("got Error %q, OutputLimit %v, ExpectOK %v; want %q, true, false", turn.Error, turn.OutputLimit(), turn.ExpectOK, want)
	}
}

func TestOpenAIOutputLimitNamesTheTargetLimit(t *testing.T) {
	_, o := newFakeOpenAI(t, openaiFixtureKey, reply{status: 200, fixture: "output_limit.sse"})
	o.MaxOutputTokens = 64
	turn := o.Probe(t.Context(), loadScenario(t)).Turns[0]
	if want := "output limit reached: 20 of 64 output tokens"; turn.Error != want {
		t.Errorf("got %q, want %q", turn.Error, want)
	}
}

func TestOpenAIOutputLimitAfterTheExpectationIsASuccess(t *testing.T) {
	r := openaiOK()
	r[0].fixture = "output_limit_met.sse"
	_, o := newFakeOpenAI(t, openaiFixtureKey, r...)
	res := o.Probe(t.Context(), loadScenario(t))
	if len(res.Turns) != 3 || res.Turns[0].Error != "" || !res.Turns[0].ExpectOK {
		t.Fatalf("want 3 turns, turn 1 a success, got %+v", res.Turns)
	}
}
