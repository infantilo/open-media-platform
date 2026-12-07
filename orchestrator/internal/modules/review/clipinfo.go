package review

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"path"
	"sort"
)

// ClipSegment ist ein freigegebenes Segment, wie es die Playout-Automation als Start-/Endmarke anbietet.
type ClipSegment struct {
	Number int    `json:"number"` // ab 1, Reihenfolge der freigegebenen Conform-Revision (wie PlayoutMarks)
	Label  string `json:"label,omitempty"`
	SomMs  int64  `json:"somMs"`
	EomMs  int64  `json:"eomMs"`
}

// ClipInfo beschreibt eine Datei für die Wahl des Wiedergabebereichs eines Playout-Events (SOM/EOM):
// Länge, Bildrate und die freigegebenen Segmente aus der Eingangskontrolle.
type ClipInfo struct {
	Known      bool          `json:"known"` // im Eingang registriert
	AssetID    string        `json:"assetId,omitempty"`
	FileName   string        `json:"fileName,omitempty"`
	Rate       *Rate         `json:"rate,omitempty"`
	DurationMs int64         `json:"durationMs,omitempty"` // 0 = unbekannt (nicht analysiert)
	StartTcMs  int64         `json:"startTcMs,omitempty"`  // Start-Timecode der Datei in ms
	Segments   []ClipSegment `json:"segments"`
	Problem    string        `json:"problem,omitempty"` // warum keine Segmente angeboten werden
}

// DecideClipInfo ist die reine Rechnung: dieselbe Segment-Nummerierung wie DecideMarks.
func DecideClipInfo(it Item, approved *Conform) ClipInfo {
	ci := ClipInfo{Known: true, AssetID: it.AssetID, FileName: it.FileName, Segments: []ClipSegment{}}
	tl := it.Timeline
	if tl == nil || tl.Rate.Num <= 0 || tl.Rate.Den <= 0 {
		ci.Problem = "Bildrate/Länge der Datei unbekannt (im Eingang nicht analysiert)"
		return ci
	}
	r := tl.Rate
	ci.Rate = &r
	ci.DurationMs = framesToMs(tl.DurationFrames, r)
	ci.StartTcMs = framesToMs(tl.StartFrames, r)
	if approved == nil {
		ci.Problem = "keine freigegebenen Segmente"
		return ci
	}
	segs := append([]Segment(nil), approved.Segments...)
	sort.SliceStable(segs, func(i, j int) bool { return segs[i].Order < segs[j].Order })
	for i, s := range segs {
		ci.Segments = append(ci.Segments, ClipSegment{Number: i + 1, Label: s.Label, SomMs: framesToMs(s.In, r), EomMs: framesToMs(s.Out, r)})
	}
	if len(ci.Segments) == 0 {
		ci.Problem = "freigegebene Revision ohne Segmente"
	}
	return ci
}

// getItemByFile sucht die zuletzt geänderte Eingangs-Datei mit diesem Namen (exakt, sonst nach Dateiname ohne Verzeichnis).
func (s *Store) getItemByFile(ctx context.Context, fileName string) (Item, error) {
	for _, name := range []string{fileName, path.Base(fileName)} {
		it, err := scanItem(s.db.QueryRowContext(ctx, `SELECT `+itemCols+itemFrom+` WHERE i.file_name=$1 ORDER BY i.created_at DESC, i.asset_id DESC LIMIT 1`, name))
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		return it, err
	}
	return Item{}, ErrNotFound
}

// ClipInfo liest Timeline und jüngste freigegebene Conform-Revision (Asset-ID vor Dateiname).
func (s *Store) ClipInfo(ctx context.Context, assetID, fileName string) (ClipInfo, error) {
	var it Item
	var err error
	if assetID != "" {
		it, err = s.GetItem(ctx, assetID)
	} else {
		it, err = s.getItemByFile(ctx, fileName)
	}
	if errors.Is(err, ErrNotFound) {
		return ClipInfo{Segments: []ClipSegment{}, Problem: "nicht im Eingang registriert"}, nil
	}
	if err != nil {
		return ClipInfo{}, err
	}
	all, err := s.ListConforms(ctx, it.AssetID) // neueste Revision zuerst
	if err != nil {
		return ClipInfo{}, err
	}
	var approved *Conform
	for i := range all {
		if all[i].State == ConformApproved {
			approved = &all[i]
			break
		}
	}
	return DecideClipInfo(it, approved), nil
}

// clipInfo: GET /api/v1/review/clip-info?assetId=…|file=… — Länge und freigegebene Segmente für den
// Event-Editor der Playout-Automation (SOM/EOM). Angeboten werden nur freigegebene Segmente; dieselbe
// Auskunft holt sich die Automation ohnehin über den Playout-Preflight (PlayoutMarks).
func (a *api) clipInfo() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		assetID, file := r.URL.Query().Get("assetId"), r.URL.Query().Get("file")
		if assetID == "" && file == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "assetId oder file erforderlich"})
			return
		}
		ci, err := a.svc.St.ClipInfo(r.Context(), assetID, file)
		if err != nil {
			a.writeErr(w, err, nil)
			return
		}
		writeJSON(w, http.StatusOK, ci)
	}
}
