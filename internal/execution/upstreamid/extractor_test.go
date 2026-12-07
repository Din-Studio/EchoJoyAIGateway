package upstreamid

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"gpt-load/internal/channel/spec"
)

func TestResolvePrecedence(t *testing.T) {
	t.Parallel()

	rule := spec.UpstreamRequestID{
		PrimaryHeaders: []string{"X-Generation-Id"},
		BodyPaths: []string{
			"provider_metadata.gateway.generationId",
			"providerMetadata.gateway.generationId",
			"generationId",
		},
		FallbackHeaders: []string{"X-Vercel-Id"},
	}

	t.Run("primary_header_wins_over_standard_body_and_fallback", func(t *testing.T) {
		session := NewSession(rule)
		session.ObserveHeaders(http.Header{
			"X-Generation-Id": {"gen_primary"},
			"X-Request-Id":    {"req_std"},
			"X-Vercel-Id":     {"sin1::fallback"},
		})
		session.ObserveJSONBody([]byte(`{"generationId":"gen_body"}`))
		if got := session.ID(); got != "gen_primary" {
			t.Fatalf("ID() = %q, want gen_primary", got)
		}
	})

	t.Run("standard_header_wins_over_body_and_fallback", func(t *testing.T) {
		session := NewSession(rule)
		session.ObserveHeaders(http.Header{
			"Openai-Request-Id": {"req_oai"},
			"X-Vercel-Id":       {"sin1::fallback"},
		})
		session.ObserveJSONBody([]byte(`{"generationId":"gen_body"}`))
		if got := session.ID(); got != "req_oai" {
			t.Fatalf("ID() = %q, want req_oai", got)
		}
	})

	t.Run("body_path_wins_over_fallback_header", func(t *testing.T) {
		session := NewSession(rule)
		session.ObserveHeaders(http.Header{"X-Vercel-Id": {"sin1::fallback"}})
		session.ObserveJSONBody([]byte(`{"generationId":"gen_top","provider_metadata":{"gateway":{"generationId":"gen_nested"}}}`))
		if got := session.ID(); got != "gen_nested" {
			t.Fatalf("ID() = %q, want gen_nested", got)
		}
	})

	t.Run("fallback_header_used_when_no_primary_standard_or_body", func(t *testing.T) {
		session := NewSession(rule)
		session.ObserveHeaders(http.Header{"X-Vercel-Id": {"sin1::fallback"}})
		session.ObserveJSONBody([]byte(`{"error":{"message":"bad request"}}`))
		if got := session.ID(); got != "sin1::fallback" {
			t.Fatalf("ID() = %q, want sin1::fallback", got)
		}
	})

	t.Run("standard_header_priority_order", func(t *testing.T) {
		headers := http.Header{
			"X-Goog-Request-Id":    {"goog"},
			"X-Amzn-Requestid":     {"amzn"},
			"X-Ms-Request-Id":      {"ms"},
			"Anthropic-Request-Id": {"ant"},
			"X-Oai-Request-Id":     {"xoai"},
			"Openai-Request-Id":    {"oai"},
			"Request-Id":           {"rid"},
			"X-Request-Id":         {"xrid"},
		}
		if got := ResolveStandardHeaders(headers); got != "xrid" {
			t.Fatalf("got %q, want xrid", got)
		}
		headers.Del("X-Request-Id")
		if got := ResolveStandardHeaders(headers); got != "rid" {
			t.Fatalf("got %q, want rid", got)
		}
		headers.Del("Request-Id")
		if got := ResolveStandardHeaders(headers); got != "oai" {
			t.Fatalf("got %q, want oai", got)
		}
	})
}

