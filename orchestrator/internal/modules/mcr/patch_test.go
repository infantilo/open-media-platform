package mcr

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestApplySkewDelaysVideoOnlyAsNeeded(t *testing.T) {
	port := func(id, name string, offset float64) MatrixPort {
		return MatrixPort{ID: id, Name: name, Channels: []MatrixChan{{Label: "1"}}, OffsetMs: offset}
	}
	c := MatrixConfig{Inputs: []MatrixPort{port("i1", "Programm", 0), port("i2", "Kommentar", 0)},
		Outputs: []MatrixPort{port("pgm", "PGM", 0), port("it", "IT", -50), port("komm", "Komm", 30)},
		Routes:  []MatrixRoute{{Out: "pgm", Ch: 1, In: "i1", InCh: 1}, {Out: "it", Ch: 1, In: "i1", InCh: 1}, {Out: "komm", Ch: 1, In: "i2", InCh: 1}}}
	src := []SourceDef{{ID: "k", Name: "Kommentar", BaseOffsetMs: 90}}
	got, frames, err := ApplySkew(c, src, 40)
	if err != nil || frames != 2 {
		t.Fatalf("%d %v", frames, err)
	}
	delays := []float64{got.Outputs[0].DelayMs, got.Outputs[1].DelayMs, got.Outputs[2].DelayMs}
	// PGM: 0 + 80; IT: -50 + 80 = 30; Kommentar: 90 + 30 + 80 = 200.
	if delays[0] != 80 || delays[1] != 30 || delays[2] != 200 {
		t.Fatal(delays)
	}
	if b, _ := json.Marshal(got); strings.Contains(string(b), "offsetMs") || c.Outputs[1].OffsetMs != -50 {
		t.Fatalf("Original unverändert, Node bekommt nur delayMs: %s", b)
	}
	// Nur positive Versätze: Bild unverzögert.
	c.Outputs[1].OffsetMs = 20
	if got, frames, _ := ApplySkew(c, nil, 40); frames != 0 || got.Outputs[1].DelayMs != 20 {
		t.Fatal(frames, got.Outputs)
	}
	// Genau ein Bild; ohne Bildrate nicht rechenbar; zu groß.
	c.Outputs[1].OffsetMs = -40
	if _, frames, _ := ApplySkew(c, nil, 40); frames != 1 {
		t.Fatal(frames)
	}
	if _, _, err := ApplySkew(c, nil, 0); err == nil {
		t.Fatal("ohne Bildrate")
	}
	c.Outputs[1].OffsetMs = 6000
	if _, _, err := ApplySkew(c, nil, 40); err == nil {
		t.Fatal("zu groß")
	}
}

func patchLine(normalize string) Line {
	return Line{ID: "l1", Name: "L1", Kind: KindSRT, Transport: json.RawMessage(`{"uri":"srt://a:1","mode":"caller"}`), Normalize: json.RawMessage(normalize)}
}

const patchMatrix = `"audioMatrix":{"inputs":[{"id":"p","name":"Programm","channels":["1","2"]},{"id":"k","name":"Kommentar","channels":["1"]}],"outputs":[{"id":"o","name":"PGM","channels":["L","R"]},{"id":"c","name":"Komm","channels":["1"],"offsetMs":120}],"routes":[{"out":"o","ch":1,"in":"p","inCh":2},{"out":"o","ch":2,"in":"p","inCh":1},{"out":"c","ch":1,"in":"k","inCh":1}]}`

func TestValidatePatch(t *testing.T) {
	ok := patchLine(`{"sources":[{"id":"komm","name":"Kommentar","kind":"srt","transport":{"uri":"srt://b:2","mode":"caller"}}],` + patchMatrix + `}`)
	if err := ValidatePatch(ok); err != nil {
		t.Fatal(err)
	}
	// Platzhalter ohne transport ist erlaubt.
	if err := ValidatePatch(patchLine(`{"sources":[{"id":"komm","name":"Kommentar"}],` + patchMatrix + `}`)); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"unbenutzt":      `{"sources":[{"id":"x","name":"Extra"}],` + patchMatrix + `}`,
		"ohne Matrix":    `{"sources":[{"id":"komm","name":"Kommentar"}]}`,
		"doppelt":        `{"sources":[{"id":"komm","name":"Kommentar"},{"id":"komm","name":"B"}],` + patchMatrix + `}`,
		"Bildquelle weg": `{"videoSource":"nix",` + patchMatrix + `}`,
		"Art":            `{"sources":[{"id":"komm","name":"Kommentar","kind":"fax"}],` + patchMatrix + `}`,
	} {
		if ValidatePatch(patchLine(bad)) == nil {
			t.Error(name)
		}
	}
	// Nur als Bildquelle genutzt: erlaubt.
	if err := ValidatePatch(patchLine(`{"videoSource":"cam","sources":[{"id":"cam","name":"Kamera"}]}`)); err != nil {
		t.Fatal(err)
	}
}

func TestMaterializeBuildsExtraSources(t *testing.T) {
	l := patchLine(`{"sources":[{"id":"komm","name":"Kommentar","kind":"srt","transport":{"uri":"srt://b:2","mode":"caller"}}],` + patchMatrix + `}`)
	house := &HouseFormat{Video: &VideoHouse{Width: 1920, Height: 1080, Rate: "25", Scan: "progressive"}, Audio: &AudioHouse{Channels: 2, SampleRate: 48000}}
	e := Event{ID: "e1", Name: "E", Lines: []Line{l}}
	def, roles, envs, err := Materialize(e, house, "")
	if err != nil {
		t.Fatal(err)
	}
	lr := roles["l1"]
	sr, ok := lr.Sources["komm"]
	if !ok || sr.Input == "" || sr.Normalizer == "" || lr.Matrix == "" {
		t.Fatalf("%+v", lr)
	}
	has := func(from, to string) bool {
		for _, c := range def.Connections {
			if c.FromRole == from && c.ToRole == to {
				return true
			}
		}
		return false
	}
	if !has(sr.Input, sr.Normalizer) || !has(sr.Normalizer, lr.Matrix) {
		t.Fatalf("%+v", def.Connections)
	}
	if envs[sr.Normalizer]["OMP_HOUSE_FORMAT"] == "" || !strings.Contains(envs[lr.Matrix]["OMP_MATRIX_CONFIG"], `"delayMs":120`) {
		t.Fatalf("%v", envs[lr.Matrix])
	}
	// Negativer Versatz ohne A/V-Delay-Stufe: klare Ablehnung.
	l.Normalize = json.RawMessage(strings.Replace(string(l.Normalize), `"offsetMs":120`, `"offsetMs":-120`, 1))
	e.Lines = []Line{l}
	if _, _, _, err := Materialize(e, house, ""); err == nil || !strings.Contains(err.Error(), "A/V-Delay") {
		t.Fatalf("%v", err)
	}
	// Bild aus der zweiten Quelle: deren Normalizer steht im Leitungsausgang.
	l = patchLine(`{"videoSource":"cam","sources":[{"id":"cam","name":"Kamera","kind":"srt","transport":{"uri":"srt://c:3","mode":"caller"}}]}`)
	e.Lines = []Line{l}
	def, roles, _, err = Materialize(e, house, "")
	if err != nil {
		t.Fatal(err)
	}
	out := def.Interface.Outputs[len(def.Interface.Outputs)-1]
	if out.Members[0].Role != roles["l1"].Sources["cam"].Normalizer || out.Members[1].Role != roles["l1"].Normalizer {
		t.Fatalf("%+v", out.Members)
	}
}
