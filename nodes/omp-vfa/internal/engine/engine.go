package engine

import (
	"math"
	"sort"
	"time"
)

const (
	// voiceRelease überbrückt Silben- und Atempausen: So lange gilt jemand nach dem letzten Laut noch als Sprecher.
	voiceRelease = 400 * time.Millisecond
	// Hüllkurve für den Vergleich der Mikrofone: schnell hinauf, langsam hinunter.
	envAttack  = 80 * time.Millisecond
	envRelease = 400 * time.Millisecond
	envFloorDb = -70
	// takeoverDb: So viel lauter muss ein anderer sein, um dem bisherigen Anwärter den Vortritt zu nehmen.
	takeoverDb = 3
	// faceMemory überbrückt einzelne Bilder ohne Treffer (Kopfdrehung, Blinzeln der Erkennung).
	faceMemory = 1500 * time.Millisecond
	// faceLost: So lange fehlt das Gesicht, bis ein laufender Sprecher auf eine andere Kamera wechselt.
	faceLost = 2 * time.Second
	// cameraLost: Sendet die Kamera auf Sendung so lange nichts, wird sie verlassen.
	cameraLost = 1 * time.Second
	// retryAfter: Pause nach einem misslungenen Schnitt.
	retryAfter = 2 * time.Second
)

// Cut ist die Entscheidung „diese Kamera jetzt auf Sendung“.
type Cut struct {
	CameraID string `json:"cameraId"`
	PersonID string `json:"personId,omitempty"`
	Reason   string `json:"reason"` // speaker | wide | overlap | camera
}

// Level ist der Pegel eines Mikrofonkanals. Open = Kanal ist nicht stumm und der Fader ist offen.
type Level struct {
	Db   float64
	Open bool
}

// Program ist das Bild, das am Mischer tatsächlich auf Sendung ist.
type Program struct {
	Known    bool   // Mischer hat geantwortet
	SenderID string // leer = nichts auf Sendung
	CameraID string // leer = keine der eingerichteten Kameras
}

// Input ist alles, was der Automat bei einer Abtastung sieht.
type Input struct {
	Levels  map[string]Level  // je Mikrofonkanal, nur frische Werte
	AudioOK bool              // Tonmischer liefert Pegel (sonst ist Schweigen kein Schweigen)
	Faces   map[string][]Face // je Kamera, nur frische Werte; fehlt = keine Auskunft
	Down    map[string]bool   // Kameras ohne Bild am Mischer
	Program Program
	MixerOK bool // Bildmischer erreichbar
}

// talker ist der Zeitzustand eines Mikrofons.
type talker struct {
	env    float64
	last   time.Time // letzter Laut über der Schwelle
	since  time.Time // Beginn des jetzigen Redebeitrags (leer = redet nicht)
	voiced time.Duration
	now    bool // in dieser Abtastung zu hören
}

func (t *talker) active(now time.Time) bool {
	return !t.last.IsZero() && now.Sub(t.last) < voiceRelease
}

// Engine hält nur Zeitzustand; geschaltet wird vom Aufrufer, der das Ergebnis mit Done meldet.
type Engine struct {
	cfg     Config
	current string // Kamera auf Sendung, soweit bekannt
	person  string // Person, für die sie gewählt wurde
	lastCut time.Time

	talkers      map[string]*talker
	lastTick     time.Time
	candidate    string
	lastTalker   string // letzter Anwärter, auch über eine Pause hinweg
	overlapSince time.Time
	lastVoice    time.Time
	seen         map[string]time.Time // "Person|Kamera" → zuletzt am Platz gesehen
	downSince    time.Time
	blackFrom    string // Kamera, nach der das Programm leer wurde

	pending  *Cut
	retryAt  time.Time
	paused   bool   // fremdes Bild auf Sendung
	armed    bool   // der Bediener hat den Automaten eingeschaltet: das erste Bild darf ersetzt werden …
	armedFor string // … solange es noch dasselbe ist
	manual   bool   // der Bediener hat selbst eine Kamera gewählt
	heldFor  string // … und sie bleibt, solange diese Person weiterredet
}

