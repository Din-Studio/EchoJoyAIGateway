package kimicode

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gpt-load/internal/channel/modules"
	providerobservation "gpt-load/internal/subscription/providers/observation"
	subscriptionruntime "gpt-load/internal/subscription/runtime"
)

func TestKimiCodeImplementationsExposeQuotaObservation(t *testing.T) {
	t.Parallel()
	impl := Implementations()
	if len(impl.Drivers) != 0 || len(impl.ModelDiscoveries) != 0 || len(impl.ResetCreditActions) != 0 {
		t.Fatalf("unexpected non-observation implementations: %+v", impl)
	}
	if len(impl.QuotaObservations) != 1 || impl.QuotaObservations[0].ID() != modules.KimiCodeQuotaObservation {
		t.Fatalf("unexpected QuotaObservations: %+v", impl.QuotaObservations)
	}
}

func TestObserveParsesLiveUsagesShapeAndRoundsSubsecondResetUp(t *testing.T) {
	t.Parallel()

	var seenAuth, seenUA, seenPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		seenUA = r.Header.Get("User-Agent")
		seenPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"limits":[{"window":{"duration":300,"timeUnit":"TIME_UNIT_MINUTE"},"detail":{"limit":"100","used":"100","resetTime":"2026-12-21T09:24:32.672657Z"}}],"usages":{"limit_5h":{"used_ratio":1,"reset_time":"2026-12-21T09:24:32Z"},"limit_month_total":{"used_ratio":0.406,"reset_time":"2027-01-13T00:00:00Z"},"limit_month_code":{"used_ratio":0.406,"reset_time":"2027-01-13T00:00:00Z"}}}`))
	}))
	defer server.Close()

	cred := subscriptionruntime.NewCredential(
		[]byte(`{"api_key":"sk-kimi-test-secret"}`),
		"",
		subscriptionruntime.Account{},
		time.Time{},
		false,
		[]string{"sk-kimi-test-secret"},
	)
	target := subscriptionruntime.NewTarget([]byte(`{"base_url":"` + server.URL + `/coding/v1"}`))

	observed, err := (quotaObservation{}).Observe(t.Context(), cred, target)
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	if seenPath != "/coding/v1/usages" {
		t.Fatalf("path = %q, want /coding/v1/usages", seenPath)
	}
	if seenAuth != "Bearer sk-kimi-test-secret" {
		t.Fatalf("Authorization = %q, want Bearer token", seenAuth)
	}
	if !strings.HasPrefix(seenUA, "GPT-Load/") {
		t.Fatalf("User-Agent = %q, want GPT-Load prefix", seenUA)
	}
	if !observed.QuotaObserved || observed.Partial || observed.QuotaObservedAt.IsZero() {
		t.Fatalf("unexpected observation metadata: %+v", observed)
	}

	var snapshot providerobservation.Snapshot
	if err := json.Unmarshal(observed.Payload, &snapshot); err != nil {
		t.Fatalf("Unmarshal(Payload) error = %v", err)
	}
	if len(snapshot.QuotaWindows) != 3 {
		t.Fatalf("len(QuotaWindows) = %d, want 3: %#v", len(snapshot.QuotaWindows), snapshot.QuotaWindows)
	}

	fiveHour := snapshot.QuotaWindows[0]
	wantFiveHourReset := time.Date(2026, time.December, 21, 9, 24, 33, 0, time.UTC).UnixMilli()
	if fiveHour.ID != "five_hour" || !fiveHour.IsPrimary || fiveHour.Scope != "account" ||
		fiveHour.LabelKey != providerobservation.QuotaLabelSession ||
		fiveHour.State != "exhausted" || fiveHour.Used == nil || *fiveHour.Used != 100 ||
		fiveHour.Remaining == nil || *fiveHour.Remaining != 0 ||
		fiveHour.WindowSeconds == nil || *fiveHour.WindowSeconds != 18000 ||
		fiveHour.ResetAtMS == nil || *fiveHour.ResetAtMS != wantFiveHourReset {
		t.Fatalf("five_hour window = %#v", fiveHour)
	}

	wantMonthReset := time.Date(2027, time.January, 13, 0, 0, 0, 0, time.UTC).UnixMilli()
	monthTotal := snapshot.QuotaWindows[1]
	if monthTotal.ID != "month_total" || monthTotal.LabelKey != providerobservation.QuotaLabelMonthlyTotal ||
		monthTotal.State != "available" || monthTotal.Used == nil || *monthTotal.Used != 40.6 ||
		monthTotal.ResetAtMS == nil || *monthTotal.ResetAtMS != wantMonthReset {
		t.Fatalf("month_total window = %#v", monthTotal)
	}

	monthCode := snapshot.QuotaWindows[2]
	if monthCode.ID != "month_code" || monthCode.LabelKey != providerobservation.QuotaLabelMonthlyCode ||
		monthCode.State != "available" || monthCode.Used == nil || *monthCode.Used != 40.6 ||
		monthCode.ResetAtMS == nil || *monthCode.ResetAtMS != wantMonthReset {
		t.Fatalf("month_code window = %#v", monthCode)
	}
}

func TestNormalizeUsagesLimitsOnlyFallback(t *testing.T) {
	t.Parallel()

	raw := []byte(`{"limits":[{"window":{"duration":300,"timeUnit":"TIME_UNIT_MINUTE"},"detail":{"limit":"100","used":"25","remaining":"75","resetTime":"2026-12-21T09:24:32Z"}}]}`)
	payload, err := normalizeUsages(raw)
	if err != nil {
		t.Fatalf("normalizeUsages() error = %v", err)
	}
	var snapshot providerobservation.Snapshot
	if err := json.Unmarshal(payload, &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.QuotaWindows) != 1 {
		t.Fatalf("len(QuotaWindows) = %d, want 1", len(snapshot.QuotaWindows))
	}
	w := snapshot.QuotaWindows[0]
	if w.ID != "five_hour" || w.State != "available" || w.Used == nil || *w.Used != 25 || w.Remaining == nil || *w.Remaining != 75 {
		t.Fatalf("unexpected window: %#v", w)
	}
}

func TestObserveHandlesUpstreamErrorsRedirectsAndInvalidPayload(t *testing.T) {
	t.Parallel()

	cred := subscriptionruntime.NewCredential([]byte(`{"api_key":"sk-kimi-secret"}`), "", subscriptionruntime.Account{}, time.Time{}, false, []string{"sk-kimi-secret"})

	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError, http.StatusFound} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			t.Parallel()
			redirectFollowed := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/redirected" {
					redirectFollowed = true
					w.WriteHeader(http.StatusOK)
					return
				}
				if status == http.StatusFound {
					w.Header().Set("Location", "/redirected")
				}
				w.WriteHeader(status)
			}))
			defer server.Close()

			target := subscriptionruntime.NewTarget([]byte(`{"base_url":"` + server.URL + `"}`))
			_, err := (quotaObservation{}).Observe(t.Context(), cred, target)
			var upstream *subscriptionruntime.UpstreamHTTPError
			if !errors.As(err, &upstream) || upstream.StatusCode != status {
				t.Fatalf("Observe() error = %v, want UpstreamHTTPError(%d)", err, status)
			}
			if redirectFollowed {
				t.Fatal("Observe() followed redirect and could leak api_key")
			}
		})
	}

	for _, body := range []string{
		`not-json`,
		`{}`,
		`{"usages":{"limit_5h":{}}}`,
		`{"usages":{"limit_5h":{"used_ratio":-0.1,"reset_time":"2026-12-21T09:24:32Z"}}}`,
		`{"usages":{"limit_5h":{"used_ratio":0.5,"reset_time":"not-a-time"}}}`,
	} {
		if _, err := normalizeUsages([]byte(body)); err == nil {
			t.Fatalf("normalizeUsages(%q) unexpectedly succeeded", body)
		}
	}
}

func TestNormalizeUsagesEdgeCases(t *testing.T) {
	t.Parallel()

	// Over-100% ratio, non-UTC +08:00 fractional reset time, and Go zero-time reset.
	raw := []byte(`{"usages":{"limit_5h":{"used_ratio":1.25,"reset_time":"2026-12-21T17:24:32.123456+08:00"},"limit_month_total":{"used_ratio":0.5,"reset_time":"0001-01-01T00:00:00Z"}}}`)
	payload, err := normalizeUsages(raw)
	if err != nil {
		t.Fatalf("normalizeUsages() error = %v", err)
	}
	var snapshot providerobservation.Snapshot
	if err := json.Unmarshal(payload, &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.QuotaWindows) != 2 {
		t.Fatalf("len(QuotaWindows) = %d, want 2", len(snapshot.QuotaWindows))
	}
	wantFiveHourReset := time.Date(2026, time.December, 21, 9, 24, 33, 0, time.UTC).UnixMilli()
	w0 := snapshot.QuotaWindows[0]
	if w0.State != "exhausted" || w0.Used == nil || *w0.Used != 100 || w0.ResetAtMS == nil || *w0.ResetAtMS != wantFiveHourReset {
		t.Fatalf("over-100%% window = %#v", w0)
	}
	w1 := snapshot.QuotaWindows[1]
	if w1.State != "available" || w1.ResetAtMS != nil {
		t.Fatalf("zero-time window = %#v, want nil ResetAtMS", w1)
	}

	// Legacy top-level usage fallback.
	legacy, err := normalizeUsages([]byte(`{"usage":{"limit":"100","used":"40","resetTime":"2026-12-28T00:00:00Z"}}`))
	if err != nil {
		t.Fatalf("legacy normalizeUsages() error = %v", err)
	}
	var legacySnap providerobservation.Snapshot
	if err := json.Unmarshal(legacy, &legacySnap); err != nil {
		t.Fatal(err)
	}
	if len(legacySnap.QuotaWindows) != 1 || legacySnap.QuotaWindows[0].ID != "usage" || *legacySnap.QuotaWindows[0].Used != 40 {
		t.Fatalf("legacy snapshot = %#v", legacySnap)
	}
}
