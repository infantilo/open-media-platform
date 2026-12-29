package tracing

import (
	"net/http/httptest"
	"testing"
)

// W3C Trace Context Level 1 (2021-11-23): gültige Kennung übernehmen und weitergeben, ungültige verwerfen.
func TestTraceparent(t *testing.T) {
	const trace, parent = "4bf92f3577b34da6a3ce929d0e0e4736", "00f067aa0ba902b7"
	for header, ok := range map[string]bool{
		"00-" + trace + "-" + parent + "-01":                    true,
		"01-" + trace + "-" + parent + "-01-extra":              true,
		"00-" + trace + "-" + parent + "-01-extra":              false,
		"ff-" + trace + "-" + parent + "-01":                    false,
		"00-" + trace + "-0000000000000000-01":                  false,
		"00-00000000000000000000000000000000-" + parent + "-01": false,
		"00-4BF92F3577B34DA6A3CE929D0E0E4736-" + parent + "-01": false,
		"garbage": false,
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set(HeaderTraceparent, header)
		ctx := FromRequest(r)
		if got := TraceID(ctx) == trace; got != ok {
			t.Errorf("%q: adopted = %v, want %v", header, got, ok)
		}
		if TraceID(ctx) == "" {
			t.Errorf("%q: no trace id at all", header)
		}
	}
	out := httptest.NewRequest("GET", "/", nil)
	SetHeaders(out, WithTrace(out.Context(), trace, NewID()))
	if got := out.Header.Get(HeaderTraceparent); len(got) != 55 || got[3:35] != trace {
		t.Errorf("outgoing traceparent = %q", got)
	}
}
