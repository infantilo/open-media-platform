package engine

import (
	"math"
	"testing"
	"time"
)

func cfg() Config {
	c := DefaultConfig()
	c.WideCamera = "cam-3"
	c.Cameras = []Camera{{ID: "cam-1"}, {ID: "cam-2"}, {ID: "cam-3"}}
	c.People = []Person{
		{ID: "anna", Mic: "ch1", Shots: []Shot{{"cam-1", 0.25, 15}, {"cam-2", 0.7, 20}}},
		{ID: "ben", Mic: "ch2", Shots: []Shot{{"cam-2", 0.3, 18}}},
	}
	return c
}

// sim ist ein kleines Studio: Pegel und Gesichter als Funktionen der Zeit, ein Mischer, der gehorcht.
type sim struct {
	t       *testing.T
	e       *Engine
	now     time.Time
	in      Input
	program string // Sender am Mischer: Kamera-ID oder fremd
	cuts    []Cut
	at      []time.Duration
	fail    bool
}

var t0 = time.Unix(1000, 0)

func newSim(t *testing.T, c Config) *sim {
	return &sim{t: t, e: New(c), now: t0, in: Input{AudioOK: true, MixerOK: true, Levels: map[string]Level{}, Down: map[string]bool{},
		Faces: map[string][]Face{"cam-1": {{CenterX: 0.25}}, "cam-2": {{CenterX: 0.3}, {CenterX: 0.7}}, "cam-3": {}}}}
}

func open(db float64) Level { return Level{Db: db, Open: true} }

// run läuft ms Millisekunden in 100-ms-Schritten; f stellt vor jedem Schritt Pegel/Gesichter (ms seit Beginn des Abschnitts).
func (s *sim) run(ms int, f func(i int)) {
	for i := 0; i < ms; i += 100 {
		if f != nil {
			f(i)
		}
		p := Program{Known: true, SenderID: s.program}
		if len(s.program) > 4 && s.program[:4] == "cam-" {
			p.CameraID = s.program
		}
		s.in.Program = p
		if c := s.e.Tick(s.now, s.in); c != nil {
			if !s.fail {
				s.program = c.CameraID
				s.cuts = append(s.cuts, *c)
				s.at = append(s.at, s.now.Sub(t0))
			}
			s.e.Done(s.now, !s.fail)
		}
		s.now = s.now.Add(100 * time.Millisecond)
	}
}

func (s *sim) levels(anna, ben float64) {
	s.in.Levels["ch1"], s.in.Levels["ch2"] = open(anna), open(ben)
}

func (s *sim) want(cams ...string) {
	s.t.Helper()
	var got []string
	for _, c := range s.cuts {
		got = append(got, c.CameraID)
	}
	if len(got) != len(cams) {
		s.t.Fatalf("Schnitte %v (%+v), erwartet %v", got, s.cuts, cams)
	}
	for i := range cams {
		if got[i] != cams[i] {
			s.t.Fatalf("Schnitte %v, erwartet %v", got, cams)
		}
	}
}

func TestHoldTimeBeforeCut(t *testing.T) {
	s := newSim(t, cfg())
	s.levels(-20, -80)
	s.run(2000, nil)
	s.want("cam-1")
	if s.at[0] < 700*time.Millisecond || s.at[0] > 900*time.Millisecond || s.cuts[0].PersonID != "anna" {
		t.Fatalf("Schnitt nach %v: %+v", s.at[0], s.cuts[0])
	}
}

// Silbenpausen dürfen die Reaktionszeit nicht von vorn beginnen lassen.
func TestSyllableGapsDoNotDelay(t *testing.T) {
	s := newSim(t, cfg())
	s.run(3000, func(i int) {
		if i%500 >= 300 {
			s.levels(-60, -80)
		} else {
			s.levels(-22, -80)
		}
	})
	s.want("cam-1")
	if s.at[0] > 1100*time.Millisecond {
		t.Fatalf("erst nach %v geschnitten", s.at[0])
	}
}

