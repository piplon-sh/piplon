package analyze

import (
	"fmt"
	"testing"

	"github.com/piplon-sh/piplon/internal/probe"
)

// bedrockTurn is a failed turn as the bedrock adapter records it: an HTTP
// error, or with status 200 an exception in the middle of the stream.
func bedrockTurn(status int, kind, msg string) probe.Turn {
	t := probe.Turn{HTTPStatus: status, ProviderError: kind, Error: kind + ": " + msg}
	if status != 200 {
		t.Error = fmt.Sprintf("http %d: %s", status, t.Error)
	}
	return t
}

// Messages Bedrock sends, as documented or observed.
const (
	msgInvalidID  = "The provided model identifier is invalid."
	msgEndOfLife  = "This model version has reached the end of its life. Please refer to the AWS documentation for more details."
	msgOnDemand   = "Invocation of model ID anthropic.claude-sonnet-4-5-20250929-v1:0 with on-demand throughput isn’t supported. Retry your request with the ID or ARN of an inference profile that contains this model."
	msgThrottled  = "Too many requests, please wait before trying again."
	msgNotReady   = "Model is not ready for inference. Wait and try your request again."
	msgNoAccess   = "You don't have access to the model with the specified model ID."
	msgBadToken   = "The security token included in the request is invalid."
	msgExpired    = "The security token included in the request is expired"
	msgSignature  = "The request signature we calculated does not match the signature you provided."
	msgValidation = "Malformed input request: #: extraneous key [foo] is not permitted, please reformat your input and try again."
)

// Messages recorded from Bedrock (internal/probe/testdata/bedrock), the
// replay tests there check that they still hold the fragments matched here.
const (
	msgLegacy     = "Access denied. This Model is marked by provider as Legacy and you have not been actively using the model in the last 30 days. Please upgrade to an active model on Amazon Bedrock"
	msgUseCase    = "Model use case details have not been submitted for this account. Fill out the Anthropic use case details form before using the model. If you have already filled out the form, try again in 15 minutes."
	msgDeprecated = "The model returned the following errors: `temperature` is deprecated for this model."
	msgVerifying  = "Your account is currently being verified. Verification normally takes less than 2 hours"
	msgNotOffered = "anthropic.claude-sonnet-5-5 is not available for this account. You can explore other available models on Amazon Bedrock. " +
		"For additional access options, contact AWS Sales at https://aws.amazon.com/contact-us/sales-support/"
)

func TestBedrockStates(t *testing.T) {
	for _, tt := range []struct {
		name  string
		turn  probe.Turn
		state State
	}{
		{"model not found", bedrockTurn(404, "ResourceNotFoundException", "Model is not found."), Gone},
		{"invalid model identifier", bedrockTurn(400, "ValidationException", msgInvalidID), Gone},
		{"model at its end of life", bedrockTurn(400, "ValidationException", msgEndOfLife), Gone},
		{"on-demand not supported is a config to fix, not a retired model", bedrockTurn(400, "ValidationException", msgOnDemand), Down},
		{"any other validation error", bedrockTurn(400, "ValidationException", msgValidation), Down},
		{"model not ready is never gone", bedrockTurn(429, "ModelNotReadyException", msgNotReady), Down},
		{"throttled", bedrockTurn(429, "ThrottlingException", msgThrottled), Down},
		{"access denied", bedrockTurn(403, "AccessDeniedException", msgNoAccess), Down},
		{"a Legacy model is gone", bedrockTurn(404, "ResourceNotFoundException", msgLegacy), Gone},
		{"a missing use case form is not gone, despite the 404", bedrockTurn(404, "ResourceNotFoundException", msgUseCase), Down},
		{"an account being verified", bedrockTurn(403, "AccessDeniedException", msgVerifying), Down},
		{"a model the account is not entitled to is not gone", bedrockTurn(403, "AccessDeniedException", msgNotOffered), Down},
		{"a parameter the model no longer takes", bedrockTurn(400, "ValidationException", msgDeprecated), Down},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if v := Classify(outcome(tt.turn), Stats{}, false, 2); v.State != tt.state {
				t.Errorf("got %s, want %s", v.State, tt.state)
			}
		})
	}
	// As recorded: turn 1 answered, then turn 2 got the use case 404. The
	// target answered, so errors, and never gone.
	o := outcome(turn(1000*ms, 0), bedrockTurn(404, "ResourceNotFoundException", msgUseCase))
	if v := Classify(o, Stats{}, false, 2); v.State != Errors || v.Cause != causeUseCase {
		t.Errorf("use case 404 on turn 2: got %+v", v)
	}
	// An exception in the middle of turn 2's stream: the target answered,
	// so errors, not down.
	o = outcome(turn(1000*ms, 0), bedrockTurn(200, "ThrottlingException", msgThrottled))
	if v := Classify(o, Stats{}, false, 2); v.State != Errors || v.Cause != causeThrottled {
		t.Errorf("throttled mid-stream on turn 2: got %+v", v)
	}
}

