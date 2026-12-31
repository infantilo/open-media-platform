package billing

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var (
	errNotFound  = errors.New("nicht gefunden")
	errDuplicate = errors.New("diese Nummer gibt es schon")
)

// Store: die Tabellen des Moduls.
type Store struct{ db *sql.DB }

// CostCenter ist eine Kostenstelle oder Produktionsnummer.
type CostCenter struct {
	ID     string `json:"id"`
	Number string `json:"number"`
	Name   string `json:"name"`
	Kind   string `json:"kind"` // costcenter | production
	Active bool   `json:"active"`
}

// Item ist ein Posten Allgemeinkosten.
type Item struct {
	ID           string  `json:"id"`
	CostCenterID string  `json:"costCenterId"`
	Day          string  `json:"day"`
	Label        string  `json:"label"`
	Amount       float64 `json:"amount"`
	Monthly      bool    `json:"monthly"`
	// Split: "" = auf die Kostenstelle gebucht; sonst nach Nutzung auf alle Verursacher umgelegt.
	Split string `json:"split,omitempty"`
	// Basis: Bezugsgröße je Monat (z. B. 730 Stunden); der ungenutzte Anteil bleibt auf der Kostenstelle des Postens.
	Basis float64 `json:"basis,omitempty"`
	Until string  `json:"until,omitempty"`
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Store) CostCenters(ctx context.Context) ([]CostCenter, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, number, name, kind, active FROM billing_cost_centers ORDER BY number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CostCenter{}
	for rows.Next() {
		var c CostCenter
		if err := rows.Scan(&c.ID, &c.Number, &c.Name, &c.Kind, &c.Active); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SaveCostCenter legt an (ID leer) oder ändert.
func (s *Store) SaveCostCenter(ctx context.Context, c CostCenter) (CostCenter, error) {
	var taken bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_cost_centers WHERE number=$1 AND id<>$2)`, c.Number, c.ID).Scan(&taken); err != nil {
		return c, err
	}
	if taken {
		return c, errDuplicate
	}
	if c.ID == "" {
		c.ID = newID()
		_, err := s.db.ExecContext(ctx, `INSERT INTO billing_cost_centers (id, number, name, kind, active) VALUES ($1,$2,$3,$4,$5)`, c.ID, c.Number, c.Name, c.Kind, c.Active)
		return c, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE billing_cost_centers SET number=$2, name=$3, kind=$4, active=$5 WHERE id=$1`, c.ID, c.Number, c.Name, c.Kind, c.Active)
	if err != nil {
		return c, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return c, errNotFound
	}
	return c, nil
}

// DeleteCostCenter löscht nur ungenutzte: was schon gebucht ist, bleibt nachvollziehbar (dann deaktivieren).
func (s *Store) DeleteCostCenter(ctx context.Context, id string) (bool, error) {
	var used bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_usage WHERE cost_center_id=$1) OR EXISTS(SELECT 1 FROM billing_items WHERE cost_center_id=$1)`, id).Scan(&used); err != nil || used {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM billing_cost_centers WHERE id=$1`, id)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, errNotFound
	}
	return true, nil
}

