// Package container assembles the 2.0 dependency graph with dig.
package container

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/dig"
	"gorm.io/gorm"

	"gpt-load/internal/app"
	"gpt-load/internal/catalog"
	"gpt-load/internal/channel"
	"gpt-load/internal/cluster"
	"gpt-load/internal/control"
	"gpt-load/internal/dialect"
	"gpt-load/internal/execution"
	bifrostexecutor "gpt-load/internal/execution/bifrost"
	cpaexecutor "gpt-load/internal/execution/cpa"
	"gpt-load/internal/gateway"
	"gpt-load/internal/health"
	"gpt-load/internal/httplifecycle"
	"gpt-load/internal/integration/echojoyauth"
	"gpt-load/internal/integration/ly"
	"gpt-load/internal/outboundproxy"
	"gpt-load/internal/platform/config"
	"gpt-load/internal/platform/encryption"
	"gpt-load/internal/platform/httpclient"
	"gpt-load/internal/platform/httproute"
	"gpt-load/internal/platform/memlimit"
	"gpt-load/internal/platform/redact"
	"gpt-load/internal/pricing"
	"gpt-load/internal/provideradapter"
	"gpt-load/internal/releasecheck"
	"gpt-load/internal/requestaudit"
	"gpt-load/internal/requestlog"
	"gpt-load/internal/state"
	stateloader "gpt-load/internal/state/loader"
	"gpt-load/internal/storage"
	"gpt-load/internal/subscription"
	subscriptionproviders "gpt-load/internal/subscription/providers"
	subscriptionruntime "gpt-load/internal/subscription/runtime"
	"gpt-load/internal/telemetry"
	"gpt-load/internal/webui"

	"github.com/sirupsen/logrus"
)

