// Package kimicode implements Kimi Code quota observation against GET /coding/v1/usages.
package kimicode

import (
	"context"
	"time"

	"gpt-load/internal/channel/modules"
	"gpt-load/internal/channel/spec"
	subscriptionruntime "gpt-load/internal/subscription/runtime"
)

func Implementations() subscriptionruntime.Implementations {
	return subscriptionruntime.Implementations{
		QuotaObservations: []subscriptionruntime.QuotaObservation{quotaObservation{}},
	}
}

type quotaObservation struct{}

func (quotaObservation) ID() spec.UtilityID {
	return modules.KimiCodeQuotaObservation
}

func (quotaObservation) Observe(
	ctx context.Context,
	current subscriptionruntime.Credential,
	target subscriptionruntime.Target,
) (subscriptionruntime.Observation, error) {
	body, err := fetchUsages(ctx, current, target)
	if err != nil {
		return subscriptionruntime.Observation{}, err
	}
	observedAt := time.Now().UTC()
	payload, err := normalizeUsages(body)
	if err != nil {
		return subscriptionruntime.Observation{}, subscriptionruntime.ErrObservationPayloadInvalid
	}
	return subscriptionruntime.Observation{
		Payload:             payload,
		QuotaObserved:       true,
		QuotaObservedAt:     observedAt,
		ObservedQuotaScopes: []string{"account"},
	}, nil
}
