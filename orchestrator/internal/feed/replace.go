package feed

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	TargetBlock = "block"
	TargetEvent = "event"

	defaultLockMs      = 10_000
	defaultToleranceMs = 500
)

var (
	ErrNotReplaceable = errors.New("feed: not replaceable")
	ErrLocked         = errors.New("feed: too late to replace")
	// ErrUnverified: die Medien konnten nicht geprüft werden (Automation nicht erreichbar); es wird nichts getauscht.
	ErrUnverified = errors.New("feed: media could not be verified")
)

// Replacement ersetzt einen Block oder ein Event durch andere Events. Die Grundliste bleibt gespeichert.
type Replacement struct {
	ReplacementID string          `json:"replacementId" api:"required"`
	Revision      int64           `json:"revision" api:"required"`
	Events        []Event         `json:"events" api:"required"`
	Decision      json.RawMessage `json:"decision,omitempty"`
}

// Target: was ersetzt wird.
type Target struct{ Kind, Key string }

// Stored ist ein gespeicherter Ersatz.
type Stored struct {
	Target
	Replacement
	Seq     int64
	Expired bool
}

// BlockInfo: Stand eines ersetzbaren Blocks bzw. Events.
type BlockInfo struct {
	BlockKey         string     `json:"blockKey,omitempty"`
	ExternalKey      string     `json:"externalKey,omitempty"`
	Kind             string     `json:"kind,omitempty"`
	Replaceable      bool       `json:"replaceable"`
	StartsAt         *time.Time `json:"startsAt,omitempty"`
	ReplaceableUntil *time.Time `json:"replaceableUntil,omitempty"`
	DurationMs       int64      `json:"durationMs"`
	// State: default, accepted (noch nicht zugestellt), armed (bei der Automation), locked (Frist vorbei), expired; laut
	// Sendeprotokoll onair, aired (alle Events vollständig), partial (nicht alle).
	State         string `json:"state"`
	ReplacementID string `json:"replacementId,omitempty"`
	Revision      int64  `json:"revision,omitempty"`
	// AiredEvents/TotalEvents: vollständig gesendete Events laut Sendeprotokoll (nur wenn etwas davon lief).
	AiredEvents int `json:"airedEvents,omitempty"`
	TotalEvents int `json:"totalEvents,omitempty"`
}

// ReplaceResult ist die Antwort auf einen Tausch.
type ReplaceResult struct {
	BlockInfo
	Seq           int64 `json:"seq"`
	LengthDeltaMs int64 `json:"lengthDeltaMs"`
	Unchanged     bool  `json:"unchanged,omitempty"`
	DryRun        bool  `json:"dryRun,omitempty"`
}

func (d Document) duration(e Event) int64 {
	if e.DurationMs > 0 || e.Marks == nil {
		return e.DurationMs
	}
	som, eom, _ := e.Marks.MarksMs(d.fps())
	return max(eom-som, 0)
}

// span: Lage des Ziels im Abschnitt (erste Stelle, Anzahl); n = 0, wenn es das Ziel nicht gibt.
func (d Document) span(t Target) (at, n int) {
	for i, e := range d.Events {
		if (t.Kind == TargetBlock && e.BlockKey == t.Key) || (t.Kind == TargetEvent && e.ExternalKey == t.Key) {
			if n == 0 {
				at = i
			}
			n++
		}
	}
	return at, n
}

// Replace setzt den Ersatz an die Stelle des Ziels; Block-Zugehörigkeit und feste Startzeit bleiben.
func (d Document) Replace(t Target, events []Event) Document {
	at, n := d.span(t)
	if n == 0 {
		return d
	}
	block, start := d.Events[at].BlockKey, d.Events[at].Start
	in := slices.Clone(events)
	for i := range in {
		in[i].BlockKey, in[i].Start = block, nil
		in[i].Replaceable = d.Events[at].Replaceable
		if t.Kind == TargetEvent && block == "" {
			in[i].group = "ev:" + t.Key
		}
	}
	in[0].Start = start
	d.Events = slices.Concat(d.Events[:at], in, d.Events[at+n:])
	return d
}

