package state

import (
	"testing"
	"time"
)

func TestQuotaRecoveryClearsBothLevelsAndPreservesOtherHealth(t *testing.T) {
	r, _, now := modelCooldownFixture(t)
	entry, _ := r.entryLocked(1)
	entry.QuotaCooldownUntil = now.Add(48 * time.Hour)
	entry.QuotaModelCooldowns = map[string]time.Time{"a": now.Add(48 * time.Hour), "b": now.Add(time.Hour)}
	entry.CooldownUntil = now.Add(time.Minute)
	entry.ModelCooldowns = map[string]time.Time{"a": now.Add(2 * time.Minute)}
	entry.Blacklisted, entry.FailureCount = true, 3
	entry.Status, entry.AuthState = CredentialStatusDisabled, CredentialAuthStateReauthorizationRequired
	if !r.RestoreObservedQuotaCooldowns(1, now.Add(time.Second).UnixMilli()) {
		t.Fatal("quota recovery was not applied")
	}
	if !entry.QuotaCooldownUntil.IsZero() || len(entry.QuotaModelCooldowns) != 0 || entry.QuotaCooldownGeneration != 1 {
		t.Fatalf("quota cooldowns were retained: %#v", entry)
	}
	if !entry.CooldownUntil.Equal(now.Add(time.Minute)) || !entry.ModelCooldowns["a"].Equal(now.Add(2*time.Minute)) ||
		!entry.Blacklisted || entry.FailureCount != 3 || entry.Status != CredentialStatusDisabled || entry.AuthState != CredentialAuthStateReauthorizationRequired {
		t.Fatal("quota recovery changed unrelated health state")
	}
}

func TestQuotaRecoveryWithoutCooldownStillAdvancesGeneration(t *testing.T) {
	r, _, now := modelCooldownFixture(t)
	if !r.RestoreObservedQuotaCooldowns(1, now.Add(time.Second).UnixMilli()) {
		t.Fatal("recovery without existing cooldown was skipped")
	}
	entry, _ := r.entryLocked(1)
	if entry.QuotaCooldownGeneration != 1 {
		t.Fatal("in-flight quota failures were not invalidated")
	}
}

func TestObservedQuotaRecoveryPreservesRejectionAcrossRegistryRebuilds(t *testing.T) {
	r, _, now := modelCooldownFixture(t)
	ref, _ := r.CredentialRef(1)
	r.SetQuotaCooldown(ref, "", now.Add(time.Hour), now)
	r.SetQuotaCooldown(ref, "model", now.Add(time.Hour), now)
	entries := []CredentialEntry{{ID: 1, GroupID: 10, Version: 2, IdentityGeneration: 1,
		Status: CredentialStatusActive, AuthState: CredentialAuthStateReady,
		Fingerprint: "rotated", EncryptedValue: "rotated"}}
	for _, rebuild := range []func() error{
		func() error { _, err := r.ReconcileGroup(10, entries); return err },
		func() error { return r.ReplaceCredentials(entries) },
	} {
		if err := rebuild(); err != nil {
			t.Fatal(err)
		}
		if r.RestoreObservedQuotaCooldowns(1, now.UnixMilli()) {
			t.Fatal("registry rebuild lost the rejection time or accepted a same-millisecond sample")
		}
		view := r.Snapshot()[0]
		after, _ := r.CredentialRef(1)
		if view.CooldownUntil.IsZero() || view.ModelCooldowns["model"].IsZero() ||
			after.QuotaCooldownGeneration != ref.QuotaCooldownGeneration {
			t.Fatal("rejected recovery changed quota cooldown state")
		}
	}
	entries[0].IdentityGeneration = 2
	if _, err := r.ReconcileGroup(10, entries); err != nil {
		t.Fatal(err)
	}
	if !r.RestoreObservedQuotaCooldowns(1, now.UnixMilli()) {
		t.Fatal("new target inherited the old target's rejection time")
	}
}

