package channel

import (
	"encoding/json"
	"reflect"
	"testing"

	"gpt-load/internal/channel/spec"
	"gpt-load/internal/execution"
	"gpt-load/internal/protocol"
)

func TestDeepSeekChannelContract(t *testing.T) {
	t.Parallel()

	registry := NewRegistry()
	descriptor, ok := registry.Get(DeepSeek)
	if !ok {
		t.Fatal("DeepSeek channel is not registered")
	}
	if descriptor.Name != "DeepSeek" || descriptor.Mark != "DS" || descriptor.Icon != "deepseek" {
		t.Fatalf("DeepSeek identity = %#v", descriptor)
	}
	if descriptor.Connection.Type != "api_key" || descriptor.Connection.CredentialInput != "entries" {
		t.Fatalf("DeepSeek connection = %#v", descriptor.Connection)
	}
	if len(descriptor.ParamFields) != 1 {
		t.Fatalf("DeepSeek params = %#v", descriptor.ParamFields)
	}
	if field := descriptor.ParamFields[0]; field.Key != "base_url" || field.InputKind != InputURL || field.Required || field.Sensitive {
		t.Fatalf("DeepSeek base_url field = %#v", field)
	}
	if len(descriptor.CredentialFields) != 1 {
		t.Fatalf("DeepSeek credentials = %#v", descriptor.CredentialFields)
	}
	if field := descriptor.CredentialFields[0]; field.Key != "api_key" || field.InputKind != InputSecret || !field.Required || !field.Sensitive {
		t.Fatalf("DeepSeek api_key field = %#v", field)
	}
	for _, term := range []string{"deepseek", "deep seek"} {
		if got := descriptorIDs(registry.Search(term)); !reflect.DeepEqual(got, []ID{DeepSeek}) {
			t.Fatalf("Search(%q) IDs = %v", term, got)
		}
	}

	target, err := registry.Resolve(DeepSeek, nil)
	if err != nil {
		t.Fatalf("Resolve(DeepSeek) error = %v", err)
	}
	if target.ProviderKind != ProviderDeepSeek || target.CatalogProviderID != "deepseek" {
		t.Fatalf("DeepSeek target = %#v", target)
	}
	if got := string(target.TargetConfig); got != `{}` {
		t.Fatalf("DeepSeek default target config = %s, want {}", got)
	}
	if target.SupportsResponsesLifecycle() {
		t.Fatal("DeepSeek must not advertise a complete Responses lifecycle")
	}
	overridden, err := registry.Resolve(DeepSeek, json.RawMessage(`{"base_url":"https://proxy.example/v1/"}`))
	if err != nil {
		t.Fatalf("Resolve(DeepSeek override) error = %v", err)
	}
	if got := string(overridden.TargetConfig); got != `{"base_url":"https://proxy.example/v1"}` {
		t.Fatalf("DeepSeek overridden target config = %s", got)
	}

	wantRoutes := map[protocol.Protocol]map[execution.Operation]RouteMode{
		protocol.OpenAICompletions: {
			execution.OperationChatCompletion: RouteNative,
			execution.OperationListModels:     RouteNative,
			execution.OperationProbe:          RouteNative,
		},
		protocol.OpenAIResponses: {
			execution.OperationResponsesCreate: RouteNative,
			execution.OperationProbe:           RouteNative,
		},
		protocol.Anthropic: {
			execution.OperationChatCompletion: RouteNative,
			execution.OperationListModels:     RouteConverted,
			execution.OperationProbe:          RouteNative,
		},
		protocol.Gemini: {
			execution.OperationChatCompletion: RouteConverted,
			execution.OperationListModels:     RouteConverted,
			execution.OperationProbe:          RouteConverted,
		},
	}
	gotRoutes := make(map[protocol.Protocol]map[execution.Operation]RouteMode)
	for _, route := range descriptor.Routes {
		if gotRoutes[route.ClientProtocol] == nil {
			gotRoutes[route.ClientProtocol] = make(map[execution.Operation]RouteMode)
		}
		gotRoutes[route.ClientProtocol][route.Operation] = route.RouteMode
	}
	if !reflect.DeepEqual(gotRoutes, wantRoutes) {
		t.Fatalf("DeepSeek routes = %#v, want %#v", gotRoutes, wantRoutes)
	}

	scrub, ok := registry.ResponseScrub(DeepSeek)
	if !ok || !scrub.Empty() {
		t.Fatalf("DeepSeek response scrub = %#v (ok=%t), want empty", scrub, ok)
	}

	wantUpstreamID := spec.UpstreamRequestID{
		PrimaryHeaders:  []string{"X-Ds-Trace-Id"},
		BodyPaths:       []string{"id"},
		FallbackHeaders: []string{"Eo-Log-Uuid"},
	}
	upstreamID, ok := registry.UpstreamRequestID(DeepSeek)
	if !ok || !reflect.DeepEqual(upstreamID, wantUpstreamID) {
		t.Fatalf("DeepSeek upstream request ID = %#v, want %#v", upstreamID, wantUpstreamID)
	}
	upstreamID.PrimaryHeaders[0] = "mutated"
	upstreamID.BodyPaths[0] = "mutated"
	upstreamID.FallbackHeaders[0] = "mutated"
	if again, _ := registry.UpstreamRequestID(DeepSeek); !reflect.DeepEqual(again, wantUpstreamID) {
		t.Fatalf("UpstreamRequestID returned shared state: %#v", again)
	}
}
