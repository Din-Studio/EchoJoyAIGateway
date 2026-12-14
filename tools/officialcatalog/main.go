package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gpt-load/internal/catalog"
	"gpt-load/internal/channel"
	"gpt-load/internal/pricing"
)

const (
	defaultSourceURL     = "https://models.dev/api.json"
	defaultTargetPath    = "internal/catalog/official.json"
	defaultTimeout       = 30 * time.Second
	maxUpstreamBodyBytes = 64 * 1024 * 1024
)

type updateMode string

const (
	modeReplace updateMode = "replace"
	modeMerge   updateMode = "merge"
)

type providerList []string

func (p *providerList) String() string {
	return strings.Join(*p, ",")
}

func (p *providerList) Set(value string) error {
	for part := range strings.SplitSeq(value, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			*p = append(*p, trimmed)
		}
	}
	return nil
}

type cliOptions struct {
	providers       providerList
	allChannels     bool
	listProviders   bool
	mode            updateMode
	source          string
	includeAllTypes bool
	target          string
	dryRun          bool
	timeout         time.Duration
}

type providerEntry struct {
	Key string
	Raw json.RawMessage
}

type orderedModels map[string]json.RawMessage

func (m orderedModels) MarshalJSON() ([]byte, error) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		keyBytes, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		buf.Write(keyBytes)
		buf.WriteByte(':')
		raw := bytes.TrimSpace(m[k])
		if len(raw) == 0 {
			raw = []byte("null")
		}
		buf.Write(raw)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

type projectedProvider struct {
	ID     string        `json:"id"`
	Name   string        `json:"name"`
	API    *string       `json:"api,omitempty"`
	NPM    *string       `json:"npm,omitempty"`
	Models orderedModels `json:"models"`
}

type projectedModel struct {
	ID               string                 `json:"id"`
	Name             string                 `json:"name"`
	Description      string                 `json:"description,omitempty"`
	Family           string                 `json:"family,omitempty"`
	Attachment       *bool                  `json:"attachment,omitempty"`
	Reasoning        *bool                  `json:"reasoning,omitempty"`
	ToolCall         *bool                  `json:"tool_call,omitempty"`
	StructuredOutput *bool                  `json:"structured_output,omitempty"`
	Temperature      *bool                  `json:"temperature,omitempty"`
	Knowledge        string                 `json:"knowledge,omitempty"`
	ReleaseDate      string                 `json:"release_date,omitempty"`
	LastUpdated      string                 `json:"last_updated,omitempty"`
	Modalities       *projectedModalities   `json:"modalities,omitempty"`
	OpenWeights      *bool                  `json:"open_weights,omitempty"`
	Limit            *projectedLimit        `json:"limit,omitempty"`
	Status           string                 `json:"status,omitempty"`
	Cost             *projectedCost         `json:"cost,omitempty"`
	Experimental     *projectedExperimental `json:"experimental,omitempty"`
}

type projectedModalities struct {
	Input  []string `json:"input,omitempty"`
	Output []string `json:"output,omitempty"`
}

type projectedLimit struct {
	Context *int64 `json:"context,omitempty"`
	Input   *int64 `json:"input,omitempty"`
	Output  *int64 `json:"output,omitempty"`
}

type projectedCost struct {
	Input      *json.Number    `json:"input,omitempty"`
	Output     *json.Number    `json:"output,omitempty"`
	CacheRead  *json.Number    `json:"cache_read,omitempty"`
	CacheWrite *json.Number    `json:"cache_write,omitempty"`
	Tiers      []projectedTier `json:"tiers,omitempty"`
}

type projectedTier struct {
	Tier       projectedTierRule `json:"tier"`
	Input      *json.Number      `json:"input,omitempty"`
	Output     *json.Number      `json:"output,omitempty"`
	CacheRead  *json.Number      `json:"cache_read,omitempty"`
	CacheWrite *json.Number      `json:"cache_write,omitempty"`
}

type projectedTierRule struct {
	Type string `json:"type"`
	Size int64  `json:"size"`
}

type projectedExperimental struct {
	Modes map[string]projectedMode `json:"modes,omitempty"`
}

type projectedMode struct {
	Cost *projectedModeCost `json:"cost,omitempty"`
}

type projectedModeCost struct {
	Input      *json.Number `json:"input,omitempty"`
	Output     *json.Number `json:"output,omitempty"`
	CacheRead  *json.Number `json:"cache_read,omitempty"`
	CacheWrite *json.Number `json:"cache_write,omitempty"`
}

