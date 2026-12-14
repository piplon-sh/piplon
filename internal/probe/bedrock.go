package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/piplon-sh/piplon/internal/scenario"
)

// Signer authenticates a Bedrock request. It is called on the finished
// request, every header set, with its body, just before it is sent.
type Signer interface {
	Sign(r *http.Request, body []byte) error
}

// Bedrock probes the Amazon Bedrock ConverseStream API.
type Bedrock struct {
	URL    string // base URL; empty uses https://bedrock-runtime.<Region>.amazonaws.com
	Region string
	Model  string // model or inference profile ID, or its ARN
	Signer Signer // required: a request is never sent unsigned
	Client *http.Client
	// MaxOutputTokens replaces the scenario's output limit when not 0.
	MaxOutputTokens int
}

type bedrockRequest struct {
	System          []bedrockBlock     `json:"system"`
	Messages        []bedrockMessage   `json:"messages"`
	InferenceConfig bedrockInference   `json:"inferenceConfig"`
	ToolConfig      *bedrockToolConfig `json:"toolConfig,omitempty"`
}

// bedrockBlock is a content block: text, or a cache point that marks the
// prompt before it for caching.
type bedrockBlock struct {
	Text       string      `json:"text,omitempty"`
	CachePoint *cachePoint `json:"cachePoint,omitempty"`
}

type cachePoint struct {
	Type string `json:"type"`
}

var cacheHere = bedrockBlock{CachePoint: &cachePoint{Type: "default"}}

type bedrockMessage struct {
	Role    string         `json:"role"`
	Content []bedrockBlock `json:"content"`
}

type bedrockInference struct {
	MaxTokens int `json:"maxTokens"`
}

type bedrockToolConfig struct {
	Tools []bedrockTool `json:"tools"`
}

type bedrockTool struct {
	ToolSpec struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		InputSchema struct {
			JSON map[string]any `json:"json"`
		} `json:"inputSchema"`
	} `json:"toolSpec"`
}

// bedrockEvent covers the payload of every streamed event piplon reads.
type bedrockEvent struct {
	Start struct {
		ToolUse *struct{} `json:"toolUse"`
	} `json:"start"`
	Delta struct {
		Text             string    `json:"text"`
		ReasoningContent *struct{} `json:"reasoningContent"`
		ToolUse          *struct{} `json:"toolUse"`
	} `json:"delta"`
	StopReason string `json:"stopReason"`
	Usage      struct {
		InputTokens           int `json:"inputTokens"`
		OutputTokens          int `json:"outputTokens"`
		CacheReadInputTokens  int `json:"cacheReadInputTokens"`
		CacheWriteInputTokens int `json:"cacheWriteInputTokens"`
	} `json:"usage"`
	Message string `json:"message"` // of an exception
}

// Probe runs every turn of s as one conversation, with the same stopping
// rules as Anthropic.Probe and cache points where Anthropic puts its cache
// markers: after the system prompt and after the first user turn.
func (b *Bedrock) Probe(ctx context.Context, s *scenario.Scenario) Result {
	var res Result
	var msgs []bedrockMessage
	for i, st := range s.Turns {
		user := []bedrockBlock{{Text: st.Content}}
		if i == 0 {
			user = append(user, cacheHere)
		}
		msgs = append(msgs, bedrockMessage{Role: st.Role, Content: user})
		turn, reply := b.turn(ctx, s, msgs)
		turn.Error = redact(turn.Error, "") // transport and signing errors too
		judge(&turn, reply, st.Expect.Contains, maxOutput(b.MaxOutputTokens, s))
		res.Turns = append(res.Turns, turn)
		if turn.Error != "" {
			break
		}
		msgs = append(msgs, bedrockMessage{Role: "assistant", Content: []bedrockBlock{{Text: reply}}})
	}
	return res
}

func (b *Bedrock) request(s *scenario.Scenario, msgs []bedrockMessage) bedrockRequest {
	req := bedrockRequest{
		System:          []bedrockBlock{{Text: s.SystemPrompt()}, cacheHere},
		Messages:        msgs,
		InferenceConfig: bedrockInference{MaxTokens: maxOutput(b.MaxOutputTokens, s)},
	}
	if len(s.Tools) > 0 {
		req.ToolConfig = &bedrockToolConfig{Tools: make([]bedrockTool, len(s.Tools))}
		for i, t := range s.Tools {
			spec := &req.ToolConfig.Tools[i].ToolSpec
			spec.Name, spec.Description, spec.InputSchema.JSON = t.Name, t.Description, t.Parameters
		}
	}
	return req
}

// endpoint is the ConverseStream URL for the target's model.
func (b *Bedrock) endpoint() string {
	base := strings.TrimRight(b.URL, "/")
	if base == "" {
		base = "https://bedrock-runtime." + b.Region + ".amazonaws.com"
	}
	return base + "/model/" + escapeModelID(b.Model) + "/converse-stream"
}

// escapeModelID percent-encodes every byte of id but the unreserved ones
// (RFC 3986), as AWS does: the colon of a versioned ID and the slash of an
// ARN must not reach the path as is, or the signature would not match.
func escapeModelID(id string) string {
	var sb strings.Builder
	for i := range len(id) {
		c := id[i]
		if 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~' {
			sb.WriteByte(c)
		} else {
			fmt.Fprintf(&sb, "%%%02X", c)
		}
	}
	return sb.String()
}

