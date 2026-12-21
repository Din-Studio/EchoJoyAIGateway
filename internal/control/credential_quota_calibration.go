package control

import (
	"context"
	"strings"
	"time"

	"github.com/sirupsen/logrus"

	"gpt-load/internal/channel"
	"gpt-load/internal/channel/spec"
	"gpt-load/internal/state"
	"gpt-load/internal/storage/models"
	subscriptionruntime "gpt-load/internal/subscription/runtime"
)

// QuotaCooldownCalibrationInput carries the data-plane HTTP 429 trigger used to
// refine a fallback credential cooldown from an authoritative quota observation.
type QuotaCooldownCalibrationInput struct {
	GroupID      uint
	Credential   state.CredentialRef
	AttemptNow   time.Time
	ErrorType    string
	FallbackWait time.Duration
}

func (s *Service) supportsQuotaObservation(group models.Group) bool {
	if s == nil || s.subscriptions == nil || group.ChannelID == "" {
		return false
	}
	_, supported := s.subscriptions.QuotaObservation(channel.ID(group.ChannelID))
	return supported
}

func (s *Service) loadsCredentialObservation(group models.Group) bool {
	return normalizeGroupConnectionType(group.ConnectionType) == models.ConnectionTypeSubscription ||
		s.supportsQuotaObservation(group)
}

func (s *Service) channelCalibratesHTTP429Cooldown(channelID channel.ID) bool {
	if s == nil || s.channelRegistry == nil || channelID == "" {
		return false
	}
	policy, ok := s.channelRegistry.RateLimitPolicy(channelID)
	return ok && policy.CalibrateCooldownWithObservation
}

func (s *Service) prepareObservationCredential(
	ctx context.Context,
	group models.Group,
	credential models.Credential,
) (subscriptionruntime.Credential, error) {
	if normalizeGroupConnectionType(group.ConnectionType) == models.ConnectionTypeSubscription {
		return s.prepareStoredSubscriptionCredential(ctx, group, credential)
	}
	canonical, apiKey, err := s.decodeCredential(group, credential)
	if err != nil {
		return subscriptionruntime.Credential{}, err
	}
	defer clear(canonical)
	var secrets []string
	if apiKey != "" {
		secrets = []string{apiKey}
	}
	return subscriptionruntime.NewCredential(
		canonical,
		"",
		subscriptionruntime.Account{},
		time.Time{},
		false,
		secrets,
	), nil
}

// CalibrateQuotaCooldown refreshes the credential's quota observation after a
// fallback HTTP 429 cooldown and aligns QuotaCooldownUntil with the upstream
// reset time (or shortens non-quota transient 429s when all windows remain available).
func (s *Service) CalibrateQuotaCooldown(ctx context.Context, input QuotaCooldownCalibrationInput) {
	if s == nil || input.GroupID == 0 || input.Credential.ID == 0 {
		return
	}
	minStartMS := int64(0)
	if !input.AttemptNow.IsZero() {
		minStartMS = input.AttemptNow.UTC().UnixMilli()
	}
	response, observationStartedMS, err := s.refreshCredentialObservationWithMinStart(
		ctx,
		input.GroupID,
		input.Credential.ID,
		observationRefreshCalibration,
		nil,
		minStartMS,
		&input.Credential,
	)
	if err != nil {
		logrus.WithError(err).
			WithFields(logrus.Fields{
				"group_id":      input.GroupID,
				"credential_id": input.Credential.ID,
			}).
			Warn("Quota cooldown calibration observation failed; keeping fallback cooldown")
		return
	}
	if response.State != string(models.CredentialObservationFresh) || response.Snapshot == nil || observationStartedMS <= 0 {
		return
	}
	now := s.now().UTC()
	if _, exhausted := authoritativeExhaustedResetUntil(response.Snapshot.QuotaWindows, now); exhausted {
		// Already calibrated inside refreshCredentialObservationOnce.
		return
	}
	if hasExhaustedAccountWindow(response.Snapshot.QuotaWindows) || isQuotaExhaustedErrorType(input.ErrorType) {
		return
	}
	if !allAccountWindowsAvailable(response.Snapshot.QuotaWindows) {
		return
	}
	wait := input.FallbackWait
	if wait <= 0 {
		wait = time.Minute
	}
	base := input.AttemptNow
	if base.IsZero() {
		base = now
	}
	s.applyCalibratedQuotaCooldown(ctx, input.Credential, base.Add(wait), time.UnixMilli(observationStartedMS).UTC())
}

func (s *Service) applyCalibratedQuotaCooldown(
	ctx context.Context,
	ref state.CredentialRef,
	until time.Time,
	observedAt time.Time,
) {
	if s == nil || ref.ID == 0 || until.IsZero() || observedAt.IsZero() {
		return
	}
	if s.sharedHealth != nil {
		if _, err := s.sharedHealth.CalibrateQuotaCooldown(ctx, ref, until, observedAt); err == nil {
			return
		} else {
			logrus.WithError(err).
				WithField("credential_id", ref.ID).
				Warn("Shared quota cooldown calibration unavailable; applying locally")
		}
	}
	if s.mutations != nil && s.registry != nil {
		s.mutations.Do(ref.ID, func() {
			s.registry.CalibrateQuotaCooldown(ref, until, observedAt)
		})
	} else if s.registry != nil {
		s.registry.CalibrateQuotaCooldown(ref, until, observedAt)
	}
}

func authoritativeExhaustedResetUntil(windows []ObservationQuotaWindow, now time.Time) (time.Time, bool) {
	var latest time.Time
	for _, window := range windows {
		if window.Scope != "account" || window.State != "exhausted" || window.ResetAtMS == nil || *window.ResetAtMS <= 0 {
			continue
		}
		candidate := time.UnixMilli(*window.ResetAtMS).UTC()
		if !candidate.After(now) {
			continue
		}
		if latest.IsZero() || candidate.After(latest) {
			latest = candidate
		}
	}
	if latest.IsZero() {
		return time.Time{}, false
	}
	maxUntil := now.Add(spec.MaxHTTP429CredentialCooldown)
	if latest.After(maxUntil) {
		latest = maxUntil
	}
	return latest, true
}

func hasExhaustedAccountWindow(windows []ObservationQuotaWindow) bool {
	for _, window := range windows {
		if window.Scope == "account" && window.State == "exhausted" {
			return true
		}
	}
	return false
}

func allAccountWindowsAvailable(windows []ObservationQuotaWindow) bool {
	seenAccount := false
	for _, window := range windows {
		if window.Scope != "account" {
			continue
		}
		seenAccount = true
		if window.State != "available" {
			return false
		}
	}
	return seenAccount
}

func isQuotaExhaustedErrorType(errorType string) bool {
	return strings.EqualFold(strings.TrimSpace(errorType), "exceeded_current_quota_error")
}
