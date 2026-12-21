package channel

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gpt-load/internal/channel/spec"
	"gpt-load/internal/execution"
	"gpt-load/internal/protocol"
)

func TestKimiCodePresetMatchesContractAndMoonshotRoutes(t *testing.T) {
	t.Parallel()

	registry := NewRegistry()
	descriptor, ok := registry.Get(KimiCode)
	if !ok {
		t.Fatal("Get(kimi_code) missing")
	}
	if descriptor.Name != "Kimi Code" || descriptor.Mark != "KC" || descriptor.Icon != "moonshot" {
		t.Fatalf("unexpected KimiCode metadata: %+v", descriptor)
	}
	if descriptor.Partner != nil {
		t.Fatalf("KimiCode must not declare partner metadata: %#v", descriptor.Partner)
	}
	if !descriptor.Capabilities.QuotaObservation {
		t.Fatalf("KimiCode descriptor.Capabilities.QuotaObservation = false, want true")
	}
	if bindings, ok := registry.CapabilityBindings(KimiCode); !ok || bindings.QuotaObservation != "kimi_code_quota" {
		t.Fatalf("CapabilityBindings(kimi_code) = %+v, %t; want kimi_code_quota", bindings, ok)
	}
	if descriptor.Connection.Type != string(spec.ConnectionAPIKey) ||
		descriptor.Connection.CredentialInput != "entries" ||
		len(descriptor.Connection.AuthorizationMethods) != 0 {
		t.Fatalf("unexpected KimiCode connection: %+v", descriptor.Connection)
	}
	if len(descriptor.CredentialFields) != 1 ||
		descriptor.CredentialFields[0].Key != "api_key" ||
		!descriptor.CredentialFields[0].Required ||
		!descriptor.CredentialFields[0].Sensitive {
		t.Fatalf("unexpected KimiCode credential schema: %#v", descriptor.CredentialFields)
	}
	if fixedURL, ok := registry.FixedBaseURL(KimiCode); !ok || fixedURL != "https://api.kimi.com/coding/v1" {
		t.Fatalf("FixedBaseURL(kimi_code) = %q, %t; want https://api.kimi.com/coding/v1, true", fixedURL, ok)
	}
	if catalogID, ok := registry.CatalogProviderID(KimiCode); !ok || catalogID != "kimi-code-plan-cn" {
		t.Fatalf("CatalogProviderID(kimi_code) = %q, %t; want kimi-code-plan-cn, true", catalogID, ok)
	}
	if got := descriptorIDs(registry.Search("subscription")); slices.Contains(got, KimiCode) {
		t.Fatalf("Search(subscription) unexpectedly included KimiCode: %v", got)
	}
	if got := descriptorIDs(registry.Search("kimi code")); !reflect.DeepEqual(got, []ID{KimiCode}) {
		t.Fatalf("Search(kimi code) = %v, want [%s]", got, KimiCode)
	}

	defaultTarget, err := registry.Resolve(KimiCode, nil)
	if err != nil {
		t.Fatalf("Resolve(kimi_code, nil) error = %v", err)
	}
	if defaultTarget.ProviderKind != ProviderOpenAICompatible ||
		defaultTarget.CatalogProviderID != "kimi-code-plan-cn" ||
		string(defaultTarget.TargetConfig) != `{"base_url":"https://api.kimi.com/coding/v1"}` {
		t.Fatalf("unexpected default KimiCode target: %+v", defaultTarget)
	}
	if _, err := registry.ResolveExecutionTarget(KimiCode, defaultTarget.TargetConfig); err != nil {
		t.Fatalf("ResolveExecutionTarget(default) error = %v", err)
	}

	const customBaseURL = "https://relay.example/coding/v1"
	overrideTarget, err := registry.Resolve(KimiCode, json.RawMessage(`{"base_url":"`+customBaseURL+`/"}`))
	if err != nil {
		t.Fatalf("Resolve(kimi_code, override) error = %v", err)
	}
	if string(overrideTarget.TargetConfig) != `{"base_url":"`+customBaseURL+`"}` {
		t.Fatalf("override TargetConfig = %s, want %s", overrideTarget.TargetConfig, customBaseURL)
	}
	if _, err := registry.ResolveExecutionTarget(KimiCode, overrideTarget.TargetConfig); err != nil {
		t.Fatalf("ResolveExecutionTarget(override) error = %v", err)
	}

	moonshotDescriptor, ok := registry.Get(MoonshotAI)
	if !ok {
		t.Fatal("Get(moonshotai) missing")
	}
	if !reflect.DeepEqual(descriptor.Routes, moonshotDescriptor.Routes) {
		t.Fatalf("KimiCode routes = %#v, want MoonshotAI routes %#v", descriptor.Routes, moonshotDescriptor.Routes)
	}
	if !reflect.DeepEqual(descriptor.ClientProtocols, moonshotDescriptor.ClientProtocols) {
		t.Fatalf("KimiCode protocols = %v, want %v", descriptor.ClientProtocols, moonshotDescriptor.ClientProtocols)
	}
	if len(descriptor.Routes) != 11 {
		t.Fatalf("len(KimiCode.Routes) = %d, want 11", len(descriptor.Routes))
	}
	if handling := defaultTarget.ResponsesStoreHandling(protocol.OpenAIResponses, execution.OperationResponsesCreate); handling != ResponsesStoreHandlingStateless {
		t.Fatalf("ResponsesStoreHandling = %q, want %q", handling, ResponsesStoreHandlingStateless)
	}
}

