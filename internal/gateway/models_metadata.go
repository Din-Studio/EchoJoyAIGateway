package gateway

import (
	"encoding/json"
	"sort"

	"gpt-load/internal/catalog"
	"gpt-load/internal/channel"
	"gpt-load/internal/dialect"
	"gpt-load/internal/execution"
	"gpt-load/internal/pricing"
	"gpt-load/internal/protocol"
	"gpt-load/internal/scheduler"
	"gpt-load/internal/state"
)

type openAIModelPrice struct {
	Currency      pricing.CurrencyCode                      `json:"currency"`
	Prices        openAIModelPriceSlots                     `json:"prices"`
	ContextTiers  []openAIModelPriceContextTier             `json:"context_tiers"`
	ModeSchedules map[pricing.Mode]openAIModelPriceSchedule `json:"mode_schedules"`
}

type openAIModelPriceSlots struct {
	Input      *string `json:"input"`
	Output     *string `json:"output"`
	CacheRead  *string `json:"cache_read"`
	CacheWrite *string `json:"cache_write"`
}

type openAIModelPriceContextTier struct {
	ThresholdTokens int64                 `json:"threshold_tokens"`
	Prices          openAIModelPriceSlots `json:"prices"`
}

type openAIModelPriceSchedule struct {
	Prices       openAIModelPriceSlots         `json:"prices"`
	ContextTiers []openAIModelPriceContextTier `json:"context_tiers"`
}

func buildOpenAIModelList(
	snapshot *state.ConfigSnapshot,
	priceTable *pricing.Table,
	catalogSnapshot *catalog.Snapshot,
	accessKey state.AccessKeyView,
	limit int64,
) ([]byte, error) {
	multiplier := openAIAccessKeyPriceMultiplier(accessKey)
	emptyBody, err := json.Marshal(openAIModelList{
		Object:                   "list",
		AccessKeyPriceMultiplier: multiplier,
		Data:                     []openAIModel{},
	})
	if err != nil {
		return nil, err
	}
	encodedLowerBound := int64(len(emptyBody))
	if limit < encodedLowerBound {
		return nil, errModelListTooLarge
	}
	if snapshot == nil {
		return emptyBody, nil
	}

	visibleTargets := collectOpenAIVisibleModelTargets(snapshot, accessKey)
	ids := make([]string, 0, len(visibleTargets))
	for modelID := range visibleTargets {
		ids = append(ids, modelID)
	}
	sort.Strings(ids)

	ownedBy := modelOwner(snapshot)
	currency := openAIModelListCurrency(snapshot)
	data := make([]openAIModel, 0, len(ids))
	for index, modelID := range ids {
		item := openAIModel{
			ID:      modelID,
			Object:  "model",
			Created: modelPlaceholderUnix,
			OwnedBy: ownedBy,
			Capability: buildOpenAIModelCapability(
				snapshot, catalogSnapshot, modelID, visibleTargets[modelID],
			),
			Price: buildOpenAIModelPrice(priceTable, modelID, currency),
		}
		encodedItem, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		required := int64(len(encodedItem))
		if index > 0 {
			required++
		}
		if required > limit-encodedLowerBound {
			return nil, errModelListTooLarge
		}
		encodedLowerBound += required
		data = append(data, item)
	}

	body, err := json.Marshal(openAIModelList{
		Object:                   "list",
		AccessKeyPriceMultiplier: multiplier,
		Data:                     data,
	})
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, errModelListTooLarge
	}
	return body, nil
}