func New(cfg Config) *Engine {
	return &Engine{cfg: cfg, talkers: map[string]*talker{}, seen: map[string]time.Time{}}
}

func (e *Engine) SetConfig(cfg Config) { e.cfg = cfg }

// Arm: Der Bediener schaltet ein (oder „Fortsetzen“). Ab jetzt darf der Automat auch ein fremdes Bild ablösen.
func (e *Engine) Arm(now time.Time, prog Program) {
	e.armed, e.armedFor = true, prog.SenderID
	e.paused, e.manual, e.heldFor, e.blackFrom = false, false, "", ""
	e.lastVoice, e.retryAt = now, time.Time{}
	if prog.Known {
		e.current, e.person = prog.CameraID, ""
	}
}

func (e *Engine) Current() string { return e.current }
func (e *Engine) Paused() bool    { return e.paused }
func (e *Engine) Manual() bool    { return e.manual }

// Speaker liefert die Person, die gerade als Sprecher gilt.
func (e *Engine) Speaker() string { return e.candidate }

// Done meldet das Ergebnis des zuletzt gelieferten Schnitts. Erst ein gelungener Schnitt zählt als geschaltet.
func (e *Engine) Done(now time.Time, ok bool) {
	c := e.pending
	e.pending = nil
	if c == nil {
		return
	}
	if !ok {
		e.retryAt = now.Add(retryAfter)
		return
	}
	e.current, e.person, e.lastCut = c.CameraID, c.PersonID, now
	e.armed, e.manual, e.heldFor, e.downSince = false, false, "", time.Time{}
}

// Tick wertet eine Abtastung aus. Liefert nur dann einen Schnitt, wenn sich etwas ändern soll;
// bis Done gemeldet ist, kommt kein weiterer.
func (e *Engine) Tick(now time.Time, in Input) *Cut {
	if e.lastVoice.IsZero() {
		e.lastVoice = now
	}
	talking := e.listen(now, in)
	e.watch(now, in.Faces)
	if e.pending != nil {
		return nil
	}
	e.reconcile(now, in)
	if e.paused || !in.MixerOK || now.Before(e.retryAt) {
		return nil
	}
	if c := e.replaceLostCamera(now, in); c != nil {
		return c
	}
	if len(talking) > 0 || !in.AudioOK {
		e.lastVoice = now
	}
	if len(talking) == 0 {
		if e.cfg.WideAfterSec > 0 && now.Sub(e.lastVoice) >= time.Duration(e.cfg.WideAfterSec)*time.Second {
			return e.goWide(now, in, "wide")
		}
		return nil
	}

	several := 0
	for _, id := range talking {
		if e.settled(now, e.talkers[id]) {
			several++
		}
	}
	if several < 2 {
		e.overlapSince = time.Time{}
	} else {
		if e.overlapSince.IsZero() {
			e.overlapSince = now
		}
		if e.current != "" && e.current == e.cfg.WideCamera && !in.Down[e.current] {
			return nil // in der Totalen sind schon alle zu sehen
		}
		if e.cfg.OverlapWideMs > 0 && now.Sub(e.overlapSince) >= time.Duration(e.cfg.OverlapWideMs)*time.Millisecond {
			if c := e.goWide(now, in, "overlap"); c != nil {
				return c
			}
		}
	}

	t := e.talkers[e.candidate]
	if !t.now || !e.settled(now, t) || e.candidate == e.heldFor {
		return nil
	}
	e.manual, e.heldFor = false, ""
	p := e.personByID(e.candidate)
	cam := e.pick(now, p, in)
	if cam == "" { // keine Kamera zeigt sie: lieber alle als weiter jemanden, der schweigt
		return e.goWide(now, in, "speaker")
	}
	if cam == e.current {
		e.person = p.ID
		return nil
	}
	return e.cut(now, cam, p.ID, "speaker")
}

// Listen führt nur die Anzeige „wer spricht“ nach (Automat ausgeschaltet).
func (e *Engine) Listen(now time.Time, in Input) {
	e.listen(now, in)
	e.watch(now, in.Faces)
	e.lastVoice = now
}

