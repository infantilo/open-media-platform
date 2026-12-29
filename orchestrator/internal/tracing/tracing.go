// Package tracing erzeugt und trägt eine trace_id/span_id-Korrelation
// durch die Orchestrator→Node-Aufrufkette (ARCHITECTURE.md §25.1) —
// bewusst ein eigenes, schmales Schema statt vollem W3C-Trace-Context:
// der Zusatznutzen von W3C läge in Interop mit fremden OTel-Werkzeugen
// (s. ARCHITECTURE.md §25.4 Option C, dortiger optionaler OTLP-Export-
// Pfad), solange OMP selbst der einzige Konsument ist reicht ein
// schmalerer eigener Header.
package tracing

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
)

// Header-Namen, mit denen ein Trace/Span über eine Orchestrator→Node-
// HTTP-Anfrage getragen wird.
const (
	HeaderTraceID = "X-OMP-Trace-Id"
	HeaderSpanID  = "X-OMP-Span-Id"
)

type ctxKey int

const (
	traceIDKey ctxKey = iota
	spanIDKey
)

// NewID liefert eine neue Korrelations-ID — dieselbe Konvention wie
// workflows.newID/launcher.newInstanceID (16 Zufallsbytes, hex-codiert):
// kein UUID-Format nötig, es ist kein NMOS-Resource-Identifier, nur ein
// interner Korrelationsschlüssel.
func NewID() string {
	var b [16]byte
	// crypto/rand.Read auf einem festen 16-Byte-Array schlägt praktisch
	// nie fehl (gleiche Annahme wie workflows.newID) — ein Fehler hier
	// würde nur eine leere ID liefern, nie einen Absturz.
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// WithTrace hängt eine feste trace_id/span_id-Zuordnung an ctx.
func WithTrace(ctx context.Context, traceID, spanID string) context.Context {
	ctx = context.WithValue(ctx, traceIDKey, traceID)
	ctx = context.WithValue(ctx, spanIDKey, spanID)
	return ctx
}

// TraceID liest die trace_id aus ctx, "" falls keine gesetzt ist.
func TraceID(ctx context.Context) string {
	id, _ := ctx.Value(traceIDKey).(string)
	return id
}

// SpanID liest die span_id aus ctx, "" falls keine gesetzt ist.
func SpanID(ctx context.Context) string {
	id, _ := ctx.Value(spanIDKey).(string)
	return id
}

// Ensure liefert ctx unverändert zurück, falls es bereits eine trace_id
// trägt — sonst beginnt hier ein neuer Trace (neue trace_id + span_id).
// Aufrufer an der Wurzel einer Operation (z. B. ein HTTP-Handler, der
// eine IS-05-Verbindung oder einen Proxy-Aufruf entgegennimmt) rufen
// dies zuerst auf.
func Ensure(ctx context.Context) context.Context {
	if TraceID(ctx) != "" {
		return ctx
	}
	return WithTrace(ctx, NewID(), NewID())
}

// NewSpan beginnt einen neuen Span innerhalb desselben Trace (oder,
// falls ctx noch keinen trägt, einen komplett neuen Trace) — für einen
// Aufrufer, der innerhalb einer bereits laufenden Operation zu einem
// weiteren Node verzweigt (z. B. Connect, das sowohl den Receiver- als
// auch den Sender-Node PATCHt) und jedem Zweig eine eigene span_id
// geben will, ohne den gemeinsamen Trace zu verlieren.
func NewSpan(ctx context.Context) context.Context {
	trace := TraceID(ctx)
	if trace == "" {
		trace = NewID()
	}
	return WithTrace(ctx, trace, NewID())
}

// SetHeaders setzt die Trace-Header auf einer ausgehenden Anfrage —
// erzeugt bei Bedarf selbst einen Trace (ein Aufrufer, der Ensure/
// NewSpan vergessen hat, bekommt trotzdem eine Korrelations-ID, nur als
// Trace mit einem einzigen Span statt absichtlich verzweigt).
func SetHeaders(req *http.Request, ctx context.Context) {
	ctx = Ensure(ctx)
	req.Header.Set(HeaderTraceID, TraceID(ctx))
	req.Header.Set(HeaderSpanID, SpanID(ctx))
	if tp := traceparent(req.Header.Get(HeaderTraceID), req.Header.Get(HeaderSpanID)); tp != "" {
		req.Header.Set(HeaderTraceparent, tp)
	}
}

// FromRequest liest eingehende Trace-Header (z. B. ein Node, der einen
// vom Orchestrator weitergereichten Trace übernimmt) oder beginnt einen
// neuen, falls keine vorhanden sind — liefert immer einen gültigen
// Trace-Kontext.
func FromRequest(r *http.Request) context.Context {
	trace := r.Header.Get(HeaderTraceID)
	if trace == "" {
		if t, parent, ok := parseTraceparent(r.Header.Get(HeaderTraceparent)); ok {
			return WithTrace(r.Context(), t, parent)
		}
		return Ensure(r.Context())
	}
	span := r.Header.Get(HeaderSpanID)
	if span == "" {
		span = NewID()
	}
	return WithTrace(r.Context(), trace, span)
}

// HeaderTraceparent: W3C Trace Context Level 1 (Recommendation 2021-11-23).
const HeaderTraceparent = "traceparent"

// parseTraceparent liest "version-traceid(32)-parentid(16)-flags(2)", nur Kleinbuchstaben-Hex. Ungültiges wird
// verworfen (dann beginnt ein neuer Trace); eine höhere Version darf weitere Felder anhängen.
func parseTraceparent(h string) (trace, parent string, ok bool) {
	if len(h) < 55 || h[2] != '-' || h[35] != '-' || h[52] != '-' {
		return "", "", false
	}
	version, trace, parent, flags := h[:2], h[3:35], h[36:52], h[53:55]
	if !lowerHex(version) || version == "ff" || !lowerHex(trace) || !lowerHex(parent) || !lowerHex(flags) || allZero(trace) || allZero(parent) {
		return "", "", false
	}
	if version == "00" && len(h) != 55 || len(h) > 55 && h[55] != '-' {
		return "", "", false
	}
	return trace, parent, true
}

// traceparent baut die Kopfzeile, "" falls die Kennungen nicht ins Format passen (fremde X-OMP-Werte).
func traceparent(trace, span string) string {
	if len(span) > 16 {
		span = span[:16]
	}
	if len(trace) != 32 || len(span) != 16 || !lowerHex(trace) || !lowerHex(span) || allZero(trace) || allZero(span) {
		return ""
	}
	return "00-" + trace + "-" + span + "-00"
}

func lowerHex(s string) bool {
	return strings.Trim(s, "0123456789abcdef") == ""
}

func allZero(s string) bool { return strings.Trim(s, "0") == "" }
