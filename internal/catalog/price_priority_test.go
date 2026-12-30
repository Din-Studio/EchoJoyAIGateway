package catalog

import (
	"slices"
	"testing"

	"gpt-load/internal/pricing"
)

func TestAutomaticPriceProviderPriority(t *testing.T) {
	want := []string{
		"openai",
		"anthropic",
		"google",
		"deepseek",
		"moonshotai",
		"moonshotai-cn",
		"zhipuai",
		"zai",
		"alibaba",
		"alibaba-cn",
		"xai",
		"minimax",
		"minimax-cn",
		"mistral",
		"cohere",
		"stepfun-ai",
		"stepfun",
		"perplexity",
		"upstage",
		"xiaomi",
		"meta",
		"llama",
		"groq",
		"cerebras",
		"fireworks-ai",
		"togetherai",
		"deepinfra",
		"siliconflow",
		"siliconflow-cn",
		"nebius",
		"baseten",
		"openrouter",
	}

	if !slices.Equal(automaticPriceProviderPriority, want) {
		t.Fatalf("automatic price provider priority = %q, want %q", automaticPriceProviderPriority, want)
	}
	if automaticPriceProviderPriority[0] != "openai" ||
		automaticPriceProviderPriority[1] != "anthropic" ||
		automaticPriceProviderPriority[2] != "google" {
		t.Fatalf("first automatic price providers = %q, want [openai anthropic google]", automaticPriceProviderPriority[:3])
	}

	seen := make(map[string]struct{}, len(automaticPriceProviderPriority))
	for _, providerID := range automaticPriceProviderPriority {
		if _, duplicate := seen[providerID]; duplicate {
			t.Errorf("automatic price provider %q is duplicated", providerID)
		}
		seen[providerID] = struct{}{}
		if _, err := pricing.ProviderScopeKey(providerID); err != nil {
			t.Errorf("automatic price provider %q has an invalid provider scope: %v", providerID, err)
		}
	}
}

func TestSnapshotLookupModelPrefersExactProviderThenPriorityOrder(t *testing.T) {
	yes, no := true, false
	snapshot := &Snapshot{
		Providers: map[string]Provider{
			"zeta-custom": {
				ID: "zeta-custom",
				Models: map[string]Model{
					"custom-only": {ID: "custom-only", Metadata: ModelMetadata{Capabilities: ModelCapabilities{ToolCall: &yes}}},
				},
			},
			"openrouter": {
				ID: "openrouter",
				Models: map[string]Model{
					"shared": {ID: "shared", Metadata: ModelMetadata{Capabilities: ModelCapabilities{Reasoning: &no}}},
				},
			},
			"openai": {
				ID: "openai",
				Models: map[string]Model{
					"shared": {ID: "shared", Metadata: ModelMetadata{Capabilities: ModelCapabilities{Reasoning: &yes}}},
				},
			},
		},
	}

	model, providerID, exact, ok := snapshot.LookupModel("openrouter", "shared")
	if !ok || !exact || providerID != "openrouter" || model.Metadata.Capabilities.Reasoning == nil || *model.Metadata.Capabilities.Reasoning {
		t.Fatalf("LookupModel(exact openrouter) = %#v, %q, exact=%t, ok=%t", model, providerID, exact, ok)
	}

	model, providerID, exact, ok = snapshot.LookupModel("missing-provider", "shared")
	if !ok || exact || providerID != "openai" || model.Metadata.Capabilities.Reasoning == nil || !*model.Metadata.Capabilities.Reasoning {
		t.Fatalf("LookupModel(fallback priority) = %#v, %q, exact=%t, ok=%t", model, providerID, exact, ok)
	}

	model, providerID, exact, ok = snapshot.LookupModel("", "custom-only")
	if !ok || exact || providerID != "zeta-custom" || model.Metadata.Capabilities.ToolCall == nil || !*model.Metadata.Capabilities.ToolCall {
		t.Fatalf("LookupModel(custom fallback) = %#v, %q, exact=%t, ok=%t", model, providerID, exact, ok)
	}

	// Mutating the returned model must not corrupt the snapshot.
	*model.Metadata.Capabilities.ToolCall = false
	reloaded, ok := snapshot.LookupExactModel("zeta-custom", "custom-only")
	if !ok || reloaded.Metadata.Capabilities.ToolCall == nil || !*reloaded.Metadata.Capabilities.ToolCall {
		t.Fatalf("LookupModel() returned aliased snapshot pointer: %#v", reloaded)
	}
}