type providerUpdateSummary struct {
	ProviderID string
	Mode       updateMode
	Before     int
	After      int
	Added      int
	Updated    int
	Removed    int
	Kept       int
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	opts, err := parseFlags(args, stderr)
	if err != nil {
		return err
	}
	registry := channel.NewRegistry()

	if opts.listProviders {
		return printRegisteredProviders(registry, opts.target, stdout)
	}

	explicitIDs, allIDs := buildTargetSelection(registry, opts)
	if len(allIDs) == 0 {
		return errors.New("no providers selected")
	}

	resolvedSource, err := resolveSourceLocation(opts.source, opts.includeAllTypes)
	if err != nil {
		return err
	}
	upstreamBytes, err := loadSource(context.Background(), resolvedSource, opts.timeout)
	if err != nil {
		return err
	}
	upstreamProviders, err := decodeTopLevelMap(upstreamBytes)
	if err != nil {
		return fmt.Errorf("decode upstream catalog: %w", err)
	}

	existingEntries, err := loadTargetEntries(opts.target)
	if err != nil {
		return err
	}

	updatedBytes, summaries, warnings, err := applyUpdates(existingEntries, upstreamProviders, explicitIDs, allIDs, opts.mode)
	if err != nil {
		return err
	}
	for _, warning := range warnings {
		fmt.Fprintf(stderr, "warning: %s\n", warning)
	}

	if _, err := catalog.Parse(bytes.NewReader(updatedBytes)); err != nil {
		return fmt.Errorf("validate updated official.json via catalog.Parse: %w", err)
	}

	if !opts.dryRun {
		if err := writeFileAtomic(opts.target, updatedBytes); err != nil {
			return err
		}
	}

	printSummaries(stdout, opts, summaries)
	return nil
}

func parseFlags(args []string, stderr io.Writer) (cliOptions, error) {
	opts := cliOptions{
		mode:    modeReplace,
		source:  defaultSourceURL,
		target:  defaultTargetPath,
		timeout: defaultTimeout,
	}
	fs := flag.NewFlagSet("officialcatalog", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var modeRaw string
	fs.Var(&opts.providers, "provider", "Target Models.dev provider ID or gateway channel ID (repeatable or comma-separated)")
	fs.BoolVar(&opts.allChannels, "all-channels", false, "Sync all unique catalog providers registered in internal/channel")
	fs.BoolVar(&opts.listProviders, "list-providers", false, "List registered gateway channels and their catalog provider IDs")
	fs.StringVar(&modeRaw, "mode", string(modeReplace), "Provider update mode: replace or merge")
	fs.StringVar(&opts.source, "source", defaultSourceURL, "Upstream Models.dev catalog URL or local JSON file path")
	fs.BoolVar(&opts.includeAllTypes, "include-all-types", false, "Append type=all when fetching an HTTP(S) catalog source")
	fs.StringVar(&opts.target, "target", defaultTargetPath, "Path to official.json")
	fs.BoolVar(&opts.dryRun, "dry-run", false, "Validate and print summary without writing target file")
	fs.DurationVar(&opts.timeout, "timeout", defaultTimeout, "HTTP fetch timeout")

	if err := fs.Parse(args); err != nil {
		return cliOptions{}, err
	}
	switch updateMode(strings.TrimSpace(modeRaw)) {
	case modeReplace:
		opts.mode = modeReplace
	case modeMerge:
		opts.mode = modeMerge
	default:
		return cliOptions{}, fmt.Errorf("invalid -mode %q: must be replace or merge", modeRaw)
	}
	if opts.timeout <= 0 {
		return cliOptions{}, errors.New("-timeout must be positive")
	}
	if !opts.listProviders && len(opts.providers) == 0 && !opts.allChannels {
		return cliOptions{}, errors.New("at least one of -provider, -all-channels, or -list-providers is required")
	}
	return opts, nil
}

func resolveProviderID(registry *channel.Registry, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || registry == nil {
		return trimmed
	}
	if catalogID, ok := registry.CatalogProviderID(channel.ID(trimmed)); ok && catalogID != "" {
		return catalogID
	}
	return trimmed
}

func registeredCatalogProviders(registry *channel.Registry) []string {
	if registry == nil {
		return nil
	}
	seen := make(map[string]struct{})
	var ids []string
	for _, desc := range registry.List() {
		catalogID, ok := registry.CatalogProviderID(desc.ID)
		if !ok || catalogID == "" {
			continue
		}
		if _, exists := seen[catalogID]; exists {
			continue
		}
		seen[catalogID] = struct{}{}
		ids = append(ids, catalogID)
	}
	slices.Sort(ids)
	return ids
}

func buildTargetSelection(registry *channel.Registry, opts cliOptions) (explicit map[string]struct{}, ordered []string) {
	explicit = make(map[string]struct{})
	seen := make(map[string]struct{})

	for _, raw := range opts.providers {
		id := resolveProviderID(registry, raw)
		if id == "" {
			continue
		}
		explicit[id] = struct{}{}
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			ordered = append(ordered, id)
		}
	}

	if opts.allChannels {
		for _, id := range registeredCatalogProviders(registry) {
			if _, ok := seen[id]; !ok {
				seen[id] = struct{}{}
				ordered = append(ordered, id)
			}
		}
	}

	return explicit, ordered
}

