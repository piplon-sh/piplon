package probe

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/piplon-sh/piplon/internal/config"
)

// recordedReplies lists testdata/<provider>/recorded/turnN.sse, or skips the
// test when nothing was recorded yet.
func recordedReplies(t *testing.T, provider string) []reply {
	t.Helper()
	var replies []reply
	for i := 1; ; i++ {
		name := filepath.Join("recorded", "turn"+strconv.Itoa(i)+".sse")
		if _, err := os.Stat(filepath.Join("testdata", provider, name)); err != nil {
			break
		}
		replies = append(replies, reply{status: 200, fixture: name})
	}
	if len(replies) == 0 {
		t.Skipf("no recordings in testdata/%s/recorded; run: go run ./tools/record --format %s --model <model>", provider, provider)
	}
	return replies
}

// checkRecorded asserts what any real, successful probe must show. Exact
// numbers depend on the recording, so they are logged, not pinned.
func checkRecorded(t *testing.T, res Result, want int) {
	t.Helper()
	if len(res.Turns) != want {
		t.Fatalf("got %d turns, want %d", len(res.Turns), want)
	}
	for i, turn := range res.Turns {
		if turn.Error != "" || turn.StreamCut || turn.HTTPStatus != 200 {
			t.Errorf("turn %d failed on a recorded success: %+v", i+1, turn)
		}
		if turn.InputTokens+turn.CacheReadTokens+turn.CacheWriteTokens == 0 || turn.OutputTokens == 0 {
			t.Errorf("turn %d: no usage parsed from the recording: %+v", i+1, turn)
		}
		// TTFT and total measure the local replay server, not the provider.
		t.Logf("turn %d: expect_ok=%v in=%d out=%d cache_read=%d cache_write=%d ttft=%v total=%v",
			i+1, turn.ExpectOK, turn.InputTokens, turn.OutputTokens, turn.CacheReadTokens, turn.CacheWriteTokens, turn.TTFT, turn.Total)
	}
}

func TestAnthropicRecorded(t *testing.T) {
	replies := recordedReplies(t, "anthropic")
	_, url := newFakeServer(t, "anthropic", replies...)
	a := &Anthropic{URL: url, Model: "recorded", Key: config.Secret("k")}
	checkRecorded(t, a.Probe(t.Context(), loadScenario(t)), len(replies))
}

func TestOpenAIRecorded(t *testing.T) {
	replies := recordedReplies(t, "openai")
	_, url := newFakeServer(t, "openai", replies...)
	o := &OpenAI{URL: url, Model: "recorded", Key: config.Secret("k")}
	checkRecorded(t, o.Probe(t.Context(), loadScenario(t)), len(replies))
}

// TestGroqRecorded replays Groq's OpenAI-compatible answers through the
// openai adapter.
func TestGroqRecorded(t *testing.T) {
	replies := recordedReplies(t, "groq")
	_, url := newFakeServer(t, "groq", replies...)
	o := &OpenAI{URL: url, Model: "recorded", Key: config.Secret("k")}
	checkRecorded(t, o.Probe(t.Context(), loadScenario(t)), len(replies))
}

// TestGroqRecordedErrors replays real error answers: a model that does not
// exist, which piplon judges gone, and a wrong key. Each case is skipped
// until it is recorded.
func TestGroqRecordedErrors(t *testing.T) {
	for _, tt := range []struct {
		file   string
		status int
	}{
		{"model_not_found_404.json", 404},
		{"invalid_key_401.json", 401},
	} {
		t.Run(tt.file, func(t *testing.T) {
			if _, err := os.Stat(filepath.Join("testdata", "groq", tt.file)); err != nil {
				t.Skipf("not recorded; run: go run ./tools/record --format groq ... --save-error %s", tt.file)
			}
			_, url := newFakeServer(t, "groq", reply{status: tt.status, fixture: tt.file})
			o := &OpenAI{URL: url, Model: "recorded", Key: config.Secret("gsk_recorded_key")}
			res := o.Probe(t.Context(), loadScenario(t))
			if len(res.Turns) != 1 {
				t.Fatalf("got %d turns, want the conversation to stop at turn 1", len(res.Turns))
			}
			turn := res.Turns[0]
			want := "http " + strconv.Itoa(tt.status) + ": "
			if turn.HTTPStatus != tt.status || turn.ProviderError == "" || !strings.HasPrefix(turn.Error, want) || turn.ExpectOK {
				t.Errorf("got %+v, want status %d with the provider's error named", turn, tt.status)
			}
			t.Logf("provider_error=%q error=%q", turn.ProviderError, turn.Error)
		})
	}
}

