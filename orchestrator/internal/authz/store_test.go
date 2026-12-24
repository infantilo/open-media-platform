package authz

import (
	"database/sql"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
	"testing"
	"time"
)

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	// Kein impliziter Fallback auf die lokale Standard-Dev-DSN mehr
	// (Nachtrag 108, docs/decisions.md): genau dieser Fallback verband
	// sich bei fehlendem OMP_POSTGRES_URL unbemerkt mit der echten,
	// dauerhaft laufenden Dev-Postgres (identische Default-DSN) und
	// löschte dort per anschließendem `DELETE FROM ...`/Cleanup echte,
	// nie absichtlich in Kauf genommene Daten (u. a. den gespeicherten
	// Workflow "Regieplatz 1"). Wer diese Tests laufen lassen will,
	// muss OMP_POSTGRES_URL jetzt explizit selbst setzen — ein
	// bewusster Akt statt eines stillen Defaults.
	// Isolierte Testdatenbank je Paket statt der echten App-Datenbank
	// hinter OMP_POSTGRES_URL (Nachtrag 270, s. internal/dbtest).
	return dbtest.Open(t)
}

func TestStoreCreateLoadDelete(t *testing.T) {
	database := testDB(t)
	store := NewStore(database)
	subject := "test-authz-" + mustNewID(t)
	t.Cleanup(func() { _, _ = database.Exec(`DELETE FROM role_bindings WHERE subject = $1`, subject) })

	created, err := store.Create(subject, "", "inst-mixer", VerbOperate)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if created.ID == "" {
		t.Fatalf("Create() = %+v, want non-empty ID", created)
	}

	all, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	found := false
	for _, b := range all {
		if b.ID == created.ID {
			found = true
			if b.Subject != subject || b.NodeID != "inst-mixer" || b.Verb != VerbOperate {
				t.Errorf("Load() found binding = %+v, unexpected", b)
			}
		}
	}
	if !found {
		t.Fatalf("Load() did not contain created binding %+v", created)
	}

	if err := store.Delete(created.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	all, err = store.Load()
	if err != nil {
		t.Fatalf("Load() after delete error = %v", err)
	}
	for _, b := range all {
		if b.ID == created.ID {
			t.Fatalf("Load() after Delete() still contains %+v", b)
		}
	}
}

// TestStoreDeleteBySubject verifiziert den Nutzerfund 2026-09-24: ein
// gelöschter Nutzer darf keine verwaisten role_bindings zurücklassen
// (subject ist polymorph, kein FK-Cascade möglich — s. DeleteBySubject-
// Doku). Prüft zusätzlich, dass eine gleichlautende Gruppen-Bindung
// (subject_type='group') NICHT mitgelöscht wird.
func TestStoreDeleteBySubject(t *testing.T) {
	database := testDB(t)
	store := NewStore(database)
	subject := "test-authz-" + mustNewID(t)
	t.Cleanup(func() { _, _ = database.Exec(`DELETE FROM role_bindings WHERE subject = $1`, subject) })

	userBinding, err := store.Create(subject, "", "inst-mixer", VerbOperate)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	groupBinding, err := store.CreateGroupBinding(subject, "", "inst-switcher", VerbView)
	if err != nil {
		t.Fatalf("CreateGroupBinding() error = %v", err)
	}

	if err := store.DeleteBySubject(subject); err != nil {
		t.Fatalf("DeleteBySubject() error = %v", err)
	}

	all, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	var sawUser, sawGroup bool
	for _, b := range all {
		if b.ID == userBinding.ID {
			sawUser = true
		}
		if b.ID == groupBinding.ID {
			sawGroup = true
		}
	}
	if sawUser {
		t.Errorf("Load() after DeleteBySubject() still contains the user binding %+v", userBinding)
	}
	if !sawGroup {
		t.Errorf("Load() after DeleteBySubject() lost the group binding %+v, want it untouched", groupBinding)
	}

	if err := store.Delete(groupBinding.ID); err != nil {
		t.Fatalf("cleanup Delete(group binding) error = %v", err)
	}
}

func TestStoreMoveInstanceBindings(t *testing.T) {
	database := testDB(t)
	store := NewStore(database)
	from, to := "test-authz-"+mustNewID(t), "test-authz-"+mustNewID(t)
	t.Cleanup(func() { _, _ = database.Exec(`DELETE FROM role_bindings WHERE subject IN ($1, $2)`, from, to) })
	if _, err := store.Create(from, "", AnyNode, VerbOperate); err != nil {
		t.Fatal(err)
	}
	if err := store.MoveInstanceBindings(from, to); err != nil {
		t.Fatal(err)
	}
	all, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	var old, moved int
	for _, b := range all {
		switch b.Subject {
		case from:
			old++
		case to:
			moved++
		}
	}
	if old != 0 || moved != 1 {
		t.Fatalf("alt %d, neu %d", old, moved)
	}
}

func TestStoreCheck(t *testing.T) {
	database := testDB(t)
	store := NewStore(database)
	subject := "test-authz-check-" + mustNewID(t)
	t.Cleanup(func() { _, _ = database.Exec(`DELETE FROM role_bindings WHERE subject = $1`, subject) })

	if _, err := store.Create(subject, "", "inst-mixer", VerbOperate); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	ok, err := store.Check(subject, "inst-mixer", VerbOperate)
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if !ok {
		t.Errorf("Check(bound node, operate) = false, want true")
	}

	ok, err = store.Check(subject, "inst-mixer", VerbConfigure)
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if ok {
		t.Errorf("Check(bound node, configure) = true, want false (only operate granted)")
	}

	ok, err = store.Check(subject, "inst-other", VerbView)
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if ok {
		t.Errorf("Check(unbound node, view) = true, want false")
	}
}

func TestStoreCheckWildcard(t *testing.T) {
	database := testDB(t)
	store := NewStore(database)
	subject := "test-authz-wildcard-" + mustNewID(t)
	t.Cleanup(func() { _, _ = database.Exec(`DELETE FROM role_bindings WHERE subject = $1`, subject) })

	if _, err := store.Create(subject, "", AnyNode, VerbAdmin); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	ok, err := store.Check(subject, "any-node-id", VerbAdmin)
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if !ok {
		t.Errorf("Check(wildcard binding) = false, want true")
	}
}

// --- Kapitel 12 Teil 4: Workflow-Scope-AuthZ ---

func TestStoreCheckWorkflow(t *testing.T) {
	database := testDB(t)
	store := NewStore(database)
	subject := "test-authz-workflow-" + mustNewID(t)
	t.Cleanup(func() { _, _ = database.Exec(`DELETE FROM role_bindings WHERE subject = $1`, subject) })

	if _, err := store.Create(subject, "wf-1", "mixer", VerbOperate); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if ok, err := store.CheckWorkflow(subject, "wf-1", "mixer", VerbOperate); err != nil || !ok {
		t.Fatalf("CheckWorkflow(bound role, operate) = (%v, %v), want (true, nil)", ok, err)
	}
	if ok, _ := store.CheckWorkflow(subject, "wf-1", "mixer", VerbConfigure); ok {
		t.Errorf("CheckWorkflow(bound role, configure) = true, want false (only operate granted)")
	}
	if ok, _ := store.CheckWorkflow(subject, "wf-1", "audio", VerbOperate); ok {
		t.Errorf("CheckWorkflow(different role, same workflow) = true, want false")
	}
	if ok, _ := store.CheckWorkflow(subject, "wf-2", "mixer", VerbOperate); ok {
		t.Errorf("CheckWorkflow(same role name, different workflow) = true, want false")
	}
}

func TestStoreCheckWorkflowWildcardCoversWholeWorkflow(t *testing.T) {
	database := testDB(t)
	store := NewStore(database)
	subject := "test-authz-workflow-wildcard-" + mustNewID(t)
	t.Cleanup(func() { _, _ = database.Exec(`DELETE FROM role_bindings WHERE subject = $1`, subject) })

	if _, err := store.Create(subject, "wf-1", AnyNode, VerbOperate); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if ok, _ := store.CheckWorkflow(subject, "wf-1", "mixer", VerbOperate); !ok {
		t.Errorf("CheckWorkflow(workflow wildcard, mixer) = false, want true")
	}
	if ok, _ := store.CheckWorkflow(subject, "wf-1", "audio", VerbOperate); !ok {
		t.Errorf("CheckWorkflow(workflow wildcard, audio) = false, want true")
	}
	if ok, _ := store.CheckWorkflow(subject, "wf-2", "mixer", VerbOperate); ok {
		t.Errorf("CheckWorkflow(different workflow) = true, want false")
	}
}

func TestStoreCheckDoesNotLeakIntoWorkflowScope(t *testing.T) {
	database := testDB(t)
	store := NewStore(database)
	subject := "test-authz-scope-isolation-" + mustNewID(t)
	t.Cleanup(func() { _, _ = database.Exec(`DELETE FROM role_bindings WHERE subject = $1`, subject) })

	// Eine Workflow-gescopte Bindung auf die Rolle "mixer" darf Check()
	// (die globale/Node-gescopte Prüfung) nicht bestehen lassen, obwohl
	// zufällig ein Node dieselbe ID "mixer" trüge — die beiden
	// Identitäts-Räume (Instanz-ID vs. Rollenname) dürfen sich nie
	// kreuzen (s. Store.Check-Doku).
	if _, err := store.Create(subject, "wf-1", "mixer", VerbAdmin); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if ok, _ := store.Check(subject, "mixer", VerbView); ok {
		t.Errorf("Check() = true, want false (workflow-scoped binding must not leak into the global/node check)")
	}
}

// TestCheckResolvesGroupMembership belegt gruppenbasierte Rechte-
// verwaltung (Nutzerauftrag 2026-09-24): eine Bindung mit
// subject_type='group' muss für jedes Mitglied der Gruppe wirken, für
// einen Nicht-Mitglied-Nutzer NICHT. Echte users/groups/group_members-
// Zeilen statt eines Mocks (gleiche Linie wie der Rest dieses Pakets).
func TestCheckResolvesGroupMembership(t *testing.T) {
	database := testDB(t)
	store := NewStore(database)

	username := "test-authz-groupmember-" + mustNewID(t)
	outsider := "test-authz-outsider-" + mustNewID(t)
	groupID := "test-group-" + mustNewID(t)
	t.Cleanup(func() {
		_, _ = database.Exec(`DELETE FROM role_bindings WHERE subject = $1`, groupID)
		_, _ = database.Exec(`DELETE FROM groups WHERE id = $1`, groupID)
		_, _ = database.Exec(`DELETE FROM users WHERE username IN ($1, $2)`, username, outsider)
	})
	if _, err := database.Exec(`INSERT INTO users (id, username, password_hash) VALUES ($1, $2, 'x')`, mustNewID(t), username); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO users (id, username, password_hash) VALUES ($1, $2, 'x')`, mustNewID(t), outsider); err != nil {
		t.Fatalf("seed outsider user: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO groups (id, name, created_by) VALUES ($1, $2, 'alice')`, groupID, groupID); err != nil {
		t.Fatalf("seed group: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO group_members (group_id, username) VALUES ($1, $2)`, groupID, username); err != nil {
		t.Fatalf("seed group member: %v", err)
	}

	binding, err := store.CreateGroupBinding(groupID, "", "inst-mixer", VerbOperate)
	if err != nil {
		t.Fatalf("CreateGroupBinding() error = %v", err)
	}
	if binding.SubjectType != SubjectTypeGroup || binding.Subject != groupID {
		t.Fatalf("CreateGroupBinding() = %+v, want SubjectType=group, Subject=%s", binding, groupID)
	}

	if ok, err := store.Check(username, "inst-mixer", VerbOperate); err != nil || !ok {
		t.Errorf("Check(group member) = (%v, %v), want (true, nil)", ok, err)
	}
	if ok, err := store.Check(outsider, "inst-mixer", VerbOperate); err != nil || ok {
		t.Errorf("Check(non-member) = (%v, %v), want (false, nil)", ok, err)
	}

	// Gleiches für den Workflow-gescopten Pfad.
	wfBinding, err := store.CreateGroupBinding(groupID, "wf-1", "bildmischer", VerbConfigure)
	if err != nil {
		t.Fatalf("CreateGroupBinding() (workflow) error = %v", err)
	}
	t.Cleanup(func() { _ = store.Delete(wfBinding.ID) })
	if ok, err := store.CheckWorkflow(username, "wf-1", "bildmischer", VerbConfigure); err != nil || !ok {
		t.Errorf("CheckWorkflow(group member) = (%v, %v), want (true, nil)", ok, err)
	}
	if ok, err := store.CheckWorkflow(outsider, "wf-1", "bildmischer", VerbConfigure); err != nil || ok {
		t.Errorf("CheckWorkflow(non-member) = (%v, %v), want (false, nil)", ok, err)
	}
}

func mustNewID(t *testing.T) string {
	t.Helper()
	id, err := newID()
	if err != nil {
		t.Fatalf("newID() error = %v", err)
	}
	return id
}

func TestFeatureMatches(t *testing.T) {
	for _, c := range []struct {
		grant, want string
		ok          bool
	}{
		{"ingest.schedule.create", "ingest.schedule.create", true},
		{"ingest.*", "ingest.schedule.create", true},
		{"ingest.*", "review.work", false},
		{"ingest.*", "ingest", false},
		{"*", "review.work", true},
		{"ingest.schedule", "ingest.schedule.create", false},
	} {
		if got := FeatureMatches(c.grant, c.want); got != c.ok {
			t.Errorf("FeatureMatches(%q,%q)=%v want %v", c.grant, c.want, got, c.ok)
		}
	}
	for f, want := range map[string]bool{"ingest.schedule.create": true, "ingest.*": true, "*": true, "": false, "Ingest.x": false, "ingest.": false, "in*gest": false, "a b": false} {
		if validFeatureName(f) != want {
			t.Errorf("validFeatureName(%q) want %v", f, want)
		}
	}
}

func TestFeatureGrantsUserGroupAndConfigure(t *testing.T) {
	database := testDB(t)
	store := NewStore(database)
	user := "feat-user-" + mustNewID(t)
	other := "feat-other-" + mustNewID(t)
	admin := "feat-admin-" + mustNewID(t)
	group := "feat-group-" + mustNewID(t)
	t.Cleanup(func() {
		_, _ = database.Exec(`DELETE FROM feature_grants WHERE subject IN ($1,$2,$3,$4)`, user, other, admin, group)
		_, _ = database.Exec(`DELETE FROM role_bindings WHERE subject = $1`, admin)
		_, _ = database.Exec(`DELETE FROM group_members WHERE group_id = $1`, group)
		_, _ = database.Exec(`DELETE FROM groups WHERE id = $1`, group)
	})
	if ok, err := store.HasFeature(user, "ingest.schedule.create"); err != nil || ok {
		t.Fatalf("ohne Vergabe: %v %v", ok, err)
	}
	g1, err := store.CreateFeatureGrant("user", user, "ingest.schedule.create", "root")
	if err != nil {
		t.Fatal(err)
	}
	if g2, err := store.CreateFeatureGrant("user", user, "ingest.schedule.create", "root"); err != nil || g2.ID != g1.ID {
		t.Fatalf("doppelte Vergabe muss idempotent sein: %v %+v", err, g2)
	}
	if _, err := store.CreateFeatureGrant("user", user, "In valid", "root"); err != ErrFeatureValidation {
		t.Fatalf("ungültiger Name: %v", err)
	}
	if _, err := store.CreateFeatureGrant("team", user, "a.b", "root"); err != ErrFeatureValidation {
		t.Fatalf("ungültiger Typ: %v", err)
	}
	if ok, _ := store.HasFeature(user, "ingest.schedule.create"); !ok {
		t.Fatal("direkte Vergabe wirkt nicht")
	}
	if ok, _ := store.HasFeature(user, "ingest.job.control"); ok {
		t.Fatal("Vergabe darf nicht auf andere Rechte durchschlagen")
	}
	if ok, _ := store.HasFeature(other, "ingest.schedule.create"); ok {
		t.Fatal("Vergabe an einen anderen Nutzer")
	}
	// Gruppe
	if _, err := database.Exec(`INSERT INTO groups (id, name, created_by) VALUES ($1,$1,'t')`, group); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateFeatureGrant("group", group, "review.*", "root"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := store.HasFeature(other, "review.work"); ok {
		t.Fatal("Nicht-Mitglied")
	}
	if _, err := database.Exec(`INSERT INTO users (id, username, password_hash) VALUES ($1, $2, 'x')`, mustNewID(t), other); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = database.Exec(`DELETE FROM users WHERE username = $1`, other) })
	if _, err := database.Exec(`INSERT INTO group_members (group_id, username) VALUES ($1,$2)`, group, other); err != nil {
		t.Fatal(err)
	}
	if ok, _ := store.HasFeature(other, "review.work"); !ok {
		t.Fatal("Gruppenvergabe wirkt nicht")
	}
	// Globales configure deckt alles ab
	if _, err := store.Create(admin, "", AnyNode, VerbConfigure); err != nil {
		t.Fatal(err)
	}
	if ok, _ := store.HasFeature(admin, "irgendein.recht"); !ok {
		t.Fatal("configure muss alle Funktionsrechte abdecken")
	}
	pats, all, err := store.FeaturePatterns(admin)
	if err != nil || !all || pats != nil {
		t.Fatalf("FeaturePatterns admin: %v %v %v", pats, all, err)
	}
	// Widerruf
	if err := store.DeleteFeatureGrant(g1.ID); err != nil {
		t.Fatal(err)
	}
	if ok, _ := store.HasFeature(user, "ingest.schedule.create"); ok {
		t.Fatal("Widerruf wirkt nicht")
	}
	if err := store.DeleteFeatureGrant(g1.ID); err != ErrFeatureNotFound {
		t.Fatalf("zweiter Widerruf: %v", err)
	}
}

