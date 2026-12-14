package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"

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

func TestDeepSeekRetryPersistsUpstreamRequestIDInRequestLogAttempts(t *testing.T) {
	db, err := storage.Open(pgtest.NewDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	const wantPrimaryID = "36d8d5b920ea8526a0023574a239c527"
	const wantFallbackID = "15350483156040155116"
	var calls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			w.Header().Set("Eo-Log-Uuid", wantFallbackID)
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"message":"rate limit","type":"rate_limit_error","code":"rate_limit_error"}}`)
			return
		}
		w.Header().Set("X-Ds-Trace-Id", wantPrimaryID)
		w.Header().Set("Eo-Log-Uuid", "11929163219867470705")
		_, _ = io.WriteString(w, `{"id":"e8c22e4d-19d9-4f6e-b917-c411f6d14a73","object":"chat.completion","created":1,"model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	defer upstream.Close()

	service := encryptiontest.Service(t, "deepseek-e2e-log-key")
	channels := channel.NewRegistry()
	runtime, err := bifrost.NewRuntime(t.Context(), channels)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Shutdown()

	params := []byte(`{"base_url":"` + upstream.URL + `"}`)
	input := state.CompileInput{
		ChannelRegistry: channels,
		Groups: []state.GroupConfig{{
			ID: 1, Name: "DeepSeek", ConnectionType: "api_key", ChannelID: channel.DeepSeek,
			Params: params, Models: []state.ModelConfig{{ID: "deepseek-flash", Alias: "deepseek-flash"}}, Enabled: true,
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
		testCredentialEntry(t, service, 1, 1, "deepseek-key-1"),
		testCredentialEntry(t, service, 2, 1, "deepseek-key-2"),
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

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}]}`))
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
	if len(attempts) != 2 {
		t.Fatalf("attempts = %d (%+v), want 2", len(attempts), attempts)
	}
	if attempts[0].StatusCode != http.StatusTooManyRequests || attempts[0].UpstreamRequestID != wantFallbackID {
		t.Fatalf("attempt 1 = %+v, want status=429 upstream_request_id=%s", attempts[0], wantFallbackID)
	}
	if attempts[1].StatusCode != http.StatusOK || attempts[1].UpstreamRequestID != wantPrimaryID {
		t.Fatalf("attempt 2 = %+v, want status=200 upstream_request_id=%s", attempts[1], wantPrimaryID)
	}
}
