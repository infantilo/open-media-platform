package federation

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/alertsink"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/dbtest"
)

type site struct {
	p   *Peering
	url string
}

// newSite baut eine Anlage mit eigenem Datenbankschema und echtem Partner-Port.
func newSite(t *testing.T, db *sql.DB, dir string) site {
	t.Helper()
	ctx := context.Background()
	if _, err := db.Exec(schemaV1 + schemaV2 + schemaV3 + schemaV4 + schemaV5 + schemaV6 + schemaV7); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "https://" + ln.Addr().String()
	p, err := NewPeering(ctx, Config{Listen: "x", URLs: []string{url}, CertFile: filepath.Join(dir, "c"), KeyFile: filepath.Join(dir, "k")}, NewStore(db))
	if err != nil {
		t.Fatal(err)
	}
	srv := p.Server()
	go func() { _ = srv.ServeTLS(ln, "", "") }()
	t.Cleanup(func() { _ = srv.Close() })
	return site{p: p, url: url}
}

// schemaDB legt je Anlage ein eigenes Schema in der Testdatenbank an.
func schemaDB(t *testing.T, name string) *sql.DB {
	t.Helper()
	db := dbtest.Open(t)
	db.SetMaxOpenConns(1) // search_path gilt je Sitzung
	if _, err := db.Exec(`DROP SCHEMA IF EXISTS ` + name + ` CASCADE; CREATE SCHEMA ` + name + `; SET search_path TO ` + name); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestPairingAndRejection(t *testing.T) {
	ctx := context.Background()
	a := newSite(t, schemaDB(t, "site_a"), t.TempDir())
	b := newSite(t, schemaDB(t, "site_b"), t.TempDir())

	code, _, err := a.p.Invite(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	onB, err := b.p.Accept(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.p.Accept(ctx, code); err == nil {
		t.Fatal("Einladung ließ sich zweimal einlösen")
	}
	list, _ := a.p.st.Partners(ctx)
	if len(list) != 1 || list[0].Fingerprint != b.p.fp || onB.Fingerprint != a.p.fp || list[0].Active() {
		t.Fatalf("nach der Kopplung: %+v %+v", list, onB)
	}
	onA := list[0]
	if err := a.p.st.Confirm(ctx, onA.ID, a.p.fp); err == nil {
		t.Fatal("falscher Fingerabdruck bestätigt")
	}
	if err := a.p.st.Confirm(ctx, onA.ID, b.p.fp); err != nil {
		t.Fatal(err)
	}
	b.p.Contact(ctx)
	if got, _ := b.p.st.Partner(ctx, onB.ID); got.Active() || !got.RemoteConfirmed {
		t.Fatalf("einseitig bestätigt darf nicht aktiv sein: %+v", got)
	}
	if err := b.p.st.Confirm(ctx, onB.ID, a.p.fp); err != nil {
		t.Fatal(err)
	}
	b.p.Contact(ctx) // nur B erreicht A: das genügt
	gotA, _ := a.p.st.Partner(ctx, onA.ID)
	gotB, _ := b.p.st.Partner(ctx, onB.ID)
	if !gotA.Active() || !gotB.Active() || gotB.LastContact == nil {
		t.Fatalf("beide aktiv erwartet: %+v %+v", gotA, gotB)
	}

	// Fremdes Zertifikat, /api/v1/ und abgelaufenes Zertifikat.
	other, _, err := LoadOrCreateCert(filepath.Join(t.TempDir(), "c"), filepath.Join(t.TempDir(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	do := func(tc *http.Client, path string) int {
		res, err := tc.Post(a.url+path, "application/json", http.NoBody)
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	stranger := &http.Client{Transport: &http.Transport{TLSClientConfig: clientTLS(other, a.p.fp)}, Timeout: 5 * time.Second}
	if got := do(stranger, "/federation/v1/hello"); got != http.StatusForbidden {
		t.Errorf("fremdes Zertifikat: %d", got)
	}
	partner := &http.Client{Transport: &http.Transport{TLSClientConfig: clientTLS(b.p.cert, a.p.fp)}, Timeout: 5 * time.Second}
	for _, path := range []string{"/api/v1/federation/partners", "/api/v1/auth/login", "/"} {
		if got := do(partner, path); got != http.StatusNotFound {
			t.Errorf("%s am Partner-Port: %d", path, got)
		}
	}
	a.p.now = func() time.Time { return time.Now().AddDate(3, 0, 0) }
	if _, err := b.p.post(ctx, []string{a.url}, []string{a.p.fp}, "/federation/v1/hello", Hello{}, &Hello{}); err == nil {
		t.Error("abgelaufenes Zertifikat angenommen")
	}
	a.p.now = time.Now
	// Falscher Pin auf der rufenden Seite: keine Verbindung.
	if _, err := b.p.post(ctx, []string{a.url}, []string{b.p.fp}, "/federation/v1/hello", Hello{}, &Hello{}); err == nil {
		t.Error("anderes Zertifikat der Gegenstelle angenommen")
	}

	// Widerruf wirkt sofort und ohne Zutun der Gegenseite.
	if err := a.p.st.Revoke(ctx, onA.ID); err != nil {
		t.Fatal(err)
	}
	if got := do(partner, "/federation/v1/hello"); got != http.StatusForbidden {
		t.Errorf("widerrufener Partner: %d", got)
	}
	b.p.Contact(ctx)
	if got, _ := b.p.st.Partner(ctx, onB.ID); got.LastError == "" {
		t.Error("Fehler nicht vermerkt")
	}
}

func TestCertificateRotationAndForeignNodeCert(t *testing.T) {
	ctx := context.Background()
	db := schemaDB(t, "site_rot_a")
	dirA := t.TempDir()
	a := newSite(t, db, dirA)
	b := newSite(t, schemaDB(t, "site_rot_b"), t.TempDir())
	code, _, _ := a.p.Invite(ctx, "admin")
	onB, err := b.p.Accept(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	onA := func() Partner { l, _ := a.p.st.Partners(ctx); return l[0] }
	_ = a.p.st.Confirm(ctx, onA().ID, b.p.fp)
	_ = b.p.st.Confirm(ctx, onB.ID, a.p.fp)

	// A kündigt ein neues Zertifikat an; B merkt es sich.
	nc, nk := filepath.Join(dirA, "nc"), filepath.Join(dirA, "nk")
	if err := createCert(nc, nk, time.Now()); err != nil {
		t.Fatal(err)
	}
	cfg := a.p.cfg
	cfg.NextCertFile, cfg.NextKeyFile = nc, nk
	announcing, err := NewPeering(ctx, cfg, a.p.st)
	if err != nil {
		t.Fatal(err)
	}
	announcing.Contact(ctx)
	// A ruft B nur, wenn B Adressen nennt.
	got, _ := b.p.st.Partner(ctx, onB.ID)
	if got.NextFingerprint != announcing.next || got.Fingerprint != a.p.fp {
		t.Fatalf("Ankündigung fehlt: %+v", got)
	}
	// Danach tauscht A die Dateien.
	cfg = a.p.cfg
	cfg.CertFile, cfg.KeyFile = nc, nk
	rotated, err := NewPeering(ctx, cfg, a.p.st)
	if err != nil {
		t.Fatal(err)
	}
	rotated.Contact(ctx)
	if got, _ = b.p.st.Partner(ctx, onB.ID); got.Fingerprint != rotated.fp || got.NextFingerprint != "" || !got.Active() {
		t.Fatalf("nach dem Wechsel: %+v", got)
	}
	// Ein Rechner mit eigenem Zertifikat startet den Zugang nicht.
	cfg.CertFile, cfg.KeyFile = filepath.Join(t.TempDir(), "c"), filepath.Join(t.TempDir(), "k")
	if _, err := NewPeering(ctx, cfg, a.p.st); err == nil {
		t.Fatal("fremdes Zertifikat eines Cluster-Rechners angenommen")
	}
}

type fakeOutputs map[string]OutputRef

func (f fakeOutputs) List() ([]OutputRef, error) { return nil, nil }
func (f fakeOutputs) Resolve(wf, out string) (OutputRef, bool) {
	r, ok := f[wf+"/"+out]
	return r, ok
}

func TestSyncOffers(t *testing.T) {
	ctx := context.Background()
	dbA := schemaDB(t, "site_sync_a")
	a := newSite(t, dbA, t.TempDir())
	b := newSite(t, schemaDB(t, "site_sync_b"), t.TempDir())
	a.p.outputs = fakeOutputs{
		"geheimer-workflow/PGM":    {Media: []string{"video", "audio"}, Format: "1080p25", Available: true, WorkflowName: "Regie intern"},
		"geheimer-workflow/Privat": {Media: []string{"video"}, Available: true},
	}
	b.p.cfg.URLs = nil // nur B erreicht A
	code, _, _ := a.p.Invite(ctx, "admin")
	onB, err := b.p.Accept(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := a.p.st.Partners(ctx)
	onA := list[0]
	offer, err := a.p.st.SaveOffer(ctx, LocalOffer{Name: "Programm", WorkflowID: "geheimer-workflow", Output: "PGM", Partners: []string{onA.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.p.st.SaveOffer(ctx, LocalOffer{Name: "Niemandem", WorkflowID: "geheimer-workflow", Output: "Privat"}); err != nil {
		t.Fatal(err)
	}
	offers := func() []Offer {
		st, _ := b.p.st.PeerState(ctx, onB.ID)
		if st.Doc == nil {
			return nil
		}
		return st.Doc.Offers
	}
	_ = a.p.st.Confirm(ctx, onA.ID, b.p.fp)
	b.p.Contact(ctx)
	if got := offers(); len(got) != 0 {
		t.Fatalf("vor beidseitiger Bestätigung gesehen: %+v", got)
	}
	_ = b.p.st.Confirm(ctx, onB.ID, a.p.fp)
	b.p.Contact(ctx)
	b.p.Contact(ctx)
	got := offers()
	if len(got) != 1 || got[0].ID != offer.ID || got[0].Name != "Programm" || !got[0].Available {
		t.Fatalf("Angebot: %+v", got)
	}
	st, _ := b.p.st.PeerState(ctx, onB.ID)
	raw, _ := json.Marshal(st.Doc)
	for _, secret := range []string{"geheimer-workflow", "Regie intern", "PGM", "Privat", "Niemandem"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("%q steht im Dokument: %s", secret, raw)
		}
	}
	// Unveränderter Inhalt: gleiche Revision; Änderung erhöht sie.
	rev := st.Revision
	b.p.Contact(ctx)
	if st, _ = b.p.st.PeerState(ctx, onB.ID); st.Revision != rev {
		t.Fatalf("Revision ohne Änderung: %d %d", rev, st.Revision)
	}
	offer.Name = "Programm Nord"
	if _, err := a.p.st.SaveOffer(ctx, offer); err != nil {
		t.Fatal(err)
	}
	b.p.Contact(ctx)
	if st, _ = b.p.st.PeerState(ctx, onB.ID); st.Revision <= rev || offers()[0].Name != "Programm Nord" {
		t.Fatalf("Änderung nicht angekommen: %+v", st.Doc)
	}
	// Wiederherstellung bei A: kleinere Revision wird nicht übernommen, erst nach Bestätigung.
	if _, err := dbA.Exec(`UPDATE federation_peers SET own_rev=0, own_hash=''`); err != nil {
		t.Fatal(err)
	}
	b.p.Contact(ctx)
	st, _ = b.p.st.PeerState(ctx, onB.ID)
	if st.Verdict != VerdictRestored || st.Pending == nil || len(st.Doc.Offers) != 1 {
		t.Fatalf("Wiederherstellung: %s %+v", st.Verdict, st)
	}
	if err := b.p.st.AcceptState(ctx, onB.ID); err != nil {
		t.Fatal(err)
	}
	b.p.Contact(ctx)
	if st, _ = b.p.st.PeerState(ctx, onB.ID); st.Verdict != VerdictOK {
		t.Fatalf("nach Bestätigung: %s", st.Verdict)
	}
	// Trennung: A nicht erreichbar, der letzte Stand bleibt.
	_ = a.p.st.Revoke(ctx, onA.ID)
	b.p.Contact(ctx)
	if len(offers()) != 1 {
		t.Fatal("letzter Stand verworfen")
	}
}

func TestBookingAndApproval(t *testing.T) {
	ctx := context.Background()
	a := newSite(t, schemaDB(t, "site_book_a"), t.TempDir())
	b := newSite(t, schemaDB(t, "site_book_b"), t.TempDir())
	a.p.outputs = fakeOutputs{"w/PGM": {Media: []string{"video"}, Available: true}}
	b.p.cfg.URLs = nil
	code, _, _ := a.p.Invite(ctx, "admin")
	onB, err := b.p.Accept(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := a.p.st.Partners(ctx)
	onA := list[0]
	_ = a.p.st.Confirm(ctx, onA.ID, b.p.fp)
	_ = b.p.st.Confirm(ctx, onB.ID, a.p.fp)
	offer, err := a.p.st.SaveOffer(ctx, LocalOffer{Name: "Programm", WorkflowID: "w", Output: "PGM", Partners: []string{onA.ID}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	req := func(id string) Booking {
		return Booking{ID: id, OfferIDs: []string{offer.ID}, From: now.Add(time.Hour), To: now.Add(2 * time.Hour), Transport: "srt"}
	}
	for _, id := range []string{"eins", "zwei"} {
		if err := b.p.st.CreateBooking(ctx, onB.ID, req(id)); err != nil {
			t.Fatal(err)
		}
	}
	state := func(s site, id string) State {
		t.Helper()
		views, err := s.p.st.BookingViews(ctx, now)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range views {
			if v.ID == id {
				if len(v.Offers) != 1 || v.Offers[0] != "Programm" {
					t.Fatalf("Angebotsname: %+v", v)
				}
				return v.State
			}
		}
		return ""
	}
	round := func() { b.p.Contact(ctx) }
	round()
	if state(a, "eins") != StateRequested || state(b, "eins") != StateRequested {
		t.Fatalf("angefragt: %s %s", state(a, "eins"), state(b, "eins"))
	}
	pa := func() Partner { p, _ := a.p.st.Partner(ctx, onA.ID); return p }
	accept := func(id string) error {
		return a.p.st.Decide(ctx, pa(), req(id), Decision{BookingID: id, Accepted: true}, "chef", now)
	}
	if err := accept("eins"); err == nil {
		t.Fatal("Zusage an einen Partner, der nur sehen darf")
	}
	_ = a.p.st.SetLevel(ctx, onA.ID, LevelBook)
	if err := accept("eins"); err != nil {
		t.Fatal(err)
	}
	if err := accept("eins"); err != nil { // Wiederholung legt nichts doppelt an
		t.Fatal(err)
	}
	if err := accept("zwei"); err == nil {
		t.Fatal("Höchstzahl überschritten")
	}
	if err := a.p.st.Decide(ctx, pa(), req("zwei"), Decision{Reason: "belegt"}, "chef", now); err != nil {
		t.Fatal(err)
	}
	round()
	round()
	for _, s := range []site{a, b} {
		if state(s, "eins") != StateAccepted || state(s, "zwei") != StateRejected {
			t.Fatalf("Zusage/Absage: %s %s", state(s, "eins"), state(s, "zwei"))
		}
	}
	// Storno des Abnehmers gibt den Platz frei.
	if err := b.p.st.CancelBooking(ctx, onB.ID, "eins"); err != nil {
		t.Fatal(err)
	}
	round()
	if state(a, "eins") != StateCancelled || state(b, "eins") != StateCancelled {
		t.Fatalf("storniert: %s %s", state(a, "eins"), state(b, "eins"))
	}
	// Ohne Rückfrage, nur wenn das Angebot es erlaubt.
	offer.AutoApprove = true
	offer.MaxBookings = 5
	if _, err := a.p.st.SaveOffer(ctx, offer); err != nil {
		t.Fatal(err)
	}
	_ = b.p.st.CreateBooking(ctx, onB.ID, req("drei"))
	round()
	round()
	if state(b, "drei") != StateAccepted {
		t.Fatalf("Zusage ohne Rückfrage: %s", state(b, "drei"))
	}
}

type fakeLinks struct {
	p        *Peering
	specs    []LinkSpec
	envs     []map[string]string
	removed  int
	state    string
	prove    error
	programs []string
}

func (f *fakeLinks) Create(ctx context.Context, s LinkSpec) (string, error) {
	f.specs = append(f.specs, s)
	f.envs = append(f.envs, f.p.LinkEnv(ctx, strings.TrimPrefix(s.Description, LinkDescription)))
	return "wf-" + s.Role, nil
}
func (f *fakeLinks) Remove(context.Context, string) error { f.removed++; return nil }
func (f *fakeLinks) State(context.Context, string) string { return f.state }
func (f *fakeLinks) ReturnSources(context.Context) ([]ReturnSource, error) {
	return []ReturnSource{{WorkflowID: "mix", Output: "N-1"}}, nil
}
func (f *fakeLinks) ProveReturn(_ context.Context, _ SourceRef, programs []string) error {
	f.programs = programs
	return f.prove
}

func TestLinkBuildAndTeardown(t *testing.T) {
	ctx := context.Background()
	dbA, dbB := schemaDB(t, "site_link_a"), schemaDB(t, "site_link_b")
	a := newSite(t, dbA, t.TempDir())
	b := newSite(t, dbB, t.TempDir())
	a.p.outputs = fakeOutputs{"w/PGM": {Media: []string{"video"}, Available: true}}
	la, lb := &fakeLinks{p: a.p, state: EndRunning}, &fakeLinks{p: b.p, state: EndRunning}
	a.p.wf, b.p.wf = la, lb
	net := netip.MustParsePrefix("10.1.0.0/16")
	a.p.links = LinkConfig{Nets: []netip.Prefix{net}, SecretsDir: t.TempDir()}
	b.p.links = LinkConfig{MediaHost: "10.1.2.3", PortFrom: 9710, PortTo: 9711, SecretsDir: t.TempDir()}
	b.p.cfg.URLs = nil // nur B erreicht A
	code, _, _ := a.p.Invite(ctx, "admin")
	onB, err := b.p.Accept(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := a.p.st.Partners(ctx)
	onA := list[0]
	_ = a.p.st.Confirm(ctx, onA.ID, b.p.fp)
	_ = b.p.st.Confirm(ctx, onB.ID, a.p.fp)
	_ = a.p.st.SetLevel(ctx, onA.ID, LevelBook)
	offer, err := a.p.st.SaveOffer(ctx, LocalOffer{Name: "Programm", WorkflowID: "w", Output: "PGM", Partners: []string{onA.ID}, AutoApprove: true, MaxBitrateKbps: 4000})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	booking := Booking{ID: "live", OfferIDs: []string{offer.ID}, From: now.Add(time.Minute), To: now.Add(time.Hour), Transport: "srt"}
	if err := b.p.st.CreateBooking(ctx, onB.ID, booking); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		b.p.Contact(ctx)
		b.p.Reconcile(ctx)
		a.p.Reconcile(ctx)
	}
	if len(la.specs) != 1 || len(lb.specs) != 1 {
		t.Fatalf("Workflows: Sender %v, Empfänger %v", la.specs, lb.specs)
	}
	if la.specs[0].Role != RoleSender || la.specs[0].SourceWorkflow != "w" || la.specs[0].SourceOutput != "PGM" || lb.specs[0].Role != RoleReceiver {
		t.Fatalf("Spezifikation: %+v %+v", la.specs[0], lb.specs[0])
	}
	send, recv := la.envs[0], lb.envs[0]
	if send["OMP_CONTRIB_URI"] != "srt://10.1.2.3:9710" || send["OMP_CONTRIB_MODE"] != "caller" || send["OMP_CONTRIB_VIDEO_BITRATE_KBPS"] != "4000" || recv["OMP_CONTRIB_URI"] != "srt://:9710" || recv["OMP_CONTRIB_MODE"] != "listener" {
		t.Fatalf("Umgebung: %v %v", send, recv)
	}
	read := func(env map[string]string) string {
		x, err := os.ReadFile(env["OMP_CONTRIB_PASSPHRASE_FILE"])
		if err != nil {
			t.Fatal(err)
		}
		info, _ := os.Stat(env["OMP_CONTRIB_PASSPHRASE_FILE"])
		if info.Mode().Perm() != 0o600 {
			t.Errorf("Rechte der Passphrase-Datei: %v", info.Mode())
		}
		return string(x)
	}
	secret := read(send)
	if secret != read(recv) || len(secret) < 24 {
		t.Fatal("Passphrasen verschieden oder zu kurz")
	}
	// Die Passphrase steht in keiner Tabelle.
	for _, db := range []*sql.DB{dbA, dbB} {
		for _, table := range []string{"federation_links", "federation_peers", "federation_decisions", "federation_bookings"} {
			var n int
			if err := db.QueryRow(`SELECT count(*) FROM `+table+` x WHERE to_jsonb(x)::text LIKE '%' || $1 || '%'`, secret).Scan(&n); err != nil || n != 0 {
				t.Errorf("%s enthält die Passphrase (%d, %v)", table, n, err)
			}
		}
	}
	b.p.Contact(ctx)
	views, _ := a.p.st.BookingViews(ctx, now)
	if len(views) != 1 || views[0].State != StateRunning {
		t.Fatalf("Zustand: %+v", views)
	}
	// Nicht erreichbarer Partner: die Strecke bleibt.
	a.p.now = func() time.Time { return now.Add(30 * time.Minute) }
	a.p.Reconcile(ctx)
	if la.removed != 0 {
		t.Fatal("laufende Strecke abgebaut")
	}
	// Ende plus Nachlauf: beide Seiten räumen auf.
	a.p.now = func() time.Time { return now.Add(time.Hour + linkGrace + time.Second) }
	b.p.now = a.p.now
	a.p.Reconcile(ctx)
	b.p.Reconcile(ctx)
	if la.removed != 1 || lb.removed != 1 {
		t.Fatalf("Abbau: %d %d", la.removed, lb.removed)
	}
	if _, err := os.Stat(send["OMP_CONTRIB_PASSPHRASE_FILE"]); err == nil {
		t.Fatal("Passphrase-Datei blieb liegen")
	}
}

func TestMediaAddressCheck(t *testing.T) {
	c := LinkConfig{Nets: []netip.Prefix{netip.MustParsePrefix("10.1.0.0/16")}}
	if err := c.checkMediaURI("srt://10.1.9.9:9710"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"srt://127.0.0.1:9710", "srt://10.2.0.1:9710", "srt://intern.example:9710", "srt://10.1.0.1:22", "udp://10.1.0.1:9710", "srt://10.1.0.1:9710?passphrase=x", "srt://[::1]:9710"} {
		if err := c.checkMediaURI(bad); err == nil {
			t.Errorf("%s angenommen", bad)
		}
	}
	if (LinkConfig{}).checkMediaURI("srt://10.1.9.9:9710") == nil {
		t.Error("ohne Netze angenommen")
	}
}

func TestAlarmsOnceAndRecovered(t *testing.T) {
	ctx := context.Background()
	a := newSite(t, schemaDB(t, "site_alarm_a"), t.TempDir())
	b := newSite(t, schemaDB(t, "site_alarm_b"), t.TempDir())
	code, _, _ := a.p.Invite(ctx, "admin")
	onB, err := b.p.Accept(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := a.p.st.Partners(ctx)
	_ = a.p.st.Confirm(ctx, list[0].ID, b.p.fp)
	_ = b.p.st.Confirm(ctx, onB.ID, a.p.fp)
	for range 2 {
		b.p.Contact(ctx)
		a.p.Contact(ctx)
	}
	var got []string
	b.p.alert = func(al alertsink.Alert) { got = append(got, al.Kind) }
	now := time.Now()
	b.p.now = func() time.Time { return now }
	b.p.Watch(ctx)
	if len(got) != 0 {
		t.Fatalf("Fehlalarm: %v", got)
	}
	b.p.now = func() time.Time { return now.Add(5 * time.Minute) }
	b.p.Watch(ctx)
	b.p.Watch(ctx)
	if len(got) != 1 || got[0] != KindUnreachable {
		t.Fatalf("genau ein Alarm erwartet: %v", got)
	}
	b.p.now = func() time.Time { return now }
	b.p.Watch(ctx)
	if len(got) != 2 || got[1] != KindRecovered {
		t.Fatalf("Entwarnung erwartet: %v", got)
	}
}

func TestMaterialHandoverResumeAndTally(t *testing.T) {
	ctx := context.Background()
	a := newSite(t, schemaDB(t, "site_mat_a"), t.TempDir())
	b := newSite(t, schemaDB(t, "site_mat_b"), t.TempDir())
	code, _, _ := a.p.Invite(ctx, "admin")
	onB, err := b.p.Accept(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := a.p.st.Partners(ctx)
	onA := list[0]
	_ = a.p.st.Confirm(ctx, onA.ID, b.p.fp)
	_ = b.p.st.Confirm(ctx, onB.ID, a.p.fp)
	outbox, inbox := t.TempDir(), t.TempDir()
	a.p.material = MaterialConfig{Outbox: outbox, MBps: 1000}
	b.p.material = MaterialConfig{Inbox: inbox, MBps: 1000}
	data := bytes.Repeat([]byte("0123456789abcdef"), 200_000) // 3,2 MB
	if err := os.WriteFile(filepath.Join(outbox, "beitrag.mxf"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(t.TempDir(), "geheim")
	_ = os.WriteFile(secret, []byte("x"), 0o600)
	_ = os.Symlink(secret, filepath.Join(outbox, "verweis"))
	b.p.Contact(ctx)
	a.p.Contact(ctx)
	b.p.Contact(ctx)
	for _, bad := range []string{"verweis", "../geheim", ".versteckt", "fehlt"} {
		if _, err := a.p.HandOver(ctx, onA.ID, bad); err == nil {
			t.Errorf("%q übergeben", bad)
		}
	}
	m, err := a.p.HandOver(ctx, onA.ID, "beitrag.mxf")
	if err != nil {
		t.Fatal(err)
	}
	wait := func(what string, ok func() bool) {
		t.Helper()
		for range 200 {
			if ok() {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatal("Zeitüberschreitung: " + what)
	}
	wait("Prüfsumme", func() bool { h, _ := a.p.st.handed(ctx, onA.ID); return len(h) == 1 && h[0].SHA256 != "" })
	b.p.Contact(ctx)
	// Ein abgebrochener Abruf: die erste Hälfte liegt schon da und wird fortgesetzt.
	if err := os.WriteFile(b.p.partFile(onB.ID, m.ID), data[:len(data)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(inbox, "beitrag.mxf"), []byte("schon da"), 0o600)
	if err := b.p.Fetch(ctx, onB.ID, m.ID); err != nil {
		t.Fatal(err)
	}
	b.p.ResumeFetches(ctx)
	wait("Abruf", func() bool {
		got, err := os.ReadFile(filepath.Join(inbox, "beitrag-1.mxf"))
		return err == nil && bytes.Equal(got, data)
	})
	if old, _ := os.ReadFile(filepath.Join(inbox, "beitrag.mxf")); string(old) != "schon da" {
		t.Fatal("vorhandene Datei überschrieben")
	}
	// Zurückgenommen: nicht mehr abrufbar.
	if err := a.p.Withdraw(ctx, onA.ID, m.ID); err != nil {
		t.Fatal(err)
	}
	pa, _ := b.p.st.Partner(ctx, onB.ID)
	if err := b.p.download(ctx, pa, Material{ID: m.ID, Size: 10}, 0, io.Discard); !errors.Is(err, errGone) {
		t.Fatalf("nach Rücknahme: %v", err)
	}

	// Tally: der Wechsel am Empfänger wird erkannt und steht im Dokument.
	on := false
	b.p.onAir = func(context.Context, string) bool { return on }
	if err := b.p.st.putLink(ctx, link{PartnerID: onB.ID, BookingID: "x", Role: RoleReceiver, WorkflowID: "w", URI: "srt://10.0.0.1:9000", State: EndRunning, Ends: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if b.p.CheckTally(ctx) {
		t.Fatal("Wechsel ohne Änderung")
	}
	on = true
	if !b.p.CheckTally(ctx) {
		t.Fatal("Wechsel nicht erkannt")
	}
	if ends, _ := b.p.linkEnds(ctx, onB.ID); len(ends) != 1 || !ends[0].OnAir {
		t.Fatalf("Ende: %+v", ends)
	}
}

func TestLampsOnlyForOwnRunningSenderLink(t *testing.T) {
	ctx := context.Background()
	a := newSite(t, schemaDB(t, "site_lamp_a"), t.TempDir())
	b := newSite(t, schemaDB(t, "site_lamp_b"), t.TempDir())
	a.p.outputs = fakeOutputs{"w/PGM": {Media: []string{"video"}, Available: true}}
	code, _, _ := a.p.Invite(ctx, "admin")
	onB, err := b.p.Accept(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := a.p.st.Partners(ctx)
	onA := list[0]
	_ = a.p.st.Confirm(ctx, onA.ID, b.p.fp)
	_ = b.p.st.Confirm(ctx, onB.ID, a.p.fp)
	_ = a.p.st.SetLevel(ctx, onA.ID, LevelBook)
	offer, err := a.p.st.SaveOffer(ctx, LocalOffer{Name: "P", WorkflowID: "w", Output: "PGM", Partners: []string{onA.ID}, AutoApprove: true})
	if err != nil {
		t.Fatal(err)
	}
	b.p.Contact(ctx)
	a.p.Contact(ctx)
	b.p.Contact(ctx)
	now := time.Now()
	if err := b.p.st.CreateBooking(ctx, onB.ID, Booking{ID: "lamp", OfferIDs: []string{offer.ID}, From: now.Add(time.Minute), To: now.Add(time.Hour), Transport: "srt"}); err != nil {
		t.Fatal(err)
	}
	rx := link{PartnerID: onB.ID, BookingID: "lamp", Role: RoleReceiver, WorkflowID: "r", URI: "srt://10.0.0.1:9000", State: EndRunning, Ends: now.Add(time.Hour), OnAir: true}
	if err := b.p.st.putLink(ctx, rx); err != nil {
		t.Fatal(err)
	}
	if _, err := b.p.st.db.Exec(`UPDATE federation_links SET on_air=true`); err != nil {
		t.Fatal(err)
	}
	b.p.Contact(ctx)
	// Ohne eigene Sende-Strecke leuchtet nichts, was der Partner auch behauptet.
	if on, _ := a.p.LampState(ctx); len(on) != 0 {
		t.Fatalf("ohne Sende-Strecke: %v", on)
	}
	if err := a.p.st.putLink(ctx, link{PartnerID: onA.ID, BookingID: "lamp", Role: RoleSender, WorkflowID: "s", State: EndRunning, Ends: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	on, err := a.p.LampState(ctx)
	if err != nil || len(on["federation-"+onA.ID]) != 1 || on["federation-"+onA.ID][0] != (SourceRef{"w", "PGM"}) {
		t.Fatalf("Leuchten: %v %v", on, err)
	}
	a.p.now = func() time.Time { return now.Add(time.Minute) }
	if on, _ := a.p.LampState(ctx); len(on) != 0 {
		t.Fatalf("schweigender Partner: %v", on)
	}
}

func TestReturnOnlyWithProvenMixMinus(t *testing.T) {
	ctx := context.Background()
	a := newSite(t, schemaDB(t, "site_ret_a"), t.TempDir())
	b := newSite(t, schemaDB(t, "site_ret_b"), t.TempDir())
	a.p.outputs = fakeOutputs{"w/PGM": {Media: []string{"video"}, Available: true}}
	la, lb := &fakeLinks{p: a.p, state: EndRunning}, &fakeLinks{p: b.p, state: EndRunning, prove: errors.New("Partnersignal nicht auf Kanal 3")}
	a.p.wf, b.p.wf = la, lb
	nets := []netip.Prefix{netip.MustParsePrefix("10.1.0.0/16")}
	a.p.links = LinkConfig{Nets: nets, SecretsDir: t.TempDir()}
	b.p.links = LinkConfig{MediaHost: "10.1.2.3", PortFrom: 9710, PortTo: 9712, SecretsDir: t.TempDir()}
	b.p.cfg.URLs = nil
	code, _, _ := a.p.Invite(ctx, "admin")
	onB, err := b.p.Accept(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := a.p.st.Partners(ctx)
	onA := list[0]
	_ = a.p.st.Confirm(ctx, onA.ID, b.p.fp)
	_ = b.p.st.Confirm(ctx, onB.ID, a.p.fp)
	_ = a.p.st.SetLevel(ctx, onA.ID, LevelBook)
	offer, err := a.p.st.SaveOffer(ctx, LocalOffer{Name: "P", WorkflowID: "w", Output: "PGM", Partners: []string{onA.ID}, AutoApprove: true})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := b.p.st.CreateBooking(ctx, onB.ID, Booking{ID: "ret", OfferIDs: []string{offer.ID}, From: now.Add(time.Minute), To: now.Add(time.Hour), Transport: "srt"}); err != nil {
		t.Fatal(err)
	}
	round := func() {
		for range 3 {
			b.p.Contact(ctx)
			b.p.Reconcile(ctx)
			a.p.Reconcile(ctx)
		}
	}
	round()
	if err := b.p.SetReturn(ctx, onB.ID, "ret", SourceRef{"w", "frei"}); err == nil {
		t.Fatal("Ausgang ohne N-1 angenommen")
	}
	if err := b.p.SetReturn(ctx, onB.ID, "ret", SourceRef{"mix", "N-1"}); err != nil {
		t.Fatal(err)
	}
	roles := func(f *fakeLinks) (out []string) {
		for _, s := range f.specs {
			out = append(out, s.Role)
		}
		return
	}
	// Ohne Beleg: keine Rückleitung, auf keiner Seite.
	round()
	if len(la.specs) != 1 || len(lb.specs) != 1 {
		t.Fatalf("ohne Mix-minus: %v %v", roles(la), roles(lb))
	}
	views, _ := b.p.st.BookingViews(ctx, now)
	if views[0].ReturnError == "" || views[0].ReturnState != EndIdle {
		t.Fatalf("Stand: %+v", views[0])
	}
	// Belegt: beide Enden entstehen.
	lb.prove = nil
	round()
	if len(lb.specs) != 2 || lb.specs[1].Role != RoleReturnSend || lb.specs[1].SourceWorkflow != "mix" || len(la.specs) != 2 || la.specs[1].Role != RoleReturnRecv {
		t.Fatalf("Rückweg: %v %v", roles(la), roles(lb))
	}
	if len(lb.programs) != 1 {
		t.Fatalf("geprüft gegen: %v", lb.programs)
	}
	send, recv := lb.envs[1], la.envs[1]
	if send["OMP_CONTRIB_MODE"] != "listener" || send["OMP_CONTRIB_VIDEO_ENABLED"] != "0" || send["OMP_CONTRIB_URI"] != "srt://:9711" || recv["OMP_CONTRIB_URI"] != "srt://10.1.2.3:9711" || recv["OMP_CONTRIB_MODE"] != "caller" {
		t.Fatalf("Umgebung: %v %v", send, recv)
	}
	s1, _ := os.ReadFile(send["OMP_CONTRIB_PASSPHRASE_FILE"])
	s2, _ := os.ReadFile(recv["OMP_CONTRIB_PASSPHRASE_FILE"])
	if len(s1) < 24 || !bytes.Equal(s1, s2) || send["OMP_CONTRIB_PASSPHRASE_FILE"] == lb.envs[0]["OMP_CONTRIB_PASSPHRASE_FILE"] {
		t.Fatal("Passphrase des Rückwegs")
	}
	if b.p.checkReturns(ctx) {
		t.Fatal("belegter Rückweg beanstandet")
	}
	// Verletzt: beide Seiten bauen ab, das Programm bleibt.
	lb.prove = errors.New("Partnersignal liegt auf einem zweiten Kanal")
	if !b.p.checkReturns(ctx) {
		t.Fatal("Verletzung nicht bemerkt")
	}
	round()
	if lb.removed != 1 || la.removed != 1 {
		t.Fatalf("Abbau: %d %d", lb.removed, la.removed)
	}
	views, _ = b.p.st.BookingViews(ctx, now)
	if views[0].ReturnState != EndFault {
		t.Fatalf("Stand nach Verletzung: %+v", views[0])
	}
}
