package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"

	"gpt-load/internal/accessquota"
	"gpt-load/internal/automodel"
	"gpt-load/internal/catalog"
	"gpt-load/internal/channel"
	"gpt-load/internal/codexrecovery"
	"gpt-load/internal/connection"
	"gpt-load/internal/dialect"
	"gpt-load/internal/execution"
	"gpt-load/internal/health"
	"gpt-load/internal/httplifecycle"
	"gpt-load/internal/parameteroverride"
	"gpt-load/internal/platform/contentcoding"
	"gpt-load/internal/platform/encryption"
	platformheader "gpt-load/internal/platform/httpheader"
	"gpt-load/internal/platform/utils"
	"gpt-load/internal/pricing"
	"gpt-load/internal/ratelimit"
	"gpt-load/internal/requestredact"
	"gpt-load/internal/scheduler"
	"gpt-load/internal/state"
	subscriptionproviders "gpt-load/internal/subscription/providers"
	subscriptionruntime "gpt-load/internal/subscription/runtime"
	"gpt-load/internal/telemetry"
	"gpt-load/internal/usage"
)

const (
	maxDataPlaneModelBytes = 255
	fixedCooldown          = time.Minute
	debugHeaderGroup       = "X-GPTLoad-Group"
	// debugHeaderKey remains reserved so an upstream cannot inject it downstream.
	debugHeaderKey      = "X-GPTLoad-Key"
	debugHeaderAttempts = "X-GPTLoad-Attempts"
)

var debugHeaderNames = []string{
	debugHeaderGroup,
	debugHeaderKey,
	debugHeaderAttempts,
	requestIDHeader,
}

var errRequestTooLarge = errors.New("request body is too large")

type AttemptForwarder interface {
	Forward(context.Context, ForwardInput) UpstreamResult
	ForwardStream(context.Context, ForwardInput, http.ResponseWriter) UpstreamResult
}

// AccessKeyRPMLimiter decides per-AccessKey RPM admission. An error means the
// limiter state is unavailable and the request must not be forwarded.
type AccessKeyRPMLimiter interface {
	Allow(ctx context.Context, accessKeyID uint, limit int64) (ratelimit.LimitDecision, error)
}

// ConcurrencyLimiter caps the work in flight across every instance: upstream
// requests per credential, upstream calls per group, and logical requests per
// access key and cluster-wide. A non-positive limit is unlimited. When
// acquired, release must be called once the work has finished; an error means
// the shared state is unavailable.
type ConcurrencyLimiter interface {
	Acquire(ctx context.Context, credentialID uint, limit int) (release func(), acquired bool, err error)
	AcquireRequest(ctx context.Context, accessKeyID uint, globalLimit, keyLimit int64) (release func(), acquired bool, err error)
	AcquireGroup(ctx context.Context, groupID uint, limit int64) (release func(), acquired bool, err error)
}

// ResponseBindingStore owns Responses ownership, shared through Redis.
type ResponseBindingStore interface {
	Lookup(ctx context.Context, accessKeyID uint, responseID string) (state.ResponseBinding, bool, error)
	Record(
		ctx context.Context,
		accessKeyID uint,
		responseID string,
		ref state.CredentialRef,
		autoSelections ...*automodel.Selection,
	) (bool, error)
}

// PriceTableProvider exposes the currently published immutable price table.
type PriceTableProvider interface {
	Load() *pricing.Table
}

type credentialMutationCoordinator interface {
	Do(uint, func())
}

type runtimeCredentialRegistry interface {
	scheduler.CredentialSource
	CaptureActiveCredentialRefs(groupIDs []uint) []state.CredentialRef
	CredentialRef(credentialID uint) (state.CredentialRef, bool)
	ActiveEncryptedCredentialDataIfMatch(ref state.CredentialRef) (string, bool)
	SetCooldownWithChange(credentialID uint, until time.Time) (exists bool, changed bool)
	SetCooldownWithChangeIfVersion(credentialID uint, expectedVersion uint64, until time.Time) (matched bool, changed bool)
	SetModelCooldown(state.CredentialRef, string, time.Time, time.Time) (bool, bool)
	SetQuotaCooldown(state.CredentialRef, string, time.Time, time.Time) (bool, bool)
	IncrFailure(credentialID uint) (int, bool)
	SetBlacklistedWithChange(credentialID uint) (exists bool, changed bool)
	ClearFailure(credentialID uint) bool
	CredentialFailureCount(credentialID uint) (int, bool)
}

type Handler struct {
	guardrails          GuardrailEvidenceStore
	autoTasks           autoTaskCache
	decisionClient      autoDecisionRunner
	manager             *state.Manager
	catalog             *catalog.Runtime
	channels            *channel.Registry
	subscriptions       *subscriptionruntime.Runtime
	registry            runtimeCredentialRegistry
	encryption          encryption.Service
	forwarder           AttemptForwarder
	dialects            dialect.Set
	stats               *health.StatsStore
	mutations           credentialMutationCoordinator
	limiter             AccessKeyRPMLimiter
	requestLogSink      telemetry.RequestLogSink
	priceTables         PriceTableProvider
	accessQuota         AccessQuotaGate
	billing             ExternalBilling
	accessTokens        AccessTokenVerifier
	sharedHealth        state.SharedCredentialHealthStore
	usageReader         AccessKeyUsageReader
	newRequestID        func() (string, error)
	requestNow          func() time.Time
	now                 func() time.Time
	writeTimeout        time.Duration
	modelListLimit      int64
	requestBodyLimit    int64
	logger              *logrus.Logger
	authFailureEvents   *utils.RateLimitedEventCounter
	routeNotFoundEvents *utils.RateLimitedEventCounter
	lifecycle           *httplifecycle.Coordinator
	affinity            AffinityStore
	responseBindings    ResponseBindingStore
	concurrency         ConcurrencyLimiter
	invalidLineage      InvalidLineageStore
	quotaCalibrator     QuotaCooldownCalibrator
	calibrationSlots    chan struct{}
	calibrationWG       sync.WaitGroup
	websocketLimits     websocketLimits
	websocketBudget     websocketBudget
}

func (handler *Handler) freezeAttemptPricing(
	selection scheduler.Selection,
	observations dialect.RequestMetadata,
	observationsAvailable bool,
	key state.AccessKeyView,
) frozenAttemptPricing {
	frozen := frozenAttemptPricing{
		channelID:     string(selection.ChannelID),
		groupID:       selection.GroupID,
		upstreamModel: optionalModelValue(selection.UpstreamModelID),
		models:        selection.Group.Models,
		modelFilter:   key.Filters.Models,
		applicable:    observations.ObserveUsage,
		metadataSet:   true,
		pricingMode:   observations.PricingMode,
		priceMultipliers: pricing.PriceMultipliers{
			Group:     selection.Group.PriceMultiplier,
			AccessKey: key.PriceMultiplier,
		},
		usageDiagnostics: observations.UsageDiagnostics,
		reasoning:        observations.Reasoning.Clone(),
	}
	if observations.Operation != execution.OperationWebSearch && observationsAvailable && handler != nil && handler.priceTables != nil {
		frozen.table = handler.priceTables.Load()
	}
	return frozen
}

// SharedState groups the Redis-backed request state every gateway instance
// shares. Every field is required.
type SharedState struct {
	AccessQuota       AccessQuotaGate
	Health            state.SharedCredentialHealthStore
	ResponseBindings  ResponseBindingStore
	Affinity          AffinityStore
	Concurrency       ConcurrencyLimiter
	GuardrailEvidence GuardrailEvidenceStore
	InvalidLineage    InvalidLineageStore
}

func NewHandler(
	manager *state.Manager,
	registry *state.CredentialRegistry,
	encryptionService encryption.Service,
	forwarder AttemptForwarder,
	dialects dialect.Set,
	stats *health.StatsStore,
	mutations *health.MutationCoordinator,
	limiter AccessKeyRPMLimiter,
	requestLogSink telemetry.RequestLogSink,
	priceTables PriceTableProvider,
	shared SharedState,
) *Handler {
	if limiter == nil {
		limiter = unlimitedAccessKeyRPMLimiter{}
	}
	if requestLogSink == nil {
		requestLogSink = telemetry.NoopRequestLogSink{}
	}
	manager.SetSchedulingState(registry.SchedulingState())
	channels := channel.NewRegistry()
	subscriptions, _ := subscriptionruntime.NewRuntime(channels, subscriptionproviders.Implementations()...)
	return &Handler{
		manager: manager, channels: channels, subscriptions: subscriptions, registry: registry, encryption: encryptionService,
		forwarder: forwarder, dialects: dialects, stats: stats, mutations: mutations,
		limiter: limiter, requestLogSink: requestLogSink, priceTables: priceTables,
		accessQuota:      shared.AccessQuota,
		sharedHealth:     shared.Health,
		affinity:         shared.Affinity,
		responseBindings: shared.ResponseBindings,
		concurrency:      shared.Concurrency,
		guardrails:       shared.GuardrailEvidence,
		invalidLineage:   shared.InvalidLineage,
		calibrationSlots: make(chan struct{}, maxConcurrentQuotaCalibrations),
		websocketLimits:  defaultWebsocketLimits(),
		newRequestID:     newRequestID,
		requestNow:       time.Now,
		now:              time.Now,
		writeTimeout:     downstreamWriteTimeout,
		modelListLimit:   maxNonStreamingResponseBodyBytes,
		logger:           logrus.StandardLogger(),
		authFailureEvents: utils.NewRateLimitedEventCounter(
			time.Minute,
			time.Now,
		),
		routeNotFoundEvents: utils.NewRateLimitedEventCounter(
			time.Minute,
			time.Now,
		),
	}
}

