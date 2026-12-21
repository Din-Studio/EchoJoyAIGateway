package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"gpt-load/internal/channel"
	"gpt-load/internal/cluster"
	"gpt-load/internal/dialect"
	"gpt-load/internal/execution"
	"gpt-load/internal/health"
	"gpt-load/internal/state"
	"gpt-load/internal/testutil/clustertest"
	"gpt-load/internal/testutil/encryptiontest"
)

type kimiCodeTestHarness struct {
	engine       *gin.Engine
	handler      *Handler
	registry     *state.CredentialRegistry
	peerRegistry *state.CredentialRegistry
	sharedHealth *cluster.CredentialHealth
	peerHealth   *cluster.CredentialHealth
	now          time.Time
}

func newKimiCodeTestHarness(t *testing.T, baseURL string, keys ...string) *kimiCodeTestHarness {
	t.Helper()
	gin.SetMode(gin.TestMode)
	keyService := encryptiontest.Service(t, "kimi-code-cooldown-test-key")
	channelRegistry := channel.NewRegistry()
	manager := state.NewManager()

	credentialConfigs := make([]state.CredentialConfig, 0, len(keys))
	entries := make([]state.CredentialEntry, 0, len(keys))
	for index, apiKey := range keys {
		id := uint(index + 1)
		gen := uint64(index + 1)
		credentialConfigs = append(credentialConfigs, state.CredentialConfig{
			ID:                 id,
			GroupID:            1,
			Status:             state.CredentialStatusActive,
			Version:            1,
			IdentityGeneration: gen,
			Fingerprint:        fmt.Sprintf("kimi-cred-%d", id),
		})
		payload, err := json.Marshal(map[string]string{"api_key": apiKey})
		if err != nil {
			t.Fatal(err)
		}
		encrypted, err := keyService.Encrypt(string(payload))
		if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, state.CredentialEntry{
			ID:                 id,
			GroupID:            1,
			Version:            1,
			IdentityGeneration: gen,
			Fingerprint:        fmt.Sprintf("kimi-cred-%d", id),
			Status:             state.CredentialStatusActive,
			EncryptedValue:     encrypted,
		})
	}

	params, err := json.Marshal(map[string]string{"base_url": baseURL})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := manager.Publish(state.CompileInput{
		ChannelRegistry: channelRegistry,
		Groups: []state.GroupConfig{{
			ID:             1,
			Name:           "kimi-code",
			ChannelID:      channel.KimiCode,
			ConnectionType: "api_key",
			Params:         params,
			Models: []state.ModelConfig{
				{ID: "kimi-for-coding"},
				{ID: "k3"},
			},
			Enabled: true,
		}},
		Credentials: credentialConfigs,
		AccessKeys: []state.AccessKeyConfig{{
			ID:      1,
			Name:    "client",
			KeyHash: keyService.Hash("gl-client"),
			Status:  state.AccessKeyStatusActive,
		}},
	})
	if err != nil {
		t.Fatalf("Publish() error = %v", err)
	}
	if got := snapshot.Groups[1].HTTP429CredentialCooldown; got != 5*time.Hour {
		t.Fatalf("compiled GroupView.HTTP429CredentialCooldown = %s, want 5h", got)
	}
	if !snapshot.Groups[1].CalibrateHTTP429Cooldown {
		t.Fatal("compiled GroupView.CalibrateHTTP429Cooldown = false, want true")
	}

	registry := state.NewCredentialRegistry()
	if err := registry.ReplaceCredentials(entries); err != nil {
		t.Fatal(err)
	}
	peerRegistry := state.NewCredentialRegistry()
	if err := peerRegistry.ReplaceCredentials(entries); err != nil {
		t.Fatal(err)
	}

	server, client := clustertest.NewClient(t)
	peerClient := clustertest.Connect(t, server, "replica-b")
	shared := newTestSharedStateOn(client, registry)
	sharedHealth := shared.Health.(*cluster.CredentialHealth)
	peerHealth := cluster.NewCredentialHealth(peerClient, peerRegistry)

	dialects := dialect.NewSet(
		dialect.NewOpenAI(),
		dialect.NewOpenAIResponses(),
		dialect.NewAnthropic(),
		dialect.NewGemini(),
	)
	handler := NewHandler(
		manager,
		registry,
		keyService,
		newTestExecutionForwarder(t),
		dialects,
		health.NewStatsStore(),
		health.NewMutationCoordinator(),
		nil,
		nil,
		nil,
		shared,
	)
	now := time.Now().UTC().Truncate(time.Millisecond)
	handler.now = func() time.Time { return now }
	handler.limiter = &recordingAccessKeyRPMLimiter{}
	handler.requestLogSink = &recordingRequestLogSink{}

	engine := gin.New()
	bindGatewayRoutesForTest(t, engine, handler)
	return &kimiCodeTestHarness{
		engine:       engine,
		handler:      handler,
		registry:     registry,
		peerRegistry: peerRegistry,
		sharedHealth: sharedHealth,
		peerHealth:   peerHealth,
		now:          now,
	}
}