// Effective: Grundlisten mit Vorgaben der Medien und den gültigen Ersetzungen (verschwundene Ziele bleiben ohne Wirkung).
func Effective(parts map[string]Document, media map[string]Media, repl []Stored) map[string]Document {
	out := map[string]Document{}
	for name, d := range parts {
		for _, r := range repl {
			if !r.Expired {
				d = d.Replace(r.Target, r.Events)
			}
		}
		out[name] = d.WithDefaults(media)
	}
	return out
}

// starts schätzt je externalKey den Beginn laut Liste (nach einem Halt unbekannt bis zur nächsten festen Zeit).
func starts(effective map[string]Document) map[string]time.Time {
	out := map[string]time.Time{}
	var next *int64
	for _, e := range Compose("", effective).Events {
		at := e.StartMs
		if at == nil {
			at = next
		}
		next = nil
		if at != nil {
			out[e.UID] = time.UnixMilli(*at).UTC()
			if e.Kind.T != "Hold" && e.DurationMs != nil {
				end := *at + *e.DurationMs
				next = &end
			}
		}
	}
	return out
}

// find liefert Abschnitt und Angaben zum Ziel.
func find(parts map[string]Document, t Target) (string, Document, BlockInfo, int, bool) {
	for name, d := range parts {
		at, n := d.span(t)
		if n == 0 {
			continue
		}
		info := BlockInfo{BlockKey: d.Events[at].BlockKey, State: "default"}
		lock := defaultLockMs
		for _, b := range d.Blocks {
			if b.BlockKey != info.BlockKey {
				continue
			}
			info.Kind, info.Replaceable = b.Kind, b.Replaceable
			if b.LockMs > 0 {
				lock = b.LockMs
			}
		}
		if t.Kind == TargetEvent {
			info.ExternalKey = t.Key
			info.Replaceable = info.Replaceable || d.Events[at].Replaceable
		}
		for _, e := range d.Events[at : at+n] {
			info.DurationMs += d.duration(e)
		}
		return name, d, info, lock, true
	}
	return "", Document{}, BlockInfo{}, 0, false
}

func tolerance(d Document, blockKey string) int64 {
	for _, b := range d.Blocks {
		if b.BlockKey == blockKey && b.ToleranceMs > 0 {
			return int64(b.ToleranceMs)
		}
	}
	return defaultToleranceMs
}

func replacements(ctx context.Context, q queryer, channel string) ([]Stored, error) {
	rows, err := q.QueryContext(ctx, `SELECT target_kind, target, data, seq, state FROM feed_replacements WHERE channel_id=$1 ORDER BY target_kind, target`, channel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Stored
	for rows.Next() {
		var s Stored
		var raw []byte
		var state string
		if err := rows.Scan(&s.Kind, &s.Key, &raw, &s.Seq, &state); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &s.Replacement); err != nil {
			return nil, err
		}
		s.Expired = state == "expired"
		out = append(out, s)
	}
	return out, rows.Err()
}

// List: die wirksame Liste eines Kanals, wie sie zugestellt wird.
func (s *Store) List(ctx context.Context, channel string) (ForeignList, error) {
	parts, err := s.Documents(ctx, channel)
	if err != nil {
		return ForeignList{}, err
	}
	media, err := s.Media(ctx)
	if err != nil {
		return ForeignList{}, err
	}
	repl, err := replacements(ctx, s.db, channel)
	if err != nil {
		return ForeignList{}, err
	}
	return Compose(channel, Effective(parts, media, repl)), nil
}

// MediaCheck fragt, ob die Medien dieser Events jetzt spielbar sind (Befunde je externalKey).
type MediaCheck func(ctx context.Context, list ForeignList) ([]Problem, error)