// NewHandlerWithLifecycle wires the process HTTP lifecycle coordinator into
// the production gateway while preserving the compact constructor used by
// focused gateway tests.
func NewHandlerWithLifecycle(
	manager *state.Manager,
	registry *state.CredentialRegistry,
	channelRegistry *channel.Registry,
	subscriptions *subscriptionruntime.Runtime,
	encryptionService encryption.Service,
	forwarder AttemptForwarder,
	dialects dialect.Set,
	stats *health.StatsStore,
	mutations *health.MutationCoordinator,
	limiter AccessKeyRPMLimiter,
	requestLogSink telemetry.RequestLogSink,
	priceTables PriceTableProvider,
	shared SharedState,
	lifecycle *httplifecycle.Coordinator,
	billing ExternalBilling,
	accessTokens AccessTokenVerifier,
	catalogRuntime *catalog.Runtime,
	usageReader AccessKeyUsageReader,
) *Handler {
	handler := NewHandler(
		manager,
		registry,
		encryptionService,
		forwarder,
		dialects,
		stats,
		mutations,
		limiter,
		requestLogSink,
		priceTables,
		shared,
	)
	if channelRegistry != nil {
		handler.channels = channelRegistry
	}
	if subscriptions != nil {
		handler.subscriptions = subscriptions
	}
	handler.lifecycle = lifecycle
	handler.billing = billing
	handler.accessTokens = accessTokens
	handler.catalog = catalogRuntime
	handler.usageReader = usageReader
	return handler
}

type unlimitedAccessKeyRPMLimiter struct{}

func (unlimitedAccessKeyRPMLimiter) Allow(context.Context, uint, int64) (ratelimit.LimitDecision, error) {
	return ratelimit.LimitDecision{Allowed: true}, nil
}

type requestAccessQuotaAdmission struct {
	accessKeyID uint
	snapshot    *state.ConfigSnapshot
	ticket      accessquota.Ticket
	admitted    bool
}

func (handler *Handler) applyDecisionEffect(
	ref state.CredentialRef,
	decision health.Decision,
	statusCode int,
	attemptNow time.Time,
) {
	defaults := state.DefaultRuntimeSettings()
	handler.applyDecisionEffectWithBlacklistPolicy(
		ref,
		0,
		decision,
		statusCode,
		attemptNow,
		defaults.BlacklistThreshold,
		"",
	)
}

func (handler *Handler) applyGroupDecisionEffect(
	group state.GroupView,
	ref state.CredentialRef,
	credentialVersion uint64,
	decision health.Decision,
	statusCode int,
	attemptNow time.Time,
	model string,
) {
	handler.applyDecisionEffectWithBlacklistPolicy(
		ref,
		credentialVersion,
		decision,
		statusCode,
		attemptNow,
		group.BlacklistThreshold,
		model,
	)
}

func refreshCooldownCredentialVersion(result UpstreamResult, credentialVersion uint64) uint64 {
	if result.DispatchState == execution.DispatchNotSent && result.ExecutionError != nil &&
		result.ExecutionError.Hint == execution.FailureHintRefreshUnavailable {
		return credentialVersion
	}
	return 0
}

func (handler *Handler) applyDecisionEffectWithBlacklistPolicy(
	ref state.CredentialRef,
	credentialVersion uint64,
	decision health.Decision,
	statusCode int,
	attemptNow time.Time,
	blacklistThreshold int,
	model string,
) {
	if handler.applySharedDecisionEffect(
		ref, credentialVersion, decision, statusCode, attemptNow, blacklistThreshold, model,
	) {
		return
	}
	credentialID := ref.ID
	switch decision.Effect {
	case health.EffectCooldownModel:
		handler.mutateCredentialForTarget(ref, func() {
			var accepted, changed bool
			if decision.QuotaCooldown && model != "" {
				accepted, changed = handler.registry.SetQuotaCooldown(ref, model, decision.CooldownUntil, attemptNow)
			} else {
				accepted, changed = handler.registry.SetModelCooldown(ref, model, decision.CooldownUntil, attemptNow)
			}
			if accepted {
				handler.stats.RecordProblem(credentialID, decision.Category, statusCode, attemptNow)
			}
			if changed {
				utils.LogPlaneBestEffort(handler.logger, logrus.WarnLevel, utils.LogPlaneData,
					logrus.Fields{"event": "model_cooldown", "credential_id": credentialID, "model": model,
						"cooldown_until": decision.CooldownUntil, "status_code": statusCode}, "Upstream model entered cooldown")
			}
		})
	case health.EffectCooldownCredential:
		handler.mutateCredentialForTarget(ref, func() {
			until := decision.CooldownUntil
			exists, changed := false, false
			if decision.QuotaCooldown && credentialVersion == 0 {
				exists, changed = handler.registry.SetQuotaCooldown(ref, "", until, attemptNow)
			} else if credentialVersion == 0 {
				exists, changed = handler.registry.SetCooldownWithChange(credentialID, until)
			} else {
				exists, changed = handler.registry.SetCooldownWithChangeIfVersion(
					credentialID,
					credentialVersion,
					until,
				)
			}
			if !exists {
				return
			}
			handler.stats.RecordProblem(credentialID, decision.Category, statusCode, attemptNow)
			if changed {
				handler.logCredentialCooldown(credentialID, decision.Category, statusCode)
			}
		})
	case health.EffectRecordCredentialFailure:
		handler.mutateCredentialForTarget(ref, func() {
			count, ok := handler.registry.IncrFailure(credentialID)
			if !ok {
				return
			}
			becameBlacklisted := false
			if blacklistThreshold > 0 && count >= blacklistThreshold {
				var exists bool
				exists, becameBlacklisted = handler.registry.SetBlacklistedWithChange(credentialID)
				if !exists {
					return
				}
			}
			handler.stats.RecordFailure(credentialID, decision.Category, statusCode, attemptNow)
			if becameBlacklisted {
				handler.logCredentialBlacklisted(credentialID, count, decision.Category, statusCode)
			}
		})
	}
}

// applySharedDecisionEffect writes one health effect through the cluster
// store outside every process lock. It returns false after a store failure so
// the caller applies the local fallback, which at least keeps this instance
// away from the failing credential.
func (handler *Handler) applySharedDecisionEffect(
	ref state.CredentialRef,
	credentialVersion uint64,
	decision health.Decision,
	statusCode int,
	attemptNow time.Time,
	blacklistThreshold int,
	model string,
) bool {
	var apply func(context.Context) (state.SharedHealthResult, error)
	switch decision.Effect {
	case health.EffectCooldownModel:
		apply = func(ctx context.Context) (state.SharedHealthResult, error) {
			if decision.QuotaCooldown && model != "" {
				return handler.sharedHealth.CooldownQuota(ctx, ref, model, decision.CooldownUntil, attemptNow)
			}
			return handler.sharedHealth.CooldownModel(ctx, ref, model, decision.CooldownUntil, attemptNow)
		}
	case health.EffectCooldownCredential:
		apply = func(ctx context.Context) (state.SharedHealthResult, error) {
			if decision.QuotaCooldown && credentialVersion == 0 {
				return handler.sharedHealth.CooldownQuota(ctx, ref, "", decision.CooldownUntil, attemptNow)
			}
			return handler.sharedHealth.CooldownCredential(ctx, ref, decision.CooldownUntil, credentialVersion)
		}
	case health.EffectRecordCredentialFailure:
		apply = func(ctx context.Context) (state.SharedHealthResult, error) {
			return handler.sharedHealth.RecordFailure(ctx, ref, blacklistThreshold)
		}
	default:
		return true
	}
	if !handler.credentialTargetCurrent(ref) {
		return true
	}
	result, err := apply(context.Background())
	if err != nil {
		handler.logSharedHealthUnavailable(ref.ID, string(decision.Effect), err)
		return false
	}
	credentialID := ref.ID
	switch decision.Effect {
	case health.EffectCooldownModel:
		if result.Accepted {
			handler.stats.RecordProblem(credentialID, decision.Category, statusCode, attemptNow)
		}
		if result.Changed {
			utils.LogPlaneBestEffort(handler.logger, logrus.WarnLevel, utils.LogPlaneData,
				logrus.Fields{"event": "model_cooldown", "credential_id": credentialID, "model": model,
					"cooldown_until": decision.CooldownUntil, "status_code": statusCode}, "Upstream model entered cooldown")
		}
	case health.EffectCooldownCredential:
		if !result.Accepted {
			return true
		}
		handler.stats.RecordProblem(credentialID, decision.Category, statusCode, attemptNow)
		if result.Changed {
			handler.logCredentialCooldown(credentialID, decision.Category, statusCode)
		}
	case health.EffectRecordCredentialFailure:
		handler.stats.RecordFailure(credentialID, decision.Category, statusCode, attemptNow)
		if result.BecameBlacklisted {
			handler.logCredentialBlacklisted(credentialID, result.FailureCount, decision.Category, statusCode)
		}
	}
	return true
}

// completeResponse records a buffered upstream response. A success that should
// have carried usage but did not is served unbilled, so it logs the body shape
// (top-level keys and the usage value's JSON type, never content) for diagnosis.
func (handler *Handler) completeResponse(
	recorder *requestRecorder,
	result UpstreamResult,
	decision health.Decision,
	upstreamModel string,
	attemptIndex int,
) {
	recorder.completeResponse(result, decision, upstreamModel, attemptIndex)
	if result.StatusCode < 200 || result.StatusCode >= 300 || result.Usage.State != usage.StateMissing {
		return
	}
	keys, usageType := responseBodyShape(result.Body)
	utils.LogPlaneBestEffort(handler.logger, logrus.WarnLevel, utils.LogPlaneData,
		logrus.Fields{"event": "usage.missing", "request_id": recorder.requestID, "up_model": upstreamModel,
			"status": result.StatusCode, "body_bytes": len(result.Body), "body_keys": keys, "usage_type": usageType},
		"Successful upstream response carried no usage; the request was not billed")
}

// responseBodyShape reports a JSON object's sorted top-level keys and the JSON
// type of its usage member ("absent" when missing, "non_json" for other bodies).
func responseBodyShape(body []byte) (string, string) {
	var object map[string]json.RawMessage
	if json.Unmarshal(body, &object) != nil {
		return "", "non_json"
	}
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	usageType := "absent"
	if raw, ok := object["usage"]; ok {
		switch trimmed := bytes.TrimSpace(raw); {
		case len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")):
			usageType = "null"
		case trimmed[0] == '{':
			usageType = "object"
		default:
			usageType = "other"
		}
	}
	return strings.Join(keys, ","), usageType
}

