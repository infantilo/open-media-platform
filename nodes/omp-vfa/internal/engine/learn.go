package engine

import (
	"math"
	"sort"
)

// Candidate ist ein Gesicht, das während des Sprechens an einer Stelle einer
// Kamera gesehen wurde. SeenPct = Anteil der Abtastungen, in denen es dort war.
type Candidate struct {
	CameraID    string  `json:"cameraId"`
	CenterX     float64 `json:"centerX"`
	CenterY     float64 `json:"centerY"`
	SizePercent float64 `json:"sizePercent"`
	SeenPct     int     `json:"seenPct"`
}

// mergeWithin: Treffer, die näher beieinander liegen, sind dasselbe Gesicht.
const mergeWithin = 0.08

type cluster struct {
	n          int
	sx, sy, ss float64
}

// Learner sammelt Gesichter, während eine Person spricht („Person spricht
// jetzt“ in der Einrichtung). Gesichter werden je Kamera nach ihrer Nähe
// zusammengefasst (feste Streifen teilten ein Gesicht an der Grenze auf zwei).
type Learner struct {
	speakDb float64
	samples int
	cams    map[string][]*cluster
}

func NewLearner(speakDb float64) *Learner {
	return &Learner{speakDb: speakDb, cams: map[string][]*cluster{}}
}

// Add nimmt eine Abtastung auf; zählt nur, wenn der Mikrofonpegel über der
// Sprechschwelle liegt.
func (l *Learner) Add(micDb float64, faces map[string][]Face) {
	if micDb <= l.speakDb {
		return
	}
	l.samples++
	for cam, fs := range faces {
		for _, f := range fs {
			var best *cluster
			dist := mergeWithin
			for _, c := range l.cams[cam] {
				if d := math.Abs(c.sx/float64(c.n) - f.CenterX); d <= dist {
					best, dist = c, d
				}
			}
			if best == nil {
				best = &cluster{}
				l.cams[cam] = append(l.cams[cam], best)
			}
			best.n++
			best.sx += f.CenterX
			best.sy += f.CenterY
			best.ss += f.SizePercent
		}
	}
}

func (l *Learner) Samples() int { return l.samples }

// Candidates liefert Vorschläge, die in mindestens minPct % der Sprech-
// Abtastungen zu sehen waren, nach Häufigkeit sortiert.
func (l *Learner) Candidates(minPct int) []Candidate {
	var out []Candidate
	if l.samples == 0 {
		return out
	}
	for cam, m := range l.cams {
		for _, b := range m {
			pct := min(b.n*100/l.samples, 100)
			if pct < minPct {
				continue
			}
			n := float64(b.n)
			out = append(out, Candidate{cam, round(b.sx / n), round(b.sy / n), math.Round(b.ss/n*10) / 10, pct})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SeenPct != out[j].SeenPct {
			return out[i].SeenPct > out[j].SeenPct
		}
		if out[i].CameraID != out[j].CameraID {
			return out[i].CameraID < out[j].CameraID
		}
		return out[i].CenterX < out[j].CenterX
	})
	return out
}

func round(v float64) float64 { return math.Round(v*1000) / 1000 }