func TestCoughAndKnockDoNotCut(t *testing.T) {
	s := newSim(t, cfg())
	s.program = "cam-3"
	s.run(5000, func(i int) {
		s.levels(-80, -80)
		if i == 500 || i == 600 || i == 1100 || i == 3000 { // zwei Klopfer kurz nacheinander, einer später
			s.levels(-15, -80)
		}
	})
	s.want()
}

func TestPrefersCameraWhereFaceIsVisible(t *testing.T) {
	s := newSim(t, cfg())
	s.in.Faces["cam-1"] = nil
	s.levels(-20, -80)
	s.run(1500, nil)
	s.want("cam-2")
}

// Flackernde Erkennung in der bevorzugten Kamera: kein Hin und Her bei derselben Person.
func TestFlickeringFaceDoesNotFlipCameras(t *testing.T) {
	s := newSim(t, cfg())
	s.levels(-20, -80)
	s.run(60000, func(i int) {
		if (i/1500)%2 == 0 {
			s.in.Faces["cam-1"] = []Face{{CenterX: 0.25}}
		} else {
			s.in.Faces["cam-1"] = []Face{}
		}
	})
	s.want("cam-1")
}

// Dreht sich die Person dauerhaft weg, folgt der Automat ihr auf die Kamera, die sie zeigt.
func TestLostFaceMovesToOtherShot(t *testing.T) {
	s := newSim(t, cfg())
	s.levels(-20, -80)
	s.run(5000, nil)
	s.in.Faces["cam-1"] = []Face{}
	s.run(5000, nil)
	s.want("cam-1", "cam-2")
}

func TestMinShotDuration(t *testing.T) {
	s := newSim(t, cfg())
	s.levels(-20, -80)
	s.run(1000, nil)
	s.levels(-80, -20)
	s.run(6000, nil)
	s.want("cam-1", "cam-2")
	if d := s.at[1] - s.at[0]; d < 2500*time.Millisecond || d > 2700*time.Millisecond {
		t.Fatalf("Abstand %v", d)
	}
}

// Ben hört man in Annas Mikrofon mit (−12 dB): Anna darf nicht gewählt werden, auch nicht direkt nach Bens letztem Wort.
func TestBleedIsNotASpeaker(t *testing.T) {
	s := newSim(t, cfg())
	s.levels(-32, -20)
	s.run(6000, nil)
	s.levels(-32, -80) // Nachhall/kurzer Zwischenruf nach Bens Ende
	s.run(300, nil)
	s.levels(-80, -80)
	s.run(2000, nil)
	s.want("cam-2")
}

// Ein „mhm“ des anderen unterbricht das Bild nicht.
func TestInterjectionKeepsPicture(t *testing.T) {
	s := newSim(t, cfg())
	s.run(20000, func(i int) {
		s.levels(-25, -80)
		if i%4000 >= 2000 && i%4000 < 2500 {
			s.levels(-25, -18)
		}
	})
	s.want("cam-1")
}

func TestOverlapGoesWideAndBack(t *testing.T) {
	s := newSim(t, cfg())
	s.levels(-22, -80)
	s.run(4000, nil)
	s.run(8000, func(i int) { // beide reden, mal ist der eine lauter, mal der andere
		if (i/300)%2 == 0 {
			s.levels(-20, -24)
		} else {
			s.levels(-24, -20)
		}
	})
	s.levels(-80, -22)
	s.run(4000, nil)
	s.want("cam-1", "cam-3", "cam-2")
	if s.cuts[1].Reason != "overlap" {
		t.Fatalf("%+v", s.cuts[1])
	}
}

func TestOverlapWithoutWideKeepsPicture(t *testing.T) {
	c := cfg()
	c.WideCamera = ""
	s := newSim(t, c)
	s.levels(-22, -80)
	s.run(4000, nil)
	s.run(8000, func(i int) { s.levels(-22, -22+4*float64((i/300)%2)) })
	s.want("cam-1")
}