func (handler *Handler) logSharedHealthUnavailable(credentialID uint, op string, err error) {
	utils.LogPlaneBestEffort(handler.logger, logrus.WarnLevel, utils.LogPlaneData,
		logrus.Fields{"event": "credential_health.redis_unavailable", "credential_id": credentialID,
			"op": op, "error": err.Error()}, "Shared credential health is unavailable; applying the change locally")
}

func (handler *Handler) recordCredentialSuccess(ref state.CredentialRef, at time.Time) {
	if !handler.credentialTargetCurrent(ref) {
		return
	}
	// Healthy traffic stays off Redis: only a mirrored failure streak needs
	// clearing.
	if failures, _ := handler.registry.CredentialFailureCount(ref.ID); failures > 0 {
		if _, err := handler.sharedHealth.ClearFailure(context.Background(), ref); err != nil {
			handler.logSharedHealthUnavailable(ref.ID, "clear_failure", err)
			handler.mutateCredentialForTarget(ref, func() { handler.registry.ClearFailure(ref.ID) })
		}
	}
	handler.stats.RecordSuccess(ref.ID, at)
}

func (handler *Handler) mutateCredentialForTarget(ref state.CredentialRef, mutate func()) {
	apply := func() {
		// 与配置变更共用凭据锁，避免校验后再切换目标；同目标的令牌刷新不影响结果归属。
		if handler.credentialTargetCurrent(ref) {
			mutate()
		}
	}
	if handler.mutations == nil {
		apply()
	} else {
		handler.mutations.Do(ref.ID, apply)
	}
}

// credentialTargetCurrent reports whether ref still names the credential's
// current group and identity, so a result is never attributed to a moved key.
func (handler *Handler) credentialTargetCurrent(ref state.CredentialRef) bool {
	current, exists := handler.registry.CredentialRef(ref.ID)
	return exists && current.GroupID == ref.GroupID && current.IdentityGeneration == ref.IdentityGeneration
}

func retryAttemptLimit(retryCount int) int {
	if retryCount <= 0 {
		return 1
	}
	maximum := int(^uint(0) >> 1)
	if retryCount >= maximum {
		return maximum
	}
	return retryCount + 1
}

func (handler *Handler) Handle(ginContext *gin.Context) {
	requestContext, ok := dataPlaneRequestContextFrom(ginContext)
	if !ok ||
		!requestContext.authenticated ||
		requestContext.snapshot == nil {
		handler.dataPlaneRouteNotFound(ginContext)
		return
	}
	if requestContext.locallyRejected {
		handler.dataPlaneRouteNotFound(ginContext)
		return
	}
	if requestContext.selectedRoute.Kind == endpointUsage {
		release, failure, err := handler.acquireRequestConcurrency(ginContext.Request.Context(), requestContext.accessKey.ID)
		if err != nil {
			handler.completeLimitStateFailure(ginContext, nil, "concurrency.acquire_request", err)
			return
		}
		if failure != nil {
			_ = handler.writeReason(ginContext, *failure)
			return
		}
		defer release()
		handler.handleUsage(ginContext, requestContext)
		return
	}
	if websocketIntent(ginContext.Request) {
		handler.handleWebsocket(ginContext, requestContext)
		return
	}
	requestStarted := requestContext.requestStarted
	snapshot := requestContext.snapshot
	accessKey := requestContext.accessKey
	selectedRoute := requestContext.selectedRoute

	requestID, err := handler.newRequestID()
	if err != nil {
		utils.LogPlaneBestEffort(
			logrus.StandardLogger(),
			logrus.WarnLevel,
			utils.LogPlaneData,
			logrus.Fields{"error": err},
			"Request telemetry disabled",
		)
		requestID = ""
	} else {
		ginContext.Writer.Header().Set(requestIDHeader, requestID)
	}

	quotaAdmission := &requestAccessQuotaAdmission{accessKeyID: accessKey.ID}
	if ginContext.Request.URL.Path == "/v1/alpha/search" {
		quotaAdmission = nil
	}
	if quotaAdmission != nil && len(accessKey.CostLimitRules) > 0 {
		quotaAdmission.snapshot = snapshot
	}
	// The request slot outlives the recorder: it is released after the log is
	// emitted, so the whole logical request is counted.
	releaseRequest := func() {}
	defer func() { releaseRequest() }()
	var recorder *requestRecorder
	if selectedRoute.Kind == endpointForward {
		recorder = newRequestRecorder(
			handler.requestLogSink,
			requestID,
			requestStarted,
			accessKey.ID,
			selectedRoute.Protocol,
			handler.requestNow,
		)
		recorder.clientIP = requestPeerIP(ginContext.Request)
		recorder.currency = snapshot.Settings.Currency
		defer func() {
			recorder.completeMissingOutcome(
				ginContext.Writer.Written(),
				ginContext.Writer.Status(),
			)
			if quotaAdmission != nil && quotaAdmission.admitted {
				handler.completeAccessQuota(
					ginContext.Request.Context(),
					accessKey.ID,
					quotaAdmission.ticket,
					recorder.estimatedCostNano(),
				)
			}
			recorder.emit()
		}()
	}

	if !concurrencyControlRequest(ginContext.Request, selectedRoute) {
		release, failure, err := handler.acquireRequestConcurrency(ginContext.Request.Context(), accessKey.ID)
		if err != nil {
			handler.completeLimitStateFailure(ginContext, recorder, "concurrency.acquire_request", err)
			return
		}
		if failure != nil {
			handler.completeReason(ginContext, recorder, *failure)
			return
		}
		releaseRequest = release
	}

	if quotaAdmission != nil {
		quotaDecision, err := handler.accessQuota.Check(
			ginContext.Request.Context(),
			quotaAdmission.snapshot,
			accessKey.ID,
			handler.quotaNow(),
		)
		if err != nil {
			handler.completeLimitStateFailure(ginContext, recorder, "access_quota.check", err)
			return
		}
		if !quotaDecision.Allowed {
			handler.completeAccessQuotaReason(ginContext, recorder, quotaDecision)
			return
		}
	}
	limitDecision, err := handler.limiter.Allow(ginContext.Request.Context(), accessKey.ID, accessKey.RPMLimit)
	if err != nil {
		handler.completeLimitStateFailure(ginContext, recorder, "access_key_rpm.allow", err)
		return
	}
	if !limitDecision.Allowed {
		ginContext.Writer.Header().Set(
			"Retry-After",
			strconv.Itoa(retryAfterSeconds(limitDecision.RetryAfter)),
		)
		handler.completeReason(ginContext, recorder, reasonAccessKeyRateLimited)
		return
	}
	if selectedRoute.Kind == endpointModels {
		if !contentcoding.IdentityAcceptable(
			headerFieldValues(ginContext.Request.Header, "Accept-Encoding"),
		) {
			handler.completeReason(ginContext, recorder, reasonNotAcceptable)
			return
		}
		handler.writeVisibleModelList(ginContext, snapshot, accessKey, selectedRoute.Protocol)
		return
	}

	selectedDialect, dialectReady := handler.dialects[selectedRoute.Protocol]
	if !dialectReady || selectedRoute.Kind != endpointForward {
		handler.logDataPlaneRouteNotFound(
			ginContext.Request,
			accessKey.ID,
		)
		handler.completeReason(ginContext, recorder, reasonEndpointNotFound)
		return
	}
	encoding, err := contentcoding.ParseContentEncoding(
		headerFieldValues(ginContext.Request.Header, "Content-Encoding"),
	)
	if err != nil {
		ginContext.Writer.Header().Set(
			"Accept-Encoding",
			contentcoding.SupportedRequestEncodings,
		)
		handler.completeReason(
			ginContext,
			recorder,
			reasonUnsupportedContentEncoding,
		)
		return
	}
	if !contentcoding.IdentityAcceptable(
		headerFieldValues(ginContext.Request.Header, "Accept-Encoding"),
	) {
		handler.completeReason(ginContext, recorder, reasonNotAcceptable)
		return
	}

	body, err := readDecodedRequestBody(
		ginContext.Request,
		encoding,
		handler.RequestBodyLimit(),
		handler.RequestBodyLimit(),
	)
	if err != nil {
		if ginContext.Request.Context().Err() != nil {
			recorder.completeCanceled(ginContext.Request.Context(), 0, -1)
			return
		}
		if errors.Is(err, errRequestTooLarge) {
			handler.completeReason(ginContext, recorder, reasonRequestTooLarge)
			return
		}
		if errors.Is(err, contentcoding.ErrInvalidContentEncoding) {
			handler.completeReason(ginContext, recorder, reasonInvalidContentEncoding)
			return
		}
		handler.completeReason(ginContext, recorder, reasonInvalidProtocolRequest)
		return
	}
	recorder.recordRequestBody(accessKey, body)
	requestHeaders := ginContext.Request.Header.Clone()
	platformheader.StripRepresentationMetadata(requestHeaders)
	parsed := &dialect.ParsedRequest{
		Method:   ginContext.Request.Method,
		Path:     ginContext.Request.URL.Path,
		RawQuery: ginContext.Request.URL.RawQuery,
		Header:   requestHeaders,
		Body:     body,
	}
	metadata, err := selectedDialect.InspectRequest(parsed)
	if err != nil {
		if ginContext.Request.Context().Err() != nil {
			recorder.completeCanceled(ginContext.Request.Context(), 0, -1)
			return
		}
		handler.completeReason(ginContext, recorder, reasonInvalidProtocolRequest)
		return
	}
	model := ""
	if metadata.Model != nil {
		model = *metadata.Model
	}
	if len(model) > maxDataPlaneModelBytes {
		handler.completeReason(ginContext, recorder, reasonInvalidProtocolRequest)
		return
	}
	if ginContext.Request.Context().Err() != nil {
		recorder.completeCanceled(ginContext.Request.Context(), 0, -1)
		return
	}
	recorder.setClientModel(model)
	recorder.setOperation(metadata.Operation)
	recorder.setStream(metadata.Stream)
	if selectedRoute.ExternalBilling {
		if failure := handler.admitExternalBilling(
			ginContext.Request.Context(), recorder, accessKey, requestContext.billingCredential,
			ginContext.Request.Header, snapshot.Settings.Currency,
		); failure != nil {
			handler.completeReason(ginContext, recorder, *failure)
			return
		}
	}
	var boundAuto *automodel.Selection
	var binding state.ResponseBinding
	autoQuery := scheduler.Query{}
	if metadata.PreviousResponseID != "" {
		var found bool
		var failure *reason
		binding, found, failure = handler.lookupResponseBinding(
			ginContext.Request.Context(), accessKey.ID, metadata.PreviousResponseID,
		)
		if failure != nil {
			handler.completeReason(ginContext, recorder, *failure)
			return
		}
		if !found {
			handler.completeReason(ginContext, recorder, reasonResponseBindingNotFound)
			return
		}
		boundAuto = binding.AutoSelection
		autoQuery.AllowedCredentialRefs = map[uint]state.CredentialRef{binding.CredentialID: {
			ID: binding.CredentialID, GroupID: binding.GroupID, IdentityGeneration: binding.IdentityGeneration,
		}}
	}
	if _, automatic := snapshot.AutoModels.Lookup(model); automatic {
		ctx := ginContext.Request.Context()
		var failure *reason
		parsed, metadata, recorder.autoDecision, failure = handler.prepareAutoModel(ctx, snapshot, accessKey, selectedDialect, parsed, metadata, boundAuto, func() *reason {
			return handler.admitAutoQuota(ctx, snapshot, quotaAdmission)
		}, autoQuery)
		if failure != nil {
			handler.completeReason(ginContext, recorder, *failure)
			return
		}
		if ctx.Err() != nil {
			recorder.completeCanceled(ctx, 0, -1)
			return
		}
	}
	query := scheduler.Query{
		ClientProtocol:           selectedRoute.Protocol,
		Operation:                metadata.Operation,
		RouteRequirement:         metadata.RouteRequirement,
		ResponsesStorePreference: metadata.ResponsesStorePreference,
		ExternalModel:            metadata.Model,
		AdvisorModels:            metadata.AdvisorModels,
		AccessKey:                accessKey,
	}
	candidateGroupIDs := scheduler.CandidateGroupIDsForQuery(snapshot, query)
	capturedRefs := handler.registry.CaptureActiveCredentialRefs(candidateGroupIDs)
	allowedCredentialRefs := make(map[uint]state.CredentialRef, len(capturedRefs))
	for _, ref := range capturedRefs {
		allowedCredentialRefs[ref.ID] = ref
	}
	recorder.setOperation(metadata.Operation)
	recorder.setStream(metadata.Stream)
	recorder.setReasoning(metadata.Reasoning)
	recorder.setUsageApplicable(metadata.ObserveUsage)
	recorder.setPricingMode(metadata.PricingMode)
	recorder.setUsageDiagnostics(metadata.UsageDiagnostics)

	allowedCredentialIDs := make(map[uint]struct{}, len(allowedCredentialRefs))
	for credentialID := range allowedCredentialRefs {
		allowedCredentialIDs[credentialID] = struct{}{}
	}
	query.AllowedCredentialIDs = allowedCredentialIDs
	query.AllowedCredentialRefs = allowedCredentialRefs
	var requestAffinity requestAffinity
	if metadata.PreviousResponseID != "" {
		query.AllowedCredentialIDs = map[uint]struct{}{binding.CredentialID: {}}
		query.AllowedCredentialRefs = map[uint]state.CredentialRef{
			binding.CredentialID: {
				ID: binding.CredentialID, GroupID: binding.GroupID,
				IdentityGeneration: binding.IdentityGeneration,
			},
		}
	} else {
		requestAffinity = handler.resolveRequestAffinity(
			ginContext.Request.Context(),
			snapshot, accessKey.ID, selectedRoute.Protocol, metadata.AffinityPrefix, allowedCredentialRefs, metadata.PromptCacheKey,
		)
		query.PreferredCredentialID = requestAffinity.preferredCredentialID
	}
	iterator := scheduler.New(snapshot, handler.registry, query)
	handler.executeAttempts(
		ginContext,
		snapshot,
		iterator,
		retryAttemptLimit(snapshot.Settings.RetryCount),
		allowedCredentialRefs,
		selectedDialect,
		parsed,
		model,
		metadata,
		requestAffinity,
		recorder,
		quotaAdmission,
	)
}

