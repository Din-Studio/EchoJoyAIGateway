package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/router-for-me/CLIProxyAPI/v8/gptload-embedded/modelcatalog"
)

const (
	// CodexModelCatalogVersion identifies the Codex client contract represented by the embedded snapshot.
	CodexModelCatalogVersion = modelcatalog.ClientVersion
	// CodexModelCatalogCPASDKVersion identifies the CPA SDK release tested with this snapshot.
	CodexModelCatalogCPASDKVersion = "v8.0.60"
	codexModelCatalogSHA256        = modelcatalog.ClientSHA256
	codexFallbackModel             = "gpt-5.5"
)

const personalityPlaceholder = "{{ personality }}"

// Client templates and CPA reasoning levels share the same pinned source.
var codexClientModelsJSON = modelcatalog.ClientJSON()

type codexModelCatalog struct {
	models   map[string]map[string]any
	fallback map[string]any
}

var (
	codexModelCatalogOnce sync.Once
	codexModelCatalogData codexModelCatalog
	codexModelCatalogErr  error
)

// ClientModelCapability is the unified outward capability view of a client
// model, merging catalog metadata with exact built-in Codex template entries
// and explicit ClientModelOverrides without falling back to gpt-5.5.
type ClientModelCapability struct {
	Attachment                     *bool                  `json:"attachment,omitempty"`
	Reasoning                      *bool                  `json:"reasoning,omitempty"`
	ToolCall                       *bool                  `json:"tool_call,omitempty"`
	StructuredOutput               *bool                  `json:"structured_output,omitempty"`
	Temperature                    *bool                  `json:"temperature,omitempty"`
	Modalities                     *ClientModelModalities `json:"modalities,omitempty"`
	Limits                         *ClientModelLimits     `json:"limits,omitempty"`
	SupportedReasoningLevels       []string               `json:"supported_reasoning_levels,omitempty"`
	DefaultReasoningLevel          *string                `json:"default_reasoning_level,omitempty"`
	SupportsReasoningEffortUpdates *bool                  `json:"supports_reasoning_effort_updates,omitempty"`
	ServiceTiers                   []string               `json:"service_tiers,omitempty"`
}

// ClientModelModalities describes supported input and output modalities.
type ClientModelModalities struct {
	Input  []string `json:"input,omitempty"`
	Output []string `json:"output,omitempty"`
}

// ClientModelLimits describes context and token limits.
type ClientModelLimits struct {
	Context *int64 `json:"context,omitempty"`
	Input   *int64 `json:"input,omitempty"`
	Output  *int64 `json:"output,omitempty"`
}

