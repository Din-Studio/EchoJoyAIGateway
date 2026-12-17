package health

import (
	"context"
	"net/http"
	"testing"
	"time"

	"gpt-load/internal/execution"
)

func TestJudgeExecutionUsesNeutralEvidenceAndReplayBoundary(t *testing.T) {
	type Result struct {
		Category      FailureCategory
		Action        Action
		CooldownUntil time.Time
	}
	now := time.Date(2026, time.August, 9, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		attempt ExecutionAttempt
		want    Result
	}{
		{
			name: "downstream cancellation always terminates",
			attempt: ExecutionAttempt{
				DownstreamErr: context.Canceled,
				Evidence:      evidence(execution.ErrorKindTransport, 0, "dial failed"),
			},
			want: Result{Category: FailureCategoryDownstreamCancel, Action: ActionTerminate},
		},
		{
			name: "committed response never retries",
			attempt: ExecutionAttempt{
				DispatchState:       execution.DispatchMaybeSent,
				DownstreamCommitted: true,
				Evidence:            evidence(execution.ErrorKindHTTP, http.StatusTooManyRequests, "rate limited"),
			},
			want: Result{Category: FailureCategoryRateLimited, Action: ActionTerminate},
		},
		{
			name: "clean committed response is successful",
			attempt: ExecutionAttempt{
				DownstreamCommitted: true,
				StatusCode:          http.StatusOK,
			},
			want: Result{Category: FailureCategoryOK, Action: ActionTerminate},
		},
		{
			name: "not sent transport error skips group",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchNotSent,
				Evidence:      evidence(execution.ErrorKindTransport, 0, "dial failed"),
			},
			want: Result{Category: FailureCategoryUpstreamHostError, Action: ActionSkipGroup},
		},
		{
			name: "not sent timeout skips group",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchNotSent,
				Evidence:      evidence(execution.ErrorKindTimeout, 0, "connect timeout"),
			},
			want: Result{Category: FailureCategoryUpstreamHostError, Action: ActionSkipGroup},
		},
		{
			name: "not sent subscription reauthorization retries another credential",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchNotSent,
				Evidence: &execution.ErrorEvidence{
					Kind: execution.ErrorKindProvider,
					Hint: execution.FailureHintReauthorizationRequired,
				},
			},
			want: Result{Category: FailureCategoryAuthenticationRequired, Action: ActionRetry},
		},
		{
			name: "not sent retryable credential refresh retries another credential",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchNotSent,
				Now:           now,
				Evidence: &execution.ErrorEvidence{
					Kind:       execution.ErrorKindHTTP,
					Hint:       execution.FailureHintRefreshUnavailable,
					OriginHint: execution.ErrorOriginUpstream,
					ScopeHint:  execution.ErrorScopeCredential,
					Code:       "refresh_temporarily_unavailable",
					RetryAfter: 30 * time.Minute,
				},
			},
			want: Result{
				Category: FailureCategoryUpstreamHostError, Action: ActionCooldownCredential,
				CooldownUntil: now.Add(30 * time.Minute),
			},
		},
		{
			name: "maybe sent transport error is ambiguous",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				Evidence:      evidence(execution.ErrorKindTransport, 0, "connection reset"),
			},
			want: Result{Category: FailureCategoryAmbiguous, Action: ActionTerminate},
		},
		{
			name: "maybe sent timeout is ambiguous",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				Evidence:      evidence(execution.ErrorKindTimeout, 0, "response timeout"),
			},
			want: Result{Category: FailureCategoryAmbiguous, Action: ActionTerminate},
		},
		{
			name: "rate limit cools credential using evidence duration",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusTooManyRequests,
				Now:           now,
				Evidence: &execution.ErrorEvidence{
					Kind:       execution.ErrorKindHTTP,
					StatusCode: http.StatusTooManyRequests,
					Summary:    "rate limited",
					RetryAfter: 12 * time.Second,
				},
			},
			want: Result{
				Category:      FailureCategoryRateLimited,
				Action:        ActionRetry,
				CooldownUntil: now.Add(12 * time.Second),
			},
		},
		{
			name: "request-scoped 429 terminates without credential penalty",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusTooManyRequests,
				Now:           now,
				Evidence: &execution.ErrorEvidence{
					Kind:       execution.ErrorKindHTTP,
					Hint:       execution.FailureHintRequestRejected,
					StatusCode: http.StatusTooManyRequests,
					Type:       "rate_limit_error",
					Summary:    "usage credits are required for fast mode",
				},
			},
			want: Result{Category: FailureCategoryClientError, Action: ActionTerminate},
		},
		{
			name: "candidate rejection retries without credential penalty",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusForbidden,
				Now:           now,
				Evidence: &execution.ErrorEvidence{
					Kind:         execution.ErrorKindHTTP,
					Hint:         execution.FailureHintCandidateUnavailable,
					StatusCode:   http.StatusForbidden,
					ReplaySafety: execution.ReplaySafetyRejectedBeforeProcessing,
					Summary:      "candidate is unavailable",
				},
			},
			want: Result{Category: FailureCategoryModelUnavailable, Action: ActionRetry},
		},
		{
			name: "unsupported upstream operation terminates without credential penalty",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusNotImplemented,
				Now:           now,
				Evidence: &execution.ErrorEvidence{
					Kind:       execution.ErrorKindHTTP,
					Hint:       execution.FailureHintRequestRejected,
					StatusCode: http.StatusNotImplemented,
					Code:       "unsupported_operation",
					Summary:    "count tokens is not supported",
				},
			},
			want: Result{Category: FailureCategoryClientError, Action: ActionTerminate},
		},
		{
			name: "rate limit falls back to safe response header",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusTooManyRequests,
				Header:        http.Header{"Retry-After": {"30"}},
				Now:           now,
				Evidence:      evidence(execution.ErrorKindHTTP, http.StatusTooManyRequests, "rate limited"),
			},
			want: Result{
				Category:      FailureCategoryRateLimited,
				Action:        ActionRetry,
				CooldownUntil: now.Add(30 * time.Second),
			},
		},
		{
			name: "unauthorized fails credential",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusUnauthorized,
				Evidence:      evidence(execution.ErrorKindHTTP, http.StatusUnauthorized, "invalid credential"),
			},
			want: Result{Category: FailureCategoryInvalidKey, Action: ActionFailCredential},
		},
		{
			name: "unknown subscription authorization failure stays ambiguous",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusUnauthorized,
				Evidence: &execution.ErrorEvidence{
					Kind:         execution.ErrorKindHTTP,
					StatusCode:   http.StatusUnauthorized,
					Type:         "authentication_error",
					Code:         "auth_unavailable",
					Summary:      "authorization failed",
					ReplaySafety: execution.ReplaySafetyUnknown,
				},
			},
			want: Result{Category: FailureCategoryAmbiguous, Action: ActionTerminate},
		},
		{
			name: "payment required retries without penalty",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusPaymentRequired,
				Evidence:      evidence(execution.ErrorKindHTTP, http.StatusPaymentRequired, "billing disabled"),
			},
			want: Result{Category: FailureCategoryAmbiguous, Action: ActionRetry},
		},
		{
			name: "generic forbidden retries without penalty",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusForbidden,
				Evidence:      evidence(execution.ErrorKindHTTP, http.StatusForbidden, "permission denied"),
			},
			want: Result{Category: FailureCategoryAmbiguous, Action: ActionRetry},
		},
		{
			name: "forbidden model marker retries without penalty",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusForbidden,
				Now:           now,
				Evidence: &execution.ErrorEvidence{
					Kind:       execution.ErrorKindHTTP,
					StatusCode: http.StatusForbidden,
					Code:       "model_not_found",
					Summary:    "model unavailable",
				},
			},
			want: Result{
				Category: FailureCategoryModelUnavailable,
				Action:   ActionRetry,
			},
		},
		{
			name: "forbidden unsupported model marker retries without penalty",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusForbidden,
				Now:           now,
				Evidence: &execution.ErrorEvidence{
					Kind:       execution.ErrorKindHTTP,
					Hint:       execution.FailureHintModelUnavailable,
					StatusCode: http.StatusForbidden,
					Code:       "unsupported_model",
				},
			},
			want: Result{
				Category: FailureCategoryModelUnavailable,
				Action:   ActionRetry,
			},
		},
		{
			name: "provider hint identifies credential failure under HTTP 400",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusBadRequest,
				Evidence: &execution.ErrorEvidence{
					Kind:       execution.ErrorKindHTTP,
					Hint:       execution.FailureHintInvalidCredential,
					StatusCode: http.StatusBadRequest,
					Summary:    "upstream rejected request",
				},
			},
			want: Result{Category: FailureCategoryInvalidKey, Action: ActionFailCredential},
		},
		{
			name: "subscription refresh hint retries without blacklisting the credential",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusUnauthorized,
				Evidence: &execution.ErrorEvidence{
					Kind:       execution.ErrorKindHTTP,
					Hint:       execution.FailureHintRefreshRequired,
					StatusCode: http.StatusUnauthorized,
					Summary:    "authorization expired",
				},
			},
			want: Result{Category: FailureCategoryAuthenticationRequired, Action: ActionTerminate},
		},
		{
			name: "model not found retries without penalty",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusNotFound,
				Now:           now,
				Evidence: &execution.ErrorEvidence{
					Kind:       execution.ErrorKindProvider,
					StatusCode: http.StatusNotFound,
					Code:       "model_not_found",
					Summary:    "model unavailable",
				},
			},
			want: Result{
				Category: FailureCategoryModelUnavailable,
				Action:   ActionRetry,
			},
		},
		{
			name: "generic not found retries without penalty",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusNotFound,
				Evidence:      evidence(execution.ErrorKindHTTP, http.StatusNotFound, "endpoint not found"),
			},
			want: Result{Category: FailureCategoryAmbiguous, Action: ActionRetry},
		},
		{
			name: "provider rate limit under success status still cools credential",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusOK,
				Now:           now,
				Evidence: &execution.ErrorEvidence{
					Kind:       execution.ErrorKindProvider,
					StatusCode: http.StatusOK,
					Type:       "rate_limit_error",
					Summary:    "rate limited",
				},
			},
			want: Result{
				Category: FailureCategoryRateLimited, Action: ActionRetry,
				CooldownUntil: now.Add(time.Minute),
			},
		},
		{
			name: "server error skips group",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusServiceUnavailable,
				Evidence:      evidence(execution.ErrorKindHTTP, http.StatusServiceUnavailable, "overloaded"),
			},
			want: Result{Category: FailureCategoryUpstreamHostError, Action: ActionSkipGroup},
		},
		{
			name: "invalid request terminates before dispatch",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchNotSent,
				Evidence:      evidence(execution.ErrorKindInvalidRequest, 0, "unsupported request"),
			},
			want: Result{Category: FailureCategoryClientError, Action: ActionTerminate},
		},
		{
			name: "local conversion failure skips group without credential health mutation",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchNotSent,
				Evidence: &execution.ErrorEvidence{
					Kind:    execution.ErrorKind("conversion_unsupported"),
					Code:    "target_conversion_not_supported",
					Summary: "target conversion is not supported",
				},
			},
			want: Result{Category: FailureCategoryConversionUnsupported, Action: ActionSkipGroup},
		},
		{
			name: "structured unsupported model 400 retries another candidate",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusBadRequest,
				Evidence: &execution.ErrorEvidence{
					Kind:       execution.ErrorKindHTTP,
					Hint:       execution.FailureHintModelUnavailable,
					StatusCode: http.StatusBadRequest,
					Code:       "unsupported_model",
					Summary:    "request capability is unavailable",
				},
			},
			want: Result{Category: FailureCategoryModelUnavailable, Action: ActionRetry},
		},
		{
			name: "clean success terminates",
			attempt: ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusOK,
			},
			want: Result{Category: FailureCategoryOK, Action: ActionTerminate},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := JudgeExecution(test.attempt, DecisionContext{
				DefaultRateLimitCooldown: time.Minute,
				CredentialRefreshable:    true,
				Method:                   http.MethodPost,
				Operation:                execution.OperationChatCompletion,
			})
			if err := got.Validate(); err != nil {
				t.Fatalf("JudgeExecution() returned invalid decision %#v: %v", got, err)
			}
			wantCooldown := test.want.CooldownUntil
			if got.Category != test.want.Category ||
				got.LegacyAction() != test.want.Action ||
				!got.CooldownUntil.Equal(wantCooldown) {
				t.Fatalf(
					"JudgeExecution() = %#v action=%d, want category=%q action=%d cooldown=%s",
					got,
					got.LegacyAction(),
					test.want.Category.String(),
					test.want.Action,
					wantCooldown,
				)
			}
		})
	}
}

