package newscut

import (
	"archive/tar"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func mkTar(t *testing.T, files map[string]string) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(body))
	}
	_ = tw.Close()
	return &b
}

// Übernahme der Altdaten: Projekte, fertige Ausgaben, Sprecheraufnahmen; wiederholbar, überschreibt nie, ignoriert fremde Pfade.
func TestImportTar(t *testing.T) {
	dir := t.TempDir()
	svc := New(Config{DataDir: dir, PlatformURL: "http://127.0.0.1:1"})
	const pid, rid, vid = "aa11", "bb22", "cc33"
	files := map[string]string{
		"projects/" + pid + ".json": `{"id":"aa11","title":"Altes Projekt","rate":{"num":25,"den":1},"width":640,"height":360,"doc":{"clips":[{"id":"v","track":"v","ref":"asset:x","in":0,"out":50,"at":0}]},"revision":7,"createdBy":"anna","updatedBy":"bob","updatedAt":"2026-12-01T10:00:00Z"}`,
		"renders/" + rid + ".json":  `{"id":"bb22","projectId":"aa11","revision":7,"profile":"mp4","state":"done","assetId":"A9","createdBy":"anna","createdAt":"2026-12-01T10:05:00Z","path":"/alt/bb22.mp4","doc":{"clips":[]},"title":"Altes Projekt"}`,
		"renders/dd44.json":         `{"id":"dd44","projectId":"aa11","revision":7,"profile":"mp4","state":"running","createdBy":"anna","createdAt":"2026-12-01T10:05:00Z","doc":{"clips":[]}}`,
		"voice/" + vid + ".wav":     "RIFFdaten",
		"voice/" + vid + ".json":    `{"frames":50,"rate":{"num":25,"den":1},"norm":2}`,
		"graphics-providers.json":   `{"lt":"renderer"}`,
		"../../etc/passwd":          "böse",
		"voice/../x.wav":            "böse",
		"projects/zz zz.json":       "{}",
	}
	res, err := svc.importTar(mkTar(t, files))
	if err != nil {
		t.Fatal(err)
	}
	if res.Projects != 1 || res.Renders != 1 || res.Voice != 1 || !res.Providers {
		t.Errorf("%+v", res)
	}
	ctx := context.Background()
	p, err := svc.st.get(ctx, pid)
	if err != nil || p.Title != "Altes Projekt" || p.Revision != 7 || p.UpdatedBy != "bob" || len(p.Doc.Clips) != 1 {
		t.Fatalf("Projekt: %+v %v", p, err)
	}
	rs, _ := svc.st.renders(ctx, pid)
	if len(rs) != 1 || rs[0].ID != rid || rs[0].AssetID != "A9" || rs[0].State != "done" || rs[0].Path != "/alt/bb22.mp4" {
		t.Errorf("Ausgaben: %+v", rs)
	}
	if v, err := svc.voice.Resolve("vo:" + vid); err != nil || v.Frames != 50 {
		t.Errorf("Sprecheraufnahme: %+v %v", v, err)
	}
	for _, bad := range []string{filepath.Join(dir, "..", "etc", "passwd"), filepath.Join(dir, "x.wav")} {
		if _, err := os.Stat(bad); err == nil {
			t.Errorf("fremder Pfad geschrieben: %s", bad)
		}
	}
	// zweiter Lauf: nichts wird überschrieben
	if _, err := svc.st.save(ctx, pid, "Neuer Titel", p.Doc, 7, "carl"); err != nil {
		t.Fatal(err)
	}
	res, _ = svc.importTar(mkTar(t, files))
	if res.Projects != 0 || res.Renders != 0 || res.Voice != 0 {
		t.Errorf("zweiter Lauf übernahm erneut: %+v", res)
	}
	if p, _ := svc.st.get(ctx, pid); p.Title != "Neuer Titel" {
		t.Errorf("überschrieben: %q", p.Title)
	}
}
