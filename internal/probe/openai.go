package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/piplon-sh/piplon/internal/config"
	"github.com/piplon-sh/piplon/internal/scenario"
)

// OpenAI probes an OpenAI-compatible Chat Completions endpoint with a
// streamed request: OpenAI, OpenRouter, Groq, Together, LiteLLM, vLLM and
// Ollama's OpenAI API all speak it.
type OpenAI struct {
	URL    string // base URL including the version, for example https://api.openai.com/v1
	Model  string
	Key    config.Secret // empty sends no Authorization header
	Client *http.Client  // nil uses a client bounded only by the probe context
	// MaxOutputTokens replaces the scenario's output limit when not 0.
	MaxOutputTokens int
	// ReasoningEffort is sent as reasoning_effort when not empty.
	ReasoningEffort string
	// CacheMarkers sends the system prompt and the first user turn as text
	// parts marked cache_control ephemeral, where the anthropic adapter puts
	// its markers, for a gateway in front of a provider that caches only
	// what is marked. False sends both as plain strings.
	CacheMarkers bool
}

type openaiRequest struct {
	Model           string          `json:"model"`
	Messages        []openaiMessage `json:"messages"`
	Tools           []openaiTool    `json:"tools,omitempty"`
	MaxTokens       int             `json:"max_tokens"`
	ReasoningEffort string          `json:"reasoning_effort,omitempty"`
	Stream          bool            `json:"stream"`
	StreamOptions   streamOptions   `json:"stream_options"`
}

// streamOptions asks for a final usage chunk, the only place token counts
// appear in a streamed answer.
type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// openaiMessage holds its content as a string, or, marked for caching, as
// []openaiPart.
type openaiMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

// openaiPart is one text part of a message's content.
type openaiPart struct {
	Type         string        `json:"type"`
	Text         string        `json:"text"`
	CacheControl *cacheControl `json:"cache_control,omitempty"`
}

type openaiTool struct {
	Type     string         `json:"type"`
	Function openaiFunction `json:"function"`
}

type openaiFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type openaiChunk struct {
	Choices []struct {
		Delta struct {
			Content   string          `json:"content"`
			ToolCalls json.RawMessage `json:"tool_calls"`
			// What a reasoning model thinks before it answers: reasoning on
			// Groq and OpenRouter, reasoning_content on vLLM and DeepSeek.
			Reasoning        string `json:"reasoning"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
		// Some servers name what a content filter caught (Azure OpenAI).
		ContentFilterResults map[string]struct {
			Filtered bool `json:"filtered"`
		} `json:"content_filter_results"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		PromptTokensDetails struct {
			CachedTokens int `json:"cached_tokens"`
			// Written to the cache, from a gateway in front of a provider
			// that reports it (OpenRouter); included in PromptTokens.
			CacheWriteTokens int `json:"cache_write_tokens"`
		} `json:"prompt_tokens_details"`
		CompletionTokensDetails struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
		// What the request cost in USD, as a gateway such as OpenRouter
		// reports it. With a key of the user's own (is_byok) it is the
		// gateway's fee alone, and the provider's charge is
		// cost_details.upstream_inference_cost.
		Cost        *float64 `json:"cost"`
		IsBYOK      bool     `json:"is_byok"`
		CostDetails struct {
			UpstreamInferenceCost float64 `json:"upstream_inference_cost"`
		} `json:"cost_details"`
	} `json:"usage"`
	Error *apiError `json:"error"`
}

// Probe runs every turn of s as one conversation, with the same stopping
// rules as Anthropic.Probe. Prompt caching is automatic on OpenAI itself, so
// cache markers are sent only with CacheMarkers; cached prompt tokens are
// reported as cache reads.
func (o *OpenAI) Probe(ctx context.Context, s *scenario.Scenario) Result {
	var res Result
	msgs := []openaiMessage{o.message("system", s.SystemPrompt(), true)}
	for i, st := range s.Turns {
		msgs = append(msgs, o.message(st.Role, st.Content, i == 0))
		turn, reply := o.turn(ctx, s, msgs)
		turn.Error = redact(turn.Error, o.Key) // transport errors too
		judge(&turn, reply, st.Expect.Contains, maxOutput(o.MaxOutputTokens, s))
		res.Turns = append(res.Turns, turn)
		if turn.Error != "" {
			break
		}
		msgs = append(msgs, openaiMessage{Role: "assistant", Content: reply})
	}
	return res
}

// message is a message with text as its content: a plain string, or, when
// marked and CacheMarkers is on, one text part marked for caching.
func (o *OpenAI) message(role, text string, marked bool) openaiMessage {
	if !o.CacheMarkers || !marked {
		return openaiMessage{Role: role, Content: text}
	}
	return openaiMessage{Role: role, Content: []openaiPart{{Type: "text", Text: text, CacheControl: ephemeral}}}
}

func (o *OpenAI) request(s *scenario.Scenario, msgs []openaiMessage) openaiRequest {
	tools := make([]openaiTool, len(s.Tools))
	for i, t := range s.Tools {
		tools[i] = openaiTool{Type: "function", Function: openaiFunction{Name: t.Name, Description: t.Description, Parameters: t.Parameters}}
	}
	return openaiRequest{
		Model:           o.Model,
		Messages:        msgs,
		Tools:           tools,
		MaxTokens:       maxOutput(o.MaxOutputTokens, s),
		ReasoningEffort: o.ReasoningEffort,
		Stream:          true,
		StreamOptions:   streamOptions{IncludeUsage: true},
	}
}

func (o *OpenAI) turn(ctx context.Context, s *scenario.Scenario, msgs []openaiMessage) (Turn, string) {
	turn := Turn{Start: time.Now()}
	body, err := json.Marshal(o.request(s, msgs))
	if err != nil {
		turn.Error = "encode request: " + err.Error()
		return turn, ""
	}
	header := http.Header{}
	if o.Key != "" {
		header.Set("Authorization", "Bearer "+o.Key.Reveal())
	}
	resp, wrote, err := post(ctx, o.Client, strings.TrimRight(o.URL, "/")+"/chat/completions", header, body, turn.Start, nil)
	if err != nil {
		turn.Total = time.Since(turn.Start)
		turn.Error = transportError(ctx, err)
		return turn, ""
	}
	defer func() { _ = resp.Body.Close() }()
	turn.HTTPStatus = resp.StatusCode
	if resp.StatusCode != http.StatusOK {
		readHTTPError(resp, &turn, o.Key)
		turn.Total = time.Since(turn.Start)
		return turn, ""
	}
	reply := readOpenAIStream(ctx, resp.Body, &turn, wrote, o.Key)
	turn.Total = time.Since(turn.Start)
	return turn, reply
}

// readOpenAIStream fills turn from the chunk stream and returns the text.
// TTFT stops at the first chunk carrying content or a tool call, not at the
// role-only chunk servers send first, nor at reasoning: the application
// waits for the answer. A stream that stops on its output limit while still
// reasoning, with no answer, is recorded as such, not as an empty reply.
func readOpenAIStream(ctx context.Context, body io.Reader, turn *Turn, wrote func() time.Time, key config.Secret) string {
	var text strings.Builder
	var gotDelta, done, toolCall, refused, reasoned bool
	var finish string
	var reasoningTokens int
	var filtered []string
	err := readSSE(body, func(_ string, data []byte) bool {
		if string(data) == "[DONE]" {
			done = true
			return false
		}
		var ch openaiChunk
		if err := json.Unmarshal(data, &ch); err != nil {
			turn.Error = "unreadable stream chunk"
			return false
		}
		if ch.Error != nil {
			turn.ProviderError = ch.Error.kind()
			turn.Error = providerMessage(ch.Error.kind(), ch.Error.Message, key)
			return false
		}
		for _, c := range ch.Choices {
			hasToolCall := len(c.Delta.ToolCalls) > 0 && string(c.Delta.ToolCalls) != "null"
			toolCall = toolCall || hasToolCall
			if !gotDelta && (c.Delta.Content != "" || hasToolCall) {
				gotDelta = true
				turn.TTFT = time.Since(wrote())
			}
			text.WriteString(c.Delta.Content)
			reasoned = reasoned || c.Delta.Reasoning != "" || c.Delta.ReasoningContent != ""
			if c.FinishReason != "" {
				finish = c.FinishReason
			}
			if c.FinishReason == "content_filter" {
				refused = true
				for name, r := range c.ContentFilterResults {
					if r.Filtered {
						filtered = append(filtered, name)
					}
				}
			}
		}
		if u := ch.Usage; u != nil {
			d := u.PromptTokensDetails
			turn.CacheReadTokens, turn.CacheWriteTokens = d.CachedTokens, d.CacheWriteTokens
			turn.InputTokens = u.PromptTokens - d.CachedTokens - d.CacheWriteTokens
			turn.OutputTokens = u.CompletionTokens
			reasoningTokens = u.CompletionTokensDetails.ReasoningTokens
			if u.Cost != nil {
				turn.CostUSD, turn.CostReported = *u.Cost, true
				if u.IsBYOK {
					turn.CostUSD += u.CostDetails.UpstreamInferenceCost
				}
			}
		}
		return true
	})
	switch {
	case turn.Error != "":
	case err != nil:
		turn.Error = transportError(ctx, err)
		turn.StreamCut = ctx.Err() == nil
	case !done:
		turn.StreamCut = true
		turn.Error = "stream ended before [DONE]"
	case refused:
		slices.Sort(filtered)
		turn.Error = refusal(strings.Join(filtered, ","))
	case text.Len() == 0 && !toolCall && finish == "length" && (reasoned || reasoningTokens > 0):
		turn.Error = errReasoningLimit
		if reasoningTokens > 0 {
			turn.Error = fmt.Sprintf("%s: %d of %d output tokens", errReasoningLimit, reasoningTokens, turn.OutputTokens)
		}
	case text.Len() == 0 && toolCall:
		turn.Error = errToolCall
	case text.Len() == 0:
		turn.Error = "empty reply"
	case finish == "length":
		turn.Error = errOutputLimit // judged against the expectation by judge
	}
	return text.String()
}