func (s *Store) Assignments(ctx context.Context) (map[[2]string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT subject_type, subject_id, cost_center_id FROM billing_assignments`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[[2]string]string{}
	for rows.Next() {
		var t, id, cc string
		if err := rows.Scan(&t, &id, &cc); err != nil {
			return nil, err
		}
		out[[2]string{t, id}] = cc
	}
	return out, rows.Err()
}

// Assign ordnet zu (leere Kostenstelle = Zuordnung entfernen). Mit `from` wird Erfasstes ab dann neu aufgelöst.
func (s *Store) Assign(ctx context.Context, subjectType, subjectID, costCenter string, from *time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if costCenter == "" {
		_, err = tx.ExecContext(ctx, `DELETE FROM billing_assignments WHERE subject_type=$1 AND subject_id=$2`, subjectType, subjectID)
	} else {
		var ok bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_cost_centers WHERE id=$1)`, costCenter).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return errNotFound
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO billing_assignments (subject_type, subject_id, cost_center_id) VALUES ($1,$2,$3)
			ON CONFLICT (subject_type, subject_id) DO UPDATE SET cost_center_id=EXCLUDED.cost_center_id`, subjectType, subjectID, costCenter)
	}
	if err != nil {
		return err
	}
	if from != nil {
		b, err := newBook(ctx, tx)
		if err != nil {
			return err
		}
		// Betroffen ist, was diesen Träger in seiner Kette hat; fest Gebuchtes (Start, Zeitplan) bleibt.
		moved, err := takeRows(ctx, tx, `NOT fixed AND hour>=$1 AND $2 = ANY(string_to_array(chain,'|'))`, *from, key(subjectType, subjectID))
		if err != nil {
			return err
		}
		for _, r := range moved {
			r.u.CostCenter = b.resolve(r.u.Chain)
			if err := upsert(ctx, tx, r.hour, r.u, r.u.CostCenter, false); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// Rebook bucht Zeilen eines Verursachers von einer Kostenstelle auf eine andere, auch fest gebuchte.
func (s *Store) Rebook(ctx context.Context, subjectType, subjectID, fromCC, toCC string, from, to time.Time) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := takeRows(ctx, tx, `subject_type=$1 AND subject_id=$2 AND cost_center_id=$3 AND hour>=$4 AND hour<$5`, subjectType, subjectID, fromCC, from, to)
	if err != nil {
		return 0, err
	}
	for _, r := range rows {
		if err := upsert(ctx, tx, r.hour, r.u, toCC, true); err != nil {
			return 0, err
		}
	}
	return len(rows), tx.Commit()
}

type bookRow struct {
	hour time.Time
	u    usage
}

// takeRows entnimmt Zeilen (löscht und liefert sie), damit sie neu eingebucht werden können.
func takeRows(ctx context.Context, tx *sql.Tx, where string, args ...any) ([]bookRow, error) {
	rows, err := tx.QueryContext(ctx, `DELETE FROM billing_usage WHERE `+where+` RETURNING hour, subject_type, subject_id, subject_name, chain,
		seconds, node_seconds, core_seconds, energy_wh, energy_est_wh, runs, bytes, gb_hours, media_seconds`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []bookRow
	for rows.Next() {
		var r bookRow
		var chain string
		u := &r.u
		if err := rows.Scan(&r.hour, &u.Subject.Type, &u.Subject.ID, &u.Subject.Name, &chain, &u.Seconds, &u.NodeSeconds, &u.CoreSeconds, &u.Energy, &u.Guess, &u.Runs, &u.Bytes, &u.GBHours, &u.MediaSeconds); err != nil {
			return nil, err
		}
		u.Chain = strings.Split(chain, "|")
		out = append(out, r)
	}
	return out, rows.Err()
}

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func upsert(ctx context.Context, x execer, hour time.Time, u usage, costCenter string, fixed bool) error {
	_, err := x.ExecContext(ctx, `INSERT INTO billing_usage (hour, subject_type, subject_id, subject_name, cost_center_id, fixed, chain,
		seconds, node_seconds, core_seconds, energy_wh, energy_est_wh, runs, bytes, gb_hours, media_seconds)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
		ON CONFLICT (hour, subject_type, subject_id, cost_center_id, fixed) DO UPDATE SET subject_name=EXCLUDED.subject_name, chain=EXCLUDED.chain,
		seconds=billing_usage.seconds+EXCLUDED.seconds, node_seconds=billing_usage.node_seconds+EXCLUDED.node_seconds,
		core_seconds=billing_usage.core_seconds+EXCLUDED.core_seconds, energy_wh=billing_usage.energy_wh+EXCLUDED.energy_wh,
		energy_est_wh=billing_usage.energy_est_wh+EXCLUDED.energy_est_wh, runs=billing_usage.runs+EXCLUDED.runs,
		bytes=billing_usage.bytes+EXCLUDED.bytes, gb_hours=billing_usage.gb_hours+EXCLUDED.gb_hours,
		media_seconds=billing_usage.media_seconds+EXCLUDED.media_seconds`,
		hour, u.Subject.Type, u.Subject.ID, u.Subject.Name, costCenter, fixed, strings.Join(u.Chain, "|"),
		u.Seconds, u.NodeSeconds, u.CoreSeconds, u.Energy, u.Guess, u.Runs, u.Bytes, u.GBHours, u.MediaSeconds)
	return err
}

// resolveCC: die Kostenstelle des ersten Trägers der Kette, der eine hat.
func resolveCC(chain []string, assigned map[string]string) string {
	for _, k := range chain {
		if cc := assigned[k]; cc != "" {
			return cc
		}
	}
	return ""
}

// book ist eine Erfassung in einer Transaktion: Zuordnungen und offene Stunde einmal geladen.
type book struct {
	tx       *sql.Tx
	assigned map[string]string
	known    map[string]bool
	open     time.Time // erste nicht abgeschlossene Stunde
}

func newBook(ctx context.Context, tx *sql.Tx) (*book, error) {
	b := &book{tx: tx, assigned: map[string]string{}, known: map[string]bool{}}
	rows, err := tx.QueryContext(ctx, `SELECT subject_type || ':' || subject_id, cost_center_id FROM billing_assignments
		UNION ALL SELECT '', id FROM billing_cost_centers`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		if k == "" {
			b.known[v] = true
		} else {
			b.assigned[k] = v
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var month string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(max(month),'') FROM billing_closings`).Scan(&month); err != nil {
		return nil, err
	}
	if t, err := time.ParseInLocation(monthFmt, month, time.Local); err == nil {
		b.open = t.AddDate(0, 1, 0).UTC()
	}
	return b, nil
}

