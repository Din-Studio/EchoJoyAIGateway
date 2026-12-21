package kimicode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gpt-load/internal/channel/spec"
	"gpt-load/internal/platform/version"
	providerobservation "gpt-load/internal/subscription/providers/observation"
	subscriptionruntime "gpt-load/internal/subscription/runtime"
)

const (
	defaultBaseURL       = "https://api.kimi.com/coding/v1"
	maxUsagesBodyBytes   = 64 << 10
	fiveHourSeconds      = int64(5 * 60 * 60)
	usagesEndpointSuffix = "/usages"
	maxSafeResetAtMS     = int64(9_007_199_254_740_991)
)

func fetchUsages(
	ctx context.Context,
	current subscriptionruntime.Credential,
	target subscriptionruntime.Target,
) ([]byte, error) {
	apiKey, err := extractAPIKey(current.Canonical())
	if err != nil {
		return nil, err
	}
	baseURL, err := resolveBaseURL(target.Config)
	if err != nil {
		return nil, err
	}
	client, err := subscriptionruntime.HTTPClient(ctx)
	if err != nil {
		return nil, err
	}
	if client == nil {
		client = &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	defer client.CloseIdleConnections()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+usagesEndpointSuffix, nil)
	if err != nil {
		return nil, fmt.Errorf("build Kimi Code usages request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+apiKey)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "GPT-Load/"+version.Version)

	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("query Kimi Code usages: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4<<10))
		return nil, &subscriptionruntime.UpstreamHTTPError{StatusCode: response.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxUsagesBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read Kimi Code usages response: %w", err)
	}
	if len(body) > maxUsagesBodyBytes {
		return nil, subscriptionruntime.ErrObservationPayloadInvalid
	}
	return body, nil
}

func extractAPIKey(canonical []byte) (string, error) {
	var payload struct {
		APIKey string `json:"api_key"`
	}
	if err := json.Unmarshal(canonical, &payload); err != nil {
		return "", errors.New("decode Kimi Code credential")
	}
	apiKey := strings.TrimSpace(payload.APIKey)
	if apiKey == "" {
		return "", errors.New("Kimi Code api_key is empty")
	}
	return apiKey, nil
}

func resolveBaseURL(targetConfig json.RawMessage) (string, error) {
	if len(bytes.TrimSpace(targetConfig)) == 0 {
		return defaultBaseURL, nil
	}
	var config struct {
		BaseURL string `json:"base_url"`
	}
	if err := json.Unmarshal(targetConfig, &config); err != nil {
		return "", fmt.Errorf("decode Kimi Code target: %w", err)
	}
	trimmed := strings.TrimSpace(config.BaseURL)
	if trimmed == "" {
		return defaultBaseURL, nil
	}
	return spec.NormalizeBaseURL(trimmed)
}

type usagesResponse struct {
	Limits []limitEntry          `json:"limits"`
	Usages map[string]usageEntry `json:"usages"`
	Usage  *limitDetail          `json:"usage"`
}

type limitEntry struct {
	Window struct {
		Duration int64  `json:"duration"`
		TimeUnit string `json:"timeUnit"`
	} `json:"window"`
	Detail limitDetail `json:"detail"`
}

type limitDetail struct {
	Limit     json.RawMessage `json:"limit"`
	Used      json.RawMessage `json:"used"`
	Remaining json.RawMessage `json:"remaining"`
	ResetTime string          `json:"resetTime"`
}

type usageEntry struct {
	UsedRatio *float64 `json:"used_ratio"`
	ResetTime string   `json:"reset_time"`
}

func normalizeUsages(raw []byte) ([]byte, error) {
	var payload usagesResponse
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("decode Kimi Code usages payload: %w", err)
	}

	windows := make([]providerobservation.QuotaWindow, 0, 3)

	fiveHour, hasFiveHour, err := buildFiveHourWindow(payload)
	if err != nil {
		return nil, err
	}
	if hasFiveHour {
		windows = append(windows, fiveHour)
	}

	for _, monthly := range []struct {
		key      string
		id       string
		label    string
		labelKey string
	}{
		{
			key:      "limit_month_total",
			id:       "month_total",
			label:    "Monthly total",
			labelKey: providerobservation.QuotaLabelMonthlyTotal,
		},
		{
			key:      "limit_month_code",
			id:       "month_code",
			label:    "Monthly code",
			labelKey: providerobservation.QuotaLabelMonthlyCode,
		},
	} {
		entry, ok := payload.Usages[monthly.key]
		if !ok {
			continue
		}
		window, ok, err := buildRatioWindow(monthly.id, monthly.label, monthly.labelKey, 0, false, entry.UsedRatio, entry.ResetTime)
		if err != nil {
			return nil, err
		}
		if ok {
			windows = append(windows, window)
		}
	}

	if len(windows) == 0 && payload.Usage != nil {
		ratio, hasRatio, err := detailUsedRatio(*payload.Usage)
		if err != nil {
			return nil, err
		}
		var ratioPtr *float64
		if hasRatio {
			ratioPtr = &ratio
		}
		window, ok, err := buildRatioWindow("usage", "Usage", "", 0, true, ratioPtr, payload.Usage.ResetTime)
		if err != nil {
			return nil, err
		}
		if ok {
			windows = append(windows, window)
		}
	}

	if len(windows) == 0 {
		return nil, errors.New("Kimi Code usages payload contains no quota windows")
	}

	hasPrimary := false
	for index := range windows {
		if windows[index].IsPrimary {
			hasPrimary = true
			break
		}
	}
	if !hasPrimary {
		windows[0].IsPrimary = true
	}

	snapshot := providerobservation.Snapshot{
		QuotaWindows: windows,
	}
	return json.Marshal(snapshot)
}

func buildFiveHourWindow(payload usagesResponse) (providerobservation.QuotaWindow, bool, error) {
	usageEntry, hasUsage := payload.Usages["limit_5h"]
	var matchedDetail *limitDetail
	for index := range payload.Limits {
		entry := payload.Limits[index]
		if windowDurationSeconds(entry.Window.Duration, entry.Window.TimeUnit) == fiveHourSeconds {
			detail := entry.Detail
			matchedDetail = &detail
			break
		}
	}
	if !hasUsage && matchedDetail == nil {
		return providerobservation.QuotaWindow{}, false, nil
	}

	var ratioPtr *float64
	if hasUsage && usageEntry.UsedRatio != nil {
		value := *usageEntry.UsedRatio
		ratioPtr = &value
	} else if matchedDetail != nil {
		ratio, hasRatio, err := detailUsedRatio(*matchedDetail)
		if err != nil {
			return providerobservation.QuotaWindow{}, false, err
		}
		if hasRatio {
			ratioPtr = &ratio
		}
	}

	var resetAtMS *int64
	for _, rawTime := range []string{
		usageEntry.ResetTime,
		detailResetTime(matchedDetail),
	} {
		parsed, err := parseResetTimeMS(rawTime)
		if err != nil {
			return providerobservation.QuotaWindow{}, false, err
		}
		if parsed != nil && (resetAtMS == nil || *parsed > *resetAtMS) {
			resetAtMS = parsed
		}
	}

	window, ok, err := buildRatioWindowWithResetMS(
		"five_hour",
		providerobservation.PeriodLabel(fiveHourSeconds),
		providerobservation.QuotaLabelSession,
		fiveHourSeconds,
		true,
		ratioPtr,
		resetAtMS,
	)
	if err != nil {
		return providerobservation.QuotaWindow{}, false, err
	}
	return window, ok, nil
}

func detailResetTime(detail *limitDetail) string {
	if detail == nil {
		return ""
	}
	return detail.ResetTime
}

func windowDurationSeconds(duration int64, unit string) int64 {
	if duration <= 0 {
		return 0
	}
	switch strings.ToUpper(strings.TrimSpace(unit)) {
	case "TIME_UNIT_SECOND", "SECOND", "SECONDS":
		return duration
	case "TIME_UNIT_MINUTE", "MINUTE", "MINUTES":
		return duration * 60
	case "TIME_UNIT_HOUR", "HOUR", "HOURS":
		return duration * 60 * 60
	case "TIME_UNIT_DAY", "DAY", "DAYS":
		return duration * 24 * 60 * 60
	default:
		return 0
	}
}

func detailUsedRatio(detail limitDetail) (float64, bool, error) {
	limit, hasLimit, err := parseFlexibleNumber(detail.Limit)
	if err != nil {
		return 0, false, fmt.Errorf("invalid limit: %w", err)
	}
	used, hasUsed, err := parseFlexibleNumber(detail.Used)
	if err != nil {
		return 0, false, fmt.Errorf("invalid used: %w", err)
	}
	remaining, hasRemaining, err := parseFlexibleNumber(detail.Remaining)
	if err != nil {
		return 0, false, fmt.Errorf("invalid remaining: %w", err)
	}
	if !hasLimit {
		return 0, false, nil
	}
	if limit <= 0 {
		return 0, false, errors.New("limit must be positive")
	}
	if hasUsed {
		if used < 0 {
			return 0, false, errors.New("used must be non-negative")
		}
		return used / limit, true, nil
	}
	if hasRemaining {
		if remaining < 0 {
			return 0, false, errors.New("remaining must be non-negative")
		}
		return math.Max(0, limit-remaining) / limit, true, nil
	}
	return 0, false, nil
}

func parseFlexibleNumber(raw json.RawMessage) (float64, bool, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0, false, nil
	}
	var numeric float64
	if err := json.Unmarshal(trimmed, &numeric); err == nil {
		if math.IsNaN(numeric) || math.IsInf(numeric, 0) {
			return 0, false, errors.New("non-finite number")
		}
		return numeric, true, nil
	}
	var text string
	if err := json.Unmarshal(trimmed, &text); err != nil {
		return 0, false, err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, false, nil
	}
	parsed, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return 0, false, errors.New("invalid numeric string")
	}
	return parsed, true, nil
}