func TestBedrockCauses(t *testing.T) {
	signFailed := probe.Turn{Error: "sign request: aws credentials: failed to refresh cached credentials, no EC2 IMDS role found"}
	for _, tt := range []struct {
		name string
		s    State
		t    probe.Turn
		want string
	}{
		{"throttled", Down, bedrockTurn(429, "ThrottlingException", msgThrottled),
			"throttled by Bedrock: quota or on-demand capacity reached for this model in this region"},
		{"throttled mid-stream", Errors, bedrockTurn(200, "ThrottlingException", msgThrottled),
			"throttled by Bedrock: quota or on-demand capacity reached for this model in this region"},
		{"model not ready", Down, bedrockTurn(429, "ModelNotReadyException", msgNotReady),
			"the model is not ready to serve yet (loading or scaling): Bedrock asks to retry"},
		{"access denied", Down, bedrockTurn(403, "AccessDeniedException", msgNoAccess),
			"access denied: the IAM policy does not allow bedrock:InvokeModelWithResponseStream on this model, or model access is not enabled in this region"},
		{"unknown credentials", Down, bedrockTurn(403, "UnrecognizedClientException", msgBadToken),
			"AWS credentials rejected or expired: check the profile or the role this host runs with"},
		{"expired credentials", Down, bedrockTurn(403, "ExpiredTokenException", msgExpired),
			"AWS credentials rejected or expired: check the profile or the role this host runs with"},
		{"signature rejected", Down, bedrockTurn(403, "InvalidSignatureException", msgSignature),
			"the request signature was rejected: the host clock is off, or a proxy changed the request"},
		{"cannot sign", Down, signFailed,
			"the request could not be signed: no usable AWS credentials on this host"},
		{"on-demand not supported", Down, bedrockTurn(400, "ValidationException", msgOnDemand),
			"this model needs an inference profile: use its ID with an eu., us. or global. prefix"},
		{"other validation error", Down, bedrockTurn(400, "ValidationException", msgValidation),
			"the request was rejected: the model name or a parameter is not accepted"},
		{"retired model", Gone, bedrockTurn(400, "ValidationException", msgEndOfLife),
			"the model is not found: retired, renamed, or not enabled for this key or region"},
		{"model timeout", Down, bedrockTurn(408, "ModelTimeoutException", "Model has timed out in processing the request."),
			"the model took too long to answer: Bedrock timed the request out"},
		{"server error mid-stream", Errors, bedrockTurn(200, "InternalServerException", "Internal server error"),
			"the provider or a gateway returned a server error"},
		{"service unavailable", Down, bedrockTurn(503, "ServiceUnavailableException", "Service unavailable."),
			"the provider or a gateway returned a server error"},
		{"event-stream failure", Errors, bedrockTurn(200, "InternalFailure", "The request processing has failed because of an unknown error."),
			"the provider or a gateway returned a server error"},
		{"model failed mid-stream", Errors, bedrockTurn(200, "ModelStreamErrorException", "Model stream error"),
			"the model failed while generating the answer"},
		{"model error", Down, bedrockTurn(424, "ModelErrorException", "Model error"),
			"the model failed while generating the answer"},
		{"legacy model", Gone, bedrockTurn(404, "ResourceNotFoundException", msgLegacy),
			"the model is Legacy on Bedrock: AWS serves it only to accounts that used it in the last 30 days; move to a current model"},
		{"use case form missing", Down, bedrockTurn(404, "ResourceNotFoundException", msgUseCase),
			"Anthropic's use case form was not submitted for this AWS account: fill it in the Bedrock console, then allow about 15 minutes"},
		{"any other not found", Gone, bedrockTurn(404, "ResourceNotFoundException", "Model is not found."),
			"the model is not found: retired, renamed, or not enabled for this key or region"},
		{"account being verified", Down, bedrockTurn(403, "AccessDeniedException", msgVerifying),
			"the AWS account is still being verified for Bedrock (usually under 2 hours): wait, nothing to fix"},
		{"model not offered to the account", Down, bedrockTurn(403, "AccessDeniedException", msgNotOffered),
			"the model is not available for this AWS account, although Bedrock lists it: ask AWS to enable it, or probe another model"},
		{"parameter deprecated", Down, bedrockTurn(400, "ValidationException", msgDeprecated),
			"the model no longer accepts a parameter piplon sends: upgrade piplon"},
		{"guardrail", Refused, probe.Turn{Error: "refused: guardrail_intervened", HTTPStatus: 200},
			"a Bedrock guardrail replaced the answer: check the guardrail attached to this model or account"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := cause(tt.s, tt.t); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// The provider error decides before the HTTP status, but only for the names
// it knows: other providers keep their causes.
func TestProviderErrorBeforeStatus(t *testing.T) {
	// A 403 from Bedrock is not a rejected API key.
	if got := cause(Down, bedrockTurn(403, "AccessDeniedException", msgNoAccess)); got == cause(Down, probe.Turn{HTTPStatus: 403, Error: "http 403"}) {
		t.Errorf("AccessDeniedException got the generic 403 cause %q", got)
	}
	anthropic429 := probe.Turn{Error: "http 429: rate_limit_error: slow down", HTTPStatus: 429, ProviderError: "rate_limit_error"}
	if got := cause(Down, anthropic429); got != "rate limit or quota reached for this key" {
		t.Errorf("anthropic 429: got %q", got)
	}
}