func printRegisteredProviders(registry *channel.Registry, targetPath string, stdout io.Writer) error {
	present := make(map[string]struct{})
	entries, err := loadTargetEntries(targetPath)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		present[entry.Key] = struct{}{}
	}

	descriptors := registry.List()
	slices.SortFunc(descriptors, func(a, b channel.Descriptor) int {
		return strings.Compare(string(a.ID), string(b.ID))
	})

	for _, desc := range descriptors {
		catalogID, ok := registry.CatalogProviderID(desc.ID)
		if !ok || catalogID == "" {
			fmt.Fprintf(stdout, "%-18s -> (none)\n", desc.ID)
			continue
		}
		marker := ""
		if _, exists := present[catalogID]; exists {
			marker = " [in target]"
		}
		fmt.Fprintf(stdout, "%-18s -> %s%s\n", desc.ID, catalogID, marker)
	}
	return nil
}

func resolveSourceLocation(source string, includeAllTypes bool) (string, error) {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return "", errors.New("-source must not be empty")
	}
	if !isHTTPURL(trimmed) {
		return trimmed, nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("parse -source URL: %w", err)
	}
	if includeAllTypes {
		query := parsed.Query()
		if !query.Has("type") {
			query.Set("type", "all")
			parsed.RawQuery = query.Encode()
		}
	}
	return parsed.String(), nil
}

func isHTTPURL(value string) bool {
	lower := strings.ToLower(value)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func loadSource(ctx context.Context, source string, timeout time.Duration) ([]byte, error) {
	if !isHTTPURL(source) {
		data, err := os.ReadFile(source)
		if err != nil {
			return nil, fmt.Errorf("read local source %q: %w", source, err)
		}
		return data, nil
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, source, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %q: %w", source, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream source %q returned HTTP %d", source, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read response from %q: %w", source, err)
	}
	if len(data) > maxUpstreamBodyBytes {
		return nil, fmt.Errorf("upstream source %q exceeds %d bytes", source, maxUpstreamBodyBytes)
	}
	return data, nil
}

func loadTargetEntries(targetPath string) ([]providerEntry, error) {
	data, err := os.ReadFile(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read target %q: %w", targetPath, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	entries, err := decodeOrderedObject(data)
	if err != nil {
		return nil, fmt.Errorf("decode target %q: %w", targetPath, err)
	}
	return entries, nil
}

func decodeOrderedObject(data []byte) ([]providerEntry, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	tok, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, errors.New("expected top-level JSON object")
	}

	var entries []providerEntry
	seen := make(map[string]struct{})
	for decoder.More() {
		keyTok, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, errors.New("expected string object key")
		}
		if _, dup := seen[key]; dup {
			return nil, fmt.Errorf("duplicate provider key %q", key)
		}
		seen[key] = struct{}{}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return nil, fmt.Errorf("decode provider %q: %w", key, err)
		}
		entries = append(entries, providerEntry{Key: key, Raw: bytes.Clone(raw)})
	}
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing data after JSON object")
	}
	return entries, nil
}

func decodeTopLevelMap(data []byte) (map[string]json.RawMessage, error) {
	entries, err := decodeOrderedObject(data)
	if err != nil {
		return nil, err
	}
	result := make(map[string]json.RawMessage, len(entries))
	for _, entry := range entries {
		result[entry.Key] = entry.Raw
	}
	return result, nil
}

