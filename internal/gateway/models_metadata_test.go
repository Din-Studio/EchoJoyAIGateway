package gateway

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"gpt-load/internal/automodel"
	"gpt-load/internal/catalog"
	"gpt-load/internal/channel"
	"gpt-load/internal/dialect"
	"gpt-load/internal/execution"
	"gpt-load/internal/health"
	"gpt-load/internal/pricing"
	"gpt-load/internal/protocol"
	"gpt-load/internal/state"
	"gpt-load/internal/testutil/encryptiontest"
)

func TestOpenAIModelsEndpointIncludesCapabilityPriceAndMultiplier(t *testing.T) {
	keyService := encryptiontest.Service(t, "openai-models-metadata-test-key")
	manager := state.NewManager()

	keyMultiplier, err := pricing.ParsePriceMultiplier("1.5")
	if err != nil {
		t.Fatal(err)
	}
	zeroMultiplier := pricing.PriceMultiplier(0)
	claudeLevels := []string{"low", "high"}
	claudeDefault := "high"
	claudeContext := int64(300_000)
	claudeModalities := []string{"text", "image"}
	claudeTiers := []string{"priority"}

	if _, err := manager.Publish(state.CompileInput{
		ChannelRegistry: channel.NewRegistry(),
		SystemSettings: map[string]any{
			state.SettingCurrency:     "CNY",
			state.SettingExchangeRate: "7.2",
		},
		ClientModelOverrides: map[string]catalog.ClientModelOverrides{
			"claude-configured": {
				SupportedReasoningLevels: &claudeLevels,
				DefaultReasoningLevel:    &claudeDefault,
				ContextWindow:            &claudeContext,
				InputModalities:          &claudeModalities,
				ServiceTiers:             &claudeTiers,
			},
		},
		Groups: []state.GroupConfig{
			{
				ID: 1, Name: "openai-group", ChannelID: channel.OpenAI, ConnectionType: "api_key",
				Params: json.RawMessage(`{}`), Enabled: true,
				Models: []state.ModelConfig{
					{ID: "gpt-6-astra"},
					{ID: "private-unpriced"},
				},
			},
			{
				ID: 2, Name: "anthropic-group", ChannelID: channel.Anthropic, ConnectionType: "api_key",
				Params: json.RawMessage(`{}`), Enabled: true,
				Models: []state.ModelConfig{
					{ID: "claude-sonnet-4-5"},
					{ID: "claude-sonnet-4-5", Alias: "claude-configured"},
				},
			},
		},
		AccessKeys: []state.AccessKeyConfig{
			{
				ID: 1, Name: "client-1.5x", KeyHash: keyService.Hash("gl-mult"),
				Status: state.AccessKeyStatusActive, PriceMultiplier: &keyMultiplier,
			},
			{
				ID: 2, Name: "client-free", KeyHash: keyService.Hash("gl-zero"),
				Status: state.AccessKeyStatusActive, PriceMultiplier: &zeroMultiplier,
			},
		},
	}); err != nil {
		t.Fatalf("Publish() error = %v", err)
	}

	yes, no := true, false
	context200k := int64(200_000)
	output64k := int64(64_000)
	catalogRuntime := &catalog.Runtime{}
	catalogRuntime.Publish(&catalog.Snapshot{
		Providers: map[string]catalog.Provider{
			"anthropic": {
				ID: "anthropic",
				Models: map[string]catalog.Model{
					"claude-sonnet-4-5": {
						ID: "claude-sonnet-4-5",
						Metadata: catalog.ModelMetadata{
							Capabilities: catalog.ModelCapabilities{
								Attachment:       &yes,
								Reasoning:        &yes,
								ToolCall:         &yes,
								StructuredOutput: &no,
								Temperature:      &yes,
							},
							Modalities: catalog.ModelModalities{
								Input:  []string{"text", "image"},
								Output: []string{"text"},
							},
							Limits: catalog.ModelLimits{
								Context: &context200k,
								Output:  &output64k,
							},
						},
					},
				},
			},
		},
	})

	priceTable, err := pricing.NewTableWithClientRules(
		// Upstream cost only — must never appear on /v1/models.
		[]pricing.Rule{{
			Identity: pricing.Identity{ChannelID: string(channel.OpenAI), ModelID: "private-unpriced"},
			Prices: pricing.Prices{
				Input:  pricing.Price{NanoUSDPerMillion: 99_000_000_000, Set: true},
				Output: pricing.Price{NanoUSDPerMillion: 199_000_000_000, Set: true},
			},
		}},
		[]pricing.ClientRule{{
			ClientModel: "claude-sonnet-4-5",
			Prices: pricing.Prices{
				Input:     pricing.Price{NanoUSDPerMillion: 1_000_000_000, Set: true},
				Output:    pricing.Price{NanoUSDPerMillion: 5_000_000_000, Set: true},
				CacheRead: pricing.Price{NanoUSDPerMillion: 100_000_000, Set: true},
			},
			ContextTiers: []pricing.ContextTier{{
				InputThresholdTokens: 128_000,
				Prices: pricing.Prices{
					Input:  pricing.Price{NanoUSDPerMillion: 2_000_000_000, Set: true},
					Output: pricing.Price{NanoUSDPerMillion: 10_000_000_000, Set: true},
				},
			}},
			ModeSchedules: map[pricing.Mode]pricing.Schedule{
				pricing.ModeFast: {
					Prices: pricing.Prices{
						Input:  pricing.Price{NanoUSDPerMillion: 2_000_000_000, Set: true},
						Output: pricing.Price{NanoUSDPerMillion: 10_000_000_000, Set: true},
					},
				},
			},
		}},
	)
	if err != nil {
		t.Fatalf("NewTableWithClientRules() error = %v", err)
	}

	registry := state.NewCredentialRegistry()
	handler := NewHandler(
		manager, registry, keyService, &scriptedForwarder{}, dialect.NewSet(),
		health.NewStatsStore(), health.NewMutationCoordinator(),
		nil, nil, &mutableGatewayPriceTableProvider{table: priceTable},
		newTestSharedState(t, registry),
	)
	handler.catalog = catalogRuntime
	engine := gin.New()
	bindGatewayRoutesForTest(t, engine, handler)

	request := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	request.Header.Set("Authorization", "Bearer gl-mult")
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
	}

	var response openAIModelList
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v; body=%s", err, recorder.Body.String())
	}
	if response.Object != "list" || response.AccessKeyPriceMultiplier != "1.5" {
		t.Fatalf("envelope = object=%q multiplier=%q", response.Object, response.AccessKeyPriceMultiplier)
	}

	byID := make(map[string]openAIModel, len(response.Data))
	for _, item := range response.Data {
		byID[item.ID] = item
	}

	// 1. Non-Codex model in models.dev without reasoning overrides:
	//    has models.dev capabilities + CNY unified price, NO gpt-5.5 reasoning fallback.
	sonnet := byID["claude-sonnet-4-5"]
	if sonnet.Capability == nil {
		t.Fatalf("claude-sonnet-4-5 capability is nil")
	}
	if sonnet.Capability.Reasoning == nil || !*sonnet.Capability.Reasoning ||
		sonnet.Capability.ToolCall == nil || !*sonnet.Capability.ToolCall ||
		sonnet.Capability.StructuredOutput == nil || *sonnet.Capability.StructuredOutput ||
		sonnet.Capability.Limits == nil || sonnet.Capability.Limits.Context == nil || *sonnet.Capability.Limits.Context != 200_000 ||
		sonnet.Capability.Limits.Output == nil || *sonnet.Capability.Limits.Output != 64_000 ||
		sonnet.Capability.Modalities == nil || !reflect.DeepEqual(sonnet.Capability.Modalities.Input, []string{"text", "image"}) {
		t.Fatalf("unexpected claude-sonnet-4-5 capability: %#v", sonnet.Capability)
	}
	if len(sonnet.Capability.SupportedReasoningLevels) != 0 ||
		sonnet.Capability.DefaultReasoningLevel != nil ||
		sonnet.Capability.SupportsReasoningEffortUpdates != nil {
		t.Fatalf("non-Codex model unexpectedly returned reasoning effort fallback: %#v", sonnet.Capability)
	}
	if sonnet.Price == nil || sonnet.Price.Currency != pricing.CurrencyCNY ||
		sonnet.Price.Prices.Input == nil || *sonnet.Price.Prices.Input != "7.2" ||
		sonnet.Price.Prices.Output == nil || *sonnet.Price.Prices.Output != "36" ||
		sonnet.Price.Prices.CacheRead == nil || *sonnet.Price.Prices.CacheRead != "0.72" ||
		sonnet.Price.Prices.CacheWrite != nil ||
		len(sonnet.Price.ContextTiers) != 1 || sonnet.Price.ContextTiers[0].ThresholdTokens != 128_000 ||
		*sonnet.Price.ContextTiers[0].Prices.Input != "14.4" ||
		*sonnet.Price.ModeSchedules[pricing.ModeFast].Prices.Output != "72" {
		t.Fatalf("unexpected claude-sonnet-4-5 price: %#v", sonnet.Price)
	}

	// 2. Non-Codex model with admin overrides merges models.dev + explicit reasoning overrides.
	configured := byID["claude-configured"]
	if configured.Capability == nil ||
		!reflect.DeepEqual(configured.Capability.SupportedReasoningLevels, claudeLevels) ||
		configured.Capability.DefaultReasoningLevel == nil || *configured.Capability.DefaultReasoningLevel != "high" ||
		configured.Capability.SupportsReasoningEffortUpdates != nil ||
		configured.Capability.Limits == nil || *configured.Capability.Limits.Context != 300_000 ||
		!reflect.DeepEqual(configured.Capability.ServiceTiers, claudeTiers) ||
		configured.Capability.Reasoning == nil || !*configured.Capability.Reasoning {
		t.Fatalf("unexpected claude-configured capability: %#v", configured.Capability)
	}
	if configured.Price != nil {
		t.Fatalf("unpriced alias unexpectedly returned price: %#v", configured.Price)
	}

	// 3. Exact built-in Codex model returns exact reasoning levels & updates flag.
	astra := byID["gpt-6-astra"]
	if astra.Capability == nil ||
		!reflect.DeepEqual(astra.Capability.SupportedReasoningLevels, []string{"low", "medium", "high", "xhigh", "max", "ultra"}) ||
		astra.Capability.DefaultReasoningLevel == nil || *astra.Capability.DefaultReasoningLevel != "low" ||
		astra.Capability.SupportsReasoningEffortUpdates == nil || !*astra.Capability.SupportsReasoningEffortUpdates ||
		astra.Capability.Limits == nil || astra.Capability.Limits.Context == nil || *astra.Capability.Limits.Context != 272_000 {
		t.Fatalf("unexpected gpt-6-astra capability: %#v", astra.Capability)
	}

	// 4. Unpriced model with upstream-only cost must return null capability and null price.
	privateModel := byID["private-unpriced"]
	if privateModel.Capability != nil || privateModel.Price != nil {
		t.Fatalf("private-unpriced leaked metadata or upstream cost: %#v", privateModel)
	}
	if strings.Contains(recorder.Body.String(), "99") || strings.Contains(recorder.Body.String(), "199") {
		t.Fatalf("response leaked upstream cost: %s", recorder.Body.String())
	}

	// 5. Explicit zero multiplier key must report "0", not default "1".
	zeroReq := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	zeroReq.Header.Set("Authorization", "Bearer gl-zero")
	zeroRec := httptest.NewRecorder()
	engine.ServeHTTP(zeroRec, zeroReq)
	var zeroResp openAIModelList
	if err := json.Unmarshal(zeroRec.Body.Bytes(), &zeroResp); err != nil {
		t.Fatal(err)
	}
	if zeroResp.AccessKeyPriceMultiplier != "0" {
		t.Fatalf("zero multiplier key = %q, want 0", zeroResp.AccessKeyPriceMultiplier)
	}

	// 6. Anthropic, Codex, and Gemini endpoints must remain unchanged (no price/multiplier).
	for _, check := range []struct {
		name    string
		target  string
		headers http.Header
	}{
		{"anthropic", "/v1/models", http.Header{"Authorization": {"Bearer gl-mult"}, "Anthropic-Version": {"2023-06-01"}}},
		{"codex", "/v1/models?client_version=0.159.2", http.Header{"Authorization": {"Bearer gl-mult"}}},
		{"gemini", "/v1beta/models?key=gl-mult", http.Header{}},
	} {
		t.Run(check.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, check.target, nil)
			req.Header = check.headers.Clone()
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s status = %d %s", check.name, rec.Code, rec.Body.String())
			}
			for _, forbidden := range []string{`"access_key_price_multiplier"`, `"price"`} {
				if strings.Contains(rec.Body.String(), forbidden) {
					t.Fatalf("%s response unexpectedly contains %s: %s", check.name, forbidden, rec.Body.String())
				}
			}
		})
	}
}