// TestBedrockRecorded replays real ConverseStream frames. Beyond what any
// success shows, it checks that inputTokens leaves out the tokens read from
// the cache, as the adapter assumes; if Bedrock counted them, InputTokens
// would need them subtracted, as the openai adapter does.
func TestBedrockRecorded(t *testing.T) {
	var replies []bedrockReply
	for i := 1; ; i++ {
		name := filepath.Join("recorded", "turn"+strconv.Itoa(i)+".eventstream")
		if _, err := os.Stat(filepath.Join("testdata", "bedrock", name)); err != nil {
			break
		}
		replies = append(replies, bedrockReply{status: 200, fixture: name})
	}
	if len(replies) == 0 {
		t.Skip("no recordings in testdata/bedrock/recorded; see testdata/bedrock/README.md")
	}
	_, b, _ := newFakeBedrock(t, replies...)
	res := b.Probe(t.Context(), loadScenario(t))
	checkRecorded(t, res, len(replies))
	for i, turn := range res.Turns {
		if turn.CacheReadTokens > 0 && turn.InputTokens >= turn.CacheReadTokens {
			t.Errorf("turn %d: inputTokens %d with %d read from the cache: it seems to include them", i+1, turn.InputTokens, turn.CacheReadTokens)
		}
	}
}

// TestBedrockRecordedErrors replays real error bodies. The error type comes
// in a header, which the record tool never saves: the table gives the type
// the tool printed. Each message must hold what analyze looks for. Each case
// is skipped until it is recorded.
func TestBedrockRecordedErrors(t *testing.T) {
	for _, tt := range []struct {
		file, errorType string
		status          int
		contains        string // what analyze matches in the message, if anything
	}{
		{"model_invalid_400.json", "ValidationException", 400, "model identifier is invalid"},
		{"on_demand_unsupported_400.json", "ValidationException", 400, "on-demand throughput"},
		{"denied_403.json", "AccessDeniedException", 403, ""},
		{"model_legacy_404.json", "ResourceNotFoundException", 404, "marked by provider as Legacy"},
		{"use_case_missing_404.json", "ResourceNotFoundException", 404, "use case details have not been submitted"},
		{"temperature_deprecated_400.json", "ValidationException", 400, "is deprecated for this model"},
		{"model_not_available_403.json", "AccessDeniedException", 403, "is not available for this account"},
	} {
		t.Run(tt.file, func(t *testing.T) {
			if _, err := os.Stat(filepath.Join("testdata", "bedrock", tt.file)); err != nil {
				t.Skipf("not recorded; see testdata/bedrock/README.md")
			}
			_, b, _ := newFakeBedrock(t, bedrockReply{status: tt.status, fixture: tt.file, errorType: tt.errorType})
			res := b.Probe(t.Context(), loadScenario(t))
			if len(res.Turns) != 1 {
				t.Fatalf("got %d turns, want the conversation to stop at turn 1", len(res.Turns))
			}
			turn := res.Turns[0]
			if turn.HTTPStatus != tt.status || turn.ProviderError != tt.errorType || !strings.Contains(turn.Error, tt.contains) {
				t.Errorf("got %+v, want status %d, %s, and %q in the message", turn, tt.status, tt.errorType, tt.contains)
			}
			t.Logf("error=%q", turn.Error)
		})
	}
}

// TestOpenRouterRecorded replays answers recorded through OpenRouter, an
// OpenAI-format gateway, to an Anthropic model, with cache markers. The
// gateway must keep the markers: turns 2 and 3 read the cache.
func TestOpenRouterRecorded(t *testing.T) {
	replies := recordedReplies(t, "openrouter")
	_, url := newFakeServer(t, "openrouter", replies...)
	o := &OpenAI{URL: url, Model: "recorded", Key: config.Secret("k"), CacheMarkers: true}
	res := o.Probe(t.Context(), loadScenario(t))
	checkRecorded(t, res, len(replies))
	if turn := res.Turns[0]; turn.CacheWriteTokens == 0 || turn.InputTokens >= turn.CacheWriteTokens {
		t.Errorf("turn 1: in=%d write=%d, want the write read from cache_write_tokens and left out of the input",
			turn.InputTokens, turn.CacheWriteTokens)
	}
	for i, turn := range res.Turns[1:] {
		if turn.CacheReadTokens == 0 {
			t.Errorf("turn %d read no cache through the gateway, markers sent", i+2)
		}
	}
	for i, want := range []float64{0.0002514, 0.00002462, 0.00002662} {
		if turn := res.Turns[i]; !turn.CostReported || !near(turn.CostUSD, want) {
			t.Errorf("turn %d: cost %v reported %v, want usage.cost %v", i+1, turn.CostUSD, turn.CostReported, want)
		}
	}
}