func applyUpdates(
	existingEntries []providerEntry,
	upstream map[string]json.RawMessage,
	explicitIDs map[string]struct{},
	orderedTargetIDs []string,
	mode updateMode,
) ([]byte, []providerUpdateSummary, []string, error) {
	indexByKey := make(map[string]int, len(existingEntries))
	entries := slices.Clone(existingEntries)
	for i, entry := range entries {
		indexByKey[entry.Key] = i
	}

	var newEntries []providerEntry
	var summaries []providerUpdateSummary
	var warnings []string

	for _, providerID := range orderedTargetIDs {
		rawUpstream, found := upstream[providerID]
		if !found {
			if _, isExplicit := explicitIDs[providerID]; isExplicit {
				return nil, nil, nil, fmt.Errorf("provider %q not found in upstream catalog", providerID)
			}
			warnings = append(warnings, fmt.Sprintf("skip provider %q: not found in upstream catalog", providerID))
			continue
		}

		projected, err := projectProvider(providerID, rawUpstream)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("project provider %q: %w", providerID, err)
		}

		var existingRaw json.RawMessage
		existingIdx, hasExisting := indexByKey[providerID]
		if hasExisting {
			existingRaw = entries[existingIdx].Raw
		}

		finalRaw, summary, err := buildUpdatedProvider(providerID, existingRaw, projected, mode)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("update provider %q: %w", providerID, err)
		}
		summaries = append(summaries, summary)

		if hasExisting {
			entries[existingIdx].Raw = finalRaw
		} else {
			newEntries = append(newEntries, providerEntry{Key: providerID, Raw: finalRaw})
		}
	}

	slices.SortFunc(newEntries, func(a, b providerEntry) int {
		return strings.Compare(a.Key, b.Key)
	})
	entries = append(entries, newEntries...)

	encoded, err := encodeTopLevelObject(entries)
	if err != nil {
		return nil, nil, nil, err
	}
	return encoded, summaries, warnings, nil
}

func buildUpdatedProvider(
	providerID string,
	existingRaw json.RawMessage,
	upstream projectedProvider,
	mode updateMode,
) (json.RawMessage, providerUpdateSummary, error) {
	summary := providerUpdateSummary{
		ProviderID: providerID,
		Mode:       mode,
		After:      len(upstream.Models),
	}

	var existingModels map[string]json.RawMessage
	var existingAPI, existingNPM *string
	var existingName string
	if len(existingRaw) > 0 {
		var err error
		existingName, existingAPI, existingNPM, existingModels, err = decodeExistingProvider(existingRaw)
		if err != nil {
			return nil, summary, err
		}
		summary.Before = len(existingModels)
	}

	if mode == modeReplace || len(existingRaw) == 0 {
		for modelID := range upstream.Models {
			if _, existed := existingModels[modelID]; existed {
				summary.Updated++
			} else {
				summary.Added++
			}
		}
		for modelID := range existingModels {
			if _, kept := upstream.Models[modelID]; !kept {
				summary.Removed++
			}
		}
		encoded, err := marshalPrettyJSON(upstream)
		if err != nil {
			return nil, summary, err
		}
		return encoded, summary, nil
	}

	mergedModels := make(orderedModels, len(existingModels)+len(upstream.Models))
	for modelID, rawModel := range existingModels {
		mergedModels[modelID] = rawModel
	}
	for modelID, rawModel := range upstream.Models {
		if _, existed := existingModels[modelID]; existed {
			summary.Updated++
		} else {
			summary.Added++
		}
		mergedModels[modelID] = rawModel
	}
	summary.Kept = len(existingModels) - summary.Updated
	summary.After = len(mergedModels)

	mergedName := upstream.Name
	if strings.TrimSpace(mergedName) == "" {
		mergedName = existingName
	}
	mergedAPI := upstream.API
	if mergedAPI == nil {
		mergedAPI = existingAPI
	}
	mergedNPM := upstream.NPM
	if mergedNPM == nil {
		mergedNPM = existingNPM
	}

	merged := projectedProvider{
		ID:     providerID,
		Name:   mergedName,
		API:    mergedAPI,
		NPM:    mergedNPM,
		Models: mergedModels,
	}
	encoded, err := marshalPrettyJSON(merged)
	if err != nil {
		return nil, summary, err
	}
	return encoded, summary, nil
}

func decodeExistingProvider(raw json.RawMessage) (name string, api, npm *string, models map[string]json.RawMessage, err error) {
	fields, err := decodeObjectMap(raw)
	if err != nil {
		return "", nil, nil, nil, err
	}
	if nameRaw, ok := fields["name"]; ok && !isJSONNull(nameRaw) {
		if err := decodeStrictJSON(nameRaw, &name); err != nil {
			return "", nil, nil, nil, fmt.Errorf("decode existing name: %w", err)
		}
	}
	if apiRaw, ok := fields["api"]; ok && !isJSONNull(apiRaw) {
		var s string
		if err := decodeStrictJSON(apiRaw, &s); err != nil {
			return "", nil, nil, nil, fmt.Errorf("decode existing api: %w", err)
		}
		api = &s
	}
	if npmRaw, ok := fields["npm"]; ok && !isJSONNull(npmRaw) {
		var s string
		if err := decodeStrictJSON(npmRaw, &s); err != nil {
			return "", nil, nil, nil, fmt.Errorf("decode existing npm: %w", err)
		}
		npm = &s
	}
	if modelsRaw, ok := fields["models"]; ok && !isJSONNull(modelsRaw) {
		models, err = decodeObjectMap(modelsRaw)
		if err != nil {
			return "", nil, nil, nil, fmt.Errorf("decode existing models: %w", err)
		}
	} else {
		models = make(map[string]json.RawMessage)
	}
	return name, api, npm, models, nil
}

