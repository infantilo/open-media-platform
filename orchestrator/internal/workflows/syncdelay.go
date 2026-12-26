package workflows

// Latenzausgleich eines Workflows (Kap. 129), nur wenn in den Einstellungen eingeschaltet (syncDelayMs > 0):
//
//   - Bild- und Tonmischer bekommen dieselbe Vorhaltezeit D und geben Material von „jetzt − D“ aus.
//   - Jeder Node, der Bild und Ton zusammen empfängt, liest beide mit derselben Latenz (OMP_SYNC_ALIGN).
//   - Am Ende der Kette kann zusätzlich eine feste Untergrenze gelten (syncOutputMs).
//
// Ohne die Einstellung bleibt alles wie zuvor.

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"time"
)

const (
	syncCheckInterval = 5 * time.Second
	// syncLateRounds: so viele Prüfungen in Folge muss ein Mischer zu wenig Zeit haben, bevor gewarnt wird.
	syncLateRounds = 3
	syncMinMs      = 20
	syncMaxMs      = 800
)

// syncMixerTypes: Nodes, deren Eingänge auf die Vorhaltezeit gestellt werden (Methode setInputLatency).
var syncMixerTypes = map[string]bool{"omp-video-mixer-me": true, "omp-audio-mixer": true}

// syncAlignTypes: Nodes mit Bild- UND Ton-Eingang, die nicht selbst mischen. Reine Durchreicher (behalten das Etikett) und
// das Messgerät stehen bewusst nicht darin. Wert true = Ende der Kette, dort gilt auch syncOutputMs.
var syncAlignTypes = map[string]bool{
	"omp-2110-gateway-output":    true,
	"omp-capture-card":           true,
	"omp-contribution-out":       true,
	"omp-stream-out":             true,
	"omp-recorder":               true,
	"omp-tams-writer":            true,
	"omp-channel-player":         false,
	"omp-failover":               false,
	"omp-gst":                    false,
	"omp-multiviewer-custom":     false,
	"omp-playout-buffer":         false,
	"omp-viewer":                 false,
	"omp-webrtc-gateway-monitor": false,
}

// syncEnv ist die Start-Umgebung einer Rolle für den Latenzausgleich (nil = nichts).
func syncEnv(def Definition, nodeType string) map[string]string {
	end, ok := syncAlignTypes[nodeType]
	if def.Settings.SyncDelayMs == 0 || !ok {
		return nil
	}
	env := map[string]string{"OMP_SYNC_ALIGN": "1"}
	if end && def.Settings.SyncOutputMs > 0 {
		env["OMP_SYNC_OUTPUT_MS"] = strconv.FormatUint(uint64(def.Settings.SyncOutputMs), 10)
	}
	return env
}

func validateSync(s Settings) error {
	for name, v := range map[string]uint32{"syncDelayMs": s.SyncDelayMs, "syncOutputMs": s.SyncOutputMs} {
		if v != 0 && (v < syncMinMs || v > syncMaxMs) {
			return fmt.Errorf("%w: %s must be 0 or %d–%d", ErrValidation, name, syncMinMs, syncMaxMs)
		}
	}
	if s.SyncDelayMs == 0 && (s.SyncDelayFixed || s.SyncOutputMs != 0) {
		return fmt.Errorf("%w: syncDelayFixed/syncOutputMs need syncDelayMs", ErrValidation)
	}
	return nil
}

// SyncWarnings: offene Warnungen des Latenzausgleichs eines Workflows (nil = keine).
func (s *Service) SyncWarnings(workflowID string) []string {
	if v, ok := s.syncWarnings.Load(workflowID); ok {
		return v.([]string)
	}
	return nil
}

