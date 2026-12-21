package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gpt-load/internal/channel"
	"gpt-load/internal/channel/spec"
	app_errors "gpt-load/internal/platform/errors"
	"gpt-load/internal/storage/models"
	subscriptionruntime "gpt-load/internal/subscription/runtime"
)

func newKimiCodeFixture(t *testing.T, baseURL string) (serviceFixture, uint, uint) {
	t.Helper()
	fixture := newServiceFixture(t)
	fixture.service.observeSubscriptionAccount = func(
		ctx context.Context,
		channelID channel.ID,
		credential subscriptionruntime.Credential,
		target subscriptionruntime.Target,
	) (subscriptionruntime.Observation, error) {
		capability, ok := fixture.service.subscriptions.QuotaObservation(channelID)
		if !ok {
			return subscriptionruntime.Observation{}, app_errors.ErrValidation
		}
		return capability.Observe(ctx, credential, target)
	}
	params, err := json.Marshal(map[string]string{"base_url": baseURL})
	if err != nil {
		t.Fatal(err)
	}
	created, err := fixture.service.CreateGroup(t.Context(), GroupCreateRequest{
		Name:           stringPointer("kimi-code-observation"),
		ChannelID:      channel.KimiCode,
		ConnectionType: models.ConnectionTypeAPIKey,
		Params:         params,
		Models:         optionalGroupModels{Set: true, Values: []GroupModel{{ID: "k3.1-pro"}}},
		Credentials:    apiKeyEntries("sk-kimi-control-test"),
	})
	if err != nil {
		t.Fatalf("CreateGroup(kimi_code) error = %v", err)
	}
	var row models.Credential
	if err := fixture.db.Where("group_id = ?", created.GroupID).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	return fixture, created.GroupID, row.ID
}

