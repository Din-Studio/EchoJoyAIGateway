package channel

import (
	"encoding/json"
	"reflect"
	"testing"

	"gpt-load/internal/channel/spec"
	"gpt-load/internal/execution"
	"gpt-load/internal/protocol"
)

func TestVolcengineChannelContract(t *testing.T) {
	t.Parallel()

	registry := NewRegistry()
	descriptor, ok := registry.Get(Volcengine)
	if !ok {
		t.Fatal("Volcengine channel is not registered")
	}
	if descriptor.Name != "Volcengine Ark" || descriptor.Mark != "VE" || descriptor.Icon != "volcengine" {
		t.Fatalf("Volcengine identity = %#v", descriptor)
	}
	if descriptor.Connection.Type != "api_key" || descriptor.Connection.CredentialInput != "entries" {
		t.Fatalf("Volcengine connection = %#v", descriptor.Connection)
	}
	if len(descriptor.ParamFields) != 1 {
		t.Fatalf("Volcengine params = %#v", descriptor.ParamFields)
	}
	if field := descriptor.ParamFields[0]; field.Key != "base_url" || field.InputKind != InputURL || field.Required || field.Sensitive {
		t.Fatalf("Volcengine base_url field = %#v", field)
	}
	if len(descriptor.CredentialFields) != 1 {
		t.Fatalf("Volcengine credentials = %#v", descriptor.CredentialFields)
	}
	if field := descriptor.CredentialFields[0]; field.Key != "api_key" || field.InputKind != InputSecret || !field.Required || !field.Sensitive {
		t.Fatalf("Volcengine api_key field = %#v", field)
	}
	for _, term := range []string{"doubao", "ark"} {
		if got := descriptorIDs(registry.Search(term)); !reflect.DeepEqual(got, []ID{Volcengine}) {
			t.Fatalf("Search(%q) IDs = %v", term, got)
		}
	}

	target, err := registry.Resolve(Volcengine, nil)
	if err != nil {
		t.Fatalf("Resolve(Volcengine) error = %v", err)
	}
	if target.ProviderKind != ProviderOpenAICompatible || target.CatalogProviderID != "volcengine" {
		t.Fatalf("Volcengine target = %#v", target)
	}
	if got := string(target.TargetConfig); got != `{"base_url":"https://ark.cn-beijing.volces.com/api/v3"}` {
		t.Fatalf("Volcengine default target config = %s", got)
	}
	if target.SupportsResponsesLifecycle() {
		t.Fatal("Volcengine must not advertise a complete Responses lifecycle")
	}
	overridden, err := registry.Resolve(Volcengine, json.RawMessage(`{"base_url":"https://proxy.example/ark/"}`))
	if err != nil {
		t.Fatalf("Resolve(Volcengine override) error = %v", err)
	}
	if got := string(overridden.TargetConfig); got != `{"base_url":"https://proxy.example/ark"}` {
		t.Fatalf("Volcengine overridden target config = %s", got)
	}

	wantRoutes := map[protocol.Protocol]map[execution.Operation]RouteMode{
		protocol.OpenAICompletions: {
			execution.OperationChatCompletion: RouteNative,
			execution.OperationListModels:     RouteNative,
			execution.OperationProbe:          RouteNative,
		},
		protocol.OpenAIResponses: {
			execution.OperationResponsesCreate: RouteConverted,
			execution.OperationProbe:           RouteConverted,
		},
		protocol.Anthropic: {
			execution.OperationChatCompletion: RouteConverted,
			execution.OperationListModels:     RouteConverted,
			execution.OperationProbe:          RouteConverted,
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
		t.Fatalf("Volcengine routes = %#v, want %#v", gotRoutes, wantRoutes)
	}

	scrub, ok := registry.ResponseScrub(Volcengine)
	if !ok || !scrub.Empty() {
		t.Fatalf("Volcengine response scrub = %#v (ok=%t), want empty", scrub, ok)
	}

	wantUpstreamID := spec.UpstreamRequestID{
		PrimaryHeaders:  []string{"X-Request-Id", "X-Tt-Logid"},
		BodyPaths:       []string{"id"},
		FallbackHeaders: []string{"X-Client-Request-Id"},
	}
	upstreamID, ok := registry.UpstreamRequestID(Volcengine)
	if !ok || !reflect.DeepEqual(upstreamID, wantUpstreamID) {
		t.Fatalf("Volcengine upstream request ID = %#v, want %#v", upstreamID, wantUpstreamID)
	}
	upstreamID.PrimaryHeaders[0] = "mutated"
	upstreamID.BodyPaths[0] = "mutated"
	upstreamID.FallbackHeaders[0] = "mutated"
	if again, _ := registry.UpstreamRequestID(Volcengine); !reflect.DeepEqual(again, wantUpstreamID) {
		t.Fatalf("UpstreamRequestID returned shared state: %#v", again)
	}
}
