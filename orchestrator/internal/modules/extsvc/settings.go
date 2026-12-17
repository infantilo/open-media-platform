package extsvc

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/slots"
)

// Einstellungen eines Platzes (Dienstvertrag Teil 3): Die Plattform prüft den Kern (slots.Def.Settings) und speichert beim Platz;
// der wirksame Dienst bekommt das zusammengesetzte Dokument über die Rolle `settings.apply` und kann feldgenau ablehnen
// (400 `{"fields":{"<feld>":"<grund>"}}`). Abgelehntes wird nicht gespeichert.

const settingsKey = "slots.settings"

func slotDef(kind string) (slots.Def, bool) {
	for _, d := range slots.Defs() {
		if d.Type == kind {
			return d, true
		}
	}
	return slots.Def{}, false
}

// SlotSettings: gespeicherte Werte je Platz-Typ.
func (m *Module) SlotSettings() map[string]map[string]any {
	m.mu.Lock()
	st := m.d.Settings
	m.mu.Unlock()
	out := map[string]map[string]any{}
	if st == nil {
		return out
	}
	if raw, err := st.Get(settingsKey); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

func (m *Module) saveSlotSettings(kind string, values map[string]any) error {
	m.mu.Lock()
	st := m.d.Settings
	m.mu.Unlock()
	if st == nil {
		return fmt.Errorf("keine Einstellungen verfügbar")
	}
	all := m.SlotSettings()
	all[kind] = values
	raw, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return st.Put(settingsKey, raw)
}

// getSlotSettings: GET /api/v1/slots/{type}/settings → Felder, gespeicherte und wirksame Werte.
func (m *Module) getSlotSettings(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("type")
	d, ok := slotDef(kind)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "unbekannter Platz"})
		return
	}
	stored := m.SlotSettings()[kind]
	if stored == nil {
		stored = map[string]any{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"type": kind, "fields": d.Settings, "stored": stored, "values": slots.Merge(d.Settings, stored)})
}

// putSlotSettings: PUT /api/v1/slots/{type}/settings {"values":{…}} — nur Administratoren.
func (m *Module) putSlotSettings(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("type")
	d, ok := slotDef(kind)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "unbekannter Platz"})
		return
	}
	var in struct {
		Values map[string]any `json:"values"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&in); err != nil || in.Values == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "ungültiger Körper (values fehlt)"})
		return
	}
	if errs := slots.Validate(d.Settings, in.Values); len(errs) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Einstellungen ungültig", "fields": errs})
		return
	}
	applied := false
	if m.HasRole(kind, "settings.apply") {
		code, body, err := m.CallRole(r.Context(), kind, "settings.apply", nil, slots.Merge(d.Settings, in.Values), actorOf(r))
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
			return
		}
		if code >= 300 {
			var rej struct {
				Fields map[string]string `json:"fields"`
				Error  string            `json:"error"`
			}
			_ = json.Unmarshal(body, &rej)
			if rej.Error == "" {
				rej.Error = "Anbieter lehnt die Einstellungen ab"
			}
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": rej.Error, "fields": rej.Fields, "provider": true})
			return
		}
		applied = true
	}
	if err := m.saveSlotSettings(kind, in.Values); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if m.d.Audit != nil {
		m.d.Audit.Log(actorOf(r), "slots", "settings", "set", map[string]any{"type": kind, "applied": applied})
	}
	writeJSON(w, http.StatusOK, map[string]any{"type": kind, "values": slots.Merge(d.Settings, in.Values), "applied": applied})
}

func mountSlotSettingsRoutes(m *Module, r module.Routes) {
	r.Handle("GET /api/v1/slots/{type}/settings", module.Authenticated(), m.getSlotSettings)
	r.Handle("PUT /api/v1/slots/{type}/settings", module.Verb(authz.VerbAdmin), m.putSlotSettings)
}