func (handler *Handler) quotaNow() time.Time {
	if handler != nil && handler.now != nil {
		return handler.now()
	}
	return time.Now()
}

func (handler *Handler) logAccessQuotaCompletionFault(
	accessKeyID uint,
	completion accessquota.CompletionResult,
) {
	if completion.Fault == "" {
		return
	}
	utils.LogPlaneBestEffort(
		handler.logger,
		logrus.ErrorLevel,
		utils.LogPlaneData,
		logrus.Fields{
			"access_key_id": accessKeyID,
			"failure_type":  string(completion.Fault),
		},
		"Access key cost limit accounting saturated",
	)
}

func optionalModelValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func retryAfterSeconds(duration time.Duration) int {
	seconds := int((duration + time.Second - 1) / time.Second)
	if seconds < 1 {
		return 1
	}
	if seconds > 60 {
		return 60
	}
	return seconds
}

func (handler *Handler) completeReason(
	ginContext *gin.Context,
	recorder *requestRecorder,
	value reason,
) {
	recorder.completeReason(value)
	if err := handler.writeReason(ginContext, value); err != nil {
		handler.completeWriteTerminal(ginContext, recorder, value.Status)
	}
}

func (handler *Handler) completeWriteTerminal(
	ginContext *gin.Context,
	recorder *requestRecorder,
	selectedStatus int,
) {
	if ginContext != nil && ginContext.Request != nil &&
		ginContext.Request.Context().Err() != nil {
		status := 0
		if ginContext.Writer != nil && ginContext.Writer.Written() {
			status = ginContext.Writer.Status()
		}
		recorder.completeCanceled(ginContext.Request.Context(), status, -1)
		return
	}
	recorder.completeDownstreamWrite(selectedStatus)
}

func readDecodedRequestBody(
	request *http.Request,
	encoding contentcoding.Encoding,
	encodedLimit int64,
	decodedLimit int64,
) ([]byte, error) {
	if request == nil || request.Body == nil {
		return nil, fmt.Errorf("request body is required")
	}
	if encodedLimit < 0 {
		return nil, fmt.Errorf("encoded request body limit must not be negative")
	}
	if decodedLimit < 0 {
		return nil, fmt.Errorf("decoded request body limit must not be negative")
	}
	if request.ContentLength > 0 && request.ContentLength > encodedLimit {
		return nil, errRequestTooLarge
	}
	reader := io.Reader(request.Body)
	if encodedLimit < math.MaxInt64 {
		reader = io.LimitReader(request.Body, encodedLimit+1)
	}
	encoded, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("read request body: %w", err)
	}
	if int64(len(encoded)) > encodedLimit {
		return nil, errRequestTooLarge
	}
	body, err := contentcoding.DecodeLimited(encoding, encoded, decodedLimit)
	if errors.Is(err, contentcoding.ErrDecodedBodyTooLarge) {
		return nil, errRequestTooLarge
	}
	return body, err
}

func headerFieldValues(headers http.Header, name string) []string {
	var values []string
	for actualName, fieldValues := range headers {
		if strings.EqualFold(actualName, name) {
			values = append(values, fieldValues...)
		}
	}
	return values
}