func projectProvider(providerKey string, raw json.RawMessage) (projectedProvider, error) {
	fields, err := decodeObjectMap(raw)
	if err != nil {
		return projectedProvider{}, err
	}
	id := providerKey
	if rawID, ok := fields["id"]; ok && !isJSONNull(rawID) {
		var decodedID string
		if err := decodeStrictJSON(rawID, &decodedID); err != nil {
			return projectedProvider{}, fmt.Errorf("decode id: %w", err)
		}
		if decodedID != "" && decodedID != providerKey {
			return projectedProvider{}, fmt.Errorf("provider id %q does not match key %q", decodedID, providerKey)
		}
	}
	if _, err := pricing.ProviderScopeKey(id); err != nil {
		return projectedProvider{}, err
	}

	var name string
	if rawName, ok := fields["name"]; ok && !isJSONNull(rawName) {
		if err := decodeStrictJSON(rawName, &name); err != nil {
			return projectedProvider{}, fmt.Errorf("decode name: %w", err)
		}
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return projectedProvider{}, errors.New("provider name is required")
	}

	var api, npm *string
	if rawAPI, ok := fields["api"]; ok && !isJSONNull(rawAPI) {
		var s string
		if err := decodeStrictJSON(rawAPI, &s); err != nil {
			return projectedProvider{}, fmt.Errorf("decode api: %w", err)
		}
		api = &s
	}
	if rawNPM, ok := fields["npm"]; ok && !isJSONNull(rawNPM) {
		var s string
		if err := decodeStrictJSON(rawNPM, &s); err != nil {
			return projectedProvider{}, fmt.Errorf("decode npm: %w", err)
		}
		npm = &s
	}

	rawModelsField, hasModels := fields["models"]
	if !hasModels || isJSONNull(rawModelsField) {
		return projectedProvider{}, errors.New("provider models object is required")
	}
	rawModels, err := decodeObjectMap(rawModelsField)
	if err != nil {
		return projectedProvider{}, fmt.Errorf("decode models: %w", err)
	}

	projectedModels := make(orderedModels, len(rawModels))
	for modelKey, rawModel := range rawModels {
		model, err := projectModel(modelKey, rawModel)
		if err != nil {
			return projectedProvider{}, fmt.Errorf("model %q: %w", modelKey, err)
		}
		encodedModel, err := marshalCompactJSON(model)
		if err != nil {
			return projectedProvider{}, fmt.Errorf("marshal model %q: %w", modelKey, err)
		}
		projectedModels[modelKey] = encodedModel
	}

	return projectedProvider{
		ID:     id,
		Name:   name,
		API:    api,
		NPM:    npm,
		Models: projectedModels,
	}, nil
}

