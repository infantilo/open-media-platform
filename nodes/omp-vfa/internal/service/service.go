// Package service verbindet Engine, Vision-Zustand (NATS), Tonmischer-Pegel
// und Bildmischer-Steuerung.
package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/infantilo/openmediaplatform/nodes/omp-vfa/internal/engine"
	"github.com/infantilo/openmediaplatform/nodes/omp-vfa/internal/orch"
)

const (
	visionSubject = "vfa.vision.state"
	configSubject = "vfa.vision.config"
	helloSubject  = "vfa.vision.hello"
	// levelStale: Pegel kommen alle 100 ms. visionStale deckt auch den Ruhetakt der Gesichtserkennung (1 s) ab.
	levelStale  = 1500 * time.Millisecond
	visionStale = 2500 * time.Millisecond
	visionGone  = 7 * time.Second
	// streamStalled: Ein Pegelstrom ohne Daten gilt als tot und wird neu aufgebaut.
	streamStalled = 5 * time.Second
	// takeConfirm: So lange darf der Mischer brauchen, bis das Programm die neue Kamera meldet.
	takeConfirm  = 1500 * time.Millisecond
	mixerTimeout = 3 * time.Second
	learnSeconds = 5
	cutErrShown  = 20 * time.Second
)

type faceSeen struct {
	faces []engine.Face
	at    time.Time
}

type levelSeen struct {
	db   float64
	open bool
	at   time.Time
}

type learnState struct {
	PersonID    string             `json:"personId"`
	Running     bool               `json:"running"`
	SecondsLeft int                `json:"secondsLeft"`
	Candidates  []engine.Candidate `json:"candidates"`
	Message     string             `json:"message,omitempty"`
	learner     *engine.Learner
	until       time.Time
}