// turn sends one request and measures it. It returns the answer text.
func (b *Bedrock) turn(ctx context.Context, s *scenario.Scenario, msgs []bedrockMessage) (Turn, string) {
	turn := Turn{Start: time.Now()}
	body, err := json.Marshal(b.request(s, msgs))
	if err != nil {
		turn.Error = "encode request: " + err.Error()
		return turn, ""
	}
	var signErr error
	sign := func(r *http.Request) error {
		if b.Signer == nil {
			signErr = errors.New("no signer")
		} else {
			signErr = b.Signer.Sign(r, body)
		}
		return signErr
	}
	resp, wrote, err := post(ctx, b.Client, b.endpoint(), nil, body, turn.Start, sign)
	if err != nil {
		turn.Total = time.Since(turn.Start)
		turn.Error = transportError(ctx, err)
		if signErr != nil {
			turn.Error = errSign + ": " + signErr.Error()
		}
		return turn, ""
	}
	defer func() { _ = resp.Body.Close() }()
	turn.HTTPStatus = resp.StatusCode
	if resp.StatusCode != http.StatusOK {
		readBedrockError(resp, &turn)
		turn.Total = time.Since(turn.Start)
		return turn, ""
	}
	reply := readBedrockStream(ctx, resp.Body, &turn, wrote)
	turn.Total = time.Since(turn.Start)
	return turn, reply
}

// readBedrockError records a non-200 answer. AWS names the error in the
// X-Amzn-ErrorType header (ThrottlingException:http://…), else in the body's
// __type (com.amazon.coral.service#AccessDeniedException).
func readBedrockError(resp *http.Response, turn *Turn) {
	var body struct {
		Type    string `json:"__type"`
		Message string `json:"message"` // also matches Message
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	_ = json.Unmarshal(raw, &body)
	kind, _, _ := strings.Cut(resp.Header.Get("X-Amzn-ErrorType"), ":")
	if kind == "" {
		kind, _, _ = strings.Cut(body.Type[strings.LastIndex(body.Type, "#")+1:], ":")
	}
	if kind == "" {
		turn.Error = fmt.Sprintf("http %d", resp.StatusCode)
		return
	}
	turn.ProviderError = kind
	turn.Error = fmt.Sprintf("http %d: %s", resp.StatusCode, providerMessage(kind, body.Message, ""))
}

// exceptionName turns a streamed exception type (throttlingException) into
// the name the HTTP error carries (ThrottlingException), so both read alike.
func exceptionName(s string) string {
	if s == "" {
		return "exception"
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// readBedrockStream fills turn from the event stream and returns the text.
// A complete answer ends with messageStop, then metadata with the usage.
func readBedrockStream(ctx context.Context, body io.Reader, turn *Turn, wrote func() time.Time) string {
	var text strings.Builder
	var stopped, done, toolUse, reasoned bool
	var stopReason string
	err := readEventStream(body, func(m esMessage) bool {
		switch m.Headers[":message-type"] {
		case "exception":
			var ev bedrockEvent
			_ = json.Unmarshal(m.Payload, &ev)
			turn.ProviderError = exceptionName(m.Headers[":exception-type"])
			turn.Error = providerMessage(turn.ProviderError, ev.Message, "")
			return false
		case "error":
			turn.ProviderError = m.Headers[":error-code"]
			turn.Error = providerMessage(turn.ProviderError, m.Headers[":error-message"], "")
			return false
		}
		var ev bedrockEvent
		if err := json.Unmarshal(m.Payload, &ev); err != nil {
			turn.Error = "unreadable stream event"
			return false
		}
		switch m.Headers[":event-type"] {
		case "contentBlockStart":
			toolUse = toolUse || ev.Start.ToolUse != nil
		case "contentBlockDelta":
			reasoned = reasoned || ev.Delta.ReasoningContent != nil
			toolUse = toolUse || ev.Delta.ToolUse != nil
			if ev.Delta.Text != "" {
				if text.Len() == 0 {
					turn.TTFT = time.Since(wrote())
				}
				text.WriteString(ev.Delta.Text)
			}
		case "messageStop":
			stopped, stopReason = true, ev.StopReason
		case "metadata":
			u := ev.Usage
			turn.InputTokens, turn.OutputTokens = u.InputTokens, u.OutputTokens
			turn.CacheReadTokens, turn.CacheWriteTokens = u.CacheReadInputTokens, u.CacheWriteInputTokens
			done = stopped
			return !done
		}
		return true
	})
	switch {
	case turn.Error != "":
	case err != nil:
		turn.Error = transportError(ctx, err)
		turn.StreamCut = ctx.Err() == nil
	case !stopped:
		turn.StreamCut = true
		turn.Error = "stream ended before messageStop"
	case !done:
		turn.StreamCut = true
		turn.Error = "stream ended before metadata"
	case stopReason == "guardrail_intervened" || stopReason == "content_filtered":
		turn.Error = refusal(stopReason)
	case text.Len() == 0 && reasoned && stopReason == "max_tokens":
		turn.Error = errReasoningLimit
	case text.Len() == 0 && (toolUse || stopReason == "tool_use"):
		turn.Error = errToolCall
	case text.Len() == 0:
		turn.Error = "empty reply"
	case stopReason == "max_tokens":
		turn.Error = errOutputLimit // judged against the expectation by judge
	}
	return text.String()
}
