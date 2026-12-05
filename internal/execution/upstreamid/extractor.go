package upstreamid

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"gpt-load/internal/channel/spec"
)

const maxUpstreamRequestIDBytes = 255

var standardRequestIDHeaders = [...]string{
	"X-Request-Id",
	"Request-Id",
	"Openai-Request-Id",
	"X-Oai-Request-Id",
	"Anthropic-Request-Id",
	"X-Ms-Request-Id",
	"X-Amzn-Requestid",
	"X-Goog-Request-Id",
}

// ResolveStandardHeaders extracts a sanitized standard request ID from headers.
func ResolveStandardHeaders(headers http.Header, secrets ...string) string {
	return firstValidHeader(headers, standardRequestIDHeaders[:], normalizeSecrets(secrets))
}

// ResolveHeaders extracts a sanitized request ID for responses without body inspection
// (streaming headers, HEAD, errors, converted/list-models, WebSocket handshakes).
func ResolveHeaders(rule spec.UpstreamRequestID, headers http.Header, secrets ...string) string {
	if headers == nil {
		return ""
	}
	filteredSecrets := normalizeSecrets(secrets)
	if value := firstValidHeader(headers, rule.PrimaryHeaders, filteredSecrets); value != "" {
		return value
	}
	if value := firstValidHeader(headers, standardRequestIDHeaders[:], filteredSecrets); value != "" {
		return value
	}
	return firstValidHeader(headers, rule.FallbackHeaders, filteredSecrets)
}

// Session tracks the highest-priority valid request ID across a single response's
// headers and (optionally) 2xx unencoded JSON body.
type Session struct {
	primaryHeaders  []string
	fallbackHeaders []string
	bodyPaths       [][]string
	markers         [][]byte
	secrets         []string

	primary  string // matched from PrimaryHeaders or standardRequestIDHeaders
	bodyID   string // matched from BodyPaths
	fallback string // matched from FallbackHeaders
}

// NewSession constructs a stateful extractor for a single response boundary.
func NewSession(rule spec.UpstreamRequestID, secrets ...string) *Session {
	session := &Session{
		primaryHeaders:  append([]string(nil), rule.PrimaryHeaders...),
		fallbackHeaders: append([]string(nil), rule.FallbackHeaders...),
		secrets:         normalizeSecrets(secrets),
	}
	if len(rule.BodyPaths) > 0 {
		session.bodyPaths = make([][]string, 0, len(rule.BodyPaths))
		seenMarkers := make(map[string]struct{}, len(rule.BodyPaths))
		for _, rawPath := range rule.BodyPaths {
			trimmed := strings.TrimSpace(rawPath)
			if trimmed == "" {
				continue
			}
			segments := strings.Split(trimmed, ".")
			valid := len(segments) > 0
			for _, seg := range segments {
				if seg == "" {
					valid = false
					break
				}
			}
			if !valid {
				continue
			}
			session.bodyPaths = append(session.bodyPaths, segments)
			leaf := segments[len(segments)-1]
			if _, ok := seenMarkers[leaf]; !ok {
				seenMarkers[leaf] = struct{}{}
				session.markers = append(session.markers, []byte(`"`+leaf+`"`))
			}
		}
	}
	return session
}

// ObserveHeaders reads PrimaryHeaders, standard headers, and FallbackHeaders from raw
// response headers (must run BEFORE scrubHeaders). Returns the current best ID().
func (s *Session) ObserveHeaders(headers http.Header) string {
	if s == nil {
		return ResolveStandardHeaders(headers)
	}
	if headers != nil {
		if s.primary == "" {
			if value := firstValidHeader(headers, s.primaryHeaders, s.secrets); value != "" {
				s.primary = value
			} else if value := firstValidHeader(headers, standardRequestIDHeaders[:], s.secrets); value != "" {
				s.primary = value
			}
		}
		if s.fallback == "" {
			if value := firstValidHeader(headers, s.fallbackHeaders, s.secrets); value != "" {
				s.fallback = value
			}
		}
	}
	return s.ID()
}

// ObserveJSONBody inspects 2xx unencoded JSON bodies ONLY when primary is still empty
// and BodyPaths are configured (must run BEFORE scrubJSON). Returns the current best ID().
func (s *Session) ObserveJSONBody(body []byte) string {
	if s == nil {
		return ""
	}
	if s.primary != "" || s.bodyID != "" || len(s.bodyPaths) == 0 || len(body) == 0 {
		return s.ID()
	}
	if !containsAnyMarker(body, s.markers) {
		return s.ID()
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(body, &root); err != nil || len(root) == 0 {
		return s.ID()
	}
	for _, segments := range s.bodyPaths {
		raw, ok := lookupJSONPath(root, segments)
		if !ok {
			continue
		}
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || trimmed[0] != '"' {
			continue
		}
		var candidate string
		if err := json.Unmarshal(trimmed, &candidate); err != nil {
			continue
		}
		if valid, ok := sanitizeCandidate(candidate, s.secrets); ok {
			s.bodyID = valid
			break
		}
	}
	return s.ID()
}

// ID returns the highest-priority valid ID resolved so far:
// PrimaryHeaders / standard headers -> BodyPaths -> FallbackHeaders.
func (s *Session) ID() string {
	if s == nil {
		return ""
	}
	if s.primary != "" {
		return s.primary
	}
	if s.bodyID != "" {
		return s.bodyID
	}
	return s.fallback
}

func containsAnyMarker(body []byte, markers [][]byte) bool {
	for _, marker := range markers {
		if bytes.Contains(body, marker) {
			return true
		}
	}
	return false
}

func lookupJSONPath(root map[string]json.RawMessage, segments []string) (json.RawMessage, bool) {
	current := root
	for index, segment := range segments {
		raw, ok := current[segment]
		if !ok {
			return nil, false
		}
		if index == len(segments)-1 {
			return raw, true
		}
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			return nil, false
		}
		var next map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &next); err != nil || len(next) == 0 {
			return nil, false
		}
		current = next
	}
	return nil, false
}

func firstValidHeader(headers http.Header, names []string, secrets []string) string {
	if headers == nil || len(names) == 0 {
		return ""
	}
	for _, name := range names {
		for _, value := range headers.Values(name) {
			if valid, ok := sanitizeCandidate(value, secrets); ok {
				return valid
			}
		}
	}
	return ""
}

func sanitizeCandidate(value string, secrets []string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || len(trimmed) > maxUpstreamRequestIDBytes || !utf8.ValidString(trimmed) {
		return "", false
	}
	if strings.IndexFunc(trimmed, unicode.IsControl) >= 0 {
		return "", false
	}
	for _, secret := range secrets {
		if secret != "" && strings.Contains(trimmed, secret) {
			return "", false
		}
	}
	return trimmed, true
}

func normalizeSecrets(secrets []string) []string {
	var filtered []string
	for _, secret := range secrets {
		if secret != "" {
			filtered = append(filtered, secret)
		}
	}
	return filtered
}