func TestKimiCodeAPIKeyQuotaObservationRefreshCalibratesAndRecovers(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 21, 5, 3, 27, 0, time.UTC)
	resetFiveHourRaw := "2026-12-21T09:24:32.672657Z"
	wantResetFiveHour := time.Date(2026, time.December, 21, 9, 24, 33, 0, time.UTC)
	monthResetRaw := "2027-01-13T00:00:00Z"

	var recovered atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/coding/v1/usages" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer sk-kimi-control-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if recovered.Load() {
			_, _ = fmt.Fprintf(w,
				`{"limits":[{"window":{"duration":300,"timeUnit":"TIME_UNIT_MINUTE"},"detail":{"limit":"100","used":"0","remaining":"100","resetTime":"2026-12-21T14:24:33Z"}}],"usages":{"limit_5h":{"used_ratio":0,"reset_time":"2026-12-21T14:24:33Z"},"limit_month_total":{"used_ratio":0.406,"reset_time":%q},"limit_month_code":{"used_ratio":0.406,"reset_time":%q}}}`,
				monthResetRaw, monthResetRaw,
			)
			return
		}
		_, _ = fmt.Fprintf(w,
			`{"limits":[{"window":{"duration":300,"timeUnit":"TIME_UNIT_MINUTE"},"detail":{"limit":"100","used":"100","resetTime":%q}}],"usages":{"limit_5h":{"used_ratio":1,"reset_time":"2026-12-21T09:24:32Z"},"limit_month_total":{"used_ratio":0.406,"reset_time":%q},"limit_month_code":{"used_ratio":0.406,"reset_time":%q}}}`,
			resetFiveHourRaw, monthResetRaw, monthResetRaw,
		)
	}))
	defer upstream.Close()

	fixture, groupID, credentialID := newKimiCodeFixture(t, upstream.URL+"/coding/v1")
	current := now
	fixture.service.now = func() time.Time { return current }

	// Ordinary API-key channels must continue rejecting observation refresh and omitting Observation.
	openAIGroup, err := fixture.service.CreateGroup(t.Context(), GroupCreateRequest{
		Name:           stringPointer("ordinary-openai"),
		ChannelID:      channel.OpenAI,
		ConnectionType: models.ConnectionTypeAPIKey,
		Params:         json.RawMessage(`{}`),
		Models:         optionalGroupModels{Set: true, Values: []GroupModel{{ID: "gpt-4o"}}},
		Credentials:    apiKeyEntries("sk-openai-ordinary"),
	})
	if err != nil {
		t.Fatal(err)
	}
	var openAICred models.Credential
	if err := fixture.db.Where("group_id = ?", openAIGroup.GroupID).Take(&openAICred).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.service.RefreshCredentialObservation(t.Context(), openAIGroup.GroupID, openAICred.ID); !errors.Is(err, app_errors.ErrValidation) {
		t.Fatalf("RefreshCredentialObservation(openai) error = %v, want ErrValidation", err)
	}
	openAIList, err := fixture.service.ListGroupCredentials(t.Context(), openAIGroup.GroupID, CredentialCollectionQuery{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(openAIList.Items) != 1 || openAIList.Items[0].Observation != nil {
		t.Fatalf("ordinary api_key Observation = %#v, want nil", openAIList.Items)
	}

	// Kimi Code list/detail initially reports unavailable observation.
	initialList, err := fixture.service.ListGroupCredentials(t.Context(), groupID, CredentialCollectionQuery{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(initialList.Items) != 1 || initialList.Items[0].Observation == nil || initialList.Items[0].Observation.State != string(models.CredentialObservationUnavailable) {
		t.Fatalf("initial kimi_code Observation = %#v", initialList.Items)
	}

	// Put credential into 5h fallback cooldown (18:03:27), then run manual observation refresh.
	ref, ok := fixture.registry.CredentialRef(credentialID)
	if !ok {
		t.Fatal("CredentialRef missing")
	}
	if res, err := fixture.sharedHealth.CooldownQuota(t.Context(), ref, "", now.Add(5*time.Hour), now); err != nil || !res.Accepted {
		t.Fatalf("CooldownQuota() = %+v, %v", res, err)
	}

	refreshed, err := fixture.service.RefreshCredentialObservation(t.Context(), groupID, credentialID)
	if err != nil {
		t.Fatalf("RefreshCredentialObservation(kimi_code) error = %v", err)
	}
	if refreshed.State != string(models.CredentialObservationFresh) || refreshed.Snapshot == nil || len(refreshed.Snapshot.QuotaWindows) != 3 {
		t.Fatalf("refreshed observation = %#v", refreshed)
	}
	if got, _ := fixture.registry.CredentialCooldownUntil(credentialID); !got.Equal(wantResetFiveHour) {
		t.Fatalf("calibrated cooldown = %s, want %s", got, wantResetFiveHour)
	}
	records, err := fixture.sharedHealth.ReadHealth(t.Context(), []uint{credentialID})
	if err != nil {
		t.Fatal(err)
	}
	if !records[credentialID].QuotaCooldownUntil.Equal(wantResetFiveHour) {
		t.Fatalf("Redis QuotaCooldownUntil = %s, want %s", records[credentialID].QuotaCooldownUntil, wantResetFiveHour)
	}

	// List and Detail both expose the fresh 3-window observation.
	detail, err := fixture.service.GetCredentialDetail(t.Context(), groupID, credentialID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Observation.State != string(models.CredentialObservationFresh) || detail.Observation.Snapshot == nil || len(detail.Observation.Snapshot.QuotaWindows) != 3 {
		t.Fatalf("detail observation = %#v", detail.Observation)
	}
	afterList, err := fixture.service.ListGroupCredentials(t.Context(), groupID, CredentialCollectionQuery{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if afterList.Items[0].Observation == nil || afterList.Items[0].Observation.State != string(models.CredentialObservationFresh) {
		t.Fatalf("list observation = %#v", afterList.Items[0].Observation)
	}

	// Simulate quota recovery and refresh again -> cooldown must clear automatically.
	recovered.Store(true)
	current = now.Add(2 * time.Second)
	if _, err := fixture.service.RefreshCredentialObservation(t.Context(), groupID, credentialID); err != nil {
		t.Fatalf("recovery RefreshCredentialObservation() error = %v", err)
	}
	if got, _ := fixture.registry.CredentialCooldownUntil(credentialID); !got.IsZero() {
		t.Fatalf("cooldown remained active after recovery: %s", got)
	}
}

func TestKimiCodeCalibrateQuotaCooldownScenarios(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 21, 5, 3, 27, 0, time.UTC)

	t.Run("monthly exhaustion extends cooldown and clamps to 30d TTL", func(t *testing.T) {
		t.Parallel()
		farFuture := now.Add(45 * 24 * time.Hour).Format(time.RFC3339)
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w,
				`{"usages":{"limit_5h":{"used_ratio":1,"reset_time":%q},"limit_month_total":{"used_ratio":1,"reset_time":%q},"limit_month_code":{"used_ratio":0.5,"reset_time":%q}}}`,
				now.Add(4*time.Hour).Format(time.RFC3339), farFuture, farFuture,
			)
		}))
		defer upstream.Close()

		fixture, groupID, credID := newKimiCodeFixture(t, upstream.URL+"/coding/v1")
		fixture.service.now = func() time.Time { return now }
		ref, _ := fixture.registry.CredentialRef(credID)
		if _, err := fixture.sharedHealth.CooldownQuota(t.Context(), ref, "", now.Add(5*time.Hour), now); err != nil {
			t.Fatal(err)
		}

		fixture.service.CalibrateQuotaCooldown(t.Context(), QuotaCooldownCalibrationInput{
			GroupID:      groupID,
			Credential:   ref,
			AttemptNow:   now,
			ErrorType:    "exceeded_current_quota_error",
			FallbackWait: time.Minute,
		})

		want := now.Add(spec.MaxHTTP429CredentialCooldown)
		if got, _ := fixture.registry.CredentialCooldownUntil(credID); !got.Equal(want) {
			t.Fatalf("monthly clamped cooldown = %s, want %s", got, want)
		}
	})

	t.Run("quota error with laggy available usages preserves 5h fallback", func(t *testing.T) {
		t.Parallel()
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w,
				`{"usages":{"limit_5h":{"used_ratio":0.98,"reset_time":%q},"limit_month_total":{"used_ratio":0.4,"reset_time":%q}}}`,
				now.Add(4*time.Hour).Format(time.RFC3339), now.Add(20*24*time.Hour).Format(time.RFC3339),
			)
		}))
		defer upstream.Close()

		fixture, groupID, credID := newKimiCodeFixture(t, upstream.URL+"/coding/v1")
		fixture.service.now = func() time.Time { return now }
		ref, _ := fixture.registry.CredentialRef(credID)
		fallback := now.Add(5 * time.Hour)
		if _, err := fixture.sharedHealth.CooldownQuota(t.Context(), ref, "", fallback, now); err != nil {
			t.Fatal(err)
		}

		fixture.service.CalibrateQuotaCooldown(t.Context(), QuotaCooldownCalibrationInput{
			GroupID:      groupID,
			Credential:   ref,
			AttemptNow:   now,
			ErrorType:    "exceeded_current_quota_error",
			FallbackWait: time.Minute,
		})

		if got, _ := fixture.registry.CredentialCooldownUntil(credID); !got.Equal(fallback) {
			t.Fatalf("laggy quota error cooldown = %s, want fallback %s", got, fallback)
		}
	})

	t.Run("non-quota transient 429 with available usages shortens to fallback wait", func(t *testing.T) {
		t.Parallel()
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w,
				`{"usages":{"limit_5h":{"used_ratio":0.25,"reset_time":%q},"limit_month_total":{"used_ratio":0.4,"reset_time":%q}}}`,
				now.Add(4*time.Hour).Format(time.RFC3339), now.Add(20*24*time.Hour).Format(time.RFC3339),
			)
		}))
		defer upstream.Close()

		fixture, groupID, credID := newKimiCodeFixture(t, upstream.URL+"/coding/v1")
		fixture.service.now = func() time.Time { return now }
		ref, _ := fixture.registry.CredentialRef(credID)
		if _, err := fixture.sharedHealth.CooldownQuota(t.Context(), ref, "", now.Add(5*time.Hour), now); err != nil {
			t.Fatal(err)
		}

		fixture.service.CalibrateQuotaCooldown(t.Context(), QuotaCooldownCalibrationInput{
			GroupID:      groupID,
			Credential:   ref,
			AttemptNow:   now,
			ErrorType:    "rate_limit_error",
			FallbackWait: 90 * time.Second,
		})

		want := now.Add(90 * time.Second)
		if got, _ := fixture.registry.CredentialCooldownUntil(credID); !got.Equal(want) {
			t.Fatalf("transient 429 cooldown = %s, want %s", got, want)
		}
	})

	t.Run("upstream usages failure preserves 5h fallback", func(t *testing.T) {
		t.Parallel()
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer upstream.Close()

		fixture, groupID, credID := newKimiCodeFixture(t, upstream.URL+"/coding/v1")
		fixture.service.now = func() time.Time { return now }
		ref, _ := fixture.registry.CredentialRef(credID)
		fallback := now.Add(5 * time.Hour)
		if _, err := fixture.sharedHealth.CooldownQuota(t.Context(), ref, "", fallback, now); err != nil {
			t.Fatal(err)
		}

		fixture.service.CalibrateQuotaCooldown(t.Context(), QuotaCooldownCalibrationInput{
			GroupID:      groupID,
			Credential:   ref,
			AttemptNow:   now,
			ErrorType:    "exceeded_current_quota_error",
			FallbackWait: time.Minute,
		})

		if got, _ := fixture.registry.CredentialCooldownUntil(credID); !got.Equal(fallback) {
			t.Fatalf("failed usages cooldown = %s, want fallback %s", got, fallback)
		}
	})

	t.Run("manual restore during in-flight calibration rejects stale write", func(t *testing.T) {
		t.Parallel()
		entered := make(chan struct{})
		release := make(chan struct{})
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(entered)
			<-release
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w,
				`{"usages":{"limit_5h":{"used_ratio":1,"reset_time":%q}}}`,
				now.Add(4*time.Hour).Format(time.RFC3339),
			)
		}))
		defer upstream.Close()

		fixture, groupID, credID := newKimiCodeFixture(t, upstream.URL+"/coding/v1")
		fixture.service.now = func() time.Time { return now }
		ref, _ := fixture.registry.CredentialRef(credID)
		if _, err := fixture.sharedHealth.CooldownQuota(t.Context(), ref, "", now.Add(5*time.Hour), now); err != nil {
			t.Fatal(err)
		}

		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			fixture.service.CalibrateQuotaCooldown(t.Context(), QuotaCooldownCalibrationInput{
				GroupID:      groupID,
				Credential:   ref,
				AttemptNow:   now,
				ErrorType:    "exceeded_current_quota_error",
				FallbackWait: time.Minute,
			})
		}()

		<-entered
		if res, err := fixture.sharedHealth.Restore(t.Context(), ref, true, true); err != nil || !res.Accepted {
			t.Fatalf("Restore() = %+v, %v", res, err)
		}
		close(release)
		wg.Wait()

		if got, _ := fixture.registry.CredentialCooldownUntil(credID); !got.IsZero() {
			t.Fatalf("stale calibration re-cooled restored credential: %s", got)
		}
	})

	t.Run("calibration after prior 100 percent snapshot does not wipe laggy or transient cooldown to zero", func(t *testing.T) {
		t.Parallel()
		var ratio atomic.Int64
		ratio.Store(100) // 1.00 initially
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w,
				`{"usages":{"limit_5h":{"used_ratio":%.2f,"reset_time":%q},"limit_month_total":{"used_ratio":0.4,"reset_time":%q}}}`,
				float64(ratio.Load())/100.0, now.Add(4*time.Hour).Format(time.RFC3339), now.Add(20*24*time.Hour).Format(time.RFC3339),
			)
		}))
		defer upstream.Close()

		fixture, groupID, credID := newKimiCodeFixture(t, upstream.URL+"/coding/v1")
		current := now
		fixture.service.now = func() time.Time { return current }

		// Seed prior 100% exhausted observation in DB.
		if _, err := fixture.service.RefreshCredentialObservation(t.Context(), groupID, credID); err != nil {
			t.Fatal(err)
		}

		// Laggy exceeded_current_quota_error where /usages reports 0.90: must keep 5h fallback, NOT clear to zero.
		current = now.Add(time.Minute)
		ratio.Store(90)
		ref, _ := fixture.registry.CredentialRef(credID)
		fallback := current.Add(5 * time.Hour)
		if _, err := fixture.sharedHealth.CooldownQuota(t.Context(), ref, "", fallback, current); err != nil {
			t.Fatal(err)
		}
		fixture.service.CalibrateQuotaCooldown(t.Context(), QuotaCooldownCalibrationInput{
			GroupID: groupID, Credential: ref, AttemptNow: current,
			ErrorType: "exceeded_current_quota_error", FallbackWait: time.Minute,
		})
		if got, _ := fixture.registry.CredentialCooldownUntil(credID); !got.Equal(fallback) {
			t.Fatalf("laggy quota error after prior 100%% snapshot = %s, want fallback %s", got, fallback)
		}

		// Re-seed 100%, then transient rate_limit_error with 0.25: must shorten to 90s, NOT clear to zero.
		ratio.Store(100)
		current = current.Add(time.Minute)
		if _, err := fixture.service.RefreshCredentialObservation(t.Context(), groupID, credID); err != nil {
			t.Fatal(err)
		}
		ratio.Store(25)
		current = current.Add(time.Minute)
		ref, _ = fixture.registry.CredentialRef(credID)
		if _, err := fixture.sharedHealth.CooldownQuota(t.Context(), ref, "", current.Add(5*time.Hour), current); err != nil {
			t.Fatal(err)
		}
		fixture.service.CalibrateQuotaCooldown(t.Context(), QuotaCooldownCalibrationInput{
			GroupID: groupID, Credential: ref, AttemptNow: current,
			ErrorType: "rate_limit_error", FallbackWait: 90 * time.Second,
		})
		wantShort := current.Add(90 * time.Second)
		if got, _ := fixture.registry.CredentialCooldownUntil(credID); !got.Equal(wantShort) {
			t.Fatalf("transient 429 after prior 100%% snapshot = %s, want %s", got, wantShort)
		}
	})

	t.Run("five-hour rollover does not clear cooldown while monthly window stays exhausted", func(t *testing.T) {
		t.Parallel()
		var fiveHourRatio atomic.Int64
		fiveHourRatio.Store(100)
		monthReset := now.Add(20 * 24 * time.Hour)
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w,
				`{"usages":{"limit_5h":{"used_ratio":%.2f,"reset_time":%q},"limit_month_total":{"used_ratio":1,"reset_time":%q}}}`,
				float64(fiveHourRatio.Load())/100.0, now.Add(4*time.Hour).Format(time.RFC3339), monthReset.Format(time.RFC3339),
			)
		}))
		defer upstream.Close()

		fixture, groupID, credID := newKimiCodeFixture(t, upstream.URL+"/coding/v1")
		current := now
		fixture.service.now = func() time.Time { return current }
		ref, _ := fixture.registry.CredentialRef(credID)
		if _, err := fixture.sharedHealth.CooldownQuota(t.Context(), ref, "", now.Add(5*time.Hour), now); err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.service.RefreshCredentialObservation(t.Context(), groupID, credID); err != nil {
			t.Fatal(err)
		}
		if got, _ := fixture.registry.CredentialCooldownUntil(credID); !got.Equal(monthReset) {
			t.Fatalf("initial monthly cooldown = %s, want %s", got, monthReset)
		}

		// 5h rolls over to 0%, but month_total is still 100%: manual refresh must NOT clear the monthly cooldown.
		fiveHourRatio.Store(0)
		current = now.Add(time.Minute)
		if _, err := fixture.service.RefreshCredentialObservation(t.Context(), groupID, credID); err != nil {
			t.Fatal(err)
		}
		if got, _ := fixture.registry.CredentialCooldownUntil(credID); !got.Equal(monthReset) {
			t.Fatalf("cooldown after 5h rollover with exhausted monthly = %s, want %s", got, monthReset)
		}
	})

	t.Run("newer true exhaustion during in-flight transient calibration is not shortened", func(t *testing.T) {
		t.Parallel()
		entered := make(chan struct{})
		release := make(chan struct{})
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(entered)
			<-release
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w,
				`{"usages":{"limit_5h":{"used_ratio":0.5,"reset_time":%q}}}`,
				now.Add(4*time.Hour).Format(time.RFC3339),
			)
		}))
		defer upstream.Close()

		fixture, groupID, credID := newKimiCodeFixture(t, upstream.URL+"/coding/v1")
		var clockMu sync.Mutex
		current := now
		fixture.service.now = func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()
			return current
		}
		ref, _ := fixture.registry.CredentialRef(credID)
		if _, err := fixture.sharedHealth.CooldownQuota(t.Context(), ref, "", now.Add(5*time.Hour), now); err != nil {
			t.Fatal(err)
		}

		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			fixture.service.CalibrateQuotaCooldown(t.Context(), QuotaCooldownCalibrationInput{
				GroupID: groupID, Credential: ref, AttemptNow: now,
				ErrorType: "rate_limit_error", FallbackWait: time.Minute,
			})
		}()

		<-entered
		// Advance clock and record a newer true quota exhaustion while /usages is in flight.
		newerAt := now.Add(50 * time.Millisecond)
		newerFallback := newerAt.Add(5 * time.Hour)
		if _, err := fixture.sharedHealth.CooldownQuota(t.Context(), ref, "", newerFallback, newerAt); err != nil {
			t.Fatal(err)
		}
		clockMu.Lock()
		current = now.Add(100 * time.Millisecond)
		clockMu.Unlock()
		close(release)
		wg.Wait()

		if got, _ := fixture.registry.CredentialCooldownUntil(credID); !got.Equal(newerFallback) {
			t.Fatalf("stale transient calibration shortened newer exhaustion: got %s, want %s", got, newerFallback)
		}
	})

	t.Run("group base_url update and channel switch invalidate Kimi Code observations", func(t *testing.T) {
		t.Parallel()
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w,
				`{"usages":{"limit_5h":{"used_ratio":0.6,"reset_time":%q}}}`,
				now.Add(4*time.Hour).Format(time.RFC3339),
			)
		}))
		defer upstream.Close()

		fixture, groupID, credID := newKimiCodeFixture(t, upstream.URL+"/coding/v1")
		fixture.service.now = func() time.Time { return now }
		if _, err := fixture.service.RefreshCredentialObservation(t.Context(), groupID, credID); err != nil {
			t.Fatal(err)
		}

		// Update base_url -> observation must be invalidated to unavailable.
		newParams, _ := json.Marshal(map[string]string{"base_url": upstream.URL + "/coding/v2"})
		if _, err := fixture.service.UpdateGroupSettings(t.Context(), groupID, GroupSettingsUpdateRequest{
			Params: optionalField[json.RawMessage]{Set: true, Value: newParams},
		}); err != nil {
			t.Fatalf("UpdateGroupSettings() error = %v", err)
		}
		var stored models.CredentialObservation
		if err := fixture.db.Take(&stored, "credential_id = ?", credID).Error; err != nil {
			t.Fatal(err)
		}
		if stored.State != models.CredentialObservationUnavailable {
			t.Fatalf("observation state after base_url change = %q, want unavailable", stored.State)
		}

		// Re-refresh, then switch channel to moonshotai -> observation invalidated and ignored on startup restore.
		if _, err := fixture.service.RefreshCredentialObservation(t.Context(), groupID, credID); err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.service.UpdateGroupChannel(t.Context(), groupID, GroupChannelUpdateRequest{
			ChannelID: channel.MoonshotAI,
		}); err != nil {
			t.Fatalf("UpdateGroupChannel() error = %v", err)
		}
		if err := fixture.db.Take(&stored, "credential_id = ?", credID).Error; err != nil {
			t.Fatal(err)
		}
		if stored.State != models.CredentialObservationUnavailable {
			t.Fatalf("observation state after channel switch = %q, want unavailable", stored.State)
		}
		// Even if DB still had a fresh row, restoreCredentialQuotaObservations must skip non-observation channels.
		freshMS := now.UnixMilli()
		if err := fixture.db.Model(&models.CredentialObservation{}).Where("credential_id = ?", credID).
			Updates(map[string]any{
				"state":          models.CredentialObservationFresh,
				"observed_at_ms": &freshMS,
				"snapshot_json":  models.JSON(`{"quota_windows":[{"id":"five_hour","scope":"account","unit":"percent","used":80,"limit":100,"remaining":20,"utilization":0.8,"reset_at_ms":1800000000000,"state":"available"}]}`),
			}).Error; err != nil {
			t.Fatal(err)
		}
		if err := fixture.service.restoreCredentialQuotaObservations(t.Context()); err != nil {
			t.Fatal(err)
		}
		if view := fixture.registry.Snapshot()[0]; view.QuotaRemaining != nil {
			t.Fatalf("restoreCredentialQuotaObservations leaked quota onto non-observation channel: %v", *view.QuotaRemaining)
		}
	})
}
