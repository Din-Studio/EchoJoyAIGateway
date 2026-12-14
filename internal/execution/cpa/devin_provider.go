package cpa

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"gpt-load/internal/channel"
	"gpt-load/internal/execution"
	"gpt-load/internal/protocol"
	"gpt-load/internal/subscription/providers/devin"
)

type devinProviderCredential struct{ value devin.Credential }

func (credential devinProviderCredential) redactionValues() []string {
	return credential.value.SecretValues()
}

type devinProviderBridge struct{ executor devin.Executor }

func newDevinProviderBridge() *devinProviderBridge {
	return &devinProviderBridge{executor: devin.NewExecutor()}
}

func (*devinProviderBridge) ProviderKind() channel.ProviderKind { return channel.ProviderDevin }

// 私有 Connect-RPC 没有公开协议标识，日志保留未知值，不冒充某个标准协议。
func (*devinProviderBridge) UpstreamProtocol() protocol.Protocol { return "" }

func (*devinProviderBridge) ValidateRouteCapability(route channel.RouteDescriptor) error {
	valid := route.RouteMode == execution.RouteConverted && ((route.ClientProtocol == protocol.OpenAIResponses && route.Operation == execution.OperationResponsesCreate) ||
		((route.ClientProtocol == protocol.OpenAICompletions || route.ClientProtocol == protocol.Anthropic || route.ClientProtocol == protocol.Gemini) && route.Operation == execution.OperationChatCompletion))
	if !valid {
		return fmt.Errorf("route is not implemented by Devin")
	}
	return nil
}

func (*devinProviderBridge) ObserveStreamBody(ctx context.Context, body io.ReadCloser, _ http.Header) io.ReadCloser {
	return devin.ObserveStreamBody(body, execution.NewFirstResponseFrameObserver(ctx))
}

func (*devinProviderBridge) ParseCredential(raw []byte) (providerCredential, error) {
	credential, err := devin.ParseCredentialJSON(raw)
	if err != nil {
		return nil, err
	}
	return devinProviderCredential{value: credential}, nil
}

func (bridge *devinProviderBridge) Execute(
	ctx context.Context,
	credentialID string,
	credential providerCredential,
	request providerRequest,
) (providerResponse, error) {
	value, ok := credential.(devinProviderCredential)
	if !ok || bridge == nil || bridge.executor == nil {
		return providerResponse{}, errors.New("Devin provider bridge credential mismatch")
	}
	response, err := bridge.executor.Execute(ctx, credentialID, value.value, devinRequest(request))
	return providerResponse{
		Payload: append([]byte(nil), response.Payload...), Headers: response.Headers.Clone(),
		AppliedReasoningEffort:       response.AppliedReasoningEffort,
		AppliedReasoningMode:         response.AppliedReasoningMode,
		AppliedReasoningBudgetTokens: response.AppliedReasoningBudgetTokens,
	}, err
}

func (bridge *devinProviderBridge) ExecuteStream(
	ctx context.Context,
	credentialID string,
	credential providerCredential,
	request providerRequest,
) (*providerStreamResponse, error) {
	value, ok := credential.(devinProviderCredential)
	if !ok || bridge == nil || bridge.executor == nil {
		return nil, errors.New("Devin provider bridge credential mismatch")
	}
	response, err := bridge.executor.ExecuteStream(ctx, credentialID, value.value, devinRequest(request))
	if response == nil {
		return nil, err
	}
	if err != nil {
		return &providerStreamResponse{
			Headers: response.Headers.Clone(), AppliedReasoningEffort: response.AppliedReasoningEffort,
			AppliedReasoningMode:         response.AppliedReasoningMode,
			AppliedReasoningBudgetTokens: response.AppliedReasoningBudgetTokens,
		}, err
	}
	chunks := make(chan providerStreamChunk)
	go func() {
		defer close(chunks)
		for chunk := range response.Chunks {
			converted := providerStreamChunk{Payload: append([]byte(nil), chunk.Payload...), Incomplete: chunk.Incomplete, Err: chunk.Err}
			select {
			case chunks <- converted:
			case <-ctx.Done():
				return
			}
		}
	}()
	return &providerStreamResponse{
		Headers: response.Headers.Clone(), Chunks: chunks,
		AppliedReasoningEffort:       response.AppliedReasoningEffort,
		AppliedReasoningMode:         response.AppliedReasoningMode,
		AppliedReasoningBudgetTokens: response.AppliedReasoningBudgetTokens,
	}, nil
}

func devinRequest(request providerRequest) devin.ExecuteRequest {
	return devin.ExecuteRequest{
		AttemptID: request.AttemptID, Model: request.Model,
		Payload: append([]byte(nil), request.Payload...), Format: request.Format,
		Headers: request.Headers.Clone(), OriginalRequest: append([]byte(nil), request.OriginalRequest...),
		ContinuityKey: request.ContinuityKey,
		BaseURL:       request.BaseURL, ProxyURL: request.ProxyURL, ProxyFromEnvironment: request.ProxyFromEnvironment, ConfiguredHeaders: append([]string(nil), request.ConfiguredHeaders...),
	}
}

func (*devinProviderBridge) ClassifyError(
	ctx context.Context,
	err error,
	_ providerCredential,
) (int, *execution.ErrorEvidence) {
	return classifyStandardProviderError(ctx, err, "Devin")
}

var _ providerBridge = (*devinProviderBridge)(nil)
