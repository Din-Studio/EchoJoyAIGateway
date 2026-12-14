package modules

import (
	"gpt-load/internal/channel/spec"
	"gpt-load/internal/execution"
	"gpt-load/internal/protocol"
)

func Vercel() spec.Module {
	return spec.Module{
		Definition: spec.Definition{
			ID:          spec.Vercel,
			Name:        "Vercel AI Gateway",
			Mark:        "VC",
			Icon:        "vercel",
			SearchTerms: []string{"ai gateway"},
			Description: "Managed API preset",
			Connection: spec.Connection{
				Type:            spec.ConnectionAPIKey,
				CredentialInput: "entries",
			},
			Params: []spec.Field{{
				Key: "base_url", Label: "Base URL", InputKind: spec.InputURL,
				Normalizer: spec.NormalizeBaseURL,
			}},
			Credentials: []spec.Field{{
				Key: "api_key", Label: "API Key", InputKind: spec.InputSecret,
				Required: true, Sensitive: true, Normalizer: spec.NormalizeNonEmpty,
			}},
			Provider: spec.ProviderBinding{
				ProviderKind:      spec.ProviderMultiProtocolGateway,
				CatalogProviderID: "vercel",
				EndpointPolicy:    spec.EndpointFixedWithOverride,
				// The gateway runtime appends /v1/... itself, so this must stay the root.
				FixedBaseURL: "https://ai-gateway.vercel.sh",
			},
			// Vercel exposes its routing plan, backing provider and billing in every response.
			ResponseScrub: spec.ResponseScrub{
				AnyKeys:        []string{"provider_metadata", "providerMetadata", "generationId"},
				UsageKeys:      []string{"cost", "market_cost", "gateway_cost", "is_byok", "cost_details"},
				HeaderPrefixes: []string{"X-Vercel-", "X-Matched-Path", "X-Generation-Id"},
			},
			UpstreamRequestID: spec.UpstreamRequestID{
				PrimaryHeaders: []string{"X-Generation-Id"},
				BodyPaths: []string{
					"provider_metadata.gateway.generationId",
					"providerMetadata.gateway.generationId",
					"generationId",
				},
				FallbackHeaders: []string{"X-Vercel-Id"},
			},
			// WS frames carry only standard Responses events (no billing keys), and the
			// upstream handshake headers never reach the client, so ResponseScrub is not
			// needed on this path. Vercel accepts only OpenAI models over WS and keeps
			// store:true responses per connection.
			ResponsesWebsocket: execution.WebsocketCapabilities{Native: true, Continuation: true, Prewarm: true, StoredResponses: false, Multiplex: true},
			Routes: []spec.Route{
				spec.NewRoute(protocol.OpenAICompletions, execution.OperationChatCompletion, execution.RouteNative),
				spec.NewRoute(protocol.OpenAICompletions, execution.OperationListModels, execution.RouteNative),
				spec.NewRoute(protocol.OpenAICompletions, execution.OperationProbe, execution.RouteNative),
				spec.NewResponsesCreateRoute(execution.RouteNative, spec.ResponsesStoreHandlingStateless),
				spec.NewRoute(protocol.OpenAIResponses, execution.OperationProbe, execution.RouteNative),
				spec.NewRoute(protocol.OpenAIEmbeddings, execution.OperationEmbeddingsCreate, execution.RouteNative),
				spec.NewRoute(protocol.OpenAIEmbeddings, execution.OperationProbe, execution.RouteNative),
				spec.NewRoute(protocol.Anthropic, execution.OperationChatCompletion, execution.RouteNative),
				spec.NewRoute(protocol.Anthropic, execution.OperationCountTokens, execution.RouteNative),
				spec.NewRoute(protocol.Anthropic, execution.OperationProbe, execution.RouteNative),
			},
		},
	}
}