// Replace prüft und speichert einen Ersatz (r = nil: zurück zur Grundliste). Reihenfolge der Prüfungen: Ziel bekannt und
// ersetzbar, Frist, Revision, Länge, Inhalt. Ob die Automation noch tauschen kann, entscheidet sie bei der Zustellung.
func (s *Store) Replace(ctx context.Context, channel string, t Target, r *Replacement, by string, dryRun bool, check MediaCheck) (ReplaceResult, error) {
	var res ReplaceResult
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback() //nolint:errcheck
	if err := lock(ctx, tx, channel); err != nil {
		return res, err
	}
	parts, err := documents(ctx, tx, channel)
	if err != nil {
		return res, err
	}
	media, err := mediaMap(ctx, tx)
	if err != nil {
		return res, err
	}
	repl, err := replacements(ctx, tx, channel)
	if err != nil {
		return res, err
	}
	part, base, info, lockMs, ok := find(Effective(parts, media, nil), t)
	if !ok {
		return res, ErrNotFound
	}
	if !info.Replaceable {
		return res, ErrNotReplaceable
	}
	res.BlockInfo = info
	// Frist nach dem Beginn des Ziels in der derzeit wirksamen Liste.
	effective := Effective(parts, media, repl)
	first := ""
	for _, d := range effective {
		for _, e := range d.Events {
			if (t.Kind == TargetBlock && e.BlockKey == t.Key) || (t.Kind == TargetEvent && e.ExternalKey == t.Key) {
				if first == "" {
					first = e.ExternalKey
				}
			}
		}
	}
	// Ein bereits ersetztes Event steht unter neuen Schlüsseln: dann der Beginn laut Grundliste.
	at, known := starts(effective)[first]
	if !known {
		if i, n := base.span(t); n > 0 {
			at, known = starts(Effective(parts, media, nil))[base.Events[i].ExternalKey]
		}
	}
	if known {
		until := at.Add(-time.Duration(lockMs) * time.Millisecond)
		res.StartsAt, res.ReplaceableUntil = &at, &until
		if s.now().After(until) {
			return res, ErrLocked
		}
	}
	var old *Stored
	for i := range repl {
		if repl[i].Target == t {
			old = &repl[i]
		}
	}
	if r == nil {
		if old == nil {
			return res, ErrNotFound
		}
	} else {
		if r.ReplacementID == "" || len(r.ReplacementID) > 128 || r.Revision < 1 || len(r.Events) == 0 || len(r.Events) > 100 || len(r.Decision) > maxMetadata {
			return res, Invalid{{Path: "", Code: "format", Message: "replacementId (1-128), revision (>=1) and 1 to 100 events are required; decision at most 4 KiB"}}
		}
		raw, err := json.Marshal(r)
		if err != nil {
			return res, err
		}
		if old != nil {
			prev, _ := json.Marshal(old.Replacement)
			switch {
			case r.Revision == old.Revision && string(prev) == string(raw) && !old.Expired:
				st, err := s.State(ctx, channel)
				res.Seq, res.Unchanged, res.ReplacementID, res.Revision = st.Seq, true, r.ReplacementID, r.Revision
				res.State = replacementState(old.Seq, st.DeliveredSeq)
				return res, err
			case r.Revision <= old.Revision:
				return res, fmt.Errorf("%w: stored revision is %d", ErrRevision, old.Revision)
			}
		}
		// Gegen den Stand mit allen anderen Ersetzungen prüfen (Schlüssel müssen auch dort eindeutig bleiben).
		others := slices.DeleteFunc(slices.Clone(repl), func(x Stored) bool { return x.Target == t })
		effective = Effective(parts, media, others)
		replaced := effective[part].Replace(t, r.Events).WithDefaults(media)
		var length int64
		i, _ := effective[part].span(t)
		for _, e := range replaced.Events[i : i+len(r.Events)] {
			length += replaced.duration(e)
		}
		res.LengthDeltaMs = length - info.DurationMs
		if tol := tolerance(base, info.BlockKey); res.LengthDeltaMs > tol || res.LengthDeltaMs < -tol {
			return res, Invalid{{Path: "events", Code: "length-mismatch", Message: fmt.Sprintf("replacement lasts %d ms, expected %d ms (±%d)", length, info.DurationMs, tol)}}
		}
		all := map[string]Document{}
		for name, d := range effective {
			all[name] = d
		}
		all[part] = replaced
		problems := replaced.Check()
		problems = append(problems, Combine(all)...)
		if len(problems) > 0 {
			return res, Invalid(problems)
		}
		res.ReplacementID, res.Revision = r.ReplacementID, r.Revision
		if check != nil {
			i, _ := effective[part].span(t)
			only := replaced
			only.Events = replaced.Events[i : i+len(r.Events)]
			problems, err := check(ctx, Compose(channel, map[string]Document{part: only}))
			if err != nil {
				return res, fmt.Errorf("%w: %v", ErrUnverified, err)
			}
			if len(problems) > 0 {
				return res, Invalid(problems)
			}
		}
	}
	if dryRun {
		st, err := s.State(ctx, channel)
		res.Seq, res.DryRun = st.Seq, true
		return res, err
	}
	st, err := bump(ctx, tx, channel)
	if err != nil {
		return res, err
	}
	res.Seq = st.Seq
	if r == nil {
		_, err = tx.ExecContext(ctx, `DELETE FROM feed_replacements WHERE channel_id=$1 AND target_kind=$2 AND target=$3`, channel, t.Kind, t.Key)
	} else {
		raw, _ := json.Marshal(r)
		res.State = "accepted"
		_, err = tx.ExecContext(ctx, `INSERT INTO feed_replacements (channel_id, target_kind, target, replacement_id, revision, data, seq, state, updated_by, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,'active',$8,$9) ON CONFLICT (channel_id, target_kind, target) DO UPDATE SET
			replacement_id=$4, revision=$5, data=$6, seq=$7, state='active', updated_by=$8, updated_at=$9`,
			channel, t.Kind, t.Key, r.ReplacementID, r.Revision, raw, st.Seq, by, s.now().UTC())
	}
	if err != nil {
		return res, err
	}
	return res, tx.Commit()
}