func buildRatioWindow(
	id, label, labelKey string,
	windowSeconds int64,
	primary bool,
	usedRatio *float64,
	resetTime string,
) (providerobservation.QuotaWindow, bool, error) {
	resetAtMS, err := parseResetTimeMS(resetTime)
	if err != nil {
		return providerobservation.QuotaWindow{}, false, err
	}
	return buildRatioWindowWithResetMS(id, label, labelKey, windowSeconds, primary, usedRatio, resetAtMS)
}

func buildRatioWindowWithResetMS(
	id, label, labelKey string,
	windowSeconds int64,
	primary bool,
	usedRatio *float64,
	resetAtMS *int64,
) (providerobservation.QuotaWindow, bool, error) {
	if usedRatio == nil && resetAtMS == nil {
		return providerobservation.QuotaWindow{}, false, nil
	}
	window := providerobservation.QuotaWindow{
		ID:        id,
		Label:     label,
		LabelKey:  labelKey,
		Scope:     "account",
		Unit:      "percent",
		State:     "unknown",
		IsPrimary: primary,
		ResetAtMS: resetAtMS,
	}
	if windowSeconds > 0 {
		seconds := windowSeconds
		window.WindowSeconds = &seconds
	}
	if usedRatio != nil {
		ratio := *usedRatio
		if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio < 0 {
			return providerobservation.QuotaWindow{}, false, fmt.Errorf("Kimi Code %s ratio is invalid", id)
		}
		clamped := math.Min(1, ratio)
		percent := clamped * 100
		limit := 100.0
		remaining := math.Max(0, 100-percent)
		window.Used = &percent
		window.Limit = &limit
		window.Remaining = &remaining
		window.Utilization = &clamped
		if ratio >= 1 {
			window.State = "exhausted"
		} else {
			window.State = "available"
		}
	}
	return window, true, nil
}

// parseResetTimeMS parses RFC3339/RFC3339Nano timestamps and rounds sub-second
// precision up to the next whole second so cooldown never expires slightly
// before the upstream quota window actually rolls over.
func parseResetTimeMS(raw string) (*int64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, trimmed)
	if err != nil {
		return nil, fmt.Errorf("Kimi Code reset time is invalid: %w", err)
	}
	if parsed.Nanosecond() > 0 {
		parsed = parsed.Truncate(time.Second).Add(time.Second)
	}
	ms := parsed.UTC().UnixMilli()
	if ms <= 0 {
		return nil, nil
	}
	if ms > maxSafeResetAtMS {
		return nil, fmt.Errorf("Kimi Code reset time exceeds safe millisecond range")
	}
	return &ms, nil
}