func waitForPeerCooldown(t *testing.T, registry *state.CredentialRegistry, id uint, want time.Time) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		got, _ := registry.CredentialCooldownUntil(id)
		if got.Equal(want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	got, _ := registry.CredentialCooldownUntil(id)
	t.Fatalf("peer replica credential %d cooldown = %s, want %s", id, got, want)
}

func TestKimiCodeHTTP429FailoverCredentialCooldownClusterSyncAndRestore(t *testing.T) {
	var (
		mu             sync.Mutex
		seenAuthByCall []string
		rateLimitedKey string
	)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/coding/v1/chat/completions" {
			t.Errorf("unexpected upstream path %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		auth := r.Header.Get("Authorization")
		mu.Lock()
		seenAuthByCall = append(seenAuthByCall, auth)
		if rateLimitedKey == "" {
			rateLimitedKey = auth
		}
		shouldReject := auth == rateLimitedKey
		mu.Unlock()
		if shouldReject {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"type":"rate_limit_error","code":"rate_limit_exceeded","message":"subscription quota exceeded"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"chatcmpl-kimi-1","object":"chat.completion","created":1700000000,"model":"kimi-for-coding","choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}}`))
	}))
	defer upstream.Close()

	harness := newKimiCodeTestHarness(t, upstream.URL+"/coding/v1", "sk-kimi-one", "sk-kimi-two")

	peerCtx, cancelPeer := context.WithCancel(t.Context())
	peerDone := make(chan struct{})
	go func() {
		defer close(peerDone)
		harness.peerHealth.Run(peerCtx)
	}()
	defer func() {
		cancelPeer()
		<-peerDone
	}()
	// Give peer subscriber a moment to attach before first mutation; Run also reconciles on subscribe.
	time.Sleep(50 * time.Millisecond)

	// 1. First request hits 429 on first selected key and fails over to the second key.
	req1 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"kimi-for-coding","messages":[{"role":"user","content":"hi"}]}`))
	req1.Header.Set("Authorization", "Bearer gl-client")
	req1.Header.Set("Content-Type", "application/json")
	resp1 := httptest.NewRecorder()
	harness.engine.ServeHTTP(resp1, req1)
	if resp1.Code != http.StatusOK {
		t.Fatalf("first request status = %d, want 200; body=%s", resp1.Code, resp1.Body.String())
	}

	mu.Lock()
	if len(seenAuthByCall) != 2 || seenAuthByCall[0] == seenAuthByCall[1] {
		t.Fatalf("expected failover across 2 keys, got calls=%v", seenAuthByCall)
	}
	limitedAuth := seenAuthByCall[0]
	healthyAuth := seenAuthByCall[1]
	mu.Unlock()

	limitedID := uint(1)
	if limitedAuth == "Bearer sk-kimi-two" {
		limitedID = 2
	}
	wantUntil := harness.now.Add(5 * time.Hour)

	// 2. Assert credential-wide 5h cooldown locally, in Redis, and on the peer replica via Pub/Sub.
	if gotUntil, ok := harness.registry.CredentialCooldownUntil(limitedID); !ok || !gotUntil.Equal(wantUntil) {
		t.Fatalf("local credential %d cooldown = %s (%t), want %s", limitedID, gotUntil, ok, wantUntil)
	}
	if modelCooldowns := harness.registry.ModelCooldowns(limitedID, harness.now); len(modelCooldowns) != 0 {
		t.Fatalf("expected credential cooldown without model-only entries, got %#v", modelCooldowns)
	}
	records, err := harness.sharedHealth.ReadHealth(t.Context(), []uint{limitedID})
	if err != nil {
		t.Fatalf("ReadHealth() error = %v", err)
	}
	if !records[limitedID].QuotaCooldownUntil.Equal(wantUntil) {
		t.Fatalf("Redis QuotaCooldownUntil = %s, want %s", records[limitedID].QuotaCooldownUntil, wantUntil)
	}
	waitForPeerCooldown(t, harness.peerRegistry, limitedID, wantUntil)

	// 3. Requesting a different model in the same group must skip the cooled credential.
	req2 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"k3","messages":[{"role":"user","content":"hi"}]}`))
	req2.Header.Set("Authorization", "Bearer gl-client")
	req2.Header.Set("Content-Type", "application/json")
	resp2 := httptest.NewRecorder()
	harness.engine.ServeHTTP(resp2, req2)
	if resp2.Code != http.StatusOK {
		t.Fatalf("second model request status = %d, want 200; body=%s", resp2.Code, resp2.Body.String())
	}
	mu.Lock()
	if len(seenAuthByCall) != 3 || seenAuthByCall[2] != healthyAuth {
		t.Fatalf("different model unexpectedly dispatched cooled key: calls=%v", seenAuthByCall)
	}
	mu.Unlock()

	// 4. Manual Restore clears cooldown immediately and rejects stale in-flight 429 mutations.
	staleRef, ok := harness.registry.CredentialRef(limitedID)
	if !ok {
		t.Fatalf("CredentialRef(%d) missing", limitedID)
	}
	if result, err := harness.sharedHealth.Restore(t.Context(), staleRef, true, true); err != nil || !result.Accepted {
		t.Fatalf("Restore() = %+v, %v", result, err)
	}
	if gotUntil, _ := harness.registry.CredentialCooldownUntil(limitedID); !gotUntil.IsZero() {
		t.Fatalf("local credential %d remained cooled after restore: %s", limitedID, gotUntil)
	}
	waitForPeerCooldown(t, harness.peerRegistry, limitedID, time.Time{})

	// Old in-flight 429 carrying pre-restore QuotaCooldownGeneration must be rejected.
	staleWrite, err := harness.sharedHealth.CooldownQuota(
		t.Context(),
		staleRef,
		"",
		harness.now.Add(5*time.Hour),
		harness.now.Add(time.Second),
	)
	if err != nil {
		t.Fatalf("stale CooldownQuota() error = %v", err)
	}
	if staleWrite.Accepted {
		t.Fatalf("stale in-flight 429 was accepted after restore: %+v", staleWrite)
	}
	if gotUntil, _ := harness.registry.CredentialCooldownUntil(limitedID); !gotUntil.IsZero() {
		t.Fatalf("stale in-flight 429 re-cooled credential %d: %s", limitedID, gotUntil)
	}

	// Verify restored credential is immediately eligible for scheduling again.
	eligible := false
	for _, candidate := range harness.registry.CollectCredentialCandidates([]uint{1}, nil, harness.now.Add(2*time.Second)) {
		if candidate.ID == limitedID {
			eligible = true
			break
		}
	}
	if !eligible {
		t.Fatalf("restored credential %d was not returned as a schedulable candidate", limitedID)
	}
}