func TestQuotaCooldownRecoveryPreservesSharedMirrorIdentityAndOtherCauses(t *testing.T) {
	r, _, now := modelCooldownFixture(t)
	before, _ := r.CredentialRef(1)
	r.SetQuotaCooldown(before, "", now.Add(time.Hour), now)
	r.SetQuotaCooldown(before, "a", now.Add(time.Hour), now)
	r.SetModelCooldown(before, "a", now.Add(time.Minute), now)
	mirrored := SharedCredentialHealth{Epoch: "test", Version: 1, IdentityGeneration: before.IdentityGeneration,
		QuotaCooldownUntil: now.Add(time.Hour), QuotaModelCooldowns: map[string]time.Time{"a": now.Add(time.Hour)},
		ModelCooldowns: map[string]time.Time{"a": now.Add(time.Minute)}}
	r.RestoreObservedQuotaCooldowns(1, now.Add(time.Second).UnixMilli())
	if accepted, _ := r.SetQuotaCooldown(before, "", now.Add(time.Hour), now); accepted {
		t.Fatal("old account limit was restored")
	}
	if accepted, _ := r.SetQuotaCooldown(before, "a", now.Add(time.Hour), now); accepted {
		t.Fatal("old model limit was restored")
	}
	if accepted, _ := r.SetModelCooldown(before, "other", now.Add(time.Minute), now); !accepted {
		t.Fatal("quota recovery invalidated unrelated in-flight errors")
	}
	r.ApplySharedHealth(1, mirrored)
	view := r.Snapshot()[0]
	if !view.CooldownUntil.Equal(now.Add(time.Hour)) || !view.ModelCooldowns["a"].Equal(now.Add(time.Hour)) {
		t.Fatal("shared mirror lost quota cooldowns")
	}
	r.RestoreObservedQuotaCooldowns(1, now.Add(time.Second).UnixMilli())
	view = r.Snapshot()[0]
	if !view.CooldownUntil.IsZero() || !view.ModelCooldowns["a"].Equal(now.Add(time.Minute)) {
		t.Fatal("quota recovery did not preserve the shorter non-quota cooldown")
	}
	if len(mirrored.QuotaModelCooldowns) != 1 {
		t.Fatal("shared record shares live maps")
	}
	after, _ := r.CredentialRef(1)
	r.SetQuotaCooldown(after, "", now.Add(time.Hour), now)
	r.SetQuotaCooldown(after, "a", now.Add(time.Hour), now)
	r.RestoreRuntimeState(1)
	r.ClearModelCooldowns(1)
	view = r.Snapshot()[0]
	if !view.CooldownUntil.IsZero() || len(view.ModelCooldowns) != 0 {
		t.Fatal("explicit restoration left quota cooldowns")
	}
}

func TestCalibrateQuotaCooldownShortensExtendsAndGuardsStaleWrites(t *testing.T) {
	r, _, now := modelCooldownFixture(t)
	ref, _ := r.CredentialRef(1)

	// No active quota cooldown yet: calibration must not introduce a new cooldown.
	if accepted, _ := r.CalibrateQuotaCooldown(ref, now.Add(4*time.Hour), now); accepted {
		t.Fatal("calibrated inactive credential")
	}

	r.SetQuotaCooldown(ref, "", now.Add(5*time.Hour), now)

	// Shortening from 5h fallback to authoritative 4h21m reset time.
	shortUntil := now.Add(4*time.Hour + 21*time.Minute)
	if accepted, changed := r.CalibrateQuotaCooldown(ref, shortUntil, now); !accepted || !changed {
		t.Fatalf("shorten CalibrateQuotaCooldown = (%t, %t), want (true, true)", accepted, changed)
	}
	if got, _ := r.CredentialCooldownUntil(1); !got.Equal(shortUntil) {
		t.Fatalf("cooldown = %v, want %v", got, shortUntil)
	}

	// Extending to monthly reset time.
	longUntil := now.Add(20 * 24 * time.Hour)
	if accepted, changed := r.CalibrateQuotaCooldown(ref, longUntil, now.Add(time.Second)); !accepted || !changed {
		t.Fatalf("extend CalibrateQuotaCooldown = (%t, %t), want (true, true)", accepted, changed)
	}
	if got, _ := r.CredentialCooldownUntil(1); !got.Equal(longUntil) {
		t.Fatalf("cooldown = %v, want %v", got, longUntil)
	}

	// Newer rejection advances lastQuotaRejectedAt; older calibration must be rejected.
	r.SetQuotaCooldown(ref, "", longUntil, now.Add(10*time.Second))
	if accepted, _ := r.CalibrateQuotaCooldown(ref, shortUntil, now.Add(5*time.Second)); accepted {
		t.Fatal("accepted calibration older than lastQuotaRejectedAt")
	}

	// Manual restore bumps QuotaCooldownGeneration; stale ref must be rejected.
	r.RestoreRuntimeState(1)
	if accepted, _ := r.CalibrateQuotaCooldown(ref, shortUntil, now.Add(20*time.Second)); accepted {
		t.Fatal("accepted calibration after restore")
	}

	// Expired cooldown must not be re-activated by a late calibration.
	freshRef, _ := r.CredentialRef(1)
	r.SetQuotaCooldown(freshRef, "", now.Add(time.Minute), now)
	if accepted, _ := r.CalibrateQuotaCooldown(freshRef, now.Add(4*time.Hour), now.Add(2*time.Minute)); accepted {
		t.Fatal("re-activated an already expired cooldown")
	}
}