// BuildContainer creates the 2.0 runtime foundation dependency graph.
func BuildContainer() (*dig.Container, error) {
	dependencyContainer := dig.New()

	providers := []any{
		config.Load,
		memlimit.Detect,
		func(cfg *config.Config) (encryption.Service, error) {
			return encryption.NewService(cfg.EncryptionKey)
		},
		func(cfg *config.Config) (*gorm.DB, error) {
			db, err := storage.OpenConfigured(cfg)
			if err == nil {
				logrus.WithField("event", "startup.database_open").Info("database opened")
			}
			return db, err
		},
		cluster.NewClient,
		cluster.NewConfigEventBus,
		control.NewClusterConfigSync,
		app.NewReadinessProbe,
		httplifecycle.NewCoordinator,
		app.NewEngineWithLifecycle,
		webui.NewServer,
		state.NewStaggeredCredentialRegistry,
		cluster.NewCredentialHealth,
		cluster.NewRefreshLease,
		cluster.NewRPMStats,
		cluster.NewConcurrency,
		cluster.NewJobLease,
		cluster.NewCatalogStore,
		cluster.NewAuthFailures,
		func(shared *cluster.CredentialHealth) state.SharedCredentialHealthStore { return shared },
		func(lease *cluster.RefreshLease) subscription.RefreshLease { return lease },
		func(client *cluster.Client, db *gorm.DB) *cluster.AccessQuota {
			return cluster.NewAccessQuota(client, requestlog.AccessQuotaStateReader{DB: db})
		},
		newGatewaySharedState,
		channel.CompileRegistry,
		control.NewPriceRuntime,
		control.NewCatalogBootstrap,
		func(bootstrap *control.CatalogBootstrap) *catalog.Runtime { return bootstrap.Runtime },
		health.NewStatsStore,
		health.NewMutationCoordinator,
		func(client *cluster.Client) gateway.AccessKeyRPMLimiter { return cluster.NewAccessKeyRPM(client) },
		func(manager *state.Manager) requestlog.RetentionPolicyProvider {
			return retentionSnapshotProvider{manager: manager}
		},
		func(runtime *control.PriceRuntime) gateway.PriceTableProvider {
			return priceRuntimeProvider{runtime: runtime}
		},
		func(
			db *gorm.DB,
			redactor *redact.Redactor,
			retention requestlog.RetentionPolicyProvider,
			sharedQuota *cluster.AccessQuota,
			subscriptionCredentials *subscription.CredentialManager,
		) *requestlog.Service {
			service := requestlog.NewService(db, redactor, retention)
			service.SetAccessQuotaCheckpointSource(sharedQuota)
			service.SetPassiveQuotaFlusher(subscriptionCredentials)
			return service
		},
		func(service *requestlog.Service) telemetry.RequestLogSink {
			return service
		},
		func(service *requestlog.Service) gateway.AccessKeyUsageReader {
			return service
		},
		func(service *requestlog.Service) control.RequestLogReader {
			return service
		},
		func(service *requestlog.Service) control.UsageStatReader {
			return service
		},
		func(service *requestlog.Service) control.HomeStatisticsReader {
			return service
		},
		func(service *requestlog.Service) control.RequestLogStatsReader {
			return service
		},
		func(service *requestlog.Service) control.RequestLogCleaner {
			return service
		},
		func(service *requestlog.Service) app.RequestLogRuntime {
			return service
		},
		func(credentialHealth *cluster.CredentialHealth) app.CredentialHealthHydrator { return credentialHealth },
		control.NewRuntime,
		func(runtime *control.Runtime) app.ControlRuntime { return runtime },
		httpclient.NewHTTPClientManager,
		newSystemOutboundProxyProvider,
		releasecheck.NewClient,
		releasecheck.NewChecker,
		func(
			manager *httpclient.HTTPClientManager,
			proxyProvider httpclient.OutboundProxyProvider,
		) *catalog.Client {
			return catalog.NewClient(manager, proxyProvider)
		},
		redact.New,
		func(manager *httpclient.HTTPClientManager) *http.Client {
			return manager.GetClient(&httpclient.Config{
				ConnectTimeout:        15 * time.Second,
				IdleConnTimeout:       90 * time.Second,
				MaxIdleConns:          100,
				MaxIdleConnsPerHost:   20,
				ResponseHeaderTimeout: 120 * time.Second,
				DisableCompression:    true,
				WriteBufferSize:       32 * 1024,
				ReadBufferSize:        32 * 1024,
				ForceAttemptHTTP2:     true,
				TLSHandshakeTimeout:   15 * time.Second,
				ExpectContinueTimeout: time.Second,
			})
		},
		dialect.NewOpenAI,
		dialect.NewOpenAIResponses,
		dialect.NewOpenAIImages,
		dialect.NewOpenAIEmbeddings,
		dialect.NewRerank,
		dialect.NewDecisions,
		dialect.NewAnthropic,
		dialect.NewGemini,
		dialect.NewGeminiEmbeddings,
		func(
			openAI *dialect.OpenAI,
			openAIResponses *dialect.OpenAIResponses,
			openAIImages *dialect.OpenAIImages,
			openAIEmbeddings *dialect.OpenAIEmbeddings,
			rerank *dialect.Rerank,
			decisions *dialect.Decisions,
			anthropic *dialect.Anthropic,
			gemini *dialect.Gemini,
			geminiEmbeddings *dialect.GeminiEmbeddings,
		) dialect.Set {
			return dialect.NewSet(
				openAI, openAIResponses, openAIImages, openAIEmbeddings, rerank, decisions, anthropic, gemini, geminiEmbeddings,
			)
		},
		func(registry *channel.Registry, cfg *config.Config) (*bifrostexecutor.RuntimeManager, error) {
			return bifrostexecutor.NewManagedRuntime(registry, cfg.UpstreamUserAgentFallback)
		},
		func(adapters *provideradapter.Registry, credentials *state.CredentialRegistry) *state.Manager {
			manager := state.NewManager()
			manager.SetSchedulingState(credentials.SchedulingState())
			manager.SetSnapshotReconciler(runtimeSnapshotReconciler{adapters: adapters})
			return manager
		},
		newSubscriptionRuntime,
		subscription.NewCredentialManager,
		cpaexecutor.NewAdapter,
		newProviderAdapterRegistry,
		func(registry *provideradapter.Registry) execution.Executor { return registry },
		func(runtime *bifrostexecutor.RuntimeManager) app.ExecutionRuntime { return runtime },
		func(executor execution.Executor, stats *cluster.RPMStats) *gateway.ExecutionForwarder {
			forwarder := gateway.NewExecutionForwarder(executor)
			forwarder.SetCredentialRPM(stats)
			return forwarder
		},
		func(forwarder *gateway.ExecutionForwarder) gateway.AttemptForwarder { return forwarder },
		func(cfg *config.Config, db *gorm.DB) (*ly.Service, error) {
			sqlDB, err := db.DB()
			if err != nil {
				return nil, fmt.Errorf("open Lingying billing outbox: %w", err)
			}
			return ly.New(cfg.LingyingBilling, sqlDB), nil
		},
		func(service *ly.Service) gateway.ExternalBilling { return service },
		func(service *ly.Service) app.UsageReportRuntime { return service },
		func(cfg *config.Config) gateway.AccessTokenVerifier {
			if cfg.AccessToken.JWKSURL == "" && cfg.AccessToken.Issuer == "" {
				return nil
			}
			return echojoyauth.New(cfg.AccessToken)
		},
		gateway.NewHandlerWithLifecycle,
		control.NewService,
		control.NewCatalogSyncCoordinator,
		func(service *control.Service) app.StartupBootstrap { return service },
		func(service *control.Service) app.StartupRecovery { return service },
		func(
			cfg *config.Config,
			service *control.Service,
			checker *releasecheck.Checker,
			sharedAuthFailures *cluster.AuthFailures,
		) *control.Server {
			return control.NewServerWithReleaseUpdateChecker(cfg, service, checker, sharedAuthFailures)
		},
		newHTTPRegistry,
		func(
			db *gorm.DB,
			manager *state.Manager,
			registry *state.CredentialRegistry,
			channelRegistry *channel.Registry,
			subscriptions *subscriptionruntime.Runtime,
			encryptionService encryption.Service,
		) app.RuntimeStateLoader {
			return stateloader.NewWithCredentialValidation(
				db,
				manager,
				registry,
				channelRegistry,
				subscriptions,
				encryptionService,
			)
		},
		app.NewApp,
	}

	for _, provider := range providers {
		if err := dependencyContainer.Provide(provider); err != nil {
			return nil, err
		}
	}
	if err := dependencyContainer.Invoke(func(
		credentials *subscription.CredentialManager,
		service *control.Service,
		gatewayHandler *gateway.Handler,
	) {
		credentials.SetConfigCommitter(service)
		gatewayHandler.SetQuotaCooldownCalibrator(quotaCooldownCalibratorAdapter{service: service})
	}); err != nil {
		return nil, fmt.Errorf("install subscription config committer: %w", err)
	}
	if err := dependencyContainer.Invoke(func(
		engine *gin.Engine,
		registry *httproute.Registry,
		gatewayHandler *gateway.Handler,
		memory memlimit.Memory,
	) error {
		gatewayHandler.ConfigureRequestBodyLimit(memory)
		engine.Use(gatewayHandler.DownstreamHeadersMiddleware())
		return registry.Bind(engine)
	}); err != nil {
		return nil, fmt.Errorf("register HTTP routes: %w", err)
	}
	return dependencyContainer, nil
}

