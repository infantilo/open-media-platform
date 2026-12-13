package agentaccess

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"
)

// Anträge (Stufe 3): eine einzelne Parameteränderung oder ein Methodenaufruf, gespeichert in kanonischer Form mit Prüfsumme.

const (
	ActionParam  = "param"
	ActionMethod = "method"

	ClassConfig = "config"
	ClassOnAir  = "onair"

	ActionWaiting  = "wartet"
	ActionDone     = "ausgefuehrt"
	ActionRejected = "abgelehnt"
	ActionFailed   = "fehlgeschlagen"
	ActionExpired  = "abgelaufen"

	ActionTTL  = 10 * time.Minute
	MaxActions = 20
)

// deniedMethods werden nie beantragbar: zeitkritische Schaltungen (eine Freigabe käme Sekunden bis Minuten später) und
// Durchreich-Methoden, hinter denen beliebige Aktionen stecken. ARCHITECTURE.md §41.6.
var deniedMethods = map[string]bool{
	"playAt": true, "play": true, "take": true, "cut": true, "auto": true, "fade": true, "next": true, "nextLive": true,
	"continue": true, "step": true, "splice.in": true, "splice.out": true, "splice.cancel": true, "fireCart": true,
	"cart.fire": true, "cart.next": true, "sendTrigger": true, "action": true, "setParam": true,
}

// Range ist der Wertebereich eines Parameters.
type Range struct {
	Min    *float64 `json:"min"`
	Max    *float64 `json:"max"`
	Values []string `json:"values"`
}

// ParamDesc / MethodDesc / Descriptor: der Teil der Selbstbeschreibung, den ein Antrag braucht.
type ParamDesc struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Unit     string `json:"unit"`
	Range    *Range `json:"range"`
	Readonly bool   `json:"readonly"`
	Effect   string `json:"effect"`
}

type MethodDesc struct {
	Name string `json:"name"`
	Args []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	} `json:"args"`
	Effect string `json:"effect"`
}

type Descriptor struct {
	Parameters []ParamDesc  `json:"parameters"`
	Methods    []MethodDesc `json:"methods"`
}

// Spec ist eine geprüfte Aktion aus dem Katalog.
type Spec struct {
	Unit  string
	Class string
}

// class: nur eigene Nodes dürfen eine Aktion als harmloser als „onair“ kennzeichnen (T19).
func class(native bool, effect, nodeType, name string, s Settings) string {
	if native && (effect == "none" || effect == "config" || slices.Contains(s.ConfigActions, nodeType+"/"+name)) {
		return ClassConfig
	}
	return ClassOnAir
}

func checkValue(kind string, rng *Range, v any) error {
	switch kind {
	case "number":
		f, ok := v.(float64)
		if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
			return errors.New("value must be a number")
		}
		if rng != nil && ((rng.Min != nil && f < *rng.Min) || (rng.Max != nil && f > *rng.Max)) {
			return errors.New("value out of range")
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			return errors.New("value must be a boolean")
		}
	case "string", "enum":
		s, ok := v.(string)
		if !ok || len(s) > 2000 {
			return errors.New("value must be a string")
		}
		if kind == "enum" && rng != nil && !slices.Contains(rng.Values, s) {
			return errors.New("value is not one of the allowed values")
		}
	default:
		return errors.New("unsupported type")
	}
	return nil
}

