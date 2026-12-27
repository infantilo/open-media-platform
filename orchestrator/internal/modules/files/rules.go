package files

import (
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"time"
)

// Medien-Aufräumregeln (Administration → Aufräumen → Medien): welche Dateien welcher Orte nach welchen Merkmalen in den
// Papierkorb wandern. Alle gesetzten Merkmale gelten gemeinsam (UND). Die Verwendungsprüfung des Löschens (Aufnahme, Prüfung,
// Job, Planung, Sperrfenster) kommt immer dazu und lässt sich durch eine Regel nicht umgehen.

// Werte von RuleSpec.Assets, RuleSpec.PlayMode, RuleSpec.Order und Rule.Schedule.
const (
	AssetsAny    = "any"    // alle Dateien
	AssetsCopy   = "copy"   // nur Arbeitskopien: ein Asset führt dieselbe Datei an anderer Stelle
	AssetsNone   = "none"   // nur Dateien ohne Asset-Bezug
	AssetsLinked = "linked" // nur Dateien, die selbst eine Fassung eines Assets sind

	PlayAny            = "any"
	PlayNever          = "never"          // nie ausgespielt
	PlayNotSince       = "notSince"       // seit N Tagen nicht ausgespielt (oder nie)
	PlayPlayedNotSince = "playedNotSince" // ausgespielt, aber seit N Tagen nicht mehr

	OrderOldest      = "oldest"      // am längsten auf dem Datenträger zuerst
	OrderLeastPlayed = "leastPlayed" // am längsten nicht ausgespielt zuerst
	OrderLargest     = "largest"

	ScheduleManual = "manual"
	ScheduleDaily  = "daily"
	ScheduleHourly = "hourly"
)

// typeExts: Dateiarten nach Endung.
var typeExts = map[string][]string{
	"video":    {"mp4", "mov", "mxf", "mkv", "avi", "ts", "m2ts", "mpg", "mpeg", "webm", "gxf", "lxf", "m4v"},
	"audio":    {"wav", "bwf", "mp3", "aac", "flac", "m4a", "ogg", "opus", "aif", "aiff"},
	"image":    {"png", "jpg", "jpeg", "tif", "tiff", "tga", "bmp", "gif", "webp", "exr", "dpx"},
	"subtitle": {"srt", "vtt", "stl", "ttml", "ebu", "scc", "ass"},
	"document": {"pdf", "txt", "xml", "json", "csv", "doc", "docx", "xlsx", "edl", "aaf"},
}

var fileTypes = []string{"video", "audio", "image", "subtitle", "document", "other"}

func typeOf(name string) string {
	e := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	for t, exts := range typeExts {
		if slices.Contains(exts, e) {
			return t
		}
	}
	return "other"
}