func TestSilenceGoesWideOnce(t *testing.T) {
	s := newSim(t, cfg())
	s.levels(-20, -80)
	s.run(1000, nil)
	s.levels(-80, -80)
	s.run(7000, nil)
	s.want("cam-1")
	s.run(10000, nil)
	s.want("cam-1", "cam-3")
	if s.cuts[1].Reason != "wide" {
		t.Fatalf("%+v", s.cuts[1])
	}
}

// Fällt der Tonmischer aus, ist das keine Stille: das Bild bleibt stehen, und nach der Rückkehr zählt die Stille neu.
func TestLostLevelsAreNotSilence(t *testing.T) {
	s := newSim(t, cfg())
	s.levels(-20, -80)
	s.run(1000, nil)
	s.in.Levels, s.in.AudioOK = map[string]Level{}, false
	s.run(60000, nil)
	s.want("cam-1")
	s.in.AudioOK = true
	s.levels(-80, -80)
	s.run(7000, nil)
	s.want("cam-1")
}

// Stummes Mikrofon oder geschlossener Fader: die Person ist nicht zu hören, also auch nicht zu zeigen.
func TestClosedChannelIsIgnored(t *testing.T) {
	s := newSim(t, cfg())
	s.program = "cam-3"
	s.in.Levels["ch1"] = Level{Db: -15, Open: false}
	s.in.Levels["ch2"] = open(-80)
	s.run(5000, nil)
	s.want()
}

func TestOperatorCutIsRespected(t *testing.T) {
	s := newSim(t, cfg())
	s.levels(-20, -80)
	s.run(4000, nil)
	s.program = "cam-3" // von Hand
	s.run(20000, func(i int) {
		s.levels(-20, -80)
		if i%3000 > 2000 { // Annas Pausen heben die Wahl des Bedieners nicht auf
			s.levels(-80, -80)
		}
	})
	s.want("cam-1")
	if !s.e.Manual() {
		t.Fatal("Handbetrieb nicht gemeldet")
	}
	s.levels(-80, -20)
	s.run(2000, nil)
	s.want("cam-1", "cam-2")
	if s.e.Manual() {
		t.Fatal("Handbetrieb muss enden, wenn jemand anderes spricht")
	}
}

// Ein Zuspieler auf Sendung darf nicht weggeschnitten werden; danach geht es von selbst weiter.
func TestForeignPictureIsNotCut(t *testing.T) {
	s := newSim(t, cfg())
	s.levels(-20, -80)
	s.run(4000, nil)
	s.program = "zuspieler"
	s.levels(-80, -20)
	s.run(20000, nil)
	s.want("cam-1")
	if !s.e.Paused() {
		t.Fatal("Pause nicht gemeldet")
	}
	s.program = "cam-3"
	s.run(4000, nil)
	s.want("cam-1", "cam-2")
}

func TestArmTakesOverForeignPictureOnce(t *testing.T) {
	s := newSim(t, cfg())
	s.program = "testbild"
	s.levels(-80, -80)
	s.run(1000, nil)
	s.e.Arm(s.now, Program{Known: true, SenderID: "testbild"})
	s.run(1000, nil)
	s.program = "zuspieler" // startet vor dem ersten Wort: gilt nicht mehr
	s.levels(-20, -80)
	s.run(3000, nil)
	s.want()
	s.e.Arm(s.now, Program{Known: true, SenderID: "zuspieler"})
	s.run(3000, nil)
	s.want("cam-1")
}

// Früher galt ein misslungener Schnitt als geschaltet und wurde nie nachgeholt.
func TestFailedCutIsRetried(t *testing.T) {
	s := newSim(t, cfg())
	s.program = "cam-3"
	s.levels(-20, -80)
	s.fail = true
	s.run(3000, nil)
	if s.e.Current() != "cam-3" {
		t.Fatalf("hält %q für geschaltet", s.e.Current())
	}
	s.fail = false
	s.run(3000, nil)
	s.want("cam-1")
}