func (handler *Handler) executeAttempts(
	ginContext *gin.Context,
	snapshot *state.ConfigSnapshot,
	iterator *scheduler.Iterator,
	forwardAttemptLimit int,
	allowedCredentialRefs map[uint]state.CredentialRef,
	selectedDialect dialect.Dialect,
	parsed *dialect.ParsedRequest,
	externalModel string,
	originalMetadata dialect.RequestMetadata,
	requestAffinity requestAffinity,
	recorder *requestRecorder,
	quotaAdmission *requestAccessQuotaAdmission,
) {
	stream := originalMetadata.Stream
	operation := originalMetadata.Operation
	var redactionCipher encryption.RedactionCipher
	if !snapshot.RequestRedaction.Empty() || redactionBusinessProtocol(selectedDialect.Protocol()) {
		var err error
		redactionCipher, err = handler.encryption.NewRedactionCipher(recorder.accessKeyID)
		if err != nil {
			handler.completeReason(ginContext, recorder, reasonRedactionFailed)
			return
		}
		defer handler.logUnrestoredRedactionTokens(redactionCipher, recorder.requestID)
	}
	type deferredAttempt struct {
		result        UpstreamResult
		decision      health.Decision
		upstreamModel string
		attemptIndex  int
	}
	var lastResponse *deferredAttempt
	var lastTransport *deferredAttempt
	var lastConversion *deferredAttempt
	var lastProviderError *deferredAttempt
	var lastEmptyResponse *deferredAttempt
	var recoveryRejection *deferredAttempt
	lastAttemptIndex := -1
	attemptSequence := 0
	forwardAttempts := 0
	type credentialRefreshRetry struct {
		selection scheduler.Selection
		ref       state.CredentialRef
	}
	var refreshRetry *credentialRefreshRetry
	authRefreshReplayUsed := false
	// attemptRelease frees the current attempt's credential concurrency slot.
	// It runs as soon as the upstream exchange returns; the defer covers every
	// return between acquisition and dispatch.
	attemptRelease := func() {}
	defer func() { attemptRelease() }()
	// groupRelease frees the current attempt's group concurrency slot.
	groupRelease := func() {}
	defer func() { groupRelease() }()
	concurrencySaturated := false
	// encryptedRetry pins one same-credential replay with the rejected
	// encrypted continuation state stripped. It is used at most once per request
	// and counts toward the retry budget: the opaque state is account-bound and
	// does not change between attempts.
	var encryptedRetry *encryptedContentRecoveryRetry
	encryptedReplayUsed := false
	type preparedRequest struct {
		configuredParameters  []string
		removedParameterPaths [][]string
		request               *dialect.ParsedRequest
		observations          dialect.RequestMetadata
		observationsAvailable bool
		err                   error
	}
	// 缓存仅属于本次请求；切换分组时释放旧结果，避免重试累积完整请求体。
	var preparedGroupID uint
	var cachedPrepared *preparedRequest
	loggedOverrideFailures := make(map[uint]struct{})
	var parameterOverrideFailure *reason
	prepareRequest := func(selection scheduler.Selection) (prepared preparedRequest) {
		if cachedPrepared != nil && preparedGroupID == selection.GroupID {
			return *cachedPrepared
		}
		cachedPrepared = nil
		preparedGroupID = selection.GroupID
		prepared = preparedRequest{
			request: parsed, observations: originalMetadata, observationsAvailable: true,
		}
		if recorder.autoDecision != nil {
			prepared.removedParameterPaths = append([][]string(nil), recorder.autoDecision.RemovedParameterPaths...)
		}
		defer func() {
			if prepared.err == nil {
				prepared.request, prepared.err = redactOutboundRequest(snapshot.RequestRedaction, selectedDialect.Protocol(), prepared.request, handler.RequestBodyLimit(), redactionCipher)
			}
			cachedPrepared = &prepared
		}()
		if operation == execution.OperationWebSearch {
			return prepared
		}
		routeModel := recorder.routeModel()
		body, applied, err := selection.Group.ParameterOverrides.ApplyWithLimit(
			selectedDialect.Protocol(),
			originalMetadata.Operation,
			routeModel,
			parsed.Body,
			handler.RequestBodyLimit(),
		)
		if err != nil {
			prepared.err = err
			return prepared
		}
		if !applied {
			return prepared
		}
		prepared.configuredParameters = selection.Group.ParameterOverrides.ConfiguredFields(selectedDialect.Protocol(), originalMetadata.Operation, routeModel)
		prepared.removedParameterPaths = append(prepared.removedParameterPaths,
			selection.Group.ParameterOverrides.RemovedPaths(selectedDialect.Protocol(), originalMetadata.Operation, routeModel)...)
		request := &dialect.ParsedRequest{
			Method: parsed.Method, Path: parsed.Path, RawQuery: parsed.RawQuery,
			Header: parsed.Header.Clone(), Body: body,
		}
		// Advisor tools introduced by overrides must satisfy the same native route and model access rules.
		advisors, advisorErr := dialect.InspectAdvisorModels(body)
		if advisorErr != nil || !scheduler.AdvisorModelsAllowed(selection.Group.Models, advisors, snapshot.AccessKeysByID[recorder.accessKeyID]) ||
			(len(advisors) > 0 && selection.RouteMode != execution.RouteNative) {
			prepared.err = ErrUpstreamProtocol
			return prepared
		}
		// Routing metadata is frozen from the original client request. Refresh only
		// attempt-local observations, and never block dispatch when observation fails.
		// An unavailable observation stays unknown instead of reusing client values.
		prepared.observations = dialect.RequestMetadata{ObserveUsage: originalMetadata.ObserveUsage}
		prepared.observationsAvailable = false
		if metadata, inspectErr := selectedDialect.InspectRequest(request); inspectErr == nil {
			prepared.observations = dialect.RequestMetadata{
				ObserveUsage:     originalMetadata.ObserveUsage,
				PricingMode:      metadata.PricingMode,
				UsageDiagnostics: metadata.UsageDiagnostics,
				Reasoning:        metadata.Reasoning,
			}
			prepared.observationsAvailable = true
		}
		prepared.request = request
		return prepared
	}
	replacePreparedBody := func(prepared preparedRequest, body []byte) preparedRequest {
		prepared.request = withRequestBody(prepared.request, body)
		prepared.observations = originalMetadata
		prepared.observationsAvailable = false
		if metadata, inspectErr := selectedDialect.InspectRequest(prepared.request); inspectErr == nil {
			prepared.observations = dialect.RequestMetadata{
				ObserveUsage:     originalMetadata.ObserveUsage,
				PricingMode:      metadata.PricingMode,
				UsageDiagnostics: metadata.UsageDiagnostics,
				Reasoning:        metadata.Reasoning,
			}
			prepared.observationsAvailable = true
		}
		return prepared
	}
	invalidLineageSession := handler.invalidLineageKey(
		recorder.accessKeyID,
		selectedDialect.Protocol(),
		originalMetadata,
	)
	decisionContextForSelection := func(selection scheduler.Selection) health.DecisionContext {
		defaultRateLimitCooldown := fixedCooldown
		credentialRefreshable := false
		if connection.Normalize(selection.Group.ConnectionType) == connection.Subscription {
			defaultRateLimitCooldown = subscriptionruntime.DefaultRefreshFailureCooldown
			credentialRefreshable = true
		}
		method := ""
		if parsed != nil {
			method = parsed.Method
		}
		return health.DecisionContext{
			ErrorRules:                selection.Group.ErrorRules,
			DefaultRateLimitCooldown:  defaultRateLimitCooldown,
			HTTP429CredentialCooldown: selection.Group.HTTP429CredentialCooldown,
			CredentialRefreshable:     credentialRefreshable,
			Method:                    method,
			Operation:                 operation,
		}
	}
	recordCandidatePreparationFailure := func(
		selection scheduler.Selection,
		attemptObservations dialect.RequestMetadata,
		attemptObservationsAvailable bool,
		code string,
		summary string,
		scope execution.ErrorScope,
	) bool {
		attemptSequence++
		if attemptSequence == 1 && (originalMetadata.PreviousResponseID != "" ||
			(requestAffinity.preferredCredentialID != 0 && selection.CredentialID == requestAffinity.preferredCredentialID)) {
			kind := requestAffinity.kind
			if originalMetadata.PreviousResponseID != "" {
				kind = telemetry.AffinityResponseContinuity
			}
			recorder.setAffinityHit(true, kind)
		}
		updateDebugHeaders(ginContext.Writer.Header(), selection.Group.Name, attemptSequence)
		if recorder != nil {
			recorder.freezeNextAttemptPricing(
				handler.freezeAttemptPricing(
					selection,
					attemptObservations,
					attemptObservationsAvailable,
					snapshot.AccessKeysByID[recorder.accessKeyID],
				),
			)
		}
		attemptStarted := recorder.beforeForward()
		evidence := execution.ErrorEvidence{
			Kind: execution.ErrorKindInternal, OriginHint: execution.ErrorOriginInternal,
			ScopeHint: scope, Code: code, Summary: summary,
		}
		result := UpstreamResult{
			Err:           fmt.Errorf("%w: candidate preparation failed", ErrUpstreamProtocol),
			DispatchState: execution.DispatchNotSent, ExecutionError: &evidence,
			ErrorSummary: summary,
		}
		attemptCompleted := time.Time{}
		if recorder != nil {
			attemptCompleted = recorder.now()
		}
		attemptNow := handler.now()
		decision := judgeUpstreamResult(
			result,
			attemptNow,
			decisionContextForSelection(selection),
		)
		recordedAttempt := recorder.recordAttempt(
			selection, nil, result, decision, attemptStarted, attemptCompleted,
		)
		lastAttemptIndex = recordedAttempt
		handler.applyGroupDecisionEffect(selection.Group, allowedCredentialRefs[selection.CredentialID], 0, decision, 0, attemptNow, optionalModelValue(selection.UpstreamModelID))
		if decision.Effect == health.EffectSkipGroup {
			iterator.SkipGroup(selection.GroupID)
		}
		lastTransport = &deferredAttempt{
			result: result, decision: decision,
			upstreamModel: optionalModelValue(selection.UpstreamModelID),
			attemptIndex:  recordedAttempt,
		}
		if decision.Retry != health.RetryNone {
			recorder.retryIfAnotherForward(recordedAttempt)
		}
		return decision.Retry != health.RetryNone
	}
	for forwardAttempts < forwardAttemptLimit {
		if ginContext.Request.Context().Err() != nil {
			recorder.completeCanceled(ginContext.Request.Context(), 0, lastAttemptIndex)
			return
		}
		forceCredentialRefresh := false
		var selection scheduler.Selection
		var ref state.CredentialRef
		if encryptedRetry != nil {
			// Replay the same credential with the rejected encrypted state
			// stripped. Pinning the credential is required: the sanitized
			// body no longer needs the authoring account, but keeping it
			// avoids re-routing a continuation turn mid-flight.
			selection = encryptedRetry.selection
			currentRef, exists := handler.registry.CredentialRef(selection.CredentialID)
			if !exists || currentRef.GroupID != selection.GroupID ||
				currentRef.IdentityGeneration != encryptedRetry.ref.IdentityGeneration {
				encryptedRetry = nil
				continue
			}
			ref = currentRef
			if !iterator.ChargeReplay(selection, ref) {
				encryptedRetry = nil
				continue
			}
		} else if refreshRetry != nil {
			selection = refreshRetry.selection
			currentRef, exists := handler.registry.CredentialRef(selection.CredentialID)
			if !exists || currentRef.GroupID != selection.GroupID ||
				currentRef.IdentityGeneration != refreshRetry.ref.IdentityGeneration ||
				currentRef.EncryptedProxy != refreshRetry.ref.EncryptedProxy ||
				currentRef.ProxyFingerprint != refreshRetry.ref.ProxyFingerprint {
				refreshRetry = nil
				continue
			}
			ref = currentRef
			authRefreshReplayUsed = true
			forceCredentialRefresh = currentRef.Version <= refreshRetry.ref.Version
			refreshRetry = nil
			if !iterator.ChargeReplay(selection, ref) {
				continue
			}
		} else {
			var err error
			selection, err = iterator.Next()
			if errors.Is(err, scheduler.ErrExhausted) {
				break
			}
			if err != nil {
				break
			}
			candidateRef, allowed := allowedCredentialRefs[selection.CredentialID]
			if !allowed || candidateRef.GroupID != selection.GroupID {
				continue
			}
			ref = candidateRef
		}
		encrypted, active := handler.registry.ActiveEncryptedCredentialDataIfMatch(ref)
		if !active {
			continue
		}
		recorder.startTiming()
		prepared := prepareRequest(selection)
		if prepared.err != nil {
			if errors.Is(prepared.err, requestredact.ErrContent) {
				handler.completeReason(ginContext, recorder, reasonRedactionFailed)
				return
			}
			if errors.Is(prepared.err, errRequestTooLarge) || errors.Is(prepared.err, parameteroverride.ErrBodyTooLarge) {
				if parameterOverrideFailure == nil {
					parameterOverrideFailure = &reasonRequestTooLarge
				}
			} else {
				parameterOverrideFailure = &reasonParameterOverrideUnavailable
			}
			if _, logged := loggedOverrideFailures[selection.GroupID]; !logged {
				utils.LogPlaneBestEffort(
					handler.logger,
					logrus.WarnLevel,
					utils.LogPlaneData,
					logrus.Fields{"group_id": selection.GroupID, "reason": "apply_failed"},
					"Parameter override failed for an upstream Group",
				)
				loggedOverrideFailures[selection.GroupID] = struct{}{}
			}
			iterator.SkipGroup(selection.GroupID)
			continue
		}
		if encryptedRetry != nil || encryptedReplayUsed {
			// Keep the recovery active for later candidate failover. Rebuild from
			// that candidate's prepared body so another group's model/parameter
			// overrides are not inherited from the failed candidate.
			var recoveryBody []byte
			if encryptedRetry != nil {
				recoveryBody = encryptedRetry.body
				encryptedRetry = nil
			} else {
				cleaned, _, _, err := codexrecovery.Sanitize(prepared.request.Body, handler.RequestBodyLimit())
				if err != nil {
					handler.completeReason(ginContext, recorder, reasonRequestTooLarge)
					return
				}
				recoveryBody = cleaned
			}
			if recoveryBody != nil {
				prepared = replacePreparedBody(prepared, recoveryBody)
			}
		}
		if !encryptedReplayUsed && invalidLineageSession != "" {
			lineageKey := codexrecovery.InvalidLineageKey(ref.ID, ref.IdentityGeneration, invalidLineageSession)
			digests, itemIDs, err := handler.invalidLineage.Lookup(ginContext.Request.Context(), lineageKey)
			handler.logLineageFailure(err)
			if err == nil {
				removed := 0
				body := prepared.request.Body
				if stripped, removals, ok, err := codexrecovery.StripEncryptedContentDigests(body, digests, handler.RequestBodyLimit()); err != nil {
					handler.completeReason(ginContext, recorder, reasonRequestTooLarge)
					return
				} else if ok {
					body = stripped
					removed += removals.Total()
				}
				if stripped, removals, ok, err := codexrecovery.StripHistoryItemIDs(body, itemIDs, handler.RequestBodyLimit()); err != nil {
					handler.completeReason(ginContext, recorder, reasonRequestTooLarge)
					return
				} else if ok {
					body = stripped
					removed += removals.Total()
				}
				if removed > 0 {
					prepared = replacePreparedBody(prepared, body)
					utils.LogPlaneBestEffort(handler.logger, logrus.InfoLevel, utils.LogPlaneData,
						logrus.Fields{"event": "responses_context_lineage_strip", "credential_id": selection.CredentialID, "group_id": selection.GroupID, "removed": removed},
						"Removed continuation state already rejected by this session's upstream")
				}
			}
		}
		attemptObservations := prepared.observations
		attemptObservationsAvailable := prepared.observationsAvailable
		decryptedCredential, err := handler.encryption.Decrypt(encrypted)
		if err != nil {
			if !recordCandidatePreparationFailure(
				selection,
				attemptObservations,
				attemptObservationsAvailable,
				"credential_decrypt_failed",
				"Stored credential could not be decrypted.",
				execution.ErrorScopeCredential,
			) {
				break
			}
			continue
		}
		normalizedCredential, err := normalizeChannelCredential(
			handler.channels,
			handler.subscriptions,
			selection.ChannelID,
			selection.Group.ConnectionType,
			decryptedCredential,
		)
		if err != nil {
			if !recordCandidatePreparationFailure(
				selection,
				attemptObservations,
				attemptObservationsAvailable,
				"credential_normalization_failed",
				"Stored credential could not be prepared.",
				execution.ErrorScopeCredential,
			) {
				break
			}
			continue
		}
		effectiveProxy, proxyFingerprint, err := resolveAttemptProxy(
			handler.encryption,
			selection.Group.Proxy,
			ref,
		)
		if err != nil {
			code := "group_proxy_prepare_failed"
			summary := "Group proxy configuration could not be prepared."
			scope := execution.ErrorScopeGroup
			if ref.EncryptedProxy != "" || ref.ProxyFingerprint != "" {
				code = "credential_proxy_prepare_failed"
				summary = "Credential proxy configuration could not be prepared."
				scope = execution.ErrorScopeCredential
			}
			if !recordCandidatePreparationFailure(
				selection,
				attemptObservations,
				attemptObservationsAvailable,
				code,
				summary,
				scope,
			) {
				break
			}
			continue
		}
		// 护栏在占用业务凭据并发槽之前审查最终内容；同一内容的结果在本请求内复用。
		// 取消已有响应不创建内容，不能启动新的审查调用或被审查组满额阻止。
		if operation != execution.OperationResponsesCancel {
			if failure := handler.checkRequestAudit(ginContext.Request.Context(), snapshot, snapshot.AccessKeysByID[recorder.accessKeyID], prepared.request.Body, recorder, func() *reason {
				return handler.admitAutoQuota(ginContext.Request.Context(), snapshot, quotaAdmission)
			}); failure != nil {
				handler.completeReason(ginContext, recorder, *failure)
				return
			}
		}
		if ginContext.Request.Context().Err() != nil {
			recorder.completeCanceled(ginContext.Request.Context(), 0, lastAttemptIndex)
			return
		}
		// A full group rejects the request outright: no other group or
		// credential is tried to get around the limit.
		if operation != execution.OperationResponsesCancel {
			release, failure, err := handler.acquireGroupConcurrency(ginContext.Request.Context(), selection.GroupID)
			if err != nil {
				handler.completeLimitStateFailure(ginContext, recorder, "concurrency.acquire_group", err)
				return
			}
			if failure != nil {
				handler.completeReason(ginContext, recorder, *failure)
				return
			}
			groupRelease = release
		}
		// A full credential is skipped without spending a forward attempt; the
		// iterator never returns it again for this request.
		release, acquired, err := handler.concurrency.Acquire(
			ginContext.Request.Context(), selection.CredentialID, ref.ConcurrencyLimit,
		)
		if err != nil {
			handler.completeLimitStateFailure(ginContext, recorder, "credential_concurrency.acquire", err)
			return
		}
		if !acquired {
			groupRelease()
			concurrencySaturated = true
			continue
		}
		attemptRelease = release
		if quotaAdmission != nil && !quotaAdmission.admitted {
			ticket, decision, err := handler.accessQuota.Admit(
				ginContext.Request.Context(),
				quotaAdmission.snapshot,
				quotaAdmission.accessKeyID,
				handler.quotaNow(),
			)
			if err != nil {
				handler.completeLimitStateFailure(ginContext, recorder, "access_quota.admit", err)
				return
			}
			if !decision.Allowed {
				handler.completeAccessQuotaReason(ginContext, recorder, decision)
				return
			}
			quotaAdmission.ticket = ticket
			quotaAdmission.admitted = true
		}

		attemptSequence++
		forwardAttempts++
		recoveryRejection = nil
		if attemptSequence == 1 && (originalMetadata.PreviousResponseID != "" ||
			(requestAffinity.preferredCredentialID != 0 && selection.CredentialID == requestAffinity.preferredCredentialID)) {
			kind := requestAffinity.kind
			if originalMetadata.PreviousResponseID != "" {
				kind = telemetry.AffinityResponseContinuity
			}
			recorder.setAffinityHit(true, kind)
		}
		updateDebugHeaders(ginContext.Writer.Header(), selection.Group.Name, attemptSequence)
		executionRequestID := "untracked"
		if recorder != nil && recorder.requestID != "" {
			executionRequestID = recorder.requestID
		}
		restoreCipher := redactionCipher
		if !redactionMayRestore(prepared.request, snapshot.RequestRedaction.Reversible()) {
			restoreCipher = nil
		}
		input := ForwardInput{
			ConfiguredParameters:  prepared.configuredParameters,
			RemovedParameterPaths: prepared.removedParameterPaths,
			Dialect:               selectedDialect, ObserveUsage: attemptObservations.ObserveUsage,
			RedactionCipher: restoreCipher,
			Group:           selection.Group, APIKey: normalizedCredential.apiKey,
			CredentialSecrets: normalizedCredential.secrets, Request: prepared.request,
			ExternalModel:            externalModel,
			UpstreamModelID:          optionalModelValue(selection.UpstreamModelID),
			RequestID:                executionRequestID,
			AttemptID:                executionRequestID + ":" + strconv.Itoa(attemptSequence),
			AttemptSequence:          uint32(attemptSequence),
			ClientProtocol:           selectedDialect.Protocol(),
			Operation:                originalMetadata.Operation,
			RouteRequirement:         originalMetadata.RouteRequirement,
			ResponsesStorePreference: originalMetadata.ResponsesStorePreference,
			ResponsesStoreDowngraded: selection.ResponsesStoreDowngraded,
			ChannelID:                string(selection.ChannelID),
			RouteMode:                execution.RouteMode(selection.RouteMode),
			TargetConfig:             selection.ResolvedTarget.TargetConfig,
			Credential: execution.NewCredentialSnapshot(
				selection.CredentialID,
				ref.Version,
				ref.IdentityGeneration,
				normalizedCredential.payload,
			),
			Proxy:                  effectiveProxy,
			ProxyFingerprint:       proxyFingerprint,
			ForceCredentialRefresh: forceCredentialRefresh,
			ContinuityKey:          requestAffinity.continuityKey,
			// 豁免依据实际发往上游的请求：分组参数覆盖可能写入 conversation 或 generate。
			EmptyResponseRetry: stream && emptyResponseRetryEnabled(
				selection.Group, originalMetadata, prepared.request.Body,
			),
			OnResponse: handler.responseBindingObserver(ginContext.Request.Context(), recorder.accessKeyID, selection, ref, prepared.request, recorder.autoSelection()),
			OnFirstResponse: func() {
				recorder.recordFirstResponse()
			},
		}
		if recorder != nil {
			if recorder.autoDecision != nil {
				input.OnFirstOutput = recorder.recordFirstOutput
			}
			recorder.freezeNextAttemptPricing(
				handler.freezeAttemptPricing(
					selection,
					attemptObservations,
					attemptObservationsAvailable,
					snapshot.AccessKeysByID[recorder.accessKeyID],
				),
			)
		}
		attemptStarted := recorder.beforeForward()
		var result UpstreamResult
		if stream {
			result = handler.forwarder.ForwardStream(ginContext.Request.Context(), input, ginContext.Writer)
			if result.Committed {
				// Redis lease release is bookkeeping, not response delivery time.
				recorder.finishTiming()
			}
		} else {
			result = handler.forwarder.Forward(ginContext.Request.Context(), input)
		}
		attemptRelease()
		groupRelease()
		result = normalizeUpstreamResultContract(result)
		if !stream && result.HasResponse() && !result.ProviderErrorBeforeCommit &&
			result.DispatchState != execution.DispatchLocal &&
			result.StatusCode >= http.StatusOK && result.StatusCode < http.StatusMultipleChoices {
			if input.OnResponse != nil {
				if err := input.OnResponse(result.Body); err != nil {
					result.Err = err
					result.ExecutionError = responseOwnershipEvidence(err)
				}
			}
		}
		attemptCompleted := time.Time{}
		if recorder != nil {
			attemptCompleted = recorder.now()
		}
		requestCanceled := ginContext.Request.Context().Err() != nil
		if stream && result.Committed && result.Stream.EndReason == StreamEndNone {
			result.Stream = prioritizeStreamObservation(
				ginContext.Request.Context(),
				result.Err,
				result.Stream,
			)
		}
		attemptNow := handler.now()
		resultForDecision := result
		if requestCanceled {
			resultForDecision.Err = ginContext.Request.Context().Err()
		}
		decision := judgeUpstreamResult(
			resultForDecision,
			attemptNow,
			decisionContextForSelection(selection),
		)
		if result.Committed {
			if recorder != nil {
				recordedAttempt := recorder.recordStreamAttempt(
					selection, normalizedCredential.secrets, result, decision, attemptStarted, attemptCompleted,
				)
				recorder.completeStream(result, optionalModelValue(selection.UpstreamModelID), recordedAttempt)
			}
			handler.applyGroupDecisionEffect(
				selection.Group,
				ref,
				0,
				decision,
				result.StatusCode,
				attemptNow,
				optionalModelValue(selection.UpstreamModelID),
			)
			handler.maybeCalibrateQuotaCooldown(selection.Group, ref, decision, result, attemptNow)
			if stream && result.Stream.EndReason == StreamEndCleanEOF {
				handler.recordCredentialSuccess(ref, attemptNow)
				if originalMetadata.PreviousResponseID == "" {
					handler.recordAffinitySuccess(requestAffinity, selection, ref)
				}
			}
			return
		}
		if requestCanceled {
			if recorder != nil {
				recordedAttempt := recorder.recordAttempt(
					selection,
					normalizedCredential.secrets,
					result,
					decision,
					attemptStarted,
					attemptCompleted,
				)
				recorder.completeCanceled(ginContext.Request.Context(), 0, recordedAttempt)
			}
			if decision.Effect == health.EffectCooldownModel || decision.Effect == health.EffectCooldownCredential {
				handler.applyGroupDecisionEffect(selection.Group, ref, 0, decision, result.StatusCode, attemptNow, optionalModelValue(selection.UpstreamModelID))
				handler.maybeCalibrateQuotaCooldown(selection.Group, ref, decision, result, attemptNow)
			}
			return
		}
		if operation != execution.OperationWebSearch && !stream && result.DispatchState != execution.DispatchLocal &&
			!result.ProviderErrorBeforeCommit && result.HasResponse() &&
			result.StatusCode >= http.StatusOK &&
			result.StatusCode < http.StatusMultipleChoices {
			handler.recordCredentialSuccess(ref, attemptNow)
		}
		recordedAttempt := recorder.recordAttempt(
			selection, normalizedCredential.secrets, result, decision, attemptStarted, attemptCompleted,
		)
		lastAttemptIndex = recordedAttempt
		handler.applyGroupDecisionEffect(
			selection.Group,
			ref,
			refreshCooldownCredentialVersion(result, ref.Version),
			decision,
			result.StatusCode,
			attemptNow,
			optionalModelValue(selection.UpstreamModelID),
		)
		handler.maybeCalibrateQuotaCooldown(selection.Group, ref, decision, result, attemptNow)
		if decision.Retry == health.RetryRefreshCredential &&
			!authRefreshReplayUsed && forwardAttempts < forwardAttemptLimit {
			refreshRetry = &credentialRefreshRetry{selection: selection, ref: ref}
		}
		if decision.Retry != health.RetryNone {
			iterator.AdvancePriority(selection)
		}
		if decision.Effect == health.EffectSkipGroup {
			iterator.SkipGroup(selection.GroupID)
		}
		// Recover rejected continuation state before ordinary account failover:
		// rebuild inline history without upstream-bound IDs/encrypted content
		// and replay once on the current credential. The replay runs after the
		// group's error rules and counts toward the retry budget. Later candidate
		// retries keep using recovered history rather than restoring the rejected state.
		if signal := encryptedContentRecoverySignal(result); signal != "" &&
			encryptedContentRecoveryApplies(selectedDialect.Protocol(), result.Committed) {
			if encryptedReplayUsed {
				// The one-time cleanup replay still hit the same rejection.
				// Retrying again is deterministic, so hand back an explicit
				// terminal instead of a retryable failure.
				recorder.completeProviderError(
					result,
					optionalModelValue(selection.UpstreamModelID),
					recordedAttempt,
				)
				handler.completeReason(ginContext, recorder, reasonEncryptedContentRecoveryExhausted)
				return
			}
			if invalidLineageSession != "" {
				var digests, itemIDs []string
				if codexrecovery.InvalidEncryptedContentSignal(signal) {
					digests = codexrecovery.EncryptedContentDigests(prepared.request.Body)
				}
				// An item-ID rejection does not invalidate encrypted contents.
				if codexrecovery.InvalidItemIDSignal(signal) {
					itemIDs = codexrecovery.HistoryItemIDs(prepared.request.Body)
				}
				added, err := handler.invalidLineage.Mark(ginContext.Request.Context(),
					codexrecovery.InvalidLineageKey(ref.ID, ref.IdentityGeneration, invalidLineageSession), digests, itemIDs)
				handler.logLineageFailure(err)
				if added > 0 {
					utils.LogPlaneBestEffort(handler.logger, logrus.InfoLevel, utils.LogPlaneData,
						logrus.Fields{"event": "responses_context_lineage_mark", "credential_id": selection.CredentialID, "group_id": selection.GroupID, "records": added},
						"Remembered rejected continuation state for this client session")
				}
			}
			// 错误规则不允许重试、要求跳过分组或重试次数已用完时不重放，沿用普通失败处理；
			// 拒绝记录已写入，下一次请求发送前仍会清理。
			if decision.Retry != health.RetryNone && decision.Effect != health.EffectSkipGroup &&
				forwardAttempts < forwardAttemptLimit {
				if sanitized, removals, ok, err := codexrecovery.Sanitize(prepared.request.Body, handler.RequestBodyLimit()); err != nil {
					recorder.bindUsage(recordedAttempt, result.Usage, true)
					handler.completeReason(ginContext, recorder, reasonRequestTooLarge)
					return
				} else if ok {
					utils.LogPlaneBestEffort(
						handler.logger,
						logrus.InfoLevel,
						utils.LogPlaneData,
						logrus.Fields{
							"event":         "codex_encrypted_content_recovery_retry",
							"signal":        string(signal),
							"credential_id": selection.CredentialID,
							"group_id":      selection.GroupID,
							"removed":       removals.Total(),
							"history_ids":   removals.HistoryItemID,
						},
						"Replaying the request on the same credential with rejected continuation state removed",
					)
					encryptedRetry = &encryptedContentRecoveryRetry{
						selection: selection,
						ref:       ref,
						body:      sanitized,
					}
					encryptedReplayUsed = true
					// Keep the rejection only until another forwarding attempt starts.
					// It is the fallback if the recovery replay cannot execute.
					recoveryRejection = &deferredAttempt{
						result: result, decision: decision,
						upstreamModel: optionalModelValue(selection.UpstreamModelID),
						attemptIndex:  recordedAttempt,
					}
					recorder.retryIfAnotherForward(recordedAttempt)
					continue
				}
				utils.LogPlaneBestEffort(
					handler.logger,
					logrus.WarnLevel,
					utils.LogPlaneData,
					logrus.Fields{
						"event":         "codex_encrypted_content_recovery_skipped",
						"signal":        string(signal),
						"credential_id": selection.CredentialID,
						"group_id":      selection.GroupID,
						"reason":        "no_removable_encrypted_content",
					},
					"Continuation state was rejected but no safely removable state was found",
				)
			}
		}
		if result.StatusCode >= http.StatusContinue && result.StatusCode < http.StatusOK {
			recorder.completeTransport(
				reasonUpstreamProtocol,
				optionalModelValue(selection.UpstreamModelID),
				recordedAttempt,
			)
			if err := handler.writeReason(ginContext, reasonUpstreamProtocol); err != nil {
				handler.completeWriteTerminal(ginContext, recorder, reasonUpstreamProtocol.Status)
			}
			return
		}
		if result.EmptyResponseBeforeCommit {
			if decision.Retry != health.RetryNone && forwardAttempts < forwardAttemptLimit {
				lastEmptyResponse = &deferredAttempt{
					result:        result,
					decision:      decision,
					upstreamModel: optionalModelValue(selection.UpstreamModelID),
					attemptIndex:  recordedAttempt,
				}
				recorder.retryIfAnotherForward(recordedAttempt)
				continue
			}
			handler.completeEmptyResponse(ginContext, recorder, result, decision,
				optionalModelValue(selection.UpstreamModelID), recordedAttempt)
			return
		}
		if result.ProviderErrorBeforeCommit {
			if decision.Retry != health.RetryNone {
				lastProviderError = &deferredAttempt{
					result:        result,
					decision:      decision,
					upstreamModel: optionalModelValue(selection.UpstreamModelID),
					attemptIndex:  recordedAttempt,
				}
				recorder.retryIfAnotherForward(recordedAttempt)
				continue
			}
			recorder.completeProviderError(
				result,
				optionalModelValue(selection.UpstreamModelID),
				recordedAttempt,
			)
			value := providerErrorReason(result)
			if value.Status == http.StatusTooManyRequests {
				setCooldownRetryAfter(ginContext, decision.CooldownUntil, handler.now())
			}
			if err := handler.writeReason(ginContext, value); err != nil {
				handler.completeWriteTerminal(ginContext, recorder, value.Status)
			}
			return
		}
		if result.HasResponse() {
			lastResponse = &deferredAttempt{
				result: result, decision: decision, upstreamModel: optionalModelValue(selection.UpstreamModelID), attemptIndex: recordedAttempt,
			}
			if decision.Retry != health.RetryNone {
				recorder.retryIfAnotherForward(recordedAttempt)
				continue
			}
			writeErr := handler.writeUpstreamResponse(ginContext, result)
			handler.completeResponse(recorder, result, decision, optionalModelValue(selection.UpstreamModelID), recordedAttempt)
			if writeErr != nil {
				handler.completeWriteTerminal(ginContext, recorder, result.StatusCode)
				return
			}
			if result.DispatchState != execution.DispatchLocal &&
				result.StatusCode >= http.StatusOK && result.StatusCode < http.StatusMultipleChoices &&
				originalMetadata.PreviousResponseID == "" {
				handler.recordAffinitySuccess(requestAffinity, selection, ref)
			}
			return
		}
		if errors.Is(result.Err, context.Canceled) {
			recorder.completeCanceled(ginContext.Request.Context(), 0, recordedAttempt)
			return
		}
		if decision.Retry != health.RetryNone {
			deferred := &deferredAttempt{
				result: result, decision: decision, upstreamModel: optionalModelValue(selection.UpstreamModelID), attemptIndex: recordedAttempt,
			}
			if isConversionUnsupportedResult(result) {
				lastConversion = deferred
			} else {
				lastTransport = deferred
			}
			recorder.retryIfAnotherForward(recordedAttempt)
			continue
		}
		value := transportReason(result)
		recorder.completeTransport(value, optionalModelValue(selection.UpstreamModelID), recordedAttempt)
		if value.Code == reasonResponseRedactionFailed.Code {
			// 下游还原失败不代表上游未计费；沿用已冻结的该次尝试报价。
			recorder.bindUsage(recordedAttempt, result.Usage, true)
		}
		if err := handler.writeReason(ginContext, value); err != nil {
			handler.completeWriteTerminal(ginContext, recorder, value.Status)
		}
		return
	}

	if recoveryRejection != nil {
		switch {
		case recoveryRejection.result.ProviderErrorBeforeCommit:
			lastProviderError = recoveryRejection
		case recoveryRejection.result.HasResponse():
			lastResponse = recoveryRejection
		default:
			lastTransport = recoveryRejection
		}
	}
	if lastEmptyResponse != nil {
		handler.completeEmptyResponse(
			ginContext,
			recorder,
			lastEmptyResponse.result,
			lastEmptyResponse.decision,
			lastEmptyResponse.upstreamModel,
			lastEmptyResponse.attemptIndex,
		)
		return
	}
	if lastProviderError != nil {
		recorder.completeProviderError(
			lastProviderError.result,
			lastProviderError.upstreamModel,
			lastProviderError.attemptIndex,
		)
		value := providerErrorReason(lastProviderError.result)
		if value.Status == http.StatusTooManyRequests {
			setCooldownRetryAfter(ginContext, lastProviderError.decision.CooldownUntil, handler.now())
		}
		if err := handler.writeReason(ginContext, value); err != nil {
			handler.completeWriteTerminal(ginContext, recorder, value.Status)
		}
		return
	}
	if lastResponse != nil {
		writeErr := handler.writeUpstreamResponse(ginContext, lastResponse.result)
		handler.completeResponse(
			recorder,
			lastResponse.result,
			lastResponse.decision,
			lastResponse.upstreamModel,
			lastResponse.attemptIndex,
		)
		if writeErr != nil {
			handler.completeWriteTerminal(
				ginContext,
				recorder,
				lastResponse.result.StatusCode,
			)
			return
		}
		return
	}
	if lastTransport != nil {
		value := transportReason(lastTransport.result)
		recorder.completeTransport(value, lastTransport.upstreamModel, lastTransport.attemptIndex)
		if err := handler.writeReason(ginContext, value); err != nil {
			handler.completeWriteTerminal(ginContext, recorder, value.Status)
		}
		return
	}
	if lastConversion != nil {
		value := reasonProtocolConversionUnsupported
		recorder.completeTransport(value, lastConversion.upstreamModel, lastConversion.attemptIndex)
		if err := handler.writeReason(ginContext, value); err != nil {
			handler.completeWriteTerminal(ginContext, recorder, value.Status)
		}
		return
	}
	if iterator.StaticReason() == scheduler.ReasonModelRequiredByFilter {
		handler.completeReason(ginContext, recorder, reasonModelRequiredByFilter)
		return
	}
	if iterator.StaticReason() == scheduler.ReasonAdvisorModelUnavailable {
		handler.completeReason(ginContext, recorder, reasonAdvisorModelUnavailable)
		return
	}
	if parameterOverrideFailure != nil && lastAttemptIndex < 0 {
		handler.completeReason(ginContext, recorder, *parameterOverrideFailure)
		return
	}
	if until, limited := iterator.CooldownUntil(); limited {
		setCooldownRetryAfter(ginContext, until, handler.now())
		handler.completeReason(ginContext, recorder, reasonUpstreamRateLimited)
		return
	}
	if concurrencySaturated {
		ginContext.Writer.Header().Set("Retry-After", "1")
		handler.completeReason(ginContext, recorder, reasonCredentialConcurrencyLimited)
		return
	}
	handler.completeReason(ginContext, recorder, reasonNoCandidate)
}

