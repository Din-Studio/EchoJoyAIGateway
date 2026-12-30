package catalog

import "sort"

// automaticPriceProviderPriority is the fixed provider order for automatic
// model price matching. Providers outside this list are checked by ID after it.
var automaticPriceProviderPriority = []string{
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

// AutomaticPriceProviderPriority returns the fixed provider order used for
// automatic model price matching.
func AutomaticPriceProviderPriority() []string {
	return append([]string(nil), automaticPriceProviderPriority...)
}

// ProviderLookupOrder returns provider IDs present in snapshot ordered by
// automatic price priority, followed by remaining providers sorted by ID.
func (snapshot *Snapshot) ProviderLookupOrder() []string {
	if snapshot == nil || len(snapshot.Providers) == 0 {
		return nil
	}
	result := make([]string, 0, len(snapshot.Providers))
	seen := make(map[string]struct{}, len(snapshot.Providers))
	for _, providerID := range automaticPriceProviderPriority {
		if _, exists := snapshot.Providers[providerID]; !exists {
			continue
		}
		if _, duplicate := seen[providerID]; duplicate {
			continue
		}
		seen[providerID] = struct{}{}
		result = append(result, providerID)
	}
	remaining := make([]string, 0, len(snapshot.Providers)-len(result))
	for providerID := range snapshot.Providers {
		if _, duplicate := seen[providerID]; duplicate {
			continue
		}
		remaining = append(remaining, providerID)
	}
	sort.Strings(remaining)
	return append(result, remaining...)
}

// LookupExactModel returns a cloned catalog model from one exact provider ID.
func (snapshot *Snapshot) LookupExactModel(providerID, modelID string) (Model, bool) {
	if snapshot == nil || providerID == "" || modelID == "" {
		return Model{}, false
	}
	provider, exists := snapshot.Providers[providerID]
	if !exists {
		return Model{}, false
	}
	model, exists := provider.Models[modelID]
	if !exists {
		return Model{}, false
	}
	return cloneModel(model), true
}

// LookupModel resolves modelID in snapshot, checking exactProviderID first and
// then falling back to ProviderLookupOrder.
func (snapshot *Snapshot) LookupModel(
	exactProviderID string,
	modelID string,
) (model Model, providerID string, exact bool, ok bool) {
	if snapshot == nil || len(snapshot.Providers) == 0 || modelID == "" {
		return Model{}, "", false, false
	}
	if found, exists := snapshot.LookupExactModel(exactProviderID, modelID); exists {
		return found, exactProviderID, true, true
	}
	for _, candidateProviderID := range snapshot.ProviderLookupOrder() {
		if candidateProviderID == exactProviderID {
			continue
		}
		if found, exists := snapshot.LookupExactModel(candidateProviderID, modelID); exists {
			return found, candidateProviderID, false, true
		}
	}
	return Model{}, "", false, false
}
