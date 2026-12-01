package review

import (
	"context"
	"errors"
	"fmt"
	"sort"
)

// Marks sind Start- und Endmarke eines Playout-Events in der Datei (Kapitel 112.4), in Millisekunden ab Dateianfang.
type Marks struct {
	SomMs *int64 `json:"somMs,omitempty"`
	EomMs *int64 `json:"eomMs,omitempty"`
	// Problem: Warum die verlangten Marken nicht bestimmt werden konnten (dann darf das Segment nicht gespielt werden).
	Problem string `json:"markProblem,omitempty"`
}

func framesToMs(frames int64, r Rate) int64 {
	if r.Num <= 0 || r.Den <= 0 {
		return 0
	}
	return (frames*1000*r.Den + r.Num/2) / r.Num
}

// DecideMarks ist die reine Rechnung. segment 0 = ganze Datei ab Start-Timecode somTimecodeMs (0 = Dateianfang);
// segment n ≥ 1 = n-tes Segment der freigegebenen Conform-Revision (nach Reihenfolge; In inklusiv, Out exklusiv).
func DecideMarks(tl *Timeline, approved *Conform, segment int, somTimecodeMs int64) Marks {
	if segment == 0 {
		if somTimecodeMs == 0 {
			return Marks{}
		}
		if tl == nil || tl.Rate.Num <= 0 {
			return Marks{Problem: "Start-Timecode der Datei unbekannt (Asset nicht im Eingang analysiert)"}
		}
		off := somTimecodeMs - framesToMs(tl.StartFrames, tl.Rate)
		if off < 0 || (tl.DurationFrames > 0 && off >= framesToMs(tl.DurationFrames, tl.Rate)) {
			return Marks{Problem: "Start-Timecode des Events liegt nicht in der Datei"}
		}
		return Marks{SomMs: &off}
	}
	if tl == nil || tl.Rate.Num <= 0 {
		return Marks{Problem: "Bildrate der Datei unbekannt (Asset nicht im Eingang analysiert)"}
	}
	if approved == nil {
		return Marks{Problem: "keine freigegebenen Segmente"}
	}
	segs := append([]Segment(nil), approved.Segments...)
	sort.SliceStable(segs, func(i, j int) bool { return segs[i].Order < segs[j].Order })
	if segment < 0 || segment > len(segs) {
		return Marks{Problem: fmt.Sprintf("Segment %d fehlt (freigegeben: %d)", segment, len(segs))}
	}
	s := segs[segment-1]
	in, out := framesToMs(s.In, tl.Rate), framesToMs(s.Out, tl.Rate)
	return Marks{SomMs: &in, EomMs: &out}
}

// PlayoutMarks liest Timeline und jüngste freigegebene Conform-Revision eines Assets.
func (s *Store) PlayoutMarks(ctx context.Context, assetID string, segment int, somTimecodeMs int64) (Marks, error) {
	if segment == 0 && somTimecodeMs == 0 {
		return Marks{}, nil
	}
	it, err := s.GetItem(ctx, assetID)
	if errors.Is(err, ErrNotFound) {
		return Marks{Problem: "Asset nicht im Eingang registriert"}, nil
	}
	if err != nil {
		return Marks{}, err
	}
	var approved *Conform
	if segment > 0 {
		all, err := s.ListConforms(ctx, assetID) // neueste Revision zuerst
		if err != nil {
			return Marks{}, err
		}
		for i := range all {
			if all[i].State == ConformApproved {
				approved = &all[i]
				break
			}
		}
	}
	return DecideMarks(it.Timeline, approved, segment, somTimecodeMs), nil
}
