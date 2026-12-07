package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"gpt-load/internal/channel"
	"gpt-load/internal/dialect"
	"gpt-load/internal/execution/bifrost"
	"gpt-load/internal/health"
	"gpt-load/internal/platform/redact"
	"gpt-load/internal/requestlog"
	"gpt-load/internal/state"
	"gpt-load/internal/storage"
	"gpt-load/internal/storage/models"
	"gpt-load/internal/testutil/encryptiontest"
	"gpt-load/internal/testutil/pgtest"
)

func TestOpenAIRetryPersistsUpstreamRequestIDInRequestLogAttempts(t *testing.T) {
	db, err := storage.Open(pgtest.NewDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	const wantPrimaryID = "req_openai_retry_200"
	const wantAttempt1Ray = "9a1b2c3d4e5f6789-SIN"
	var calls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			w.Header().Set("Cf-Ray", wantAttempt1Ray)
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"message":"rate limit"}}`)
			return
		}
		w.Header().Set("X-Request-Id", wantPrimaryID)
		w.Header().Set("Cf-Ray", "9a1b2c3d4e5f6790-SIN")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-retry-200","object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	defer upstream.Close()

	service := encryptiontest.Service(t, "openai-e2e-log-key")
	channels := channel.NewRegistry()
	runtime, err := bifrost.NewRuntime(t.Context(), channels)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Shutdown()

	params, err := json.Marshal(map[string]string{"base_url": upstream.URL})
	if err != nil {
		t.Fatal(err)
	}
	input := state.CompileInput{
		ChannelRegistry: channels,
		Groups: []state.GroupConfig{{
			ID: 1, Name: "OpenAI", ConnectionType: "api_key", ChannelID: channel.OpenAI,
			Params: params, Models: []state.ModelConfig{{ID: "gpt-4o", Alias: "gpt-4o"}}, Enabled: true,
		}},
		Credentials: []state.CredentialConfig{
			testCredentialConfig(1, 1),
			testCredentialConfig(2, 1),
		},
		AccessKeys: []state.AccessKeyConfig{{
			ID: 1, Name: "client", KeyHash: service.Hash("gl-client"), Status: state.AccessKeyStatusActive,
		}},
	}
	manager := state.NewManager()
	if _, err := manager.Publish(input); err != nil {
		t.Fatal(err)
	}
	manager.Current().Settings.RetryCount = 1
	credRegistry := state.NewCredentialRegistry()
	if err := credRegistry.ReplaceCredentials([]state.CredentialEntry{
		testCredentialEntry(t, service, 1, 1, "openai-key-1"),
		testCredentialEntry(t, service, 2, 1, "openai-key-2"),
	}); err != nil {
		t.Fatal(err)
	}
	logService := requestlog.NewService(db, redact.New(), recoveryRetentionPolicy{})
	if err := logService.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = logService.Stop(context.Background()) }()

	h := NewHandler(
		manager,
		credRegistry,
		service,
		NewExecutionForwarder(runtime),
		dialect.NewSet(dialect.NewOpenAI()),
		health.NewStatsStore(),
		health.NewMutationCoordinator(),
		nil,
		logService,
		nil,
		newTestSharedState(t, credRegistry),
	)
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	bindGatewayRoutesForTest(t, engine, h)

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Authorization", "Bearer gl-client")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cf-Ray") != "" {
		t.Fatalf("response leaked Cf-Ray header: %#v", rec.Header())
	}
	if rec.Header().Get("X-Request-Id") != wantPrimaryID {
		t.Fatalf("X-Request-Id = %q, want %q", rec.Header().Get("X-Request-Id"), wantPrimaryID)
	}
	if err := logService.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}

	var attempts []models.RequestLogAttempt
	if err := db.Order("sequence ASC").Find(&attempts).Error; err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 2 {
		t.Fatalf("attempts = %d (%+v), want 2", len(attempts), attempts)
	}
	if attempts[0].StatusCode != http.StatusTooManyRequests || attempts[0].UpstreamRequestID != wantAttempt1Ray {
		t.Fatalf("attempt 1 = %+v, want status=429 upstream_request_id=%s", attempts[0], wantAttempt1Ray)
	}
	if attempts[1].StatusCode != http.StatusOK || attempts[1].UpstreamRequestID != wantPrimaryID {
		t.Fatalf("attempt 2 = %+v, want status=200 upstream_request_id=%s", attempts[1], wantPrimaryID)
	}
}

func TestOpenAIWebsocketExtractsHandshakeIDOnRejectionAndFirstTurnOnly(t *testing.T) {
	t.Run("handshake_502_records_cf_ray", func(t *testing.T) {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cf-Ray", "9a1b2c3d-ws-502")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, `{"error":{"message":"bad gateway"}}`)
		}))
		defer upstream.Close()

		h, engine, _ := websocketTestHandler(t, upstream.URL, channel.OpenAI)
		h.manager.Current().Settings.RetryCount = 0
		sink := &recordingRequestLogSink{}
		h.requestLogSink = sink
		server := httptest.NewServer(engine)
		defer server.Close()

		conn := dialGatewayWebsocket(t, server.URL)
		defer conn.Close()
		if err := conn.WriteJSON(map[string]any{"type": "response.create", "model": "public", "input": "hello"}); err != nil {
			t.Fatal(err)
		}
		var event map[string]any
		if err := conn.ReadJSON(&event); err != nil {
			t.Fatal(err)
		}
		logs := waitWebsocketLogs(t, sink, 1)
		if len(logs[0].Attempts) != 1 || logs[0].Attempts[0].UpstreamRequestID != "9a1b2c3d-ws-502" {
			t.Fatalf("attempts = %+v, want 9a1b2c3d-ws-502", logs[0].Attempts)
		}
	})

	t.Run("handshake_429_records_x_request_id", func(t *testing.T) {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Request-Id", "req_ws_reject_429")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"message":"rate limited"}}`)
		}))
		defer upstream.Close()

		h, engine, _ := websocketTestHandler(t, upstream.URL, channel.OpenAI)
		h.manager.Current().Settings.RetryCount = 0
		sink := &recordingRequestLogSink{}
		h.requestLogSink = sink
		server := httptest.NewServer(engine)
		defer server.Close()

		conn := dialGatewayWebsocket(t, server.URL)
		defer conn.Close()
		if err := conn.WriteJSON(map[string]any{"type": "response.create", "model": "public", "input": "hello"}); err != nil {
			t.Fatal(err)
		}
		var event map[string]any
		if err := conn.ReadJSON(&event); err != nil {
			t.Fatal(err)
		}
		logs := waitWebsocketLogs(t, sink, 1)
		if len(logs[0].Attempts) != 1 || logs[0].Attempts[0].UpstreamRequestID != "req_ws_reject_429" {
			t.Fatalf("attempts = %+v, want req_ws_reject_429", logs[0].Attempts)
		}
	})

	t.Run("first_turn_records_handshake_id_and_second_turn_is_isolated", func(t *testing.T) {
		var turns atomic.Int64
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			respHeaders := http.Header{"X-Request-Id": {"req_ws_handshake_1"}}
			conn, err := (&websocket.Upgrader{}).Upgrade(w, r, respHeaders)
			if err != nil {
				return
			}
			defer conn.Close()
			for {
				if _, _, err := conn.ReadMessage(); err != nil {
					return
				}
				n := turns.Add(1)
				id := "resp_ws_1"
				if n > 1 {
					id = "resp_ws_2"
				}
				_ = conn.WriteMessage(websocket.TextMessage, websocketCompleted(id, ""))
			}
		}))
		defer upstream.Close()

		h, engine, _ := websocketTestHandler(t, upstream.URL, channel.OpenAI)
		sink := &recordingRequestLogSink{}
		h.requestLogSink = sink
		server := httptest.NewServer(engine)
		defer server.Close()

		conn := dialGatewayWebsocket(t, server.URL)
		defer conn.Close()
		for _, prompt := range []string{"turn 1", "turn 2"} {
			if err := conn.WriteJSON(map[string]any{"type": "response.create", "model": "public", "input": prompt}); err != nil {
				t.Fatal(err)
			}
			var event struct {
				Type string `json:"type"`
			}
			if err := conn.ReadJSON(&event); err != nil {
				t.Fatal(err)
			}
			if event.Type != "response.completed" {
				t.Fatalf("event = %+v", event)
			}
		}
		logs := waitWebsocketLogs(t, sink, 2)
		if len(logs[0].Attempts) != 1 || logs[0].Attempts[0].UpstreamRequestID != "req_ws_handshake_1" {
			t.Fatalf("turn 1 attempts = %+v, want req_ws_handshake_1", logs[0].Attempts)
		}
		if len(logs[1].Attempts) != 1 || logs[1].Attempts[0].UpstreamRequestID != "" {
			t.Fatalf("turn 2 attempts = %+v, want empty UpstreamRequestID", logs[1].Attempts)
		}
	})

	t.Run("first_turn_falls_back_to_cf_ray_when_x_request_id_absent", func(t *testing.T) {
		var turns atomic.Int64
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			respHeaders := http.Header{"Cf-Ray": {"9a1b2c3d-ws-101"}}
			conn, err := (&websocket.Upgrader{}).Upgrade(w, r, respHeaders)
			if err != nil {
				return
			}
			defer conn.Close()
			for {
				if _, _, err := conn.ReadMessage(); err != nil {
					return
				}
				n := turns.Add(1)
				id := "resp_ws_cf_1"
				if n > 1 {
					id = "resp_ws_cf_2"
				}
				_ = conn.WriteMessage(websocket.TextMessage, websocketCompleted(id, ""))
			}
		}))
		defer upstream.Close()

		h, engine, _ := websocketTestHandler(t, upstream.URL, channel.OpenAI)
		sink := &recordingRequestLogSink{}
		h.requestLogSink = sink
		server := httptest.NewServer(engine)
		defer server.Close()

		conn := dialGatewayWebsocket(t, server.URL)
		defer conn.Close()
		for _, prompt := range []string{"turn 1", "turn 2"} {
			if err := conn.WriteJSON(map[string]any{"type": "response.create", "model": "public", "input": prompt}); err != nil {
				t.Fatal(err)
			}
			var event struct {
				Type string `json:"type"`
			}
			if err := conn.ReadJSON(&event); err != nil {
				t.Fatal(err)
			}
			if event.Type != "response.completed" {
				t.Fatalf("event = %+v", event)
			}
		}
		logs := waitWebsocketLogs(t, sink, 2)
		if len(logs[0].Attempts) != 1 || logs[0].Attempts[0].UpstreamRequestID != "9a1b2c3d-ws-101" {
			t.Fatalf("turn 1 attempts = %+v, want 9a1b2c3d-ws-101", logs[0].Attempts)
		}
		if len(logs[1].Attempts) != 1 || logs[1].Attempts[0].UpstreamRequestID != "" {
			t.Fatalf("turn 2 attempts = %+v, want empty UpstreamRequestID", logs[1].Attempts)
		}
	})
}