func setCooldownRetryAfter(ctx *gin.Context, until, now time.Time) {
	if until.After(now) {
		ctx.Writer.Header().Set("Retry-After", strconv.FormatInt(int64(math.Ceil(until.Sub(now).Seconds())), 10))
	}
}

func initializeDebugHeaders(headers http.Header) {
	headers.Set(debugHeaderGroup, "")
	headers.Set(debugHeaderAttempts, "0")
}

func updateDebugHeaders(headers http.Header, group string, attempts int) {
	headers.Set(debugHeaderGroup, group)
	headers.Set(debugHeaderAttempts, strconv.Itoa(attempts))
}

func transportReason(result UpstreamResult) reason {
	switch {
	case isConversionUnsupportedResult(result):
		return reasonProtocolConversionUnsupported
	case result.DispatchState == execution.DispatchNotSent && result.ExecutionError != nil &&
		result.ExecutionError.Kind == execution.ErrorKindInvalidRequest:
		return reasonInvalidProtocolRequest
	case errors.Is(result.Err, errResponseOwnershipUnavailable):
		return reasonClusterStateUnavailable
	case errors.Is(result.Err, ErrUpstreamProtocol):
		return reasonUpstreamProtocol
	case errors.Is(result.Err, errRedactionStream), errors.Is(result.Err, errUnaryRestore):
		return reasonResponseRedactionFailed
	case isTimeoutError(result.Err):
		return reasonUpstreamTimeout
	default:
		return reasonUpstreamConnect
	}
}