func TestOpenAIModelsAutoModelDoesNotInheritSameNamedCodexTemplate(t *testing.T) {
	autoModels, err := automodel.Compile(automodel.Config{
		Enabled: true, Model: "decision-model", TimeoutSeconds: 2,
		Models: []automodel.Entry{{
			ID: "auto-1", Name: "gpt-6-astra", Fallback: "balanced",
			Presets: []automodel.Preset{{
				ID: "balanced", Name: "Balanced", Description: "General",
				Model: "backend-model", ParameterOverrides: json.RawMessage(`[]`),
			}},
		}},
	}, map[string]struct{}{"backend-model": {}}, map[string]struct{}{"decision-model": {}})
	if err != nil {
		t.Fatal(err)
	}

	snapshot := &state.ConfigSnapshot{
		ExecutionCandidates: state.ExecutionCandidateIndex{
			protocol.OpenAICompletions: {
				execution.OperationChatCompletion: {
					"backend-model": {{GroupID: 1}},
				},
			},
		},
		GroupCatalog: map[uint]state.GroupCatalogView{1: {ID: 1, Enabled: true}},
		AutoModels:   autoModels,
	}

	body, err := buildVisibleModelListWithContext(
		snapshot, nil, nil, state.AccessKeyView{ID: 1, PriceMultiplier: pricing.DefaultPriceMultiplier},
		protocol.OpenAICompletions, 1<<20,
	)
	if err != nil {
		t.Fatalf("buildVisibleModelListWithContext() error = %v", err)
	}
	var response openAIModelList
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatal(err)
	}
	for _, item := range response.Data {
		if item.ID == "gpt-6-astra" && item.Capability != nil {
			t.Fatalf("auto-model inherited Codex template capability: %#v", item.Capability)
		}
	}
}

