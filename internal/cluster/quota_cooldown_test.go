package cluster

import (
	"testing"
	"time"

	"gpt-load/internal/state"
)

func TestQuotaCooldownRecoveryAcrossReplicas(t *testing.T) {
	server, client := newTestClient(t)
	a := newHealthRegistry(t, healthTestEntry(1, 7))
	b := newHealthRegistry(t, healthTestEntry(1, 7))
	first := NewCredentialHealth(client, a)
	second := NewCredentialHealth(newClientForServer(t, server, "quota-peer"), b)
	ctx := t.Context()
	now := time.Now().Truncate(time.Millisecond)
	ref := mustRef(t, a, 1)
	must := func(result state.SharedHealthResult, err error) state.SharedHealthResult {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	must(first.CooldownCredential(ctx, ref, now.Add(time.Minute), 0))
	must(first.CooldownModel(ctx, ref, "model", now.Add(time.Minute), now))
	must(first.RecordFailure(ctx, ref, 1))
	for _, model := range []string{"", "model"} {
		if !must(first.CooldownQuota(ctx, ref, model, now.Add(time.Hour), now)).Accepted {
			t.Fatal("quota rejected")
		}
	}
	if err := second.Hydrate(ctx); err != nil {
		t.Fatal(err)
	}
	peerRef := mustRef(t, b, 1)
	if !sameView(viewOf(t, a, 1), viewOf(t, b, 1)) {
		t.Fatal("peer did not hydrate quota")
	}
	// Even a rejection with the same deadline is new evidence on another replica.
	if result := must(first.CooldownQuota(ctx, ref, "model", now.Add(time.Hour), now.Add(time.Second))); !result.Accepted || result.Changed {
		t.Fatalf("same deadline rejection = %#v", result)
	}
	for _, sample := range []time.Time{now, now.Add(time.Second)} {
		if must(second.RestoreObservedQuota(ctx, peerRef, sample.UnixMilli())).Accepted {
			t.Fatal("old/equal sample cleared newer rejection")
		}
	}
	if !must(second.RestoreObservedQuota(ctx, peerRef, now.Add(2*time.Second).UnixMilli())).Accepted {
		t.Fatal("fresh recovery rejected")
	}
	if err := first.Hydrate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, registry := range []*state.CredentialRegistry{a, b} {
		view := viewOf(t, registry, 1)
		if view.cooldown != now.Add(time.Minute).UnixMilli() || view.modelCooldowns["model"] != now.Add(time.Minute).UnixMilli() || !view.blacklisted || view.failures != 1 {
			t.Fatalf("quota recovery changed ordinary health: %#v", view)
		}
	}
	if must(first.CooldownQuota(ctx, ref, "", now.Add(time.Hour), now.Add(3*time.Second))).Accepted {
		t.Fatal("old in-flight quota failure accepted")
	}
	fresh := mustRef(t, a, 1)
	must(first.CooldownQuota(ctx, fresh, "", now.Add(time.Hour), now.Add(3*time.Second)))
	if must(second.RestoreObservedQuota(ctx, peerRef, now.Add(4*time.Second).UnixMilli())).Accepted {
		t.Fatal("replayed recovery cleared new quota cooldown")
	}
	must(first.Restore(ctx, fresh, true, true))
	if err := second.Hydrate(ctx); err != nil {
		t.Fatal(err)
	}
	view := viewOf(t, b, 1)
	if view.cooldown != 0 || len(view.modelCooldowns) != 0 || view.blacklisted || view.failures != 0 {
		t.Fatal("explicit restore left health state")
	}
}

func TestCalibrateQuotaCooldownShortensExtendsAndReplicatesAcrossReplicas(t *testing.T) {
	server, client := newTestClient(t)
	a := newHealthRegistry(t, healthTestEntry(1, 7))
	b := newHealthRegistry(t, healthTestEntry(1, 7))
	first := NewCredentialHealth(client, a)
	second := NewCredentialHealth(newClientForServer(t, server, "calibrate-peer"), b)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Millisecond)
	ref := mustRef(t, a, 1)

	must := func(result state.SharedHealthResult, err error) state.SharedHealthResult {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return result
	}

	// Inactive credential must reject calibration.
	if must(first.CalibrateQuotaCooldown(ctx, ref, now.Add(4*time.Hour), now)).Accepted {
		t.Fatal("calibrated inactive credential")
	}

	// Apply 5h fallback cooldown.
	fallbackUntil := now.Add(5 * time.Hour)
	if !must(first.CooldownQuota(ctx, ref, "", fallbackUntil, now)).Accepted {
		t.Fatal("initial CooldownQuota rejected")
	}

	// Shorten to authoritative 4h21m reset and replicate to peer.
	shortUntil := now.Add(4*time.Hour + 21*time.Minute)
	res := must(first.CalibrateQuotaCooldown(ctx, ref, shortUntil, now))
	if !res.Accepted || !res.Changed {
		t.Fatalf("shorten CalibrateQuotaCooldown = %+v, want accepted+changed", res)
	}
	if err := second.Hydrate(ctx); err != nil {
		t.Fatal(err)
	}
	if got := viewOf(t, b, 1).cooldown; got != shortUntil.UnixMilli() {
		t.Fatalf("peer cooldown = %d, want %d", got, shortUntil.UnixMilli())
	}

	// Extend to 20d monthly reset.
	longUntil := now.Add(20 * 24 * time.Hour)
	res = must(first.CalibrateQuotaCooldown(ctx, ref, longUntil, now.Add(time.Second)))
	if !res.Accepted || !res.Changed {
		t.Fatalf("extend CalibrateQuotaCooldown = %+v, want accepted+changed", res)
	}

	// Newer rejection rejects older observation.
	must(first.CooldownQuota(ctx, ref, "", longUntil, now.Add(10*time.Second)))
	if must(first.CalibrateQuotaCooldown(ctx, ref, shortUntil, now.Add(5*time.Second))).Accepted {
		t.Fatal("accepted stale calibration older than newer rejection")
	}

	// Manual restore rejects stale calibration even after re-cooling under new generation.
	must(first.Restore(ctx, ref, true, true))
	if must(first.CalibrateQuotaCooldown(ctx, ref, shortUntil, now.Add(20*time.Second))).Accepted {
		t.Fatal("accepted calibration after restore")
	}
	fresh := mustRef(t, a, 1)
	must(first.CooldownQuota(ctx, fresh, "", fallbackUntil, now.Add(25*time.Second)))
	if must(first.CalibrateQuotaCooldown(ctx, ref, shortUntil, now.Add(30*time.Second))).Accepted {
		t.Fatal("accepted calibration with pre-restore generation")
	}

	// Expired cooldown must not be re-activated.
	if must(first.CalibrateQuotaCooldown(ctx, fresh, now.Add(10*time.Hour), fallbackUntil.Add(time.Second))).Accepted {
		t.Fatal("re-activated an already expired cooldown in Redis")
	}
}
