package federation

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// OutputRef ist ein benannter Workflow-Ausgang. Er bleibt lokal: kein Feld davon außer Medien, Format und Verfügbarkeit geht hinaus.
type OutputRef struct {
	WorkflowID   string   `json:"workflowId"`
	WorkflowName string   `json:"workflowName"`
	Output       string   `json:"output"`
	Label        string   `json:"label,omitempty"`
	Media        []string `json:"media,omitempty"`
	Format       string   `json:"format,omitempty"`
	Available    bool     `json:"available"`
}

// Outputs ist die Sicht auf die Workflow-Ausgänge.
type Outputs interface {
	List() ([]OutputRef, error)
	Resolve(workflowID, output string) (OutputRef, bool)
}

// LocalOffer ist ein Angebot, wie die eigene Anlage es führt.
type LocalOffer struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	WorkflowID     string     `json:"workflowId"`
	Output         string     `json:"output"`
	Partners       []string   `json:"partners"`
	ValidFrom      *time.Time `json:"validFrom,omitempty"`
	ValidTo        *time.Time `json:"validTo,omitempty"`
	MaxBookings    int        `json:"maxBookings"`
	MaxBitrateKbps int        `json:"maxBitrateKbps"`
	AutoApprove    bool       `json:"autoApprove"` // Zusage ohne Rückfrage
	// nur in Antworten
	WorkflowName string `json:"workflowName,omitempty"`
	Available    bool   `json:"available"`
}

// SaveOffer legt an (ID leer) oder ändert.
func (s *Store) SaveOffer(ctx context.Context, o LocalOffer) (LocalOffer, error) {
	o.Name = cleanText(o.Name, 80)
	if o.MaxBookings == 0 {
		o.MaxBookings = 1
	}
	switch {
	case o.Name == "" || o.WorkflowID == "" || o.Output == "":
		return o, fmt.Errorf("%w: Name und Ausgang fehlen", ErrInput)
	case o.MaxBookings < 1 || o.MaxBookings > 100 || o.MaxBitrateKbps < 0 || o.MaxBitrateKbps > 1_000_000:
		return o, fmt.Errorf("%w: Grenzen", ErrInput)
	case o.ValidFrom != nil && o.ValidTo != nil && !o.ValidTo.After(*o.ValidFrom):
		return o, fmt.Errorf("%w: Zeitraum", ErrInput)
	}
	// Nur bekannte, nicht widerrufene Partner.
	known, err := s.Partners(ctx)
	if err != nil {
		return o, err
	}
	valid := map[string]bool{}
	for _, p := range known {
		valid[p.ID] = p.RevokedAt == nil
	}
	partners := []string{}
	for _, id := range o.Partners {
		if !valid[id] {
			return o, fmt.Errorf("%w: unbekannter Partner", ErrInput)
		}
		partners = append(partners, id)
	}
	o.Partners = partners
	raw, _ := json.Marshal(partners)
	if o.ID == "" {
		o.ID = newID()
		_, err = s.db.ExecContext(ctx, `INSERT INTO federation_offers (id, name, workflow_id, output, partners, valid_from, valid_to, max_bookings, max_bitrate_kbps, auto_approve) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			o.ID, o.Name, o.WorkflowID, o.Output, raw, o.ValidFrom, o.ValidTo, o.MaxBookings, o.MaxBitrateKbps, o.AutoApprove)
		return o, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE federation_offers SET name=$2, workflow_id=$3, output=$4, partners=$5, valid_from=$6, valid_to=$7, max_bookings=$8, max_bitrate_kbps=$9, auto_approve=$10 WHERE id=$1`,
		o.ID, o.Name, o.WorkflowID, o.Output, raw, o.ValidFrom, o.ValidTo, o.MaxBookings, o.MaxBitrateKbps, o.AutoApprove)
	if err != nil {
		return o, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return o, ErrNotFound
	}
	return o, nil
}

func (s *Store) Offers(ctx context.Context) ([]LocalOffer, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, workflow_id, output, partners, valid_from, valid_to, max_bookings, max_bitrate_kbps, auto_approve FROM federation_offers ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LocalOffer{}
	for rows.Next() {
		var o LocalOffer
		var partners []byte
		var from, to sql.NullTime
		if err := rows.Scan(&o.ID, &o.Name, &o.WorkflowID, &o.Output, &partners, &from, &to, &o.MaxBookings, &o.MaxBitrateKbps, &o.AutoApprove); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(partners, &o.Partners)
		if from.Valid {
			o.ValidFrom = &from.Time
		}
		if to.Valid {
			o.ValidTo = &to.Time
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) DeleteOffer(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM federation_offers WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}
	return nil
}
