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

func TestVolcengineRetryPersistsUpstreamRequestIDInRequestLogAttempts(t *testing.T) {
	db, err := storage.Open(pgtest.NewDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	const wantPrimaryID = "0217966235138143df9cb2113c39e36864453bb6f372e35e2ab23"
	var calls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			w.Header().Set("X-Client-Request-Id", "ark-client-429")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"code":"RateLimitExceeded","message":"rate limit"}}`)
			return
		}
		w.Header().Set("X-Request-Id", wantPrimaryID)
		w.Header().Set("X-Client-Request-Id", "ark-client-200")
		_, _ = io.WriteString(w, `{"id":"`+wantPrimaryID+`","object":"chat.completion","created":1,"model":"deepseek-v4-1-flash-economy-261017","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	defer upstream.Close()

	service := encryptiontest.Service(t, "volcengine-e2e-log-key")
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
			ID: 1, Name: "Volcengine", ConnectionType: "api_key", ChannelID: channel.Volcengine,
			Params: params, Models: []state.ModelConfig{{ID: "deepseek-v4-1-flash-economy-261017", Alias: "deepseek-v4-1-flash-economy-261017"}}, Enabled: true,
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
		testCredentialEntry(t, service, 1, 1, "volcengine-key-1"),
		testCredentialEntry(t, service, 2, 1, "volcengine-key-2"),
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

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"deepseek-v4-1-flash-economy-261017","messages":[{"role":"user","content":"hi"}]}`))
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
	if attempts[0].StatusCode != http.StatusTooManyRequests || attempts[0].UpstreamRequestID != "ark-client-429" {
		t.Fatalf("attempt 1 = %+v, want status=429 upstream_request_id=ark-client-429", attempts[0])
	}
	if attempts[1].StatusCode != http.StatusOK || attempts[1].UpstreamRequestID != wantPrimaryID {
		t.Fatalf("attempt 2 = %+v, want status=200 upstream_request_id=%s", attempts[1], wantPrimaryID)
	}
}
