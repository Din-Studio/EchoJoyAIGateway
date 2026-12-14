package subscription

import (
	"encoding/json"
	"testing"
	"time"

	"gpt-load/internal/health"
	"gpt-load/internal/storage/models"
	providerobservation "gpt-load/internal/subscription/providers/observation"
)

func TestPassiveCreditsDoNotDiscardWindowEvidence(t *testing.T) {
	for _, order := range []string{"window-credit", "credit-window", "peer-credit-first", "handshake-credit"} {
		t.Run(order, func(t *testing.T) {
			manager, db, registry, crypt, credential := newCredentialManagerFixture(t, credentialJSON("access", "refresh", time.Now().Add(time.Hour)))
			newFlushableCredentialObservation(t, manager, credential.ID, models.CredentialObservationFresh,
				`{"plan_summary":{},"quota_windows":[{"id":"primary","scope":"account","state":"available","utilization":0.1,"reset_at_ms":1800000000000}],"credits":{"balance":"100","observed_at_ms":1000}}`)
			ref, _ := registry.CredentialRef(credential.ID)
			windows := []providerobservation.QuotaWindow{{ID: "primary", State: "exhausted", Utilization: floatPointer(1)}}
			at := int64(3000)
			credit := &providerobservation.CreditSummary{Balance: "50", ObservedAtMS: &at}
			recordWindow := func() {
				manager.RecordPassiveQuotaObservation(credential.ID, ref.IdentityGeneration, 2000, windows, nil)
			}
			recordCredit := func(m *CredentialManager) {
				m.RecordPassiveQuotaObservation(credential.ID, ref.IdentityGeneration, at, nil, credit)
			}
			flush := func(m *CredentialManager) {
				t.Helper()
				if remaining, err := m.FlushPassiveQuotaObservations(t.Context()); err != nil || remaining {
					t.Fatalf("flush: remaining=%v err=%v", remaining, err)
				}
			}
			switch order {
			case "window-credit":
				recordWindow()
				recordCredit(manager)
			case "credit-window":
				recordCredit(manager)
				recordWindow()
			case "peer-credit-first":
				recordWindow()
				peer := NewCredentialManager(db, crypt, registry, health.NewMutationCoordinator(), manager.runtime, manager.lease, manager.health)
				recordCredit(peer)
				flush(peer)
			case "handshake-credit":
				manager.RecordPassiveQuotaPair(credential.ID, ref.IdentityGeneration,
					PassiveQuotaSample{ObservedAtMS: 2000, Windows: windows}, PassiveQuotaSample{ObservedAtMS: 3000, Credits: credit})
			}
			flush(manager)
			var row models.CredentialObservation
			if err := db.Take(&row, "credential_id = ?", credential.ID).Error; err != nil {
				t.Fatal(err)
			}
			var snapshot providerobservation.Snapshot
			if err := json.Unmarshal(row.SnapshotJSON, &snapshot); err != nil {
				t.Fatal(err)
			}
			if row.ObservedAtMS == nil || *row.ObservedAtMS != 2000 || snapshot.Credits.Balance != "50" || *snapshot.Credits.ObservedAtMS != 3000 || snapshot.QuotaWindows[0].State != "exhausted" {
				t.Fatalf("independent window/credit evidence lost: time=%v snapshot=%s", row.ObservedAtMS, row.SnapshotJSON)
			}
			views := registry.Snapshot()
			if len(views) != 1 || views[0].ObservedQuotaRemaining() == nil || *views[0].ObservedQuotaRemaining() != 0 {
				t.Fatalf("stale remaining ratio: %+v", views)
			}
		})
	}
}

func TestPassiveCreditsEventSupersedesUncommittedHandshakeAtSameMillisecond(t *testing.T) {
	for _, storedAt := range []int64{1000, 2000} {
		at := int64(2000)
		manager := testCredentialManagerForPassiveQuota(t)
		manager.RecordPassiveQuotaPair(7, 100,
			PassiveQuotaSample{ObservedAtMS: at, Credits: &providerobservation.CreditSummary{Balance: "55", ObservedAtMS: &at}},
			PassiveQuotaSample{ObservedAtMS: at, Windows: []providerobservation.QuotaWindow{{ID: "primary"}}, Credits: &providerobservation.CreditSummary{Balance: "0", ObservedAtMS: &at}},
		)
		pending := manager.DirtyPassiveQuotaObservations(1)
		raw := []byte(`{"plan_summary":{},"quota_windows":[],"credits":{"balance":"100"}}`)
		merged, _, err := mergePassiveQuotaSamples(raw, &storedAt, pending[0])
		if err != nil {
			t.Fatal(err)
		}
		var snapshot providerobservation.Snapshot
		if err := json.Unmarshal(merged.Encoded, &snapshot); err != nil {
			t.Fatal(err)
		}
		want := "0"
		if storedAt == at {
			want = "100"
		}
		if snapshot.Credits.Balance != want {
			t.Fatalf("storedAt=%d balance=%s want=%s", storedAt, snapshot.Credits.Balance, want)
		}
	}
}

