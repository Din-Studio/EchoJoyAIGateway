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

	"gorm.io/gorm"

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

func setupGeminiGatewayTest(
	t *testing.T,
	upstreamURL string,
	retryCount int,
	dialects ...dialect.Dialect,
) (*gin.Engine, *requestlog.Service, interface{ Close() error }, *gorm.DB) {
	t.Helper()

	db, err := storage.Open(pgtest.NewDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}

	service := encryptiontest.Service(t, "gemini-e2e-log-key")
	channels := channel.NewRegistry()
	runtime, err := bifrost.NewRuntime(t.Context(), channels)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runtime.Shutdown)

	params, err := json.Marshal(map[string]string{"base_url": upstreamURL})
	if err != nil {
		t.Fatal(err)
	}
	input := state.CompileInput{
		ChannelRegistry: channels,
		Groups: []state.GroupConfig{{
			ID: 1, Name: "Gemini", ConnectionType: "api_key", ChannelID: channel.Gemini,
			Params: params, Models: []state.ModelConfig{{ID: "gemini-3.1-flash-lite", Alias: "gemini-3.1-flash-lite"}}, Enabled: true,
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
	manager.Current().Settings.RetryCount = retryCount
	credRegistry := state.NewCredentialRegistry()
	if err := credRegistry.ReplaceCredentials([]state.CredentialEntry{
		testCredentialEntry(t, service, 1, 1, "gemini-key-1"),
		testCredentialEntry(t, service, 2, 1, "gemini-key-2"),
	}); err != nil {
		t.Fatal(err)
	}
	logService := requestlog.NewService(db, redact.New(), recoveryRetentionPolicy{})
	if err := logService.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logService.Stop(context.Background()) })

	h := NewHandler(
		manager,
		credRegistry,
		service,
		NewExecutionForwarder(runtime),
		dialect.NewSet(dialects...),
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
	return engine, logService, pool, db
}

func TestGeminiRetryPersistsUpstreamRequestIDInRequestLogAttempts(t *testing.T) {
	const wantResponseID = "gem_retry_resp_200"
	var calls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			w.Header().Set("X-Goog-Request-Id", "goog-err-429")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"code":429,"message":"quota exceeded","status":"RESOURCE_EXHAUSTED"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":1,"totalTokenCount":6},"modelVersion":"gemini-3.1-flash-lite","responseId":"`+wantResponseID+`"}`)
	}))
	defer upstream.Close()

	engine, logService, pool, db := setupGeminiGatewayTest(t, upstream.URL, 1, dialect.NewGemini())
	defer pool.Close()

	req := httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-3.1-flash-lite:generateContent", strings.NewReader(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`))
	req.Header.Set("x-goog-api-key", "gl-client")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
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
	if attempts[0].StatusCode != http.StatusTooManyRequests || attempts[0].UpstreamRequestID != "goog-err-429" {
		t.Fatalf("attempt 1 = %+v, want status=429 upstream_request_id=goog-err-429", attempts[0])
	}
	if attempts[1].StatusCode != http.StatusOK || attempts[1].UpstreamRequestID != wantResponseID {
		t.Fatalf("attempt 2 = %+v, want status=200 upstream_request_id=%s", attempts[1], wantResponseID)
	}
}

func TestGeminiNativeStreamPersistsResponseIDInRequestLogAttempts(t *testing.T) {
	const wantResponseID = "gem_native_stream_persisted"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"ok\"}]},\"finishReason\":\"STOP\",\"index\":0}],\"usageMetadata\":{\"promptTokenCount\":5,\"candidatesTokenCount\":1,\"totalTokenCount\":6},\"modelVersion\":\"gemini-3.1-flash-lite\",\"responseId\":\""+wantResponseID+"\"}\n\n")
	}))
	defer upstream.Close()

	engine, logService, pool, db := setupGeminiGatewayTest(t, upstream.URL, 0, dialect.NewGemini())
	defer pool.Close()

	req := httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-3.1-flash-lite:streamGenerateContent?alt=sse", strings.NewReader(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`))
	req.Header.Set("x-goog-api-key", "gl-client")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if err := logService.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}

	var attempts []models.RequestLogAttempt
	if err := db.Order("sequence ASC").Find(&attempts).Error; err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 1 || attempts[0].StatusCode != http.StatusOK || attempts[0].UpstreamRequestID != wantResponseID {
		t.Fatalf("attempts = %+v, want 1 attempt with upstream_request_id=%s", attempts, wantResponseID)
	}
}

func TestGeminiConvertedResponsesStreamPersistsResponseIDInRequestLogAttempts(t *testing.T) {
	const wantResponseID = "gem_conv_resp_stream_persisted"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"ok\"}]},\"index\":0}],\"modelVersion\":\"gemini-3.1-flash-lite\",\"responseId\":\""+wantResponseID+"\"}\n\n")
		_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"\"}]},\"finishReason\":\"STOP\",\"index\":0}],\"usageMetadata\":{\"promptTokenCount\":5,\"candidatesTokenCount\":1,\"totalTokenCount\":6},\"modelVersion\":\"gemini-3.1-flash-lite\",\"responseId\":\""+wantResponseID+"\"}\n\n")
	}))
	defer upstream.Close()

	engine, logService, pool, db := setupGeminiGatewayTest(t, upstream.URL, 0, dialect.NewOpenAIResponses())
	defer pool.Close()

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gemini-3.1-flash-lite","input":"hi","stream":true,"store":false}`))
	req.Header.Set("Authorization", "Bearer gl-client")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if err := logService.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}

	var attempts []models.RequestLogAttempt
	if err := db.Order("sequence ASC").Find(&attempts).Error; err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 1 || attempts[0].StatusCode != http.StatusOK || attempts[0].UpstreamRequestID != wantResponseID {
		t.Fatalf("attempts = %+v, want 1 attempt with upstream_request_id=%s", attempts, wantResponseID)
	}
}
