package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/piplon-sh/piplon/internal/config"
	"github.com/piplon-sh/piplon/internal/version"
)

const (
	maxErrorBody    = 64 << 10
	maxErrorMessage = 200
)

// errToolCall is recorded when a turn answers with a tool call and no text:
// the scenario asks for text, and there is nothing to carry forward.
const errToolCall = "tool call instead of text"

// ToolCall reports whether the turn answered with a tool call and no text.
func (t Turn) ToolCall() bool { return t.Error == errToolCall }

// errRefused starts the error of a turn the model declined to answer, with
// the provider's category after a colon when it gives one ("refused: bio").
// It is not an empty reply: the model did answer, with a refusal.
const errRefused = "refused"

// errReasoningLimit starts the error of a turn whose output limit ran out
// while the model was still reasoning, before any answer.
const errReasoningLimit = "output limit reached while reasoning"

// errOutputLimit starts the error of a turn whose answer was cut by the
// output limit and missed its expectation: "output limit reached: 64 of 64
// output tokens", the tokens written of the limit asked for. A cut answer
// that still met its expectation is not an error.
const errOutputLimit = "output limit reached"

// errSign starts the error of a turn that could not be signed, so nothing
// was sent: "sign request: aws credentials: …".
const errSign = "sign request"

// SigningFailed reports whether the turn could not be signed, so it was
// never sent: the host lacks usable credentials, the provider did nothing.
func (t Turn) SigningFailed() bool { return strings.HasPrefix(t.Error, errSign+": ") }

// ReasoningLimit reports whether the turn's output limit ran out while the
// model was still reasoning: the target needs a lower reasoning effort or a
// higher output limit, the provider is not failing.
func (t Turn) ReasoningLimit() bool { return strings.HasPrefix(t.Error, errReasoningLimit) }

// OutputLimit reports whether the turn's answer was cut by the output limit
// before it met its expectation: the target needs a higher output limit, the
// provider is not failing. A reasoning model that ran out before answering
// is ReasoningLimit instead.
func (t Turn) OutputLimit() bool { return strings.HasPrefix(t.Error, errOutputLimit+": ") }

// judge sets the turn's ExpectOK from its reply. An answer the reader marked
// as cut by the output limit (errOutputLimit alone) is an error only when it
// missed want, so a cut answer that met its expectation stays a success.
// limit is the output limit the request asked for.
func judge(t *Turn, reply, want string, limit int) {
	met := strings.Contains(reply, want)
	if t.Error == errOutputLimit {
		t.Error = ""
		if !met {
			t.Error = fmt.Sprintf("%s: %d of %d output tokens", errOutputLimit, t.OutputTokens, limit)
		}
	}
	t.ExpectOK = t.Error == "" && met
}

// Refused reports whether the model declined to answer this turn.
func (t Turn) Refused() bool {
	return t.Error == errRefused || strings.HasPrefix(t.Error, errRefused+": ")
}

func refusal(category string) string {
	if category == "" {
		return errRefused
	}
	return errRefused + ": " + category
}

// defaultClient has no timeout of its own: the probe context bounds it.
var defaultClient = &http.Client{}

// post sends a JSON body. Besides the response it returns a function giving
// the instant the request was fully written, where TTFT starts; before that
// instant is known it falls back to start. sign, when not nil, is called on
// the finished request, every header set, just before it is sent; its error
// is returned as is, and nothing is sent.
func post(ctx context.Context, client *http.Client, url string, header http.Header, body []byte, start time.Time,
	sign func(*http.Request) error) (*http.Response, func() time.Time, error) {
	// The transport calls WroteRequest from its own goroutine.
	var wrote atomic.Pointer[time.Time]
	trace := &httptrace.ClientTrace{WroteRequest: func(httptrace.WroteRequestInfo) {
		now := time.Now()
		wrote.Store(&now)
	}}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	for name, values := range header {
		req.Header[name] = values
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "piplon/"+version.Version)
	if sign != nil {
		if err := sign(req); err != nil {
			return nil, nil, err
		}
	}
	if client == nil {
		client = defaultClient
	}
	resp, err := client.Do(req)
	return resp, func() time.Time {
		if w := wrote.Load(); w != nil {
			return *w
		}
		return start
	}, err
}

// apiError is the error envelope both providers use: {"error": {...}}.
// OpenAI-compatible servers add a code that may be a string, a number or null.
type apiError struct {
	Type    string          `json:"type"`
	Code    json.RawMessage `json:"code"`
	Message string          `json:"message"`
}

// kind is the most specific error name available: the code when it is a
// non-empty string, else the type.
func (e apiError) kind() string {
	var code string
	if json.Unmarshal(e.Code, &code) == nil && code != "" {
		return code
	}
	return e.Type
}

// readHTTPError records a non-200 answer.
func readHTTPError(resp *http.Response, turn *Turn, key config.Secret) {
	var body struct {
		Error apiError `json:"error"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	if json.Unmarshal(raw, &body) != nil || body.Error.kind() == "" {
		turn.Error = fmt.Sprintf("http %d", resp.StatusCode)
		return
	}
	turn.ProviderError = body.Error.kind()
	turn.Error = fmt.Sprintf("http %d: %s", resp.StatusCode, providerMessage(body.Error.kind(), body.Error.Message, key))
}

// keyLike matches what a provider message may quote of a key: a whole key
// by its known prefix, masked or not (sk-, sk-ant-, sk-proj-, gsk_, xai-,
// AIza), an AWS access key ID (AKIA, ASIA), or a masked fragment with the
// characters it leaves visible.
var keyLike = regexp.MustCompile(`(?:sk-|gsk_|xai-|AIza)[A-Za-z0-9_*-]{6,}|\b(?:AKIA|ASIA)[A-Z0-9]{16}\b|\*{4,}[A-Za-z0-9_-]*`)

// minRedactedKey is the shortest key replaced by its exact value; a shorter
// one could match ordinary words of a message.
const minRedactedKey = 8

// redact replaces the target's key, by its exact value, and anything
// key-like in s.
func redact(s string, key config.Secret) string {
	if k := key.Reveal(); len(k) >= minRedactedKey {
		s = strings.ReplaceAll(s, k, "[redacted]")
	}
	return keyLike.ReplaceAllString(s, "[redacted]")
}

// providerMessage names a provider error. The message is redacted before it
// is cut to length, so a cut cannot leave part of a key unmatched: it goes to
// logs, the store and notifications.
func providerMessage(kind, msg string, key config.Secret) string {
	msg = redact(msg, key)
	if r := []rune(msg); len(r) > maxErrorMessage {
		msg = string(r[:maxErrorMessage]) + "…"
	}
	return kind + ": " + msg
}

// transportError names a failure that produced no usable HTTP answer.
func transportError(ctx context.Context, err error) string {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "timeout"
	case errors.Is(ctx.Err(), context.Canceled):
		return "canceled"
	default:
		// net/http quotes the method and the full URL, which may carry a
		// gateway's account or token in its path; the cause is enough.
		var ue *url.Error
		if errors.As(err, &ue) {
			return ue.Err.Error()
		}
		return err.Error()
	}
}
