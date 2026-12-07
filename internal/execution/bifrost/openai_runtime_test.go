package bifrost

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"gpt-load/internal/channel"
	"gpt-load/internal/execution"
	"gpt-load/internal/protocol"
)

func TestOpenAIUpstreamRequestIDExtraction(t *testing.T) {
	t.Parallel()

	t.Run("non_stream_chat_200_precedence", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name    string
			headers http.Header
			body    string
			wantID  string
		}{
			{
				name: "x_request_id_wins_over_all",
				headers: http.Header{
					"X-Request-Id":        {"req_openai_primary"},
					"Openai-Request-Id":   {"req_openai_alt"},
					"X-Oai-Request-Id":    {"req_oai_alt"},
					"Cf-Ray":              {"9a1b2c3d-SIN"},
					"X-Client-Request-Id": {"client-fb"},
				},
				body:   `{"id":"chatcmpl-body-1","object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`,
				wantID: "req_openai_primary",
			},
			{
				name: "openai_request_id_wins_over_generic_request_id_and_oai_and_body_and_fallbacks",
				headers: http.Header{
					"Openai-Request-Id":   {"req_openai_alt"},
					"X-Oai-Request-Id":    {"req_oai_alt"},
					"Request-Id":          {"generic-rid"},
					"Cf-Ray":              {"9a1b2c3d-SIN"},
					"X-Client-Request-Id": {"client-fb"},
				},
				body:   `{"id":"chatcmpl-body-2","object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`,
				wantID: "req_openai_alt",
			},
			{
				name: "x_oai_request_id_wins_over_generic_request_id_and_body_and_fallbacks",
				headers: http.Header{
					"X-Oai-Request-Id":    {"req_oai_alt"},
					"Request-Id":          {"generic-rid"},
					"Cf-Ray":              {"9a1b2c3d-SIN"},
					"X-Client-Request-Id": {"client-fb"},
				},
				body:   `{"id":"chatcmpl-body-3","object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`,
				wantID: "req_oai_alt",
			},
			{
				name: "body_id_wins_over_cf_ray_and_client_request_id",
				headers: http.Header{
					"Cf-Ray":              {"9a1b2c3d-SIN"},
					"X-Client-Request-Id": {"client-fb"},
				},
				body:   `{"id":"chatcmpl-body-4","object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`,
				wantID: "chatcmpl-body-4",
			},
			{
				name: "cf_ray_wins_over_client_request_id_when_no_primary_or_body_id",
				headers: http.Header{
					"Cf-Ray":              {"9a1b2c3d-SIN"},
					"X-Client-Request-Id": {"client-fb"},
				},
				body:   `{"object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`,
				wantID: "9a1b2c3d-SIN",
			},
			{
				name: "client_request_id_fallback_when_all_others_absent",
				headers: http.Header{
					"X-Client-Request-Id": {"client-fb-only"},
				},
				body:   `{"object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`,
				wantID: "client-fb-only",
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

				manager, resolved := newChannelManagerForTest(t, channel.OpenAI, server.URL)
				spec := freezeTestAttempt(execution.AttemptSpec{
					RequestID: "r1", AttemptID: "a1", Sequence: 1,
					ChannelID: string(channel.OpenAI), ClientProtocol: protocol.OpenAICompletions,
					Operation: execution.OperationChatCompletion, ClientModel: "gpt-4o", UpstreamModel: "gpt-4o",
					Method: http.MethodPost, Path: "/v1/chat/completions",
					Header:       http.Header{"Content-Type": {"application/json"}},
					Body:         []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`),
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

	t.Run("responses_api_and_lifecycle_extract_header_and_body_id", func(t *testing.T) {
		t.Parallel()

		t.Run("responses_create_x_request_id", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Request-Id", "req_resp_create_1")
				w.Header().Set("Cf-Ray", "9a1b2c3d-SIN")
				_, _ = io.WriteString(w, `{"id":"resp_body_1","object":"response","status":"completed","model":"gpt-4o","output":[],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.OpenAI, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-rc", AttemptID: "a-rc", Sequence: 1,
				ChannelID: string(channel.OpenAI), ClientProtocol: protocol.OpenAIResponses,
				Operation: execution.OperationResponsesCreate, ClientModel: "gpt-4o", UpstreamModel: "gpt-4o",
				Method: http.MethodPost, Path: "/v1/responses",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"gpt-4o","input":"hi"}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			result := manager.Execute(context.Background(), spec)
			if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
				t.Fatalf("result = %+v err=%v", result, err)
			}
			if result.UpstreamRequestID != "req_resp_create_1" {
				t.Fatalf("UpstreamRequestID = %q, want req_resp_create_1", result.UpstreamRequestID)
			}
		})

		t.Run("responses_create_body_id_fallback", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Cf-Ray", "9a1b2c3d-SIN")
				_, _ = io.WriteString(w, `{"id":"resp_body_only_1","object":"response","status":"completed","model":"gpt-4o","output":[],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.OpenAI, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-rb", AttemptID: "a-rb", Sequence: 1,
				ChannelID: string(channel.OpenAI), ClientProtocol: protocol.OpenAIResponses,
				Operation: execution.OperationResponsesCreate, ClientModel: "gpt-4o", UpstreamModel: "gpt-4o",
				Method: http.MethodPost, Path: "/v1/responses",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"gpt-4o","input":"hi"}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			result := manager.Execute(context.Background(), spec)
			if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
				t.Fatalf("result = %+v err=%v", result, err)
			}
			if result.UpstreamRequestID != "resp_body_only_1" {
				t.Fatalf("UpstreamRequestID = %q, want resp_body_only_1", result.UpstreamRequestID)
			}
		})

		t.Run("responses_retrieve_and_delete", func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name   string
				op     execution.Operation
				method string
				wantID string
			}{
				{name: "retrieve", op: execution.OperationResponsesRetrieve, method: http.MethodGet, wantID: "req_resp_get_1"},
				{name: "delete", op: execution.OperationResponsesDelete, method: http.MethodDelete, wantID: "req_resp_del_1"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.Header().Set("Content-Type", "application/json")
						w.Header().Set("X-Request-Id", tc.wantID)
						if tc.method == http.MethodDelete {
							_, _ = io.WriteString(w, `{"id":"resp_1","object":"response","deleted":true}`)
							return
						}
						_, _ = io.WriteString(w, `{"id":"resp_1","object":"response","status":"completed","model":"gpt-4o","output":[]}`)
					}))
					defer server.Close()

					manager, resolved := newChannelManagerForTest(t, channel.OpenAI, server.URL)
					spec := freezeTestAttempt(execution.AttemptSpec{
						RequestID: "r-rl", AttemptID: "a-rl", Sequence: 1,
						ChannelID: string(channel.OpenAI), ClientProtocol: protocol.OpenAIResponses,
						Operation: tc.op, Method: tc.method, Path: "/v1/responses/resp_1",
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
	})

	t.Run("stream_200_chat_and_responses", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name           string
			clientProtocol protocol.Protocol
			operation      execution.Operation
			path           string
			body           string
			sse            string
			headers        http.Header
			wantID         string
		}{
			{
				name: "chat_x_request_id", clientProtocol: protocol.OpenAICompletions,
				operation: execution.OperationChatCompletion, path: "/v1/chat/completions",
				body:    `{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"hi"}]}`,
				sse:     "data: {\"id\":\"chatcmpl-1\",\"object\":\"chat.completion.chunk\",\"model\":\"gpt-4o\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n",
				headers: http.Header{"X-Request-Id": {"req_stream_chat"}, "Cf-Ray": {"9a1b2c3d-SIN"}},
				wantID:  "req_stream_chat",
			},
			{
				name: "chat_cf_ray_fallback", clientProtocol: protocol.OpenAICompletions,
				operation: execution.OperationChatCompletion, path: "/v1/chat/completions",
				body:    `{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"hi"}]}`,
				sse:     "data: {\"id\":\"chatcmpl-1\",\"object\":\"chat.completion.chunk\",\"model\":\"gpt-4o\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n",
				headers: http.Header{"Cf-Ray": {"9a1b2c3d-stream-fb"}, "X-Client-Request-Id": {"client-ignored"}},
				wantID:  "9a1b2c3d-stream-fb",
			},
			{
				name: "responses_x_client_request_id_fallback", clientProtocol: protocol.OpenAIResponses,
				operation: execution.OperationResponsesCreate, path: "/v1/responses",
				body:    `{"model":"gpt-4o","stream":true,"input":"hi"}`,
				sse:     "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"object\":\"response\",\"status\":\"completed\",\"model\":\"gpt-4o\",\"output\":[],\"usage\":{\"input_tokens\":1,\"output_tokens\":1,\"total_tokens\":2}}}\n\n",
				headers: http.Header{"X-Client-Request-Id": {"client-resp-fb"}},
				wantID:  "client-resp-fb",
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
					_, _ = io.WriteString(w, tc.sse)
				}))
				defer server.Close()

				manager, resolved := newChannelManagerForTest(t, channel.OpenAI, server.URL)
				spec := freezeTestAttempt(execution.AttemptSpec{
					RequestID: "r-st", AttemptID: "a-st", Sequence: 1,
					ChannelID: string(channel.OpenAI), ClientProtocol: tc.clientProtocol,
					Operation: tc.operation, ClientModel: "gpt-4o", UpstreamModel: "gpt-4o",
					Method: http.MethodPost, Path: tc.path,
					Header:       http.Header{"Content-Type": {"application/json"}},
					Body:         []byte(tc.body),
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

	t.Run("embeddings_images_models_and_probes", func(t *testing.T) {
		t.Parallel()

		t.Run("embeddings_x_request_id_and_cf_ray", func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name    string
				headers http.Header
				wantID  string
			}{
				{name: "x_request_id", headers: http.Header{"X-Request-Id": {"req_emb_1"}, "Cf-Ray": {"ray-ignored"}}, wantID: "req_emb_1"},
				{name: "cf_ray_fallback", headers: http.Header{"Cf-Ray": {"9a1b2c3d-emb-SIN"}}, wantID: "9a1b2c3d-emb-SIN"},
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
						_, _ = io.WriteString(w, `{"object":"list","model":"text-embedding-3-small","data":[{"object":"embedding","index":0,"embedding":[0.1,0.2]}],"usage":{"prompt_tokens":1,"total_tokens":1}}`)
					}))
					defer server.Close()

					manager, resolved := newChannelManagerForTest(t, channel.OpenAI, server.URL)
					spec := freezeTestAttempt(execution.AttemptSpec{
						RequestID: "r-emb", AttemptID: "a-emb", Sequence: 1,
						ChannelID: string(channel.OpenAI), ClientProtocol: protocol.OpenAIEmbeddings,
						Operation: execution.OperationEmbeddingsCreate, ClientModel: "text-embedding-3-small", UpstreamModel: "text-embedding-3-small",
						Method: http.MethodPost, Path: "/v1/embeddings",
						Header:       http.Header{"Content-Type": {"application/json"}},
						Body:         []byte(`{"model":"text-embedding-3-small","input":"hi"}`),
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

		t.Run("images_generate_x_request_id", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Request-Id", "req_img_gen_1")
				_, _ = io.WriteString(w, `{"created":1,"data":[{"b64_json":"AQID"}]}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.OpenAI, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-img", AttemptID: "a-img", Sequence: 1,
				ChannelID: string(channel.OpenAI), ClientProtocol: protocol.OpenAIImages,
				Operation: execution.OperationImagesGenerate, ClientModel: "gpt-image-1", UpstreamModel: "gpt-image-1",
				Method: http.MethodPost, Path: "/v1/images/generations",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"gpt-image-1","prompt":"hello"}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			result := manager.Execute(context.Background(), spec)
			if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
				t.Fatalf("result = %+v err=%v", result, err)
			}
			if result.UpstreamRequestID != "req_img_gen_1" {
				t.Fatalf("UpstreamRequestID = %q, want req_img_gen_1", result.UpstreamRequestID)
			}
		})

		t.Run("list_models_cf_ray", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Cf-Ray", "9a1b2c3d-models")
				_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"gpt-4o","object":"model"}]}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.OpenAI, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-lm", AttemptID: "a-lm", Sequence: 1,
				ChannelID: string(channel.OpenAI), ClientProtocol: protocol.OpenAICompletions,
				Operation: execution.OperationListModels,
				Method:    http.MethodGet, Path: "/v1/models",
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			result := manager.Execute(context.Background(), spec)
			if err := result.Validate(); err != nil || result.Error != nil || result.StatusCode != http.StatusOK {
				t.Fatalf("result = %+v err=%v", result, err)
			}
			if result.UpstreamRequestID != "9a1b2c3d-models" {
				t.Fatalf("UpstreamRequestID = %q, want 9a1b2c3d-models", result.UpstreamRequestID)
			}
		})

		t.Run("probes_extract_primary_and_fallback_headers", func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name           string
				clientProtocol protocol.Protocol
				headerName     string
				headerVal      string
				responseBody   string
				wantID         string
			}{
				{
					name: "completions_x_request_id", clientProtocol: protocol.OpenAICompletions,
					headerName: "X-Request-Id", headerVal: "req_probe_chat",
					responseBody: `{"id":"chatcmpl-probe","object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`,
					wantID:       "req_probe_chat",
				},
				{
					name: "responses_cf_ray", clientProtocol: protocol.OpenAIResponses,
					headerName: "Cf-Ray", headerVal: "9a1b2c3d-probe-resp",
					responseBody: `{"id":"resp_probe","object":"response","status":"completed","model":"gpt-4o","output":[],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`,
					wantID:       "9a1b2c3d-probe-resp",
				},
				{
					name: "embeddings_client_request_id", clientProtocol: protocol.OpenAIEmbeddings,
					headerName: "X-Client-Request-Id", headerVal: "client-probe-emb",
					responseBody: `{"object":"list","model":"text-embedding-3-small","data":[{"object":"embedding","index":0,"embedding":[0.1]}],"usage":{"prompt_tokens":1,"total_tokens":1}}`,
					wantID:       "client-probe-emb",
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.Header().Set("Content-Type", "application/json")
						w.Header().Set(tc.headerName, tc.headerVal)
						_, _ = io.WriteString(w, tc.responseBody)
					}))
					defer server.Close()

					manager, resolved := newChannelManagerForTest(t, channel.OpenAI, server.URL)
					spec := freezeTestAttempt(execution.AttemptSpec{
						RequestID: "r-pr", AttemptID: "a-pr", Sequence: 1,
						ChannelID: string(channel.OpenAI), ClientProtocol: tc.clientProtocol,
						Operation: execution.OperationProbe, ClientModel: "gpt-4o", UpstreamModel: "gpt-4o",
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

		t.Run("non_stream_429_x_request_id", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Request-Id", "req_err_429")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = io.WriteString(w, `{"error":{"code":"rate_limit_exceeded","message":"rate limit","type":"requests"}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.OpenAI, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-429", AttemptID: "a-429", Sequence: 1,
				ChannelID: string(channel.OpenAI), ClientProtocol: protocol.OpenAICompletions,
				Operation: execution.OperationChatCompletion, ClientModel: "gpt-4o", UpstreamModel: "gpt-4o",
				Method: http.MethodPost, Path: "/v1/chat/completions",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			result := manager.Execute(context.Background(), spec)
			if err := result.Validate(); err != nil {
				t.Fatalf("validate: %v", err)
			}
			if result.UpstreamRequestID != "req_err_429" || result.Error == nil || result.Error.RequestID != "req_err_429" {
				t.Fatalf("result = %+v", result)
			}
		})

		t.Run("non_stream_502_cf_ray_ignores_error_body_id", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Cf-Ray", "9a1b2c3d-edge-502")
				w.WriteHeader(http.StatusBadGateway)
				_, _ = io.WriteString(w, `{"id":"must-ignore-non-2xx-body","error":{"message":"bad gateway"}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.OpenAI, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-502", AttemptID: "a-502", Sequence: 1,
				ChannelID: string(channel.OpenAI), ClientProtocol: protocol.OpenAICompletions,
				Operation: execution.OperationChatCompletion, ClientModel: "gpt-4o", UpstreamModel: "gpt-4o",
				Method: http.MethodPost, Path: "/v1/chat/completions",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			result := manager.Execute(context.Background(), spec)
			if err := result.Validate(); err != nil {
				t.Fatalf("validate: %v", err)
			}
			if result.UpstreamRequestID != "9a1b2c3d-edge-502" || result.Error == nil || result.Error.RequestID != "9a1b2c3d-edge-502" {
				t.Fatalf("result = %+v", result)
			}
		})

		t.Run("non_stream_400_client_request_id_fallback", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Client-Request-Id", "client-err-400")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"code":"invalid_request","message":"bad param","type":"invalid_request_error"}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.OpenAI, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-400", AttemptID: "a-400", Sequence: 1,
				ChannelID: string(channel.OpenAI), ClientProtocol: protocol.OpenAICompletions,
				Operation: execution.OperationChatCompletion, ClientModel: "gpt-4o", UpstreamModel: "gpt-4o",
				Method: http.MethodPost, Path: "/v1/chat/completions",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`),
				TargetConfig: resolved.TargetConfig,
				Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
			})
			result := manager.Execute(context.Background(), spec)
			if err := result.Validate(); err != nil {
				t.Fatalf("validate: %v", err)
			}
			if result.UpstreamRequestID != "client-err-400" || result.Error == nil || result.Error.RequestID != "client-err-400" {
				t.Fatalf("result = %+v", result)
			}
		})

		t.Run("stream_429_and_502", func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name       string
				status     int
				headerName string
				headerVal  string
			}{
				{name: "429_x_request_id", status: http.StatusTooManyRequests, headerName: "X-Request-Id", headerVal: "req_stream_429"},
				{name: "502_cf_ray", status: http.StatusBadGateway, headerName: "Cf-Ray", headerVal: "9a1b2c3d-stream-502"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						w.Header().Set("Content-Type", "application/json")
						w.Header().Set(tc.headerName, tc.headerVal)
						w.WriteHeader(tc.status)
						_, _ = io.WriteString(w, `{"error":{"message":"upstream failure"}}`)
					}))
					defer server.Close()

					manager, resolved := newChannelManagerForTest(t, channel.OpenAI, server.URL)
					spec := freezeTestAttempt(execution.AttemptSpec{
						RequestID: "r-se", AttemptID: "a-se", Sequence: 1,
						ChannelID: string(channel.OpenAI), ClientProtocol: protocol.OpenAICompletions,
						Operation: execution.OperationChatCompletion, ClientModel: "gpt-4o", UpstreamModel: "gpt-4o",
						Method: http.MethodPost, Path: "/v1/chat/completions",
						Header:       http.Header{"Content-Type": {"application/json"}},
						Body:         []byte(`{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"hi"}]}`),
						TargetConfig: resolved.TargetConfig,
						Credential:   execution.NewCredentialSnapshot(1, 1, 1, []byte(`{"api_key":"`+testAPIKey+`"}`)),
					})
					result := manager.ExecuteStream(context.Background(), spec, func(execution.StreamEvent) error { return nil })
					if err := result.Validate(); err != nil {
						t.Fatalf("validate: %v", err)
					}
					if result.UpstreamRequestID != tc.headerVal || result.Error == nil || result.Error.RequestID != tc.headerVal {
						t.Fatalf("result = %+v, want %q", result, tc.headerVal)
					}
				})
			}
		})
	})

	t.Run("converted_routes_extract_openai_headers", func(t *testing.T) {
		t.Parallel()

		t.Run("anthropic_non_stream_x_request_id", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Request-Id", "req_conv_ant_1")
				_, _ = io.WriteString(w, `{"id":"resp_conv_1","object":"response","status":"completed","model":"gpt-4o","output":[{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.OpenAI, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-ac", AttemptID: "a-ac", Sequence: 1,
				ChannelID: string(channel.OpenAI), ClientProtocol: protocol.Anthropic,
				Operation: execution.OperationChatCompletion, ClientModel: "public-model", UpstreamModel: "gpt-4o",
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
			if result.UpstreamRequestID != "req_conv_ant_1" {
				t.Fatalf("UpstreamRequestID = %q, want req_conv_ant_1", result.UpstreamRequestID)
			}
		})

		t.Run("anthropic_stream_cf_ray", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("Cf-Ray", "9a1b2c3d-conv-ant-stream")
				_, _ = io.WriteString(w, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_1\",\"object\":\"response\",\"status\":\"in_progress\",\"model\":\"gpt-4o\",\"output\":[]}}\n\nevent: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"item_id\":\"msg_1\",\"output_index\":0,\"content_index\":0,\"delta\":\"ok\"}\n\nevent: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"object\":\"response\",\"status\":\"completed\",\"model\":\"gpt-4o\",\"output\":[{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"status\":\"completed\",\"content\":[{\"type\":\"output_text\",\"text\":\"ok\"}]}],\"usage\":{\"input_tokens\":1,\"output_tokens\":1,\"total_tokens\":2}}}\n\n")
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.OpenAI, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-acs", AttemptID: "a-acs", Sequence: 1,
				ChannelID: string(channel.OpenAI), ClientProtocol: protocol.Anthropic,
				Operation: execution.OperationChatCompletion, ClientModel: "public-model", UpstreamModel: "gpt-4o",
				Method: http.MethodPost, Path: "/v1/messages",
				Header:       http.Header{"Content-Type": {"application/json"}},
				Body:         []byte(`{"model":"public-model","max_tokens":16,"stream":true,"messages":[{"role":"user","content":"hi"}]}`),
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
			if ready.UpstreamRequestID != "9a1b2c3d-conv-ant-stream" || result.UpstreamRequestID != "9a1b2c3d-conv-ant-stream" {
				t.Fatalf("ready/result IDs = %q/%q, want 9a1b2c3d-conv-ant-stream", ready.UpstreamRequestID, result.UpstreamRequestID)
			}
		})

		t.Run("gemini_non_stream_x_request_id", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Request-Id", "req_conv_gem_1")
				_, _ = io.WriteString(w, `{"id":"resp_gem_1","object":"response","status":"completed","model":"gpt-4o","output":[{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`)
			}))
			defer server.Close()

			manager, resolved := newChannelManagerForTest(t, channel.OpenAI, server.URL)
			spec := freezeTestAttempt(execution.AttemptSpec{
				RequestID: "r-gc", AttemptID: "a-gc", Sequence: 1,
				ChannelID: string(channel.OpenAI), ClientProtocol: protocol.Gemini,
				Operation: execution.OperationChatCompletion, ClientModel: "public-model", UpstreamModel: "gpt-4o",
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
			if result.UpstreamRequestID != "req_conv_gem_1" {
				t.Fatalf("UpstreamRequestID = %q, want req_conv_gem_1", result.UpstreamRequestID)
			}
		})
	})
}