func projectModel(modelKey string, raw json.RawMessage) (projectedModel, error) {
	fields, err := decodeObjectMap(raw)
	if err != nil {
		return projectedModel{}, err
	}
	id := modelKey
	if rawID, ok := fields["id"]; ok && !isJSONNull(rawID) {
		var decodedID string
		if err := decodeStrictJSON(rawID, &decodedID); err != nil {
			return projectedModel{}, fmt.Errorf("decode id: %w", err)
		}
		if decodedID != "" && decodedID != modelKey {
			return projectedModel{}, fmt.Errorf("model id %q does not match key %q", decodedID, modelKey)
		}
	}
	if err := validateModelID(id); err != nil {
		return projectedModel{}, err
	}

	name, err := decodeOptionalString(fields, "name")
	if err != nil {
		return projectedModel{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return projectedModel{}, errors.New("model name is required")
	}

	model := projectedModel{
		ID:   id,
		Name: name,
	}
	for _, entry := range []struct {
		key string
		dst *string
	}{
		{"description", &model.Description},
		{"family", &model.Family},
		{"knowledge", &model.Knowledge},
		{"release_date", &model.ReleaseDate},
		{"last_updated", &model.LastUpdated},
		{"status", &model.Status},
	} {
		val, err := decodeOptionalString(fields, entry.key)
		if err != nil {
			return projectedModel{}, err
		}
		*entry.dst = strings.TrimSpace(val)
	}

	for _, entry := range []struct {
		key string
		dst **bool
	}{
		{"attachment", &model.Attachment},
		{"reasoning", &model.Reasoning},
		{"tool_call", &model.ToolCall},
		{"structured_output", &model.StructuredOutput},
		{"temperature", &model.Temperature},
		{"open_weights", &model.OpenWeights},
	} {
		val, err := decodeOptionalBool(fields, entry.key)
		if err != nil {
			return projectedModel{}, err
		}
		*entry.dst = val
	}

	if rawMod, ok := fields["modalities"]; ok && !isJSONNull(rawMod) {
		mod, err := projectModalities(rawMod)
		if err != nil {
			return projectedModel{}, err
		}
		model.Modalities = mod
	}
	if rawLimit, ok := fields["limit"]; ok && !isJSONNull(rawLimit) {
		lim, err := projectLimit(rawLimit)
		if err != nil {
			return projectedModel{}, err
		}
		model.Limit = lim
	}
	if rawCost, ok := fields["cost"]; ok && !isJSONNull(rawCost) {
		cost, err := projectCost(rawCost)
		if err != nil {
			return projectedModel{}, err
		}
		model.Cost = cost
	}
	if rawExp, ok := fields["experimental"]; ok && !isJSONNull(rawExp) {
		exp, err := projectExperimental(rawExp)
		if err != nil {
			return projectedModel{}, err
		}
		model.Experimental = exp
	}
	return model, nil
}

func projectModalities(raw json.RawMessage) (*projectedModalities, error) {
	fields, err := decodeObjectMap(raw)
	if err != nil {
		return nil, fmt.Errorf("decode modalities: %w", err)
	}
	input, err := decodeUniqueStringList(fields, "input")
	if err != nil {
		return nil, err
	}
	output, err := decodeUniqueStringList(fields, "output")
	if err != nil {
		return nil, err
	}
	if len(input) == 0 && len(output) == 0 {
		return nil, nil
	}
	return &projectedModalities{Input: input, Output: output}, nil
}

func projectLimit(raw json.RawMessage) (*projectedLimit, error) {
	fields, err := decodeObjectMap(raw)
	if err != nil {
		return nil, fmt.Errorf("decode limit: %w", err)
	}
	ctxLimit, err := decodeOptionalNonNegInt64(fields, "context")
	if err != nil {
		return nil, err
	}
	inLimit, err := decodeOptionalNonNegInt64(fields, "input")
	if err != nil {
		return nil, err
	}
	outLimit, err := decodeOptionalNonNegInt64(fields, "output")
	if err != nil {
		return nil, err
	}
	if ctxLimit == nil && inLimit == nil && outLimit == nil {
		return nil, nil
	}
	return &projectedLimit{Context: ctxLimit, Input: inLimit, Output: outLimit}, nil
}

func projectCost(raw json.RawMessage) (*projectedCost, error) {
	fields, err := decodeObjectMap(raw)
	if err != nil {
		return nil, fmt.Errorf("decode cost: %w", err)
	}
	inPrice, outPrice, readPrice, writePrice, err := decodeCostPrices(fields)
	if err != nil {
		return nil, err
	}

	var tiers []projectedTier
	if rawTiersField, ok := fields["tiers"]; ok && !isJSONNull(rawTiersField) {
		var rawTiers []json.RawMessage
		if err := decodeStrictJSON(rawTiersField, &rawTiers); err != nil {
			return nil, fmt.Errorf("decode cost tiers: %w", err)
		}
		for _, rawTier := range rawTiers {
			tier, keep, err := projectTier(rawTier)
			if err != nil {
				return nil, err
			}
			if keep {
				tiers = append(tiers, tier)
			}
		}
	}

	if len(tiers) > 0 {
		slices.SortFunc(tiers, func(a, b projectedTier) int {
			if a.Tier.Size < b.Tier.Size {
				return -1
			}
			if a.Tier.Size > b.Tier.Size {
				return 1
			}
			return 0
		})
		deduped := make([]projectedTier, 0, len(tiers))
		for _, tier := range tiers {
			if n := len(deduped); n > 0 && deduped[n-1].Tier.Size == tier.Tier.Size {
				deduped[n-1] = tier
				continue
			}
			deduped = append(deduped, tier)
		}
		tiers = deduped
	}

	if inPrice == nil && outPrice == nil && readPrice == nil && writePrice == nil && len(tiers) == 0 {
		return nil, nil
	}
	return &projectedCost{
		Input:      inPrice,
		Output:     outPrice,
		CacheRead:  readPrice,
		CacheWrite: writePrice,
		Tiers:      tiers,
	}, nil
}

func projectTier(raw json.RawMessage) (projectedTier, bool, error) {
	fields, err := decodeObjectMap(raw)
	if err != nil {
		return projectedTier{}, false, fmt.Errorf("decode cost tier: %w", err)
	}
	rawRule, ok := fields["tier"]
	if !ok || isJSONNull(rawRule) {
		return projectedTier{}, false, nil
	}
	ruleFields, err := decodeObjectMap(rawRule)
	if err != nil {
		return projectedTier{}, false, fmt.Errorf("decode tier rule: %w", err)
	}
	tierType, err := decodeOptionalString(ruleFields, "type")
	if err != nil {
		return projectedTier{}, false, err
	}
	if tierType != "context" {
		return projectedTier{}, false, nil
	}
	size, err := decodeOptionalNonNegInt64(ruleFields, "size")
	if err != nil {
		return projectedTier{}, false, err
	}
	if size == nil {
		return projectedTier{}, false, nil
	}
	inPrice, outPrice, readPrice, writePrice, err := decodeCostPrices(fields)
	if err != nil {
		return projectedTier{}, false, err
	}
	if inPrice == nil && outPrice == nil && readPrice == nil && writePrice == nil {
		return projectedTier{}, false, nil
	}
	return projectedTier{
		Tier:       projectedTierRule{Type: "context", Size: *size},
		Input:      inPrice,
		Output:     outPrice,
		CacheRead:  readPrice,
		CacheWrite: writePrice,
	}, true, nil
}

func projectExperimental(raw json.RawMessage) (*projectedExperimental, error) {
	fields, err := decodeObjectMap(raw)
	if err != nil {
		return nil, fmt.Errorf("decode experimental: %w", err)
	}
	rawModesField, ok := fields["modes"]
	if !ok || isJSONNull(rawModesField) {
		return nil, nil
	}
	rawModes, err := decodeObjectMap(rawModesField)
	if err != nil {
		return nil, fmt.Errorf("decode experimental modes: %w", err)
	}
	keptModes := make(map[string]projectedMode)
	for modeKey, rawMode := range rawModes {
		mode := pricing.Mode(modeKey)
		if !mode.Valid() || mode == pricing.ModeStandard {
			continue
		}
		modeFields, err := decodeObjectMap(rawMode)
		if err != nil {
			return nil, fmt.Errorf("decode experimental mode %q: %w", modeKey, err)
		}
		rawModeCost, ok := modeFields["cost"]
		if !ok || isJSONNull(rawModeCost) {
			continue
		}
		costFields, err := decodeObjectMap(rawModeCost)
		if err != nil {
			return nil, fmt.Errorf("decode experimental mode %q cost: %w", modeKey, err)
		}
		inPrice, outPrice, readPrice, writePrice, err := decodeCostPrices(costFields)
		if err != nil {
			return nil, fmt.Errorf("experimental mode %q: %w", modeKey, err)
		}
		if inPrice == nil && outPrice == nil && readPrice == nil && writePrice == nil {
			continue
		}
		keptModes[modeKey] = projectedMode{
			Cost: &projectedModeCost{
				Input:      inPrice,
				Output:     outPrice,
				CacheRead:  readPrice,
				CacheWrite: writePrice,
			},
		}
	}
	if len(keptModes) == 0 {
		return nil, nil
	}
	return &projectedExperimental{Modes: keptModes}, nil
}

func decodeCostPrices(fields map[string]json.RawMessage) (inPrice, outPrice, readPrice, writePrice *json.Number, err error) {
	if inPrice, err = decodeOptionalNumber(fields, "input"); err != nil {
		return nil, nil, nil, nil, err
	}
	if outPrice, err = decodeOptionalNumber(fields, "output"); err != nil {
		return nil, nil, nil, nil, err
	}
	if readPrice, err = decodeOptionalNumber(fields, "cache_read"); err != nil {
		return nil, nil, nil, nil, err
	}
	if writePrice, err = decodeOptionalNumber(fields, "cache_write"); err != nil {
		return nil, nil, nil, nil, err
	}
	return inPrice, outPrice, readPrice, writePrice, nil
}

func decodeObjectMap(raw json.RawMessage) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()

	tok, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, errors.New("expected JSON object")
	}

	result := make(map[string]json.RawMessage)
	for decoder.More() {
		keyTok, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, errors.New("expected string key")
		}
		if _, exists := result[key]; exists {
			return nil, fmt.Errorf("duplicate key %q", key)
		}
		var val json.RawMessage
		if err := decoder.Decode(&val); err != nil {
			return nil, fmt.Errorf("decode %q: %w", key, err)
		}
		result[key] = bytes.Clone(val)
	}
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing JSON data")
	}
	return result, nil
}