// Saved ist eine Ersetzung, die bei der Automation angekommen ist.
type Saved struct {
	id   string
	rev  int64
	data []byte
	by   string
	at   time.Time
}

// Delivered liefert die zugestellte Ersetzung eines Ziels, nil wenn dort die Grundliste liegt.
func (s *Store) DeliveredReplacement(ctx context.Context, channel string, t Target) (*Saved, error) {
	var v Saved
	err := s.db.QueryRowContext(ctx, `SELECT r.replacement_id, r.revision, r.data, r.updated_by, r.updated_at
		FROM feed_replacements r JOIN feed_delivery d ON d.channel_id=r.channel_id
		WHERE r.channel_id=$1 AND r.target_kind=$2 AND r.target=$3 AND r.state='active' AND r.seq<=d.delivered_seq`,
		channel, t.Kind, t.Key).Scan(&v.id, &v.rev, &v.data, &v.by, &v.at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &v, err
}

// Restore setzt nach einem abgelehnten Spätversuch (Tausch oder Rücknahme) den Stand zurück, den die Automation sendet.
func (s *Store) Restore(ctx context.Context, channel string, t Target, v *Saved) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if err := lock(ctx, tx, channel); err != nil {
		return err
	}
	st, err := bump(ctx, tx, channel)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO feed_replacements (channel_id, target_kind, target, replacement_id, revision, data, seq, state, updated_by, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'active',$8,$9) ON CONFLICT (channel_id, target_kind, target) DO UPDATE SET
		replacement_id=$4, revision=$5, data=$6, seq=$7, state='active', updated_by=$8, updated_at=$9`,
		channel, t.Kind, t.Key, v.id, v.rev, v.data, st.Seq, v.by, v.at); err != nil {
		return err
	}
	return tx.Commit()
}

func replacementState(seq, delivered int64) string {
	if delivered >= seq {
		return "armed"
	}
	return "accepted"
}

// Expire verwirft die Ersetzungen gesperrter Blöcke, die noch nie angekommen waren (die Grundliste läuft).
func (s *Store) Expire(ctx context.Context, channel string, blocks []string, delivered int64) ([]string, error) {
	repl, err := replacements(ctx, s.db, channel)
	if err != nil {
		return nil, err
	}
	parts, err := s.Documents(ctx, channel)
	if err != nil {
		return nil, err
	}
	var expired []string
	for _, r := range repl {
		if r.Expired || r.Seq <= delivered {
			continue
		}
		block := r.Key
		if r.Kind == TargetEvent {
			block = "ev:" + r.Key
			for _, d := range parts {
				if i, n := d.span(r.Target); n > 0 && d.Events[i].BlockKey != "" {
					block = d.Events[i].BlockKey
				}
			}
		}
		if !slices.Contains(blocks, block) {
			continue
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE feed_replacements SET state='expired' WHERE channel_id=$1 AND target_kind=$2 AND target=$3`, channel, r.Kind, r.Key); err != nil {
			return nil, err
		}
		expired = append(expired, strings.Join([]string{r.Kind, r.Key}, " "))
	}
	if len(expired) > 0 {
		if _, err := s.db.ExecContext(ctx, `UPDATE feed_delivery SET seq=seq+1 WHERE channel_id=$1`, channel); err != nil {
			return nil, err
		}
	}
	return expired, nil
}