// listen führt die Mikrofone nach und liefert die Personen, die gerade wirklich reden (ohne Übersprechen).
// Setzt den Anwärter e.candidate: wer auf Sendung ist, behält den Vortritt, solange er redet.
func (e *Engine) listen(now time.Time, in Input) []string {
	dt := time.Duration(0)
	if !e.lastTick.IsZero() {
		dt = min(max(now.Sub(e.lastTick), 0), time.Second)
	}
	e.lastTick = now
	top := math.Inf(-1)
	known := map[string]bool{}
	for _, p := range e.cfg.People {
		if p.Mic == "" {
			continue
		}
		known[p.ID] = true
		lv, ok := in.Levels[p.Mic]
		db := envFloorDb + 0.0
		if ok && lv.Open {
			db = max(lv.Db, envFloorDb)
		}
		t := e.talkers[p.ID]
		if t == nil {
			t = &talker{env: db}
			e.talkers[p.ID] = t
		}
		tau := envRelease
		if db > t.env {
			tau = envAttack
		}
		t.env += (db - t.env) * (1 - math.Exp(-float64(dt)/float64(tau)))
		t.now = ok && lv.Open && lv.Db > e.cfg.SpeakDb
		if t.now {
			t.last = now
		}
		if !ok || !lv.Open {
			t.last = time.Time{} // Kanal zu: sofort kein Sprecher mehr
		}
		if t.active(now) {
			top = max(top, t.env)
		}
	}
	var talking []string
	for _, p := range e.cfg.People {
		t := e.talkers[p.ID]
		if !known[p.ID] || t == nil {
			continue
		}
		if !t.active(now) || t.env < top-e.cfg.SeparationDb {
			t.since, t.voiced = time.Time{}, 0
			continue
		}
		if t.since.IsZero() {
			t.since = now
		} else if t.now {
			t.voiced += dt
		}
		talking = append(talking, p.ID)
	}
	for id := range e.talkers {
		if !known[id] {
			delete(e.talkers, id)
		}
	}
	sort.SliceStable(talking, func(i, j int) bool { return e.talkers[talking[i]].env > e.talkers[talking[j]].env })
	has := func(id string) bool {
		for _, t := range talking {
			if t == id {
				return true
			}
		}
		return false
	}
	switch {
	case len(talking) == 0:
		e.candidate = ""
	case has(e.person):
		e.candidate = e.person
	case has(e.candidate) && e.talkers[e.candidate].env >= e.talkers[talking[0]].env-takeoverDb:
	default:
		e.candidate = talking[0]
	}
	if e.candidate != "" {
		e.lastTalker = e.candidate
	}
	return talking
}

// settled: redet lange genug, und davon mindestens die Hälfte hörbar (ein Klopfen oder Husten reicht nicht).
func (e *Engine) settled(now time.Time, t *talker) bool {
	hold := time.Duration(e.cfg.SpeakHoldMs) * time.Millisecond
	return t != nil && !t.since.IsZero() && now.Sub(t.since) >= hold && t.voiced >= hold/2
}

// reconcile gleicht mit dem Bild ab, das wirklich auf Sendung ist: Der Bediener darf jederzeit eingreifen.
func (e *Engine) reconcile(now time.Time, in Input) {
	p := in.Program
	if !p.Known {
		return
	}
	if p.SenderID != "" {
		e.blackFrom = ""
	}
	switch {
	case p.SenderID == "":
		// Schwarz: Ist die Kamera ausgefallen, wird sie sofort ersetzt. Hat der Bediener schwarz geschaltet
		// (Sendeschluss), bleibt es schwarz.
		if e.current != "" {
			e.blackFrom, e.current = e.current, ""
		}
		e.paused = e.blackFrom != "" && !in.Down[e.blackFrom] && !e.armed
	case p.CameraID == "":
		if e.armed && p.SenderID == e.armedFor {
			return
		}
		e.armed, e.paused, e.current, e.person = false, true, "", ""
		e.manual, e.heldFor = false, ""
	case p.CameraID != e.current:
		if e.current != "" {
			// Von Hand umgeschaltet: bleibt stehen, bis jemand anderes das Wort nimmt.
			e.manual, e.heldFor = true, e.lastTalker
		}
		e.armed, e.paused = false, false
		e.current, e.person, e.lastCut, e.downSince = p.CameraID, "", now, time.Time{}
	default:
		e.paused = false
	}
}

