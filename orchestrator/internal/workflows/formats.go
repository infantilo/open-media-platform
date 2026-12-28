package workflows

import (
	"fmt"
	"strconv"
)

// videoFormat ist ein benanntes Standard-Auflösung+Framerate-Preset
// (Nutzerwunsch 2026-07-28: "test sources brauchen einstellbares Format,
// Standardformate vorgeben, 1080p50 im Endausbau am wichtigsten, jetzt
// minimalstes Format wegen schwacher CPU") — pro Rolle wählbar (s.
// Role.Format), nicht workflow-weit wie die bestehende Settings.
// ProgramFormat (Kapitel 15, seit 2026-09-11 selbst auch ein
// benanntes Preset aus genau dieser Liste statt getrennter
// Breite/Höhe-Rohwerte): unterschiedliche Quellen im selben
// Workflow können unterschiedliche native Formate haben, ein
// Scaler-/Framerate-Converter-Node gleicht Unterschiede zwischen ihnen
// bei Bedarf aus (separater Node-Typ, nicht Teil dieser Datei).
type videoFormat struct {
	Width                uint32
	Height               uint32
	FramerateNumerator   uint32
	FramerateDenominator uint32
}

// standardFormats: bewusst nur progressive Formate (kein interlaced) —
// ein synthetisches Testbild/ein Scaler-Zielformat braucht keine
// Interlace-Semantik, das hätte nur unnötige GStreamer-Feld-Komplexität
// ohne Gegenwert gebracht. "480p25" bleibt der günstigste Eintrag
// (kleiner als der bisherige 640×480-Node-Default, für schwache Dev-
// Hardware); "1080p50" ist das im Endausbau wichtigste Zielformat.
// Nutzerwunsch 2026-07-28 ("Scaler braucht einstellbares Zielformat,
// alle gängigen Formate auswählbar") erweitert die ursprünglichen fünf
// Presets um die übrigen in Rundfunk/IP-Produktion gängigen Auflösung-
// /Framerate-Kombinationen — EU- (25/50) UND US-Familie (29.97/59.94,
// als exakte NTSC-Bruch-Framerate 30000/1001 bzw. 60000/1001, nicht
// grob auf 30/60 gerundet) sowie glatte 30/60, dazu UHD/4K. Reihenfolge
// hier ist auch die UI-Anzeigereihenfolge (StandardFormatNames).
//
// **Breite 848 statt der web-üblichen 854 bei "480p25" (live gefundener
// Bug, 2026-07-28):** 854 ist nicht durch 8 teilbar (854/8=106,75) —
// MXLs v210-Schreibpfad verlangt eine durch 8 teilbare Breite, ohne das
// bricht `MxlVideoInput::new` beim NÄCHSTEN Node in der Kette mit
// "flow_def: frame_width fehlt" (live reproduziert: source(480p25,854)
// → viewer UND source(480p25,854) → scaler schlugen beide exakt so
// fehl). Alle anderen Breiten hier (720/848/1280/1920/3840) sind
// bereits durch 8 teilbar und unauffällig.
var standardFormats = map[string]videoFormat{
	"480p25":     {Width: 848, Height: 480, FramerateNumerator: 25, FramerateDenominator: 1},
	"480p29.97":  {Width: 720, Height: 480, FramerateNumerator: 30000, FramerateDenominator: 1001},
	"576p25":     {Width: 720, Height: 576, FramerateNumerator: 25, FramerateDenominator: 1},
	"576p50":     {Width: 720, Height: 576, FramerateNumerator: 50, FramerateDenominator: 1},
	"720p25":     {Width: 1280, Height: 720, FramerateNumerator: 25, FramerateDenominator: 1},
	"720p29.97":  {Width: 1280, Height: 720, FramerateNumerator: 30000, FramerateDenominator: 1001},
	"720p50":     {Width: 1280, Height: 720, FramerateNumerator: 50, FramerateDenominator: 1},
	"720p59.94":  {Width: 1280, Height: 720, FramerateNumerator: 60000, FramerateDenominator: 1001},
	"720p60":     {Width: 1280, Height: 720, FramerateNumerator: 60, FramerateDenominator: 1},
	"1080p25":    {Width: 1920, Height: 1080, FramerateNumerator: 25, FramerateDenominator: 1},
	"1080p29.97": {Width: 1920, Height: 1080, FramerateNumerator: 30000, FramerateDenominator: 1001},
	"1080p30":    {Width: 1920, Height: 1080, FramerateNumerator: 30, FramerateDenominator: 1},
	"1080p50":    {Width: 1920, Height: 1080, FramerateNumerator: 50, FramerateDenominator: 1},
	"1080p59.94": {Width: 1920, Height: 1080, FramerateNumerator: 60000, FramerateDenominator: 1001},
	"1080p60":    {Width: 1920, Height: 1080, FramerateNumerator: 60, FramerateDenominator: 1},
	"2160p25":    {Width: 3840, Height: 2160, FramerateNumerator: 25, FramerateDenominator: 1},
	"2160p29.97": {Width: 3840, Height: 2160, FramerateNumerator: 30000, FramerateDenominator: 1001},
	"2160p30":    {Width: 3840, Height: 2160, FramerateNumerator: 30, FramerateDenominator: 1},
	"2160p50":    {Width: 3840, Height: 2160, FramerateNumerator: 50, FramerateDenominator: 1},
	"2160p59.94": {Width: 3840, Height: 2160, FramerateNumerator: 60000, FramerateDenominator: 1001},
	"2160p60":    {Width: 3840, Height: 2160, FramerateNumerator: 60, FramerateDenominator: 1},
}

