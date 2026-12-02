package subscription

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"gorm.io/gorm"

	"gpt-load/internal/state"
	"gpt-load/internal/storage/models"
	providerobservation "gpt-load/internal/subscription/providers/observation"
)

// passiveQuotaFlushBatchSize bounds how many credentials one
// FlushPassiveQuotaObservations call processes, matching the "one bounded
// batch per worker cycle" contract shared with RequestLog's own checkpoints.
const passiveQuotaFlushBatchSize = 20

// FlushPassiveQuotaObservations persists up to one bounded batch of pending
// passive quota observations into credential_observations and reports
// whether work is ready for another wake-up.
// Unresolved history remains buffered but does not request an immediate wake;
// a later worker wake retries source lookup after its cooldown.
// Each credential is its own independent transaction-free conditional update: it
// only ever touches snapshot_json, observed_at_ms, and updated_at_ms. State,
// plan/account summaries, reset credits, and the most recent active
// attempt/error metadata are always left untouched. A credential with no
// existing observation row, a stale identity generation, or neither credits nor a matching window
// in the row is discarded without writing anything, since manual
// or automatic active observation remains the sole owner of window creation.
func (manager *CredentialManager) FlushPassiveQuotaObservations(ctx context.Context) (bool, error) {
	if manager == nil || manager.passiveQuota == nil || manager.db == nil {
		return false, nil
	}
	batch := manager.passiveQuota.dirtyObservations(passiveQuotaFlushBatchSize)
	var snapshotErr error
	for _, observation := range batch {
		if err := manager.flushOnePassiveQuotaObservation(ctx, observation); err != nil {
			snapshotErr = err
			break
		}
	}
	historyRemaining, err := manager.flushQuotaHistory(ctx)
	return len(manager.passiveQuota.dirtyObservations(1)) > 0 || historyRemaining, errors.Join(snapshotErr, err)
}

func (manager *CredentialManager) flushOnePassiveQuotaObservation(
	ctx context.Context,
	observation PassiveQuotaObservation,
) error {
	var err error
	var recoveryRef state.CredentialRef
	var recoveryAtMS int64
	// 身份校验、CAS 重试和额度投影必须与目标切换处于同一互斥边界，
	// 避免旧目标已落盘的结果在切换之后继续写入新目标的运行时额度。
	manager.mutations.Do(observation.CredentialID, func() {
		recoveryRef, recoveryAtMS, err = manager.flushOnePassiveQuotaObservationLocked(ctx, observation)
	})
	if err == nil && recoveryAtMS > 0 {
		if _, healthErr := manager.health.RestoreObservedQuota(ctx, recoveryRef, recoveryAtMS); healthErr != nil {
			manager.logSharedHealthUnavailable(observation.CredentialID, "restore_observed_quota", healthErr)
			manager.mutations.Do(observation.CredentialID, func() {
				if current, ok := manager.registry.CredentialRef(observation.CredentialID); ok && current.IdentityGeneration == recoveryRef.IdentityGeneration && current.QuotaCooldownGeneration == recoveryRef.QuotaCooldownGeneration {
					manager.registry.RestoreObservedQuotaCooldowns(observation.CredentialID, recoveryAtMS)
				}
			})
		}
	}
	return err
}