func TestNoSecondCutWhilePending(t *testing.T) {
	e := New(cfg())
	in := Input{AudioOK: true, MixerOK: true, Levels: map[string]Level{"ch1": open(-20)}}
	n := 0
	for i := 0; i < 50; i++ {
		if e.Tick(t0.Add(time.Duration(i)*100*time.Millisecond), in) != nil {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d Aufträge ohne Rückmeldung", n)
	}
}

func TestDeadCameraIsLeftAndNeverChosen(t *testing.T) {
	s := newSim(t, cfg())
	s.levels(-20, -80)
	s.run(1500, nil)
	s.in.Down["cam-1"] = true
	s.run(2000, nil) // vor Ablauf der Mindestdauer
	s.want("cam-1", "cam-2")
	if s.cuts[1].Reason != "camera" {
		t.Fatalf("%+v", s.cuts[1])
	}
	s.in.Down["cam-2"] = true
	s.run(2000, nil)
	s.want("cam-1", "cam-2", "cam-3")
	s.levels(-80, -20)
	s.run(5000, nil)
	s.want("cam-1", "cam-2", "cam-3")
}

// Verschwindet die Kamera ganz, meldet der Mischer ein leeres Programm: nicht auf Schwarz stehen bleiben.
func TestBlackAfterCameraLossIsReplaced(t *testing.T) {
	s := newSim(t, cfg())
	s.levels(-80, -20) // Ben hat nur cam-2
	s.run(4000, nil)
	s.program, s.in.Down["cam-2"] = "", true
	s.run(300, nil)
	s.want("cam-2", "cam-3")
}

func TestOperatorBlackStaysBlack(t *testing.T) {
	s := newSim(t, cfg())
	s.levels(-20, -80)
	s.run(4000, nil)
	s.program = ""
	s.run(20000, nil)
	s.want("cam-1")
	s.e.Arm(s.now, Program{Known: true})
	s.run(2000, nil)
	s.want("cam-1", "cam-1")
}

func TestSpeakerWithoutCameraGetsWide(t *testing.T) {
	c := cfg()
	c.People = append(c.People, Person{ID: "gast", Mic: "ch3"})
	s := newSim(t, c)
	s.levels(-20, -80)
	s.run(4000, nil)
	s.levels(-80, -80)
	s.in.Levels["ch3"] = open(-20)
	s.run(2000, nil)
	s.want("cam-1", "cam-3")
}

func TestWorksWithoutVision(t *testing.T) {
	s := newSim(t, cfg())
	s.in.Faces = map[string][]Face{}
	s.levels(-20, -80)
	s.run(4000, nil)
	s.levels(-80, -20)
	s.run(4000, nil)
	s.want("cam-1", "cam-2")
}

func TestSharedCameraNeedsNoCut(t *testing.T) {
	c := cfg()
	c.People[0].Shots = []Shot{{"cam-2", 0.7, 20}}
	s := newSim(t, c)
	s.levels(-20, -80)
	s.run(4000, nil)
	s.levels(-80, -20)
	s.run(4000, nil)
	s.want("cam-2")
	if s.e.person != "ben" {
		t.Fatalf("auf Sendung gilt %q", s.e.person)
	}
}

func TestValidate(t *testing.T) {
	if err := cfg().Validate(); err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]func(*Config){
		"Schwelle 0":         func(c *Config) { c.SpeakDb = 0 },
		"NaN":                func(c *Config) { c.SeparationDb = math.NaN() },
		"negative Zeit":      func(c *Config) { c.MinShotMs = -1 },
		"doppelte Kamera":    func(c *Config) { c.Cameras = append(c.Cameras, Camera{ID: "cam-1"}) },
		"fremde Totale":      func(c *Config) { c.WideCamera = "cam-9" },
		"fremde Einstellung": func(c *Config) { c.People[0].Shots[0].CameraID = "cam-9" },
	} {
		c := cfg()
		c.People[0].Shots = append([]Shot{}, c.People[0].Shots...)
		f(&c)
		if c.Validate() == nil {
			t.Errorf("%s angenommen", name)
		}
	}
}
