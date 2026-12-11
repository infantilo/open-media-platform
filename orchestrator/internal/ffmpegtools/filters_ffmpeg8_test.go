package ffmpegtools

import "testing"

// ffmpeg 8 gibt nur noch zwei Kennzeichen je Filter aus (die Spalte „Command support“ ist entfallen).
func TestParseFiltersTwoAndThreeFlagColumns(t *testing.T) {
	got := ParseFilters("  T. = Timeline support\n ------\n T. blackdetect       V->V       Detect black.\n" +
		" .. idet              V->V       Interlace detect.\n TSC freezedetect     V->V       Detect freeze.\n")
	names := map[string]bool{}
	for _, f := range got {
		names[f.Name] = true
	}
	for _, n := range []string{"blackdetect", "idet", "freezedetect"} {
		if !names[n] {
			t.Errorf("%s fehlt: %+v", n, got)
		}
	}
	if len(got) != 3 {
		t.Errorf("erwartet 3 Filter, bekommen %d", len(got))
	}
}
