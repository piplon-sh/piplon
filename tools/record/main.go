// Command record runs one real probe and saves the provider's raw streamed
// answers as replay fixtures under internal/probe/testdata/<format>/recorded/.
//
// It is a development tool, not part of the piplon binary. It costs one real
// probe (a few cents, nothing on Groq's free plan) and needs a key in the
// environment:
//
//	ANTHROPIC_API_KEY=... go run ./tools/record --format anthropic --model claude-sonnet-4-5
//	OPENAI_API_KEY=... go run ./tools/record --format openai --model gpt-4o-mini
//	GROQ_API_KEY=... go run ./tools/record --format groq --model llama-3.1-8b-instant
//
// groq probes Groq's OpenAI-compatible API with the openai adapter.
//
// bedrock takes no key: it signs with AWS credentials from the default chain,
// or from the shared config profile --profile names, as piplon does, and
// needs --region. The answers are binary AWS event streams, saved byte for
// byte as turnN.eventstream: a frame cannot be scrubbed without breaking its
// checksums, so nothing is written if one holds an id or an ARN. An error
// body is JSON and loses its AWS account IDs and caller names (the role,
// user or session after assumed-role/, user/, role/).
//
//	AWS_PROFILE=... go run ./tools/record --format bedrock --region eu-west-1 --model eu.anthropic.claude-sonnet-4-5-20250929-v1:0
//
// --max-output-tokens and --reasoning-effort set what the target options
// max_output_tokens and reasoning_effort set, so a reasoning model can be
// recorded as piplon would probe it:
//
//	go run ./tools/record --format groq --model openai/gpt-oss-20b --reasoning-effort low --max-output-tokens 200
//
// --cache-markers sets what cache_markers: true sets, to record a gateway in
// front of a provider that caches only what is marked:
//
//	OPENROUTER_API_KEY=... go run ./tools/record --format openai --url https://openrouter.ai/api/v1 \
//	  --key-env OPENROUTER_API_KEY --model anthropic/claude-haiku-5.5 --cache-markers \
//	  --out internal/probe/testdata/openrouter/recorded
//
// With --save-error FILE, turn 1 is expected to get an HTTP error, such as a
// 404 for a model that does not exist or a 401 for a wrong key, and its body
// is saved as FILE next to the recorded/ directory instead of the turns.
//
// With --debug, a failed turn's raw answer is printed to stderr instead, with
// ids scrubbed (event-stream frames quoted) and never if it contains the key
// or the AWS credentials, so a mismatch between the real stream and the
// adapter can be inspected.
//
// Response headers are never saved, provider ids are replaced, and nothing is
// written if any turn fails or if a body contains the key or the credentials.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/piplon-sh/piplon/internal/config"
	"github.com/piplon-sh/piplon/internal/probe"
	"github.com/piplon-sh/piplon/internal/scenario"
)

func main() {
	if err := run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "record:", err)
		os.Exit(1)
	}
}

