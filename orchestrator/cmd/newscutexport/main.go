// Command newscutexport packt die Daten des früheren, in den Orchestrator eingebauten News Cut für den Dienst `newscut` (Fachdienste N6):
// Projekte, fertige Ausgaben (ohne Vorschauen), Voice-over-Aufnahmen und die Festlegungen der Grafik-Anbieter. Es liest nur
// (Datenbank und Dateien bleiben unverändert — Rückfall ist jederzeit möglich) und schreibt ein tar, das der Dienst mit
// `POST /api/v1/ext/newscut/import` übernimmt. Proxys werden nicht mitgenommen, sie entstehen im Dienst bei Bedarf neu.
//
//	OMP_POSTGRES_URL=postgres://… go run ./cmd/newscutexport -data ../data/newscut -out newscut.tar
package main

import (
	"archive/tar"
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type rate struct {
	Num int64 `json:"num"`
	Den int64 `json:"den"`
}

func main() {
	dsn := flag.String("dsn", os.Getenv("OMP_POSTGRES_URL"), "Postgres-Adresse (Standard: $OMP_POSTGRES_URL)")
	data := flag.String("data", "data/newscut", "Datenordner des früheren News Cut (voice/, graphics-providers.json)")
	out := flag.String("out", "newscut.tar", "Ausgabedatei")
	flag.Parse()
	if *dsn == "" {
		log.Fatal("keine Datenbankadresse (-dsn oder OMP_POSTGRES_URL)")
	}
	db, err := sql.Open("pgx", *dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	f, err := os.Create(*out)
	if err != nil {
		log.Fatal(err)
	}
	tw := tar.NewWriter(f)
	n, err := export(context.Background(), db, *data, tw)
	if err != nil {
		log.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s: %d Projekte, %d Ausgaben, %d Sprecheraufnahmen, Anbieter-Festlegungen: %v\n", *out, n.projects, n.renders, n.voice, n.providers)
}

type counts struct {
	projects, renders, voice int
	providers                bool
}

func put(tw *tar.Writer, name string, b []byte) error {
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(b)), Typeflag: tar.TypeReg, ModTime: time.Now()}); err != nil {
		return err
	}
	_, err := tw.Write(b)
	return err
}

func export(ctx context.Context, db *sql.DB, data string, tw *tar.Writer) (counts, error) {
	var c counts
	rows, err := db.QueryContext(ctx, `SELECT id, title, rate_num, rate_den, width, height, doc, revision, created_by, updated_by, updated_at FROM newscut_projects`)
	if err != nil {
		return c, err
	}
	for rows.Next() {
		var id, title, by, upd string
		var rn, rd, rev int64
		var w, h int
		var doc []byte
		var at time.Time
		if err := rows.Scan(&id, &title, &rn, &rd, &w, &h, &doc, &rev, &by, &upd, &at); err != nil {
			rows.Close()
			return c, err
		}
		b, _ := json.Marshal(map[string]any{"id": id, "title": title, "rate": rate{rn, rd}, "width": w, "height": h, "doc": json.RawMessage(doc),
			"revision": rev, "createdBy": by, "updatedBy": upd, "updatedAt": at})
		if err := put(tw, "projects/"+id+".json", b); err != nil {
			rows.Close()
			return c, err
		}
		c.projects++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return c, err
	}
	// fertige und fehlgeschlagene Ausgaben; Vorschauen sind Wegwerfware
	rows, err = db.QueryContext(ctx, `SELECT r.id, r.project_id, r.revision, r.profile, r.state, r.error, r.path, r.asset_id, r.doc, r.created_by, r.created_at, p.title
		FROM newscut_renders r JOIN newscut_projects p ON p.id = r.project_id WHERE r.profile <> 'preview' AND r.state IN ('done','failed')`)
	if err != nil {
		return c, err
	}
	for rows.Next() {
		var id, pid, profile, state, errText, path, assetID, by, title string
		var rev int64
		var doc []byte
		var at time.Time
		if err := rows.Scan(&id, &pid, &rev, &profile, &state, &errText, &path, &assetID, &doc, &by, &at, &title); err != nil {
			rows.Close()
			return c, err
		}
		b, _ := json.Marshal(map[string]any{"id": id, "projectId": pid, "revision": rev, "profile": profile, "state": state, "error": errText,
			"assetId": assetID, "createdBy": by, "createdAt": at, "path": path, "doc": json.RawMessage(doc), "title": title})
		if err := put(tw, "renders/"+id+".json", b); err != nil {
			rows.Close()
			return c, err
		}
		c.renders++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return c, err
	}
	ents, _ := os.ReadDir(filepath.Join(data, "voice"))
	for _, e := range ents {
		name := e.Name()
		if e.IsDir() || !(strings.HasSuffix(name, ".wav") || strings.HasSuffix(name, ".json")) || strings.Contains(name, ".raw.") {
			continue
		}
		fh, err := os.Open(filepath.Join(data, "voice", name))
		if err != nil {
			return c, err
		}
		st, _ := fh.Stat()
		if err := tw.WriteHeader(&tar.Header{Name: "voice/" + name, Mode: 0o600, Size: st.Size(), Typeflag: tar.TypeReg, ModTime: st.ModTime()}); err != nil {
			fh.Close()
			return c, err
		}
		_, err = io.Copy(tw, fh)
		fh.Close()
		if err != nil {
			return c, err
		}
		if strings.HasSuffix(name, ".wav") {
			c.voice++
		}
	}
	if b, err := os.ReadFile(filepath.Join(data, "graphics-providers.json")); err == nil {
		if err := put(tw, "graphics-providers.json", b); err != nil {
			return c, err
		}
		c.providers = true
	}
	return c, nil
}