func TestKimiCodeConvertedStreamingHTTP429FailsOverAndCoolsCredentialFor5Hours(t *testing.T) {
	protocols := []struct {
		name        string
		path        string
		headers     map[string]string
		body        string
		wantContain string
	}{
		{
			name:        "anthropic_messages_stream",
			path:        "/v1/messages",
			headers:     map[string]string{"x-api-key": "gl-client", "anthropic-version": "2023-06-01"},
			body:        `{"model":"kimi-for-coding","max_tokens":16,"stream":true,"messages":[{"role":"user","content":"hi"}]}`,
			wantContain: "hello",
		},
		{
			name:        "openai_responses_stream",
			path:        "/v1/responses",
			headers:     map[string]string{"Authorization": "Bearer gl-client"},
			body:        `{"model":"kimi-for-coding","input":"hi","stream":true}`,
			wantContain: "hello",
		},
		{
			name:        "gemini_stream",
			path:        "/v1beta/models/kimi-for-coding:streamGenerateContent?alt=sse",
			headers:     map[string]string{"x-goog-api-key": "gl-client"},
			body:        `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`,
			wantContain: "hello",
		},
	}

	for _, tc := range protocols {
		t.Run(tc.name, func(t *testing.T) {
			var (
				mu             sync.Mutex
				seenAuthByCall []string
				rateLimitedKey string
			)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				auth := r.Header.Get("Authorization")
				mu.Lock()
				seenAuthByCall = append(seenAuthByCall, auth)
				if rateLimitedKey == "" {
					rateLimitedKey = auth
				}
				shouldReject := auth == rateLimitedKey
				mu.Unlock()
				if shouldReject {
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Retry-After", "60")
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = w.Write([]byte(`{"error":{"type":"rate_limit_error","code":"rate_limit_exceeded","message":"rate limit exceeded"}}`))
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusOK)
				_, _ = fmt.Fprint(w,
					"data: {\"id\":\"chatcmpl-stream-1\",\"object\":\"chat.completion.chunk\",\"created\":1700000000,\"model\":\"kimi-for-coding\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hello\"},\"finish_reason\":null}]}\n\n"+
						"data: {\"id\":\"chatcmpl-stream-1\",\"object\":\"chat.completion.chunk\",\"created\":1700000000,\"model\":\"kimi-for-coding\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":1,\"total_tokens\":4}}\n\n"+
						"data: [DONE]\n\n",
				)
			}))
			defer upstream.Close()

			harness := newKimiCodeTestHarness(t, upstream.URL+"/coding/v1", "sk-kimi-one", "sk-kimi-two")
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			for name, value := range tc.headers {
				req.Header.Set(name, value)
			}
			resp := httptest.NewRecorder()
			harness.engine.ServeHTTP(resp, req)
			if resp.Code != http.StatusOK {
				t.Fatalf("%s status = %d, want 200; body=%s", tc.name, resp.Code, resp.Body.String())
			}
			if !strings.Contains(resp.Body.String(), tc.wantContain) {
				t.Fatalf("%s stream body missing %q: %s", tc.name, tc.wantContain, resp.Body.String())
			}

			mu.Lock()
			if len(seenAuthByCall) != 2 || seenAuthByCall[0] == seenAuthByCall[1] {
				t.Fatalf("%s expected failover across 2 keys, got calls=%v", tc.name, seenAuthByCall)
			}
			limitedAuth := seenAuthByCall[0]
			mu.Unlock()

			limitedID := uint(1)
			if limitedAuth == "Bearer sk-kimi-two" {
				limitedID = 2
			}
			wantUntil := harness.now.Add(5 * time.Hour)
			if gotUntil, ok := harness.registry.CredentialCooldownUntil(limitedID); !ok || !gotUntil.Equal(wantUntil) {
				t.Fatalf("%s credential %d cooldown = %s (%t), want %s", tc.name, limitedID, gotUntil, ok, wantUntil)
			}
		})
	}
}

