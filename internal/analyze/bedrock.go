package analyze

import (
	"strings"

	"github.com/piplon-sh/piplon/internal/probe"
)

// Probable causes of the errors Amazon Bedrock names, by the ProviderError
// the bedrock adapter records: the exception name of an HTTP error or of an
// exception in the middle of the stream, capitalized alike.
const (
	causeThrottled = "throttled by Bedrock: quota or on-demand capacity reached for this model in this region"
	causeNotReady  = "the model is not ready to serve yet (loading or scaling): Bedrock asks to retry"
	causeDenied    = "access denied: the IAM policy does not allow bedrock:InvokeModelWithResponseStream on this model, " +
		"or model access is not enabled in this region"
	causeAWSCreds      = "AWS credentials rejected or expired: check the profile or the role this host runs with"
	causeSignature     = "the request signature was rejected: the host clock is off, or a proxy changed the request"
	causeUnsigned      = "the request could not be signed: no usable AWS credentials on this host"
	causeProfileNeeded = "this model needs an inference profile: use its ID with an eu., us. or global. prefix"
	causeModelTimeout  = "the model took too long to answer: Bedrock timed the request out"
	causeModelFailed   = "the model failed while generating the answer"
	causeServer        = "the provider or a gateway returned a server error"
	causeGuardrail     = "a Bedrock guardrail replaced the answer: check the guardrail attached to this model or account"
	causeLegacy        = "the model is Legacy on Bedrock: AWS serves it only to accounts that used it in the last 30 days; move to a current model"
	causeUseCase       = "Anthropic's use case form was not submitted for this AWS account: fill it in the Bedrock console, then allow about 15 minutes"
	causeVerifying     = "the AWS account is still being verified for Bedrock (usually under 2 hours): wait, nothing to fix"
	causeDeprecated    = "the model no longer accepts a parameter piplon sends: upgrade piplon"
	causeNotOffered    = "the model is not available for this AWS account, although Bedrock lists it: ask AWS to enable it, or probe another model"
)

// providerCauses maps the provider errors whose name alone says the cause.
// It is read before the HTTP status: a Bedrock 403 is an IAM or credential
// problem, never an API key, and an exception mid-stream comes with 200.
var providerCauses = map[string]string{
	"ThrottlingException":         causeThrottled,
	"ModelNotReadyException":      causeNotReady,
	"AccessDeniedException":       causeDenied,
	"UnrecognizedClientException": causeAWSCreds,
	"ExpiredTokenException":       causeAWSCreds,
	"InvalidSignatureException":   causeSignature,
	"ModelTimeoutException":       causeModelTimeout,
	"ModelStreamErrorException":   causeModelFailed,
	"ModelErrorException":         causeModelFailed,
	"InternalServerException":     causeServer,
	"ServiceUnavailableException": causeServer,
	"InternalFailure":             causeServer,
}

// Bedrock uses one error name for several situations, and only the message
// tells them apart: ResourceNotFoundException for a retired model, a Legacy
// one, or an account without Anthropic's use case form; ValidationException
// for a malformed request, an unknown model, or a parameter the model no
// longer takes; AccessDeniedException for IAM, an account still being
// verified, or a model the account is not entitled to. The recorded answers in internal/probe/testdata/bedrock pin these
// fragments.
const (
	matchModelInvalid = "model identifier is invalid"
	matchEndOfLife    = "end of its life"
	matchOnDemand     = "on-demand throughput"
	matchLegacy       = "marked by provider as Legacy"
	matchUseCase      = "use case details have not been submitted"
	matchVerifying    = "currently being verified"
	matchDeprecated   = "is deprecated for this model"
	matchNotOffered   = "is not available for this account"
)

// bedrockGone reports whether t is Bedrock saying the model is gone for this
// account and region: not found, Legacy, an invalid identifier, or past its
// end of life.
func bedrockGone(t probe.Turn) bool {
	switch t.ProviderError {
	case "ResourceNotFoundException":
		return !bedrockAccountNotReady(t)
	case "ValidationException":
		return strings.Contains(t.Error, matchModelInvalid) || strings.Contains(t.Error, matchEndOfLife)
	}
	return false
}

// bedrockAccountNotReady reports whether t is a 404 that is not about the
// model: the account has not submitted Anthropic's use case form. The model
// exists, so it is never gone.
func bedrockAccountNotReady(t probe.Turn) bool {
	return t.ProviderError == "ResourceNotFoundException" && strings.Contains(t.Error, matchUseCase)
}

// providerCause is the cause a provider error names, if it names one, its
// message deciding where one name covers several situations.
func providerCause(t probe.Turn) (string, bool) {
	has := func(s string) bool { return strings.Contains(t.Error, s) }
	switch t.ProviderError {
	case "ResourceNotFoundException":
		switch {
		case has(matchLegacy):
			return causeLegacy, true
		case has(matchUseCase):
			return causeUseCase, true
		}
		return "", false // the generic gone cause
	case "ValidationException":
		switch {
		case has(matchOnDemand):
			return causeProfileNeeded, true
		case has(matchDeprecated):
			return causeDeprecated, true
		}
	case "AccessDeniedException":
		switch {
		case has(matchVerifying):
			return causeVerifying, true
		case has(matchNotOffered):
			return causeNotOffered, true
		}
	}
	c, ok := providerCauses[t.ProviderError]
	return c, ok
}
