package extsvc

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/slots"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/storagebackends"
)

// Einstellungen eines Platzes (Dienstvertrag Teil 3): Die Plattform prüft den Kern (slots.Def.Settings) und speichert beim Platz;
// der wirksame Dienst bekommt das zusammengesetzte Dokument über die Rolle `settings.apply` und kann feldgenau ablehnen
// (400 `{"fields":{"<feld>":"<grund>"}}`). Abgelehntes wird nicht gespeichert.

const settingsKey = "slots.settings"

// Geheimnisse (Felder mit Secret, z. B. Token eines Dienstes) liegen getrennt unter secretsKey, verschlüsselt mit
// OMP_STORAGE_SECRET_KEY (AES-256-GCM, wie Speicher-Ziele und Verzeichnisdienst). Sie werden nur geschrieben, nie ausgeliefert
// und nicht an `settings.apply` gegeben; Leser in der Plattform holen sie über SlotSecrets.
const secretsKey = "slots.secrets"

// ErrNoSecretKey: ohne OMP_STORAGE_SECRET_KEY darf kein Geheimnis gespeichert werden.
var ErrNoSecretKey = errors.New("Geheimnis kann nicht gespeichert werden: OMP_STORAGE_SECRET_KEY ist nicht gesetzt")

// SetSecretKey setzt den Schlüssel für Geheimnisse (Base64, 32 Byte; leer = keiner).
func (m *Module) SetSecretKey(b64 string) error {
	if b64 == "" {
		return nil
	}
	k, err := storagebackends.DecodeMasterKey(b64)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.secretKey = k
	m.mu.Unlock()
	return nil
}

// storedSecrets: verschlüsselte Geheimnisse je Platz-Typ und Feld (Base64).
func (m *Module) storedSecrets() map[string]map[string]string {
	m.mu.Lock()
	st := m.d.Settings
	m.mu.Unlock()
	out := map[string]map[string]string{}
	if st == nil {
		return out
	}
	if raw, err := st.Get(secretsKey); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

// SlotSecrets liefert die entschlüsselten Geheimnisse eines Platzes (nur für die Plattform selbst, nie für den Browser).
func (m *Module) SlotSecrets(kind string) (map[string]string, error) {
	m.mu.Lock()
	key := m.secretKey
	m.mu.Unlock()
	out := map[string]string{}
	for k, b64 := range m.storedSecrets()[kind] {
		if key == nil {
			return out, ErrNoSecretKey
		}
		ct, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return out, err
		}
		v, err := storagebackends.DecryptSecret(key, ct)
		if err != nil {
			return out, fmt.Errorf("Geheimnis %s/%s nicht lesbar: %w", kind, k, err)
		}
		out[k] = v
	}
	return out, nil
}

// SlotConfig: wirksame Werte (Vorgaben + gespeichert) und Geheimnisse eines Platzes.
func (m *Module) SlotConfig(kind string) (map[string]any, map[string]string, error) {
	d, ok := slotDef(kind)
	if !ok {
		return nil, nil, fmt.Errorf("unbekannter Platz %q", kind)
	}
	sec, err := m.SlotSecrets(kind)
	return slots.Merge(d.Settings, m.SlotSettings()[kind]), sec, err
}

// splitSecrets nimmt die Geheimnis-Felder aus values: Text ≠ "" = setzen, null = löschen, "" oder fehlend = behalten.
func splitSecrets(fields []slots.Field, values map[string]any) (set map[string]string, clear []string, errs map[string]string) {
	set, errs = map[string]string{}, map[string]string{}
	for _, f := range fields {
		if !f.Secret {
			continue
		}
		v, ok := values[f.Key]
		if !ok {
			continue
		}
		delete(values, f.Key)
		switch x := v.(type) {
		case nil:
			clear = append(clear, f.Key)
		case string:
			if len(x) > 4096 {
				errs[f.Key] = "zu lang"
			} else if x != "" {
				set[f.Key] = x
			}
		default:
			errs[f.Key] = "muss ein Text sein"
		}
	}
	return set, clear, errs
}

func (m *Module) saveSecrets(kind string, set map[string]string, clear []string) error {
	if len(set) == 0 && len(clear) == 0 {
		return nil
	}
	m.mu.Lock()
	st, key := m.d.Settings, m.secretKey
	m.mu.Unlock()
	if st == nil {
		return fmt.Errorf("keine Einstellungen verfügbar")
	}
	if len(set) > 0 && key == nil {
		return ErrNoSecretKey
	}
	all := m.storedSecrets()
	cur := all[kind]
	if cur == nil {
		cur = map[string]string{}
	}
	for _, k := range clear {
		delete(cur, k)
	}
	for k, v := range set {
		ct, err := storagebackends.EncryptSecret(key, v)
		if err != nil {
			return err
		}
		cur[k] = base64.StdEncoding.EncodeToString(ct)
	}
	all[kind] = cur
	raw, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return st.Put(secretsKey, raw)
}

// secretsSet: je Geheimnis-Feld, ob es gesetzt ist.
func (m *Module) secretsSet(kind string, fields []slots.Field) map[string]bool {
	cur := m.storedSecrets()[kind]
	out := map[string]bool{}
	for _, f := range fields {
		if f.Secret {
			_, ok := cur[f.Key]
			out[f.Key] = ok
		}
	}
	return out
}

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
	writeJSON(w, http.StatusOK, map[string]any{"type": kind, "fields": d.Settings, "stored": stored, "values": slots.Merge(d.Settings, stored),
		"secretsSet": m.secretsSet(kind, d.Settings)})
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
	set, clear, serrs := splitSecrets(d.Settings, in.Values)
	if len(set) > 0 {
		m.mu.Lock()
		noKey := m.secretKey == nil
		m.mu.Unlock()
		if noKey {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": ErrNoSecretKey.Error()})
			return
		}
	}
	errs := slots.Validate(d.Settings, in.Values)
	for k, v := range serrs {
		errs[k] = v
	}
	if len(errs) > 0 {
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
	if err := m.saveSecrets(kind, set, clear); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if err := m.saveSlotSettings(kind, in.Values); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if m.d.Audit != nil {
		changed := make([]string, 0, len(set)+len(clear))
		for k := range set {
			changed = append(changed, k)
		}
		changed = append(changed, clear...)
		m.d.Audit.Log(actorOf(r), "slots", "settings", "set", map[string]any{"type": kind, "applied": applied, "secretsChanged": changed})
	}
	writeJSON(w, http.StatusOK, map[string]any{"type": kind, "values": slots.Merge(d.Settings, in.Values), "applied": applied,
		"secretsSet": m.secretsSet(kind, d.Settings)})
}

func mountSlotSettingsRoutes(m *Module, r module.Routes) {
	r.Handle("GET /api/v1/slots/{type}/settings", module.Authenticated(), m.getSlotSettings)
	r.Handle("PUT /api/v1/slots/{type}/settings", module.Verb(authz.VerbAdmin), m.putSlotSettings)
}
