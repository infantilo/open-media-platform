package graph

import (
	"context"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/db"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/is05"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
)

func TestSQLMemory(t *testing.T) {
	database := dbtest.Open(t)
	if _, err := database.Exec(`DROP TABLE IF EXISTS graph_connections`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`DELETE FROM schema_migrations WHERE version LIKE '0065%'`); err != nil {
		t.Logf("noch keine Migrationen: %v", err)
	}
	if err := db.Migrate(database); err != nil {
		t.Fatal(err)
	}
	m := SQLMemory{DB: database}
	a := Remembered{ReceiverInstance: "ir", ReceiverPort: "R1", SenderInstance: "is", SenderPort: "S1"}
	b := a
	b.SenderPort = "S2"
	for _, r := range []Remembered{a, b} {
		if err := m.Remember(r); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := m.List(); err != nil || len(got) != 1 || got[0] != b {
		t.Fatalf("%+v %v", got, err)
	}
	if err := m.Forget("ir", "R1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.List(); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

type mapMemory map[portKey]Remembered

func (m mapMemory) Remember(r Remembered) error { m[r.key()] = r; return nil }
func (m mapMemory) Forget(i, p string) error    { delete(m, portKey{i, p}); return nil }
func (m mapMemory) List() ([]Remembered, error) {
	var out []Remembered
	for _, r := range m {
		out = append(out, r)
	}
	return out, nil
}

func TestRememberForgetAndRestore(t *testing.T) {
	old := restorePoll
	restorePoll = 5 * time.Millisecond
	defer func() { restorePoll = old }()
	// Wie nach einem Neustart: dieselben Instanzen und Portnamen, aber neu gewürfelte IDs.
	views := func(gen string) []registry.NodeView {
		return []registry.NodeView{
			{ID: "n-src" + gen, InstanceID: "i-src", APIBaseURL: "http://a", Senders: []registry.SenderView{{ID: "s1" + gen, Label: "S1"}, {ID: "s2" + gen, Label: "S2"}}},
			{ID: "n-view" + gen, InstanceID: "i-view", APIBaseURL: "http://b", Receivers: []registry.ReceiverView{{ID: "r1" + gen, Label: "R1"}}},
			{ID: "n-ext", APIBaseURL: "http://c", Receivers: []registry.ReceiverView{{ID: "r-ext", Label: "X"}}},
		}
	}
	client, mem, ctx := newFakeIS05Client(), mapMemory{}, context.Background()
	service := func(gen string) *Service {
		s := NewService(fakeNodeLister{views(gen)}, client, nil, nil)
		s.SetMemory(mem)
		return s
	}
	before := service("")
	if err := before.Connect(ctx, "s1", "r1"); err != nil {
		t.Fatal(err)
	}
	if err := before.Connect(ctx, "s2", "r-ext"); err != nil { // ohne Instanz: nicht merken
		t.Fatal(err)
	}
	want := Remembered{ReceiverInstance: "i-view", ReceiverPort: "R1", SenderInstance: "i-src", SenderPort: "S1"}
	if len(mem) != 1 || mem[want.key()] != want {
		t.Fatalf("%+v", mem)
	}
	after := service("-neu")
	wanted := after.Recall([]string{"i-view"})
	if len(wanted) != 1 || len(after.Recall([]string{"anders"})) != 0 {
		t.Fatalf("recall %+v", wanted)
	}
	set := func(sender *string) {
		client.active["r1-neu"] = is05.ActiveResource{SenderID: sender, MasterEnable: sender != nil}
	}
	run := func(w []Remembered, override bool) (string, int) {
		c, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		missing := after.Restore(c, w, override)
		if id := client.active["r1-neu"].SenderID; id != nil {
			return *id, missing
		}
		return "", missing
	}
	set(nil)
	if got, missing := run(wanted, false); got != "s1-neu" || missing != 0 {
		t.Fatalf("fehlende Verbindung: %q %d", got, missing)
	}
	set(strPtr("s2-neu"))
	if got, _ := run(wanted, false); got != "s2-neu" {
		t.Fatalf("laufender Node darf nicht umgeschaltet werden: %q", got)
	}
	if got, _ := run(wanted, true); got != "s1-neu" {
		t.Fatalf("frisch gestartet: gemerkter Stand gilt: %q", got)
	}
	if err := after.Disconnect(ctx, "r1-neu"); err != nil {
		t.Fatal(err)
	}
	set(nil)
	if got, _ := run(wanted, false); got != "" || len(mem) != 0 {
		t.Fatalf("getrennt bleibt getrennt: %q %+v", got, mem)
	}
	// neue Instanz (Stoppen + Starten): alter Eintrag passt nicht mehr
	stale := []Remembered{{ReceiverInstance: "i-alt", ReceiverPort: "R1", SenderInstance: "i-src", SenderPort: "S1"}}
	if got, missing := run(stale, true); got != "" || missing != 1 {
		t.Fatalf("alte Instanz: %q %d", got, missing)
	}
}
