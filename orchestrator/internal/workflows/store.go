package workflows

import (
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

// ErrNotFound wird geliefert, wenn kein Workflow mit dieser ID existiert.
var ErrNotFound = errors.New("workflows: not found")

// Store liest/schreibt Workflows in der `workflows`-Tabelle
// (internal/db/migrations/0004_workflows.sql) — ein Blob pro Workflow,
// gleiches Muster wie internal/snapshots.Store.
type Store struct {
	db *sql.DB

	idxMu sync.Mutex
	idx   *roleIndex

	listMu    sync.Mutex
	listCache []Workflow
	listAt    time.Time
	listMark  string
}

// listCacheTTL begrenzt die Gültigkeit der geteilten Nur-Lese-Liste (ListShared);
// eigene Schreibzugriffe verwerfen sie sofort, die TTL fängt andere Orchestratoren ab.
const listCacheTTL = time.Second

// roleIndexTTL begrenzt, wie lange der Rollen-Index ohne eigenen Schreibzugriff
// gilt (Schreibzugriffe dieses Prozesses verwerfen ihn sofort; die TTL fängt
// nur Änderungen durch andere Orchestrator-Instanzen ab).
const roleIndexTTL = 3 * time.Second

type roleRef struct {
	workflowID, label, role, instanceID string
}

// roleIndex bildet Node-ID und Instanz-ID auf (Workflow, Rolle) ab — ersetzt
// den früheren Voll-Scan aller Workflows pro Berechtigungsprüfung.
type roleIndex struct {
	byNode     map[string]roleRef
	byInstance map[string]roleRef
	builtAt    time.Time
}

func (s *Store) buildRoleIndex(wfs []Workflow) *roleIndex {
	idx := &roleIndex{byNode: map[string]roleRef{}, byInstance: map[string]roleRef{}, builtAt: time.Now()}
	for _, wf := range wfs {
		label := wf.Definition.Title
		if label == "" {
			label = wf.Name
		}
		for r, rt := range wf.Runtime {
			ref := roleRef{workflowID: wf.ID, label: label, role: r, instanceID: rt.InstanceID}
			// Nach einer Standby-Übernahme zeigen Primär- UND Standby-Rolle auf dieselbe Instanz/denselben Node. Dann gilt die
			// übernommene Primärrolle (StandbyActive) — nicht die zufällige Reihenfolge der Map (Live-Fund Kapitel 109: die
			// Konsole zeigte die Kachel der Primärrolle mal auf dem toten, mal auf dem übernommenen Node).
			if rt.NodeID != "" {
				if _, taken := idx.byNode[rt.NodeID]; !taken || rt.StandbyActive {
					idx.byNode[rt.NodeID] = ref
				}
			}
			if rt.InstanceID != "" {
				if _, taken := idx.byInstance[rt.InstanceID]; !taken || rt.StandbyActive {
					idx.byInstance[rt.InstanceID] = ref
				}
			}
		}
	}
	return idx
}

func (s *Store) invalidateRoleIndex() {
	s.idxMu.Lock()
	s.idx = nil
	s.idxMu.Unlock()
	s.listMu.Lock()
	s.listCache = nil
	s.listMu.Unlock()
}

// ListShared liefert wie List alle Workflows, aber aus einem gemeinsamen
// Cache (Lastfund 2026-11-12: GET /workflows dekodierte pro Aufruf
// alle Blobs = 43 % der Orchestrator-CPU bei 100 Clients). Das Ergebnis darf
// NICHT verändert werden — nur zum Lesen/Serialisieren; wer ändert, nimmt List.
func (s *Store) ListShared() ([]Workflow, error) {
	s.listMu.Lock()
	defer s.listMu.Unlock()
	if s.listCache != nil && time.Since(s.listAt) < listCacheTTL {
		return s.listCache, nil
	}
	// Nach Ablauf nur neu dekodieren, wenn sich eine Zeile geändert hat (auch durch andere Orchestratoren): `xmin`
	// wechselt bei jedem Schreiben. Fingerabdruck VOR dem Laden lesen, damit ein Schreiben dazwischen auffällt.
	var mark string
	if err := s.db.QueryRow(`SELECT coalesce(string_agg(id || ':' || xmin::text, ',' ORDER BY id), '') FROM workflows`).Scan(&mark); err != nil {
		return nil, err
	}
	if s.listCache != nil && mark == s.listMark {
		s.listAt = time.Now()
		return s.listCache, nil
	}
	l, err := s.List()
	if err != nil {
		return nil, err
	}
	s.listCache, s.listAt, s.listMark = l, time.Now(), mark
	return l, nil
}

// roleIndex liefert den (ggf. neu aufgebauten) Index. Der Index wird unter
// idxMu gebaut, damit parallele Aufrufer nicht alle gleichzeitig List() lesen.
func (s *Store) roleIndex() (*roleIndex, error) {
	s.idxMu.Lock()
	defer s.idxMu.Unlock()
	if s.idx != nil && time.Since(s.idx.builtAt) < roleIndexTTL {
		return s.idx, nil
	}
	wfs, err := s.List()
	if err != nil {
		return nil, err
	}
	idx := s.buildRoleIndex(wfs)
	s.idx = idx
	return idx, nil
}

// NewStore erstellt einen Store auf der gegebenen, bereits migrierten
// Datenbankverbindung.
func NewStore(database *sql.DB) *Store {
	return &Store{db: database}
}

// Put speichert (oder überschreibt) einen Workflow.
func (s *Store) Put(wf Workflow) error {
	defer s.invalidateRoleIndex()
	data, err := json.Marshal(wf)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
		INSERT INTO workflows (id, status, updated_at, data, owner_org_id) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (id) DO UPDATE SET status = EXCLUDED.status, updated_at = EXCLUDED.updated_at, data = EXCLUDED.data, owner_org_id = EXCLUDED.owner_org_id
	`, wf.ID, wf.Status, wf.UpdatedAt, data, ownerOrgIDOrDefault(wf.OwnerOrgID))
	return err
}

// ownerOrgIDOrDefault spiegelt organizations.DefaultOrgID (bewusst
// dupliziert statt importiert, gleiches Muster wie auth.Service.
// DefaultOrgID — vermeidet einen Paket-Zyklus für eine einzelne
// Konstante). Ein leerer Wert entsteht bei jedem Workflow, der vor
// Kapitel 21 B14 angelegt wurde bzw. dessen Aufrufer (noch) kein OrgID
// mitgibt.
func ownerOrgIDOrDefault(id string) string {
	if id == "" {
		return "default"
	}
	return id
}

// Get liest einen einzelnen Workflow.
func (s *Store) Get(id string) (Workflow, error) {
	var data []byte
	var folder string
	err := s.db.QueryRow(`SELECT data, folder FROM workflows WHERE id = $1`, id).Scan(&data, &folder)
	if errors.Is(err, sql.ErrNoRows) {
		return Workflow{}, ErrNotFound
	}
	if err != nil {
		return Workflow{}, err
	}
	var wf Workflow
	if err := json.Unmarshal(data, &wf); err != nil {
		return Workflow{}, err
	}
	wf.Folder = folder
	wf.fillDerived()
	return wf, nil
}

// List liefert alle gespeicherten Workflows, älteste zuerst.
func (s *Store) List() ([]Workflow, error) {
	rows, err := s.db.Query(`SELECT data, folder FROM workflows ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Workflow{}
	for rows.Next() {
		var data []byte
		var folder string
		if err := rows.Scan(&data, &folder); err != nil {
			return nil, err
		}
		var wf Workflow
		if err := json.Unmarshal(data, &wf); err != nil {
			continue
		}
		wf.Folder = folder
		wf.fillDerived()
		out = append(out, wf)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// Delete entfernt einen Workflow. Kein Fehler, wenn er nicht existiert
// (idempotent, gleiches Muster wie launcher.Stop bei unbekannter ID).
func (s *Store) Delete(id string) error {
	defer s.invalidateRoleIndex()
	_, err := s.db.Exec(`DELETE FROM workflows WHERE id = $1`, id)
	return err
}

// SetFolders schreibt die Ordner-Spalte mehrerer Workflows in einer Transaktion (s. Service.SetFolders).
func (s *Store) SetFolders(assignments map[string]string) error {
	defer s.invalidateRoleIndex()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for id, folder := range assignments {
		res, err := tx.Exec(`UPDATE workflows SET folder = $2 WHERE id = $1`, id, folder)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
	}
	return tx.Commit()
}

// Categories liefert die Kategorienliste in Anzeigereihenfolge.
func (s *Store) Categories() ([]string, error) {
	rows, err := s.db.Query(`SELECT name FROM workflow_categories ORDER BY position, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// SaveCategories ersetzt die Liste (nil = unverändert) und setzt die Kategorie der genannten Workflows, alles oder nichts.
func (s *Store) SaveCategories(list []string, perWorkflow map[string]string) error {
	defer s.invalidateRoleIndex()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if list != nil {
		if _, err := tx.Exec(`DELETE FROM workflow_categories`); err != nil {
			return err
		}
		for i, name := range list {
			if _, err := tx.Exec(`INSERT INTO workflow_categories (name, position) VALUES ($1, $2)`, name, i+1); err != nil {
				return err
			}
		}
	}
	for id, category := range perWorkflow {
		res, err := tx.Exec(`UPDATE workflows SET data = jsonb_set(data, '{definition,category}', to_jsonb($2::text)) WHERE id = $1`, id, category)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
	}
	return tx.Commit()
}

// UpdateRuntime speichert wf wie Put(), bewahrt aber den aktuell in der
// DB stehenden definition.schedules-Pfad (statt ihn mit wf's ggf.
// veraltetem Stand zu überschreiben). Für alle Lifecycle-Schreibzugriffe
// gedacht, die nur Status/Error/Runtime ändern wollen — Start(),
// runStart(), fail(), Stop(), runStop(), rewireAfterRestart(): diese
// laufen teils als Hintergrund-Goroutine über mehrere Sekunden und
// halten dabei nur einen zu ihrem eigenen Start erfassten wf-Stand; ein
// normales Put() würde eine zwischenzeitliche Scheduler-Änderung an
// schedules (Store.UpdateSchedules) unbemerkt rückgängig machen (live
// gefunden 2026-07-18, docs/decisions.md: ein "once"-Schedule feuerte
// dadurch wiederholt). Create()/Update() bleiben bei Put() — dort *ist*
// eine neue Definition (inkl. schedules) die gewollte, vom Nutzer
// stammende Änderung.
func (s *Store) UpdateRuntime(wf Workflow) error {
	defer s.invalidateRoleIndex()
	data, err := json.Marshal(wf)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
		UPDATE workflows SET
			status = $2,
			updated_at = $3,
			data = jsonb_set(
				jsonb_set($4::jsonb, '{definition,schedules}', COALESCE(data #> '{definition,schedules}', '[]'::jsonb)),
				'{definition,category}', COALESCE(data #> '{definition,category}', '""'::jsonb))
		WHERE id = $1
	`, wf.ID, wf.Status, wf.UpdatedAt, data)
	return err
}

// UpdateSchedules schreibt ausschließlich den definition.schedules-Pfad
// des JSONB-Blobs (D7 Teil 2, Scheduler.persistSchedule) — bewusst kein
// Get()+Put() des ganzen Workflows: runStart/runStop/rewireAfterRestart
// laufen als Hintergrund-Goroutinen und schreiben über mehrere Sekunden
// hinweg wiederholt den *gesamten* zu ihrem eigenen Start erfassten
// wf-Stand zurück (Status/Runtime) — ein zwischenzeitliches Get()+Put()
// des Schedulers würde von einem SPÄTEREN dieser Blind-Overwrite-Puts
// wieder verworfen (live gefunden 2026-07-18, docs/decisions.md: ein
// "once"-Schedule feuerte dreimal, weil LastFiredAt exakt so verloren
// ging). jsonb_set ändert nur den einen Unterpfad und kollidiert daher
// nie mit einem parallelen Put(), das status/runtime/error schreibt.
func (s *Store) UpdateSchedules(id string, schedules []Schedule) error {
	defer s.invalidateRoleIndex()
	if schedules == nil {
		schedules = []Schedule{}
	}
	data, err := json.Marshal(schedules)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
		UPDATE workflows SET data = jsonb_set(data, '{definition,schedules}', $2::jsonb) WHERE id = $1
	`, id, data)
	return err
}

// SetRoleState speichert (überschreibt) den zuletzt erfassten
// Bedienzustand genau einer Rolle (Migration 0011) — gezielter
// jsonb_set auf den einen Rollen-Schlüssel statt Get()+Put() des ganzen
// Workflows, gleicher Rennlauf-Grund wie UpdateSchedules (s. dort):
// runStop() erfasst den Zustand mehrerer Rollen nacheinander, während
// parallel eine andere Lifecycle-Operation den Rest des Objekts
// schreiben könnte.
func (s *Store) SetRoleState(id, role string, state json.RawMessage) error {
	_, err := s.db.Exec(`
		UPDATE workflows SET
			role_state_backup = CASE
				WHEN role_state ? $2 AND length(($3::jsonb)::text) < length((role_state -> $2)::text)
				THEN jsonb_set(role_state_backup, ARRAY[$2], role_state -> $2)
				ELSE role_state_backup END,
			role_state = jsonb_set(role_state, ARRAY[$2], $3::jsonb)
		WHERE id = $1
	`, id, role, []byte(state))
	return err
}

// ClearRoleState verwirft alle erfassten Bedienzustände eines Workflows
// (Bugfix 2026-07-26: "Mixer merkt sich nach Stop/Start immer noch die
// Sources" — bei jedem Update() aufgerufen). Ein gespeicherter Zustand
// referenziert Rollen/Positionen der Topologie, für die er erfasst
// wurde (role:<name>:sender:<index>-Aliase, s. state.go); ändert sich
// diese Topologie (Rolle entfernt/umbenannt, Verkabelung geändert), ist
// der alte Zustand nicht mehr gültig — ein blindes Weiter-Restaurieren
// hätte sonst z. B. den Mixer nach dem nächsten Start wieder auf eine
// inzwischen entfernte oder anders verkabelte Quelle gesetzt.
func (s *Store) ClearRoleState(id string) error {
	// Vorher je Rolle sichern (role_state_backup): ein Loeschen darf nie der einzige Stand sein.
	_, err := s.db.Exec(`UPDATE workflows SET role_state_backup = coalesce((
		SELECT jsonb_object_agg(k, v) FROM (
			SELECT DISTINCT ON (k) k, v FROM (
				SELECT key AS k, value AS v FROM jsonb_each(role_state_backup)
				UNION ALL SELECT key, value FROM jsonb_each(role_state)
			) u ORDER BY k, length(v::text) DESC
		) m), '{}'::jsonb), role_state = '{}'::jsonb WHERE id = $1`, id)
	return err
}

// RestoreRoleStateBackup kopiert die Sicherungskopie zurueck in den aktiven Rollen-Zustand (Rollen, die dort schon
// einen Eintrag haben, werden ueberschrieben). Rueckgabe: Anzahl wiederhergestellter Rollen.
func (s *Store) RestoreRoleStateBackup(id string) (int, error) {
	var n int
	err := s.db.QueryRow(`
		WITH u AS (
			UPDATE workflows SET role_state = role_state || role_state_backup WHERE id = $1
			RETURNING (SELECT count(*) FROM jsonb_object_keys(role_state_backup)) AS n
		) SELECT coalesce(max(n), 0) FROM u`, id).Scan(&n)
	return n, err
}

// GetRoleState liefert die zuletzt erfassten Bedienzustände aller
// Rollen (roleName -> opaker Zustands-Blob). Leere Map, kein Fehler,
// wenn noch nie einer erfasst wurde oder der Workflow nicht existiert
// — Start() versucht dann für keine Rolle eine Wiederherstellung,
// identisches Verhalten zu "vor diesem Feature".
func (s *Store) GetRoleState(id string) (map[string]json.RawMessage, error) {
	var raw []byte
	err := s.db.QueryRow(`SELECT role_state FROM workflows WHERE id = $1`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) || raw == nil {
		return map[string]json.RawMessage{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// RenameRoleState benennt die Rollen im gesicherten Zustand (und in dessen Sicherung) um und schreibt die Alias-Platzhalter
// in den Blobs um (RenameRoleStateMap). Ohne Zustand ist es ein No-op.
func (s *Store) RenameRoleState(id string, m map[string]string) error {
	var cur, bak []byte
	err := s.db.QueryRow(`SELECT COALESCE(role_state, '{}'::jsonb), COALESCE(role_state_backup, '{}'::jsonb) FROM workflows WHERE id = $1`, id).Scan(&cur, &bak)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	conv := func(raw []byte) ([]byte, error) {
		var states map[string]json.RawMessage
		if err := json.Unmarshal(raw, &states); err != nil || len(states) == 0 {
			return raw, nil
		}
		return json.Marshal(RenameRoleStateMap(states, m))
	}
	nc, err := conv(cur)
	if err != nil {
		return err
	}
	nb, err := conv(bak)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE workflows SET role_state = $2::jsonb, role_state_backup = $3::jsonb WHERE id = $1`, id, nc, nb)
	return err
}