// RuleSpec sind die Löschkriterien einer Regel.
type RuleSpec struct {
	// Hosts ("" = Orchestrator-Rechner) und Roots (Orts-IDs). Mindestens eines von beiden; beides gesetzt = Schnittmenge.
	Hosts []string `json:"hosts,omitempty"`
	Roots []string `json:"roots,omitempty"`
	// Folder: Unterordner je Ort ("" = ganzer Ort).
	Folder    string `json:"folder,omitempty"`
	Recursive bool   `json:"recursive"`
	// Include/Exclude: Namensmuster (*, ?) auf Dateiname oder Pfad unter dem Ort.
	Include    []string `json:"include,omitempty"`
	Exclude    []string `json:"exclude,omitempty"`
	Types      []string `json:"types,omitempty"`
	Extensions []string `json:"extensions,omitempty"`
	MinSizeMB  float64  `json:"minSizeMb,omitempty"`
	MaxSizeMB  float64  `json:"maxSizeMb,omitempty"`
	// OnDiskDays: liegt seit mindestens N Tagen auf dem Datenträger; ModifiedDays: seit N Tagen unverändert.
	OnDiskDays   int    `json:"onDiskDays,omitempty"`
	ModifiedDays int    `json:"modifiedDays,omitempty"`
	PlayMode     string `json:"playMode"`
	PlayDays     int    `json:"playDays,omitempty"`
	Assets       string `json:"assets"`
	// AssetTypes/AssetStatuses schränken Dateien mit Asset-Bezug ein (Dateien ohne Bezug passen dann nicht).
	AssetTypes    []string `json:"assetTypes,omitempty"`
	AssetStatuses []string `json:"assetStatuses,omitempty"`
	// KeepNewest: je Ordner bleiben die N neuesten passenden Dateien.
	KeepNewest int `json:"keepNewest,omitempty"`
	// FreeBelowPct/-GB: nur handeln, wenn der freie Platz des Ortes darunter liegt, und nur so viel wie nötig.
	FreeBelowPct float64 `json:"freeBelowPct,omitempty"`
	FreeBelowGB  float64 `json:"freeBelowGb,omitempty"`
	Order        string  `json:"order"`
	MaxFiles     int     `json:"maxFiles,omitempty"` // je Lauf; 0 = 500
	MaxGB        float64 `json:"maxGb,omitempty"`    // je Lauf; 0 = unbegrenzt
	// Permanent: nach dem Papierkorb sofort endgültig löschen (gibt Platz frei, nicht wiederherstellbar).
	Permanent bool `json:"permanent,omitempty"`
}

// Rule ist eine gespeicherte Regel.
type Rule struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Enabled    bool       `json:"enabled"` // nur für den Zeitplan; manuell läuft jede Regel
	Schedule   string     `json:"schedule"`
	At         string     `json:"at,omitempty"` // daily: HH:MM (Ortszeit des Orchestrators)
	EveryHours int        `json:"everyHours,omitempty"`
	Spec       RuleSpec   `json:"spec"`
	LastAuto   *time.Time `json:"lastAutoRun,omitempty"`
}

const (
	maxRunFiles     = 5000
	defaultRunFiles = 500
)

func (s *RuleSpec) normalize() {
	if s.PlayMode == "" {
		s.PlayMode = PlayAny
	}
	if s.Assets == "" {
		s.Assets = AssetsCopy
	}
	if s.Order == "" {
		s.Order = OrderOldest
	}
	s.Folder = strings.Trim(strings.TrimSpace(s.Folder), "/")
	for i, e := range s.Extensions {
		s.Extensions[i] = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(e), "."))
	}
}

// Validate prüft die Kriterien.
func (s RuleSpec) Validate() error {
	if len(s.Hosts) == 0 && len(s.Roots) == 0 {
		return fmt.Errorf("mindestens einen Host oder Ort wählen")
	}
	if slices.Contains(strings.Split(s.Folder, "/"), "..") {
		return fmt.Errorf("Ordner: „..“ ist nicht erlaubt")
	}
	if !slices.Contains([]string{PlayAny, PlayNever, PlayNotSince, PlayPlayedNotSince}, s.PlayMode) {
		return fmt.Errorf("playMode unbekannt")
	}
	if (s.PlayMode == PlayNotSince || s.PlayMode == PlayPlayedNotSince) && s.PlayDays < 1 {
		return fmt.Errorf("Ausspielung: Anzahl Tage (ab 1) angeben")
	}
	if !slices.Contains([]string{AssetsAny, AssetsCopy, AssetsNone, AssetsLinked}, s.Assets) {
		return fmt.Errorf("assets unbekannt")
	}
	if s.Assets == AssetsNone && (len(s.AssetTypes) > 0 || len(s.AssetStatuses) > 0) {
		return fmt.Errorf("„ohne Asset“ und Asset-Typ/-Status schließen sich aus")
	}
	if !slices.Contains([]string{OrderOldest, OrderLeastPlayed, OrderLargest}, s.Order) {
		return fmt.Errorf("Reihenfolge unbekannt")
	}
	for _, t := range s.Types {
		if !slices.Contains(fileTypes, t) {
			return fmt.Errorf("Dateiart %q unbekannt", t)
		}
	}
	for _, p := range append(append([]string{}, s.Include...), s.Exclude...) {
		if _, err := path.Match(p, "x"); err != nil {
			return fmt.Errorf("Namensmuster %q ist ungültig", p)
		}
	}
	if s.MinSizeMB < 0 || s.MaxSizeMB < 0 || s.OnDiskDays < 0 || s.ModifiedDays < 0 || s.PlayDays < 0 || s.KeepNewest < 0 ||
		s.FreeBelowPct < 0 || s.FreeBelowPct >= 100 || s.FreeBelowGB < 0 || s.MaxGB < 0 || s.MaxFiles < 0 || s.MaxFiles > maxRunFiles {
		return fmt.Errorf("Zahlenwert außerhalb des Bereichs (höchstens %d Dateien je Lauf)", maxRunFiles)
	}
	if s.MaxSizeMB > 0 && s.MaxSizeMB < s.MinSizeMB {
		return fmt.Errorf("Höchstgröße liegt unter der Mindestgröße")
	}
	return nil
}