func (s *Store) begin(ctx context.Context) (*book, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	b, err := newBook(ctx, tx)
	if err != nil {
		_ = tx.Rollback()
	}
	return b, err
}

func (b *book) resolve(chain []string) string { return resolveCC(chain, b.assigned) }

// add addiert einen Abschnitt in seine Stunde; Spätes aus abgeschlossenen Monaten landet in der ersten offenen.
func (b *book) add(ctx context.Context, at time.Time, u usage) error {
	hour := at.UTC().Truncate(time.Hour)
	if hour.Before(b.open) {
		hour = b.open
	}
	if u.CostCenter != "" && b.known[u.CostCenter] {
		return upsert(ctx, b.tx, hour, u, u.CostCenter, true)
	}
	return upsert(ctx, b.tx, hour, u, b.resolve(u.Chain), false)
}

// book bucht einen abgeschlossenen Vorgang genau einmal.
func (b *book) book(ctx context.Context, f Booking) error {
	res, err := b.tx.ExecContext(ctx, `INSERT INTO billing_meters (key, done) VALUES ($1, true) ON CONFLICT (key) DO NOTHING`, f.Key)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// Noch gemeldet: nicht aufräumen, sonst käme er ein zweites Mal.
		_, err := b.tx.ExecContext(ctx, `UPDATE billing_meters SET updated_at=now() WHERE key=$1`, f.Key)
		return err
	}
	if len(f.Chain) == 0 {
		f.Chain = []string{key(f.Subject.Type, f.Subject.ID)}
	}
	return b.add(ctx, f.At, usage{Subject: f.Subject, Chain: f.Chain, CostCenter: f.CostCenter, Seconds: f.Seconds, Bytes: f.Bytes, MediaSeconds: f.MediaSeconds, Runs: f.Runs})
}