// Blocks: alle Blöcke und einzeln ersetzbaren Events mit Beginn in [from, to] (Null = unbegrenzt).
func (s *Store) Blocks(ctx context.Context, channel string, from, to time.Time) ([]BlockInfo, error) {
	parts, err := s.Documents(ctx, channel)
	if err != nil {
		return nil, err
	}
	media, err := s.Media(ctx)
	if err != nil {
		return nil, err
	}
	repl, err := replacements(ctx, s.db, channel)
	if err != nil {
		return nil, err
	}
	st, err := s.State(ctx, channel)
	if err != nil {
		return nil, err
	}
	plain := Effective(parts, media, nil)
	at := starts(plain)
	var targets []struct {
		t     Target
		first string
	}
	for _, d := range plain {
		seen := map[string]bool{}
		for _, e := range d.Events {
			if e.BlockKey != "" && !seen[e.BlockKey] {
				seen[e.BlockKey] = true
				targets = append(targets, struct {
					t     Target
					first string
				}{Target{TargetBlock, e.BlockKey}, e.ExternalKey})
			}
			if e.Replaceable {
				targets = append(targets, struct {
					t     Target
					first string
				}{Target{TargetEvent, e.ExternalKey}, e.ExternalKey})
			}
		}
	}
	out := []BlockInfo{}
	for _, x := range targets {
		_, _, info, lockMs, ok := find(plain, x.t)
		if !ok {
			continue
		}
		if start, known := at[x.first]; known {
			if (!from.IsZero() && start.Before(from)) || (!to.IsZero() && start.After(to)) {
				continue
			}
			until := start.Add(-time.Duration(lockMs) * time.Millisecond)
			info.StartsAt, info.ReplaceableUntil = &start, &until
		}
		if x.t.Kind == TargetBlock {
			info.ExternalKey = ""
		}
		for _, r := range repl {
			if r.Target != x.t {
				continue
			}
			info.ReplacementID, info.Revision = r.ReplacementID, r.Revision
			info.State = replacementState(r.Seq, st.DeliveredSeq)
			if r.Expired {
				info.State = "expired"
			}
		}
		if info.State == "default" && info.ReplaceableUntil != nil && s.now().After(*info.ReplaceableUntil) {
			info.State = "locked"
		}
		if info.StartsAt != nil {
			if err := s.proof(ctx, channel, Effective(parts, media, repl), x.t, &info); err != nil {
				return nil, err
			}
		}
		out = append(out, info)
	}
	slices.SortFunc(out, func(a, b BlockInfo) int {
		var x, y time.Time
		if a.StartsAt != nil {
			x = *a.StartsAt
		}
		if b.StartsAt != nil {
			y = *b.StartsAt
		}
		return x.Compare(y)
	})
	return out, nil
}