var standardFormatOrder = []string{
	"480p25", "480p29.97",
	"576p25", "576p50",
	"720p25", "720p29.97", "720p50", "720p59.94", "720p60",
	"1080p25", "1080p29.97", "1080p30", "1080p50", "1080p59.94", "1080p60",
	"2160p25", "2160p29.97", "2160p30", "2160p50", "2160p59.94", "2160p60",
}

// StandardFormatNames liefert die gültigen Preset-Namen für
// Role.Format in aufsteigender Qualitätsreihenfolge (günstigstes zuerst)
// — von der UI (Formular-Dropdown) und von validate() genutzt, damit
// beide dieselbe, einzige Quelle der Wahrheit verwenden.
func StandardFormatNames() []string {
	out := make([]string, len(standardFormatOrder))
	copy(out, standardFormatOrder)
	return out
}

// formatExtraEnv übersetzt ein Role.Format-Preset in die vom Node
// gelesenen Umgebungsvariablen (OMP_WIDTH/OMP_HEIGHT wie bei der
// bestehenden Workflow-weiten Programm-Auflösung, Kapitel 15, plus neu
// OMP_FRAMERATE_NUM/OMP_FRAMERATE_DEN) — leer/unbekannt liefert nil
// (Node behält seinen eigenen Default, keine Änderung ggü. vor diesem
// Feld).
func formatExtraEnv(name string) map[string]string {
	f, ok := standardFormats[name]
	if !ok {
		return nil
	}
	return map[string]string{
		"OMP_WIDTH":         strconv.FormatUint(uint64(f.Width), 10),
		"OMP_HEIGHT":        strconv.FormatUint(uint64(f.Height), 10),
		"OMP_FRAMERATE_NUM": strconv.FormatUint(uint64(f.FramerateNumerator), 10),
		"OMP_FRAMERATE_DEN": strconv.FormatUint(uint64(f.FramerateDenominator), 10),
	}
}

