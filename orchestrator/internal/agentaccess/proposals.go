package agentaccess

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"time"
)

// Vorschläge (Stufe 2): abgelegte Entwürfe eines KI-Zugangs. Das Ablegen ändert nichts an der Anlage.

const (
	ProposalWorkflow = "workflow"
	ProposalPlaylist = "playlist"
	ProposalProcess  = "process"

	ProposalOpen      = "offen"
	ProposalAccepted  = "uebernommen"
	ProposalDiscarded = "verworfen"
	ProposalExpired   = "abgelaufen"
	ProposalReplaced  = "ersetzt"

	ProposalTTL  = 7 * 24 * time.Hour
	MaxProposals = 20
)

// ProposalIssue ist ein Prüfbefund.
type ProposalIssue struct {
	Level   string `json:"level"` // error | warn | info
	Code    string `json:"code"`
	Message string `json:"message"`
	// Path ist die Fundstelle im vorgeschlagenen Inhalt, Reason die genauere Kennung, Allowed die erlaubten Werte.
	Path    string   `json:"path,omitempty"`
	Reason  string   `json:"reason,omitempty"`
	Allowed []string `json:"allowed,omitempty"`
}

// Proposal ist ein Vorschlag.
type Proposal struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	OrgID    string `json:"-"`
	AccessID string `json:"accessId"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Target   string `json:"target,omitempty"`
	// Rationale: Begründung der KI, nur als Text anzeigen.
	Rationale string          `json:"rationale,omitempty"`
	Content   json.RawMessage `json:"content,omitempty"`
	Issues    []ProposalIssue `json:"issues"`
	Valid     bool            `json:"valid"`
	Status    string          `json:"status"`
	DecidedBy string          `json:"decidedBy,omitempty"`
	DecidedAt *time.Time      `json:"decidedAt,omitempty"`
	ResultRef string          `json:"resultRef,omitempty"`
	CreatedAt time.Time       `json:"createdAt"`
	ExpiresAt time.Time       `json:"expiresAt"`
}

var placeholderRe = regexp.MustCompile(`^(addr|person|org|host)-\d+$`)

// ResolvePlaceholders ersetzt Platzhalter dieses Zugangs durch die echten Werte. unknown: Werte, die wie ein Platzhalter
// aussehen, aber nicht (mehr) bekannt sind; withheld: der Inhalt trägt zurückgehaltene Werte aus einer gefilterten Antwort.
func ResolvePlaceholders(p *Pseudonyms, access string, v any) (out any, unknown, withheld bool) {
	var walk func(any, int) any
	walk = func(x any, depth int) any {
		if depth > 64 {
			return nil
		}
		switch t := x.(type) {
		case string:
			if t == Withheld || t == Hidden {
				withheld = true
			}
			if real, ok := p.Resolve(access, t); ok {
				return real
			}
			if placeholderRe.MatchString(t) {
				unknown = true
			}
			return t
		case []any:
			for i := range t {
				t[i] = walk(t[i], depth+1)
			}
		case map[string]any:
			for k := range t {
				t[k] = walk(t[k], depth+1)
			}
		}
		return x
	}
	return walk(v, 0), unknown, withheld
}

// AddProposal legt einen Vorschlag ab; ErrTooMany ab MaxProposals offenen je Zugang.
func (s *Store) AddProposal(ctx context.Context, p Proposal) (Proposal, error) {
	id, err := RandomID(12)
	if err != nil {
		return Proposal{}, err
	}
	p.ID, p.Status, p.CreatedAt = "prop-"+id, ProposalOpen, s.now().UTC()
	p.ExpiresAt = p.CreatedAt.Add(ProposalTTL)
	if p.Issues == nil {
		p.Issues = []ProposalIssue{}
	}
	issues, err := json.Marshal(p.Issues)
	if err != nil {
		return Proposal{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Proposal{}, err
	}
	defer tx.Rollback() //nolint:errcheck
	// Zählen und Einfügen je Zugang nacheinander, sonst überschreiten parallele Anfragen die Grenze.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "agent_proposals:"+p.AccessID); err != nil {
		return Proposal{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM agent_proposals WHERE expires_at < now() - interval '30 days'`); err != nil {
		return Proposal{}, err
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM agent_proposals WHERE access_id=$1 AND status='offen' AND expires_at > now()`, p.AccessID).Scan(&n); err != nil {
		return Proposal{}, err
	}
	if n >= MaxProposals {
		return Proposal{}, ErrTooMany
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO agent_proposals (id, username, org_id, access_id, kind, name, target, content, issues, valid, created_at, expires_at, rationale)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		p.ID, p.Username, p.OrgID, p.AccessID, p.Kind, p.Name, p.Target, []byte(p.Content), issues, p.Valid, p.CreatedAt, p.ExpiresAt, p.Rationale); err != nil {
		return Proposal{}, err
	}
	return p, tx.Commit()
}

const proposalColumns = `id, username, org_id, access_id, kind, name, target, content, issues, valid, status, decided_by, decided_at, result_ref, created_at, expires_at, rationale`

func (s *Store) scanProposal(row interface{ Scan(...any) error }) (Proposal, error) {
	var p Proposal
	var content, issues []byte
	var decided sql.NullTime
	if err := row.Scan(&p.ID, &p.Username, &p.OrgID, &p.AccessID, &p.Kind, &p.Name, &p.Target, &content, &issues, &p.Valid,
		&p.Status, &p.DecidedBy, &decided, &p.ResultRef, &p.CreatedAt, &p.ExpiresAt, &p.Rationale); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Proposal{}, ErrUnknown
		}
		return Proposal{}, err
	}
	p.Content = content
	if err := json.Unmarshal(issues, &p.Issues); err != nil {
		return Proposal{}, err
	}
	if decided.Valid {
		p.DecidedAt = &decided.Time
	}
	if p.Status == ProposalOpen && !s.now().Before(p.ExpiresAt) {
		p.Status = ProposalExpired
	}
	return p, nil
}

// Proposal liest einen Vorschlag.
func (s *Store) Proposal(ctx context.Context, id string) (Proposal, error) {
	return s.scanProposal(s.db.QueryRowContext(ctx, `SELECT `+proposalColumns+` FROM agent_proposals WHERE id=$1`, id))
}

// Proposals listet Vorschläge; username "" = alle; accessID "" = alle Zugänge.
func (s *Store) Proposals(ctx context.Context, username, accessID string) ([]Proposal, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+proposalColumns+` FROM agent_proposals
		WHERE ($1='' OR username=$1) AND ($2='' OR access_id=$2) ORDER BY created_at DESC LIMIT 200`, username, accessID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Proposal{}
	for rows.Next() {
		p, err := s.scanProposal(rows)
		if err != nil {
			return nil, err
		}
		p.Content = nil
		out = append(out, p)
	}
	return out, rows.Err()
}

// DecideProposal setzt einen offenen Vorschlag auf übernommen oder verworfen; ErrExpired, wenn er nicht mehr offen ist.
func (s *Store) DecideProposal(ctx context.Context, id, status, by, resultRef string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE agent_proposals SET status=$2, decided_by=$3, decided_at=now(), result_ref=$4
		WHERE id=$1 AND status='offen' AND expires_at > now()`, id, status, by, resultRef)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrExpired
	}
	return nil
}