func TestKimiCodeClientCancelAfterUpstream429PersistsCredentialCooldown(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	forwarder := &scriptedForwarder{
		results: []UpstreamResult{{
			StatusCode:     http.StatusTooManyRequests,
			Header:         http.Header{"Retry-After": {"60"}},
			Body:           []byte(`{"error":{"type":"rate_limit_error","code":"rate_limit_exceeded"}}`),
			RequestWritten: true,
			DispatchState:  execution.DispatchMaybeSent,
			ExecutionError: &execution.ErrorEvidence{
				Kind:       execution.ErrorKindHTTP,
				Hint:       execution.FailureHintRateLimited,
				StatusCode: http.StatusTooManyRequests,
				Code:       "rate_limit_exceeded",
			},
		}},
		onCall: func(int) { cancel() },
	}
	harness := newKimiCodeTestHarness(t, "https://api.kimi.com/coding/v1", "sk-kimi-one")
	harness.handler.forwarder = forwarder

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"kimi-for-coding","messages":[]}`)).WithContext(ctx)
	req.Header.Set("Authorization", "Bearer gl-client")
	resp := httptest.NewRecorder()
	harness.engine.ServeHTTP(resp, req)

	wantUntil := harness.now.Add(5 * time.Hour)
	if gotUntil, ok := harness.registry.CredentialCooldownUntil(1); !ok || !gotUntil.Equal(wantUntil) {
		t.Fatalf("canceled 429 credential cooldown = %s (%t), want %s", gotUntil, ok, wantUntil)
	}
}

type testQuotaCalibratorFunc func(ctx context.Context, input QuotaCooldownCalibrationInput)

func (fn testQuotaCalibratorFunc) CalibrateQuotaCooldown(ctx context.Context, input QuotaCooldownCalibrationInput) {
	fn(ctx, input)
}

func TestKimiCodeHTTP429TriggersAsyncCalibrationAndReplicatesShortenedResetTime(t *testing.T) {
	var (
		mu             sync.Mutex
		seenAuthByCall []string
		rateLimitedKey string
		gotInput       QuotaCooldownCalibrationInput
	)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		mu.Lock()
		seenAuthByCall = append(seenAuthByCall, auth)
		if rateLimitedKey == "" {
			rateLimitedKey = auth
		}
		shouldReject := auth == rateLimitedKey
		mu.Unlock()
		if shouldReject {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"You've reached your 5-hour usage limit. Your quota will reset when the current 5-hour window ends. To continue now, purchase extra usage or upgrade your plan: https://www.kimi.com/settings/subscription?tab=quota","type":"exceeded_current_quota_error"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"chatcmpl-kimi-cal","object":"chat.completion","created":1700000000,"model":"kimi-for-coding","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":1,"total_tokens":6}}`))
	}))
	defer upstream.Close()

	harness := newKimiCodeTestHarness(t, upstream.URL+"/coding/v1", "sk-kimi-one", "sk-kimi-two")
	calibratedUntil := harness.now.Add(4*time.Hour + 21*time.Minute)
	harness.handler.SetQuotaCooldownCalibrator(testQuotaCalibratorFunc(func(ctx context.Context, input QuotaCooldownCalibrationInput) {
		mu.Lock()
		gotInput = input
		mu.Unlock()
		_, _ = harness.sharedHealth.CalibrateQuotaCooldown(ctx, input.Credential, calibratedUntil, input.AttemptNow)
	}))

	peerCtx, cancelPeer := context.WithCancel(t.Context())
	peerDone := make(chan struct{})
	go func() {
		defer close(peerDone)
		harness.peerHealth.Run(peerCtx)
	}()
	defer func() {
		cancelPeer()
		<-peerDone
	}()
	time.Sleep(50 * time.Millisecond)

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"kimi-for-coding","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Authorization", "Bearer gl-client")
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	harness.engine.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", resp.Code, resp.Body.String())
	}

	harness.handler.calibrationWG.Wait()

	mu.Lock()
	limitedAuth := seenAuthByCall[0]
	recorded := gotInput
	mu.Unlock()

	limitedID := uint(1)
	if limitedAuth == "Bearer sk-kimi-two" {
		limitedID = 2
	}
	if recorded.GroupID != 1 || recorded.Credential.ID != limitedID ||
		recorded.ErrorType != "exceeded_current_quota_error" || recorded.FallbackWait != time.Minute {
		t.Fatalf("unexpected calibration input: %+v", recorded)
	}
	if gotUntil, ok := harness.registry.CredentialCooldownUntil(limitedID); !ok || !gotUntil.Equal(calibratedUntil) {
		t.Fatalf("local credential %d cooldown = %s (%t), want %s", limitedID, gotUntil, ok, calibratedUntil)
	}
	records, err := harness.sharedHealth.ReadHealth(t.Context(), []uint{limitedID})
	if err != nil {
		t.Fatal(err)
	}
	if !records[limitedID].QuotaCooldownUntil.Equal(calibratedUntil) {
		t.Fatalf("Redis QuotaCooldownUntil = %s, want %s", records[limitedID].QuotaCooldownUntil, calibratedUntil)
	}
	waitForPeerCooldown(t, harness.peerRegistry, limitedID, calibratedUntil)
}
