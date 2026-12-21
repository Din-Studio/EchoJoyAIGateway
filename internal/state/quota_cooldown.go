package state

import (
	"strings"
	"time"
)

// SetQuotaCooldown 将限额与其他原因的冷却分别保存，空模型表示账号级限额。
func (r *CredentialRegistry) SetQuotaCooldown(ref CredentialRef, model string, until, now time.Time) (bool, bool) {
	if strings.TrimSpace(model) != model || model != "" && !until.After(now) {
		return false, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.entryLocked(ref.ID)
	if !ok || entry.GroupID != ref.GroupID || entry.IdentityGeneration != ref.IdentityGeneration ||
		entry.QuotaCooldownGeneration != ref.QuotaCooldownGeneration {
		return false, false
	}
	// 未延长截止时间的拒绝也是新证据，不能让更早的缓冲样本解除冷却。
	if now.After(entry.lastQuotaRejectedAt) {
		entry.lastQuotaRejectedAt = now
	}
	if model == "" {
		if !until.After(entry.QuotaCooldownUntil) {
			return true, false
		}
		entry.QuotaCooldownUntil = until
		r.scheduling.SyncCredential(runtimeView(entry))
		return true, true
	}
	pruneModelCooldowns(entry.QuotaModelCooldowns, now)
	if !until.After(entry.QuotaModelCooldowns[model]) {
		return true, false
	}
	if entry.QuotaModelCooldowns == nil {
		entry.QuotaModelCooldowns = make(map[string]time.Time)
	}
	entry.QuotaModelCooldowns[model] = until
	return true, true
}

// CalibrateQuotaCooldown replaces an active account-wide quota cooldown with an
// authoritative upstream reset deadline (allowing both shortening and extending),
// while rejecting stale observations after a newer rejection or recovery.
func (r *CredentialRegistry) CalibrateQuotaCooldown(ref CredentialRef, until, observedAt time.Time) (bool, bool) {
	if until.IsZero() || observedAt.IsZero() {
		return false, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.entryLocked(ref.ID)
	if !ok || entry.GroupID != ref.GroupID || entry.IdentityGeneration != ref.IdentityGeneration ||
		entry.QuotaCooldownGeneration != ref.QuotaCooldownGeneration {
		return false, false
	}
	observedMS := observedAt.UnixMilli()
	rejectedMS := entry.lastQuotaRejectedAt.UnixMilli()
	currentMS := entry.QuotaCooldownUntil.UnixMilli()
	if entry.QuotaCooldownUntil.IsZero() || observedMS < rejectedMS || currentMS <= observedMS {
		return false, false
	}
	if entry.QuotaCooldownUntil.Equal(until) {
		return true, false
	}
	entry.QuotaCooldownUntil = until
	r.scheduling.SyncCredential(runtimeView(entry))
	return true, true
}

// RestoreObservedQuotaCooldowns 仅在额度样本严格晚于最近拒绝时恢复两级冷却。
func (r *CredentialRegistry) RestoreObservedQuotaCooldowns(credentialID uint, observedAtMS int64) bool {
	if observedAtMS <= 0 {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.entryLocked(credentialID)
	if !ok || !time.UnixMilli(observedAtMS).After(entry.lastQuotaRejectedAt) {
		return false
	}
	entry.QuotaCooldownUntil = time.Time{}
	entry.QuotaModelCooldowns = nil
	// 即使当前没有冷却，也阻止恢复前的在途限额结果写回。
	entry.QuotaCooldownGeneration++
	r.scheduling.SyncCredential(runtimeView(entry))
	return true
}

func effectiveCooldownUntil(entry *CredentialEntry) time.Time {
	if entry.QuotaCooldownUntil.After(entry.CooldownUntil) {
		return entry.QuotaCooldownUntil
	}
	return entry.CooldownUntil
}

func effectiveModelCooldowns(entry *CredentialEntry) map[string]time.Time {
	limits := cloneModelCooldowns(entry.ModelCooldowns)
	if len(entry.QuotaModelCooldowns) > 0 && limits == nil {
		limits = make(map[string]time.Time, len(entry.QuotaModelCooldowns))
	}
	for model, until := range entry.QuotaModelCooldowns {
		if until.After(limits[model]) {
			limits[model] = until
		}
	}
	return limits
}
