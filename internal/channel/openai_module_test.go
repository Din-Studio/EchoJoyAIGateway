package channel

import (
	"reflect"
	"testing"

	"gpt-load/internal/channel/spec"
)

func TestOpenAIChannelUpstreamRequestIDContract(t *testing.T) {
	t.Parallel()

	registry := NewRegistry()

	scrub, ok := registry.ResponseScrub(OpenAI)
	if !ok || !scrub.Empty() {
		t.Fatalf("OpenAI response scrub = %#v (ok=%t), want empty", scrub, ok)
	}

	wantUpstreamID := spec.UpstreamRequestID{
		PrimaryHeaders:  []string{"X-Request-Id", "Openai-Request-Id", "X-Oai-Request-Id"},
		BodyPaths:       []string{"id"},
		FallbackHeaders: []string{"Cf-Ray", "X-Client-Request-Id"},
	}
	upstreamID, ok := registry.UpstreamRequestID(OpenAI)
	if !ok || !reflect.DeepEqual(upstreamID, wantUpstreamID) {
		t.Fatalf("OpenAI upstream request ID = %#v, want %#v", upstreamID, wantUpstreamID)
	}

	upstreamID.PrimaryHeaders[0] = "mutated"
	upstreamID.BodyPaths[0] = "mutated"
	upstreamID.FallbackHeaders[0] = "mutated"
	if again, _ := registry.UpstreamRequestID(OpenAI); !reflect.DeepEqual(again, wantUpstreamID) {
		t.Fatalf("UpstreamRequestID returned shared state: %#v", again)
	}
}