// CheckAction prüft einen Antrag gegen die Selbstbeschreibung; die Fehlermeldungen enthalten keine Inhalte der Anlage.
func CheckAction(d Descriptor, native bool, nodeType string, s Settings, kind, name string, value any, args map[string]any) (Spec, error) {
	switch kind {
	case ActionParam:
		for _, p := range d.Parameters {
			if p.Name != name {
				continue
			}
			if p.Readonly {
				return Spec{}, errors.New("parameter is read-only")
			}
			if err := checkValue(p.Type, p.Range, value); err != nil {
				return Spec{}, err
			}
			return Spec{Unit: p.Unit, Class: class(native, p.Effect, nodeType, name, s)}, nil
		}
		return Spec{}, errors.New("unknown parameter")
	case ActionMethod:
		if deniedMethods[name] {
			return Spec{}, errors.New("this method cannot be requested by an AI")
		}
		for _, m := range d.Methods {
			if m.Name != name {
				continue
			}
			known := map[string]string{}
			for _, a := range m.Args {
				known[a.Name] = a.Type
			}
			for k, v := range args {
				t, ok := known[k]
				if !ok {
					return Spec{}, fmt.Errorf("unknown argument")
				}
				if err := checkValue(t, nil, v); err != nil {
					return Spec{}, err
				}
			}
			return Spec{Class: class(native, m.Effect, nodeType, name, s)}, nil
		}
		return Spec{}, errors.New("unknown method")
	}
	return Spec{}, errors.New("kind must be param or method")
}

// Canonical ist die gespeicherte Anfrage: genau das wird angezeigt und ausgeführt.
type Canonical struct {
	Access string         `json:"access"`
	NodeID string         `json:"nodeId"`
	Kind   string         `json:"kind"`
	Name   string         `json:"name"`
	Value  any            `json:"value,omitempty"`
	Args   map[string]any `json:"args,omitempty"`
}

// Encode liefert die kanonische Form (feste Feldreihenfolge, sortierte Schlüssel) und ihre Prüfsumme.
func (c Canonical) Encode() (string, string, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(b)
	return string(b), hex.EncodeToString(sum[:]), nil
}

// Preconditions: Stand beim Antrag; hat er sich geändert, wird nicht ausgeführt.
type Preconditions struct {
	InstanceID string `json:"instanceId"`
	PID        int    `json:"pid"`
	Restarts   int    `json:"restarts"`
	Descriptor string `json:"descriptor"` // SHA-256
	Value      string `json:"value"`      // aktueller Wert als JSON (nur Parameter)
}

// Action ist ein Antrag.
type Action struct {
	ID            string          `json:"id"`
	Username      string          `json:"username"`
	OrgID         string          `json:"-"`
	AccessID      string          `json:"accessId"`
	NodeID        string          `json:"nodeId"`
	NodeLabel     string          `json:"nodeLabel"`
	Kind          string          `json:"kind"`
	Name          string          `json:"name"`
	Unit          string          `json:"unit,omitempty"`
	Canonical     string          `json:"canonical"`
	Hash          string          `json:"hash"`
	Preconditions Preconditions   `json:"-"`
	Class         string          `json:"class"`
	Reason        string          `json:"reason"`
	OldValue      json.RawMessage `json:"oldValue,omitempty"`
	Status        string          `json:"status"`
	DecidedBy     string          `json:"decidedBy,omitempty"`
	DecidedAt     *time.Time      `json:"decidedAt,omitempty"`
	Result        string          `json:"result,omitempty"`
	CreatedAt     time.Time       `json:"createdAt"`
	ExpiresAt     time.Time       `json:"expiresAt"`
}

