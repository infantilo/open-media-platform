package agentaccess

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

const settingsKey = "agent.settings"

// Freitext-Gruppen, die die Administration einzeln freigeben kann (Standard: keine).
const (
	TextTitles = "titles" // Asset-Titel, Metadaten, Redaktionstexte
	TextLogs   = "logs"   // Lognachrichten, Fehlertexte, Befunde
	TextValues = "values" // Zeichenketten in Parametern und Zuständen
)

var textGroups = map[string]bool{TextTitles: true, TextLogs: true, TextValues: true}

// Settings sind die Einstellungen des KI-Zugangs (Administration).
type Settings struct {
	// KillSwitch sperrt sofort alle KI-Zugänge.
	KillSwitch bool `json:"killSwitch"`
	// HideLabels blendet auch Bezeichnungen von Nodes und Workflows aus.
	HideLabels   bool     `json:"hideLabels"`
	ReleasedText []string `json:"releasedText"`
	// SelfApprove*: darf die antragstellende Person selbst freigeben?
	SelfApproveConfig bool `json:"selfApproveConfig"`
	SelfApproveOnAir  bool `json:"selfApproveOnAir"`
	// NotifyLeadHours: Vorlauf der Ablauf-Benachrichtigung.
	NotifyLeadHours int `json:"notifyLeadHours"`
	// Ratenbegrenzung je Zugang.
	RatePerSecond int `json:"ratePerSecond"`
	Burst         int `json:"burst"`
	Concurrent    int `json:"concurrent"`
	// ConfigActions stuft einzelne Aktionen eigener Nodes von „onair“ auf „config“ herab („nodeType/name“).
	ConfigActions []string `json:"configActions"`
}

// DefaultSettings ist der sichere Ausgangszustand.
func DefaultSettings() Settings {
	return Settings{ReleasedText: []string{}, SelfApproveConfig: true, NotifyLeadHours: 24, RatePerSecond: 10, Burst: 20, Concurrent: 4, ConfigActions: []string{}}
}

// Released meldet, ob eine Freitext-Gruppe freigegeben ist.
func (s Settings) Released(group string) bool {
	for _, g := range s.ReleasedText {
		if g == group {
			return true
		}
	}
	return false
}

func (s Settings) normalized() Settings {
	d := DefaultSettings()
	clamp := func(v, def, max int) int {
		if v <= 0 {
			return def
		}
		return min(v, max)
	}
	s.NotifyLeadHours = clamp(s.NotifyLeadHours, d.NotifyLeadHours, 24*90)
	s.RatePerSecond = clamp(s.RatePerSecond, d.RatePerSecond, 100)
	s.Burst = clamp(s.Burst, d.Burst, 200)
	s.Concurrent = clamp(s.Concurrent, d.Concurrent, 32)
	out := []string{}
	seen := map[string]bool{}
	for _, g := range s.ReleasedText {
		g = strings.TrimSpace(g)
		if textGroups[g] && !seen[g] {
			seen[g] = true
			out = append(out, g)
		}
	}
	sort.Strings(out)
	s.ReleasedText = out
	actions := []string{}
	for _, a := range s.ConfigActions {
		a = strings.TrimSpace(a)
		if t, n, ok := strings.Cut(a, "/"); ok && t != "" && n != "" && !seen[a] && len(actions) < 200 {
			seen[a] = true
			actions = append(actions, a)
		}
	}
	sort.Strings(actions)
	s.ConfigActions = actions
	return s
}

// SettingsStore liest die Einstellungen mit kurzem Zwischenspeicher. Lässt sich der gespeicherte Stand nicht lesen, gilt der
// Not-Aus (im Zweifel gesperrt).
type SettingsStore struct {
	kv module.NodeSettings

	mu  sync.Mutex
	val Settings
	at  time.Time
}

const settingsCache = 2 * time.Second

// NewSettingsStore legt den Speicher an; kv darf nil sein (Standardwerte, nur für Tests).
func NewSettingsStore(kv module.NodeSettings) *SettingsStore { return &SettingsStore{kv: kv} }

// Get liefert die aktuellen Einstellungen.
func (s *SettingsStore) Get() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.at.IsZero() && time.Since(s.at) < settingsCache {
		return s.val
	}
	v := DefaultSettings()
	if s.kv != nil {
		raw, err := s.kv.Get(settingsKey)
		switch {
		case errors.Is(err, module.ErrNotFound):
		case err != nil || json.Unmarshal(raw, &v) != nil:
			v = DefaultSettings()
			v.KillSwitch = true
		}
	}
	s.val, s.at = v.normalized(), time.Now()
	return s.val
}

// Put speichert die Einstellungen; sie gelten sofort.
func (s *SettingsStore) Put(v Settings) (Settings, error) {
	v = v.normalized()
	raw, err := json.Marshal(v)
	if err != nil {
		return Settings{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kv != nil {
		if err := s.kv.Put(settingsKey, raw); err != nil {
			return Settings{}, err
		}
	}
	s.val, s.at = v, time.Now()
	return v, nil
}