func decodeStrictJSON(raw json.RawMessage, dst any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("trailing JSON data")
	}
	return nil
}

func decodeOptionalString(fields map[string]json.RawMessage, key string) (string, error) {
	raw, ok := fields[key]
	if !ok || isJSONNull(raw) {
		return "", nil
	}
	var val string
	if err := decodeStrictJSON(raw, &val); err != nil {
		return "", fmt.Errorf("decode %s: %w", key, err)
	}
	return val, nil
}

func decodeOptionalBool(fields map[string]json.RawMessage, key string) (*bool, error) {
	raw, ok := fields[key]
	if !ok || isJSONNull(raw) {
		return nil, nil
	}
	var val bool
	if err := decodeStrictJSON(raw, &val); err != nil {
		return nil, fmt.Errorf("decode %s: %w", key, err)
	}
	return &val, nil
}

func decodeOptionalNumber(fields map[string]json.RawMessage, key string) (*json.Number, error) {
	raw, ok := fields[key]
	if !ok || isJSONNull(raw) {
		return nil, nil
	}
	var decoded any
	if err := decodeStrictJSON(raw, &decoded); err != nil {
		return nil, fmt.Errorf("decode %s: %w", key, err)
	}
	num, ok := decoded.(json.Number)
	if !ok {
		return nil, fmt.Errorf("decode %s: expected JSON number", key)
	}
	return &num, nil
}