func TestSanitizeCandidateRejectsWithoutTruncationAndFallsBack(t *testing.T) {
	t.Parallel()

	rule := spec.UpstreamRequestID{
		PrimaryHeaders:  []string{"X-Generation-Id"},
		BodyPaths:       []string{"providerMetadata.gateway.generationId", "generationId"},
		FallbackHeaders: []string{"X-Vercel-Id"},
	}

	overlong := "gen_" + strings.Repeat("a", 252) // 256 bytes > 255
	exact := "gen_" + strings.Repeat("b", 251)    // 255 bytes

	t.Run("overlong_primary_falls_back_to_valid_standard_or_body", func(t *testing.T) {
		session := NewSession(rule, "sk-secret-token")
		session.ObserveHeaders(http.Header{
			"X-Generation-Id": {overlong},
			"X-Request-Id":    {"req_with_sk-secret-token_inside", "req\nctrl", string([]byte{0xff, 0xfe}), exact},
			"X-Vercel-Id":     {"sin1::fallback"},
		})
		if got := session.ID(); got != exact {
			t.Fatalf("ID() = %q (len=%d), want exact 255-byte ID", got, len(got))
		}
	})

	t.Run("secret_or_control_in_body_falls_back_to_next_path_or_fallback_header", func(t *testing.T) {
		session := NewSession(rule, "sk-secret-123")
		session.ObserveHeaders(http.Header{"X-Vercel-Id": {"sin1::safe-fallback"}})
		session.ObserveJSONBody([]byte(`{"providerMetadata":{"gateway":{"generationId":"gen_sk-secret-123"}},"generationId":"gen_bad\nline"}`))
		if got := session.ID(); got != "sin1::safe-fallback" {
			t.Fatalf("ID() = %q, want sin1::safe-fallback", got)
		}
	})

	t.Run("invalid_fallback_rejected_too", func(t *testing.T) {
		got := ResolveHeaders(rule, http.Header{
			"X-Generation-Id": {"\x00bad"},
			"X-Vercel-Id":     {overlong},
		})
		if got != "" {
			t.Fatalf("ResolveHeaders() = %q, want empty", got)
		}
	})
}

func TestSessionSkipsBodyParsingWhenPrimaryMatchedOrMarkerMissing(t *testing.T) {
	rule := spec.UpstreamRequestID{
		PrimaryHeaders:  []string{"X-Generation-Id"},
		BodyPaths:       []string{"providerMetadata.gateway.generationId"},
		FallbackHeaders: []string{"X-Vercel-Id"},
	}
	largeBody := []byte(`{"object":"list","data":[{"embedding":[0.1,0.2,0.3]}]}`)

	sNoMarker := NewSession(rule)
	sNoMarker.ObserveHeaders(http.Header{"X-Vercel-Id": {"sin1::fb"}})
	allocs := testing.AllocsPerRun(50, func() {
		if id := sNoMarker.ObserveJSONBody(largeBody); id != "sin1::fb" {
			t.Fatalf("ID = %q", id)
		}
	})
	if allocs != 0 {
		t.Fatalf("ObserveJSONBody allocated %v times when marker absent, want 0", allocs)
	}

	sPrimary := NewSession(rule)
	sPrimary.ObserveHeaders(http.Header{"X-Generation-Id": {"gen_header"}})
	bodyWithMarker := []byte(`{"providerMetadata":{"gateway":{"generationId":"gen_body"}}}`)
	allocs = testing.AllocsPerRun(50, func() {
		if id := sPrimary.ObserveJSONBody(bodyWithMarker); id != "gen_header" {
			t.Fatalf("ID = %q", id)
		}
	})
	if allocs != 0 {
		t.Fatalf("ObserveJSONBody allocated %v times when primary already set, want 0", allocs)
	}
}

