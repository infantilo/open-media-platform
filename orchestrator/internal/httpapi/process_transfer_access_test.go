package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/process"
)

func TestRequireStepRightsForFileTransfer(t *testing.T) {
	def := func(mode string) process.Definition {
		return process.Definition{Steps: []process.Step{{ID: "t", Type: process.StepTypeFileTransfer, Config: json.RawMessage(`{"mode":"` + mode + `"}`)}}}
	}
	run := func(mode string, can bool) bool {
		return requireStepRights(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil), extAccess{can: can}, def(mode))
	}
	if run("copy", false) || run("move", false) {
		t.Error("transfer allowed without the right")
	}
	if !run("copy", true) || !run("move", true) {
		t.Error("transfer refused despite the right")
	}
	plain := process.Definition{Steps: []process.Step{{ID: "w", Type: process.StepTypeWait}}}
	if !requireStepRights(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil), extAccess{}, plain) {
		t.Error("definition without file transfer refused")
	}
}
