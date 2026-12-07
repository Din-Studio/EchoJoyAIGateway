package bifrost

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"gpt-load/internal/channel"
	"gpt-load/internal/execution"
	"gpt-load/internal/protocol"
	"gpt-load/internal/provideradapter"
)

func TestVolcengineUpstreamRequestIDExtraction(t *testing.T) {
	t.Parallel()

	t.Run("non_stream_200_prefers_x_request_id", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Request-Id", "0217966235138143df9cb2113c39e36864453bb6f372e35e2ab23")
			w.Header().Set("X-Tt-Logid", "202612071405130102030405")
			w.Header().Set("X-Client-Request-Id", "unknown-20261207140513-client")
			_, _ = io.WriteString(w, `{"id":"body-id-1","object":"chat.completion","created":1,"model":"provider-model","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
		}))
		defer server.Close()

		manager, resolved := newChannelManagerForTest(t, channel.Volcengine, server.URL)
		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "r1", AttemptID: "a1", Sequence: 1,
			ChannelID: string(channel.Volcengine), ClientProtocol: protocol.OpenAICompletions,
			Operation: execution.OperationChatCompletion, ClientModel: "public-model", UpstreamModel: "provider-model",
			Method: http.MethodPost, Path: "/v1/chat/completions",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"provider-model","messages":[{"role":"user","content":"hi"}]}`),
			TargetConfig: resolved.TargetConfig,
			Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
		})
		result := manager.Execute(context.Background(), spec)
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("result = %+v err=%v", result, err)
		}
		if want := "0217966235138143df9cb2113c39e36864453bb6f372e35e2ab23"; result.UpstreamRequestID != want {
			t.Fatalf("UpstreamRequestID = %q, want %q", result.UpstreamRequestID, want)
		}
	})

	t.Run("non_stream_200_uses_x_tt_logid_when_x_request_id_absent", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Tt-Logid", "202612071405130102030405")
			w.Header().Set("X-Client-Request-Id", "unknown-client-fb")
			_, _ = io.WriteString(w, `{"id":"body-id-1","object":"chat.completion","created":1,"model":"provider-model","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
		}))
		defer server.Close()

		manager, resolved := newChannelManagerForTest(t, channel.Volcengine, server.URL)
		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "r2", AttemptID: "a2", Sequence: 1,
			ChannelID: string(channel.Volcengine), ClientProtocol: protocol.OpenAICompletions,
			Operation: execution.OperationChatCompletion, ClientModel: "public-model", UpstreamModel: "provider-model",
			Method: http.MethodPost, Path: "/v1/chat/completions",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"provider-model","messages":[{"role":"user","content":"hi"}]}`),
			TargetConfig: resolved.TargetConfig,
			Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
		})
		result := manager.Execute(context.Background(), spec)
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("result = %+v err=%v", result, err)
		}
		if want := "202612071405130102030405"; result.UpstreamRequestID != want {
			t.Fatalf("UpstreamRequestID = %q, want %q", result.UpstreamRequestID, want)
		}
	})

	t.Run("non_stream_200_uses_body_id_before_client_request_id", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Client-Request-Id", "unknown-client-fb")
			_, _ = io.WriteString(w, `{"id":"02179662351381-body-id","object":"chat.completion","created":1,"model":"provider-model","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
		}))
		defer server.Close()

		manager, resolved := newChannelManagerForTest(t, channel.Volcengine, server.URL)
		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "r3", AttemptID: "a3", Sequence: 1,
			ChannelID: string(channel.Volcengine), ClientProtocol: protocol.OpenAICompletions,
			Operation: execution.OperationChatCompletion, ClientModel: "public-model", UpstreamModel: "provider-model",
			Method: http.MethodPost, Path: "/v1/chat/completions",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"provider-model","messages":[{"role":"user","content":"hi"}]}`),
			TargetConfig: resolved.TargetConfig,
			Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
		})
		result := manager.Execute(context.Background(), spec)
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("result = %+v err=%v", result, err)
		}
		if want := "02179662351381-body-id"; result.UpstreamRequestID != want {
			t.Fatalf("UpstreamRequestID = %q, want %q", result.UpstreamRequestID, want)
		}
	})

	t.Run("stream_200_uses_x_request_id_and_fallback_client_request_id", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name    string
			headers http.Header
			wantID  string
		}{
			{
				name: "x_request_id_wins",
				headers: http.Header{
					"X-Request-Id":        {"02179662351381-stream-primary"},
					"X-Client-Request-Id": {"unknown-stream-client"},
				},
				wantID: "02179662351381-stream-primary",
			},
			{
				name: "client_request_id_fallback",
				headers: http.Header{
					"X-Client-Request-Id": {"unknown-stream-client"},
				},
				wantID: "unknown-stream-client",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "text/event-stream")
					for k, vals := range tc.headers {
						for _, v := range vals {
							w.Header().Add(k, v)
						}
					}
					_, _ = io.WriteString(w, "data: {\"id\":\"chunk-id\",\"object\":\"chat.completion.chunk\",\"model\":\"provider-model\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
				}))
				defer server.Close()

				manager, resolved := newChannelManagerForTest(t, channel.Volcengine, server.URL)
				spec := freezeTestAttempt(execution.AttemptSpec{
					RequestID: "r-st", AttemptID: "a-st", Sequence: 1,
					ChannelID: string(channel.Volcengine), ClientProtocol: protocol.OpenAICompletions,
					Operation: execution.OperationChatCompletion, ClientModel: "public-model", UpstreamModel: "provider-model",
					Method: http.MethodPost, Path: "/v1/chat/completions",
					Header:       http.Header{"Content-Type": {"application/json"}},
					Body:         []byte(`{"model":"provider-model","stream":true,"messages":[{"role":"user","content":"hi"}]}`),
					TargetConfig: resolved.TargetConfig,
					Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
				})
				var ready execution.StreamEvent
				result := manager.ExecuteStream(context.Background(), spec, func(ev execution.StreamEvent) error {
					if ev.Kind == execution.StreamEventReady {
						ready = ev.Clone()
					}
					return nil
				})
				if err := result.Validate(); err != nil || result.Error != nil {
					t.Fatalf("stream result = %+v err=%v", result, err)
				}
				if ready.UpstreamRequestID != tc.wantID || result.UpstreamRequestID != tc.wantID {
					t.Fatalf("ready/result IDs = %q/%q, want %q", ready.UpstreamRequestID, result.UpstreamRequestID, tc.wantID)
				}
			})
		}
	})

	t.Run("list_models_and_probe_extract_id", func(t *testing.T) {
		t.Parallel()

		t.Run("list_models_x_tt_logid", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Tt-Logid", "20261207-list-logid")
				_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"deepseek-v4-1-flash-economy-261017","object":"model"}]}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.Volcengine, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-lm", AttemptID: "a-lm", Sequence: 1,
				ChannelID: string(channel.Volcengine), ClientProtocol: protocol.OpenAICompletions,
				Operation: execution.OperationListModels,
				Method:    http.MethodGet, Path: "/v1/models",
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			result := manager.Execute(context.Background(), spec)
			if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
				t.Fatalf("result = %+v err=%v", result, err)
			}
			if result.UpstreamRequestID != "20261207-list-logid" {
				t.Fatalf("UpstreamRequestID = %q, want 20261207-list-logid", result.UpstreamRequestID)
			}
		})

		t.Run("probe_header_extraction", func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name       string
				headerName string
				headerVal  string
				wantID     string
			}{
				{name: "x_request_id", headerName: "X-Request-Id", headerVal: "021796-probe-hdr", wantID: "021796-probe-hdr"},
				{name: "x_tt_logid", headerName: "X-Tt-Logid", headerVal: "20261207-probe-logid", wantID: "20261207-probe-logid"},
				{name: "x_client_request_id_fallback", headerName: "X-Client-Request-Id", headerVal: "unknown-probe-client", wantID: "unknown-probe-client"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.Header().Set("Content-Type", "application/json")
						w.Header().Set(tc.headerName, tc.headerVal)
						_, _ = io.WriteString(w, `{"id":"021796-probe-body","object":"chat.completion","created":1,"model":"provider-model","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
					}))
					defer server.Close()

					manager, resolved := newChannelManagerForTest(t, channel.Volcengine, server.URL)
					spec := freezeTestAttempt(execution.AttemptSpec{
						RequestID: "r-pr", AttemptID: "a-pr", Sequence: 1,
						ChannelID: string(channel.Volcengine), ClientProtocol: protocol.OpenAICompletions,
						Operation: execution.OperationProbe, ClientModel: "public-model", UpstreamModel: "provider-model",
						Header:       http.Header{"Content-Type": {"application/json"}},
						TargetConfig: resolved.TargetConfig,
						Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
					})
					result := manager.Execute(context.Background(), spec)
					if err := result.Validate(); err != nil || result.Error != nil {
						t.Fatalf("result = %+v err=%v", result, err)
					}
					if result.UpstreamRequestID != tc.wantID {
						t.Fatalf("UpstreamRequestID = %q, want %q", result.UpstreamRequestID, tc.wantID)
					}
				})
			}
		})
	})

	t.Run("errors_retain_primary_and_fallback_id", func(t *testing.T) {
		t.Parallel()

		t.Run("non_stream_404_x_request_id", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Request-Id", "021796-err-404")
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"error":{"code":"InvalidEndpointOrModel.NotFound","message":"not found","type":"Not Found"}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.Volcengine, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-404", AttemptID: "a-404", Sequence: 1,
				ChannelID: string(channel.Volcengine), ClientProtocol: protocol.OpenAICompletions,
				Operation: execution.OperationChatCompletion, ClientModel: "m", UpstreamModel: "m",
				Method: http.MethodPost, Path: "/v1/chat/completions",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			result := manager.Execute(context.Background(), spec)
			if err := result.Validate(); err != nil {
				t.Fatalf("validate: %v", err)
			}
			if result.UpstreamRequestID != "021796-err-404" || result.Error == nil || result.Error.RequestID != "021796-err-404" {
				t.Fatalf("result = %+v", result)
			}
		})

		t.Run("non_stream_400_client_request_id_fallback", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Client-Request-Id", "unknown-err-400")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"code":"InvalidParameter","message":"bad param","type":"BadRequest"}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.Volcengine, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-400", AttemptID: "a-400", Sequence: 1,
				ChannelID: string(channel.Volcengine), ClientProtocol: protocol.OpenAICompletions,
				Operation: execution.OperationChatCompletion, ClientModel: "m", UpstreamModel: "m",
				Method: http.MethodPost, Path: "/v1/chat/completions",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			result := manager.Execute(context.Background(), spec)
			if err := result.Validate(); err != nil {
				t.Fatalf("validate: %v", err)
			}
			if result.UpstreamRequestID != "unknown-err-400" || result.Error == nil || result.Error.RequestID != "unknown-err-400" {
				t.Fatalf("result = %+v", result)
			}
		})

		t.Run("stream_429_x_tt_logid", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Tt-Logid", "20261207-stream-429")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = io.WriteString(w, `{"error":{"message":"rate limit"}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.Volcengine, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-s429", AttemptID: "a-s429", Sequence: 1,
				ChannelID: string(channel.Volcengine), ClientProtocol: protocol.OpenAICompletions,
				Operation: execution.OperationChatCompletion, ClientModel: "m", UpstreamModel: "m",
				Method: http.MethodPost, Path: "/v1/chat/completions",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"m","stream":true,"messages":[{"role":"user","content":"hi"}]}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			result := manager.ExecuteStream(context.Background(), spec, func(execution.StreamEvent) error { return nil })
			if err := result.Validate(); err != nil {
				t.Fatalf("validate: %v", err)
			}
			if result.UpstreamRequestID != "20261207-stream-429" || result.Error == nil || result.Error.RequestID != "20261207-stream-429" {
				t.Fatalf("result = %+v", result)
			}
		})
	})

	t.Run("converted_routes_extract_volcengine_headers", func(t *testing.T) {
		t.Parallel()

		t.Run("responses_non_stream_x_tt_logid", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Tt-Logid", "20261207-resp-conv")
				_, _ = io.WriteString(w, `{"id":"chat-1","object":"chat.completion","created":1,"model":"provider-model","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.Volcengine, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-rc", AttemptID: "a-rc", Sequence: 1,
				ChannelID: string(channel.Volcengine), ClientProtocol: protocol.OpenAIResponses,
				Operation: execution.OperationResponsesCreate, ClientModel: "public-model", UpstreamModel: "provider-model",
				Method: http.MethodPost, Path: "/v1/responses",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"public-model","input":"hi","store":false}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			result := manager.Execute(context.Background(), spec)
			if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
				t.Fatalf("result = %+v err=%v", result, err)
			}
			if result.UpstreamRequestID != "20261207-resp-conv" {
				t.Fatalf("UpstreamRequestID = %q, want 20261207-resp-conv", result.UpstreamRequestID)
			}
		})

		t.Run("responses_stream_x_request_id", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("X-Request-Id", "021796-resp-stream")
				_, _ = io.WriteString(w, "data: {\"id\":\"chat-1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"provider-model\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"ok\"}}]}\n\ndata: {\"id\":\"chat-1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"provider-model\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"total_tokens\":2}}\n\ndata: [DONE]\n\n")
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.Volcengine, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-rcs", AttemptID: "a-rcs", Sequence: 1,
				ChannelID: string(channel.Volcengine), ClientProtocol: protocol.OpenAIResponses,
				Operation: execution.OperationResponsesCreate, ClientModel: "public-model", UpstreamModel: "provider-model",
				Method: http.MethodPost, Path: "/v1/responses",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"public-model","input":"hi","store":false,"stream":true}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			var ready execution.StreamEvent
			result := manager.ExecuteStream(context.Background(), spec, func(ev execution.StreamEvent) error {
				if ev.Kind == execution.StreamEventReady {
					ready = ev.Clone()
				}
				return nil
			})
			if err := result.Validate(); err != nil || result.Error != nil {
				t.Fatalf("stream result = %+v err=%v", result, err)
			}
			if ready.UpstreamRequestID != "021796-resp-stream" || result.UpstreamRequestID != "021796-resp-stream" {
				t.Fatalf("ready/result IDs = %q/%q, want 021796-resp-stream", ready.UpstreamRequestID, result.UpstreamRequestID)
			}
		})

		t.Run("anthropic_non_stream_client_request_id_fallback", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Client-Request-Id", "unknown-ant-conv")
				_, _ = io.WriteString(w, `{"id":"chat-1","object":"chat.completion","created":1,"model":"provider-model","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.Volcengine, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-ac", AttemptID: "a-ac", Sequence: 1,
				ChannelID: string(channel.Volcengine), ClientProtocol: protocol.Anthropic,
				Operation: execution.OperationChatCompletion, ClientModel: "public-model", UpstreamModel: "provider-model",
				Method: http.MethodPost, Path: "/v1/messages",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"public-model","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			result := manager.Execute(context.Background(), spec)
			if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
				t.Fatalf("result = %+v err=%v", result, err)
			}
			if result.UpstreamRequestID != "unknown-ant-conv" {
				t.Fatalf("UpstreamRequestID = %q, want unknown-ant-conv", result.UpstreamRequestID)
			}
		})
	})
}