func TestOpenAIModelsCapabilityRespectsGroupFilterAndSizeLimit(t *testing.T) {
	snapshot, err := state.Compile(state.CompileInput{
		ChannelRegistry: channel.NewRegistry(),
		Groups: []state.GroupConfig{
			{
				ID: 1, Name: "group-openai", ChannelID: channel.OpenAI, ConnectionType: "api_key",
				Params: json.RawMessage(`{}`), Enabled: true,
				Models: []state.ModelConfig{{ID: "m-openai", Alias: "shared-alias"}},
			},
			{
				ID: 2, Name: "group-anthropic", ChannelID: channel.Anthropic, ConnectionType: "api_key",
				Params: json.RawMessage(`{}`), Enabled: true,
				Models: []state.ModelConfig{{ID: "m-anthropic", Alias: "shared-alias"}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	catalogSnapshot := &catalog.Snapshot{
		Providers: map[string]catalog.Provider{
			"openai": {
				ID:     "openai",
				Models: map[string]catalog.Model{"m-openai": {ID: "m-openai", Metadata: catalog.ModelMetadata{Capabilities: catalog.ModelCapabilities{Reasoning: &no}}}},
			},
			"anthropic": {
				ID:     "anthropic",
				Models: map[string]catalog.Model{"m-anthropic": {ID: "m-anthropic", Metadata: catalog.ModelMetadata{Capabilities: catalog.ModelCapabilities{Reasoning: &yes}}}},
			},
		},
	}

	group2Key := state.AccessKeyView{
		ID: 1, PriceMultiplier: pricing.DefaultPriceMultiplier,
		Filters: state.FilterSet{Groups: map[uint]struct{}{2: {}}},
	}
	body, err := buildVisibleModelListWithContext(
		snapshot, nil, catalogSnapshot, group2Key, protocol.OpenAICompletions, 1<<20,
	)
	if err != nil {
		t.Fatalf("buildVisibleModelListWithContext() error = %v", err)
	}
	var response openAIModelList
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Data) != 1 || response.Data[0].Capability == nil ||
		response.Data[0].Capability.Reasoning == nil || !*response.Data[0].Capability.Reasoning {
		t.Fatalf("group-filtered capability = %s", body)
	}

	// Exact byte boundary must succeed; 1 byte smaller must fail with errModelListTooLarge.
	exact, err := buildVisibleModelListWithContext(
		snapshot, nil, catalogSnapshot, group2Key, protocol.OpenAICompletions, int64(len(body)),
	)
	if err != nil || string(exact) != string(body) {
		t.Fatalf("exact boundary = %s, %v", exact, err)
	}
	overflow, err := buildVisibleModelListWithContext(
		snapshot, nil, catalogSnapshot, group2Key, protocol.OpenAICompletions, int64(len(body)-1),
	)
	if !errors.Is(err, errModelListTooLarge) || overflow != nil {
		t.Fatalf("overflow boundary = %s, %v; want errModelListTooLarge", overflow, err)
	}
}