// ResolveClientModelCapability merges optional catalog metadata with exact
// built-in Codex template capabilities (when !forceNoTemplate) and explicit
// overrides. Returns nil when no capability field is available.
func ResolveClientModelCapability(
	metadata *ModelMetadata,
	model string,
	overrides ClientModelOverrides,
	forceNoTemplate bool,
) *ClientModelCapability {
	var result ClientModelCapability
	hasAny := false

	if metadata != nil {
		if metadata.Capabilities.Attachment != nil {
			result.Attachment = cloneBool(metadata.Capabilities.Attachment)
			hasAny = true
		}
		if metadata.Capabilities.Reasoning != nil {
			result.Reasoning = cloneBool(metadata.Capabilities.Reasoning)
			hasAny = true
		}
		if metadata.Capabilities.ToolCall != nil {
			result.ToolCall = cloneBool(metadata.Capabilities.ToolCall)
			hasAny = true
		}
		if metadata.Capabilities.StructuredOutput != nil {
			result.StructuredOutput = cloneBool(metadata.Capabilities.StructuredOutput)
			hasAny = true
		}
		if metadata.Capabilities.Temperature != nil {
			result.Temperature = cloneBool(metadata.Capabilities.Temperature)
			hasAny = true
		}
		if len(metadata.Modalities.Input) > 0 || len(metadata.Modalities.Output) > 0 {
			result.Modalities = &ClientModelModalities{
				Input:  append([]string(nil), metadata.Modalities.Input...),
				Output: append([]string(nil), metadata.Modalities.Output...),
			}
			hasAny = true
		}
		if metadata.Limits.Context != nil || metadata.Limits.Input != nil || metadata.Limits.Output != nil {
			result.Limits = &ClientModelLimits{
				Context: cloneInt64(metadata.Limits.Context),
				Input:   cloneInt64(metadata.Limits.Input),
				Output:  cloneInt64(metadata.Limits.Output),
			}
			hasAny = true
		}
	}

	exactProfile, matched, err := ResolveExactClientModelCapabilities(model, overrides, forceNoTemplate)
	if err == nil && matched {
		if len(exactProfile.SupportedReasoningLevels) > 0 {
			result.SupportedReasoningLevels = exactProfile.SupportedReasoningLevels
			hasAny = true
		}
		if exactProfile.DefaultReasoningLevel != nil {
			result.DefaultReasoningLevel = exactProfile.DefaultReasoningLevel
			hasAny = true
		}
		if exactProfile.SupportsReasoningEffortUpdates != nil {
			result.SupportsReasoningEffortUpdates = exactProfile.SupportsReasoningEffortUpdates
			hasAny = true
		}
		if exactProfile.ContextWindow != nil && (exactProfile.ContextWindowOverridden || result.Limits == nil || result.Limits.Context == nil) {
			if result.Limits == nil {
				result.Limits = &ClientModelLimits{}
			}
			result.Limits.Context = exactProfile.ContextWindow
			hasAny = true
		}
		if len(exactProfile.InputModalities) > 0 && (exactProfile.InputModalitiesOverridden || result.Modalities == nil || len(result.Modalities.Input) == 0) {
			if result.Modalities == nil {
				result.Modalities = &ClientModelModalities{}
			}
			result.Modalities.Input = exactProfile.InputModalities
			hasAny = true
		}
		if len(exactProfile.ServiceTiers) > 0 {
			result.ServiceTiers = exactProfile.ServiceTiers
			hasAny = true
		}
	}

	if !hasAny {
		return nil
	}
	return &result
}

// ExactClientModelCapabilities holds model capabilities resolved strictly from
// an exact built-in Codex template match (when allowed) and explicit
// ClientModelOverrides, without falling back to the generic gpt-5.5 template.
type ExactClientModelCapabilities struct {
	ContextWindow                  *int64
	InputModalities                []string
	SupportedReasoningLevels       []string
	DefaultReasoningLevel          *string
	SupportsReasoningEffortUpdates *bool
	ServiceTiers                   []string
	ContextWindowOverridden        bool
	InputModalitiesOverridden      bool
	ServiceTiersOverridden         bool
}

// HasBuiltInCodexTemplate reports whether model exactly matches one of the
// built-in Codex client model templates without falling back to codexFallbackModel.
func HasBuiltInCodexTemplate(model string) (bool, error) {
	catalog, err := loadCodexModelCatalog()
	if err != nil {
		return false, err
	}
	_, matched := catalog.models[model]
	return matched, nil
}