// bounded: die Regel trifft nicht einfach alles, was neu ankommt.
func (s RuleSpec) bounded() bool {
	return s.OnDiskDays > 0 || s.ModifiedDays > 0 || s.PlayMode == PlayNotSince || s.PlayMode == PlayPlayedNotSince || s.FreeBelowPct > 0 || s.FreeBelowGB > 0
}

// Validate prüft Regel samt Zeitplan.
func (r Rule) Validate() error {
	if n := strings.TrimSpace(r.Name); n == "" || len(n) > 120 {
		return fmt.Errorf("Name (1–120 Zeichen) angeben")
	}
	switch r.Schedule {
	case ScheduleManual:
	case ScheduleDaily:
		if _, err := time.Parse("15:04", r.At); err != nil {
			return fmt.Errorf("Uhrzeit als HH:MM angeben")
		}
	case ScheduleHourly:
		if r.EveryHours < 1 || r.EveryHours > 24*31 {
			return fmt.Errorf("Abstand 1–744 Stunden")
		}
	default:
		return fmt.Errorf("Zeitplan unbekannt")
	}
	if r.Schedule != ScheduleManual && !r.Spec.bounded() {
		return fmt.Errorf("Ein Zeitplan verlangt ein Alters-, Ausspiel- oder Speicherplatz-Kriterium")
	}
	return r.Spec.Validate()
}

// due: ist ein Zeitplan-Lauf fällig? created begrenzt den ersten Lauf (nicht rückwirkend sofort beim Speichern).
func (r Rule) due(now time.Time) bool {
	if !r.Enabled {
		return false
	}
	switch r.Schedule {
	case ScheduleHourly:
		return r.LastAuto == nil || now.Sub(*r.LastAuto) >= time.Duration(r.EveryHours)*time.Hour
	case ScheduleDaily:
		at, err := time.Parse("15:04", r.At)
		if err != nil {
			return false
		}
		slot := time.Date(now.Year(), now.Month(), now.Day(), at.Hour(), at.Minute(), 0, 0, now.Location())
		// Nur innerhalb einer Stunde nach der Uhrzeit: ein spät gestarteter Orchestrator holt nicht mitten im Tag nach.
		return !now.Before(slot) && now.Sub(slot) < time.Hour && (r.LastAuto == nil || r.LastAuto.Before(slot))
	}
	return false
}

// fileFacts: alles, was über eine Datei bekannt ist.
type fileFacts struct {
	RootID, Rel string // Rel unter dem Ort
	Name        string
	Size        int64
	MTime       int64 // ms
	Since       int64 // ms, 0 = unbekannt
	LastPlayed  int64 // ms, 0 = nie erfasst
	IsRep       bool  // ist selbst eine Fassung eines Assets
	HasCopy     bool  // ein Asset führt dieselbe Datei an anderer Stelle
	AssetID     string
	AssetType   string
	AssetStatus string
}

func matchGlobs(globs []string, name, rel string) bool {
	for _, g := range globs {
		if ok, _ := path.Match(g, name); ok {
			return true
		}
		if ok, _ := path.Match(g, rel); ok {
			return true
		}
	}
	return false
}

