package probe

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/smithy-go/logging"

	"github.com/piplon-sh/piplon/internal/config"
)

// Credentials from the AWS documentation's examples, never valid.
var fixtureCreds = aws.Credentials{ //nolint:gosec // the documented example, not a credential
	AccessKeyID:     "AKIDEXAMPLE",
	SecretAccessKey: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY",
	SessionToken:    "FIXTURE-SESSION-TOKEN",
	Source:          "fixture",
}

var fixtureTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func staticCreds(c aws.Credentials, err error) aws.CredentialsProviderFunc {
	return func(context.Context) (aws.Credentials, error) { return c, err }
}

// isolateAWS clears every source of the AWS credential chain the test does
// not set itself: environment, shared files, and the EC2 metadata service.
func isolateAWS(t *testing.T) (configFile string) {
	t.Helper()
	for _, v := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_PROFILE",
		"AWS_DEFAULT_PROFILE", "AWS_WEB_IDENTITY_TOKEN_FILE", "AWS_ROLE_ARN", "AWS_CONTAINER_CREDENTIALS_RELATIVE_URI",
		"AWS_CONTAINER_CREDENTIALS_FULL_URI", "AWS_REGION", "AWS_DEFAULT_REGION"} {
		t.Setenv(v, "")
	}
	dir := t.TempDir()
	configFile = filepath.Join(dir, "config")
	if err := os.WriteFile(configFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", configFile)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(dir, "credentials"))
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	return configFile
}

// capture is a transport that records one request and answers 403, so a
// probe stops after its first turn without any network.
type capture struct {
	mu   sync.Mutex
	reqs []*http.Request
	body []byte
}

func (c *capture) RoundTrip(r *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(r.Body)
	c.mu.Lock()
	c.reqs, c.body = append(c.reqs, r), body
	c.mu.Unlock()
	return &http.Response{StatusCode: http.StatusForbidden, Header: http.Header{}, Request: r,
		Body: io.NopCloser(strings.NewReader(`{"message":"fixture"}`))}, nil
}

// canonical matches the canonical request the signer logs with LogSigning.
var canonical = regexp.MustCompile(`(?s)CANONICAL STRING\s*\]-+\n(.*?)\n-+\[ STRING TO SIGN`)