// Issue ist eine Störung für die Oberfläche; der Text dazu steht dort in beiden Sprachen.
type Issue struct {
	Code   string `json:"code"` // audio | mixer | vision | camera | visionCamera | cut | save
	Name   string `json:"name,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// mixerView ist der zuletzt gelesene Stand des Bildmischers.
type mixerView struct {
	ok      bool
	err     string
	prefix  string            // "level2." bei Mischern mit mehreren Ebenen
	program string            // Sender auf Sendung
	inputs  map[string]bool   // Sender → hat Bild
	senders map[string]string // Kamera-ID → Sender am Mischer
	online  map[string]bool   // Kamera-ID → Node ist da
}

type visionPeer struct {
	workflow string
	at       time.Time
}

type Service struct {
	o        *orch.Client
	nc       *nats.Conn
	dataFile string
	id       string // Kennung dieses Automaten gegenüber der Gesichtserkennung
	workflow string

	mu                        sync.Mutex
	cfg                       engine.Config
	rev                       int // zählt Änderungen, damit offene Oberflächen sie merken
	eng                       *engine.Engine
	faces                     map[string]faceSeen  // je Kamera-ID
	levels                    map[string]levelSeen // je Mikrofonkanal
	audioAt                   time.Time            // letzte Meldung des Tonmischers
	dspAt                     time.Time            // letzte dsp-Meldung (Messung vor dem Fader)
	learn                     learnState
	last                      *engine.Cut
	cutErrAt                  time.Time
	audioErr, cutErr, saveErr string
	mixer                     mixerView
	mixerGen                  int // Schnitte zählen mit, damit eine vorher gestellte Abfrage nicht als Eingriff des Bedieners gilt
	visions                   map[string]visionPeer
	// Vorschau-URLs der Kameras (aus dem Kamera-Node, regelmäßig erneuert), je Node.
	previews map[string]string
	kick     chan struct{} // Vorgabe an die Gesichtserkennung sofort erneuern
}

// Options: Kennung und Workflow aus der Umgebung des Launchers.
type Options struct{ ID, Workflow string }

func New(o *orch.Client, nc *nats.Conn, dataFile string, opt Options) *Service {
	s := &Service{o: o, nc: nc, dataFile: dataFile, id: opt.ID, workflow: opt.Workflow, cfg: engine.DefaultConfig(),
		faces: map[string]faceSeen{}, levels: map[string]levelSeen{}, previews: map[string]string{}, visions: map[string]visionPeer{},
		kick: make(chan struct{}, 1)}
	s.load()
	s.eng = engine.New(s.cfg)
	return s
}

func (s *Service) load() {
	b, err := os.ReadFile(s.dataFile)
	if err != nil {
		return
	}
	cfg := engine.DefaultConfig()
	if err := json.Unmarshal(b, &cfg); err != nil {
		// Nicht überschreiben: die nächste Speicherung legte sonst eine leere Einrichtung darüber.
		slog.Error("Einrichtung unlesbar, wird beiseitegelegt", "datei", s.dataFile, "error", err)
		_ = os.Rename(s.dataFile, s.dataFile+".defekt")
		return
	}
	s.cfg = cfg
}

// save schreibt erst daneben und tauscht dann: ein Absturz hinterlässt nie eine halbe Datei. Läuft unter s.mu.
func (s *Service) save() {
	s.rev++
	b, _ := json.MarshalIndent(s.cfg, "", "  ")
	_ = os.MkdirAll(filepath.Dir(s.dataFile), 0o755)
	tmp := s.dataFile + ".tmp"
	err := os.WriteFile(tmp, b, 0o644)
	if err == nil {
		err = os.Rename(tmp, s.dataFile)
	}
	s.saveErr = ""
	if err != nil {
		s.saveErr = err.Error()
		slog.Warn("config speichern", "error", err)
	}
}

// Config/SetConfig: die Oberfläche arbeitet mit dem ganzen Dokument.
func (s *Service) Config() engine.Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

func (s *Service) SetConfig(cfg engine.Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.cfg
	s.cfg = cfg
	s.eng.SetConfig(cfg)
	if was.AudioMixer != cfg.AudioMixer {
		s.levels, s.audioAt, s.dspAt, s.audioErr = map[string]levelSeen{}, time.Time{}, time.Time{}, ""
	}
	if was.VideoMixer != cfg.VideoMixer || was.VideoLevel != cfg.VideoLevel {
		s.mixer, s.cutErr = mixerView{}, ""
		s.mixerGen++
	}
	if cfg.Enabled && !was.Enabled {
		s.eng.Arm(time.Now(), s.programLocked())
	}
	if !cfg.Enabled {
		s.cutErr = ""
	}
	s.save()
	s.poke()
	return nil
}

// SetEnabled ist der große Schalter; Einschalten übernimmt das Bild auf Sendung.
func (s *Service) SetEnabled(on bool) error {
	cfg := s.Config()
	cfg.Enabled = on
	return s.SetConfig(cfg)
}

// Restore übernimmt den vom Orchestrator gesicherten Stand (Workflow-Start, Umzug). Anders als der Schalter
// übernimmt er kein fremdes Bild: Der Mischer kann schon einen Beitrag senden.
func (s *Service) Restore(cfg engine.Config) error {
	on := cfg.Enabled
	cfg.Enabled = false
	if err := s.SetConfig(cfg); err != nil {
		return err
	}
	if !on {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.Enabled = true
	s.eng = engine.New(s.cfg)
	s.save()
	s.poke()
	return nil
}

// Resume („Fortsetzen“): nach einem Eingriff des Bedieners oder einem fremden Bild wieder selbst schalten.
func (s *Service) Resume() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.eng.Arm(time.Now(), s.programLocked())
}

func (s *Service) poke() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Run startet alle Schleifen und blockiert bis ctx endet.
func (s *Service) Run(ctx context.Context) {
	for subj, fn := range map[string]nats.MsgHandler{visionSubject: s.onVision, helloSubject: s.onHello} {
		if _, err := s.nc.Subscribe(subj, fn); err != nil {
			slog.Error("nats subscribe", "error", err)
		}
	}
	go s.levelsLoop(ctx)
	go s.previewLoop(ctx)
	go s.mixerLoop(ctx)
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			s.tick(ctx, now)
		}
	}
}

// Stop meldet die Kameras ab, damit die Gesichtserkennung nicht für einen beendeten Automaten weiterrechnet.
func (s *Service) Stop() {
	b, _ := json.Marshal(map[string]any{"owner": s.id, "cameras": []any{}})
	_ = s.nc.Publish(configSubject, b)
	_ = s.nc.FlushTimeout(time.Second)
}

func (s *Service) onVision(m *nats.Msg) {
	var st struct {
		Owner    string        `json:"owner"`
		CameraID string        `json:"camera_id"`
		Faces    []engine.Face `json:"faces"`
	}
	// Ohne Kennung: Drehbuch/feste Kameraliste oder eine ältere Gesichtserkennung.
	if json.Unmarshal(m.Data, &st) != nil || st.CameraID == "" || (st.Owner != "" && st.Owner != s.id) {
		return
	}
	s.mu.Lock()
	s.faces[st.CameraID] = faceSeen{st.Faces, time.Now()}
	s.mu.Unlock()
}

// onHello: Jede Gesichtserkennung meldet sich regelmäßig; genau eine wird beauftragt (s. pickVision).
func (s *Service) onHello(m *nats.Msg) {
	var h struct {
		ID       string `json:"id"`
		Workflow string `json:"workflow"`
	}
	if json.Unmarshal(m.Data, &h) != nil || h.ID == "" {
		return
	}
	s.mu.Lock()
	before := s.pickVision(time.Now())
	s.visions[h.ID] = visionPeer{h.Workflow, time.Now()}
	changed := s.pickVision(time.Now()) != before
	s.mu.Unlock()
	if changed {
		s.poke()
	}
}

// pickVision wählt die Gesichtserkennung: die des eigenen Workflows, sonst die mit der kleinsten Kennung.
// Läuft unter s.mu; vergisst dabei verstummte.
func (s *Service) pickVision(now time.Time) string {
	best, bestOwn := "", false
	for id, v := range s.visions {
		if now.Sub(v.at) > visionGone {
			delete(s.visions, id)
			continue
		}
		own := s.workflow != "" && v.workflow == s.workflow
		if best == "" || (own && !bestOwn) || (own == bestOwn && id < best) {
			best, bestOwn = id, own
		}
	}
	return best
}

// levelsLoop liest die Pegel des Tonmischers (dsp: inDb vor Fader/AutoMix).
func (s *Service) levelsLoop(ctx context.Context) {
	for ctx.Err() == nil {
		node := s.Config().AudioMixer
		if node == "" {
			sleep(ctx, 2*time.Second)
			continue
		}
		cctx, cancel := context.WithCancel(ctx)
		started := time.Now()
		go func() { // Konfigurationswechsel oder ein verstummter Strom beendet die Verbindung
			for cctx.Err() == nil {
				sleep(cctx, time.Second)
				s.mu.Lock()
				quiet := time.Since(started) > streamStalled && time.Since(s.audioAt) > streamStalled
				other := s.cfg.AudioMixer != node
				s.mu.Unlock()
				if quiet || other {
					cancel()
				}
			}
		}()
		err := s.o.Stream(cctx, node, "levelsUrl", s.onLevel)
		cancel()
		if err != nil && ctx.Err() == nil {
			s.mu.Lock()
			s.audioErr = err.Error()
			s.mu.Unlock()
		}
		sleep(ctx, time.Second)
	}
}

func (s *Service) onLevel(data []byte) {
	if !bytes.Contains(data, []byte(`"dsp"`)) {
		s.mu.Lock()
		skip := time.Since(s.dspAt) < levelStale
		s.mu.Unlock()
		if skip {
			return // Anzeigepegel, 20-mal je Sekunde und Kanal: für die Entscheidung ohne Belang
		}
	}
	var m struct {
		Type      string   `json:"type"`
		ChannelID *string  `json:"channelId"`
		InDb      *float64 `json:"inDb"`
		RMS       *float64 `json:"rms"`
		Open      *bool    `json:"open"`
	}
	if json.Unmarshal(data, &m) != nil {
		return
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audioAt, s.audioErr = now, ""
	if m.Type == "dsp" {
		s.dspAt = now
	}
	if m.ChannelID == nil {
		return
	}
	switch {
	case m.Type == "dsp" && m.InDb != nil:
		s.levels[*m.ChannelID] = levelSeen{db: *m.InDb, open: m.Open == nil || *m.Open, at: now}
	case m.Type == "" && m.RMS != nil && *m.RMS > 0:
		// Anzeigepegel nach der Bearbeitung: nur für Mischer ohne dsp-Meldung (s. o.), sonst wechselten sich zwei Messstellen ab.
		s.levels[*m.ChannelID] = levelSeen{db: 20 * math.Log10(*m.RMS), open: true, at: now}
	}
}

// previewLoop löst die Vorschau-URL jeder Kamera auf und gibt sie an omp-vfa-vision weiter — dort ist nichts zu
// konfigurieren. Bei ausgeschaltetem Automaten rechnet die Erkennung im Ruhetakt.
func (s *Service) previewLoop(ctx context.Context) {
	for ctx.Err() == nil {
		cfg := s.Config()
		for _, c := range cfg.Cameras {
			if c.NodeID == "" {
				continue
			}
			pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			raw, err := s.o.Param(pctx, c.NodeID, "previewUrl")
			cancel()
			var u string
			if err == nil && json.Unmarshal(raw, &u) == nil && u != "" {
				s.mu.Lock()
				s.previews[c.NodeID] = u
				s.mu.Unlock()
			} // sonst gilt die letzte bekannte weiter: ein Aussetzer darf die Erkennung nicht neu starten
		}
		s.publishCameras()
		select {
		case <-ctx.Done():
		case <-s.kick:
			s.publishCameras() // sofort mit den bekannten Adressen, dann erst neu nachfragen
		case <-time.After(5 * time.Second):
		}
	}
}

func (s *Service) publishCameras() {
	type cam struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	list := []cam{}
	s.mu.Lock()
	for _, c := range s.cfg.Cameras {
		if u := s.previews[c.NodeID]; u != "" && c.NodeID != "" {
			list = append(list, cam{c.ID, c.Name, u})
		}
	}
	msg := map[string]any{"owner": s.id, "vision": s.pickVision(time.Now()), "active": s.cfg.Enabled || s.learn.Running, "cameras": list}
	s.mu.Unlock()
	b, _ := json.Marshal(msg)
	if s.nc != nil {
		_ = s.nc.Publish(configSubject, b)
	}
}

// mixerLoop hält Programm, Eingänge und Kamerazuordnung aktuell. Damit genügt für den Schnitt ein einziger Aufruf.
func (s *Service) mixerLoop(ctx context.Context) {
	var inputsAt, nodesAt time.Time
	var nodes []orch.Node
	for ctx.Err() == nil {
		cfg := s.Config()
		if cfg.VideoMixer == "" {
			sleep(ctx, time.Second)
			continue
		}
		every := 2 * time.Second
		if cfg.Enabled {
			every = 400 * time.Millisecond
		}
		if time.Since(nodesAt) > 5*time.Second {
			if n, err := s.o.Nodes(ctx); err == nil {
				nodes, nodesAt = n, time.Now()
			}
		}
		full := time.Since(inputsAt) > time.Second
		s.refreshMixer(ctx, cfg, nodes, full)
		if full {
			inputsAt = time.Now()
		}
		sleep(ctx, every)
	}
}

// refreshMixer liest das Programm und (full) die Eingänge des Mischers.
func (s *Service) refreshMixer(ctx context.Context, cfg engine.Config, nodes []orch.Node, full bool) {
	ctx, cancel := context.WithTimeout(ctx, mixerTimeout)
	defer cancel()
	s.mu.Lock()
	gen, view := s.mixerGen, s.mixer
	s.mu.Unlock()
	if full || view.inputs == nil {
		in, prefix, err := s.readInputs(ctx, cfg)
		if err != nil {
			s.storeMixer(gen, mixerView{err: err.Error()})
			return
		}
		view.inputs, view.prefix = in, prefix
		view.senders, view.online = map[string]string{}, map[string]bool{}
		for _, c := range cfg.Cameras {
			for _, n := range nodes {
				if n.ID != c.NodeID || c.NodeID == "" {
					continue
				}
				view.online[c.ID] = n.Online
				for _, sd := range n.Senders {
					if _, ok := in[sd.ID]; ok && view.senders[c.ID] == "" {
						view.senders[c.ID] = sd.ID
					}
				}
			}
		}
	}
	prog, err := s.readProgram(ctx, cfg, view.prefix)
	if err != nil {
		s.storeMixer(gen, mixerView{err: err.Error()})
		return
	}
	if prog == "" && view.program != "" && !full {
		s.refreshMixer(ctx, cfg, nodes, true) // Kamera ausgefallen oder von Hand schwarz? Das zeigen die Eingänge.
		return
	}
	view.ok, view.err, view.program = true, "", prog
	s.storeMixer(gen, view)
}

// storeMixer verwirft Antworten, die von einem Schnitt überholt wurden.
func (s *Service) storeMixer(gen int, v mixerView) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if gen == s.mixerGen {
		s.mixer = v
	}
}

func (s *Service) readProgram(ctx context.Context, cfg engine.Config, prefix string) (string, error) {
	raw, err := s.o.Param(ctx, cfg.VideoMixer, prefix+"crosspoint.programInput")
	if err != nil {
		return "", err
	}
	var id string
	return id, json.Unmarshal(raw, &id)
}

func (s *Service) readInputs(ctx context.Context, cfg engine.Config) (map[string]bool, string, error) {
	prefix := ""
	raw, err := s.o.Param(ctx, cfg.VideoMixer, "crosspoint.inputs")
	if err != nil { // Mischer mit mehreren Ebenen: Namen tragen die Ebene
		prefix = fmt.Sprintf("level%d.", max(cfg.VideoLevel, 1))
		var err2 error
		if raw, err2 = s.o.Param(ctx, cfg.VideoMixer, prefix+"crosspoint.inputs"); err2 != nil {
			return nil, "", err
		}
	}
	var in []struct {
		SenderID string `json:"senderId"`
		NoSignal bool   `json:"noSignal"`
	}
	if json.Unmarshal(raw, &in) != nil {
		var str string // manche Nodes liefern das Array als String
		if json.Unmarshal(raw, &str) == nil {
			_ = json.Unmarshal([]byte(str), &in)
		}
	}
	out := map[string]bool{}
	for _, i := range in {
		out[i.SenderID] = !i.NoSignal
	}
	return out, prefix, nil
}

// programLocked übersetzt das Programm des Mischers in die Sicht des Automaten. Läuft unter s.mu.
func (s *Service) programLocked() engine.Program {
	p := engine.Program{Known: s.mixer.ok, SenderID: s.mixer.program}
	for _, c := range s.cfg.Cameras {
		if sd := s.mixer.senders[c.ID]; sd != "" && sd == p.SenderID {
			p.CameraID = c.ID
			break
		}
	}
	return p
}

func (s *Service) downLocked(id string) bool {
	sd := s.mixer.senders[id]
	return s.mixer.ok && (sd == "" || !s.mixer.inputs[sd] || !s.mixer.online[id])
}

func (s *Service) audioOK(now time.Time) bool { return now.Sub(s.audioAt) < levelStale }

func (s *Service) snapshot(now time.Time) engine.Input {
	in := engine.Input{Levels: map[string]engine.Level{}, Faces: map[string][]engine.Face{}, Down: map[string]bool{},
		AudioOK: s.audioOK(now), MixerOK: s.mixer.ok, Program: s.programLocked()}
	for k, v := range s.levels {
		if now.Sub(v.at) < levelStale {
			in.Levels[k] = engine.Level{Db: v.db, Open: v.open}
		}
	}
	for k, v := range s.faces {
		if now.Sub(v.at) < visionStale {
			in.Faces[k] = v.faces
		}
	}
	for _, c := range s.cfg.Cameras {
		if s.downLocked(c.ID) {
			in.Down[c.ID] = true
		}
	}
	return in
}

func (s *Service) tick(ctx context.Context, now time.Time) {
	s.mu.Lock()
	in := s.snapshot(now)
	if s.learn.Running {
		s.learnStep(now, in)
	}
	var cut *engine.Cut
	cfg := s.cfg
	if cfg.VideoMixer != "" && !s.learn.Running {
		if cfg.Enabled {
			cut = s.eng.Tick(now, in)
		} else {
			s.eng.Listen(now, in) // Anzeige „wer spricht“ auch vor dem Einschalten
		}
	}
	s.mu.Unlock()
	if cut != nil {
		go s.execute(ctx, cfg, *cut)
	}
}

// execute schaltet und meldet dem Automaten, ob das Bild wirklich angekommen ist.
func (s *Service) execute(ctx context.Context, cfg engine.Config, cut engine.Cut) {
	start := time.Now()
	s.mu.Lock()
	before := s.mixer.program
	eng := s.eng
	s.mu.Unlock()
	err := s.take(ctx, cfg, cut.CameraID, &before)
	s.mu.Lock()
	defer s.mu.Unlock()
	eng.Done(time.Now(), err == nil)
	if errors.Is(err, errOvertaken) {
		return // der Bediener war schneller; der nächste Abgleich sieht sein Bild
	}
	if err != nil {
		s.cutErr, s.cutErrAt = err.Error(), time.Now()
		slog.Warn("vfa: Schnitt misslungen", "kamera", cut.CameraID, "error", err)
		return
	}
	c := cut
	s.last, s.cutErr = &c, ""
	slog.Info("vfa: Schnitt", "kamera", cut.CameraID, "person", cut.PersonID, "grund", cut.Reason, "ms", time.Since(start).Milliseconds())
}

var errOvertaken = errors.New("inzwischen von Hand geschaltet")

// CutTo schaltet auf Knopfdruck („Test: jetzt schalten“).
func (s *Service) CutTo(ctx context.Context, cfg engine.Config, cameraID string) error {
	return s.take(ctx, cfg, cameraID, nil)
}

// take schaltet die Kamera direkt aufs Programm (`crosspoint.take`): ein Aufruf, die Vorschau des Bedieners bleibt
// unberührt. Mit expect wird nur geschaltet, wenn noch dieses Bild auf Sendung ist. Kehrt erst zurück, wenn der
// Mischer die Kamera als Programm meldet.
func (s *Service) take(ctx context.Context, cfg engine.Config, cameraID string, expect *string) error {
	ctx, cancel := context.WithTimeout(ctx, mixerTimeout)
	defer cancel()
	s.mu.Lock()
	sender, prefix := s.mixer.senders[cameraID], s.mixer.prefix
	s.mu.Unlock()
	if sender == "" {
		return fmt.Errorf("Die Kamera %q ist nicht mit dem Bildmischer verbunden", cameraID)
	}
	if expect != nil {
		now, err := s.readProgram(ctx, cfg, prefix)
		if err != nil {
			return err
		}
		if now != *expect {
			return errOvertaken
		}
	}
	if err := s.o.Invoke(ctx, cfg.VideoMixer, prefix+"crosspoint.take", map[string]any{"senderId": sender}); err != nil {
		return err
	}
	for deadline := time.Now().Add(takeConfirm); ; {
		now, err := s.readProgram(ctx, cfg, prefix)
		if err == nil && now == sender {
			s.mu.Lock()
			s.mixerGen++
			s.mixer.program = sender
			s.mu.Unlock()
			return nil
		}
		if time.Now().After(deadline) {
			if err != nil {
				return err
			}
			return fmt.Errorf("Der Bildmischer hat die Kamera %q nicht übernommen", cameraID)
		}
		sleep(ctx, 50*time.Millisecond)
	}
}

// ---- Einrichtung: „Person spricht jetzt“ ----

func (s *Service) LearnStart(personID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.person(personID)
	if p == nil {
		return fmt.Errorf("unbekannte Person")
	}
	if p.Mic == "" {
		return fmt.Errorf("Zuerst ein Mikrofon wählen")
	}
	s.learn = learnState{PersonID: personID, Running: true, SecondsLeft: learnSeconds,
		learner: engine.NewLearner(s.cfg.SpeakDb), until: time.Now().Add(learnSeconds * time.Second)}
	s.poke() // Gesichtserkennung in den vollen Takt
	return nil
}

func (s *Service) LearnCancel() {
	s.mu.Lock()
	s.learn = learnState{}
	s.mu.Unlock()
}

func (s *Service) person(id string) *engine.Person {
	for i := range s.cfg.People {
		if s.cfg.People[i].ID == id {
			return &s.cfg.People[i]
		}
	}
	return nil
}

// learnStep läuft unter s.mu.
// Der Fader darf dabei zu sein: Eingerichtet wird vor der Sendung.
func (s *Service) learnStep(now time.Time, in engine.Input) {
	lv := in.Levels
	p := s.person(s.learn.PersonID)
	if p == nil {
		s.learn = learnState{}
		return
	}
	// Nur zählen, wenn genau diese Person die lauteste ist.
	db, ok := lv[p.Mic]
	if ok {
		for _, o := range s.cfg.People {
			if o.ID != p.ID {
				if odb, ok2 := lv[o.Mic]; ok2 && odb.Db > db.Db {
					ok = false
				}
			}
		}
	}
	if ok {
		s.learn.learner.Add(db.Db, in.Faces)
	}
	left := int(math.Ceil(s.learn.until.Sub(now).Seconds()))
	if left > 0 {
		s.learn.SecondsLeft = left
		return
	}
	s.learn.Running, s.learn.SecondsLeft = false, 0
	s.poke()
	s.learn.Candidates = s.learn.learner.Candidates(35)
	switch {
	case s.learn.learner.Samples() < 5:
		s.learn.Message = "quiet" // Text dazu in der Oberfläche
	case len(s.learn.Candidates) == 0:
		s.learn.Message = "noFace"
	}
}

// ConfirmShots übernimmt die vom Bediener bestätigten Vorschläge (in Reihenfolge der Vorliebe).
func (s *Service) ConfirmShots(personID string, shots []engine.Shot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.person(personID)
	if p == nil {
		return fmt.Errorf("unbekannte Person")
	}
	if err := s.cfg.ValidateShots(shots); err != nil {
		return err
	}
	// Eigene Liste statt Änderung an Ort und Stelle: Config() gibt Kopien heraus, die dasselbe Feld teilen.
	people := append([]engine.Person{}, s.cfg.People...)
	for i := range people {
		if people[i].ID == personID {
			people[i].Shots = shots
		}
	}
	s.cfg.People = people
	s.eng.SetConfig(s.cfg)
	s.save()
	s.learn = learnState{}
	return nil
}

// ---- Status für die Oberfläche ----

type CameraStatus struct {
	engine.Camera
	Faces   []engine.Face `json:"faces"`
	Online  bool          `json:"online"` // Gesichtserkennung sieht die Kamera
	Preview bool          `json:"preview"`
	Down    bool          `json:"down"` // kein Bild am Mischer
}

type PersonStatus struct {
	ID       string  `json:"id"`
	Db       float64 `json:"db"`
	Speaking bool    `json:"speaking"`
	Level    bool    `json:"level"` // Kanal liefert Pegel
	Open     bool    `json:"open"`  // nicht stumm, Fader offen
}

// mode ist der Zustand des Automaten in einem Wort: off | learn | fault | paused | manual | auto.
func (s *Service) mode(now time.Time) string {
	switch {
	case s.learn.Running:
		return "learn"
	case !s.cfg.Enabled:
		return "off"
	case !s.mixer.ok || !s.audioOK(now):
		return "fault"
	case s.eng.Paused():
		return "paused"
	case s.eng.Manual():
		return "manual"
	}
	return "auto"
}

func (s *Service) issues(now time.Time) []Issue {
	out := []Issue{}
	add := func(code, name, detail string) { out = append(out, Issue{code, name, detail}) }
	if s.saveErr != "" {
		add("save", "", s.saveErr)
	}
	if s.cfg.VideoMixer != "" && !s.mixer.ok {
		add("mixer", "", s.mixer.err)
	}
	if s.cfg.AudioMixer != "" && !s.audioOK(now) {
		add("audio", "", s.audioErr)
	}
	if s.cutErr != "" && now.Sub(s.cutErrAt) < cutErrShown {
		add("cut", "", s.cutErr)
	}
	seen := 0
	for _, c := range s.cfg.Cameras {
		if now.Sub(s.faces[c.ID].at) < visionStale {
			seen++
		}
	}
	for _, c := range s.cfg.Cameras {
		name := c.Name
		if name == "" {
			name = c.ID
		}
		if s.downLocked(c.ID) {
			add("camera", name, "")
		} else if seen > 0 && now.Sub(s.faces[c.ID].at) >= visionStale {
			add("visionCamera", name, "")
		}
	}
	if len(s.cfg.Cameras) > 0 && seen == 0 {
		add("vision", "", "")
	}
	return out
}

func (s *Service) Status() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	in := s.snapshot(now)
	cams := make([]CameraStatus, 0, len(s.cfg.Cameras))
	for _, c := range s.cfg.Cameras {
		f, ok := in.Faces[c.ID]
		if f == nil {
			f = []engine.Face{}
		}
		cams = append(cams, CameraStatus{Camera: c, Faces: f, Online: ok, Preview: s.previews[c.NodeID] != "", Down: in.Down[c.ID]})
	}
	people := make([]PersonStatus, 0, len(s.cfg.People))
	for _, p := range s.cfg.People {
		lv, ok := in.Levels[p.Mic]
		if !ok {
			lv.Db = -120
		}
		people = append(people, PersonStatus{ID: p.ID, Db: math.Round(lv.Db), Speaking: ok && s.eng.Speaker() == p.ID, Level: ok, Open: lv.Open})
	}
	current := s.eng.Current()
	if s.mixer.ok {
		current = in.Program.CameraID
	}
	l := s.learn
	return map[string]any{
		"cameras": cams, "people": people, "current": current, "last": s.last, "enabled": s.cfg.Enabled, "rev": s.rev,
		"mode": s.mode(now), "issues": s.issues(now), "foreign": in.Program.SenderID != "" && in.Program.CameraID == "",
		"levels": s.mixer.prefix != "",
		"learn": map[string]any{"personId": l.PersonID, "running": l.Running,
			"secondsLeft": l.SecondsLeft, "candidates": nilToEmpty(l.Candidates), "message": l.Message},
	}
}

func nilToEmpty(c []engine.Candidate) []engine.Candidate {
	if c == nil {
		return []engine.Candidate{}
	}
	return c
}

// Channels listet die Kanäle des Tonmischers (für die Mikrofonauswahl).
func (s *Service) Channels(ctx context.Context) ([]map[string]string, error) {
	node := s.Config().AudioMixer
	if node == "" {
		return nil, fmt.Errorf("kein Tonmischer gewählt")
	}
	st, err := s.o.State(ctx, node)
	if err != nil {
		return nil, err
	}
	var d struct {
		Channels []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
		} `json:"channels"`
	}
	if err := json.Unmarshal(st, &d); err != nil {
		return nil, err
	}
	out := []map[string]string{}
	for _, c := range d.Channels {
		out = append(out, map[string]string{"id": c.ID, "label": c.Label})
	}
	return out, nil
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
