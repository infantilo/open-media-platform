package review

import "testing"

// Ein Schnitt genau an einer Bildgrenze erzeugt keine ffmpeg-Meldung; erkannt wird er an der Dauer.
func TestShortfall(t *testing.T) {
	progress := []byte("frame=50\nout_time_us=2000000\nprogress=continue\nout_time_us=4120000\nprogress=end\n")
	got := decodedDuration(progress)
	if got != 4.12 {
		t.Fatalf("decoded = %v", got)
	}
	if s := shortfall("mxf", 8, got); s == nil || s.declared != 8 {
		t.Fatalf("halbe MXF-Datei nicht erkannt: %+v", s)
	}
	for name, s := range map[string]*shortInfo{
		"vollständig":           shortfall("mxf", 8, 7.96),
		"geschätzte Dauer (TS)": shortfall("mpegts", 8, 4),
		"keine Angabe":          shortfall("mov,mp4,m4a,3gp,3g2,mj2", 8, 0),
		"innerhalb 2 %":         shortfall("matroska,webm", 3600, 3550),
	} {
		if s != nil {
			t.Errorf("%s: %+v", name, s)
		}
	}
	// Untertitelspur darf länger laufen: ohne Spurdauern zählt die Containerdauer dann nicht.
	if d := declaredDuration(map[string]any{"duration": "90"}, map[string]any{}, nil, []map[string]any{{}}); d != 0 {
		t.Errorf("declared = %v", d)
	}
}
