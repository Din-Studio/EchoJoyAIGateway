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