// roleExtraEnv baut das per-Rolle-Env für einen Start (runStart/
// RestartRole) — merged role.Format (formatExtraEnv) und role.MixerLevels
// (Nutzerwunsch 2026-08-14: "dynamische Anzahl an Mischerebenen") additiv
// in eine NEUE Map statt extraEnv zu mutieren, aus demselben Grund wie
// zuvor bei formatExtraEnv allein: die nächste Rolle in einer Start-
// Schleife darf die Overrides der vorigen nicht versehentlich erben.
// Liefert extraEnv selbst zurück (dieselbe Map, kein Kopieren), wenn
// weder Format noch MixerLevels gesetzt sind — unverändertes Verhalten
// für den häufigen Fall ohne Rollen-Overrides.
// allowedRoleEnv: Schlüssel und erlaubte Werte für Role.Env (leere Wertemenge = beliebiger Wert ohne
// Steuerzeichen). Muss zusätzlich in host-agent/internal/commands (allowedExtraEnvKeys) stehen.
var allowedRoleEnv = map[string][]string{
	"OMP_DEINTERLACE_METHOD": {"greedyh", "greedyl", "linear", "linearblend", "vfir", "tomsmocomp", "scalerbob"},
	// Playout-Puffer (Kapitel 39): Tiefe/Wiederaufnahme/Speichergrenze in ms bzw. MiB (der Node begrenzt
	// selbst), Haltebild-Modus, Kanalzahl des Ausgangs.
	"OMP_BUFFER_MS":       nil,
	"OMP_RESUME_MS":       nil,
	"OMP_REFILL_PERMILLE": nil,
	"OMP_BUFFER_MAX_MIB":  nil,
	"OMP_AUDIO_CHANNELS":  nil,
	"OMP_HOLD_MODE":       {"last", "black"},
	// Grafik-Node (Layout-Kopplung „Fenster folgt PIP-Slot“): Vorlauf der Seite in ms (Kalibrierung gegen die Render-Latenz, 0–1500).
	"OMP_OGRAF_FOLLOW_LEAD_MS": nil,
	// Radio-Moderationsplatz (Kapitel 89): Ziele der Steuer-Nodes (Namen anderer Rollen) und Kontaktzahl des GPIO-Nodes.
	"OMP_RADIO_TARGET_LABEL": nil,
	"OMP_STUDIO_MIXER_LABEL": nil,
	"OMP_STUDIO_GPIO_LABEL":  nil,
	// Mischer: reine Ton-Rollen, die beim Start selbst auf einen offenen Kanal gelegt werden.
	"OMP_AUDIO_MIXER_AUTO_AUDIO_ROLES": nil,
	"OMP_GPIO_INPUTS":                  nil,
	"OMP_GPIO_OUTPUTS":                 nil,
	// Havarieumschalter (Kapitel 89): Fernsehbetrieb, Ausgangsformat, Notclip, Standbild
	"OMP_FAILOVER_VIDEO": {"0", "1"},
	// Kapitel 109 Stufe B: Regelsatz des Umschalters ("redundancy" = Redundanzpaar für Mischer-Primär/-Standby).
	"OMP_FAILOVER_PROFILE": {"emergency", "redundancy"},
	"OMP_FAILOVER_WIDTH":   nil,
	"OMP_FAILOVER_HEIGHT":  nil,
	"OMP_FAILOVER_FPS":     nil,
	"OMP_FAILOVER_CLIP":    nil,
	"OMP_FAILOVER_STILL":   nil,
	// Eigene GStreamer-Pipeline (Kapitel 110): Kennung der Vorlage (kein Pfad) und Startwerte; der Node prüft beides.
	"OMP_GST_TEMPLATE": nil,
	"OMP_GST_PARAMS":   nil,
	// Bildmischer: eigener Vorschau-Ausgang (PST).
	"OMP_MIXER_PST_OUTPUT": {"0", "1"},
	// Zweites Monitor-Gateway eines Workflows (z. B. Vorschaubild des Kommentators): fester, firewall-fähiger HTTPS-Port.
	"OMP_HTTPS_PORT": {"9446", "9447", "9448"},
	// Plugin-Host (Kapitel 139): Kanal-Layout und feste Latenzreserve (der Node prüft den Bereich).
	"OMP_PLUGIN_LAYOUT":          {"mono", "stereo", "5.1", "7.1", "5.1.4", "7.1.4"},
	"OMP_PLUGIN_LATENCY_RESERVE": nil,
}

// validateRoleEnv prüft Role.Env gegen die Allowlist.
func validateRoleEnv(role Role) error {
	for k, v := range role.Env {
		values, ok := allowedRoleEnv[k]
		if !ok {
			return fmt.Errorf("role %q: env key %q not allowed", role.Name, k)
		}
		valid := len(values) == 0
		for _, a := range values {
			if v == a {
				valid = true
			}
		}
		if !valid {
			return fmt.Errorf("role %q: env %s=%q invalid (allowed: %v)", role.Name, k, v, values)
		}
	}
	return nil
}

func roleExtraEnv(extraEnv map[string]string, role Role) map[string]string {
	if len(role.Env) > 0 {
		merged := make(map[string]string, len(extraEnv)+len(role.Env))
		for k, v := range extraEnv {
			merged[k] = v
		}
		for k, v := range role.Env {
			merged[k] = v
		}
		extraEnv = merged
	}
	roleFormatEnv := formatExtraEnv(role.Format)
	var mixerLevelsEnv map[string]string
	if role.MixerLevels > 0 {
		mixerLevelsEnv = map[string]string{"OMP_ME_LEVELS": strconv.Itoa(role.MixerLevels)}
	}
	if roleFormatEnv == nil && mixerLevelsEnv == nil {
		return extraEnv
	}
	merged := make(map[string]string, len(extraEnv)+len(roleFormatEnv)+len(mixerLevelsEnv))
	for k, v := range extraEnv {
		merged[k] = v
	}
	for k, v := range roleFormatEnv {
		merged[k] = v
	}
	for k, v := range mixerLevelsEnv {
		merged[k] = v
	}
	return merged
}

// FormatDimensions liefert Breite/Höhe/Framerate eines benannten Presets
// (für die Netz-Bedarfsrechnung des Schedulers) — ok=false bei leerem oder
// unbekanntem Namen.
func FormatDimensions(name string) (width, height uint32, fps float64, ok bool) {
	f, found := standardFormats[name]
	if !found || f.FramerateDenominator == 0 {
		return 0, 0, 0, false
	}
	return f.Width, f.Height, float64(f.FramerateNumerator) / float64(f.FramerateDenominator), true
}