func newSystemOutboundProxyProvider(manager *state.Manager) httpclient.OutboundProxyProvider {
	fallback, err := outboundproxy.Resolve(nil, nil, nil, outboundproxy.Environment())
	if err != nil {
		fallback = outboundproxy.Effective{
			Config: outboundproxy.Config{Mode: outboundproxy.ModeDirect},
			Source: outboundproxy.SourceDefault,
		}
	}
	return func() outboundproxy.Effective {
		if manager != nil {
			if snapshot := manager.Current(); snapshot != nil {
				return snapshot.GlobalProxy
			}
		}
		return fallback
	}
}

// newGatewaySharedState assembles the Redis-backed request state the gateway
// shares with every other instance.
func newGatewaySharedState(
	cfg *config.Config,
	client *cluster.Client,
	quota *cluster.AccessQuota,
	credentialHealth *cluster.CredentialHealth,
	concurrency *cluster.Concurrency,
) gateway.SharedState {
	return gateway.SharedState{
		AccessQuota:       quota,
		Health:            credentialHealth,
		ResponseBindings:  cluster.NewResponseBindings(client, cfg.Cluster.ResponseBindingTTL),
		Affinity:          cluster.NewAffinity(client),
		Concurrency:       concurrency,
		GuardrailEvidence: cluster.NewGuardrailVerdicts(client, requestaudit.EvidenceTTL),
		InvalidLineage:    cluster.NewInvalidLineage(client),
	}
}

type runtimeSnapshotReconciler struct {
	adapters *provideradapter.Registry
}