// Audit H7: gemerkte Entscheidungen verfallen nach der TTL, und jede lokale Änderung verwirft sie sofort (Entzug nie verzögert).
func TestDecisionCacheTTLAndInvalidate(t *testing.T) {
	now := time.Unix(1000, 0)
	c := newDecisionCache()
	c.ttl = 2 * time.Second
	c.now = func() time.Time { return now }
	k := decisionKey{kind: 'g', subject: "anna", id: "n1", verb: VerbOperate}
	if _, ok := c.get(k); ok {
		t.Fatal("leer")
	}
	c.put(k, true)
	if a, ok := c.get(k); !ok || !a {
		t.Fatal("Treffer erwartet")
	}
	now = now.Add(2 * time.Second)
	if _, ok := c.get(k); ok {
		t.Fatal("nach der TTL verfallen")
	}
	c.put(k, true)
	c.clear()
	if _, ok := c.get(k); ok {
		t.Fatal("nach clear weg")
	}
	c.ttl = 0
	c.put(k, true)
	if _, ok := c.get(k); ok {
		t.Fatal("TTL 0 = aus")
	}
}

// Audit H7 mit echter Datenbank: Entzug über den Store wirkt sofort (kein Warten auf die TTL), Fremdänderung direkt in der Tabelle erst nach Ablauf.
func TestCheckCacheRevocationIsImmediate(t *testing.T) {
	database := testDB(t)
	store := NewStore(database)
	store.cache.ttl = time.Hour // nur Invalidierung darf den Entzug sichtbar machen
	subject := "test-h7-" + mustNewID(t)
	t.Cleanup(func() { _, _ = database.Exec(`DELETE FROM role_bindings WHERE subject = $1`, subject) })

	b, err := store.Create(subject, "", "inst-h7", VerbOperate)
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := store.Check(subject, "inst-h7", VerbOperate); !ok {
		t.Fatal("Zugriff erwartet")
	}
	if ok, _ := store.Check(subject, "inst-h7", VerbOperate); !ok {
		t.Fatal("zweiter Aufruf (aus dem Cache) erwartet Zugriff")
	}
	if err := store.Delete(b.ID); err != nil {
		t.Fatal(err)
	}
	if ok, _ := store.Check(subject, "inst-h7", VerbOperate); ok {
		t.Fatal("Entzug muss sofort wirken")
	}
	// Neue Bindung wird ebenfalls sofort sichtbar (nicht erst nach TTL).
	if _, err := store.Create(subject, "", "inst-h7", VerbOperate); err != nil {
		t.Fatal(err)
	}
	if ok, _ := store.Check(subject, "inst-h7", VerbOperate); !ok {
		t.Fatal("neue Bindung muss sofort wirken")
	}
	// Änderung an der Tabelle ohne Store (anderer Orchestrator): erst nach TTL sichtbar.
	if _, err := database.Exec(`DELETE FROM role_bindings WHERE subject = $1`, subject); err != nil {
		t.Fatal(err)
	}
	if ok, _ := store.Check(subject, "inst-h7", VerbOperate); !ok {
		t.Fatal("Fremdänderung bleibt bis zum Ablauf der TTL gemerkt")
	}
	store.cache.ttl = 0
	if ok, _ := store.Check(subject, "inst-h7", VerbOperate); ok {
		t.Fatal("ohne Cache sofort sichtbar")
	}
}
