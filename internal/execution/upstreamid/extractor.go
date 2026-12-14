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

	sseLine       []byte
	ssePayload    []byte
	sseEventBytes int
	sseAfterCR    bool
	sseStopped    bool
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

// ObserveSSE incrementally scans 2xx SSE chunks for configured BodyPaths when
// no request ID (including fallback headers) has been resolved yet.
func (s *Session) ObserveSSE(chunk []byte, eventLimit int) string {
	if s == nil || s.ID() != "" || len(s.bodyPaths) == 0 || s.sseStopped || len(chunk) == 0 {
		return s.ID()
	}
	if eventLimit <= 0 {
		eventLimit = 1 << 20
	}
	for len(chunk) > 0 && !s.sseStopped && s.ID() == "" {
		if s.sseAfterCR {
			s.sseAfterCR = false
			if chunk[0] == '\n' {
				chunk = chunk[1:]
				continue
			}
		}
		end := bytes.IndexAny(chunk, "\r\n")
		part := chunk
		if end >= 0 {
			part = chunk[:end]
		}
		s.sseEventBytes += len(part)
		if s.sseEventBytes > eventLimit {
			s.sseStopped = true
			s.sseLine = nil
			s.ssePayload = nil
			return s.ID()
		}
		s.sseLine = append(s.sseLine, part...)
		if end < 0 {
			return s.ID()
		}
		s.sseAfterCR = chunk[end] == '\r'
		chunk = chunk[end+1:]
		s.observeSSELine()
		if s.ID() != "" {
			s.sseLine = nil
			s.ssePayload = nil
			return s.ID()
		}
	}
	return s.ID()
}

// FinishSSE flushes a trailing SSE event at normal stream EOF if no blank line terminated it.
func (s *Session) FinishSSE() string {
	if s == nil || s.ID() != "" || len(s.bodyPaths) == 0 || s.sseStopped {
		return s.ID()
	}
	if len(s.sseLine) > 0 {
		s.observeSSELine()
	}
	s.observeSSEEvent()
	s.sseLine = nil
	s.ssePayload = nil
	return s.ID()
}

func (s *Session) observeSSELine() {
	if len(s.sseLine) == 0 {
		s.observeSSEEvent()
		return
	}
	field, value, _ := bytes.Cut(s.sseLine, []byte{':'})
	value = bytes.TrimPrefix(value, []byte{' '})
	if bytes.Equal(field, []byte("data")) {
		s.ssePayload = append(s.ssePayload, value...)
		s.ssePayload = append(s.ssePayload, '\n')
	}
	s.sseLine = s.sseLine[:0]
	s.sseEventBytes++
}

func (s *Session) observeSSEEvent() {
	if len(s.ssePayload) > 0 {
		payload := s.ssePayload[:len(s.ssePayload)-1]
		s.ObserveJSONBody(payload)
	}
	s.ssePayload = s.ssePayload[:0]
	s.sseEventBytes = 0
}

// ObserveBodyPath records a typed/structured unary field if its dot-path is declared in BodyPaths.
func (s *Session) ObserveBodyPath(path, value string) string {
	if s == nil || s.primary != "" || s.bodyID != "" || len(s.bodyPaths) == 0 || value == "" {
		return s.ID()
	}
	if !s.hasBodyPath(path) {
		return s.ID()
	}
	if valid, ok := sanitizeCandidate(value, s.secrets); ok {
		s.bodyID = valid
	}
	return s.ID()
}

// ObserveStreamBodyPath records a typed/structured stream field only when no ID
// (including fallback headers) has been resolved yet.
func (s *Session) ObserveStreamBodyPath(path, value string) string {
	if s == nil || s.ID() != "" {
		return s.ID()
	}
	return s.ObserveBodyPath(path, value)
}

// ObserveBodyMap extracts the first matching declared BodyPaths string value from a structured map.
func (s *Session) ObserveBodyMap(fields map[string]any) string {
	if s == nil || s.primary != "" || s.bodyID != "" || len(s.bodyPaths) == 0 || len(fields) == 0 {
		return s.ID()
	}
	for _, segments := range s.bodyPaths {
		rawVal, ok := lookupMapPath(fields, segments)
		if !ok {
			continue
		}
		strVal, ok := rawVal.(string)
		if !ok {
			continue
		}
		if valid, ok := sanitizeCandidate(strVal, s.secrets); ok {
			s.bodyID = valid
			break
		}
	}
	return s.ID()
}

// ObserveStreamBodyMap extracts a BodyPaths value from a structured stream map only
// when no ID (including fallback headers) has been resolved yet.
func (s *Session) ObserveStreamBodyMap(fields map[string]any) string {
	if s == nil || s.ID() != "" {
		return s.ID()
	}
	return s.ObserveBodyMap(fields)
}

func (s *Session) hasBodyPath(path string) bool {
	for _, segments := range s.bodyPaths {
		if matchBodyPath(segments, path) {
			return true
		}
	}
	return false
}

func matchBodyPath(segments []string, path string) bool {
	if len(segments) == 0 || path == "" {
		return false
	}
	rest := path
	for i, seg := range segments {
		if i == len(segments)-1 {
			return rest == seg
		}
		if !strings.HasPrefix(rest, seg) {
			return false
		}
		rest = rest[len(seg):]
		if !strings.HasPrefix(rest, ".") {
			return false
		}
		rest = rest[1:]
	}
	return false
}

func lookupMapPath(root map[string]any, segments []string) (any, bool) {
	current := root
	for i, seg := range segments {
		val, ok := current[seg]
		if !ok {
			return nil, false
		}
		if i == len(segments)-1 {
			return val, true
		}
		next, ok := val.(map[string]any)
		if !ok || len(next) == 0 {
			return nil, false
		}
		current = next
	}
	return nil, false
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