// ResolveExactClientModelCapabilities resolves capability fields from exact
// built-in Codex template matches and explicit admin overrides without falling
// back to codexFallbackModel.
func ResolveExactClientModelCapabilities(
	model string,
	overrides ClientModelOverrides,
	forceNoTemplate bool,
) (ExactClientModelCapabilities, bool, error) {
	catalog, err := loadCodexModelCatalog()
	if err != nil {
		return ExactClientModelCapabilities{}, false, err
	}
	template, matched := catalog.models[model]
	if forceNoTemplate {
		matched = false
	}
	if matched {
		automatic, err := clientModelProfileFromTemplate(template)
		if err != nil {
			return ExactClientModelCapabilities{}, false, fmt.Errorf("resolve Codex model %q: %w", model, err)
		}
		effective := automatic.Apply(overrides)
		updates := modelcatalog.SupportsReasoningUpdates(model)
		var defaultLevel *string
		if effective.DefaultReasoningLevel != "" {
			value := effective.DefaultReasoningLevel
			defaultLevel = &value
		}
		return ExactClientModelCapabilities{
			ContextWindow:                  cloneProfileValue(effective.ContextWindow),
			InputModalities:                append([]string(nil), effective.InputModalities...),
			SupportedReasoningLevels:       append([]string(nil), effective.SupportedReasoningLevels...),
			DefaultReasoningLevel:          defaultLevel,
			SupportsReasoningEffortUpdates: &updates,
			ServiceTiers:                   append([]string(nil), effective.ServiceTiers...),
			ContextWindowOverridden:        overrides.ContextWindow != nil,
			InputModalitiesOverridden:      overrides.InputModalities != nil,
			ServiceTiersOverridden:         overrides.ServiceTiers != nil,
		}, true, nil
	}

	var result ExactClientModelCapabilities
	hasAny := false
	if overrides.ContextWindow != nil {
		result.ContextWindow = cloneProfileValue(overrides.ContextWindow)
		result.ContextWindowOverridden = true
		hasAny = true
	}
	if overrides.InputModalities != nil && len(*overrides.InputModalities) > 0 {
		result.InputModalities = append([]string(nil), (*overrides.InputModalities)...)
		result.InputModalitiesOverridden = true
		hasAny = true
	}
	if overrides.SupportedReasoningLevels != nil && len(*overrides.SupportedReasoningLevels) > 0 {
		result.SupportedReasoningLevels = append([]string(nil), (*overrides.SupportedReasoningLevels)...)
		preferred := ""
		if overrides.DefaultReasoningLevel != nil {
			preferred = *overrides.DefaultReasoningLevel
		}
		if resolved := resolveDefaultReasoningLevel(result.SupportedReasoningLevels, preferred); resolved != "" {
			result.DefaultReasoningLevel = &resolved
		}
		hasAny = true
	} else if overrides.DefaultReasoningLevel != nil && strings.TrimSpace(*overrides.DefaultReasoningLevel) != "" {
		resolved := strings.TrimSpace(*overrides.DefaultReasoningLevel)
		result.DefaultReasoningLevel = &resolved
		hasAny = true
	}
	if overrides.ServiceTiers != nil && len(*overrides.ServiceTiers) > 0 {
		result.ServiceTiers = append([]string(nil), (*overrides.ServiceTiers)...)
		result.ServiceTiersOverridden = true
		hasAny = true
	}
	return result, hasAny, nil
}

// BuildCodexCatalogModel 用同一资料契约生成普通模型或虚拟模型的目录条目。
func BuildCodexCatalogModel(
	model string,
	priority int,
	overrides ClientModelOverrides,
	forceFallback bool,
) (map[string]any, ClientModelProfile, ClientModelProfile, error) {
	catalog, err := loadCodexModelCatalog()
	if err != nil {
		return nil, ClientModelProfile{}, ClientModelProfile{}, err
	}
	template, matched := catalog.models[model]
	if !matched || forceFallback {
		template = catalog.fallback
		matched = false
	}
	resolved := cloneCodexModelMap(template)
	resolved["slug"] = model
	resolved["supports_reasoning_effort_updates"] = !forceFallback && modelcatalog.SupportsReasoningUpdates(model)
	resolved["priority"] = priority
	resolved["visibility"] = "list"
	if !matched {
		resolved["display_name"] = model
		resolved["description"] = model
		delete(resolved, "upgrade")
		delete(resolved, "availability_nux")
	}

	automatic, err := clientModelProfileFromTemplate(resolved)
	if err != nil {
		return nil, ClientModelProfile{}, ClientModelProfile{}, fmt.Errorf("resolve Codex model %q: %w", model, err)
	}
	effective := automatic.Apply(overrides)
	applyClientModelProfile(resolved, effective, overrides)
	if err := applyLegacyBaseInstructions(resolved); err != nil {
		return nil, ClientModelProfile{}, ClientModelProfile{}, fmt.Errorf("resolve Codex model %q: %w", model, err)
	}
	return resolved, automatic, effective, nil
}