func TestVolcengineLiveUpstreamRequestID(t *testing.T) {
	apiKey := strings.TrimSpace(os.Getenv("VOLCENGINE_LIVE_API_KEY"))
	if apiKey == "" {
		t.Skip("VOLCENGINE_LIVE_API_KEY not set")
	}
	model := strings.TrimSpace(os.Getenv("VOLCENGINE_LIVE_MODEL"))
	if model == "" {
		model = "deepseek-v4-1-flash-economy-261017"
	}

	registry := channel.NewRegistry()
	resolved, err := registry.Resolve(channel.Volcengine, nil)
	if err != nil {
		t.Fatalf("Resolve(Volcengine) error = %v", err)
	}
	manager, err := newRuntimeManager(runtimeOptions{}, registry)
	if err != nil {
		t.Fatalf("newRuntimeManager() error = %v", err)
	}
	if err := manager.Start(t.Context()); err != nil {
		t.Fatalf("manager.Start() error = %v", err)
	}
	defer manager.Shutdown()
	if err := manager.Reconcile([]provideradapter.RuntimeTarget{{Target: resolved}}); err != nil {
		t.Fatalf("manager.Reconcile() error = %v", err)
	}

	credJSON, err := json.Marshal(map[string]string{"api_key": apiKey})
	if err != nil {
		t.Fatal(err)
	}
	cred := execution.NewCredentialSnapshot(1, 1, 1, credJSON)
	timeouts := execution.AttemptTimeouts{
		Request:    45 * time.Second,
		StreamIdle: 30 * time.Second,
	}

	t.Run("chat_completions_non_stream", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-chat-1", AttemptID: "live-chat-a1", Sequence: 1,
			ChannelID: string(channel.Volcengine), ClientProtocol: protocol.OpenAICompletions,
			Operation: execution.OperationChatCompletion, ClientModel: model, UpstreamModel: model,
			Method: http.MethodPost, Path: "/v1/chat/completions",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"` + model + `","messages":[{"role":"user","content":"Say hi in one word."}],"max_tokens":16}`),
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		result := manager.Execute(ctx, spec)
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("result = %+v err=%v", result, err)
		}
		headerID := result.Header.Get("X-Request-Id")
		var payload struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(result.Body, &payload); err != nil {
			t.Fatalf("unmarshal response body: %v; body=%s", err, result.Body)
		}
		if result.UpstreamRequestID == "" || result.UpstreamRequestID != headerID || result.UpstreamRequestID != payload.ID {
			t.Fatalf("UpstreamRequestID = %q, X-Request-Id = %q, body.id = %q", result.UpstreamRequestID, headerID, payload.ID)
		}
		t.Logf("chat_completions_non_stream UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("chat_completions_stream", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-stream-1", AttemptID: "live-stream-a1", Sequence: 1,
			ChannelID: string(channel.Volcengine), ClientProtocol: protocol.OpenAICompletions,
			Operation: execution.OperationChatCompletion, ClientModel: model, UpstreamModel: model,
			Method: http.MethodPost, Path: "/v1/chat/completions",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"` + model + `","messages":[{"role":"user","content":"Say hi in one word."}],"max_tokens":16,"stream":true}`),
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		var ready execution.StreamEvent
		result := manager.ExecuteStream(ctx, spec, func(ev execution.StreamEvent) error {
			if ev.Kind == execution.StreamEventReady {
				ready = ev.Clone()
			}
			return nil
		})
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("stream result = %+v err=%v", result, err)
		}
		headerID := ready.Header.Get("X-Request-Id")
		if ready.UpstreamRequestID == "" || result.UpstreamRequestID != ready.UpstreamRequestID || result.UpstreamRequestID != headerID {
			t.Fatalf("ready=%q result=%q X-Request-Id=%q", ready.UpstreamRequestID, result.UpstreamRequestID, headerID)
		}
		t.Logf("chat_completions_stream UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("list_models", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-models-1", AttemptID: "live-models-a1", Sequence: 1,
			ChannelID: string(channel.Volcengine), ClientProtocol: protocol.OpenAICompletions,
			Operation: execution.OperationListModels,
			Method:    http.MethodGet, Path: "/v1/models",
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		result := manager.Execute(ctx, spec)
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("list_models result = %+v err=%v", result, err)
		}
		headerID := result.Header.Get("X-Request-Id")
		if result.UpstreamRequestID == "" || result.UpstreamRequestID != headerID {
			t.Fatalf("UpstreamRequestID = %q, X-Request-Id = %q", result.UpstreamRequestID, headerID)
		}
		t.Logf("list_models UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("chat_completions_error_400", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-err-1", AttemptID: "live-err-a1", Sequence: 1,
			ChannelID: string(channel.Volcengine), ClientProtocol: protocol.OpenAICompletions,
			Operation: execution.OperationChatCompletion, ClientModel: model, UpstreamModel: model,
			Method: http.MethodPost, Path: "/v1/chat/completions",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"` + model + `","messages":[{"role":"user","content":"hi"}],"max_tokens":-1}`),
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		result := manager.Execute(ctx, spec)
		if err := result.Validate(); err != nil {
			t.Fatalf("validate: %v", err)
		}
		if result.StatusCode != http.StatusBadRequest || result.UpstreamRequestID == "" || result.Error == nil || result.Error.RequestID != result.UpstreamRequestID {
			t.Fatalf("error result = %+v", result)
		}
		t.Logf("chat_completions_error_400 UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("converted_openai_responses_non_stream", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-resp-1", AttemptID: "live-resp-a1", Sequence: 1,
			ChannelID: string(channel.Volcengine), ClientProtocol: protocol.OpenAIResponses,
			Operation: execution.OperationResponsesCreate, ClientModel: model, UpstreamModel: model,
			Method: http.MethodPost, Path: "/v1/responses",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"` + model + `","input":"Say OK","max_output_tokens":16,"store":false}`),
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		result := manager.Execute(ctx, spec)
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("responses result = %+v err=%v body=%s", result, err, result.Body)
		}
		if result.UpstreamRequestID == "" {
			t.Fatalf("responses UpstreamRequestID is empty: %+v", result)
		}
		t.Logf("converted_openai_responses_non_stream UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("converted_openai_responses_stream", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-resp-st-1", AttemptID: "live-resp-st-a1", Sequence: 1,
			ChannelID: string(channel.Volcengine), ClientProtocol: protocol.OpenAIResponses,
			Operation: execution.OperationResponsesCreate, ClientModel: model, UpstreamModel: model,
			Method: http.MethodPost, Path: "/v1/responses",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"` + model + `","input":"Say OK","max_output_tokens":16,"store":false,"stream":true}`),
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		var ready execution.StreamEvent
		result := manager.ExecuteStream(ctx, spec, func(ev execution.StreamEvent) error {
			if ev.Kind == execution.StreamEventReady {
				ready = ev.Clone()
			}
			return nil
		})
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("responses stream result = %+v err=%v", result, err)
		}
		if ready.UpstreamRequestID == "" || result.UpstreamRequestID != ready.UpstreamRequestID {
			t.Fatalf("responses stream ready=%q result=%q", ready.UpstreamRequestID, result.UpstreamRequestID)
		}
		t.Logf("converted_openai_responses_stream UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("converted_anthropic_non_stream", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-ant-1", AttemptID: "live-ant-a1", Sequence: 1,
			ChannelID: string(channel.Volcengine), ClientProtocol: protocol.Anthropic,
			Operation: execution.OperationChatCompletion, ClientModel: model, UpstreamModel: model,
			Method: http.MethodPost, Path: "/v1/messages",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"` + model + `","max_tokens":16,"messages":[{"role":"user","content":"Say OK"}]}`),
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		result := manager.Execute(ctx, spec)
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("anthropic result = %+v err=%v body=%s", result, err, result.Body)
		}
		if result.UpstreamRequestID == "" {
			t.Fatalf("anthropic UpstreamRequestID is empty: %+v", result)
		}
		t.Logf("converted_anthropic_non_stream UpstreamRequestID=%q", result.UpstreamRequestID)
	})
}