func collectOpenAIVisibleModelTargets(
	snapshot *state.ConfigSnapshot,
	accessKey state.AccessKeyView,
) map[string][]state.RouteTarget {
	visible := make(map[string][]state.RouteTarget)
	for _, selectedProtocol := range modelListProtocols(protocol.OpenAICompletions) {
		if len(accessKey.Filters.Protocols) > 0 {
			if _, ok := accessKey.Filters.Protocols[selectedProtocol]; !ok {
				continue
			}
		}
		for _, byModel := range snapshot.ExecutionCandidates[selectedProtocol] {
			for modelID, targets := range byModel {
				if modelID == state.NoModelRouteKey {
					continue
				}
				if len(accessKey.Filters.Models) > 0 {
					if _, ok := accessKey.Filters.Models[modelID]; !ok {
						continue
					}
				}
				for _, target := range targets {
					if len(accessKey.Filters.Groups) > 0 {
						if _, ok := accessKey.Filters.Groups[target.GroupID]; !ok {
							continue
						}
					}
					visible[modelID] = append(visible[modelID], target)
				}
			}
		}
		if snapshot.AutoModels != nil && snapshot.AutoModels.Enabled() {
			operation := execution.OperationChatCompletion
			if selectedProtocol == protocol.OpenAIResponses {
				operation = execution.OperationResponsesCreate
			}
			if selectedProtocol == protocol.OpenAICompletions || selectedProtocol == protocol.OpenAIResponses {
				for _, entry := range snapshot.AutoModels.Config().Models {
					compiled, _ := snapshot.AutoModels.Lookup(entry.Name)
					if !compiled.Enabled {
						continue
					}
					_, allowed := allowedAutoPresets(
						snapshot,
						accessKey,
						compiled,
						dialect.RequestMetadata{Operation: operation},
						scheduler.Query{ClientProtocol: selectedProtocol},
					)
					if allowed {
						if _, exists := visible[entry.Name]; !exists {
							visible[entry.Name] = nil
						}
					}
				}
			}
		}
	}
	return visible
}

func openAIAccessKeyPriceMultiplier(accessKey state.AccessKeyView) string {
	multiplier := accessKey.PriceMultiplier
	if (accessKey.ID == 0 && multiplier == 0) || !multiplier.Valid() {
		multiplier = pricing.DefaultPriceMultiplier
	}
	return pricing.FormatPriceMultiplier(multiplier)
}

func openAIModelListCurrency(snapshot *state.ConfigSnapshot) pricing.Currency {
	if snapshot != nil && snapshot.Settings.Currency.Valid() {
		return snapshot.Settings.Currency
	}
	return pricing.USDCurrency
}

func buildOpenAIModelPrice(
	priceTable *pricing.Table,
	clientModel string,
	currency pricing.Currency,
) *openAIModelPrice {
	if priceTable == nil {
		return nil
	}
	rule, found := priceTable.LookupClient(clientModel)
	if !found {
		return nil
	}
	slots, ok := formatOpenAIModelPriceSlots(rule.Prices, currency)
	if !ok {
		return nil
	}
	tiers, ok := formatOpenAIModelPriceContextTiers(rule.ContextTiers, currency)
	if !ok {
		return nil
	}
	modes, ok := formatOpenAIModelPriceModeSchedules(rule.ModeSchedules, currency)
	if !ok {
		return nil
	}
	return &openAIModelPrice{
		Currency:      currency.Code,
		Prices:        slots,
		ContextTiers:  tiers,
		ModeSchedules: modes,
	}
}

func formatOpenAIModelPriceSlots(
	prices pricing.Prices,
	currency pricing.Currency,
) (openAIModelPriceSlots, bool) {
	input, ok := formatOpenAIModelPriceValue(prices.Input, currency)
	if !ok {
		return openAIModelPriceSlots{}, false
	}
	output, ok := formatOpenAIModelPriceValue(prices.Output, currency)
	if !ok {
		return openAIModelPriceSlots{}, false
	}
	cacheRead, ok := formatOpenAIModelPriceValue(prices.CacheRead, currency)
	if !ok {
		return openAIModelPriceSlots{}, false
	}
	cacheWrite, ok := formatOpenAIModelPriceValue(prices.CacheWrite, currency)
	if !ok {
		return openAIModelPriceSlots{}, false
	}
	return openAIModelPriceSlots{
		Input:      input,
		Output:     output,
		CacheRead:  cacheRead,
		CacheWrite: cacheWrite,
	}, true
}

func formatOpenAIModelPriceValue(
	price pricing.Price,
	currency pricing.Currency,
) (*string, bool) {
	if !price.Set {
		return nil, true
	}
	converted, ok := currency.PriceFromNanoUSD(price.NanoUSDPerMillion)
	if !ok {
		return nil, false
	}
	formatted := pricing.FormatAmount(converted)
	return &formatted, true
}

