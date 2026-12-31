// Package engine entscheidet, welche Kamera in den Bildmischer geschaltet
// wird („Video folgt Audio“). Reine Logik ohne Netzwerk, damit sie mit
// simulierten Pegeln und Gesichtern testbar bleibt.
package engine

import (
	"fmt"
	"math"
	"strings"
)

// Shot ist eine bestätigte Einstellung: Person erscheint in dieser Kamera
// an dieser Stelle. Die Reihenfolge in Person.Shots ist die Vorliebe.
type Shot struct {
	CameraID    string  `json:"cameraId"`
	CenterX     float64 `json:"centerX"`
	SizePercent float64 `json:"sizePercent"`
}

type Person struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Mic   string `json:"mic"` // Kanal-ID im Tonmischer
	Shots []Shot `json:"shots"`
}

// Camera verbindet die Vision-ID („cam-1“) mit dem Kamera-Node im Workflow.
type Camera struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	NodeID string `json:"nodeId"`
}

type Config struct {
	Enabled    bool     `json:"enabled"`
	VideoMixer string   `json:"videoMixer"` // Node-ID des Bildmischers
	VideoLevel int      `json:"videoLevel"` // Ebene eines Mischers mit mehreren Ebenen (1 = erste)
	AudioMixer string   `json:"audioMixer"` // Node-ID des Tonmischers
	Cameras    []Camera `json:"cameras"`
	People     []Person `json:"people"`
	// WideCamera ist die Totale; leer = bei Stille bleibt das Bild stehen.
	WideCamera string `json:"wideCamera"`

	SpeakDb       float64 `json:"speakDb"`       // Sprechschwelle (dBFS)
	SpeakHoldMs   int     `json:"speakHoldMs"`   // so lange muss jemand sprechen, bevor geschnitten wird
	MinShotMs     int     `json:"minShotMs"`     // Mindestdauer einer Einstellung
	WideAfterSec  int     `json:"wideAfterSec"`  // Stille bis zur Totalen
	FaceTolerance float64 `json:"faceTolerance"` // erlaubte Abweichung der Gesichtsposition (0..1)
	// SeparationDb: So viel leiser als der lauteste Sprecher gilt ein Mikrofon als Übersprechen.
	SeparationDb float64 `json:"separationDb"`
	// OverlapWideMs: Sprechen mehrere so lange gleichzeitig, kommt die Totale (0 = nie).
	OverlapWideMs int `json:"overlapWideMs"`
}

func DefaultConfig() Config {
	return Config{VideoLevel: 1, SpeakDb: -45, SpeakHoldMs: 700, MinShotMs: 2500, WideAfterSec: 8, FaceTolerance: 0.15,
		SeparationDb: 8, OverlapWideMs: 1500}
}

// Validate weist Werte ab, mit denen der Automat nicht oder falsch schalten würde.
func (c Config) Validate() error {
	num := func(name string, v, lo, hi float64) error {
		if math.IsNaN(v) || v < lo || v > hi {
			return fmt.Errorf("%s: %v liegt nicht zwischen %v und %v", name, v, lo, hi)
		}
		return nil
	}
	for _, err := range []error{
		num("speakDb", c.SpeakDb, -80, -5),
		num("speakHoldMs", float64(c.SpeakHoldMs), 0, 10000),
		num("minShotMs", float64(c.MinShotMs), 0, 60000),
		num("wideAfterSec", float64(c.WideAfterSec), 0, 600),
		num("faceTolerance", c.FaceTolerance, 0.01, 1),
		num("separationDb", c.SeparationDb, 0, 60),
		num("overlapWideMs", float64(c.OverlapWideMs), 0, 60000),
		num("videoLevel", float64(c.VideoLevel), 1, 16),
		num("cameras", float64(len(c.Cameras)), 0, 32),
		num("people", float64(len(c.People)), 0, 64),
	} {
		if err != nil {
			return err
		}
	}
	cams, people := map[string]bool{}, map[string]bool{}
	for _, k := range c.Cameras {
		if k.ID == "" || cams[k.ID] {
			return fmt.Errorf("cameras: Kennung %q fehlt oder ist doppelt", k.ID)
		}
		if len(k.Name) > 200 {
			return fmt.Errorf("cameras: Name zu lang")
		}
		cams[k.ID] = true
	}
	for _, p := range c.People {
		if p.ID == "" || people[p.ID] {
			return fmt.Errorf("people: Kennung %q fehlt oder ist doppelt", p.ID)
		}
		if len(p.Name) > 200 {
			return fmt.Errorf("people: Name zu lang")
		}
		people[p.ID] = true
		if err := c.ValidateShots(p.Shots); err != nil {
			return err
		}
	}
	if c.WideCamera != "" && !cams[c.WideCamera] {
		return fmt.Errorf("wideCamera: Kamera %q gibt es nicht", c.WideCamera)
	}
	return nil
}

// ValidateShots prüft bestätigte Einstellungen gegen die Kameraliste.
func (c Config) ValidateShots(shots []Shot) error {
	var ids []string
	for _, k := range c.Cameras {
		ids = append(ids, k.ID)
	}
	for _, s := range shots {
		known := false
		for _, id := range ids {
			known = known || id == s.CameraID
		}
		if !known {
			return fmt.Errorf("shots: Kamera %q gibt es nicht (%s)", s.CameraID, strings.Join(ids, ", "))
		}
		if !(s.CenterX >= 0 && s.CenterX <= 1) {
			return fmt.Errorf("shots: centerX %v liegt nicht zwischen 0 und 1", s.CenterX)
		}
	}
	return nil
}

// Face entspricht der Nachricht von omp-vfa-vision.
type Face struct {
	CenterX     float64 `json:"center_x"`
	CenterY     float64 `json:"center_y"`
	SizePercent float64 `json:"size_percent"`
}
