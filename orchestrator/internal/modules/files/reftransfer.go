// Zugriff für andere Teile des Orchestrators (Prozess-Schritt „Dateiübertragung“, Kap. 124): Übertragung zu einer Auftragskennung
// wiederfinden, abbrechen und einen Ordner für eine Muster-Auswahl lesen.
package files

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/infantilo/openmediaplatform/jobwire"
)

// Ready meldet, ob das Modul läuft (es kann abgeschaltet oder noch nicht eingehängt sein).
func (m *Module) Ready() bool { return m.db() != nil }

// TransferByRef liefert die Übertragung zu einer Auftragskennung; ok=false: es gibt keine.
func (m *Module) TransferByRef(ctx context.Context, ref string) (Transfer, bool, error) {
	var t Transfer
	var items string
	err := m.db().QueryRowContext(ctx, `SELECT id, mode, src_root_id, dst_root_id, status, total_bytes, done_bytes, files_total, files_done, files_skipped, error, items_json
		FROM file_transfers WHERE ref_key = $1`, ref).Scan(&t.ID, &t.Mode, &t.SrcRootID, &t.DstRootID, &t.Status, &t.TotalBytes, &t.DoneBytes,
		&t.FilesTotal, &t.FilesDone, &t.FilesSkipped, &t.Error, &items)
	if errors.Is(err, sql.ErrNoRows) {
		return Transfer{}, false, nil
	}
	if err != nil {
		return Transfer{}, false, err
	}
	_ = json.Unmarshal([]byte(items), &t.Items)
	return t, true, nil
}

// CancelByRefPrefix bricht alle noch laufenden Übertragungen ab, deren Auftragskennung mit prefix beginnt.
func (m *Module) CancelByRefPrefix(ctx context.Context, prefix, actor string) {
	if !m.Ready() || prefix == "" {
		return
	}
	rows, err := m.db().QueryContext(ctx, `SELECT id FROM file_transfers WHERE left(ref_key, length($1)) = $1 AND status IN ('queued','running')`, prefix)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		_ = m.CancelTransfer(id, actor)
	}
}

// maxFolderEntries begrenzt das Lesen eines Ordners für die Muster-Auswahl.
const maxFolderEntries = 20000

// ListFolder liefert die Dateien (ohne Unterordner und Verweise) eines Ordners in einem Speicherort.
func (m *Module) ListFolder(ctx context.Context, rootID, rel string) ([]jobwire.FileEntry, error) {
	root, err := GetRoot(ctx, m.db(), rootID)
	if err != nil {
		return nil, err
	}
	if rel, err = jobwire.CleanRel(rel, true); err != nil {
		return nil, err
	}
	var out []jobwire.FileEntry
	cursor := ""
	for seen := 0; seen < maxFolderEntries; {
		raw, err := m.rootOp(root, jobwire.FileOp{Op: jobwire.FileOpList, Rel: rel, Cursor: cursor, Limit: 500})
		if err != nil {
			return nil, err
		}
		var res jobwire.FileListResult
		if err := json.Unmarshal(raw, &res); err != nil {
			return nil, err
		}
		seen += len(res.Entries)
		for _, e := range res.Entries {
			if !e.IsDir && !e.Link {
				out = append(out, e)
			}
		}
		if res.Next == "" || len(res.Entries) == 0 {
			break
		}
		cursor = res.Next
	}
	return out, nil
}

// AbsPath liefert den Pfad einer Datei auf dem Host des Speicherorts.
func (m *Module) AbsPath(ctx context.Context, rootID, rel string) (string, error) {
	root, err := GetRoot(ctx, m.db(), rootID)
	if err != nil {
		return "", err
	}
	return root.Abs(rel), nil
}