func (manager *CredentialManager) flushOnePassiveQuotaObservationLocked(
	ctx context.Context,
	observation PassiveQuotaObservation,
) (state.CredentialRef, int64, error) {
	if manager.registry == nil {
		return state.CredentialRef{}, 0, nil
	}
	ref, ok := manager.registry.CredentialRef(observation.CredentialID)
	if !ok || ref.IdentityGeneration != observation.IdentityGeneration {
		manager.passiveQuota.ack(observation.CredentialID, observation.Version)
		return ref, 0, nil
	}
	for attempt := 0; attempt < 2; attempt++ {
		var row models.CredentialObservation
		err := manager.db.WithContext(ctx).Take(&row, "credential_id = ?", observation.CredentialID).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				manager.passiveQuota.ack(observation.CredentialID, observation.Version)
				return ref, 0, nil
			}
			return ref, 0, fmt.Errorf("read credential observation %d: %w", observation.CredentialID, err)
		}
		merge, observedAtMS, mergeErr := mergePassiveQuotaSamples(row.SnapshotJSON, row.ObservedAtMS, observation)
		if mergeErr != nil {
			// A snapshot this malformed cannot be repaired by retrying the
			// same merge; drop the observation instead of retrying forever.
			manager.passiveQuota.ack(observation.CredentialID, observation.Version)
			return ref, 0, nil
		}
		if !merge.Matched {
			// 没有点数、也未能唯一匹配已有窗口的样本不能推进同步时间。
			// 窗口创建和身份变更仍由主动观测负责。
			manager.passiveQuota.ack(observation.CredentialID, observation.Version)
			return ref, 0, nil
		}
		// A matched window whose values did not move is still evidence the
		// credential was observed just now, so the sync time advances even
		// when the snapshot itself stays byte-identical.
		updates := map[string]any{
			"updated_at_ms": manager.now().UnixMilli(),
		}
		if merge.WindowMatched {
			updates["observed_at_ms"] = observedAtMS
		}
		if merge.Changed {
			updates["snapshot_json"] = models.JSON(merge.Encoded)
		}
		// Active writes change the version; passive writes can share both that
		// version and updated_at_ms. Compare the snapshot and observation time
		// too, so another replica's same-millisecond write forces a fresh merge.
		result := manager.db.WithContext(ctx).Model(&models.CredentialObservation{}).
			Where(
				"credential_id = ? AND observation_version = ? AND updated_at_ms = ? AND snapshot_json::jsonb = ?::jsonb AND observed_at_ms IS NOT DISTINCT FROM ?",
				observation.CredentialID, row.ObservationVersion, row.UpdatedAtMS, string(row.SnapshotJSON), row.ObservedAtMS,
			).
			Updates(updates)
		if result.Error != nil {
			return ref, 0, fmt.Errorf("update credential observation %d: %w", observation.CredentialID, result.Error)
		}
		if result.RowsAffected == 1 {
			manager.passiveQuota.ack(observation.CredentialID, observation.Version)
			if row.State == models.CredentialObservationFresh {
				manager.registry.ApplyQuotaWindows(observation.CredentialID, merge.Windows)
				if merge.Recovered {
					return ref, merge.RecoveredAtMS, nil
				}
			}
			return ref, 0, nil
		}
		// An active refresh or a reset committed between our read and our
		// write. Retry once against the row it left behind.
	}
	return ref, 0, fmt.Errorf("passive quota observation for credential %d conflicted with a concurrent write", observation.CredentialID)
}

// mergePassiveQuotaSamples 按原始时间处理握手和事件，再通过同一次 CAS 写入。
// 窗口内各字段组和点数独立比较时间，行时间仅记录窗口观测；同毫秒保留已落盘结果。
func mergePassiveQuotaSamples(raw []byte, storedAtMS *int64, observation PassiveQuotaObservation) (passiveQuotaMerge, int64, error) {
	return mergePassiveQuota(raw, storedAtMS, true,
		observation.Preceding,
		&PassiveQuotaSample{ObservedAtMS: observation.ObservedAtMS, Windows: observation.Windows, Credits: observation.Credits},
	)
}

// passiveQuotaMerge is the outcome of overlaying one or more responses' windows
// onto a stored snapshot. Matched and Changed are distinct on purpose: a
// response that names a tracked window but repeats its values is still a fresh
// observation of that credential, while a response naming no tracked window is
// no observation of this snapshot at all.
type passiveQuotaMerge struct {
	Encoded       []byte
	Windows       []providerobservation.QuotaWindow
	Matched       bool
	WindowMatched bool
	Changed       bool
	Recovered     bool
	RecoveredAtMS int64
}