func loadCodexModelCatalog() (codexModelCatalog, error) {
	codexModelCatalogOnce.Do(func() {
		decoder := json.NewDecoder(bytes.NewReader(codexClientModelsJSON))
		decoder.UseNumber()
		var payload struct {
			Models []map[string]any `json:"models"`
		}
		if err := decoder.Decode(&payload); err != nil {
			codexModelCatalogErr = fmt.Errorf("decode Codex %s model catalog: %w", CodexModelCatalogVersion, err)
			return
		}
		models := make(map[string]map[string]any, len(payload.Models))
		for _, model := range payload.Models {
			slug, _ := model["slug"].(string)
			if strings.TrimSpace(slug) == "" {
				codexModelCatalogErr = fmt.Errorf("Codex %s model catalog contains an empty slug", CodexModelCatalogVersion)
				return
			}
			if _, duplicate := models[slug]; duplicate {
				codexModelCatalogErr = fmt.Errorf("Codex %s model catalog contains duplicate slug %q", CodexModelCatalogVersion, slug)
				return
			}
			models[slug] = model
		}
		fallback := models[codexFallbackModel]
		if fallback == nil {
			codexModelCatalogErr = fmt.Errorf("Codex %s model catalog is missing fallback %q", CodexModelCatalogVersion, codexFallbackModel)
			return
		}
		codexModelCatalogData = codexModelCatalog{models: models, fallback: fallback}
	})
	return codexModelCatalogData, codexModelCatalogErr
}

func clientModelProfileFromTemplate(model map[string]any) (ClientModelProfile, error) {
	displayName, _ := model["display_name"].(string)
	if strings.TrimSpace(displayName) == "" {
		return ClientModelProfile{}, fmt.Errorf("display_name is missing")
	}
	contextWindow, err := codexInteger(model["context_window"])
	if err != nil || contextWindow < 1 {
		return ClientModelProfile{}, fmt.Errorf("context_window is invalid")
	}
	description, _ := model["description"].(string)
	var autoCompactTokenLimit *int64
	if model["auto_compact_token_limit"] != nil {
		limit, err := codexInteger(model["auto_compact_token_limit"])
		if err != nil || limit < 1 || limit > 9_007_199_254_740_991 {
			return ClientModelProfile{}, fmt.Errorf("auto_compact_token_limit is invalid")
		}
		autoCompactTokenLimit = &limit
	}
	reasoningLevels, err := codexReasoningEfforts(model["supported_reasoning_levels"])
	if err != nil || len(reasoningLevels) == 0 {
		return ClientModelProfile{}, fmt.Errorf("supported_reasoning_levels is invalid")
	}
	inputModalities, err := codexStrings(model["input_modalities"])
	if err != nil || len(inputModalities) == 0 {
		return ClientModelProfile{}, fmt.Errorf("input_modalities is invalid")
	}
	serviceTiers, err := codexServiceTierIDs(model["service_tiers"])
	if err != nil {
		return ClientModelProfile{}, fmt.Errorf("service_tiers: %w", err)
	}
	defaultReasoningLevel, _ := model["default_reasoning_level"].(string)
	return ClientModelProfile{
		DisplayName:              displayName,
		Description:              description,
		ContextWindow:            &contextWindow,
		AutoCompactTokenLimit:    autoCompactTokenLimit,
		SupportedReasoningLevels: reasoningLevels,
		DefaultReasoningLevel:    resolveDefaultReasoningLevel(reasoningLevels, defaultReasoningLevel),
		InputModalities:          inputModalities,
		ServiceTiers:             serviceTiers,
	}, nil
}

func applyClientModelProfile(
	model map[string]any,
	effective ClientModelProfile,
	overrides ClientModelOverrides,
) {
	model["display_name"] = effective.DisplayName
	model["description"] = effective.Description
	if overrides.ContextWindow != nil {
		model["context_window"] = *effective.ContextWindow
		model["max_context_window"] = *effective.ContextWindow
	}
	if overrides.AutoCompactTokenLimit != nil {
		model["auto_compact_token_limit"] = *effective.AutoCompactTokenLimit
	}
	if overrides.SupportedReasoningLevels != nil {
		model["supported_reasoning_levels"] = codexReasoningLevels(
			model["supported_reasoning_levels"],
			effective.SupportedReasoningLevels,
		)
	}
	model["default_reasoning_level"] = effective.DefaultReasoningLevel
	if overrides.InputModalities != nil {
		model["input_modalities"] = append([]string{}, effective.InputModalities...)
	}
	if overrides.ServiceTiers != nil {
		model["service_tiers"] = codexServiceTiers(model["service_tiers"], effective.ServiceTiers)
		// 旧字段仍被部分客户端读取，隐藏 Fast 时一并清除，避免继续显示。
		legacy := []string{}
		if slices.Contains(effective.ServiceTiers, "priority") {
			legacy = append(legacy, "fast")
		}
		model["additional_speed_tiers"] = legacy
	}
	// 目录默认使用标准档位，加速档位由客户端显式选择。
	model["default_service_tier"] = nil
}