func TestSessionPartialJSONDecodeHandlesLargeEmbeddingsPayload(t *testing.T) {
	t.Parallel()

	rule := spec.UpstreamRequestID{
		BodyPaths:       []string{"providerMetadata.gateway.generationId"},
		FallbackHeaders: []string{"X-Vercel-Id"},
	}
	vec := make([]float64, 1536)
	for i := range vec {
		vec[i] = float64(i) * 0.001
	}
	payload, err := json.Marshal(map[string]any{
		"object": "list",
		"data":   []map[string]any{{"object": "embedding", "index": 0, "embedding": vec}},
		"providerMetadata": map[string]any{
			"gateway": map[string]any{"generationId": "gen_embed_01"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	session := NewSession(rule)
	session.ObserveHeaders(http.Header{"X-Vercel-Id": {"sin1::fb"}})
	if got := session.ObserveJSONBody(payload); got != "gen_embed_01" {
		t.Fatalf("ObserveJSONBody() = %q, want gen_embed_01", got)
	}
}

func TestSessionObserveSSEAndFinishSSE(t *testing.T) {
	t.Parallel()

	rule := spec.UpstreamRequestID{
		PrimaryHeaders: []string{"X-Goog-Request-Id"},
		BodyPaths:      []string{"responseId"},
	}

	t.Run("normal_sse_and_chunk_split_across_crlf_and_multiline_data", func(t *testing.T) {
		session := NewSession(rule)
		chunks := [][]byte{
			[]byte("data: {\"candidates\":[],\r"),
			[]byte("\ndata: \"responseId\":\"gem_sse_split\"}\r\n\r"),
			[]byte("\ndata: [DONE]\r\n\r\n"),
		}
		for _, c := range chunks {
			session.ObserveSSE(c, 1<<20)
		}
		if got := session.ID(); got != "gem_sse_split" {
			t.Fatalf("ID() = %q, want gem_sse_split", got)
		}
	})

	t.Run("finish_sse_flushes_trailing_event_without_blank_line", func(t *testing.T) {
		session := NewSession(rule)
		session.ObserveSSE([]byte("data: {\"responseId\":\"gem_trailing\"}\n"), 1<<20)
		if got := session.ID(); got != "" {
			t.Fatalf("ID() before FinishSSE = %q, want empty", got)
		}
		if got := session.FinishSSE(); got != "gem_trailing" {
			t.Fatalf("FinishSSE() = %q, want gem_trailing", got)
		}
	})

	t.Run("headers_and_fallback_headers_prevent_sse_body_override", func(t *testing.T) {
		withFallback := spec.UpstreamRequestID{
			PrimaryHeaders:  []string{"X-Request-Id"},
			BodyPaths:       []string{"id"},
			FallbackHeaders: []string{"X-Client-Request-Id"},
		}
		s := NewSession(withFallback)
		s.ObserveHeaders(http.Header{"X-Client-Request-Id": {"client-fb"}})
		if got := s.ObserveSSE([]byte("data: {\"id\":\"chunk-id\"}\n\n"), 1<<20); got != "client-fb" {
			t.Fatalf("ObserveSSE() = %q, want client-fb", got)
		}
	})

	t.Run("secret_and_control_char_rejected_across_events", func(t *testing.T) {
		session := NewSession(rule, "secret-key-val")
		session.ObserveSSE([]byte("data: {\"responseId\":\"bad_secret-key-val\"}\n\n"), 1<<20)
		session.ObserveSSE([]byte("data: {\"responseId\":\"bad\\nctrl\"}\n\n"), 1<<20)
		session.ObserveSSE([]byte("data: {\"responseId\":\"gem_valid_after_bad\"}\n\n"), 1<<20)
		if got := session.ID(); got != "gem_valid_after_bad" {
			t.Fatalf("ID() = %q, want gem_valid_after_bad", got)
		}
	})

	t.Run("event_limit_stops_safely", func(t *testing.T) {
		session := NewSession(rule)
		session.ObserveSSE([]byte("data: {\"text\":\""+strings.Repeat("a", 64)+"\"}\n\n"), 32)
		if got := session.ObserveSSE([]byte("data: {\"responseId\":\"gem_after_limit\"}\n\n"), 32); got != "" {
			t.Fatalf("ObserveSSE() after limit = %q, want empty", got)
		}
		if got := session.FinishSSE(); got != "" {
			t.Fatalf("FinishSSE() after limit = %q, want empty", got)
		}
	})
}

func TestSessionObserveSSEZeroAllocFastPaths(t *testing.T) {
	rule := spec.UpstreamRequestID{
		PrimaryHeaders: []string{"X-Goog-Request-Id"},
		BodyPaths:      []string{"responseId"},
	}
	chunk := []byte("data: {\"responseId\":\"gem_2\"}\n\n")

	sHeader := NewSession(rule)
	sHeader.ObserveHeaders(http.Header{"X-Goog-Request-Id": {"goog_hdr"}})
	allocs := testing.AllocsPerRun(50, func() {
		if got := sHeader.ObserveSSE(chunk, 1<<20); got != "goog_hdr" {
			t.Fatalf("got %q", got)
		}
	})
	if allocs != 0 {
		t.Fatalf("ObserveSSE allocated %v times when header already matched, want 0", allocs)
	}

	sBody := NewSession(rule)
	sBody.ObserveSSE([]byte("data: {\"responseId\":\"gem_1\"}\n\n"), 1<<20)
	allocs = testing.AllocsPerRun(50, func() {
		if got := sBody.ObserveSSE(chunk, 1<<20); got != "gem_1" {
			t.Fatalf("got %q", got)
		}
	})
	if allocs != 0 {
		t.Fatalf("ObserveSSE allocated %v times when bodyID already captured, want 0", allocs)
	}
}

func TestSessionObserveBodyPathAndMap(t *testing.T) {
	t.Parallel()

	rule := spec.UpstreamRequestID{
		PrimaryHeaders:  []string{"X-Goog-Request-Id"},
		BodyPaths:       []string{"nested.reqId", "responseId"},
		FallbackHeaders: []string{"X-Fallback-Id"},
	}

	t.Run("observe_body_path_and_stream_precedence", func(t *testing.T) {
		s := NewSession(rule, "top-secret")
		if got := s.ObserveBodyPath("undeclared", "abc"); got != "" {
			t.Fatalf("undeclared path yielded %q", got)
		}
		if got := s.ObserveBodyPath("responseId", "has-top-secret"); got != "" {
			t.Fatalf("secret leaked: %q", got)
		}
		if got := s.ObserveBodyPath("responseId", "gem_typed_1"); got != "gem_typed_1" {
			t.Fatalf("ObserveBodyPath() = %q, want gem_typed_1", got)
		}

		sStream := NewSession(rule)
		sStream.ObserveHeaders(http.Header{"X-Fallback-Id": {"fb-1"}})
		if got := sStream.ObserveStreamBodyPath("responseId", "gem_ignored"); got != "fb-1" {
			t.Fatalf("ObserveStreamBodyPath() = %q, want fb-1", got)
		}
	})

	t.Run("observe_body_map_nested_and_top_level", func(t *testing.T) {
		s := NewSession(rule)
		if got := s.ObserveBodyMap(map[string]any{"responseId": "gem_map_top"}); got != "gem_map_top" {
			t.Fatalf("ObserveBodyMap(top) = %q, want gem_map_top", got)
		}

		sNested := NewSession(rule)
		if got := sNested.ObserveBodyMap(map[string]any{
			"nested":     map[string]any{"reqId": "gem_nested_1"},
			"responseId": "gem_top_2",
		}); got != "gem_nested_1" {
			t.Fatalf("ObserveBodyMap(nested) = %q, want gem_nested_1", got)
		}

		sStream := NewSession(rule)
		sStream.ObserveHeaders(http.Header{"X-Goog-Request-Id": {"goog_1"}})
		if got := sStream.ObserveStreamBodyMap(map[string]any{"responseId": "gem_ignored"}); got != "goog_1" {
			t.Fatalf("ObserveStreamBodyMap() = %q, want goog_1", got)
		}
	})
}