// mergePassiveQuota 一次解码快照并顺序应用所有样本，最后仅在观测数据变化时编码一次；
// 无变化时直接返回原始 raw，保持字节不变。
// 窗口内各字段组和点数独立比较时间，行时间仅记录窗口观测；与已落盘基线同毫秒时保留落盘值，
// 同批次握手与事件同毫秒时允许事件覆盖未提交的握手。
func mergePassiveQuota(
	raw []byte,
	storedAtMS *int64,
	trackTimes bool,
	samples ...*PassiveQuotaSample,
) (passiveQuotaMerge, int64, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return passiveQuotaMerge{}, 0, fmt.Errorf("decode credential observation snapshot: %w", err)
	}
	windowsRaw, ok := fields["quota_windows"]
	if !ok {
		return passiveQuotaMerge{}, 0, errors.New("credential observation snapshot has no quota_windows field")
	}
	var existing []providerobservation.QuotaWindow
	if err := json.Unmarshal(windowsRaw, &existing); err != nil {
		return passiveQuotaMerge{}, 0, fmt.Errorf("decode credential observation quota windows: %w", err)
	}
	var legacyQuotaObservedAtMS *int64
	if encoded, present := fields["quota_observed_at_ms"]; present {
		if err := json.Unmarshal(encoded, &legacyQuotaObservedAtMS); err != nil {
			return passiveQuotaMerge{}, 0, fmt.Errorf("decode credential observation quota time: %w", err)
		}
	}
	var windowTimes []providerobservation.QuotaWindowObservationTimes
	if encoded, present := fields["quota_window_observed_at_ms"]; present {
		if err := json.Unmarshal(encoded, &windowTimes); err != nil {
			return passiveQuotaMerge{}, 0, fmt.Errorf("decode credential observation window times: %w", err)
		}
	}
	hasWindowTimes := len(windowTimes) > 0
	if hasWindowTimes && len(windowTimes) != len(existing) {
		return passiveQuotaMerge{}, 0, errors.New("credential observation window times do not match windows")
	}
	var storedCredits *providerobservation.CreditSummary
	if encoded, present := fields["credits"]; present {
		if err := json.Unmarshal(encoded, &storedCredits); err != nil {
			return passiveQuotaMerge{}, 0, fmt.Errorf("decode credential credit summary: %w", err)
		}
	}

	windowBaselineMS := storedAtMS
	if legacyQuotaObservedAtMS != nil {
		windowBaselineMS = legacyQuotaObservedAtMS
	}
	var observedAtMS int64
	if windowBaselineMS != nil {
		observedAtMS = *windowBaselineMS
	}
	creditAtMS := storedAtMS
	if storedCredits != nil && storedCredits.ObservedAtMS != nil {
		creditAtMS = storedCredits.ObservedAtMS
	}

	var floorTimes []providerobservation.QuotaWindowObservationTimes
	if hasWindowTimes {
		floorTimes = append([]providerobservation.QuotaWindowObservationTimes(nil), windowTimes...)
	} else {
		// 旧快照的未命中窗口沿用写入前的基线，不能借用其他窗口的新时间。
		windowTimes = make([]providerobservation.QuotaWindowObservationTimes, len(existing))
		if windowBaselineMS != nil {
			baseline := providerobservation.QuotaWindowObservationTimes{
				Usage: *windowBaselineMS, State: *windowBaselineMS, Reset: *windowBaselineMS,
			}
			floorTimes = make([]providerobservation.QuotaWindowObservationTimes, len(existing))
			for index := range windowTimes {
				windowTimes[index] = baseline
				floorTimes[index] = baseline
			}
		}
	}

	merged := append([]providerobservation.QuotaWindow(nil), existing...)
	windowObservedAtMS := make([]int64, len(existing))
	currentCredits := storedCredits
	outcome := passiveQuotaMerge{Encoded: raw, Windows: existing}
	windowsChanged, timesChanged := false, false

	for _, sample := range samples {
		if sample == nil {
			continue
		}
		patches := sample.Windows
		credits := cloneCreditSummary(sample.Credits)
		if credits != nil && trackTimes {
			if credits.ObservedAtMS == nil {
				credits.ObservedAtMS = cloneInt64(&sample.ObservedAtMS)
			}
			// Compare with the stored floor, not the preceding handshake: an
			// event in the same millisecond supersedes its uncommitted handshake.
			// 旧快照没有点数时间时沿用总时间，避免恢复主动刷新已清除的旧余额。
			if creditAtMS != nil && *credits.ObservedAtMS <= *creditAtMS {
				credits = nil
			}
		}
		if len(patches) == 0 && credits == nil {
			continue
		}
		if len(patches) > 0 {
			positions := make([]int, len(patches))
			namedTargets := make(map[int]bool)
			matches := make(map[int]int, len(patches))
			for index, patch := range patches {
				position := matchPassiveQuotaWindow(existing, patch)
				positions[index] = position
				if position >= 0 && patch.SourceName != "" {
					namedTargets[position] = true
				}
			}
			for index, position := range positions {
				if position < 0 {
					continue
				}
				// 仅 WS 带有 SourceName。来源解析后，同一目标的顶层副本让位给具名窗口；
				// 不同来源、不同周期不会互相去重，数值差异也不改变这一优先级。
				if patches[index].SourceName == "" && namedTargets[position] {
					positions[index] = -1
					continue
				}
				matches[position]++
			}
			sampleWindowMatched := false
			for index, patch := range patches {
				position := positions[index]
				// 多个响应窗口指向同一目标也是歧义，不能取最后一个值覆盖。
				if position < 0 || matches[position] != 1 {
					continue
				}
				previous := merged[position]
				// primary/secondary 只是上游槽位；周期冲突时连用量、重置时间和状态也不能合并。
				if previous.WindowSeconds != nil && patch.WindowSeconds != nil &&
					*previous.WindowSeconds != *patch.WindowSeconds {
					continue
				}
				if trackTimes {
					times := &windowTimes[position]
					if previous.SourceID != "" || hasWindowTimes {
						hasFloor := len(floorTimes) == len(existing)
						// 与已落盘基线同毫秒时保留落盘值；同批次握手与事件同毫秒时允许事件覆盖握手。
						if (hasFloor && sample.ObservedAtMS <= floorTimes[position].Usage) || sample.ObservedAtMS < times.Usage {
							patch.Used, patch.Limit, patch.Remaining, patch.Utilization = nil, nil, nil, nil
						}
						if (hasFloor && sample.ObservedAtMS <= floorTimes[position].State) || sample.ObservedAtMS < times.State {
							patch.State = ""
						}
						if (hasFloor && sample.ObservedAtMS <= floorTimes[position].Reset) || sample.ObservedAtMS < times.Reset {
							patch.ResetAtMS = nil
						}
						stateObserved := patch.State != "" && patch.State != "unknown"
						if patch.Utilization == nil && !stateObserved && patch.ResetAtMS == nil {
							continue
						}
						if patch.Utilization != nil {
							times.Usage = sample.ObservedAtMS
						}
						if stateObserved {
							times.State = sample.ObservedAtMS
						}
						if patch.ResetAtMS != nil {
							times.Reset = sample.ObservedAtMS
						}
						timesChanged = true
					} else if windowBaselineMS != nil && sample.ObservedAtMS <= *windowBaselineMS {
						continue
					}
				}
				outcome.Matched = true
				outcome.WindowMatched = true
				sampleWindowMatched = true
				if patch.Utilization != nil {
					windowObservedAtMS[position] = sample.ObservedAtMS
				}
				patch.ID = previous.ID // 响应槽位可以变化，卡片窗口身份不变。
				next := providerobservation.MergeQuotaWindow(previous, patch)
				if !reflect.DeepEqual(next, previous) {
					windowsChanged = true
				}
				merged[position] = next
			}
			if sampleWindowMatched {
				observedAtMS = max(observedAtMS, sample.ObservedAtMS)
			}
		}
		if credits != nil {
			var next providerobservation.CreditSummary
			if currentCredits != nil {
				next = *currentCredits
			}
			next.ObservedAtMS = credits.ObservedAtMS
			if credits.Balance != "" {
				next.Balance = credits.Balance
			}
			if credits.HasCredits != nil {
				next.HasCredits = credits.HasCredits
			}
			if credits.Unlimited != nil {
				next.Unlimited = credits.Unlimited
			}
			outcome.Matched = true
			updated := next
			currentCredits = &updated
		}
	}

	creditsChanged := !reflect.DeepEqual(storedCredits, currentCredits)
	legacyRemoved := false
	if outcome.WindowMatched && legacyQuotaObservedAtMS != nil {
		delete(fields, "quota_observed_at_ms")
		legacyRemoved = true
	}
	outcome.Changed = windowsChanged || timesChanged || creditsChanged || legacyRemoved
	if !outcome.Changed {
		return outcome, observedAtMS, nil
	}
	if windowsChanged {
		encodedWindows, err := json.Marshal(merged)
		if err != nil {
			return passiveQuotaMerge{}, 0, fmt.Errorf("encode credential observation quota windows: %w", err)
		}
		fields["quota_windows"] = encodedWindows
	}
	if timesChanged {
		encodedTimes, err := json.Marshal(windowTimes)
		if err != nil {
			return passiveQuotaMerge{}, 0, fmt.Errorf("encode credential observation window times: %w", err)
		}
		fields["quota_window_observed_at_ms"] = encodedTimes
	}
	if creditsChanged {
		encodedCredits, err := json.Marshal(currentCredits)
		if err != nil {
			return passiveQuotaMerge{}, 0, fmt.Errorf("encode credential credit summary: %w", err)
		}
		fields["credits"] = encodedCredits
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return passiveQuotaMerge{}, 0, fmt.Errorf("encode credential observation snapshot: %w", err)
	}
	outcome.Encoded, outcome.Windows = encoded, merged

	// 同次落盘只比较原始基线与最终窗口，不将中间样本视为一次独立恢复。
	if trackTimes && windowsChanged {
		candidate := append([]providerobservation.QuotaWindow(nil), merged...)
		for index := range candidate {
			candidate[index].State = ""
		}
		for index, window := range merged {
			if windowObservedAtMS[index] == 0 || window.State != "available" {
				continue
			}
			// 保留完整窗口集合校验唯一性，只取真正恢复窗口自己的用量观测时间。
			candidate[index].State = window.State
			if providerobservation.QuotaRecovered(existing, candidate) {
				outcome.Recovered = true
				outcome.RecoveredAtMS = max(outcome.RecoveredAtMS, windowObservedAtMS[index])
			}
			candidate[index].State = ""
		}
	}
	return outcome, observedAtMS, nil
}

