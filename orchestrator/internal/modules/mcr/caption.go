package mcr

// Sprache des Texts, der ins Multiviewer-Bild eingebrannt wird. Er steckt im Bild selbst und kann nicht je Betrachter
// folgen, darum eine Einstellung für die ganze Anlage (Standard Deutsch).

import (
	"encoding/json"
	"strings"
)

const SettingCaptionLanguage = "mcr.captionLanguage"

func (s *Service) CaptionLanguage() string {
	if s.Settings != nil {
		if b, err := s.Settings.Get(SettingCaptionLanguage); err == nil {
			var v string
			if json.Unmarshal(b, &v) == nil && v == "en" {
				return "en"
			}
		}
	}
	return "de"
}

func (s *Service) SetCaptionLanguage(v string) error {
	if v != "de" && v != "en" {
		return bad("captionLanguage: de oder en")
	}
	if s.Settings == nil {
		return bad("keine Einstellungen verfügbar")
	}
	b, _ := json.Marshal(v)
	return s.Settings.Put(SettingCaptionLanguage, b)
}

var captionWordsEN = map[string]string{"unverändert": "unchanged", "gewandelt": "converted", "blockiert": "blocked", "Fehler": "error"}

// caption: UMD-Zeile einer Leitung in der eingestellten Sprache. Der Leitungsname (erstes Glied) bleibt unangetastet.
func caption(lang, name string, norm map[string]any, d *Diagnosis) string {
	umd := UMDText(name, norm)
	if lang == "en" {
		if rest, ok := strings.CutPrefix(umd, name); ok {
			parts := strings.Split(rest, " · ")
			for i, p := range parts {
				if en, ok := captionWordsEN[p]; ok {
					parts[i] = en
				}
			}
			umd = name + strings.Join(parts, " · ")
		}
		d = d.English()
	}
	return umdWithDiagnosis(umd, d)
}
