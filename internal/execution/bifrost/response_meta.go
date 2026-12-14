package bifrost

import (
	"net/http"

	"gpt-load/internal/channel"
	"gpt-load/internal/channel/spec"
	"gpt-load/internal/execution"
	"gpt-load/internal/execution/upstreamid"
)

type responseMeta struct {
	scrubber *responseScrubber
	session  *upstreamid.Session
}

func (r *Runtime) upstreamRequestIDRule(attempt execution.AttemptSpec) spec.UpstreamRequestID {
	if r == nil || r.registry == nil {
		return spec.UpstreamRequestID{}
	}
	rule, _ := r.registry.UpstreamRequestID(channel.ID(attempt.ChannelID))
	return rule
}

func (r *Runtime) newResponseMeta(attempt execution.AttemptSpec, secrets []string) *responseMeta {
	return &responseMeta{
		scrubber: r.responseScrubber(attempt),
		session:  upstreamid.NewSession(r.upstreamRequestIDRule(attempt), secrets...),
	}
}

// ObserveHeaders atomically extracts the upstream request ID from raw response
// headers before scrubbing declared platform metadata headers.
func (m *responseMeta) ObserveHeaders(headers http.Header) string {
	if m == nil {
		return upstreamid.ResolveStandardHeaders(headers)
	}
	id := m.session.ObserveHeaders(headers)
	m.scrubber.scrubHeaders(headers)
	return id
}

// ObserveJSONBody inspects 2xx unencoded JSON bodies before JSON scrubbing when
// no primary or standard header matched.
func (m *responseMeta) ObserveJSONBody(body []byte) string {
	if m == nil {
		return ""
	}
	return m.session.ObserveJSONBody(body)
}

// ObserveSSE inspects 2xx SSE chunks when no header ID was captured.
func (m *responseMeta) ObserveSSE(chunk []byte, eventLimit int) string {
	if m == nil {
		return ""
	}
	return m.session.ObserveSSE(chunk, eventLimit)
}

// FinishSSE flushes any trailing SSE event at normal stream EOF.
func (m *responseMeta) FinishSSE() string {
	if m == nil {
		return ""
	}
	return m.session.FinishSSE()
}

// ObserveBodyPath records a typed unary field declared in the channel's BodyPaths.
func (m *responseMeta) ObserveBodyPath(path, value string) string {
	if m == nil {
		return ""
	}
	return m.session.ObserveBodyPath(path, value)
}

// ObserveStreamBodyPath records a typed stream field declared in BodyPaths when no header ID matched.
func (m *responseMeta) ObserveStreamBodyPath(path, value string) string {
	if m == nil {
		return ""
	}
	return m.session.ObserveStreamBodyPath(path, value)
}

// ObserveBodyMap extracts a declared BodyPaths field from ProviderExtraFields.
func (m *responseMeta) ObserveBodyMap(fields map[string]any) string {
	if m == nil {
		return ""
	}
	return m.session.ObserveBodyMap(fields)
}

// ObserveStreamBodyMap extracts a declared BodyPaths field from stream ProviderExtraFields.
func (m *responseMeta) ObserveStreamBodyMap(fields map[string]any) string {
	if m == nil {
		return ""
	}
	return m.session.ObserveStreamBodyMap(fields)
}

// RequestID returns the highest-priority valid upstream request ID observed so far.
func (m *responseMeta) RequestID() string {
	if m == nil {
		return ""
	}
	return m.session.ID()
}

func (m *responseMeta) Scrubber() *responseScrubber {
	if m == nil {
		return nil
	}
	return m.scrubber
}
