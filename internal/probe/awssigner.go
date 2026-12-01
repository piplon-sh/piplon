package probe

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
)

// Checker is a Prober that can tell before its first probe whether a probe
// can be sent at all, such as a Bedrock target without AWS credentials.
type Checker interface {
	Check(ctx context.Context) error
}

// bedrockService is the SigV4 signing name of the Bedrock runtime API.
const bedrockService = "bedrock"

// AWSSigner signs Bedrock requests with SigV4, with credentials from an AWS
// credentials provider. Only the signer and the credential chain come from
// the AWS SDK; requests go through piplon's own HTTP client.
type AWSSigner struct {
	Region      string
	Profile     string // named in errors only; empty for the default chain
	Credentials aws.CredentialsProvider

	now    func() time.Time // nil uses time.Now
	signer *v4.Signer       // nil uses a default signer
}

// NewAWSSigner loads the AWS config the way the AWS CLI does: the shared
// config profile when profile is not empty, else the default chain. Nothing
// is fetched yet; Check retrieves the credentials once.
func NewAWSSigner(ctx context.Context, region, profile string) (*AWSSigner, error) {
	opts := []func(*awsconfig.LoadOptions) error{awsconfig.WithRegion(region)}
	if profile != "" {
		opts = append(opts, awsconfig.WithSharedConfigProfile(profile))
	}
	cfg, err := awsconfig.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, errors.New(oneLine(err))
	}
	return &AWSSigner{Region: region, Profile: profile, Credentials: cfg.Credentials}, nil
}

// Sign adds the SigV4 headers to r, for a body already set on it. The
// credentials provider caches what it fetched and refreshes it before it
// expires.
func (s *AWSSigner) Sign(r *http.Request, body []byte) error {
	if s.Credentials == nil {
		return errors.New("aws credentials: none configured")
	}
	creds, err := s.Credentials.Retrieve(r.Context())
	if err != nil {
		return fmt.Errorf("aws credentials: %s", oneLine(err))
	}
	signer, now := s.signer, time.Now
	if signer == nil {
		signer = v4.NewSigner()
	}
	if s.now != nil {
		now = s.now
	}
	sum := sha256.Sum256(body)
	return signer.SignHTTP(r.Context(), creds, r, hex.EncodeToString(sum[:]), bedrockService, s.Region, now())
}

// Check retrieves the credentials once, so a target that cannot sign is
// reported at start, in one line, rather than on every probe.
func (s *AWSSigner) Check(ctx context.Context) error {
	from := "from the default chain (set profile, AWS_PROFILE or AWS_ACCESS_KEY_ID)"
	if s.Profile != "" {
		from = fmt.Sprintf("for profile %q", s.Profile)
	}
	if s.Credentials == nil {
		return fmt.Errorf("no AWS credentials %s", from)
	}
	if _, err := s.Credentials.Retrieve(ctx); err != nil {
		return fmt.Errorf("no AWS credentials %s: %s", from, oneLine(err))
	}
	return nil
}

// Check reports whether the target can sign its requests; see AWSSigner.Check.
func (b *Bedrock) Check(ctx context.Context) error {
	if c, ok := b.Signer.(interface{ Check(context.Context) error }); ok {
		return c.Check(ctx)
	}
	if b.Signer == nil {
		return errors.New("no signer")
	}
	return nil
}

// oneLine is an error's message on one line, with its access key IDs
// redacted: the SDK wraps causes over several indented lines.
func oneLine(err error) string {
	return redact(strings.Join(strings.Fields(err.Error()), " "), "")
}