var defaults = map[string]struct{ url, keyEnv string }{
	"anthropic": {"https://api.anthropic.com", "ANTHROPIC_API_KEY"},
	"openai":    {"https://api.openai.com/v1", "OPENAI_API_KEY"},
	"groq":      {"https://api.groq.com/openai/v1", "GROQ_API_KEY"},
	"bedrock":   {}, // the regional endpoint, and AWS credentials instead of a key
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("record", flag.ContinueOnError)
	format := fs.String("format", "", "anthropic, openai, groq or bedrock")
	model := fs.String("model", "", "model to probe")
	url := fs.String("url", "", "base URL (default: the provider's public API)")
	keyEnv := fs.String("key-env", "", "environment variable holding the key (default per format)")
	out := fs.String("out", "", "output directory (default internal/probe/testdata/<format>/recorded)")
	timeout := fs.Duration("timeout", time.Minute, "timeout for the whole probe")
	debug := fs.Bool("debug", false, "on failure, print the failed turn's raw answer (body only, ids scrubbed) to stderr")
	maxOut := fs.Int("max-output-tokens", 0, "replace the scenario's output limit, as max_output_tokens does (1..4096)")
	effort := fs.String("reasoning-effort", "", "send reasoning_effort, as the target option does (openai and groq only)")
	markers := fs.Bool("cache-markers", false, "mark the prompt for caching, as cache_markers: true does (openai only), for a gateway")
	region := fs.String("region", "", "AWS region, required for bedrock")
	profile := fs.String("profile", "", "shared AWS config profile for bedrock (default: the default credential chain)")
	saveError := fs.String("save-error", "", "expect an HTTP error on turn 1 and save its body as this file, next to the output directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	d, ok := defaults[*format]
	if !ok {
		return fmt.Errorf("--format must be anthropic, openai, groq or bedrock, got %q", *format)
	}
	if *model == "" {
		return errors.New("--model is required")
	}
	switch {
	case *maxOut < 0 || *maxOut > 4096:
		return fmt.Errorf("--max-output-tokens %d is outside 1..4096", *maxOut)
	case *effort != "" && *format != "openai" && *format != "groq":
		return errors.New("--reasoning-effort is only sent by the openai adapter")
	case *markers && *format != "openai":
		return errors.New("--cache-markers is only sent by the openai adapter, with --format openai")
	case *format == "bedrock" && *region == "":
		return errors.New("--region is required for bedrock")
	case *format != "bedrock" && (*region != "" || *profile != ""):
		return errors.New("--profile and --region are for bedrock only")
	}
	if *saveError != "" && filepath.Base(*saveError) != *saveError {
		return fmt.Errorf("--save-error takes a file name, not a path: %q", *saveError)
	}
	*url = or(*url, d.url)
	*keyEnv = or(*keyEnv, d.keyEnv)
	*out = or(*out, filepath.Join("internal", "probe", "testdata", *format, "recorded"))

	s, err := scenario.Load("standard-v2")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	rec := &recorder{base: http.DefaultTransport}
	client := &http.Client{Transport: rec}
	var p probe.Prober
	var sec secrets
	ext := ".sse"
	switch *format {
	case "bedrock":
		signer, err := probe.NewAWSSigner(ctx, *region, *profile)
		if err != nil {
			return err
		}
		if err := signer.Check(ctx); err != nil {
			return err
		}
		creds, _ := signer.Credentials.Retrieve(ctx) // cached by Check
		sec = secrets{what: "AWS credentials", values: []string{creds.AccessKeyID, creds.SecretAccessKey, creds.SessionToken}}
		p = &probe.Bedrock{URL: *url, Region: *region, Model: *model, Signer: signer, Client: client, MaxOutputTokens: *maxOut}
		ext = ".eventstream"
	default:
		key := getenv(*keyEnv)
		if key == "" {
			return fmt.Errorf("%s is not set", *keyEnv)
		}
		sec = secrets{what: "the key", values: []string{key}}
		if *format == "anthropic" {
			p = &probe.Anthropic{URL: *url, Model: *model, Key: config.Secret(key), Client: client, MaxOutputTokens: *maxOut}
		} else {
			p = &probe.OpenAI{URL: *url, Model: *model, Key: config.Secret(key), Client: client,
				MaxOutputTokens: *maxOut, ReasoningEffort: *effort, CacheMarkers: *markers}
		}
	}
	res := p.Probe(ctx, s)
	if *saveError != "" {
		return writeError(filepath.Join(filepath.Dir(*out), *saveError), res, rec.bodies(), sec, stdout)
	}
	for i, t := range res.Turns {
		if t.Error == "" {
			continue
		}
		if !*debug {
			return fmt.Errorf("turn %d failed, nothing written: %s (rerun with --debug to see the raw answer)", i+1, t.Error)
		}
		if err := showBody(stderr, i, rec.bodies(), sec, ext != ".sse"); err != nil {
			return err
		}
		return fmt.Errorf("turn %d failed, nothing written: %s", i+1, t.Error)
	}
	return write(*out, ext, rec.bodies(), sec, stdout)
}

// secrets are what no saved or shown body may contain: the key, or the AWS
// credentials the requests were signed with.
type secrets struct {
	what   string
	values []string
}

// in reports whether b contains one of the secrets.
func (s secrets) in(b []byte) bool {
	for _, v := range s.values {
		if v != "" && bytes.Contains(b, []byte(v)) {
			return true
		}
	}
	return false
}

// write scrubs every body and saves it as turnN plus ext, after checking
// that no body contains a secret. Event-stream bodies (.eventstream) are
// saved as received: scrubbing a frame would break its checksums, so one
// that holds an id or an ARN stops everything.
func write(dir, ext string, bodies [][]byte, sec secrets, stdout io.Writer) error {
	scrubbed := make([][]byte, len(bodies))
	total := 0
	for i, b := range bodies {
		if sec.in(b) {
			return fmt.Errorf("response %d contains %s, nothing written", i+1, sec.what)
		}
		var n int
		scrubbed[i], n = scrub(b)
		if n > 0 && ext == ".eventstream" {
			return fmt.Errorf("response %d: %d ids or ARNs in event-stream frames cannot be scrubbed without breaking their checksums, nothing written", i+1, n)
		}
		total += n
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	for i, b := range scrubbed {
		path := filepath.Join(dir, "turn"+strconv.Itoa(i+1)+ext)
		if err := os.WriteFile(path, b, 0o600); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(stdout, "wrote", path)
	}
	_, err := fmt.Fprintf(stdout, "scrubbed %d ids, 0 headers kept\n", total)
	return err
}

// writeError saves the body of turn 1's HTTP error at path, scrubbed, after
// checking that it does not contain a secret. A success, or a failure with no
// HTTP answer, writes nothing.
func writeError(path string, res probe.Result, bodies [][]byte, sec secrets, stdout io.Writer) error {
	if len(res.Turns) == 0 || len(bodies) == 0 {
		return errors.New("no answer to turn 1, nothing written")
	}
	t := res.Turns[0]
	if t.HTTPStatus == 0 || t.HTTPStatus == http.StatusOK {
		return fmt.Errorf("turn 1 got no HTTP error (status %d, %q), nothing written", t.HTTPStatus, t.Error)
	}
	if sec.in(bodies[0]) {
		return fmt.Errorf("the error body contains %s, nothing written", sec.what)
	}
	body, n := scrub(bodies[0])
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		return err
	}
	_, err := fmt.Fprintf(stdout, "wrote %s (HTTP %d: %s)\nscrubbed %d ids, 0 headers kept\n", path, t.HTTPStatus, t.Error, n)
	return err
}

// showBody prints the scrubbed raw body of turn i, unless it holds a
// secret; binary event-stream frames are quoted. Bodies are all the recorder
// keeps: headers are never available to print.
func showBody(w io.Writer, i int, bodies [][]byte, sec secrets, binary bool) error {
	var err error
	switch {
	case i >= len(bodies):
		_, err = fmt.Fprintf(w, "--- turn %d: no response body (the request never got an answer)\n", i+1)
	case sec.in(bodies[i]):
		_, err = fmt.Fprintf(w, "--- turn %d raw answer not shown: it contains %s\n", i+1, sec.what)
	default:
		body, _ := scrub(bodies[i])
		if binary {
			body = []byte(strconv.Quote(string(body)))
		}
		_, err = fmt.Fprintf(w, "--- turn %d raw answer (body only, ids scrubbed) ---\n%s\n--- end of turn %d ---\n", i+1, body, i+1)
	}
	return err
}

// ids matches provider-generated identifiers; the prefix is kept.
var ids = regexp.MustCompile(`\b(msg_|toolu_|chatcmpl-|call_|fp_|req_|gen-)[A-Za-z0-9_-]+`)

// AWS error messages quote ARNs: the account ID, and for the caller the
// role, user or session name, which may be a person's email.
var (
	arnAccount = regexp.MustCompile(`(arn:aws[a-z-]*:[a-z0-9-]*:[a-z0-9-]*:)\d{12}`)
	arnCaller  = regexp.MustCompile(`(:(?:assumed-role|federated-user|role|user)/)[^\s",]+`)
)

// scrub replaces provider ids and the account and caller of AWS ARNs, and
// reports how many it replaced.
func scrub(b []byte) ([]byte, int) {
	n := 0
	for _, r := range []struct {
		re   *regexp.Regexp
		with string
	}{{ids, "scrubbed"}, {arnAccount, "000000000000"}, {arnCaller, "scrubbed"}} {
		b = r.re.ReplaceAllFunc(b, func(m []byte) []byte {
			n++
			prefix := r.re.FindSubmatch(m)[1]
			return append(append([]byte{}, prefix...), r.with...)
		})
	}
	return b, n
}

func or(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

// recorder is an http.RoundTripper that keeps a copy of every response body.
// Only bodies are kept, never headers.
type recorder struct {
	base http.RoundTripper
	mu   sync.Mutex
	got  []*bytes.Buffer
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := r.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	buf := &bytes.Buffer{}
	r.mu.Lock()
	r.got = append(r.got, buf)
	r.mu.Unlock()
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.TeeReader(resp.Body, buf), resp.Body}
	return resp, nil
}

func (r *recorder) bodies() [][]byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([][]byte, len(r.got))
	for i, b := range r.got {
		out[i] = b.Bytes()
	}
	return out
}
