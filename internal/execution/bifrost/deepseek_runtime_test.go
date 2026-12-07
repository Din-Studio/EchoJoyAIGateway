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

func TestDeepSeekUpstreamRequestIDExtraction(t *testing.T) {
	t.Parallel()

	t.Run("non_stream_200_prefers_x_ds_trace_id", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Ds-Trace-Id", "36d8d5b920ea8526a0023574a239c527")
			w.Header().Set("X-Request-Id", "std-req-id-ignored")
			w.Header().Set("Eo-Log-Uuid", "11929163219867470705")
			_, _ = io.WriteString(w, `{"id":"e8c22e4d-19d9-4f6e-b917-c411f6d14a73","object":"chat.completion","created":1,"model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
		}))
		defer server.Close()

		manager, resolved := newChannelManagerForTest(t, channel.DeepSeek, server.URL)
		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "r1", AttemptID: "a1", Sequence: 1,
			ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAICompletions,
			Operation: execution.OperationChatCompletion, ClientModel: "deepseek-flash", UpstreamModel: "deepseek-flash",
			Method: http.MethodPost, Path: "/v1/chat/completions",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}]}`),
			TargetConfig: resolved.TargetConfig,
			Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
		})
		result := manager.Execute(context.Background(), spec)
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("result = %+v err=%v", result, err)
		}
		if want := "36d8d5b920ea8526a0023574a239c527"; result.UpstreamRequestID != want {
			t.Fatalf("UpstreamRequestID = %q, want %q", result.UpstreamRequestID, want)
		}
	})

	t.Run("non_stream_200_uses_standard_header_when_x_ds_trace_id_absent", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Request-Id", "std-req-id-1")
			w.Header().Set("Eo-Log-Uuid", "11929163219867470705")
			_, _ = io.WriteString(w, `{"id":"body-id-1","object":"chat.completion","created":1,"model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
		}))
		defer server.Close()

		manager, resolved := newChannelManagerForTest(t, channel.DeepSeek, server.URL)
		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "r2", AttemptID: "a2", Sequence: 1,
			ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAICompletions,
			Operation: execution.OperationChatCompletion, ClientModel: "deepseek-flash", UpstreamModel: "deepseek-flash",
			Method: http.MethodPost, Path: "/v1/chat/completions",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}]}`),
			TargetConfig: resolved.TargetConfig,
			Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
		})
		result := manager.Execute(context.Background(), spec)
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("result = %+v err=%v", result, err)
		}
		if want := "std-req-id-1"; result.UpstreamRequestID != want {
			t.Fatalf("UpstreamRequestID = %q, want %q", result.UpstreamRequestID, want)
		}
	})

	t.Run("non_stream_200_uses_body_id_before_eo_log_uuid", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Eo-Log-Uuid", "11929163219867470705")
			_, _ = io.WriteString(w, `{"id":"e8c22e4d-19d9-4f6e-b917-c411f6d14a73","object":"chat.completion","created":1,"model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
		}))
		defer server.Close()

		manager, resolved := newChannelManagerForTest(t, channel.DeepSeek, server.URL)
		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "r3", AttemptID: "a3", Sequence: 1,
			ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAICompletions,
			Operation: execution.OperationChatCompletion, ClientModel: "deepseek-flash", UpstreamModel: "deepseek-flash",
			Method: http.MethodPost, Path: "/v1/chat/completions",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}]}`),
			TargetConfig: resolved.TargetConfig,
			Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
		})
		result := manager.Execute(context.Background(), spec)
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("result = %+v err=%v", result, err)
		}
		if want := "e8c22e4d-19d9-4f6e-b917-c411f6d14a73"; result.UpstreamRequestID != want {
			t.Fatalf("UpstreamRequestID = %q, want %q", result.UpstreamRequestID, want)
		}
	})

	t.Run("non_stream_200_uses_eo_log_uuid_when_no_primary_or_body_id", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Eo-Log-Uuid", "11929163219867470705")
			_, _ = io.WriteString(w, `{"object":"chat.completion","created":1,"model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
		}))
		defer server.Close()

		manager, resolved := newChannelManagerForTest(t, channel.DeepSeek, server.URL)
		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "r4", AttemptID: "a4", Sequence: 1,
			ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAICompletions,
			Operation: execution.OperationChatCompletion, ClientModel: "deepseek-flash", UpstreamModel: "deepseek-flash",
			Method: http.MethodPost, Path: "/v1/chat/completions",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}]}`),
			TargetConfig: resolved.TargetConfig,
			Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
		})
		result := manager.Execute(context.Background(), spec)
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("result = %+v err=%v", result, err)
		}
		if want := "11929163219867470705"; result.UpstreamRequestID != want {
			t.Fatalf("UpstreamRequestID = %q, want %q", result.UpstreamRequestID, want)
		}
	})

	t.Run("stream_200_uses_x_ds_trace_id_and_fallback_eo_log_uuid", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name    string
			headers http.Header
			wantID  string
		}{
			{
				name: "x_ds_trace_id_wins",
				headers: http.Header{
					"X-Ds-Trace-Id": {"f05e6185d8e250cc78eb3492eb8640fa"},
					"Eo-Log-Uuid":   {"1252297646462053331"},
				},
				wantID: "f05e6185d8e250cc78eb3492eb8640fa",
			},
			{
				name: "eo_log_uuid_fallback",
				headers: http.Header{
					"Eo-Log-Uuid": {"1252297646462053331"},
				},
				wantID: "1252297646462053331",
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
					_, _ = io.WriteString(w, "data: {\"id\":\"chunk-id\",\"object\":\"chat.completion.chunk\",\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
				}))
				defer server.Close()

				manager, resolved := newChannelManagerForTest(t, channel.DeepSeek, server.URL)
				spec := freezeTestAttempt(execution.AttemptSpec{
					RequestID: "r-st", AttemptID: "a-st", Sequence: 1,
					ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAICompletions,
					Operation: execution.OperationChatCompletion, ClientModel: "deepseek-flash", UpstreamModel: "deepseek-flash",
					Method: http.MethodPost, Path: "/v1/chat/completions",
					Header:       http.Header{"Content-Type": {"application/json"}},
					Body:         []byte(`{"model":"deepseek-flash","stream":true,"messages":[{"role":"user","content":"hi"}]}`),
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

	t.Run("native_responses_and_anthropic_extract_id", func(t *testing.T) {
		t.Parallel()

		t.Run("responses_non_stream_header_and_body_fallback", func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name   string
				header string
				wantID string
			}{
				{name: "x_ds_trace_id", header: "9086c3c5fac7b280594c1732bb3e81c9", wantID: "9086c3c5fac7b280594c1732bb3e81c9"},
				{name: "body_id_when_header_absent", header: "", wantID: "14df6ca9-1ad7-457c-a3d1-64705f8c2dd6"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.Header().Set("Content-Type", "application/json")
						if tc.header != "" {
							w.Header().Set("X-Ds-Trace-Id", tc.header)
						}
						w.Header().Set("Eo-Log-Uuid", "15713385611242575815")
						_, _ = io.WriteString(w, `{"id":"14df6ca9-1ad7-457c-a3d1-64705f8c2dd6","object":"response","created_at":1,"status":"completed","model":"deepseek-flash","output":[{"type":"message","id":"msg_1","status":"completed","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`)
					}))
					defer server.Close()

					manager, resolved := newChannelManagerForTest(t, channel.DeepSeek, server.URL)
					spec := freezeTestAttempt(execution.AttemptSpec{
						RequestID: "r-resp", AttemptID: "a-resp", Sequence: 1,
						ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAIResponses,
						Operation: execution.OperationResponsesCreate, ClientModel: "deepseek-flash", UpstreamModel: "deepseek-flash",
						Method: http.MethodPost, Path: "/v1/responses",
						Header:       http.Header{"Content-Type": {"application/json"}},
						Body:         []byte(`{"model":"deepseek-flash","input":"hi","store":false}`),
						TargetConfig: resolved.TargetConfig,
						Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
					})
					result := manager.Execute(context.Background(), spec)
					if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
						t.Fatalf("result = %+v err=%v", result, err)
					}
					if result.UpstreamRequestID != tc.wantID {
						t.Fatalf("UpstreamRequestID = %q, want %q", result.UpstreamRequestID, tc.wantID)
					}
				})
			}
		})

		t.Run("responses_stream_x_ds_trace_id", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("X-Ds-Trace-Id", "f50afc4e5eca316e7904349f73d0190c")
				_, _ = io.WriteString(w, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"9ba7fdbd\",\"object\":\"response\",\"status\":\"in_progress\",\"model\":\"deepseek-flash\",\"output\":[]},\"sequence_number\":0}\n\nevent: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"9ba7fdbd\",\"object\":\"response\",\"status\":\"completed\",\"model\":\"deepseek-flash\",\"output\":[],\"usage\":{\"input_tokens\":1,\"output_tokens\":1,\"total_tokens\":2}},\"sequence_number\":1}\n\n")
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.DeepSeek, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-rs", AttemptID: "a-rs", Sequence: 1,
				ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAIResponses,
				Operation: execution.OperationResponsesCreate, ClientModel: "deepseek-flash", UpstreamModel: "deepseek-flash",
				Method: http.MethodPost, Path: "/v1/responses",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"deepseek-flash","input":"hi","store":false,"stream":true}`),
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
			if want := "f50afc4e5eca316e7904349f73d0190c"; ready.UpstreamRequestID != want || result.UpstreamRequestID != want {
				t.Fatalf("ready/result IDs = %q/%q, want %q", ready.UpstreamRequestID, result.UpstreamRequestID, want)
			}
		})

		t.Run("anthropic_non_stream_header_and_body_fallback", func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name   string
				header string
				wantID string
			}{
				{name: "x_ds_trace_id", header: "0be88303b318339bb443f473fdb4f468", wantID: "0be88303b318339bb443f473fdb4f468"},
				{name: "body_id_when_header_absent", header: "", wantID: "b37781af-55d6-4889-8e7d-74b1a7b710af"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.Header().Set("Content-Type", "application/json")
						if tc.header != "" {
							w.Header().Set("X-Ds-Trace-Id", tc.header)
						}
						w.Header().Set("Eo-Log-Uuid", "8081651598939725835")
						_, _ = io.WriteString(w, `{"id":"b37781af-55d6-4889-8e7d-74b1a7b710af","type":"message","role":"assistant","model":"deepseek-flash","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
					}))
					defer server.Close()

					manager, resolved := newChannelManagerForTest(t, channel.DeepSeek, server.URL)
					spec := freezeTestAttempt(execution.AttemptSpec{
						RequestID: "r-ant", AttemptID: "a-ant", Sequence: 1,
						ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.Anthropic,
						Operation: execution.OperationChatCompletion, ClientModel: "deepseek-flash", UpstreamModel: "deepseek-flash",
						Method: http.MethodPost, Path: "/v1/messages",
						Header:       http.Header{"Content-Type": {"application/json"}},
						Body:         []byte(`{"model":"deepseek-flash","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`),
						TargetConfig: resolved.TargetConfig,
						Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
					})
					result := manager.Execute(context.Background(), spec)
					if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
						t.Fatalf("result = %+v err=%v", result, err)
					}
					if result.UpstreamRequestID != tc.wantID {
						t.Fatalf("UpstreamRequestID = %q, want %q", result.UpstreamRequestID, tc.wantID)
					}
				})
			}
		})

		t.Run("anthropic_stream_x_ds_trace_id", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("X-Ds-Trace-Id", "e9eac53255914d393b6acc614232adfb")
				_, _ = io.WriteString(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"0af9d1a9\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"deepseek-flash\",\"content\":[],\"usage\":{\"input_tokens\":1,\"output_tokens\":0}}}\n\nevent: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":1}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.DeepSeek, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-ants", AttemptID: "a-ants", Sequence: 1,
				ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.Anthropic,
				Operation: execution.OperationChatCompletion, ClientModel: "deepseek-flash", UpstreamModel: "deepseek-flash",
				Method: http.MethodPost, Path: "/v1/messages",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"deepseek-flash","max_tokens":16,"stream":true,"messages":[{"role":"user","content":"hi"}]}`),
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
			if want := "e9eac53255914d393b6acc614232adfb"; ready.UpstreamRequestID != want || result.UpstreamRequestID != want {
				t.Fatalf("ready/result IDs = %q/%q, want %q", ready.UpstreamRequestID, result.UpstreamRequestID, want)
			}
		})
	})

	t.Run("list_models_and_probe_extract_id", func(t *testing.T) {
		t.Parallel()

		t.Run("list_models", func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name    string
				headers http.Header
				wantID  string
			}{
				{
					name:    "x_ds_trace_id",
					headers: http.Header{"X-Ds-Trace-Id": {"2e7b907f279ac576c7f37c3facf6e33e"}, "Eo-Log-Uuid": {"12745812435590466888"}},
					wantID:  "2e7b907f279ac576c7f37c3facf6e33e",
				},
				{
					name:    "eo_log_uuid_fallback",
					headers: http.Header{"Eo-Log-Uuid": {"12745812435590466888"}},
					wantID:  "12745812435590466888",
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.Header().Set("Content-Type", "application/json")
						for k, vals := range tc.headers {
							for _, v := range vals {
								w.Header().Add(k, v)
							}
						}
						_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"deepseek-flash","object":"model"}]}`)
					}))
					defer server.Close()

					manager, resolved := newChannelManagerForTest(t, channel.DeepSeek, server.URL)
					spec := freezeTestAttempt(execution.AttemptSpec{
						RequestID: "r-lm", AttemptID: "a-lm", Sequence: 1,
						ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAICompletions,
						Operation: execution.OperationListModels,
						Method:    http.MethodGet, Path: "/v1/models",
						TargetConfig: resolved.TargetConfig,
						Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
					})
					result := manager.Execute(context.Background(), spec)
					if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
						t.Fatalf("result = %+v err=%v", result, err)
					}
					if result.UpstreamRequestID != tc.wantID {
						t.Fatalf("UpstreamRequestID = %q, want %q", result.UpstreamRequestID, tc.wantID)
					}
				})
			}

			t.Run("list_models_error_401_x_ds_trace_id", func(t *testing.T) {
				t.Parallel()
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("X-Ds-Trace-Id", "32a33d62714ca31f9d5a36cc8b34198d")
					w.WriteHeader(http.StatusUnauthorized)
					_, _ = io.WriteString(w, `{"error":{"message":"invalid api key","type":"authentication_error","code":"authentication_error"}}`)
				}))
				defer server.Close()

				manager, resolved := newChannelManagerForTest(t, channel.DeepSeek, server.URL)
				spec := freezeTestAttempt(execution.AttemptSpec{
					RequestID: "r-lm-err", AttemptID: "a-lm-err", Sequence: 1,
					ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAICompletions,
					Operation: execution.OperationListModels,
					Method:    http.MethodGet, Path: "/v1/models",
					TargetConfig: resolved.TargetConfig,
					Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
				})
				result := manager.Execute(context.Background(), spec)
				if err := result.Validate(); err != nil {
					t.Fatalf("validate: %v", err)
				}
				want := "32a33d62714ca31f9d5a36cc8b34198d"
				if result.StatusCode != http.StatusUnauthorized || result.UpstreamRequestID != want || result.Error == nil || result.Error.RequestID != want {
					t.Fatalf("error result = %+v", result)
				}
			})
		})

		t.Run("probe_header_extraction", func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name       string
				proto      protocol.Protocol
				headerName string
				headerVal  string
				body       string
				wantID     string
			}{
				{
					name:       "completions_x_ds_trace_id",
					proto:      protocol.OpenAICompletions,
					headerName: "X-Ds-Trace-Id",
					headerVal:  "ds-probe-chat",
					body:       `{"id":"body-probe","object":"chat.completion","created":1,"model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`,
					wantID:     "ds-probe-chat",
				},
				{
					name:       "completions_eo_log_uuid_fallback",
					proto:      protocol.OpenAICompletions,
					headerName: "Eo-Log-Uuid",
					headerVal:  "9988776655",
					body:       `{"id":"body-probe","object":"chat.completion","created":1,"model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`,
					wantID:     "9988776655",
				},
				{
					name:       "responses_x_ds_trace_id",
					proto:      protocol.OpenAIResponses,
					headerName: "X-Ds-Trace-Id",
					headerVal:  "ds-probe-resp",
					body:       `{"id":"resp-probe","object":"response","created_at":1,"status":"completed","model":"deepseek-flash","output":[]}`,
					wantID:     "ds-probe-resp",
				},
				{
					name:       "anthropic_x_ds_trace_id",
					proto:      protocol.Anthropic,
					headerName: "X-Ds-Trace-Id",
					headerVal:  "ds-probe-ant",
					body:       `{"id":"ant-probe","type":"message","role":"assistant","model":"deepseek-flash","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`,
					wantID:     "ds-probe-ant",
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.Header().Set("Content-Type", "application/json")
						w.Header().Set(tc.headerName, tc.headerVal)
						_, _ = io.WriteString(w, tc.body)
					}))
					defer server.Close()

					manager, resolved := newChannelManagerForTest(t, channel.DeepSeek, server.URL)
					spec := freezeTestAttempt(execution.AttemptSpec{
						RequestID: "r-pr", AttemptID: "a-pr", Sequence: 1,
						ChannelID: string(channel.DeepSeek), ClientProtocol: tc.proto,
						Operation: execution.OperationProbe, ClientModel: "deepseek-flash", UpstreamModel: "deepseek-flash",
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

		t.Run("non_stream_400_x_ds_trace_id", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Ds-Trace-Id", "f479e8a8a0b8a0d6840bedeee2f456ce")
				w.Header().Set("Eo-Log-Uuid", "7009878947285712838")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"message":"invalid model","type":"invalid_request_error","param":null,"code":"invalid_request_error"}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.DeepSeek, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-400", AttemptID: "a-400", Sequence: 1,
				ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAICompletions,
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
			want := "f479e8a8a0b8a0d6840bedeee2f456ce"
			if result.UpstreamRequestID != want || result.Error == nil || result.Error.RequestID != want {
				t.Fatalf("result = %+v", result)
			}
		})

		t.Run("non_stream_502_eo_log_uuid_fallback", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Eo-Log-Uuid", "7009878947285712838")
				w.WriteHeader(http.StatusBadGateway)
				_, _ = io.WriteString(w, `{"error":{"message":"bad gateway"}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.DeepSeek, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-502", AttemptID: "a-502", Sequence: 1,
				ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAICompletions,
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
			want := "7009878947285712838"
			if result.UpstreamRequestID != want || result.Error == nil || result.Error.RequestID != want {
				t.Fatalf("result = %+v", result)
			}
		})

		t.Run("stream_429_x_ds_trace_id", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Ds-Trace-Id", "32a33d62714ca31f9d5a36cc8b34198d")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = io.WriteString(w, `{"error":{"message":"rate limit"}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.DeepSeek, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-s429", AttemptID: "a-s429", Sequence: 1,
				ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAICompletions,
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
			want := "32a33d62714ca31f9d5a36cc8b34198d"
			if result.UpstreamRequestID != want || result.Error == nil || result.Error.RequestID != want {
				t.Fatalf("result = %+v", result)
			}
		})
	})

	t.Run("converted_gemini_routes_extract_deepseek_headers", func(t *testing.T) {
		t.Parallel()

		t.Run("gemini_non_stream_x_ds_trace_id_and_fallback", func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name    string
				headers http.Header
				wantID  string
			}{
				{
					name:    "x_ds_trace_id",
					headers: http.Header{"X-Ds-Trace-Id": {"gem-ds-trace-1"}, "Eo-Log-Uuid": {"1122334455"}},
					wantID:  "gem-ds-trace-1",
				},
				{
					name:    "eo_log_uuid_fallback",
					headers: http.Header{"Eo-Log-Uuid": {"1122334455"}},
					wantID:  "1122334455",
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.Header().Set("Content-Type", "application/json")
						for k, vals := range tc.headers {
							for _, v := range vals {
								w.Header().Add(k, v)
							}
						}
						_, _ = io.WriteString(w, `{"id":"chat-1","object":"chat.completion","created":1,"model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
					}))
					defer server.Close()

					manager, resolved := newChannelManagerForTest(t, channel.DeepSeek, server.URL)
					spec := freezeTestAttempt(execution.AttemptSpec{
						RequestID: "r-gc", AttemptID: "a-gc", Sequence: 1,
						ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.Gemini,
						Operation: execution.OperationChatCompletion, ClientModel: "public-model", UpstreamModel: "deepseek-flash",
						Method: http.MethodPost, Path: "/v1beta/models/public-model:generateContent",
						Header:       http.Header{"Content-Type": {"application/json"}},
						Body:         []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`),
						TargetConfig: resolved.TargetConfig,
						Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
					})
					result := manager.Execute(context.Background(), spec)
					if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
						t.Fatalf("result = %+v err=%v", result, err)
					}
					if result.UpstreamRequestID != tc.wantID {
						t.Fatalf("UpstreamRequestID = %q, want %q", result.UpstreamRequestID, tc.wantID)
					}
				})
			}
		})

		t.Run("gemini_stream_x_ds_trace_id", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("X-Ds-Trace-Id", "gem-ds-stream-1")
				_, _ = io.WriteString(w, "data: {\"id\":\"chat-1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"ok\"}}]}\n\ndata: {\"id\":\"chat-1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"total_tokens\":2}}\n\ndata: [DONE]\n\n")
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.DeepSeek, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-gcs", AttemptID: "a-gcs", Sequence: 1,
				ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.Gemini,
				Operation: execution.OperationChatCompletion, ClientModel: "public-model", UpstreamModel: "deepseek-flash",
				Method: http.MethodPost, Path: "/v1beta/models/public-model:streamGenerateContent",
				RawQuery:     "alt=sse",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`),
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
			if ready.UpstreamRequestID != "gem-ds-stream-1" || result.UpstreamRequestID != "gem-ds-stream-1" {
				t.Fatalf("ready/result IDs = %q/%q, want gem-ds-stream-1", ready.UpstreamRequestID, result.UpstreamRequestID)
			}
		})
	})
}

func TestDeepSeekLiveUpstreamRequestID(t *testing.T) {
	apiKey := strings.TrimSpace(os.Getenv("DEEPSEEK_LIVE_API_KEY"))
	if apiKey == "" {
		t.Skip("DEEPSEEK_LIVE_API_KEY not set")
	}
	model := strings.TrimSpace(os.Getenv("DEEPSEEK_LIVE_MODEL"))
	if model == "" {
		model = "deepseek-flash"
	}

	registry := channel.NewRegistry()
	resolved, err := registry.Resolve(channel.DeepSeek, nil)
	if err != nil {
		t.Fatalf("Resolve(DeepSeek) error = %v", err)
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
			RequestID: "live-ds-chat-1", AttemptID: "live-ds-chat-a1", Sequence: 1,
			ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAICompletions,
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
		traceID := result.Header.Get("X-Ds-Trace-Id")
		if result.UpstreamRequestID == "" || result.UpstreamRequestID != traceID {
			t.Fatalf("UpstreamRequestID = %q, X-Ds-Trace-Id = %q", result.UpstreamRequestID, traceID)
		}
		t.Logf("chat_completions_non_stream UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("chat_completions_stream", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-ds-stream-1", AttemptID: "live-ds-stream-a1", Sequence: 1,
			ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAICompletions,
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
		traceID := ready.Header.Get("X-Ds-Trace-Id")
		if ready.UpstreamRequestID == "" || result.UpstreamRequestID != ready.UpstreamRequestID || result.UpstreamRequestID != traceID {
			t.Fatalf("ready=%q result=%q X-Ds-Trace-Id=%q", ready.UpstreamRequestID, result.UpstreamRequestID, traceID)
		}
		t.Logf("chat_completions_stream UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("native_openai_responses_non_stream", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-ds-resp-1", AttemptID: "live-ds-resp-a1", Sequence: 1,
			ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAIResponses,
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
		traceID := result.Header.Get("X-Ds-Trace-Id")
		if result.UpstreamRequestID == "" || result.UpstreamRequestID != traceID {
			t.Fatalf("UpstreamRequestID = %q, X-Ds-Trace-Id = %q", result.UpstreamRequestID, traceID)
		}
		t.Logf("native_openai_responses_non_stream UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("native_openai_responses_stream", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-ds-resp-st-1", AttemptID: "live-ds-resp-st-a1", Sequence: 1,
			ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAIResponses,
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
		traceID := ready.Header.Get("X-Ds-Trace-Id")
		if ready.UpstreamRequestID == "" || result.UpstreamRequestID != ready.UpstreamRequestID || result.UpstreamRequestID != traceID {
			t.Fatalf("ready=%q result=%q X-Ds-Trace-Id=%q", ready.UpstreamRequestID, result.UpstreamRequestID, traceID)
		}
		t.Logf("native_openai_responses_stream UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("native_anthropic_non_stream", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-ds-ant-1", AttemptID: "live-ds-ant-a1", Sequence: 1,
			ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.Anthropic,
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
		traceID := result.Header.Get("X-Ds-Trace-Id")
		if result.UpstreamRequestID == "" || result.UpstreamRequestID != traceID {
			t.Fatalf("UpstreamRequestID = %q, X-Ds-Trace-Id = %q", result.UpstreamRequestID, traceID)
		}
		t.Logf("native_anthropic_non_stream UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("native_anthropic_stream", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-ds-ant-st-1", AttemptID: "live-ds-ant-st-a1", Sequence: 1,
			ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.Anthropic,
			Operation: execution.OperationChatCompletion, ClientModel: model, UpstreamModel: model,
			Method: http.MethodPost, Path: "/v1/messages",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"` + model + `","max_tokens":16,"stream":true,"messages":[{"role":"user","content":"Say OK"}]}`),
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
			t.Fatalf("anthropic stream result = %+v err=%v", result, err)
		}
		traceID := ready.Header.Get("X-Ds-Trace-Id")
		if ready.UpstreamRequestID == "" || result.UpstreamRequestID != ready.UpstreamRequestID || result.UpstreamRequestID != traceID {
			t.Fatalf("ready=%q result=%q X-Ds-Trace-Id=%q", ready.UpstreamRequestID, result.UpstreamRequestID, traceID)
		}
		t.Logf("native_anthropic_stream UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("list_models", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-ds-models-1", AttemptID: "live-ds-models-a1", Sequence: 1,
			ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAICompletions,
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
		traceID := result.Header.Get("X-Ds-Trace-Id")
		if result.UpstreamRequestID == "" || result.UpstreamRequestID != traceID {
			t.Fatalf("UpstreamRequestID = %q, X-Ds-Trace-Id = %q", result.UpstreamRequestID, traceID)
		}
		t.Logf("list_models UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("chat_completions_error_400", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-ds-err-1", AttemptID: "live-ds-err-a1", Sequence: 1,
			ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.OpenAICompletions,
			Operation: execution.OperationChatCompletion, ClientModel: "nonexistent-model-xyz", UpstreamModel: "nonexistent-model-xyz",
			Method: http.MethodPost, Path: "/v1/chat/completions",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"nonexistent-model-xyz","messages":[{"role":"user","content":"hi"}]}`),
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		result := manager.Execute(ctx, spec)
		if err := result.Validate(); err != nil {
			t.Fatalf("validate: %v", err)
		}
		traceID := result.Header.Get("X-Ds-Trace-Id")
		if result.StatusCode != http.StatusBadRequest || result.UpstreamRequestID == "" || result.UpstreamRequestID != traceID || result.Error == nil || result.Error.RequestID != result.UpstreamRequestID {
			t.Fatalf("error result = %+v X-Ds-Trace-Id=%q", result, traceID)
		}
		t.Logf("chat_completions_error_400 UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("converted_gemini_non_stream", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-ds-gem-1", AttemptID: "live-ds-gem-a1", Sequence: 1,
			ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.Gemini,
			Operation: execution.OperationChatCompletion, ClientModel: model, UpstreamModel: model,
			Method: http.MethodPost, Path: "/v1beta/models/" + model + ":generateContent",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"contents":[{"role":"user","parts":[{"text":"Say OK"}]}],"generationConfig":{"maxOutputTokens":16}}`),
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		result := manager.Execute(ctx, spec)
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("gemini result = %+v err=%v body=%s", result, err, result.Body)
		}
		traceID := result.Header.Get("X-Ds-Trace-Id")
		if result.UpstreamRequestID == "" || result.UpstreamRequestID != traceID {
			t.Fatalf("UpstreamRequestID = %q, X-Ds-Trace-Id = %q", result.UpstreamRequestID, traceID)
		}
		t.Logf("converted_gemini_non_stream UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("converted_gemini_stream", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-ds-gem-st-1", AttemptID: "live-ds-gem-st-a1", Sequence: 1,
			ChannelID: string(channel.DeepSeek), ClientProtocol: protocol.Gemini,
			Operation: execution.OperationChatCompletion, ClientModel: model, UpstreamModel: model,
			Method: http.MethodPost, Path: "/v1beta/models/" + model + ":streamGenerateContent",
			RawQuery:     "alt=sse",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"contents":[{"role":"user","parts":[{"text":"Say OK"}]}],"generationConfig":{"maxOutputTokens":16}}`),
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
			t.Fatalf("gemini stream result = %+v err=%v", result, err)
		}
		traceID := ready.Header.Get("X-Ds-Trace-Id")
		if ready.UpstreamRequestID == "" || result.UpstreamRequestID != ready.UpstreamRequestID || result.UpstreamRequestID != traceID {
			t.Fatalf("ready=%q result=%q X-Ds-Trace-Id=%q", ready.UpstreamRequestID, result.UpstreamRequestID, traceID)
		}
		t.Logf("converted_gemini_stream UpstreamRequestID=%q", result.UpstreamRequestID)
	})
}