// jobDeltas macht aus Zählerständen den Zuwachs seit der letzten Erfassung. Beim allerersten Mal werden schon
// beendete Jobs nur vermerkt, nicht nachberechnet.
func (b *book) jobDeltas(ctx context.Context, jobs []Job, dt time.Duration) ([]Running, error) {
	res, err := b.tx.ExecContext(ctx, `INSERT INTO billing_meters (key, done) VALUES ('jobs-init', true) ON CONFLICT (key) DO NOTHING`)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	first := n > 0
	var out []Running
	for _, j := range jobs {
		k := "job:" + j.ID
		var wall, cpu float64
		var done bool
		err := b.tx.QueryRowContext(ctx, `SELECT wall_s, cpu_s, done FROM billing_meters WHERE key=$1`, k).Scan(&wall, &cpu, &done)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		dw, dc := max(j.WallSeconds-wall, 0), max(j.CPUSeconds-cpu, 0)
		if _, err := b.tx.ExecContext(ctx, `INSERT INTO billing_meters (key, wall_s, cpu_s, done) VALUES ($1,$2,$3,$4)
			ON CONFLICT (key) DO UPDATE SET wall_s=EXCLUDED.wall_s, cpu_s=EXCLUDED.cpu_s, done=EXCLUDED.done, updated_at=now()`, k, max(j.WallSeconds, wall), max(j.CPUSeconds, cpu), j.Done); err != nil {
			return nil, err
		}
		finished := j.Done && !done
		if (first && j.Done) || (dw == 0 && dc == 0 && !finished) {
			continue
		}
		cores := dc / dt.Seconds()
		r := Running{Subject: j.Subject, Chain: j.Chain, CostCenter: j.CostCenter, HostID: j.HostID, Cores: &cores, Seconds: &dw}
		if finished {
			r.Runs = 1
		}
		out = append(out, r)
	}
	return out, nil
}

const gigabyte, monthHours = 1e9, 730.5

// storage bucht höchstens einmal je Tag den belegten Speicher als GB × Stunden seit der letzten Messung.
func (b *book) storage(ctx context.Context, now time.Time, list func(context.Context) ([]Stored, error)) error {
	var last time.Time
	err := b.tx.QueryRowContext(ctx, `SELECT updated_at FROM billing_meters WHERE key='storage'`).Scan(&last)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	since := now.Sub(last)
	if !last.IsZero() && since < 24*time.Hour {
		return nil
	}
	if !last.IsZero() {
		stored, err := list(ctx)
		if err != nil {
			return err
		}
		hours := min(since, lookBack).Hours()
		by := map[[2]string]*usage{}
		for _, s := range stored {
			// Zeilen tragen die aufgelöste Nummer, nicht die einzelne Datei: das Buch bleibt klein.
			cc := b.resolve(s.Chain)
			k := [2]string{s.Subject.ID, cc}
			if by[k] == nil {
				by[k] = &usage{Subject: s.Subject, Chain: []string{key(SubjectStorage, s.Subject.ID)}, CostCenter: cc}
			}
			by[k].GBHours += s.Bytes / gigabyte * hours
		}
		hour := now.UTC().Truncate(time.Hour)
		if hour.Before(b.open) {
			hour = b.open
		}
		for k, u := range by {
			if err := upsert(ctx, b.tx, hour, *u, k[1], false); err != nil {
				return err
			}
		}
	}
	_, err = b.tx.ExecContext(ctx, `INSERT INTO billing_meters (key, updated_at) VALUES ('storage', $1) ON CONFLICT (key) DO UPDATE SET updated_at=EXCLUDED.updated_at`, now)
	return err
}

// Line ist die Summe eines Verursachers je Kostenstelle.
type Line struct {
	CostCenterID string  `json:"costCenterId"`
	Type         string  `json:"type"`
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Hours        float64 `json:"hours"`
	NodeHours    float64 `json:"nodeHours"`
	CoreHours    float64 `json:"coreHours"`
	KWh          float64 `json:"kWh"`
	KWhEstimated float64 `json:"kWhEstimated"`
	Runs         int     `json:"runs"`
	TransferGB   float64 `json:"transferGB"`
	GBMonths     float64 `json:"gbMonths"`
	MediaHours   float64 `json:"mediaHours"`
	// Parts: woraus sich der Betrag zusammensetzt (energy, cpu, time, job, runs, transcript, transfer, storage, share).
	Parts map[string]float64 `json:"parts,omitempty"`
	// Share: im Betrag enthaltener Anteil an umgelegten Anlagenkosten.
	Share  float64 `json:"share"`
	Amount float64 `json:"amount"`
}