func TestRegistryRateLimitPolicyAndCompilerValidation(t *testing.T) {
	t.Parallel()

	registry := NewRegistry()
	kimiPolicy, ok := registry.RateLimitPolicy(KimiCode)
	if !ok || kimiPolicy.HTTP429CredentialCooldown != 5*time.Hour || !kimiPolicy.CalibrateCooldownWithObservation {
		t.Fatalf("RateLimitPolicy(kimi_code) = %+v, %t; want 5h with calibration, true", kimiPolicy, ok)
	}
	moonshotPolicy, ok := registry.RateLimitPolicy(MoonshotAI)
	if !ok || moonshotPolicy != (spec.RateLimitPolicy{}) {
		t.Fatalf("RateLimitPolicy(moonshotai) = %+v, %t; want zero, true", moonshotPolicy, ok)
	}
	if _, ok := registry.RateLimitPolicy(ID("unknown")); ok {
		t.Fatal("RateLimitPolicy(unknown) unexpectedly succeeded")
	}

	// Ensure public descriptor JSON does not expose internal rate-limit policy fields.
	descriptor, _ := registry.Get(KimiCode)
	encoded, err := json.Marshal(descriptor)
	if err != nil {
		t.Fatalf("json.Marshal(descriptor) error = %v", err)
	}
	lowered := strings.ToLower(string(encoded))
	for _, forbidden := range []string{"rate_limit_policy", "http429", "cooldown"} {
		if strings.Contains(lowered, forbidden) {
			t.Fatalf("public descriptor leaked %q: %s", forbidden, encoded)
		}
	}

	for _, valid := range []time.Duration{0, 5 * time.Hour, maxHTTP429CredentialCooldown} {
		got, err := compileRateLimitPolicy("test", spec.RateLimitPolicy{HTTP429CredentialCooldown: valid}, spec.CapabilityBindings{})
		if err != nil || got.HTTP429CredentialCooldown != valid {
			t.Fatalf("compileRateLimitPolicy(%s) = %+v, %v", valid, got, err)
		}
	}
	for _, invalid := range []time.Duration{-time.Second, maxHTTP429CredentialCooldown + time.Second} {
		if _, err := compileRateLimitPolicy("test", spec.RateLimitPolicy{HTTP429CredentialCooldown: invalid}, spec.CapabilityBindings{}); err == nil {
			t.Fatalf("compileRateLimitPolicy(%s) unexpectedly succeeded", invalid)
		}
	}
	if _, err := compileRateLimitPolicy("test", spec.RateLimitPolicy{
		HTTP429CredentialCooldown:        5 * time.Hour,
		CalibrateCooldownWithObservation: true,
	}, spec.CapabilityBindings{QuotaObservation: "test_quota"}); err != nil {
		t.Fatalf("compileRateLimitPolicy(calibration with observation) error = %v", err)
	}
	if _, err := compileRateLimitPolicy("test", spec.RateLimitPolicy{
		HTTP429CredentialCooldown:        5 * time.Hour,
		CalibrateCooldownWithObservation: true,
	}, spec.CapabilityBindings{}); err == nil {
		t.Fatal("compileRateLimitPolicy(calibration without observation) unexpectedly succeeded")
	}
	if _, err := compileRateLimitPolicy("test", spec.RateLimitPolicy{
		CalibrateCooldownWithObservation: true,
	}, spec.CapabilityBindings{QuotaObservation: "test_quota"}); err == nil {
		t.Fatal("compileRateLimitPolicy(calibration without cooldown) unexpectedly succeeded")
	}
}