// RunSyncKeeper hält die Vorhaltezeit an den Mischern (sie vergessen sie beim Neustart) und meldet über alert, wenn ein
// Eingang für die Vorgabe zu spät kommt. Läuft bis ctx endet.
func (s *Service) RunSyncKeeper(ctx context.Context, alert func(wf Workflow, role string, overrunMs int64)) {
	tick := time.NewTicker(syncCheckInterval)
	defer tick.Stop()
	late := map[string]int{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		wfs, err := s.store.List()
		if err != nil {
			slog.Warn("workflows: sync keeper: list failed", "error", err)
			continue
		}
		for _, wf := range wfs {
			var warnings []string
			if wf.Status == StatusStarted {
				overruns := s.applySync(ctx, wf)
				for _, role := range wf.Definition.Roles {
					key := wf.ID + "|" + role.Name
					ms, isLate := overruns[role.Name]
					if !isLate {
						delete(late, key)
						continue
					}
					late[key]++
					if late[key] >= syncLateRounds {
						warnings = append(warnings, fmt.Sprintf("%s: ein Eingang braucht %d ms mehr als die gemeinsame Latenz", role.Name, ms))
					}
					if late[key] == syncLateRounds && alert != nil {
						alert(wf, role.Name, ms)
					}
				}
			}
			s.setSyncWarnings(wf, warnings)
		}
	}
}

func (s *Service) setSyncWarnings(wf Workflow, warnings []string) {
	old := s.SyncWarnings(wf.ID)
	// Nur das Auftreten/Verschwinden meldet sich; ein schwankender ms-Wert soll die Oberflächen nicht fortlaufend aktualisieren.
	changed := len(old) != len(warnings)
	if len(warnings) == 0 {
		s.syncWarnings.Delete(wf.ID)
	} else {
		s.syncWarnings.Store(wf.ID, warnings)
	}
	if changed {
		wf.SyncWarnings = warnings
		s.publish(wf)
	}
}

// applySync setzt die Vorhaltezeit an allen Mischern des Workflows (oder nimmt eine früher gesetzte zurück) und liefert je
// Rolle, um wie viel ms ihr langsamster Eingang die Vorgabe überschreitet.
func (s *Service) applySync(ctx context.Context, wf Workflow) map[string]int64 {
	overruns := map[string]int64{}
	want := wf.Definition.Settings.SyncDelayMs
	// Ohne die Einstellung wird kein Node angefasst — außer der Workflow hat sie eben erst ausgeschaltet.
	if _, applied := s.syncApplied.Load(wf.ID); want == 0 && !applied {
		return overruns
	}
	if want > 0 {
		s.syncApplied.Store(wf.ID, true)
	}
	done := true
	for _, role := range wf.Definition.Roles {
		if !syncMixerTypes[role.NodeType] {
			continue
		}
		node, ok := s.nodeForRole(wf, role.Name)
		if !ok {
			continue
		}
		// {"value": …}-Antwort des Node-Parameters.
		param := func(name string) any {
			raw, err := s.methods.GetParam(ctx, node.APIBaseURL, name)
			if err != nil {
				return nil
			}
			var v any
			if json.Unmarshal(raw, &v) != nil {
				return nil
			}
			return v
		}
		if want == 0 {
			// Ausgeschaltet: nur zurücknehmen, was der Workflow selbst gesetzt hat.
			if managed, _ := param("inputLatencyManaged").(bool); !managed {
				continue
			}
		}
		args := map[string]any{"ms": want, "fixed": want > 0 && wf.Definition.Settings.SyncDelayFixed, "managed": want > 0}
		if err := s.methods.Invoke(ctx, node.APIBaseURL, "setInputLatency", args); err != nil {
			slog.Warn("workflows: setInputLatency failed", "workflow", wf.ID, "role", role.Name, "error", err)
			done = false
			continue
		}
		if ms, _ := param("inputOverrunMs").(float64); want > 0 && ms > 0 {
			overruns[role.Name] = int64(ms)
		}
	}
	if want == 0 && done {
		s.syncApplied.Delete(wf.ID)
	}
	return overruns
}
