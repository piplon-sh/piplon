package probe

import (
	"context"
	"fmt"

	"github.com/piplon-sh/piplon/internal/config"
)

// ForTarget returns the adapter for t's format; ollama uses the OpenAI
// adapter. Formats the config accepts but no adapter implements yet wrap
// ErrUnsupported. A bedrock target loads its AWS config here, without
// fetching credentials: Check does that.
func ForTarget(ctx context.Context, t config.Target) (Prober, error) {
	switch t.Format {
	case "anthropic":
		return &Anthropic{URL: t.URL, Model: t.Model, Key: t.Key, MaxOutputTokens: t.MaxOutputTokens}, nil
	case "openai", "ollama": // Ollama serves the OpenAI-compatible API
		return &OpenAI{URL: t.URL, Model: t.Model, Key: t.Key, MaxOutputTokens: t.MaxOutputTokens,
			ReasoningEffort: t.ReasoningEffort, CacheMarkers: t.CacheMarkers}, nil
	case "bedrock":
		signer, err := NewAWSSigner(ctx, t.Region, t.Profile)
		if err != nil {
			if t.Profile != "" {
				return nil, fmt.Errorf("target %s: profile %q: %w", t.Name, t.Profile, err)
			}
			return nil, fmt.Errorf("target %s: aws config: %w", t.Name, err)
		}
		return &Bedrock{URL: t.URL, Region: t.Region, Model: t.Model, Signer: signer, MaxOutputTokens: t.MaxOutputTokens}, nil
	default:
		return nil, fmt.Errorf("target %s: %s: %w", t.Name, t.Format, ErrUnsupported)
	}
}
