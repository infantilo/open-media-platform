package files

import (
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/jobwire"
)

func TestCleanableOnlyUnusedRestorableCopies(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	ago := func(d int) int64 { return now.Add(-time.Duration(d) * 24 * time.Hour).UnixMilli() }
	const abs = "/player/media/MED1.mxf"
	file := jobwire.FileEntry{Name: "MED1.mxf", Size: 1000, MTime: ago(10)}
	src := []sourceCopy{{AssetID: "a1", URI: "/archiv/MED1.mxf", Size: 1000}}
	ok := func(e jobwire.FileEntry, s []sourceCopy, p ...planItem) bool { return cleanable(abs, e, s, p, now, 3) }

	if !ok(file, src) {
		t.Fatal("unbenutzte Kopie muss weg dürfen")
	}
	if !ok(file, src, planItem{Path: "MED1.mxf", Aired: true, EndMs: ago(5)}) {
		t.Fatal("lange gesendet")
	}
	young := file
	young.MTime = ago(1)
	keep := []bool{
		ok(young, src),
		ok(file, nil), // unbekannte Datei
		ok(file, []sourceCopy{{AssetID: "a1", URI: abs, Size: 1000}}),                        // Original
		ok(file, []sourceCopy{{AssetID: "a1", URI: "/archiv/MED1.mxf", Size: 999}}),          // andere Größe
		ok(file, []sourceCopy{{AssetID: "a1", URI: "/archiv/anders.mxf", Size: 1000}}),       // anderer Name
		ok(file, src, planItem{Path: "MED1.mxf"}),                                            // verplant
		ok(file, src, planItem{AssetID: "a1"}),                                               // verplant über Asset
		ok(file, src, planItem{Path: "MED1.mxf", Aired: true, EndMs: ago(1)}),                // gerade erst gesendet
		ok(file, src, planItem{Path: "MED1.mxf", Aired: true}),                               // Zeit unbekannt
		ok(file, src, planItem{Path: "MED1.mxf", OnAir: true, Aired: false}),                 // auf Sendung
		ok(file, src, planItem{Path: "MED1.mxf", Cart: true, Aired: true, EndMs: ago(50)}),   // Cart
		ok(jobwire.FileEntry{Name: "MED1.mxf", Size: 1000, MTime: ago(10), Link: true}, src), // Verknüpfung
	}
	for i, got := range keep {
		if got {
			t.Errorf("Fall %d: Datei müsste bleiben", i)
		}
	}
}