// AddAction legt einen Antrag ab; ErrTooMany ab MaxActions wartenden je Zugang.
func (s *Store) AddAction(ctx context.Context, a Action) (Action, error) {
	id, err := RandomID(12)
	if err != nil {
		return Action{}, err
	}
	a.ID, a.Status, a.CreatedAt = "act-"+id, ActionWaiting, s.now().UTC()
	a.ExpiresAt = a.CreatedAt.Add(ActionTTL)
	pre, err := json.Marshal(a.Preconditions)
	if err != nil {
		return Action{}, err
	}
	var old any
	if len(a.OldValue) > 0 {
		old = []byte(a.OldValue)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Action{}, err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "agent_actions:"+a.AccessID); err != nil {
		return Action{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM agent_actions WHERE expires_at < now() - interval '30 days'`); err != nil {
		return Action{}, err
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM agent_actions WHERE access_id=$1 AND status='wartet' AND expires_at > now()`, a.AccessID).Scan(&n); err != nil {
		return Action{}, err
	}
	if n >= MaxActions {
		return Action{}, ErrTooMany
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO agent_actions (id, username, org_id, access_id, node_id, node_label, kind, name, unit, canonical, hash, preconditions, class, reason, old_value, created_at, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`,
		a.ID, a.Username, a.OrgID, a.AccessID, a.NodeID, a.NodeLabel, a.Kind, a.Name, a.Unit, a.Canonical, a.Hash, pre, a.Class, a.Reason, old, a.CreatedAt, a.ExpiresAt); err != nil {
		return Action{}, err
	}
	return a, tx.Commit()
}

const actionColumns = `id, username, org_id, access_id, node_id, node_label, kind, name, unit, canonical, hash, preconditions, class, reason, old_value, status, decided_by, decided_at, result, created_at, expires_at`

func (s *Store) scanAction(row interface{ Scan(...any) error }) (Action, error) {
	var a Action
	var pre, old []byte
	var decided sql.NullTime
	if err := row.Scan(&a.ID, &a.Username, &a.OrgID, &a.AccessID, &a.NodeID, &a.NodeLabel, &a.Kind, &a.Name, &a.Unit, &a.Canonical, &a.Hash,
		&pre, &a.Class, &a.Reason, &old, &a.Status, &a.DecidedBy, &decided, &a.Result, &a.CreatedAt, &a.ExpiresAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Action{}, ErrUnknown
		}
		return Action{}, err
	}
	a.OldValue = old
	if err := json.Unmarshal(pre, &a.Preconditions); err != nil {
		return Action{}, err
	}
	if decided.Valid {
		a.DecidedAt = &decided.Time
	}
	if a.Status == ActionWaiting && !s.now().Before(a.ExpiresAt) {
		a.Status = ActionExpired
	}
	return a, nil
}

// Action liest einen Antrag.
func (s *Store) Action(ctx context.Context, id string) (Action, error) {
	return s.scanAction(s.db.QueryRowContext(ctx, `SELECT `+actionColumns+` FROM agent_actions WHERE id=$1`, id))
}

// Actions listet Anträge; username "" bzw. accessID "" = alle.
func (s *Store) Actions(ctx context.Context, username, accessID string) ([]Action, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+actionColumns+` FROM agent_actions
		WHERE ($1='' OR username=$1) AND ($2='' OR access_id=$2) ORDER BY created_at DESC LIMIT 100`, username, accessID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Action{}
	for rows.Next() {
		a, err := s.scanAction(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ClaimAction verlässt „wartet“ genau einmal (atomar). ErrExpired, wenn er nicht mehr wartet oder abgelaufen ist. Wer den
// Zuschlag erhält, führt aus und meldet ein Fehlschlagen mit FailAction.
func (s *Store) ClaimAction(ctx context.Context, id, status, by string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE agent_actions SET status=$2, decided_by=$3, decided_at=now()
		WHERE id=$1 AND status='wartet' AND expires_at > now()`, id, status, by)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrExpired
	}
	return nil
}

// FinishAction hält das Ergebnis der Ausführung fest.
func (s *Store) FinishAction(ctx context.Context, id, status, result string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE agent_actions SET status=$2, result=$3 WHERE id=$1`, id, status, result)
	return err
}

// Active meldet, ob der Zugang jetzt noch gilt (nicht widerrufen oder abgelaufen, Person und Funktionsrechte unverändert).
func (s *Store) Active(ctx context.Context, accessID string) bool {
	var hash string
	if err := s.db.QueryRowContext(ctx, `SELECT token_hash FROM agent_access WHERE id=$1`, accessID).Scan(&hash); err != nil {
		return false
	}
	g, err := s.load(ctx, hash)
	return err == nil && g.Status(s.now()) == "active"
}

// HasFeature prüft ein Funktionsrecht der Person.
func (s *Store) HasFeature(username, feature string) (bool, error) {
	return s.features.HasFeature(username, feature)
}