// replaceLostCamera verlässt eine Kamera ohne Bild, auch vor Ablauf der Mindestdauer.
func (e *Engine) replaceLostCamera(now time.Time, in Input) *Cut {
	if e.blackFrom == "" || !in.Down[e.blackFrom] {
		if e.current == "" || !in.Down[e.current] {
			e.downSince = time.Time{}
			return nil
		}
		if e.downSince.IsZero() {
			e.downSince = now
		}
		if now.Sub(e.downSince) < cameraLost {
			return nil
		}
	}
	who := e.person
	if who == "" {
		who = e.candidate
	}
	if p := e.personByID(who); p != nil {
		if cam := e.pick(now, p, in); cam != "" && cam != e.current {
			return e.propose(cam, p.ID, "camera")
		}
	}
	if w := e.cfg.WideCamera; w != "" && w != e.current && !in.Down[w] {
		return e.propose(w, "", "camera")
	}
	return nil
}

func (e *Engine) goWide(now time.Time, in Input, reason string) *Cut {
	w := e.cfg.WideCamera
	if w == "" || w == e.current || in.Down[w] {
		return nil
	}
	return e.cut(now, w, "", reason)
}

func (e *Engine) cut(now time.Time, cam, person, reason string) *Cut {
	if e.current != "" && now.Sub(e.lastCut) < time.Duration(e.cfg.MinShotMs)*time.Millisecond {
		return nil
	}
	return e.propose(cam, person, reason)
}

func (e *Engine) propose(cam, person, reason string) *Cut {
	e.pending = &Cut{CameraID: cam, PersonID: person, Reason: reason}
	c := *e.pending
	return &c
}

// watch merkt sich, wann eine Person zuletzt an ihrem Platz zu sehen war.
func (e *Engine) watch(now time.Time, faces map[string][]Face) {
	for _, p := range e.cfg.People {
		for _, s := range p.Shots {
			for _, f := range faces[s.CameraID] {
				if math.Abs(f.CenterX-s.CenterX) <= e.cfg.FaceTolerance {
					e.seen[p.ID+"|"+s.CameraID] = now
					break
				}
			}
		}
	}
}

func (e *Engine) seenWithin(now time.Time, p *Person, cam string, d time.Duration) bool {
	at, ok := e.seen[p.ID+"|"+cam]
	return ok && now.Sub(at) < d
}

// pick wählt die Kamera für eine sprechende Person. Ist sie schon im Bild, bleibt es dabei, bis ihr Gesicht dort
// länger fehlt und eine andere Kamera sie zeigt — ein flackernder Treffer darf keinen Schnitt auslösen. Sonst gilt
// die erste Einstellung, in der sie zu sehen ist; dann das laufende Bild, wenn es eine ihrer Einstellungen ist;
// dann eine Kamera ohne Auskunft der Gesichtserkennung; zuletzt die erste mit Bild.
func (e *Engine) pick(now time.Time, p *Person, in Input) string {
	var usable []Shot
	mine := false
	for _, s := range p.Shots {
		if !in.Down[s.CameraID] {
			usable = append(usable, s)
			mine = mine || s.CameraID == e.current
		}
	}
	if mine && e.person == p.ID {
		_, watched := in.Faces[e.current]
		if !watched || e.seenWithin(now, p, e.current, faceLost) {
			return e.current
		}
	}
	for _, s := range usable {
		if e.seenWithin(now, p, s.CameraID, faceMemory) {
			return s.CameraID
		}
	}
	if mine {
		return e.current
	}
	for _, s := range usable {
		if _, watched := in.Faces[s.CameraID]; !watched {
			return s.CameraID
		}
	}
	if len(usable) > 0 {
		return usable[0].CameraID
	}
	return ""
}

func (e *Engine) personByID(id string) *Person {
	for i := range e.cfg.People {
		if e.cfg.People[i].ID == id {
			return &e.cfg.People[i]
		}
	}
	return nil
}
