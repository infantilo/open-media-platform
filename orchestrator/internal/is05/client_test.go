package is05

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/tracing"
)

func TestPatchStagedPropagatesTraceHeaders(t *testing.T) {
	var gotTrace, gotSpan string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTrace = r.Header.Get(tracing.HeaderTraceID)
		gotSpan = r.Header.Get(tracing.HeaderSpanID)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	ctx := tracing.WithTrace(context.Background(), "trace-1", "span-1")
	c := NewClient(nil)
	senderID := "sender-1"
	if err := c.PatchStaged(ctx, []string{server.URL + "/x-nmos/connection/v1.2"}, "receiver-1", &senderID, true); err != nil {
		t.Fatalf("PatchStaged() error = %v", err)
	}

	if gotTrace != "trace-1" {
		t.Errorf("%s header = %q, want %q", tracing.HeaderTraceID, gotTrace, "trace-1")
	}
	if gotSpan != "span-1" {
		t.Errorf("%s header = %q, want %q", tracing.HeaderSpanID, gotSpan, "span-1")
	}
}

func TestPatchStagedGeneratesTraceWhenContextHasNone(t *testing.T) {
	var gotTrace string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTrace = r.Header.Get(tracing.HeaderTraceID)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := NewClient(nil)
	if err := c.PatchStaged(context.Background(), []string{server.URL + "/x-nmos/connection/v1.2"}, "receiver-1", nil, false); err != nil {
		t.Fatalf("PatchStaged() error = %v", err)
	}
	if gotTrace == "" {
		t.Error("expected a generated trace id header even without a context trace")
	}
}

func TestGetActivePropagatesTraceHeaders(t *testing.T) {
	var gotTrace string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTrace = r.Header.Get(tracing.HeaderTraceID)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"sender_id":null,"master_enable":false}`))
	}))
	defer server.Close()

	ctx := tracing.WithTrace(context.Background(), "trace-2", "span-2")
	c := NewClient(nil)
	if _, err := c.GetActive(ctx, []string{server.URL + "/x-nmos/connection/v1.2"}, "receiver-1"); err != nil {
		t.Fatalf("GetActive() error = %v", err)
	}
	if gotTrace != "trace-2" {
		t.Errorf("%s header = %q, want %q", tracing.HeaderTraceID, gotTrace, "trace-2")
	}
}

func TestPatchSenderStagedPropagatesTraceHeaders(t *testing.T) {
	var gotTrace string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTrace = r.Header.Get(tracing.HeaderTraceID)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	ctx := tracing.WithTrace(context.Background(), "trace-3", "span-3")
	c := NewClient(nil)
	if err := c.PatchSenderStaged(ctx, []string{server.URL + "/x-nmos/connection/v1.2"}, "sender-1", true); err != nil {
		t.Fatalf("PatchSenderStaged() error = %v", err)
	}
	if gotTrace != "trace-3" {
		t.Errorf("%s header = %q, want %q", tracing.HeaderTraceID, gotTrace, "trace-3")
	}
}

// TestPatchStagedUsesGivenConnectionAPI: der Client hängt nur
// "/single/..." an die übergebene Wurzel an, die Version kommt vom
// Aufrufer (für ein v1.1-Device also .../v1.1/single/...).
func TestPatchStagedUsesGivenConnectionAPI(t *testing.T) {
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := NewClient(nil)
	senderID := "sender-1"
	if err := c.PatchStaged(context.Background(), []string{server.URL + "/x-nmos/connection/v1.1"}, "receiver-1", &senderID, true); err != nil {
		t.Fatalf("PatchStaged() error = %v", err)
	}

	if gotPath != "/x-nmos/connection/v1.1/single/receivers/receiver-1/staged" {
		t.Errorf("path = %q", gotPath)
	}
}

// TestPatchStagedFallsBackOnlyWithoutAnswer: eine nicht erreichbare Adresse
// wird übersprungen, eine ablehnende Antwort dagegen gilt.
func TestPatchStagedFallsBackOnlyWithoutAnswer(t *testing.T) {
	dead := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	deadURL := dead.URL
	dead.Close()

	calls := 0
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusLocked)
	}))
	defer refusing.Close()
	second := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("nach einer HTTP-Antwort darf nicht ausgewichen werden")
	}))
	defer second.Close()

	err := NewClient(nil).PatchStaged(context.Background(), []string{deadURL, refusing.URL, second.URL}, "receiver-1", nil, false)
	if err == nil || calls != 1 {
		t.Errorf("err = %v, calls = %d; want Ablehnung der ersten erreichbaren Adresse", err, calls)
	}
	if err := NewClient(nil).PatchSenderStaged(context.Background(), nil, "sender-1", true); err == nil {
		t.Error("ohne Adresse muss ein Fehler kommen")
	}
}

// TestSenderMXLParamsAndPatchWithParams: MXL-Parameter des Senders werden
// gelesen und beim Verbinden als transport_params mitgesendet; ohne
// mxl_flow_id kommt nil zurueck.
func TestSenderMXLParamsAndPatchWithParams(t *testing.T) {
	var patched string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/senders/mxl/"):
			_, _ = w.Write([]byte(`{"transport_params":[{"mxl_domain_id":"d","mxl_flow_id":"f"}]}`))
		case r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"transport_params":[{"destination_ip":"1.2.3.4"}]}`))
		default:
			b, _ := io.ReadAll(r.Body)
			patched = string(b)
		}
	}))
	defer srv.Close()
	apis := []string{srv.URL + "/x-nmos/connection/v1.1"}
	c := NewClient(nil)
	p := c.SenderMXLParams(context.Background(), apis, "mxl")
	if p == nil || p[0]["mxl_flow_id"] != "f" {
		t.Fatalf("params = %v", p)
	}
	if c.SenderMXLParams(context.Background(), apis, "other") != nil {
		t.Fatal("non-MXL sender must give nil")
	}
	s := "mxl"
	if err := c.PatchStagedParams(context.Background(), apis, "r", &s, true, p); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(patched, `"mxl_flow_id":"f"`) {
		t.Fatalf("body = %s", patched)
	}
}