func formatOpenAIModelPriceContextTiers(
	tiers []pricing.ContextTier,
	currency pricing.Currency,
) ([]openAIModelPriceContextTier, bool) {
	result := make([]openAIModelPriceContextTier, 0, len(tiers))
	for _, tier := range tiers {
		slots, ok := formatOpenAIModelPriceSlots(tier.Prices, currency)
		if !ok {
			return nil, false
		}
		result = append(result, openAIModelPriceContextTier{
			ThresholdTokens: tier.InputThresholdTokens,
			Prices:          slots,
		})
	}
	return result, true
}

func formatOpenAIModelPriceModeSchedules(
	schedules map[pricing.Mode]pricing.Schedule,
	currency pricing.Currency,
) (map[pricing.Mode]openAIModelPriceSchedule, bool) {
	result := make(map[pricing.Mode]openAIModelPriceSchedule, len(schedules))
	for mode, schedule := range schedules {
		slots, ok := formatOpenAIModelPriceSlots(schedule.Prices, currency)
		if !ok {
			return nil, false
		}
		tiers, ok := formatOpenAIModelPriceContextTiers(schedule.ContextTiers, currency)
		if !ok {
			return nil, false
		}
		result[mode] = openAIModelPriceSchedule{
			Prices:       slots,
			ContextTiers: tiers,
		}
	}
	return result, true
}

func buildOpenAIModelCapability(
	snapshot *state.ConfigSnapshot,
	catalogSnapshot *catalog.Snapshot,
	modelID string,
	targets []state.RouteTarget,
) *catalog.ClientModelCapability {
	isAuto := false
	if snapshot != nil && snapshot.AutoModels != nil && snapshot.AutoModels.Enabled() {
		if entry, exists := snapshot.AutoModels.Lookup(modelID); exists && entry.Enabled {
			isAuto = true
		}
	}

	var metadata *catalog.ModelMetadata
	if !isAuto && catalogSnapshot != nil {
		if catalogModel, ok := lookupOpenAICatalogModel(catalogSnapshot, modelID, targets); ok {
			copied := catalogModel.Metadata
			metadata = &copied
		}
	}

	var overrides catalog.ClientModelOverrides
	if snapshot != nil {
		overrides = snapshot.ClientModelOverrides[modelID]
	}
	return catalog.ResolveClientModelCapability(metadata, modelID, overrides, isAuto)
}

func lookupOpenAICatalogModel(
	catalogSnapshot *catalog.Snapshot,
	clientModelID string,
	targets []state.RouteTarget,
) (catalog.Model, bool) {
	if catalogSnapshot == nil || len(catalogSnapshot.Providers) == 0 || len(targets) == 0 {
		return catalog.Model{}, false
	}

	sorted := append([]state.RouteTarget(nil), targets...)
	sort.Slice(sorted, func(i, j int) bool {
		left, right := sorted[i], sorted[j]
		if left.Mode != right.Mode {
			return left.Mode == channel.RouteNative
		}
		if left.GroupID != right.GroupID {
			return left.GroupID < right.GroupID
		}
		if left.ResolvedTarget.CatalogProviderID != right.ResolvedTarget.CatalogProviderID {
			return left.ResolvedTarget.CatalogProviderID < right.ResolvedTarget.CatalogProviderID
		}
		return left.UpstreamModelID < right.UpstreamModelID
	})

	type candidateKey struct {
		providerID string
		modelID    string
	}
	seen := make(map[candidateKey]struct{}, len(sorted))
	candidates := make([]candidateKey, 0, len(sorted))
	for _, target := range sorted {
		upstreamModelID := target.UpstreamModelID
		if upstreamModelID == "" {
			upstreamModelID = clientModelID
		}
		key := candidateKey{
			providerID: target.ResolvedTarget.CatalogProviderID,
			modelID:    upstreamModelID,
		}
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		candidates = append(candidates, key)
	}

	for _, candidate := range candidates {
		if candidate.providerID == "" {
			continue
		}
		if model, ok := catalogSnapshot.LookupExactModel(candidate.providerID, candidate.modelID); ok {
			return model, true
		}
	}
	for _, candidate := range candidates {
		if model, _, _, ok := catalogSnapshot.LookupModel("", candidate.modelID); ok {
			return model, true
		}
	}
	return catalog.Model{}, false
}