// Sums liefert die Summen für [from, to).
func (s *Store) Sums(ctx context.Context, from, to time.Time) ([]Line, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT cost_center_id, subject_type, subject_id, max(subject_name), sum(seconds)/3600, sum(node_seconds)/3600, sum(core_seconds)/3600,
		sum(energy_wh)/1000, sum(energy_est_wh)/1000, sum(runs), sum(bytes)/1e9, sum(gb_hours)/730.5, sum(media_seconds)/3600 FROM billing_usage WHERE hour>=$1 AND hour<$2 GROUP BY cost_center_id, subject_type, subject_id ORDER BY cost_center_id, subject_type, max(subject_name)`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Line{}
	for rows.Next() {
		var l Line
		if err := rows.Scan(&l.CostCenterID, &l.Type, &l.ID, &l.Name, &l.Hours, &l.NodeHours, &l.CoreHours, &l.KWh, &l.KWhEstimated, &l.Runs, &l.TransferGB, &l.GBMonths, &l.MediaHours); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) Items(ctx context.Context) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, cost_center_id, to_char(day,'YYYY-MM-DD'), label, amount, monthly, split, basis, COALESCE(to_char(until,'YYYY-MM-DD'),'') FROM billing_items ORDER BY day DESC, label`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		var i Item
		if err := rows.Scan(&i.ID, &i.CostCenterID, &i.Day, &i.Label, &i.Amount, &i.Monthly, &i.Split, &i.Basis, &i.Until); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (s *Store) AddItem(ctx context.Context, i Item, actor string) (Item, error) {
	i.ID = newID()
	var until any
	if i.Until != "" {
		until = i.Until
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO billing_items (id, cost_center_id, day, label, amount, monthly, until, created_by, split, basis) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		i.ID, i.CostCenterID, i.Day, i.Label, i.Amount, i.Monthly, until, actor, i.Split, i.Basis)
	return i, err
}

func (s *Store) DeleteItem(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM billing_items WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	return nil
}

// Rate ist ein eigener Preis eines Verursachers ab einem Tag (Stunde; bei Speicher GB-Monat). 0 = ab dann der allgemeine.
type Rate struct {
	Type, ID  string
	ValidFrom string
	Price     float64
}

func (s *Store) Rates(ctx context.Context) ([]Rate, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT subject_type, subject_id, to_char(valid_from,'YYYY-MM-DD'), per_hour FROM billing_rates ORDER BY valid_from`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Rate
	for rows.Next() {
		var r Rate
		if err := rows.Scan(&r.Type, &r.ID, &r.ValidFrom, &r.Price); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ratesOn: die an diesem Tag geltenden eigenen Preise (`all` ist nach valid_from sortiert).
func ratesOn(all []Rate, day string) map[[2]string]float64 {
	out := map[[2]string]float64{}
	for _, r := range all {
		if r.ValidFrom > day {
			continue
		}
		if r.Price == 0 {
			delete(out, [2]string{r.Type, r.ID})
		} else {
			out[[2]string{r.Type, r.ID}] = r.Price
		}
	}
	return out
}

func (s *Store) SetRate(ctx context.Context, r Rate) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO billing_rates (subject_type, subject_id, valid_from, per_hour) VALUES ($1,$2,$3,$4)
		ON CONFLICT (subject_type, subject_id, valid_from) DO UPDATE SET per_hour=EXCLUDED.per_hour`, r.Type, r.ID, r.ValidFrom, r.Price)
	return err
}

