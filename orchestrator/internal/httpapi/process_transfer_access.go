package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/process"
)

// requireStepRights prüft die Funktionsrechte, die die Schritte einer Definition im Namen des Prozesses ausüben (Kap. 124): eine
// Übertragung verlangt „files.transfer“, ein Verschieben zusätzlich „files.delete“ — wie von Hand. Geprüft wird die Person, die die
// Version veröffentlicht oder als Entwurf testet; ohne das könnte, wer Prozesse bearbeiten darf, Dateien bewegen, die er sonst
// nicht anfassen darf. false = Antwort ist geschrieben.
func requireStepRights(w http.ResponseWriter, r *http.Request, access module.Access, def process.Definition) bool {
	if access == nil {
		return true
	}
	for _, s := range def.Steps {
		if s.Type != process.StepTypeFileTransfer {
			continue
		}
		var cfg process.FileTransferStepConfig
		_ = json.Unmarshal(s.Config, &cfg)
		need := []string{"files.transfer"}
		if cfg.Mode != "copy" {
			need = append(need, "files.delete")
		}
		for _, f := range need {
			if !access.Can(r, f) {
				http.Error(w, "Schritt „"+s.ID+"“ (Dateiübertragung) verlangt das Recht "+f, http.StatusForbidden)
				return false
			}
		}
	}
	return true
}