func TestPassiveCreditsWindowClockPreservesLegacyAndActiveRefresh(t *testing.T) {
	for _, marker := range []string{"", `,"quota_observed_at_ms":4000`} {
		raw := []byte(`{"plan_summary":{},"quota_windows":[{"id":"primary","state":"available"}],"credits":{"observed_at_ms":4000}` + marker + `}`)
		storedAt := int64(4000)
		at := int64(3000)
		merged, total, err := mergePassiveQuotaSamples(raw, &storedAt, PassiveQuotaObservation{
			ObservedAtMS: at, Windows: []providerobservation.QuotaWindow{{ID: "primary", State: "exhausted"}},
			Credits: &providerobservation.CreditSummary{Balance: "10", ObservedAtMS: &at},
		})
		if err != nil || merged.Matched || string(merged.Encoded) != string(raw) || total != storedAt {
			t.Fatalf("old evidence passed refresh: %s total=%d err=%v", merged.Encoded, total, err)
		}
	}
}

func TestPassiveQuotaSourceWindowPairAndLegacyClockMigration(t *testing.T) {
	period := int64(18000)
	t.Run("same-ms WS event supersedes uncommitted handshake on sourced window", func(t *testing.T) {
		raw := []byte(`{"plan_summary":{},"quota_windows":[{"id":"primary","source_id":"codex","scope":"account","unit":"percent","used":10,"utilization":0.1,"state":"available","window_seconds":18000}]}`)
		for _, storedAt := range []int64{1000, 2000} {
			at := int64(2000)
			merged, observedAt, err := mergePassiveQuotaSamples(raw, &storedAt, PassiveQuotaObservation{
				ObservedAtMS: at,
				Preceding: &PassiveQuotaSample{
					ObservedAtMS: at,
					Windows:      []providerobservation.QuotaWindow{{SourceID: "codex", WindowSeconds: &period, State: "available", Used: floatPointer(50), Utilization: floatPointer(0.5)}},
				},
				Windows: []providerobservation.QuotaWindow{{SourceID: "codex", WindowSeconds: &period, State: "available", Used: floatPointer(60), Utilization: floatPointer(0.6)}},
			})
			if err != nil {
				t.Fatal(err)
			}
			var snapshot providerobservation.Snapshot
			if err := json.Unmarshal(merged.Encoded, &snapshot); err != nil {
				t.Fatal(err)
			}
			wantUsed := 60.0
			if storedAt == at {
				wantUsed = 10.0
			}
			if *snapshot.QuotaWindows[0].Used != wantUsed || observedAt != at {
				t.Fatalf("storedAt=%d got used=%.0f at=%d, want used=%.0f", storedAt, *snapshot.QuotaWindows[0].Used, observedAt, wantUsed)
			}
		}
	})

	t.Run("legacy dev scalar quota_observed_at_ms allows newer window and cleans up", func(t *testing.T) {
		raw := []byte(`{"plan_summary":{},"quota_windows":[{"id":"primary","source_id":"codex","scope":"account","unit":"percent","used":10,"utilization":0.1,"state":"available","window_seconds":18000}],"credits":{"balance":"50","observed_at_ms":3000},"quota_observed_at_ms":1000}`)
		storedAt := int64(3000)
		merged, observedAt, err := mergePassiveQuotaSamples(raw, &storedAt, PassiveQuotaObservation{
			ObservedAtMS: 2000,
			Windows:      []providerobservation.QuotaWindow{{SourceID: "codex", WindowSeconds: &period, State: "available", Used: floatPointer(45), Utilization: floatPointer(0.45)}},
		})
		if err != nil || !merged.WindowMatched || observedAt != 2000 {
			t.Fatalf("legacy scalar baseline rejected newer window: matched=%t at=%d err=%v", merged.WindowMatched, observedAt, err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(merged.Encoded, &fields); err != nil {
			t.Fatal(err)
		}
		if _, exists := fields["quota_observed_at_ms"]; exists {
			t.Fatalf("legacy scalar quota_observed_at_ms was not removed: %s", merged.Encoded)
		}
		var snapshot providerobservation.Snapshot
		if err := json.Unmarshal(merged.Encoded, &snapshot); err != nil {
			t.Fatal(err)
		}
		if *snapshot.QuotaWindows[0].Used != 45 || snapshot.Credits.Balance != "50" {
			t.Fatalf("unexpected merged snapshot: %s", merged.Encoded)
		}
	})

	t.Run("credit-only flush preserves nil row observed_at_ms", func(t *testing.T) {
		manager, db, registry, _, credential := newCredentialManagerFixture(t, credentialJSON("access", "refresh", time.Now().Add(time.Hour)))
		if err := db.Create(&models.CredentialObservation{
			CredentialID: credential.ID, IdentityFingerprint: "identity", SchemaVersion: 1,
			ObservationVersion: 1, State: models.CredentialObservationFresh,
			SnapshotJSON: models.JSON(`{"plan_summary":{"name":"Pro"},"quota_windows":[]}`),
			ObservedAtMS: nil, UpdatedAtMS: 1000,
		}).Error; err != nil {
			t.Fatal(err)
		}
		ref, _ := registry.CredentialRef(credential.ID)
		at := int64(2500)
		manager.RecordPassiveQuotaObservation(credential.ID, ref.IdentityGeneration, at, nil,
			&providerobservation.CreditSummary{Balance: "99", ObservedAtMS: &at})
		if _, err := manager.FlushPassiveQuotaObservations(t.Context()); err != nil {
			t.Fatal(err)
		}
		var row models.CredentialObservation
		if err := db.Take(&row, "credential_id = ?", credential.ID).Error; err != nil {
			t.Fatal(err)
		}
		if row.ObservedAtMS != nil {
			t.Fatalf("credit-only flush wrote observed_at_ms=%d over nil", *row.ObservedAtMS)
		}
	})
}