// The full signed request is pinned: the regional endpoint, the inference
// profile ID with its colon, the headers SigV4 adds, and the canonical
// request it signed, where the escaped colon is escaped once more (%253A).
func TestAWSSignerSignedRequestGolden(t *testing.T) {
	var logs bytes.Buffer
	signer := &AWSSigner{Region: "eu-west-1", Credentials: staticCreds(fixtureCreds, nil), now: func() time.Time { return fixtureTime },
		signer: v4.NewSigner(func(o *v4.SignerOptions) {
			o.LogSigning = true
			o.Logger = logging.LoggerFunc(func(_ logging.Classification, format string, v ...any) { fmt.Fprintf(&logs, format, v...) })
		})}
	c := &capture{}
	b := &Bedrock{Region: "eu-west-1", Model: bedrockModel, Signer: signer, Client: &http.Client{Transport: c}}
	b.Probe(t.Context(), loadScenario(t))
	if len(c.reqs) != 1 {
		t.Fatalf("got %d requests, want 1", len(c.reqs))
	}
	r := c.reqs[0]
	m := canonical.FindStringSubmatch(logs.String())
	if m == nil {
		t.Fatalf("no canonical request in the signer's log:\n%s", logs.String())
	}
	if sum := sha256.Sum256(c.body); !strings.HasSuffix(m[1], "\n"+hex.EncodeToString(sum[:])) {
		t.Errorf("the signed payload hash is not the hash of the body sent:\n%s", m[1])
	}
	if !strings.Contains(m[1], "\n/model/eu.anthropic.claude-sonnet-4-5-20250929-v1%253A0/converse-stream\n") {
		t.Errorf("canonical URI does not escape the escaped colon again:\n%s", m[1])
	}

	var got strings.Builder
	fmt.Fprintf(&got, "%s %s://%s%s\n", r.Method, r.URL.Scheme, r.URL.Host, r.URL.EscapedPath())
	var names []string
	for name := range r.Header {
		if name != "User-Agent" { // carries the version, and is not signed
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		fmt.Fprintf(&got, "%s: %s\n", name, r.Header.Get(name))
	}
	fmt.Fprintf(&got, "\ncanonical request:\n%s\n", m[1])

	path := filepath.Join("testdata", "bedrock", "signed_request_turn1.golden.txt")
	if *update {
		if err := os.WriteFile(path, []byte(got.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path) //nolint:gosec // fixed test file name
	if err != nil {
		t.Fatalf("%v (run go test -update once to create it)", err)
	}
	if got.String() != string(want) {
		t.Errorf("signed request differs from %s:\n%s", path, got.String())
	}
}

func TestAWSSignerCredentialErrors(t *testing.T) {
	failing := staticCreds(aws.Credentials{}, errors.New("failed to refresh cached credentials,\n\tno EC2 IMDS role found"))
	s := &AWSSigner{Region: "eu-west-1", Profile: "piplon", Credentials: failing}

	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://bedrock-runtime.eu-west-1.amazonaws.com/", nil)
	if err := s.Sign(req, nil); err == nil || !strings.Contains(err.Error(), "aws credentials") || req.Header.Get("Authorization") != "" {
		t.Errorf("Sign: got %v and Authorization %q, want an error and no signature", err, req.Header.Get("Authorization"))
	}
	err := s.Check(t.Context())
	if err == nil || strings.Contains(err.Error(), "\n") {
		t.Fatalf("Check: got %q, want a one-line error", err)
	}
	if want := `no AWS credentials for profile "piplon": failed to refresh cached credentials, no EC2 IMDS role found`; err.Error() != want {
		t.Errorf("Check: got %q, want %q", err, want)
	}
	s.Profile = ""
	if err := s.Check(t.Context()); err == nil || !strings.HasPrefix(err.Error(), "no AWS credentials from the default chain (set profile, AWS_PROFILE or AWS_ACCESS_KEY_ID): ") {
		t.Errorf("Check without a profile: got %v", err)
	}
	s.Credentials = staticCreds(fixtureCreds, nil)
	if err := s.Check(t.Context()); err != nil {
		t.Errorf("Check with credentials: %v", err)
	}
}

func TestForTargetBedrock(t *testing.T) {
	configFile := isolateAWS(t)
	t.Setenv("AWS_ACCESS_KEY_ID", "ENV-FIXTURE-KEY-ID")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "env-secret")
	target := config.Target{Name: "b", Format: "bedrock", Region: "eu-west-1", Model: bedrockModel, MaxOutputTokens: 300}

	p, err := ForTarget(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	b, ok := p.(*Bedrock)
	if !ok || b.Region != "eu-west-1" || b.Model != bedrockModel || b.URL != "" || b.MaxOutputTokens != 300 {
		t.Fatalf("got %#v", p)
	}
	if err := b.Check(t.Context()); err != nil {
		t.Fatalf("Check with credentials in the environment: %v", err)
	}
	if c, _ := b.Signer.(*AWSSigner).Credentials.Retrieve(t.Context()); c.AccessKeyID != "ENV-FIXTURE-KEY-ID" {
		t.Errorf("default chain: got key %q, want the environment's", c.AccessKeyID)
	}

	// A named profile takes its own credentials, not the environment's.
	profile := "[profile piplon]\naws_access_key_id = PROFILE-FIXTURE-KEY-ID\naws_secret_access_key = profile-secret\n" //nolint:gosec // fake
	if err := os.WriteFile(configFile, []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	target.Profile = "piplon"
	p, err = ForTarget(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := p.(*Bedrock).Signer.(*AWSSigner).Credentials.Retrieve(t.Context()); c.AccessKeyID != "PROFILE-FIXTURE-KEY-ID" {
		t.Errorf("profile: got key %q, want the profile's", c.AccessKeyID)
	}

	target.Profile = "missing"
	if _, err := ForTarget(t.Context(), target); err == nil || !strings.HasPrefix(err.Error(), `target b: profile "missing": `) ||
		strings.Contains(err.Error(), "\n") {
		t.Errorf("unknown profile: got %v, want a one-line error naming target and profile", err)
	}
}

func TestBedrockCheckWithoutCredentials(t *testing.T) {
	isolateAWS(t)
	p, err := ForTarget(t.Context(), config.Target{Name: "b", Format: "bedrock", Region: "eu-west-1", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	err = p.(Checker).Check(ctx)
	if err == nil || !strings.HasPrefix(err.Error(), "no AWS credentials from the default chain (set profile, AWS_PROFILE or AWS_ACCESS_KEY_ID): ") || strings.Contains(err.Error(), "\n") {
		t.Errorf("got %v, want a one-line error", err)
	}
}

func TestAccessKeyIDsAreRedacted(t *testing.T) {
	got := redact("The security token AKIAIOSFODNN7EXAMPLE and ASIAIOSFODNN7EXAMPLE are invalid", "")
	if strings.Contains(got, "IOSFODNN7") {
		t.Errorf("got %q", got)
	}
}