type quotaCooldownCalibratorAdapter struct {
	service *control.Service
}

func (adapter quotaCooldownCalibratorAdapter) CalibrateQuotaCooldown(
	ctx context.Context,
	input gateway.QuotaCooldownCalibrationInput,
) {
	adapter.service.CalibrateQuotaCooldown(ctx, control.QuotaCooldownCalibrationInput{
		GroupID:      input.GroupID,
		Credential:   input.Credential,
		AttemptNow:   input.AttemptNow,
		ErrorType:    input.ErrorType,
		FallbackWait: input.FallbackWait,
	})
}

func newSubscriptionRuntime(registry *channel.Registry) (*subscriptionruntime.Runtime, error) {
	return subscriptionruntime.NewRuntime(registry, subscriptionproviders.Implementations()...)
}

func newProviderAdapterRegistry(
	channels *channel.Registry,
	bifrost *bifrostexecutor.RuntimeManager,
	cpa *cpaexecutor.Adapter,
) (*provideradapter.Registry, error) {
	bindings := []provideradapter.Binding{
		{ProviderKind: channel.ProviderOpenAI, Adapter: bifrost},
		{ProviderKind: channel.ProviderAnthropic, Adapter: bifrost},
		{ProviderKind: channel.ProviderGemini, Adapter: bifrost},
		{ProviderKind: channel.ProviderMultiProtocolGateway, Adapter: bifrost},
		{ProviderKind: channel.ProviderOpenAICompatible, Adapter: bifrost},
		{ProviderKind: channel.ProviderCline, Adapter: bifrost},
		{ProviderKind: channel.ProviderAzureOpenAI, Adapter: bifrost},
		{ProviderKind: channel.ProviderAWSBedrock, Adapter: bifrost},
		{ProviderKind: channel.ProviderGoogleVertex, Adapter: bifrost},
		{ProviderKind: channel.ProviderDeepSeek, Adapter: bifrost},
		{ProviderKind: channel.ProviderOpenRouter, Adapter: bifrost},
		{ProviderKind: channel.ProviderJev, Adapter: bifrost},
		{ProviderKind: channel.ProviderGroq, Adapter: bifrost},
		{ProviderKind: channel.ProviderXAI, Adapter: bifrost},
		{ProviderKind: channel.ProviderAlibaba, Adapter: bifrost},
		{ProviderKind: channel.ProviderCodex, Adapter: cpa},
		{ProviderKind: channel.ProviderClaude, Adapter: cpa},
		{ProviderKind: channel.ProviderAntigravity, Adapter: cpa},
		{ProviderKind: channel.ProviderGrok, Adapter: cpa},
		{ProviderKind: channel.ProviderMuse, Adapter: cpa},
		{ProviderKind: channel.ProviderDevin, Adapter: cpa},
	}
	return provideradapter.NewRegistry(channels, bindings)
}

func (reconciler runtimeSnapshotReconciler) ReconcileConfigSnapshot(snapshot *state.ConfigSnapshot) error {
	if reconciler.adapters == nil {
		return fmt.Errorf("reconcile provider runtimes: adapter registry is unavailable")
	}
	targets := make([]provideradapter.RuntimeTarget, 0)
	if snapshot != nil {
		targets = make([]provideradapter.RuntimeTarget, 0, len(snapshot.Groups))
		for _, group := range snapshot.Groups {
			targets = append(targets, provideradapter.RuntimeTarget{
				Target: group.ResolvedTarget,
				Proxy:  group.Proxy,
			})
		}
	}
	// Quota state lives in Redis; state.Compile has already validated the
	// rule definitions.
	return reconciler.adapters.ReconcileTargets(targets)
}

func newHTTPRegistry(
	gatewayHandler *gateway.Handler,
	controlServer *control.Server,
	webUIServer *webui.Server,
	probe app.ReadinessProbe,
) (*httproute.Registry, error) {
	return httproute.NewRegistry(
		app.HTTPModule(probe),
		controlServer.HTTPModule(),
		gatewayHandler.HTTPModule(),
		webUIServer.HTTPModule(),
	)
}

type priceRuntimeProvider struct {
	runtime *control.PriceRuntime
}

func (provider priceRuntimeProvider) Load() *pricing.Table {
	return provider.runtime.Load()
}
