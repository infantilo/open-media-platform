package mcr

import (
	"encoding/json"
	"math"
	"strings"
)

// Leitung als Patch (Kap. 113.2/113.3, `docs/entwuerfe/ENTWURF-MCR-DYNAMIK.md` §2): neben der Hauptquelle (`transport`) beliebig
// weitere Quellen (`normalize.sources`), jede mit eigenem Normalizer; ihr Ton speist den gleichnamigen Eingang der Ton-Matrix.
// `normalize.videoSource` wählt, welche Quelle das Bild der Leitung liefert. Der Ton-zu-Bild-Versatz wird je Matrix-Ausgang
// angegeben (`offsetMs`, auch negativ); daraus entstehen Bildverzögerung (ganze Bilder) und Tonverzögerung je Ausgang.

// MaxExtraSources: weitere Quellen je Leitung.
const MaxExtraSources = 8

// SourceDef ist eine weitere Quelle. Leeres `transport` = Platzhalter (wird später zugewiesen).
type SourceDef struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Kind      string          `json:"kind,omitempty"`
	Transport json.RawMessage `json:"transport,omitempty"`
	// BaseOffsetMs: Grundversatz dieser Quelle (Ton gegenüber dem Bild der Leitung zu verzögern, ms; negativ möglich).
	BaseOffsetMs float64 `json:"baseOffsetMs,omitempty"`
}

type patchCfg struct {
	Sources     []SourceDef `json:"sources"`
	VideoSource string      `json:"videoSource"`
}

func patchOf(l Line) (patchCfg, error) {
	var p patchCfg
	if len(l.Normalize) == 0 {
		return p, nil
	}
	if err := json.Unmarshal(l.Normalize, &p); err != nil {
		return p, bad("Leitung „%s“: Quellen: %v", l.Name, err)
	}
	return p, nil
}

// sourceLine: die weitere Quelle als Leitung, damit Eingang und Normalizer wie bei der Hauptquelle gebaut werden.
func sourceLine(l Line, s SourceDef) Line {
	kind := s.Kind
	if kind == "" {
		kind = KindMXL
	}
	return Line{ID: l.ID + "-" + s.ID, Name: l.Name + " / " + s.Name, Kind: kind, Transport: s.Transport, HouseFormat: l.HouseFormat}
}

// ValidatePatch prüft die weiteren Quellen und ihre Verwendung.
func ValidatePatch(l Line) error {
	p, err := patchOf(l)
	if err != nil {
		return err
	}
	label := "Leitung „" + l.Name + "“ Quellen"
	if len(p.Sources) > MaxExtraSources {
		return bad("%s: höchstens %d weitere Quellen", label, MaxExtraSources)
	}
	var matrix *MatrixConfig
	if m, err := ParseAudioMatrix(l); err != nil {
		return err
	} else if m != nil {
		matrix = m.Config
	}
	inputs := map[string]bool{}
	if matrix != nil {
		for i, in := range matrix.Inputs {
			if i > 0 {
				inputs[strings.TrimSpace(in.Name)] = true
			}
		}
	}
	ids, names := map[string]bool{}, map[string]bool{}
	videoFound := p.VideoSource == ""
	for _, s := range p.Sources {
		name := strings.TrimSpace(s.Name)
		if !stageIDRe.MatchString(s.ID) || ids[s.ID] {
			return bad("%s: jede Quelle braucht eine eigene Kennung (a–z, 0–9, Bindestrich)", label)
		}
		if name == "" || len([]rune(name)) > 40 || names[name] {
			return bad("%s: Quelle „%s“: eigener Name (höchstens 40 Zeichen) nötig", label, s.ID)
		}
		ids[s.ID], names[name] = true, true
		if s.Kind != "" && !lineKinds[s.Kind] {
			return bad("%s: „%s“: Art „%s“ unbekannt", label, name, s.Kind)
		}
		if len(s.Transport) > 0 && string(s.Transport) != "null" && !isObject(s.Transport) {
			return bad("%s: „%s“: transport muss ein Objekt sein", label, name)
		}
		if math.IsNaN(s.BaseOffsetMs) || math.Abs(s.BaseOffsetMs) > MatrixMaxDelayMs {
			return bad("%s: „%s“: Grundversatz außerhalb ±%v ms", label, name, MatrixMaxDelayMs)
		}
		if s.ID == p.VideoSource {
			videoFound = true
		}
		if !inputs[name] && s.ID != p.VideoSource {
			return bad("%s: „%s“ wird nicht verwendet — die Ton-Matrix braucht einen gleichnamigen Eingang (oder die Quelle als Bildquelle wählen)", label, name)
		}
	}
	if !videoFound {
		return bad("%s: Bildquelle „%s“ gibt es nicht", label, p.VideoSource)
	}
	return nil
}

// ApplySkew rechnet die Versätze der Matrix-Ausgänge in Verzögerungen um. Je Ausgang gilt
// d = Grundversatz der Quelle seines ersten Kreuzpunkts + `offsetMs` + `delayMs`. Ist ein d negativ, wird das Bild um
// V = aufrunden(−kleinstes d / Bilddauer) ganze Bilder verzögert und jeder Ausgang bekommt d + V·Bilddauer.
// Rückgabe: Konfiguration für den Node (ohne `offsetMs`) und V. frameMs 0 = Bilddauer unbekannt.
func ApplySkew(c MatrixConfig, sources []SourceDef, frameMs float64) (MatrixConfig, int, error) {
	base := map[string]float64{} // Eingangs-ID → Grundversatz
	for _, in := range c.Inputs {
		for _, s := range sources {
			if strings.TrimSpace(s.Name) == strings.TrimSpace(in.Name) {
				base[in.ID] = s.BaseOffsetMs
			}
		}
	}
	d := make([]float64, len(c.Outputs))
	lowest := 0.0
	for i, o := range c.Outputs {
		for _, r := range c.Routes {
			if r.Out == o.ID {
				d[i] = base[r.In]
				break
			}
		}
		d[i] += o.OffsetMs + o.DelayMs
		lowest = math.Min(lowest, d[i])
	}
	frames := 0
	if lowest < 0 {
		if frameMs <= 0 {
			return c, 0, bad("negativer Ton-Versatz braucht ein Hausformat mit Bildrate")
		}
		frames = int(math.Ceil(-lowest/frameMs - 1e-9))
	}
	out := c
	out.Outputs = append([]MatrixPort(nil), c.Outputs...)
	for i := range out.Outputs {
		delay := math.Round((d[i]+float64(frames)*frameMs)*1000) / 1000
		delay = math.Max(delay, 0)
		if delay > MatrixMaxDelayMs {
			return c, 0, bad("Ausgang „%s“: Verzögerung %v ms über %v ms", out.Outputs[i].Name, delay, MatrixMaxDelayMs)
		}
		out.Outputs[i].DelayMs, out.Outputs[i].OffsetMs = delay, 0
	}
	return out, frames, nil
}