func codexServiceTierIDs(value any) ([]string, error) {
	result := []string{}
	if value == nil {
		return result, nil
	}
	tiers, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("must be an array")
	}
	for _, value := range tiers {
		tier, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("entry must be an object")
		}
		id, _ := tier["id"].(string)
		if id == "" {
			return nil, fmt.Errorf("entry id is missing")
		}
		// 编辑器只管理网关已有的 Fast / Ultrafast 处理模式。
		if slices.Contains([]string{"priority", "ultrafast"}, id) && !slices.Contains(result, id) {
			result = append(result, id)
		}
	}
	return result, nil
}

func codexServiceTiers(existing any, ids []string) []any {
	presets := map[string]map[string]any{}
	if tiers, ok := existing.([]any); ok {
		for _, value := range tiers {
			if tier, ok := value.(map[string]any); ok {
				id, _ := tier["id"].(string)
				presets[id] = tier
			}
		}
	}
	result := make([]any, 0, len(ids))
	for _, id := range ids {
		if preset := presets[id]; preset != nil {
			result = append(result, preset)
			continue
		}
		name := "Fast"
		if id == "ultrafast" {
			name = "Ultrafast"
		}
		result = append(result, map[string]any{
			"id": id, "name": name, "description": name + " processing",
		})
	}
	return result
}

func applyLegacyBaseInstructions(model map[string]any) error {
	messages, ok := model["model_messages"].(map[string]any)
	if !ok {
		return fmt.Errorf("model_messages is missing")
	}
	template, _ := messages["instructions_template"].(string)
	if template == "" {
		return fmt.Errorf("model_messages.instructions_template is missing")
	}
	var defaultPersonality string
	if variables, ok := messages["instructions_variables"].(map[string]any); ok {
		defaultPersonality, _ = variables["personality_default"].(string)
	}
	model["base_instructions"] = replacePersonality(template, defaultPersonality)
	return nil
}

func replacePersonality(template, personality string) string {
	return strings.ReplaceAll(template, personalityPlaceholder, personality)
}

func codexReasoningEfforts(value any) ([]string, error) {
	levels, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("must be an array")
	}
	result := make([]string, 0, len(levels))
	for _, value := range levels {
		level, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("entry must be an object")
		}
		effort, _ := level["effort"].(string)
		if effort == "" {
			return nil, fmt.Errorf("entry effort is missing")
		}
		result = append(result, effort)
	}
	return result, nil
}

func codexReasoningLevels(existing any, efforts []string) []any {
	descriptions := make(map[string]string)
	if levels, ok := existing.([]any); ok {
		for _, value := range levels {
			level, _ := value.(map[string]any)
			effort, _ := level["effort"].(string)
			description, _ := level["description"].(string)
			if effort != "" {
				descriptions[effort] = description
			}
		}
	}
	result := make([]any, 0, len(efforts))
	for _, effort := range efforts {
		description := descriptions[effort]
		if description == "" {
			description = effort
		}
		result = append(result, map[string]any{"effort": effort, "description": description})
	}
	return result
}

func codexStrings(value any) ([]string, error) {
	values, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("must be an array")
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		item, ok := value.(string)
		if !ok || item == "" {
			return nil, fmt.Errorf("entry must be a non-empty string")
		}
		result = append(result, item)
	}
	return result, nil
}

func codexInteger(value any) (int64, error) {
	switch value := value.(type) {
	case json.Number:
		return value.Int64()
	case int64:
		return value, nil
	case int:
		return int64(value), nil
	default:
		return 0, fmt.Errorf("must be an integer")
	}
}

func cloneCodexModelMap(source map[string]any) map[string]any {
	result := make(map[string]any, len(source))
	for key, value := range source {
		result[key] = cloneCodexModelValue(value)
	}
	return result
}

func cloneCodexModelValue(value any) any {
	switch value := value.(type) {
	case map[string]any:
		return cloneCodexModelMap(value)
	case []any:
		result := make([]any, len(value))
		for index, item := range value {
			result[index] = cloneCodexModelValue(item)
		}
		return result
	default:
		return value
	}
}
