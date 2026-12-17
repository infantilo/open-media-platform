package extsvc

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

// Aktiver Anbieter je Diensttyp (Plätze, Paket slots): Der Betreiber wählt, welcher Dienst eines Typs wirkt. Ohne Wahl gilt wie bisher
// der erste laufende Dienst in alphabetischer Reihenfolge. Mit Wahl ruft `CallRole` genau diesen Dienst auf; läuft er nicht, ist das
// ein Fehler (kein stilles Ausweichen auf ein anderes System).

const bindingsKey = "slots.bindings"

// Bindings: Diensttyp → gewählter Dienstname (nur gesetzte Einträge).
func (m *Module) Bindings() map[string]string {
	m.mu.Lock()
	st := m.d.Settings
	m.mu.Unlock()
	out := map[string]string{}
	if st == nil {
		return out
	}
	raw, err := st.Get(bindingsKey)
	if err != nil || len(raw) == 0 {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}

// SetBinding wählt den Dienst `provider` für den Typ `kind`; leer hebt die Wahl auf. Der Dienst muss laufen und vom Typ sein.
func (m *Module) SetBinding(kind, provider string) error {
	kind, provider = strings.TrimSpace(kind), strings.TrimSpace(provider)
	if kind == "" {
		return fmt.Errorf("Typ fehlt")
	}
	if provider != "" {
		ok := false
		for _, l := range m.liveServices() {
			if l.manifest.Kind == kind && l.manifest.Name == provider {
				ok = true
			}
		}
		if !ok && m.Builtin != nil {
			for _, n := range m.Builtin(kind) {
				ok = ok || n == provider
			}
		}
		if !ok {
			return fmt.Errorf("kein laufender Dienst %q vom Typ %q", provider, kind)
		}
	}
	m.mu.Lock()
	st := m.d.Settings
	m.mu.Unlock()
	if st == nil {
		return fmt.Errorf("keine Einstellungen verfügbar")
	}
	all := m.Bindings()
	if provider == "" {
		delete(all, kind)
	} else {
		all[kind] = provider
	}
	raw, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return st.Put(bindingsKey, raw)
}

// activeOf wählt unter den laufenden Diensten (alphabetisch) den wirksamen für den Typ `kind`: die Wahl des Betreibers, sonst den ersten.
// Ist ein gewählter Dienst nicht unter den laufenden, ist `found` falsch und `chosen` der gewählte Name.
func activeOf(lives []live, kind string, bindings map[string]string) (l live, chosen string, found bool) {
	chosen = bindings[kind]
	for _, c := range lives {
		if c.manifest.Kind != kind {
			continue
		}
		if chosen == "" {
			return c, "", true
		}
		if c.manifest.Name == chosen {
			return c, chosen, true
		}
	}
	return live{}, chosen, false
}

// putBinding: PUT /api/v1/slots/{type}/binding {"provider":"<dienst>"} — nur Administratoren.
func (m *Module) putBinding(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Provider string `json:"provider"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "ungültiger Körper"})
		return
	}
	kind := r.PathValue("type")
	if err := m.SetBinding(kind, in.Provider); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if m.d.Audit != nil {
		m.d.Audit.Log(actorOf(r), "slots", "binding", "set", map[string]any{"type": kind, "provider": in.Provider})
	}
	writeJSON(w, http.StatusOK, map[string]any{"type": kind, "provider": in.Provider})
}

// serveSlot: /api/v1/slot/{type}/{rest...} — wie `/api/v1/ext/<dienst>/…`, aber an den wirksamen Dienst des Typs.
func (m *Module) serveSlot(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("type")
	l, chosen, ok := activeOf(m.liveServices(), kind, m.Bindings())
	if !ok {
		msg := fmt.Sprintf("kein laufender Dienst vom Typ %q", kind)
		if chosen != "" {
			msg = fmt.Sprintf("gewählter Dienst %q vom Typ %q läuft nicht", chosen, kind)
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": msg})
		return
	}
	r.SetPathValue("svc", l.manifest.Name)
	m.serve(w, r)
}

func mountSlotRoutes(m *Module, r module.Routes) {
	r.Handle("PUT /api/v1/slots/{type}/binding", module.Verb(authz.VerbAdmin), m.putBinding)
	mountSlotSettingsRoutes(m, r)
	// Ausgeschrieben statt in einer Schleife: die Routentabelle (cmd/routetable) liest die Muster als Zeichenketten.
	r.Handle("GET /api/v1/slot/{type}/{rest...}", module.Authenticated(), m.serveSlot)
	r.Handle("POST /api/v1/slot/{type}/{rest...}", module.Authenticated(), m.serveSlot)
	r.Handle("PUT /api/v1/slot/{type}/{rest...}", module.Authenticated(), m.serveSlot)
	r.Handle("PATCH /api/v1/slot/{type}/{rest...}", module.Authenticated(), m.serveSlot)
	r.Handle("DELETE /api/v1/slot/{type}/{rest...}", module.Authenticated(), m.serveSlot)
}

func actorOf(r *http.Request) string {
	if u := module.Actor(r); u != "" {
		return u
	}
	return "local"
}
