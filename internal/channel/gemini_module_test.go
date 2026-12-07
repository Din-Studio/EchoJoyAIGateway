package channel

import (
	"reflect"
	"testing"

	"gpt-load/internal/channel/spec"
)

func TestGeminiUpstreamRequestIDContract(t *testing.T) {
	t.Parallel()

	registry := NewRegistry()
	want := spec.UpstreamRequestID{
		PrimaryHeaders: []string{"X-Goog-Request-Id"},
		BodyPaths:      []string{"responseId"},
	}
	got, ok := registry.UpstreamRequestID(Gemini)
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("Gemini UpstreamRequestID = %#v (ok=%t), want %#v", got, ok, want)
	}
	got.PrimaryHeaders[0] = "mutated"
	got.BodyPaths[0] = "mutated"
	if again, _ := registry.UpstreamRequestID(Gemini); !reflect.DeepEqual(again, want) {
		t.Fatalf("UpstreamRequestID returned shared state: %#v", again)
	}
}