// CopyAssignment überträgt Zuordnung und eigene Preise auf eine neue ID (Neustart oder Umzug eines Nodes).
func (s *Store) CopyAssignment(ctx context.Context, subjectType, oldID, newID string) error {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO billing_assignments (subject_type, subject_id, cost_center_id)
		SELECT subject_type, $3, cost_center_id FROM billing_assignments WHERE subject_type=$1 AND subject_id=$2 ON CONFLICT DO NOTHING`, subjectType, oldID, newID); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO billing_rates (subject_type, subject_id, valid_from, per_hour)
		SELECT subject_type, $3, valid_from, per_hour FROM billing_rates WHERE subject_type=$1 AND subject_id=$2 ON CONFLICT DO NOTHING`, subjectType, oldID, newID)
	return err
}

// Closing ist ein abgeschlossener Monat mit seinem festgehaltenen Bericht.
type Closing struct {
	Month    string    `json:"month"`
	ClosedBy string    `json:"closedBy"`
	ClosedAt time.Time `json:"closedAt"`
	Total    float64   `json:"total"`
	report   Report
}

func (s *Store) Closings(ctx context.Context) ([]Closing, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT month, closed_by, closed_at, report FROM billing_closings ORDER BY month`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Closing{}
	for rows.Next() {
		var c Closing
		var b []byte
		if err := rows.Scan(&c.Month, &c.ClosedBy, &c.ClosedAt, &b); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &c.report); err != nil {
			return nil, err
		}
		c.Total = c.report.Total
		out = append(out, c)
	}
	return out, rows.Err()
}

// closedUntil: letzter abgeschlossener Tag (JJJJ-MM-TT), leer ohne Abschluss.
func (s *Store) closedUntil(ctx context.Context) (string, error) {
	var month string
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(max(month),'') FROM billing_closings`).Scan(&month); err != nil || month == "" {
		return "", err
	}
	t, err := time.Parse(monthFmt, month)
	if err != nil {
		return "", err
	}
	return t.AddDate(0, 1, -1).Format(dayFmt), nil
}

// TariffVersions liefert die Tarifstände, ältester zuerst.
func (s *Store) TariffVersions(ctx context.Context, legacy func() (*Tariffs, error)) ([]TariffVersion, error) {
	read := func() ([]TariffVersion, error) {
		rows, err := s.db.QueryContext(ctx, `SELECT to_char(valid_from,'YYYY-MM-DD'), data FROM billing_tariffs ORDER BY valid_from`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []TariffVersion{}
		for rows.Next() {
			var v TariffVersion
			var b []byte
			if err := rows.Scan(&v.ValidFrom, &b); err != nil {
				return nil, err
			}
			if err := json.Unmarshal(b, &v.Tariffs); err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, rows.Err()
	}
	out, err := read()
	if err != nil || len(out) > 0 || legacy == nil {
		return out, err
	}
	// Erste Stufe hielt einen einzigen Stand als Einstellung: einmalig übernehmen.
	old, err := legacy()
	if err != nil || old == nil {
		return out, err
	}
	if err := s.SaveTariffs(ctx, TariffVersion{ValidFrom: firstDay, Tariffs: *old}, "system"); err != nil {
		return nil, err
	}
	return read()
}

func (s *Store) SaveTariffs(ctx context.Context, v TariffVersion, actor string) error {
	b, err := json.Marshal(v.Tariffs)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO billing_tariffs (valid_from, data, created_by) VALUES ($1,$2,$3)
		ON CONFLICT (valid_from) DO UPDATE SET data=EXCLUDED.data, created_by=EXCLUDED.created_by`, v.ValidFrom, b, actor)
	return err
}

// TariffAt: der an diesem Zeitpunkt geltende Stand.
func (s *Store) TariffAt(ctx context.Context, at time.Time, legacy func() (*Tariffs, error)) (Tariffs, error) {
	all, err := s.TariffVersions(ctx, legacy)
	return tariffsOn(all, at.Format(dayFmt)), err
}
