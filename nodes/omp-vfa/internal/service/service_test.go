package service

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/infantilo/openmediaplatform/nodes/omp-vfa/internal/engine"
	"github.com/infantilo/openmediaplatform/nodes/omp-vfa/internal/orch"
)

// fakeOrch ersetzt den Orchestrator: Knotenliste und ein Bildmischer, der gehorcht (oder nicht).
type fakeOrch struct {
	mu       sync.Mutex
	calls    []string
	auth     string
	program  string
	prefix   string // "level2." = Mischer mit mehreren Ebenen
	deaf     bool   // nimmt Schnitte an, schaltet aber nicht
	noSignal string // Eingang ohne Bild
}

func (f *fakeOrch) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/instances/i1/service-token", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"token": "tok"})
	})
	mux.HandleFunc("GET /api/v1/nodes", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":"camA","label":"Kamera A","online":true,"senders":[{"id":"sA"}]},{"id":"camB","label":"Kamera B","online":true,"senders":[{"id":"ton"},{"id":"sB"}]}]`))
	})
	mux.HandleFunc("GET /api/v1/nodes/vm/params/{p}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.PathValue("p") {
		case f.prefix + "crosspoint.inputs":
			in := []map[string]any{}
			for _, id := range []string{"sB", "sA", "clip"} {
				in = append(in, map[string]any{"senderId": id, "noSignal": id == f.noSignal})
			}
			json.NewEncoder(w).Encode(map[string]any{"value": in})
		case f.prefix + "crosspoint.programInput":
			json.NewEncoder(w).Encode(map[string]any{"value": f.program})
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("GET /api/v1/nodes/am/state", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"state":{"channels":[{"id":"ch1","label":"Mic 1"}]}}`))
	})
	mux.HandleFunc("POST /api/v1/nodes/vm/methods/{m}", func(w http.ResponseWriter, r *http.Request) {
		var a map[string]any
		json.NewDecoder(r.Body).Decode(&a)
		b, _ := json.Marshal(a)
		f.mu.Lock()
		f.calls = append(f.calls, r.PathValue("m")+string(b))
		f.auth = r.Header.Get("Authorization")
		if !f.deaf && r.PathValue("m") == f.prefix+"crosspoint.take" {
			f.program, _ = a["senderId"].(string)
		}
		f.mu.Unlock()
		w.Write([]byte(`{}`))
	})
	return mux
}

func (f *fakeOrch) set(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

func newTestService(t *testing.T) (*Service, *fakeOrch) {
	f := &fakeOrch{}
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	s := New(orch.New(srv.URL, "i1", "secret"), nil, filepath.Join(t.TempDir(), "cfg.json"), Options{ID: "i1", Workflow: "w1"})
	cfg := engine.DefaultConfig()
	cfg.Enabled, cfg.VideoMixer, cfg.AudioMixer, cfg.VideoLevel = true, "vm", "am", 2
	cfg.SpeakHoldMs, cfg.MinShotMs = 0, 0
	cfg.Cameras = []engine.Camera{{ID: "cam-1", Name: "A", NodeID: "camA"}, {ID: "cam-2", Name: "B", NodeID: "camB"}}
	cfg.People = []engine.Person{{ID: "anna", Name: "Anna", Mic: "ch1", Shots: []engine.Shot{{CameraID: "cam-2", CenterX: 0.3, SizePercent: 15}}}}
	if err := s.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	return s, f
}

func (s *Service) syncMixer() {
	n, _ := s.o.Nodes(context.Background())
	s.refreshMixer(context.Background(), s.Config(), n, true)
}

// speak lässt Anna reden und wartet das Ergebnis des Schnitts ab.
func speak(s *Service) {
	s.onLevel([]byte(`{"type":"dsp","channelId":"ch1","inDb":-20,"open":true}`))
	s.onVision(&nats.Msg{Data: []byte(`{"owner":"i1","camera_id":"cam-2","faces":[{"center_x":0.31,"size_percent":15}]}`)})
	s.tick(context.Background(), time.Now())
	time.Sleep(100 * time.Millisecond)
	s.tick(context.Background(), time.Now())
	time.Sleep(200 * time.Millisecond)
}

func TestSpeakerTakesCameraInOneCall(t *testing.T) {
	for _, prefix := range []string{"", "level2."} {
		s, f := newTestService(t)
		f.prefix = prefix
		s.syncMixer()
		speak(s)
		f.set(func() {
			// Ein Aufruf statt select+cut: die Vorschau des Bedieners bleibt stehen.
			if len(f.calls) != 1 || f.calls[0] != prefix+`crosspoint.take{"senderId":"sB"}` || f.auth != "Bearer tok" {
				t.Fatalf("Aufrufe: %v, Auth %q", f.calls, f.auth)
			}
		})
		if st := s.Status(); st["current"] != "cam-2" || st["mode"] != "auto" {
			t.Fatalf("%v %v", st["current"], st["mode"])
		}
	}
}

func TestDeafMixerIsReported(t *testing.T) {
	s, f := newTestService(t)
	f.deaf = true
	s.syncMixer()
	speak(s)
	time.Sleep(takeConfirm)
	st := s.Status()
	if st["current"] != "" || !hasIssue(st, "cut") {
		t.Fatalf("%v %v", st["current"], st["issues"])
	}
}

func TestOperatorIsNotOverruled(t *testing.T) {
	s, f := newTestService(t)
	f.program = "sA"
	s.syncMixer()
	f.set(func() { f.program = "clip" }) // seit der letzten Abfrage startete ein Beitrag
	speak(s)
	f.set(func() {
		if len(f.calls) != 0 {
			t.Fatalf("in den Beitrag geschnitten: %v", f.calls)
		}
	})
	s.syncMixer()
	s.mu.Lock()
	s.eng.Tick(time.Now().Add(3*time.Second), s.snapshot(time.Now()))
	s.mu.Unlock()
	if m := s.Status()["mode"]; m != "paused" {
		t.Fatalf("mode %v", m)
	}
}

func TestCameraWithoutSignalIsDown(t *testing.T) {
	s, f := newTestService(t)
	f.noSignal = "sB"
	s.syncMixer()
	speak(s)
	if len(f.calls) != 0 || !hasIssue(s.Status(), "camera") {
		t.Fatalf("%v %v", f.calls, s.Status()["issues"])
	}
}

func hasIssue(st map[string]any, code string) bool {
	for _, i := range st["issues"].([]Issue) {
		if i.Code == code {
			return true
		}
	}
	return false
}

func TestLevelSources(t *testing.T) {
	s, _ := newTestService(t)
	s.onLevel([]byte(`{"type":"dsp","channelId":"ch1","inDb":-20,"open":false}`))
	s.onLevel([]byte(`{"channelId":"ch1","rms":0.9}`)) // Anzeigepegel darf die Messung vor dem Fader nicht ersetzen
	if l := s.levels["ch1"]; l.db != -20 || l.open {
		t.Fatalf("%+v", l)
	}
	s, _ = newTestService(t)
	s.onLevel([]byte(`{"channelId":"ch2","rms":0.1}`)) // Mischer ohne dsp-Meldung
	if l := s.levels["ch2"]; math.Abs(l.db+20) > 0.01 || !l.open {
		t.Fatalf("%+v", l)
	}
}

// Zwei Studios an einem NATS: gleiche Kamera-Kennungen dürfen sich nicht vermischen, die eigene Erkennung hat Vorrang.
func TestStudiosAreSeparated(t *testing.T) {
	s, _ := newTestService(t)
	s.onVision(&nats.Msg{Data: []byte(`{"owner":"anderes","camera_id":"cam-1","faces":[]}`)})
	if len(s.faces) != 0 {
		t.Fatal("fremde Meldung übernommen")
	}
	s.onHello(&nats.Msg{Data: []byte(`{"id":"a","workflow":"w9"}`)})
	s.onHello(&nats.Msg{Data: []byte(`{"id":"z","workflow":"w1"}`)})
	now := time.Now()
	if got := s.pickVision(now); got != "z" {
		t.Fatalf("beauftragt %q", got)
	}
	s.visions["z"] = visionPeer{"w1", now.Add(-time.Minute)}
	if got := s.pickVision(now); got != "a" {
		t.Fatalf("nach Ausfall beauftragt %q", got)
	}
}

func TestRestoreKeepsForeignPicture(t *testing.T) {
	s, f := newTestService(t)
	f.program = "clip"
	s.syncMixer()
	cfg := s.Config()
	if err := s.Restore(cfg); err != nil || !s.Config().Enabled {
		t.Fatalf("%v %v", err, s.Config().Enabled)
	}
	s.syncMixer()
	speak(s)
	if len(f.calls) != 0 {
		t.Fatalf("nach Wiederherstellung in den Beitrag geschnitten: %v", f.calls)
	}
	s.Resume()
	speak(s)
	if len(f.calls) != 1 {
		t.Fatalf("Fortsetzen: %v", f.calls)
	}
}

func TestBrokenFileIsKept(t *testing.T) {
	p := filepath.Join(t.TempDir(), "cfg.json")
	os.WriteFile(p, []byte(`{"people":[{"id":"an`), 0o644)
	New(nil, nil, p, Options{})
	if _, err := os.Stat(p + ".defekt"); err != nil {
		t.Fatal("defekte Datei nicht aufgehoben")
	}
}

func TestLearnAndConfirm(t *testing.T) {
	s, _ := newTestService(t)
	if err := s.LearnStart("anna"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		s.onLevel([]byte(`{"type":"dsp","channelId":"ch1","inDb":-20}`))
		s.mu.Lock()
		s.faces["cam-1"] = faceSeen{[]engine.Face{{CenterX: 0.5, SizePercent: 12}}, time.Now()}
		s.learnStep(time.Now(), engine.Input{Levels: map[string]engine.Level{"ch1": {Db: -20}}, Faces: map[string][]engine.Face{"cam-1": {{CenterX: 0.5, SizePercent: 12}}}})
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.learn.until = time.Now().Add(-time.Second)
	s.learnStep(time.Now(), engine.Input{})
	cands := s.learn.Candidates
	s.mu.Unlock()
	if len(cands) != 1 || cands[0].CameraID != "cam-1" {
		t.Fatalf("Vorschläge: %+v", cands)
	}
	if err := s.ConfirmShots("anna", []engine.Shot{{CameraID: "cam-1", CenterX: 0.5, SizePercent: 12}}); err != nil {
		t.Fatal(err)
	}
	if got := s.Config().People[0].Shots; len(got) != 1 || got[0].CameraID != "cam-1" {
		t.Fatalf("Shots: %+v", got)
	}
	// Konfiguration übersteht Neustart
	s2 := New(nil, nil, s.dataFile, Options{})
	if len(s2.Config().People) != 1 || len(s2.Config().People[0].Shots) != 1 {
		t.Fatal("Config nicht geladen")
	}
}

func TestChannelsAndLearnErrors(t *testing.T) {
	s, _ := newTestService(t)
	ch, err := s.Channels(context.Background())
	if err != nil || len(ch) != 1 || ch[0]["id"] != "ch1" {
		t.Fatalf("%v %v", ch, err)
	}
	if err := s.LearnStart("nobody"); err == nil {
		t.Fatal("unbekannte Person muss Fehler sein")
	}
}
