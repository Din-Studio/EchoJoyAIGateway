package bifrost

import (
	"bytes"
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

func TestGeminiUpstreamRequestIDExtraction(t *testing.T) {
	t.Parallel()

	t.Run("native_unary_precedence_and_body_responseId", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name    string
			headers http.Header
			body    string
			wantID  string
		}{
			{
				name: "x_goog_request_id_wins_over_standard_and_body",
				headers: http.Header{
					"X-Goog-Request-Id": {"goog-primary-1"},
					"X-Request-Id":      {"req-std-1"},
				},
				body:   `{"candidates":[{"content":{"role":"model","parts":[{"text":"hi"}]},"finishReason":"STOP"}],"responseId":"gem_body_1"}`,
				wantID: "goog-primary-1",
			},
			{
				name: "x_request_id_wins_over_body",
				headers: http.Header{
					"X-Request-Id": {"req-std-2"},
				},
				body:   `{"candidates":[{"content":{"role":"model","parts":[{"text":"hi"}]},"finishReason":"STOP"}],"responseId":"gem_body_2"}`,
				wantID: "req-std-2",
			},
			{
				name:   "body_responseId_extracted_when_headers_absent",
				body:   `{"candidates":[{"content":{"role":"model","parts":[{"text":"hi"}]},"finishReason":"STOP"}],"modelVersion":"gemini-3.1-flash-lite","responseId":"gem_body_only_3"}`,
				wantID: "gem_body_only_3",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					for k, vals := range tc.headers {
						for _, v := range vals {
							w.Header().Add(k, v)
						}
					}
					_, _ = io.WriteString(w, tc.body)
				}))
				defer server.Close()

				manager, resolved := newChannelManagerForTest(t, channel.Gemini, server.URL)
				spec := freezeTestAttempt(execution.AttemptSpec{
					RequestID: "r-gu", AttemptID: "a-gu", Sequence: 1,
					ChannelID: string(channel.Gemini), ClientProtocol: protocol.Gemini,
					Operation: execution.OperationChatCompletion, ClientModel: "gemini-3.1-flash-lite", UpstreamModel: "gemini-3.1-flash-lite",
					Method: http.MethodPost, Path: "/v1beta/models/gemini-3.1-flash-lite:generateContent",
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

	t.Run("native_stream_extracts_header_or_sse_responseId", func(t *testing.T) {
		t.Parallel()

		t.Run("x_goog_request_id_wins_over_sse_body", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("X-Goog-Request-Id", "goog-stream-hdr")
				_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"hi\"}]},\"finishReason\":\"STOP\"}],\"responseId\":\"gem_sse_ignored\"}\n\n")
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.Gemini, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-gs1", AttemptID: "a-gs1", Sequence: 1,
				ChannelID: string(channel.Gemini), ClientProtocol: protocol.Gemini,
				Operation: execution.OperationChatCompletion, ClientModel: "gemini-3.1-flash-lite", UpstreamModel: "gemini-3.1-flash-lite",
				Method: http.MethodPost, Path: "/v1beta/models/gemini-3.1-flash-lite:streamGenerateContent",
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
			if ready.UpstreamRequestID != "goog-stream-hdr" || result.UpstreamRequestID != "goog-stream-hdr" {
				t.Fatalf("ready/result IDs = %q/%q, want goog-stream-hdr", ready.UpstreamRequestID, result.UpstreamRequestID)
			}
		})

		t.Run("sse_first_chunk_populates_ready_and_result", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"hi\"}]}}],\"modelVersion\":\"gemini-3.1-flash-lite\",\"responseId\":\"gem_sse_first\"}\n\n")
				_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"!\"}]},\"finishReason\":\"STOP\"}],\"modelVersion\":\"gemini-3.1-flash-lite\",\"responseId\":\"gem_sse_first\"}\n\n")
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.Gemini, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-gs2", AttemptID: "a-gs2", Sequence: 1,
				ChannelID: string(channel.Gemini), ClientProtocol: protocol.Gemini,
				Operation: execution.OperationChatCompletion, ClientModel: "gemini-3.1-flash-lite", UpstreamModel: "gemini-3.1-flash-lite",
				Method: http.MethodPost, Path: "/v1beta/models/gemini-3.1-flash-lite:streamGenerateContent",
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
			if ready.UpstreamRequestID != "gem_sse_first" || result.UpstreamRequestID != "gem_sse_first" {
				t.Fatalf("ready/result IDs = %q/%q, want gem_sse_first", ready.UpstreamRequestID, result.UpstreamRequestID)
			}
		})

		t.Run("sse_later_chunk_populates_result", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"hi\"}]}}]}\n\n")
				_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"!\"}]},\"finishReason\":\"STOP\"}],\"responseId\":\"gem_sse_second\"}\n\n")
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.Gemini, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-gs3", AttemptID: "a-gs3", Sequence: 1,
				ChannelID: string(channel.Gemini), ClientProtocol: protocol.Gemini,
				Operation: execution.OperationChatCompletion, ClientModel: "gemini-3.1-flash-lite", UpstreamModel: "gemini-3.1-flash-lite",
				Method: http.MethodPost, Path: "/v1beta/models/gemini-3.1-flash-lite:streamGenerateContent",
				RawQuery:     "alt=sse",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			result := manager.ExecuteStream(context.Background(), spec, func(execution.StreamEvent) error { return nil })
			if err := result.Validate(); err != nil || result.Error != nil {
				t.Fatalf("stream result = %+v err=%v", result, err)
			}
			if result.UpstreamRequestID != "gem_sse_second" {
				t.Fatalf("UpstreamRequestID = %q, want gem_sse_second", result.UpstreamRequestID)
			}
		})
	})

	t.Run("converted_routes_extract_responseId", func(t *testing.T) {
		t.Parallel()

		t.Run("openai_chat_unary_and_stream", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.Path, "streamGenerateContent") {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"ok\"}]},\"finishReason\":\"STOP\",\"index\":0}],\"usageMetadata\":{\"promptTokenCount\":4,\"candidatesTokenCount\":1,\"totalTokenCount\":5},\"modelVersion\":\"gemini-3.1-flash-lite\",\"responseId\":\"gem_chat_stream\"}\n\n")
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":1,"totalTokenCount":5},"modelVersion":"gemini-3.1-flash-lite","responseId":"gem_chat_unary"}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.Gemini, server.URL)
			unarySpec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-cu", AttemptID: "a-cu", Sequence: 1,
				ChannelID: string(channel.Gemini), ClientProtocol: protocol.OpenAICompletions,
				Operation: execution.OperationChatCompletion, ClientModel: "public", UpstreamModel: "gemini-3.1-flash-lite",
				Method: http.MethodPost, Path: "/v1/chat/completions",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"public","messages":[{"role":"user","content":"hi"}]}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			unaryResult := manager.Execute(context.Background(), unarySpec)
			if err := unaryResult.Validate(); err != nil || unaryResult.Error != nil || unaryResult.StatusCode != http.StatusOK {
				t.Fatalf("unary = %+v err=%v", unaryResult, err)
			}
			if unaryResult.UpstreamRequestID != "gem_chat_unary" {
				t.Fatalf("unary UpstreamRequestID = %q, want gem_chat_unary", unaryResult.UpstreamRequestID)
			}

			streamSpec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-cs", AttemptID: "a-cs", Sequence: 1,
				ChannelID: string(channel.Gemini), ClientProtocol: protocol.OpenAICompletions,
				Operation: execution.OperationChatCompletion, ClientModel: "public", UpstreamModel: "gemini-3.1-flash-lite",
				Method: http.MethodPost, Path: "/v1/chat/completions",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"public","stream":true,"messages":[{"role":"user","content":"hi"}]}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			streamResult := manager.ExecuteStream(context.Background(), streamSpec, func(execution.StreamEvent) error { return nil })
			if err := streamResult.Validate(); err != nil || streamResult.Error != nil {
				t.Fatalf("stream = %+v err=%v", streamResult, err)
			}
			if streamResult.UpstreamRequestID != "gem_chat_stream" {
				t.Fatalf("stream UpstreamRequestID = %q, want gem_chat_stream", streamResult.UpstreamRequestID)
			}
		})

		t.Run("openai_responses_unary_and_stream_ignore_synthetic_id", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.Path, "streamGenerateContent") {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"ok\"}]},\"index\":0}],\"modelVersion\":\"gemini-3.1-flash-lite\",\"responseId\":\"gem_resp_stream\"}\n\n")
					_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"\"}]},\"finishReason\":\"STOP\",\"index\":0}],\"usageMetadata\":{\"promptTokenCount\":4,\"candidatesTokenCount\":1,\"totalTokenCount\":5},\"modelVersion\":\"gemini-3.1-flash-lite\",\"responseId\":\"gem_resp_stream\"}\n\n")
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":1,"totalTokenCount":5},"modelVersion":"gemini-3.1-flash-lite","responseId":"gem_resp_unary"}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.Gemini, server.URL)
			unarySpec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-ru", AttemptID: "a-ru", Sequence: 1,
				ChannelID: string(channel.Gemini), ClientProtocol: protocol.OpenAIResponses,
				Operation: execution.OperationResponsesCreate, ClientModel: "public", UpstreamModel: "gemini-3.1-flash-lite",
				Method: http.MethodPost, Path: "/v1/responses",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"public","input":"hi","store":false}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			unaryResult := manager.Execute(context.Background(), unarySpec)
			if err := unaryResult.Validate(); err != nil || unaryResult.Error != nil || unaryResult.StatusCode != http.StatusOK {
				t.Fatalf("unary = %+v err=%v", unaryResult, err)
			}
			if unaryResult.UpstreamRequestID != "gem_resp_unary" {
				t.Fatalf("unary UpstreamRequestID = %q, want gem_resp_unary", unaryResult.UpstreamRequestID)
			}

			streamSpec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-rs", AttemptID: "a-rs", Sequence: 1,
				ChannelID: string(channel.Gemini), ClientProtocol: protocol.OpenAIResponses,
				Operation: execution.OperationResponsesCreate, ClientModel: "public", UpstreamModel: "gemini-3.1-flash-lite",
				Method: http.MethodPost, Path: "/v1/responses",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"public","input":"hi","stream":true,"store":false}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			streamResult := manager.ExecuteStream(context.Background(), streamSpec, func(execution.StreamEvent) error { return nil })
			if err := streamResult.Validate(); err != nil || streamResult.Error != nil {
				t.Fatalf("stream = %+v err=%v", streamResult, err)
			}
			if streamResult.UpstreamRequestID != "gem_resp_stream" {
				t.Fatalf("stream UpstreamRequestID = %q, want gem_resp_stream", streamResult.UpstreamRequestID)
			}
		})

		t.Run("anthropic_messages_unary_and_stream", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.Path, "streamGenerateContent") {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"ok\"}]},\"index\":0}],\"modelVersion\":\"gemini-3.1-flash-lite\",\"responseId\":\"gem_ant_stream\"}\n\n")
					_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"\"}]},\"finishReason\":\"STOP\",\"index\":0}],\"usageMetadata\":{\"promptTokenCount\":4,\"candidatesTokenCount\":1,\"totalTokenCount\":5},\"modelVersion\":\"gemini-3.1-flash-lite\",\"responseId\":\"gem_ant_stream\"}\n\n")
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":1,"totalTokenCount":5},"modelVersion":"gemini-3.1-flash-lite","responseId":"gem_ant_unary"}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.Gemini, server.URL)
			unarySpec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-au", AttemptID: "a-au", Sequence: 1,
				ChannelID: string(channel.Gemini), ClientProtocol: protocol.Anthropic,
				Operation: execution.OperationChatCompletion, ClientModel: "public", UpstreamModel: "gemini-3.1-flash-lite",
				Method: http.MethodPost, Path: "/v1/messages",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"public","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			unaryResult := manager.Execute(context.Background(), unarySpec)
			if err := unaryResult.Validate(); err != nil || unaryResult.Error != nil || unaryResult.StatusCode != http.StatusOK {
				t.Fatalf("unary = %+v err=%v", unaryResult, err)
			}
			if unaryResult.UpstreamRequestID != "gem_ant_unary" {
				t.Fatalf("unary UpstreamRequestID = %q, want gem_ant_unary", unaryResult.UpstreamRequestID)
			}

			streamSpec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-as", AttemptID: "a-as", Sequence: 1,
				ChannelID: string(channel.Gemini), ClientProtocol: protocol.Anthropic,
				Operation: execution.OperationChatCompletion, ClientModel: "public", UpstreamModel: "gemini-3.1-flash-lite",
				Method: http.MethodPost, Path: "/v1/messages",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"public","max_tokens":16,"stream":true,"messages":[{"role":"user","content":"hi"}]}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			streamResult := manager.ExecuteStream(context.Background(), streamSpec, func(execution.StreamEvent) error { return nil })
			if err := streamResult.Validate(); err != nil || streamResult.Error != nil {
				t.Fatalf("stream = %+v err=%v", streamResult, err)
			}
			if streamResult.UpstreamRequestID != "gem_ant_stream" {
				t.Fatalf("stream UpstreamRequestID = %q, want gem_ant_stream", streamResult.UpstreamRequestID)
			}
		})

		t.Run("openai_images_extracts_responseId", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"modelVersion":"gemini-3.1-flash-image","responseId":"gem_img_1","candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"aW1hZ2U="}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":1,"totalTokenCount":11}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.Gemini, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-img", AttemptID: "a-img", Sequence: 1,
				ChannelID: string(channel.Gemini), ClientProtocol: protocol.OpenAIImages,
				Operation: execution.OperationImagesGenerate, ClientModel: "public-img", UpstreamModel: "gemini-3.1-flash-image",
				Method: http.MethodPost, Path: "/v1/images/generations",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"public-img","prompt":"draw"}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			result := manager.Execute(context.Background(), spec)
			if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
				t.Fatalf("result = %+v err=%v", result, err)
			}
			if result.UpstreamRequestID != "gem_img_1" {
				t.Fatalf("UpstreamRequestID = %q, want gem_img_1", result.UpstreamRequestID)
			}
		})

		t.Run("probes_extract_responseId", func(t *testing.T) {
			t.Parallel()
			for _, proto := range []protocol.Protocol{protocol.Gemini, protocol.OpenAICompletions, protocol.OpenAIResponses} {
				t.Run(string(proto), func(t *testing.T) {
					t.Parallel()
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.Header().Set("Content-Type", "application/json")
						_, _ = io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"pong"}]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":2,"candidatesTokenCount":1,"totalTokenCount":3},"modelVersion":"gemini-3.1-flash-lite","responseId":"gem_probe_`+string(proto)+`"}`)
					}))
					defer server.Close()

					manager, resolved := newChannelManagerForTest(t, channel.Gemini, server.URL)
					spec := freezeTestAttempt(execution.AttemptSpec{
						RequestID: "r-pr", AttemptID: "a-pr", Sequence: 1,
						ChannelID: string(channel.Gemini), ClientProtocol: proto,
						Operation: execution.OperationProbe, ClientModel: "gemini-3.1-flash-lite", UpstreamModel: "gemini-3.1-flash-lite",
						Header:       http.Header{"Content-Type": {"application/json"}},
						TargetConfig: resolved.TargetConfig,
						Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
					})
					result := manager.Execute(context.Background(), spec)
					if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
						t.Fatalf("result = %+v err=%v", result, err)
					}
					want := "gem_probe_" + string(proto)
					if result.UpstreamRequestID != want {
						t.Fatalf("UpstreamRequestID = %q, want %q", result.UpstreamRequestID, want)
					}
				})
			}
		})
	})

	t.Run("errors_countTokens_and_listModels_handle_headers_and_empty_gracefully", func(t *testing.T) {
		t.Parallel()

		t.Run("error_404_retains_x_goog_request_id_when_present", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Goog-Request-Id", "goog-err-404")
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"error":{"code":404,"message":"not found","status":"NOT_FOUND"}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.Gemini, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-404", AttemptID: "a-404", Sequence: 1,
				ChannelID: string(channel.Gemini), ClientProtocol: protocol.Gemini,
				Operation: execution.OperationChatCompletion, ClientModel: "m", UpstreamModel: "m",
				Method: http.MethodPost, Path: "/v1beta/models/m:generateContent",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			result := manager.Execute(context.Background(), spec)
			if err := result.Validate(); err != nil {
				t.Fatalf("validate: %v", err)
			}
			if result.UpstreamRequestID != "goog-err-404" || result.Error == nil || result.Error.RequestID != "goog-err-404" {
				t.Fatalf("result = %+v", result)
			}
		})

		t.Run("error_400_without_headers_stays_empty", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"code":400,"message":"bad request","status":"INVALID_ARGUMENT"}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.Gemini, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-400", AttemptID: "a-400", Sequence: 1,
				ChannelID: string(channel.Gemini), ClientProtocol: protocol.Gemini,
				Operation: execution.OperationChatCompletion, ClientModel: "m", UpstreamModel: "m",
				Method: http.MethodPost, Path: "/v1beta/models/m:generateContent",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			result := manager.Execute(context.Background(), spec)
			if err := result.Validate(); err != nil {
				t.Fatalf("validate: %v", err)
			}
			if result.UpstreamRequestID != "" || result.Error == nil || result.Error.RequestID != "" {
				t.Fatalf("result = %+v", result)
			}
		})

		t.Run("countTokens_and_listModels_retain_x_goog_request_id", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Goog-Request-Id", "goog-meta-hdr")
				if r.Method == http.MethodGet {
					_, _ = io.WriteString(w, `{"models":[{"name":"models/gemini-3.1-flash-lite"}]}`)
					return
				}
				_, _ = io.WriteString(w, `{"totalTokens":3}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.Gemini, server.URL)
			ctSpec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-ct", AttemptID: "a-ct", Sequence: 1,
				ChannelID: string(channel.Gemini), ClientProtocol: protocol.Gemini,
				Operation: execution.OperationCountTokens, ClientModel: "gemini-3.1-flash-lite", UpstreamModel: "gemini-3.1-flash-lite",
				Method: http.MethodPost, Path: "/v1beta/models/gemini-3.1-flash-lite:countTokens",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			ctResult := manager.Execute(context.Background(), ctSpec)
			if err := ctResult.Validate(); err != nil || ctResult.Error != nil || ctResult.UpstreamRequestID != "goog-meta-hdr" {
				t.Fatalf("countTokens = %+v err=%v", ctResult, err)
			}

			lmSpec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-lm", AttemptID: "a-lm", Sequence: 1,
				ChannelID: string(channel.Gemini), ClientProtocol: protocol.Gemini,
				Operation: execution.OperationListModels,
				Method:    http.MethodGet, Path: "/v1beta/models",
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			lmResult := manager.Execute(context.Background(), lmSpec)
			if err := lmResult.Validate(); err != nil || lmResult.Error != nil || lmResult.UpstreamRequestID != "goog-meta-hdr" {
				t.Fatalf("listModels = %+v err=%v", lmResult, err)
			}
		})
	})
}

func TestGeminiLiveUpstreamRequestID(t *testing.T) {
	apiKey := strings.TrimSpace(os.Getenv("GEMINI_LIVE_API_KEY"))
	if apiKey == "" {
		t.Skip("GEMINI_LIVE_API_KEY not set")
	}
	model := strings.TrimSpace(os.Getenv("GEMINI_LIVE_MODEL"))
	if model == "" {
		model = "gemini-3.1-flash-lite"
	}

	registry := channel.NewRegistry()
	resolved, err := registry.Resolve(channel.Gemini, nil)
	if err != nil {
		t.Fatalf("Resolve(Gemini) error = %v", err)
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

	t.Run("native_gemini_unary", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-gem-u", AttemptID: "live-gem-ua", Sequence: 1,
			ChannelID: string(channel.Gemini), ClientProtocol: protocol.Gemini,
			Operation: execution.OperationChatCompletion, ClientModel: model, UpstreamModel: model,
			Method: http.MethodPost, Path: "/v1beta/models/" + model + ":generateContent",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"contents":[{"role":"user","parts":[{"text":"Say OK"}]}],"generationConfig":{"maxOutputTokens":8}}`),
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		result := manager.Execute(ctx, spec)
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("result = %+v err=%v body=%s", result, err, result.Body)
		}
		var payload struct {
			ResponseID string `json:"responseId"`
		}
		if err := json.Unmarshal(result.Body, &payload); err != nil {
			t.Fatalf("unmarshal body: %v; body=%s", err, result.Body)
		}
		if result.UpstreamRequestID == "" || result.UpstreamRequestID != payload.ResponseID {
			t.Fatalf("UpstreamRequestID = %q, responseId = %q", result.UpstreamRequestID, payload.ResponseID)
		}
		t.Logf("native_gemini_unary UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("native_gemini_stream", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-gem-s", AttemptID: "live-gem-sa", Sequence: 1,
			ChannelID: string(channel.Gemini), ClientProtocol: protocol.Gemini,
			Operation: execution.OperationChatCompletion, ClientModel: model, UpstreamModel: model,
			Method: http.MethodPost, Path: "/v1beta/models/" + model + ":streamGenerateContent",
			RawQuery:     "alt=sse",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"contents":[{"role":"user","parts":[{"text":"Say OK"}]}],"generationConfig":{"maxOutputTokens":8}}`),
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		var ready execution.StreamEvent
		var sseBuf bytes.Buffer
		result := manager.ExecuteStream(ctx, spec, func(ev execution.StreamEvent) error {
			switch ev.Kind {
			case execution.StreamEventReady:
				ready = ev.Clone()
			case execution.StreamEventData:
				sseBuf.Write(ev.Data)
			}
			return nil
		})
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("stream result = %+v err=%v", result, err)
		}
		sseID := firstGeminiSSEResponseID(sseBuf.Bytes())
		if sseID == "" || ready.UpstreamRequestID != sseID || result.UpstreamRequestID != sseID {
			t.Fatalf("ready=%q result=%q sseResponseId=%q", ready.UpstreamRequestID, result.UpstreamRequestID, sseID)
		}
		t.Logf("native_gemini_stream UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("converted_openai_chat_unary", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-gem-cu", AttemptID: "live-gem-cua", Sequence: 1,
			ChannelID: string(channel.Gemini), ClientProtocol: protocol.OpenAICompletions,
			Operation: execution.OperationChatCompletion, ClientModel: model, UpstreamModel: model,
			Method: http.MethodPost, Path: "/v1/chat/completions",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"` + model + `","messages":[{"role":"user","content":"Say OK"}],"max_tokens":8}`),
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		result := manager.Execute(ctx, spec)
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("chat unary result = %+v err=%v body=%s", result, err, result.Body)
		}
		var payload struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(result.Body, &payload); err != nil {
			t.Fatalf("unmarshal body: %v", err)
		}
		if result.UpstreamRequestID == "" || result.UpstreamRequestID != payload.ID {
			t.Fatalf("UpstreamRequestID = %q, body.id = %q", result.UpstreamRequestID, payload.ID)
		}
		t.Logf("converted_openai_chat_unary UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("converted_openai_chat_stream", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-gem-cs", AttemptID: "live-gem-csa", Sequence: 1,
			ChannelID: string(channel.Gemini), ClientProtocol: protocol.OpenAICompletions,
			Operation: execution.OperationChatCompletion, ClientModel: model, UpstreamModel: model,
			Method: http.MethodPost, Path: "/v1/chat/completions",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"` + model + `","messages":[{"role":"user","content":"Say OK"}],"max_tokens":8,"stream":true}`),
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		result := manager.ExecuteStream(ctx, spec, func(execution.StreamEvent) error { return nil })
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("chat stream result = %+v err=%v", result, err)
		}
		if result.UpstreamRequestID == "" {
			t.Fatalf("chat stream UpstreamRequestID is empty: %+v", result)
		}
		t.Logf("converted_openai_chat_stream UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("converted_openai_responses_unary", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-gem-ru", AttemptID: "live-gem-rua", Sequence: 1,
			ChannelID: string(channel.Gemini), ClientProtocol: protocol.OpenAIResponses,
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
			t.Fatalf("responses unary result = %+v err=%v body=%s", result, err, result.Body)
		}
		if result.UpstreamRequestID == "" || strings.HasPrefix(result.UpstreamRequestID, "resp_") || strings.HasPrefix(result.UpstreamRequestID, "msg_") {
			t.Fatalf("responses unary UpstreamRequestID = %q, want real Gemini responseId", result.UpstreamRequestID)
		}
		t.Logf("converted_openai_responses_unary UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("converted_openai_responses_stream", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-gem-rs", AttemptID: "live-gem-rsa", Sequence: 1,
			ChannelID: string(channel.Gemini), ClientProtocol: protocol.OpenAIResponses,
			Operation: execution.OperationResponsesCreate, ClientModel: model, UpstreamModel: model,
			Method: http.MethodPost, Path: "/v1/responses",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"` + model + `","input":"Say OK","max_output_tokens":16,"store":false,"stream":true}`),
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		result := manager.ExecuteStream(ctx, spec, func(execution.StreamEvent) error { return nil })
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("responses stream result = %+v err=%v", result, err)
		}
		if result.UpstreamRequestID == "" || strings.HasPrefix(result.UpstreamRequestID, "resp_") || strings.HasPrefix(result.UpstreamRequestID, "msg_") {
			t.Fatalf("responses stream UpstreamRequestID = %q, want real Gemini responseId", result.UpstreamRequestID)
		}
		t.Logf("converted_openai_responses_stream UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("converted_anthropic_unary", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-gem-au", AttemptID: "live-gem-aua", Sequence: 1,
			ChannelID: string(channel.Gemini), ClientProtocol: protocol.Anthropic,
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
			t.Fatalf("anthropic unary result = %+v err=%v body=%s", result, err, result.Body)
		}
		if result.UpstreamRequestID == "" || strings.HasPrefix(result.UpstreamRequestID, "resp_") || strings.HasPrefix(result.UpstreamRequestID, "msg_") {
			t.Fatalf("anthropic unary UpstreamRequestID = %q, want real Gemini responseId", result.UpstreamRequestID)
		}
		t.Logf("converted_anthropic_unary UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("converted_anthropic_stream", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		spec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-gem-as", AttemptID: "live-gem-asa", Sequence: 1,
			ChannelID: string(channel.Gemini), ClientProtocol: protocol.Anthropic,
			Operation: execution.OperationChatCompletion, ClientModel: model, UpstreamModel: model,
			Method: http.MethodPost, Path: "/v1/messages",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"model":"` + model + `","max_tokens":16,"stream":true,"messages":[{"role":"user","content":"Say OK"}]}`),
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		result := manager.ExecuteStream(ctx, spec, func(execution.StreamEvent) error { return nil })
		if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
			t.Fatalf("anthropic stream result = %+v err=%v", result, err)
		}
		if result.UpstreamRequestID == "" || strings.HasPrefix(result.UpstreamRequestID, "resp_") || strings.HasPrefix(result.UpstreamRequestID, "msg_") {
			t.Fatalf("anthropic stream UpstreamRequestID = %q, want real Gemini responseId", result.UpstreamRequestID)
		}
		t.Logf("converted_anthropic_stream UpstreamRequestID=%q", result.UpstreamRequestID)
	})

	t.Run("list_models_count_tokens_and_404", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()

		lmSpec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-gem-lm", AttemptID: "live-gem-lma", Sequence: 1,
			ChannelID: string(channel.Gemini), ClientProtocol: protocol.Gemini,
			Operation: execution.OperationListModels,
			Method:    http.MethodGet, Path: "/v1beta/models",
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		lmResult := manager.Execute(ctx, lmSpec)
		if err := lmResult.Validate(); err != nil || lmResult.Error != nil || lmResult.StatusCode != http.StatusOK {
			t.Fatalf("list_models result = %+v err=%v", lmResult, err)
		}

		ctSpec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-gem-ct", AttemptID: "live-gem-cta", Sequence: 1,
			ChannelID: string(channel.Gemini), ClientProtocol: protocol.Gemini,
			Operation: execution.OperationCountTokens, ClientModel: model, UpstreamModel: model,
			Method: http.MethodPost, Path: "/v1beta/models/" + model + ":countTokens",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"contents":[{"role":"user","parts":[{"text":"Hello world"}]}]}`),
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		ctResult := manager.Execute(ctx, ctSpec)
		if err := ctResult.Validate(); err != nil || ctResult.Error != nil || ctResult.StatusCode != http.StatusOK {
			t.Fatalf("count_tokens result = %+v err=%v", ctResult, err)
		}

		errSpec := freezeTestAttempt(execution.AttemptSpec{
			RequestID: "live-gem-404", AttemptID: "live-gem-404a", Sequence: 1,
			ChannelID: string(channel.Gemini), ClientProtocol: protocol.Gemini,
			Operation: execution.OperationChatCompletion, ClientModel: "nonexistent-model-xyz", UpstreamModel: "nonexistent-model-xyz",
			Method: http.MethodPost, Path: "/v1beta/models/nonexistent-model-xyz:generateContent",
			Header:       http.Header{"Content-Type": {"application/json"}},
			Body:         []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`),
			TargetConfig: resolved.TargetConfig,
			Timeouts:     timeouts,
			Credential:   cred,
		})
		errResult := manager.Execute(ctx, errSpec)
		if err := errResult.Validate(); err != nil {
			t.Fatalf("404 validate: %v", err)
		}
		if errResult.StatusCode != http.StatusNotFound {
			t.Fatalf("404 status = %d, want 404", errResult.StatusCode)
		}
	})
}

func firstGeminiSSEResponseID(sse []byte) string {
	for _, line := range strings.Split(string(sse), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var doc struct {
			ResponseID string `json:"responseId"`
		}
		if json.Unmarshal([]byte(payload), &doc) == nil && doc.ResponseID != "" {
			return doc.ResponseID
		}
	}
	return ""
}