func isConversionUnsupportedResult(result UpstreamResult) bool {
	return result.ExecutionError != nil &&
		result.ExecutionError.Kind == execution.ErrorKindConversionUnsupported
}

func (handler *Handler) writeUpstreamResponse(ginContext *gin.Context, result UpstreamResult) error {
	return handler.writeBufferedResponse(ginContext, result.StatusCode, result.Header, result.Body)
}

func (handler *Handler) writeBufferedResponse(
	ginContext *gin.Context,
	status int,
	headers http.Header,
	body []byte,
) (err error) {
	if handler == nil || ginContext == nil {
		return fmt.Errorf("downstream response writer is required")
	}
	controlled := newStreamWriteController(ginContext.Writer, handler.writeTimeout)
	defer func() {
		if clearErr := controlled.clear(); err == nil && clearErr != nil {
			err = fmt.Errorf("clear downstream write deadline: %w", clearErr)
		}
	}()

	method := ""
	if ginContext.Request != nil {
		method = ginContext.Request.Method
	}
	normalizedHeaders, writeBody := normalizeBufferedResponse(method, status, headers, body)
	for name, values := range normalizedHeaders {
		for _, value := range values {
			ginContext.Writer.Header().Add(name, value)
		}
	}
	if err := controlled.writeHeader(status); err != nil {
		return fmt.Errorf("write downstream response headers: %w", err)
	}
	ginContext.Writer.WriteHeaderNow()
	if writeBody && len(body) > 0 {
		written, writeErr := controlled.write(body)
		if writeErr != nil {
			return fmt.Errorf("write downstream response: %w", writeErr)
		}
		if written != len(body) {
			return fmt.Errorf("write downstream response: %w", io.ErrShortWrite)
		}
	}
	if err := controlled.flush(); err != nil {
		return fmt.Errorf("flush downstream response: %w", err)
	}
	return nil
}

// completeEmptyResponse 把一次判定为空回的尝试原样交付给客户端。重试已经用尽
// 或被判定为不可重试时，客户端仍应拿到上游真实返回的那条空流，而不是网关错误。
func (handler *Handler) completeEmptyResponse(
	ginContext *gin.Context,
	recorder *requestRecorder,
	result UpstreamResult,
	decision health.Decision,
	upstreamModel string,
	attemptIndex int,
) {
	writeErr := handler.writeBufferedResponse(
		ginContext,
		result.StatusCode,
		result.Header,
		result.Body,
	)
	handler.completeResponse(recorder, result, decision, upstreamModel, attemptIndex)
	if writeErr != nil {
		handler.completeWriteTerminal(ginContext, recorder, result.StatusCode)
	}
}