func decodeOptionalNonNegInt64(fields map[string]json.RawMessage, key string) (*int64, error) {
	num, err := decodeOptionalNumber(fields, key)
	if err != nil || num == nil {
		return nil, err
	}
	parsed, err := strconv.ParseInt(num.String(), 10, 64)
	if err != nil || parsed < 0 {
		return nil, fmt.Errorf("%s must be a non-negative integer, got %q", key, num.String())
	}
	return &parsed, nil
}

func decodeUniqueStringList(fields map[string]json.RawMessage, key string) ([]string, error) {
	raw, ok := fields[key]
	if !ok || isJSONNull(raw) {
		return nil, nil
	}
	var items []string
	if err := decodeStrictJSON(raw, &items); err != nil {
		return nil, fmt.Errorf("decode %s: %w", key, err)
	}
	result := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		result = append(result, trimmed)
	}
	return result, nil
}

func isJSONNull(raw json.RawMessage) bool {
	return len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func validateModelID(id string) error {
	const maxModelIDBytes = 255
	if len(id) == 0 || len(id) > maxModelIDBytes {
		return fmt.Errorf("model id must be 1 through %d bytes", maxModelIDBytes)
	}
	if strings.TrimSpace(id) != id {
		return errors.New("model id must not have surrounding whitespace")
	}
	for _, ch := range id {
		if unicode.IsControl(ch) {
			return errors.New("model id must not contain control characters")
		}
	}
	return nil
}

func marshalCompactJSON(v any) (json.RawMessage, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte{'\n'}), nil
}

func marshalPrettyJSON(v any) (json.RawMessage, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("  ", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte{'\n'}), nil
}

func encodeTopLevelObject(entries []providerEntry) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("{\n")
	for i, entry := range entries {
		keyBytes, err := marshalCompactJSON(entry.Key)
		if err != nil {
			return nil, err
		}
		buf.WriteString("  ")
		buf.Write(keyBytes)
		buf.WriteString(": ")
		buf.Write(bytes.TrimSpace(entry.Raw))
		if i < len(entries)-1 {
			buf.WriteByte(',')
		}
		buf.WriteByte('\n')
	}
	buf.WriteString("}\n")
	return buf.Bytes(), nil
}

func writeFileAtomic(targetPath string, content []byte) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create target directory: %w", err)
	}
	tmpFile, err := os.CreateTemp(dir, ".official-*.json")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(content); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmpFile.Chmod(0o644); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return fmt.Errorf("rename temp file to %q: %w", targetPath, err)
	}
	cleanup = false
	return nil
}

func printSummaries(stdout io.Writer, opts cliOptions, summaries []providerUpdateSummary) {
	action := "updated"
	if opts.dryRun {
		action = "dry-run"
	}
	fmt.Fprintf(stdout, "target=%s (%s)\n", opts.target, action)
	for _, s := range summaries {
		fmt.Fprintf(
			stdout,
			"  %-16s mode=%-7s before=%d after=%d added=%d updated=%d removed=%d kept=%d\n",
			s.ProviderID, s.Mode, s.Before, s.After, s.Added, s.Updated, s.Removed, s.Kept,
		)
	}
}
