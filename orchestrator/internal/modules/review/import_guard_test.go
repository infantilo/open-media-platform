package review

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// Ein zweiter Import derselben Datei, während der erste noch läuft, wird abgewiesen
// (Doppelklick im Import-Dialog darf keinen zweiten Eintrag anlegen).
func TestImportFileRejectsConcurrentSameFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "clip.mxf"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Service{Cfg: func() Config { return Config{ImportDir: dir} }}
	full, err := filepath.EvalSymlinks(filepath.Join(dir, "clip.mxf"))
	if err != nil {
		t.Fatal(err)
	}
	s.importing.Store(full, struct{}{}) // erster Import läuft noch
	_, err = s.ImportFile(t.Context(), "clip.mxf", "", "tester")
	if !errors.Is(err, ErrDuplicate) {
		t.Fatalf("zweiter Import: err = %v, erwartet Abweisung", err)
	}
}

// blockingProbe lässt die QC-Probe (ffprobe -count_packets) hängen, bis der Kontext endet — simuliert eine lange
// QC einer großen Datei; alle anderen Aufrufe gehen an den echten Runner.
type blockingProbe struct {
	inner   Runner
	started chan struct{}
}

func (b *blockingProbe) Run(ctx context.Context, name string, args []string, onStderr func(string)) ([]byte, int, error) {
	if slices.Contains(args, "-count_packets") {
		close(b.started)
		<-ctx.Done()
		return nil, -1, ctx.Err()
	}
	return b.inner.Run(ctx, name, args, onStderr)
}

// Dieselbe Datei kommt nie zweimal in den Eingang; die Importliste markiert sie.
func TestImportFileRejectsSecondImportOfSameFile(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	first, err := e.svc.ImportFile(ctx, e.file, "Erstimport", "importer")
	if err != nil {
		t.Fatal(err)
	}
	again, err := e.svc.ImportFile(ctx, e.file, "", "importer")
	if !errors.Is(err, ErrDuplicate) || again.AssetID != first.AssetID {
		t.Fatalf("zweiter Import: err=%v item=%q, erwartet ErrDuplicate mit %q", err, again.AssetID, first.AssetID)
	}
	refs, err := e.svc.St.ItemsBySource(ctx)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range refs {
		if r.Title == "Erstimport" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("Einträge zur Datei: %d, erwartet 1 (%v)", n, refs)
	}
	// Nach dem Entfernen aus dem Eingang darf die Datei wieder importiert werden.
	if _, err := e.svc.RemoveItem(ctx, first.AssetID, "admin", true, true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ImportFile(ctx, e.file, "", "importer"); err != nil {
		t.Fatalf("Import nach Entfernen: %v", err)
	}
}

// Ein abgebrochener Import (Anfrage beendet) hinterlässt weder Eintrag noch aktives Asset.
func TestImportFileCancelledLeavesNothing(t *testing.T) {
	e := newEnv(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.svc.ImportFile(ctx, e.file, "Abbruch", "importer"); err == nil {
		t.Fatal("abgebrochener Import meldet Erfolg")
	}
	refs, _ := e.svc.St.ItemsBySource(context.Background())
	for _, r := range refs {
		if r.Title == "Abbruch" {
			t.Fatalf("Eintrag nach Abbruch übrig: %+v", r)
		}
	}
	if n, err := e.svc.ScanNew(context.Background()); err != nil || n != 0 {
		t.Fatalf("ScanNew holt den abgebrochenen Import zurück: n=%d err=%v", n, err)
	}
}

// „QC abbrechen“: wartender Auftrag → abgebrochen; laufender Auftrag → ffprobe/ffmpeg beendet, kein Bericht.
func TestCancelQCQueuedAndRunning(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	it, err := e.svc.ImportFile(ctx, e.file, "", "importer")
	if err != nil {
		t.Fatal(err)
	}
	// 1. wartend
	got, err := e.svc.CancelQC(ctx, it.AssetID, "operator")
	if err != nil || got.State != StateQCFailedToRun {
		t.Fatalf("wartend abbrechen: err=%v state=%q", err, got.State)
	}
	if _, err := e.svc.CancelQC(ctx, it.AssetID, "operator"); !errors.Is(err, ErrState) {
		t.Fatalf("zweiter Abbruch: %v, erwartet ErrState", err)
	}
	// 2. laufend
	if _, _, err := e.svc.RequestQC(ctx, it.AssetID, "operator", "", false); err != nil {
		t.Fatal(err)
	}
	bp := &blockingProbe{inner: e.svc.Tools.R, started: make(chan struct{})}
	e.svc.Tools.R = bp
	t.Cleanup(func() { e.svc.Tools.R = bp.inner })
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = e.svc.RunNextQC(ctx)
	}()
	select {
	case <-bp.started:
	case <-time.After(10 * time.Second):
		t.Fatal("QC startet nicht")
	}
	if got, err = e.svc.CancelQC(ctx, it.AssetID, "operator"); err != nil || got.State != StateQCFailedToRun {
		t.Fatalf("laufend abbrechen: err=%v state=%q", err, got.State)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Worker läuft nach dem Abbruch weiter")
	}
	jobs, _ := e.svc.St.ListJobs(ctx, it.AssetID, 5)
	if len(jobs) == 0 || jobs[0].State != JobCancelled {
		t.Fatalf("Auftrag: %+v", jobs)
	}
	got, _ = e.svc.St.GetItem(ctx, it.AssetID)
	if got.State != StateQCFailedToRun || got.QCReportID != "" {
		t.Fatalf("Eintrag nach Abbruch: state=%q report=%q", got.State, got.QCReportID)
	}
}
