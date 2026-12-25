// Package probes setzt befristete Messpunkte: ein Scope wird gestartet, an einen Ausgang angeschlossen und nach Ablauf
// wieder beendet — auch nach einem Neustart des Orchestrators.
package probes

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
)

const (
	NodeType       = "omp-scope"
	Max            = 2
	DefaultMinutes = 15
	MaxMinutes     = 120
	// connectWithin: so lange wird auf die Anmeldung des Scopes gewartet.
	connectWithin = 45 * time.Second
)

var (
	ErrTooMany = errors.New("probes: es laufen schon zwei Messpunkte")
	ErrSource  = errors.New("probes: dieser Ausgang ist nicht (mehr) da")
	ErrBusy    = errors.New("probes: der Rechner ist für einen Messpunkt zu ausgelastet")
)

type Probe struct {
	InstanceID  string    `json:"instanceId"`
	SenderID    string    `json:"senderId"`
	SourceLabel string    `json:"sourceLabel"`
	CreatedBy   string    `json:"createdBy"`
	CreatedAt   time.Time `json:"createdAt"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

// Platform ist, was ein Messpunkt von der Plattform braucht.
type Platform interface {
	// Start startet eine Instanz auf dem Rechner des Nodes sourceInstance und liefert ihre ID.
	Start(sourceInstance, label string) (string, error)
	Stop(instanceID string) error
	// Busy: true, wenn der Rechner von sourceInstance keine weitere Messung tragen sollte.
	Busy(sourceInstance string) bool
	Graph(ctx context.Context) graph.Graph
	Connect(ctx context.Context, senderID, receiverID string) error
}

type Manager struct {
	DB       *sql.DB
	Platform Platform
	mu       sync.Mutex
}

// List liefert die laufenden Messpunkte.
func (m *Manager) List(ctx context.Context) ([]Probe, error) {
	rows, err := m.DB.QueryContext(ctx, `SELECT instance_id, sender_id, source_label, created_by, created_at, expires_at FROM diag_probes ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Probe{}
	for rows.Next() {
		var p Probe
		if err := rows.Scan(&p.InstanceID, &p.SenderID, &p.SourceLabel, &p.CreatedBy, &p.CreatedAt, &p.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// find sucht den Ausgang samt Node.
func find(g graph.Graph, senderID string) (graph.Node, graph.Port, bool) {
	for _, n := range g.Nodes {
		for _, p := range n.Outputs {
			if p.ID == senderID {
				return n, p, true
			}
		}
	}
	return graph.Node{}, graph.Port{}, false
}

// Create setzt einen Messpunkt an senderID. Angeschlossen wird im Hintergrund, sobald der Scope sich meldet.
func (m *Manager) Create(ctx context.Context, senderID, by string, minutes int) (Probe, error) {
	if minutes <= 0 {
		minutes = DefaultMinutes
	}
	minutes = min(minutes, MaxMinutes)
	m.mu.Lock()
	defer m.mu.Unlock()
	list, err := m.List(ctx)
	if err != nil {
		return Probe{}, err
	}
	running := 0
	for _, p := range list {
		if p.SenderID != "" {
			running++
		}
	}
	if running >= Max {
		return Probe{}, ErrTooMany
	}
	node, port, ok := find(m.Platform.Graph(ctx), senderID)
	if !ok {
		return Probe{}, ErrSource
	}
	if m.Platform.Busy(node.InstanceID) {
		return Probe{}, ErrBusy
	}
	label := "Messpunkt " + node.Label
	id, err := m.Platform.Start(node.InstanceID, label)
	if err != nil {
		return Probe{}, fmt.Errorf("probes: start: %w", err)
	}
	p := Probe{InstanceID: id, SenderID: senderID, SourceLabel: node.Label, CreatedBy: by, CreatedAt: time.Now().UTC()}
	p.ExpiresAt = p.CreatedAt.Add(time.Duration(minutes) * time.Minute)
	if _, err := m.DB.ExecContext(ctx, `INSERT INTO diag_probes (instance_id, sender_id, source_label, created_by, created_at, expires_at) VALUES ($1,$2,$3,$4,$5,$6)`,
		p.InstanceID, p.SenderID, p.SourceLabel, p.CreatedBy, p.CreatedAt, p.ExpiresAt); err != nil {
		_ = m.Platform.Stop(id)
		return Probe{}, err
	}
	go m.connect(id, senderID, port.Format)
	return p, nil
}

func (m *Manager) connect(instanceID, senderID, format string) {
	ctx, cancel := context.WithTimeout(context.Background(), connectWithin)
	defer cancel()
	kind := format[strings.LastIndex(format, ":")+1:]
	for {
		for _, n := range m.Platform.Graph(ctx).Nodes {
			if n.InstanceID != instanceID {
				continue
			}
			for _, in := range n.Inputs {
				if strings.HasSuffix(in.Format, kind) {
					if err := m.Platform.Connect(ctx, senderID, in.ID); err != nil {
						slog.Warn("probe connect failed", "instance", instanceID, "error", err)
					}
					return
				}
			}
		}
		select {
		case <-ctx.Done():
			slog.Warn("probe never registered", "instance", instanceID)
			return
		case <-time.After(time.Second):
		}
	}
}

// Adopt trägt eine schon gestartete Hilfsinstanz ein (Leitungsprobe), damit sie spätestens nach ttl beendet wird — auch wenn
// der Orchestrator zwischendurch neu startet. Sie zählt nicht als Messpunkt.
func (m *Manager) Adopt(ctx context.Context, instanceID, label, by string, ttl time.Duration) error {
	_, err := m.DB.ExecContext(ctx, `INSERT INTO diag_probes (instance_id, sender_id, source_label, created_by, expires_at) VALUES ($1,'',$2,$3,$4)`,
		instanceID, label, by, time.Now().UTC().Add(ttl))
	return err
}

// Remove beendet einen Messpunkt.
func (m *Manager) Remove(ctx context.Context, instanceID string) error {
	res, err := m.DB.ExecContext(ctx, `DELETE FROM diag_probes WHERE instance_id = $1`, instanceID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSource // nur eigene Messpunkte werden beendet, nie eine beliebige Instanz
	}
	return m.Platform.Stop(instanceID)
}

// Expire beendet abgelaufene Messpunkte.
func (m *Manager) Expire(ctx context.Context, now time.Time) {
	list, err := m.List(ctx)
	if err != nil {
		slog.Warn("probe list failed", "error", err)
		return
	}
	for _, p := range list {
		if now.After(p.ExpiresAt) {
			if err := m.Remove(ctx, p.InstanceID); err != nil {
				slog.Warn("probe stop failed", "instance", p.InstanceID, "error", err)
			}
		}
	}
}

// Run räumt alle 10 s ab.
func (m *Manager) Run(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			m.Expire(ctx, now)
		}
	}
}