// Expired: wurde dieser Ersatz als zu spät verworfen (auch durch die laufende Zustellung)?
func (s *Store) Expired(ctx context.Context, channel string, t Target) bool {
	var state string
	err := s.db.QueryRowContext(ctx, `SELECT state FROM feed_replacements WHERE channel_id=$1 AND target_kind=$2 AND target=$3`, channel, t.Kind, t.Key).Scan(&state)
	return err == nil && state == "expired"
}

// Ran: ein Lauf eines Events laut Sendeprotokoll.
type Ran struct {
	Status string
	Full   bool
}

// judge: Zustand eines Ziels aus den Läufen seiner Events (ohne Läufe bleibt state).
func judge(state string, keys []string, runs map[string]Ran, over bool) (string, int) {
	full, seen, running := 0, 0, false
	for _, k := range keys {
		r, ok := runs[k]
		if !ok {
			continue
		}
		seen++
		if r.Status == "RUNNING" {
			running = true
		} else if r.Full {
			full++
		}
	}
	switch {
	case seen == 0:
		return state, 0
	case running:
		return "onair", full
	case full == len(keys):
		return "aired", full
	case over:
		return "partial", full
	}
	return "onair", full
}

// proof ergänzt, was laut Sendeprotokoll tatsächlich lief (ein Lauf gilt als vollständig ab Plandauer − 1 s).
func (s *Store) proof(ctx context.Context, channel string, effective map[string]Document, t Target, info *BlockInfo) error {
	var keys []string
	for _, d := range effective {
		i, n := d.span(t)
		// Ein ersetztes Einzel-Event steht unter neuen Schlüsseln.
		if n == 0 && t.Kind == TargetEvent {
			for _, e := range d.Events {
				if e.group == "ev:"+t.Key {
					keys = append(keys, e.ExternalKey)
				}
			}
			continue
		}
		for _, e := range d.Events[i : i+n] {
			keys = append(keys, e.ExternalKey)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT detail->>'externalKey', status,
		COALESCE(planned_duration_ms IS NULL OR EXTRACT(EPOCH FROM (actual_end - actual_start)) * 1000 >= planned_duration_ms - 1000, false)
		FROM playout_asrun WHERE channel_id=$1 AND kind='primary' AND recorded_at >= $2 AND detail->>'externalKey' = ANY($3)
		ORDER BY recorded_at`, channel, info.StartsAt.Add(-12*time.Hour), keys)
	if err != nil {
		return err
	}
	defer rows.Close()
	runs := map[string]Ran{}
	for rows.Next() {
		var key string
		var r Ran
		if err := rows.Scan(&key, &r.Status, &r.Full); err != nil {
			return err
		}
		r.Full = r.Full && r.Status == "COMPLETED"
		runs[key] = r
	}
	if err := rows.Err(); err != nil {
		return err
	}
	over := s.now().After(info.StartsAt.Add(time.Duration(info.DurationMs+5000) * time.Millisecond))
	state, full := judge(info.State, keys, runs, over)
	if state != info.State {
		info.State, info.AiredEvents, info.TotalEvents = state, full, len(keys)
	}
	return nil
}