// matchPassiveQuotaWindow 按来源和实际周期对齐主动/被动数据；槽位不参与推断。
// 其他未提供 SourceID 的渠道保留 ID 匹配，但不能覆盖带来源标识的窗口。
func matchPassiveQuotaWindow(windows []providerobservation.QuotaWindow, patch providerobservation.QuotaWindow) int {
	if patch.SourceID == "" && patch.SourceName != "" {
		patch.SourceID = passiveQuotaSourceByName(windows, patch)
		if patch.SourceID == "" {
			return -1
		}
	}
	return providerobservation.MatchQuotaWindow(windows, patch)
}

// Codex WS 的附加额度只报告原始 limit_name。利用主动观测已保存的名称和周期
// 解析来源，再走既有 SourceID 匹配；不使用格式化后的 Label，也不推测名称别名。
func passiveQuotaSourceByName(windows []providerobservation.QuotaWindow, patch providerobservation.QuotaWindow) string {
	if patch.WindowSeconds == nil || *patch.WindowSeconds <= 0 {
		return ""
	}
	sourceID := ""
	matched := false
	for _, window := range windows {
		if window.Scope == "account" || window.Scope != patch.SourceName ||
			window.WindowSeconds == nil || *window.WindowSeconds != *patch.WindowSeconds {
			continue
		}
		if matched {
			return ""
		}
		matched = true
		sourceID = window.SourceID
	}
	return sourceID
}