func evidence(kind execution.ErrorKind, statusCode int, summary string) *execution.ErrorEvidence {
	return &execution.ErrorEvidence{Kind: kind, StatusCode: statusCode, Summary: summary}
}

func TestJudgeExecutionHTTP429CredentialCooldownPolicy(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 16, 12, 0, 0, 0, time.UTC)
	const channelCooldown = 5 * time.Hour

	t.Run("enforces 5h credential cooldown across operations", func(t *testing.T) {
		for _, op := range []execution.Operation{
			execution.OperationChatCompletion,
			execution.OperationResponsesCreate,
			execution.OperationListModels,
			execution.OperationProbe,
		} {
			got := JudgeExecution(ExecutionAttempt{
				DispatchState: execution.DispatchMaybeSent,
				StatusCode:    http.StatusTooManyRequests,
				Now:           now,
				Evidence: &execution.ErrorEvidence{
					Kind:       execution.ErrorKindHTTP,
					Hint:       execution.FailureHintRateLimited,
					StatusCode: http.StatusTooManyRequests,
					Summary:    "rate limited",
				},
			}, DecisionContext{
				DefaultRateLimitCooldown:  time.Minute,
				HTTP429CredentialCooldown: channelCooldown,
				Method:                    http.MethodPost,
				Operation:                 op,
			})
			if err := got.Validate(); err != nil {
				t.Fatalf("op=%s invalid decision: %v", op, err)
			}
			if got.Category != FailureCategoryRateLimited ||
				got.Scope != execution.ErrorScopeCredential ||
				got.Effect != EffectCooldownCredential ||
				got.Retry != RetryNextCandidate ||
				!got.QuotaCooldown ||
				got.RuleID != channelHTTP429CooldownRuleID ||
				!got.CooldownUntil.Equal(now.Add(channelCooldown)) {
				t.Fatalf("op=%s got = %#v", op, got)
			}
		}
	})

	t.Run("stream startup 429 rate_limit_exceeded bypasses transient capacity shortcut", func(t *testing.T) {
		got := JudgeExecution(ExecutionAttempt{
			DispatchState: execution.DispatchMaybeSent,
			StatusCode:    http.StatusTooManyRequests,
			Now:           now,
			Evidence: &execution.ErrorEvidence{
				Kind:         execution.ErrorKindHTTP,
				Hint:         execution.FailureHintRateLimited,
				StatusCode:   http.StatusTooManyRequests,
				Code:         "rate_limit_exceeded",
				ReplaySafety: execution.ReplaySafetyRejectedBeforeProcessing,
				Summary:      "quota reached",
			},
		}, DecisionContext{
			DefaultRateLimitCooldown:  time.Minute,
			HTTP429CredentialCooldown: channelCooldown,
			Method:                    http.MethodPost,
			Operation:                 execution.OperationChatCompletion,
		})
		if got.Effect != EffectCooldownCredential ||
			got.Scope != execution.ErrorScopeCredential ||
			!got.QuotaCooldown ||
			got.Retry != RetryNextCandidate ||
			got.RuleID != channelHTTP429CooldownRuleID ||
			!got.CooldownUntil.Equal(now.Add(channelCooldown)) {
			t.Fatalf("got = %#v, want 5h credential cooldown", got)
		}
	})

	t.Run("enforces 5h floor against short Retry-After and reset headers while respecting longer Retry-After", func(t *testing.T) {
		shortHeader := http.Header{
			"Retry-After":       {"60"},
			"X-RateLimit-Reset": {"30"},
		}
		shortGot := JudgeExecution(ExecutionAttempt{
			DispatchState: execution.DispatchMaybeSent,
			StatusCode:    http.StatusTooManyRequests,
			Header:        shortHeader,
			Now:           now,
			Evidence: &execution.ErrorEvidence{
				Kind:       execution.ErrorKindHTTP,
				Hint:       execution.FailureHintRateLimited,
				StatusCode: http.StatusTooManyRequests,
				RetryAfter: 60 * time.Second,
				Header:     shortHeader,
			},
		}, DecisionContext{
			DefaultRateLimitCooldown:  time.Minute,
			HTTP429CredentialCooldown: channelCooldown,
			Method:                    http.MethodPost,
			Operation:                 execution.OperationChatCompletion,
		})
		if !shortGot.CooldownUntil.Equal(now.Add(channelCooldown)) {
			t.Fatalf("short Retry-After cooldown = %s, want %s", shortGot.CooldownUntil, now.Add(channelCooldown))
		}

		longEvidenceGot := JudgeExecution(ExecutionAttempt{
			DispatchState: execution.DispatchMaybeSent,
			StatusCode:    http.StatusTooManyRequests,
			Now:           now,
			Evidence: &execution.ErrorEvidence{
				Kind:       execution.ErrorKindHTTP,
				Hint:       execution.FailureHintRateLimited,
				StatusCode: http.StatusTooManyRequests,
				RetryAfter: 6 * time.Hour,
			},
		}, DecisionContext{
			DefaultRateLimitCooldown:  time.Minute,
			HTTP429CredentialCooldown: channelCooldown,
			Method:                    http.MethodPost,
			Operation:                 execution.OperationChatCompletion,
		})
		if !longEvidenceGot.CooldownUntil.Equal(now.Add(6 * time.Hour)) {
			t.Fatalf("long evidence Retry-After cooldown = %s, want %s", longEvidenceGot.CooldownUntil, now.Add(6*time.Hour))
		}

		longHeaderGot := JudgeExecution(ExecutionAttempt{
			DispatchState: execution.DispatchMaybeSent,
			StatusCode:    http.StatusTooManyRequests,
			Header:        http.Header{"Retry-After": {"25200"}}, // 7h
			Now:           now,
			Evidence: &execution.ErrorEvidence{
				Kind:       execution.ErrorKindHTTP,
				Hint:       execution.FailureHintRateLimited,
				StatusCode: http.StatusTooManyRequests,
			},
		}, DecisionContext{
			DefaultRateLimitCooldown:  time.Minute,
			HTTP429CredentialCooldown: channelCooldown,
			Method:                    http.MethodPost,
			Operation:                 execution.OperationChatCompletion,
		})
		if !longHeaderGot.CooldownUntil.Equal(now.Add(7 * time.Hour)) {
			t.Fatalf("long header Retry-After cooldown = %s, want %s", longHeaderGot.CooldownUntil, now.Add(7*time.Hour))
		}
	})

	t.Run("does not trigger 5h credential cooldown on non-429 or request-scoped errors", func(t *testing.T) {
		ctx := DecisionContext{
			DefaultRateLimitCooldown:  time.Minute,
			HTTP429CredentialCooldown: channelCooldown,
			Method:                    http.MethodPost,
			Operation:                 execution.OperationChatCompletion,
		}
		cases := []struct {
			name    string
			attempt ExecutionAttempt
			wantEff Effect
		}{
			{
				name: "http 400 with rate_limit in body uses default model cooldown",
				attempt: ExecutionAttempt{
					DispatchState: execution.DispatchMaybeSent,
					StatusCode:    http.StatusBadRequest,
					Now:           now,
					Evidence: &execution.ErrorEvidence{
						Kind:       execution.ErrorKindHTTP,
						StatusCode: http.StatusBadRequest,
						Summary:    "rate_limit exceeded",
					},
				},
				wantEff: EffectCooldownModel,
			},
			{
				name: "http 200 sse rate_limit_error uses default model cooldown",
				attempt: ExecutionAttempt{
					DispatchState: execution.DispatchMaybeSent,
					StatusCode:    http.StatusOK,
					Now:           now,
					Evidence: &execution.ErrorEvidence{
						Kind:       execution.ErrorKindProvider,
						StatusCode: http.StatusOK,
						Type:       "rate_limit_error",
						Summary:    "rate limited",
					},
				},
				wantEff: EffectCooldownModel,
			},
			{
				name: "http 500 skips group",
				attempt: ExecutionAttempt{
					DispatchState: execution.DispatchMaybeSent,
					StatusCode:    http.StatusInternalServerError,
					Now:           now,
					Evidence:      evidence(execution.ErrorKindHTTP, http.StatusInternalServerError, "server error"),
				},
				wantEff: EffectSkipGroup,
			},
			{
				name: "http 401 records credential failure",
				attempt: ExecutionAttempt{
					DispatchState: execution.DispatchMaybeSent,
					StatusCode:    http.StatusUnauthorized,
					Now:           now,
					Evidence:      evidence(execution.ErrorKindHTTP, http.StatusUnauthorized, "invalid key"),
				},
				wantEff: EffectRecordCredentialFailure,
			},
			{
				name: "http 429 with request scope does not cool credential",
				attempt: ExecutionAttempt{
					DispatchState: execution.DispatchMaybeSent,
					StatusCode:    http.StatusTooManyRequests,
					Now:           now,
					Evidence: &execution.ErrorEvidence{
						Kind:       execution.ErrorKindHTTP,
						Hint:       execution.FailureHintRateLimited,
						ScopeHint:  execution.ErrorScopeRequest,
						StatusCode: http.StatusTooManyRequests,
					},
				},
				wantEff: EffectNone,
			},
			{
				name: "http 429 with request rejected hint terminates as client error",
				attempt: ExecutionAttempt{
					DispatchState: execution.DispatchMaybeSent,
					StatusCode:    http.StatusTooManyRequests,
					Now:           now,
					Evidence: &execution.ErrorEvidence{
						Kind:       execution.ErrorKindHTTP,
						Hint:       execution.FailureHintRequestRejected,
						StatusCode: http.StatusTooManyRequests,
						Summary:    "request rejected",
					},
				},
				wantEff: EffectNone,
			},
		}
		for _, tc := range cases {
			got := JudgeExecution(tc.attempt, ctx)
			if got.Effect != tc.wantEff {
				t.Fatalf("%s: effect = %s, want %s (decision=%#v)", tc.name, got.Effect, tc.wantEff, got)
			}
			if got.Effect == EffectCooldownCredential || got.RuleID == channelHTTP429CooldownRuleID {
				t.Fatalf("%s: unexpectedly triggered 5h credential cooldown: %#v", tc.name, got)
			}
		}
	})

	t.Run("retains 5h credential cooldown without retry on committed response and client cancel", func(t *testing.T) {
		ctx := DecisionContext{
			DefaultRateLimitCooldown:  time.Minute,
			HTTP429CredentialCooldown: channelCooldown,
			Method:                    http.MethodPost,
			Operation:                 execution.OperationChatCompletion,
		}
		committed := JudgeExecution(ExecutionAttempt{
			DispatchState:       execution.DispatchMaybeSent,
			StatusCode:          http.StatusTooManyRequests,
			DownstreamCommitted: true,
			Now:                 now,
			Evidence: &execution.ErrorEvidence{
				Kind:       execution.ErrorKindHTTP,
				Hint:       execution.FailureHintRateLimited,
				StatusCode: http.StatusTooManyRequests,
			},
		}, ctx)
		if committed.Effect != EffectCooldownCredential ||
			committed.Retry != RetryNone ||
			!committed.QuotaCooldown ||
			committed.RuleID != "rate_limit.credential.committed" ||
			!committed.CooldownUntil.Equal(now.Add(channelCooldown)) {
			t.Fatalf("committed got = %#v", committed)
		}

		canceled := JudgeExecution(ExecutionAttempt{
			DispatchState: execution.DispatchMaybeSent,
			StatusCode:    http.StatusTooManyRequests,
			DownstreamErr: context.Canceled,
			Now:           now,
			Evidence: &execution.ErrorEvidence{
				Kind:       execution.ErrorKindHTTP,
				Hint:       execution.FailureHintRateLimited,
				StatusCode: http.StatusTooManyRequests,
			},
		}, ctx)
		if canceled.Effect != EffectCooldownCredential ||
			canceled.Retry != RetryNone ||
			!canceled.QuotaCooldown ||
			!canceled.CooldownUntil.Equal(now.Add(channelCooldown)) {
			t.Fatalf("canceled got = %#v", canceled)
		}
	})

	t.Run("custom ErrorRules override channel 429 policy and ordinary channels stay unchanged", func(t *testing.T) {
		rules, err := CompileErrorRules([]ErrorRule{{
			StatusCodes:     []int{http.StatusTooManyRequests},
			Retry:           RetryNextCandidate,
			Effect:          EffectCooldownModel,
			CooldownSeconds: 120,
		}}, "group")
		if err != nil {
			t.Fatal(err)
		}
		overridden := JudgeExecution(ExecutionAttempt{
			DispatchState: execution.DispatchMaybeSent,
			StatusCode:    http.StatusTooManyRequests,
			Now:           now,
			Evidence: &execution.ErrorEvidence{
				Kind:       execution.ErrorKindHTTP,
				Hint:       execution.FailureHintRateLimited,
				StatusCode: http.StatusTooManyRequests,
			},
		}, DecisionContext{
			ErrorRules:                rules,
			DefaultRateLimitCooldown:  time.Minute,
			HTTP429CredentialCooldown: channelCooldown,
			Method:                    http.MethodPost,
			Operation:                 execution.OperationChatCompletion,
		})
		if overridden.Effect != EffectCooldownModel ||
			overridden.QuotaCooldown ||
			overridden.RuleID != "custom.group.1" ||
			!overridden.CooldownUntil.Equal(now.Add(120*time.Second)) {
			t.Fatalf("overridden got = %#v", overridden)
		}

		ordinary := JudgeExecution(ExecutionAttempt{
			DispatchState: execution.DispatchMaybeSent,
			StatusCode:    http.StatusTooManyRequests,
			Now:           now,
			Evidence: &execution.ErrorEvidence{
				Kind:         execution.ErrorKindHTTP,
				Hint:         execution.FailureHintRateLimited,
				StatusCode:   http.StatusTooManyRequests,
				Code:         "rate_limit_exceeded",
				ReplaySafety: execution.ReplaySafetyRejectedBeforeProcessing,
			},
		}, DecisionContext{
			DefaultRateLimitCooldown: time.Minute,
			Method:                   http.MethodPost,
			Operation:                execution.OperationChatCompletion,
		})
		if ordinary.Effect != EffectNone || ordinary.RuleID != "candidate.transient_capacity" {
			t.Fatalf("ordinary channel regressed: %#v", ordinary)
		}
	})
}