// selects: Merkmale, die festlegen, welche Dateien die Regel überhaupt betrachtet (Grundmenge für KeepNewest).
func (s RuleSpec) selects(f fileFacts) bool {
	if len(s.Include) > 0 && !matchGlobs(s.Include, f.Name, f.Rel) || matchGlobs(s.Exclude, f.Name, f.Rel) {
		return false
	}
	if len(s.Types) > 0 || len(s.Extensions) > 0 {
		ext := strings.ToLower(strings.TrimPrefix(path.Ext(f.Name), "."))
		if !slices.Contains(s.Types, typeOf(f.Name)) && !slices.Contains(s.Extensions, ext) {
			return false
		}
	}
	return true
}

// matches ist die reine Entscheidung über Alter, Größe, Ausspielung und Asset-Bezug.
func (s RuleSpec) matches(f fileFacts, now time.Time) bool {
	if !s.selects(f) {
		return false
	}
	mb := float64(f.Size) / (1 << 20)
	if s.MinSizeMB > 0 && mb < s.MinSizeMB || s.MaxSizeMB > 0 && mb > s.MaxSizeMB {
		return false
	}
	before := func(ms int64, days int) bool {
		return ms > 0 && ms <= now.Add(-time.Duration(days)*24*time.Hour).UnixMilli()
	}
	if s.OnDiskDays > 0 && !before(f.Since, s.OnDiskDays) || s.ModifiedDays > 0 && !before(f.MTime, s.ModifiedDays) {
		return false
	}
	switch s.PlayMode {
	case PlayNever:
		if f.LastPlayed > 0 {
			return false
		}
	case PlayNotSince:
		if f.LastPlayed > 0 && !before(f.LastPlayed, s.PlayDays) {
			return false
		}
	case PlayPlayedNotSince:
		if !before(f.LastPlayed, s.PlayDays) {
			return false
		}
	}
	switch s.Assets {
	case AssetsCopy:
		if f.IsRep || !f.HasCopy {
			return false
		}
	case AssetsNone:
		if f.IsRep || f.AssetID != "" {
			return false
		}
	case AssetsLinked:
		if !f.IsRep {
			return false
		}
	}
	if len(s.AssetTypes) > 0 && !slices.Contains(s.AssetTypes, f.AssetType) {
		return false
	}
	if len(s.AssetStatuses) > 0 && !slices.Contains(s.AssetStatuses, f.AssetStatus) {
		return false
	}
	return true
}

// keepNewest entfernt aus candidates die Dateien, die zu den N neuesten der Grundmenge ihres Ordners gehören.
func keepNewest(all, candidates []fileFacts, n int) []fileFacts {
	if n <= 0 {
		return candidates
	}
	byDir := map[string][]fileFacts{}
	for _, f := range all {
		k := f.RootID + "|" + path.Dir(f.Rel)
		byDir[k] = append(byDir[k], f)
	}
	keep := map[string]bool{}
	for _, fs := range byDir {
		sort.Slice(fs, func(i, j int) bool { return age(fs[i]) > age(fs[j]) })
		for _, f := range fs[:min(n, len(fs))] {
			keep[f.RootID+"|"+f.Rel] = true
		}
	}
	out := candidates[:0:0]
	for _, f := range candidates {
		if !keep[f.RootID+"|"+f.Rel] {
			out = append(out, f)
		}
	}
	return out
}

func age(f fileFacts) int64 {
	if f.Since > 0 {
		return f.Since
	}
	return f.MTime
}

func orderFiles(fs []fileFacts, order string) {
	sort.SliceStable(fs, func(i, j int) bool {
		a, b := fs[i], fs[j]
		switch order {
		case OrderLargest:
			return a.Size > b.Size
		case OrderLeastPlayed:
			if a.LastPlayed != b.LastPlayed {
				return a.LastPlayed < b.LastPlayed
			}
		}
		return age(a) < age(b)
	})
}
