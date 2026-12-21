package gateway

import (
	"context"
	"time"

	"gpt-load/internal/health"
	"gpt-load/internal/state"
)

const (
	quotaCooldownCalibrationTimeout = 5 * time.Second
	maxConcurrentQuotaCalibrations  = 8
)

// QuotaCooldownCalibrationInput carries the bounded context needed by a
// channel-owned quota calibrator after a credential enters fallback HTTP 429 cooldown.
type QuotaCooldownCalibrationInput struct {
	GroupID      uint
	Credential   state.CredentialRef
	AttemptNow   time.Time
	ErrorType    string
	FallbackWait time.Duration
}

// QuotaCooldownCalibrator refines a fallback HTTP 429 credential cooldown using
// an authoritative upstream quota observation.
type QuotaCooldownCalibrator interface {
	CalibrateQuotaCooldown(ctx context.Context, input QuotaCooldownCalibrationInput)
}

// SetQuotaCooldownCalibrator installs the optional asynchronous calibrator
// invoked when a channel declares observation-backed HTTP 429 cooldown calibration.
func (handler *Handler) SetQuotaCooldownCalibrator(calibrator QuotaCooldownCalibrator) {
	if handler == nil {
		return
	}
	handler.quotaCalibrator = calibrator
}

func (handler *Handler) maybeCalibrateQuotaCooldown(
	group state.GroupView,
	ref state.CredentialRef,
	decision health.Decision,
	result UpstreamResult,
	attemptNow time.Time,
) {
	if handler == nil || handler.quotaCalibrator == nil || !group.CalibrateHTTP429Cooldown {
		return
	}
	if decision.Effect != health.EffectCooldownCredential || !decision.QuotaCooldown {
		return
	}
	if ref.ID == 0 || group.ID == 0 {
		return
	}
	if handler.calibrationSlots != nil {
		select {
		case handler.calibrationSlots <- struct{}{}:
		default:
			return
		}
	}
	input := QuotaCooldownCalibrationInput{
		GroupID:      group.ID,
		Credential:   ref,
		AttemptNow:   attemptNow,
		ErrorType:    upstreamErrorType(result),
		FallbackWait: nonQuota429FallbackWait(group, result, attemptNow),
	}
	calibrator := handler.quotaCalibrator
	handler.calibrationWG.Add(1)
	go func() {
		defer handler.calibrationWG.Done()
		if handler.calibrationSlots != nil {
			defer func() { <-handler.calibrationSlots }()
		}
		ctx, cancel := context.WithTimeout(context.Background(), quotaCooldownCalibrationTimeout)
		defer cancel()
		calibrator.CalibrateQuotaCooldown(ctx, input)
	}()
}

func upstreamErrorType(result UpstreamResult) string {
	if result.ExecutionError == nil {
		return ""
	}
	return result.ExecutionError.Type
}

func nonQuota429FallbackWait(group state.GroupView, result UpstreamResult, now time.Time) time.Duration {
	wait := fixedCooldown
	if result.ExecutionError != nil && result.ExecutionError.RetryAfter > wait {
		wait = result.ExecutionError.RetryAfter
	}
	header := result.Header
	if len(header) == 0 && result.ExecutionError != nil {
		header = result.ExecutionError.Header
	}
	if until, ok := health.ParseExplicitRetryAfter(header, now); ok {
		if delta := until.Sub(now); delta > wait {
			wait = delta
		}
	}
	if group.HTTP429CredentialCooldown > 0 && wait > group.HTTP429CredentialCooldown {
		wait = group.HTTP429CredentialCooldown
	}
	return wait
}
