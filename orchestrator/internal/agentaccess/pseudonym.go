package agentaccess

import (
	"strconv"
	"sync"
)

// Pseudonyms ersetzt kritische Werte je Zugang durch stabile Platzhalter (`addr-1`, `person-2`, `org-1`). Die Zuordnung liegt
// nur im Arbeitsspeicher des Orchestrators und wird nie ausgegeben; nach einem Neustart sind alte Platzhalter unbekannt.
type Pseudonyms struct {
	mu   sync.Mutex
	byID map[string]*pseudoMap
}

type pseudoMap struct {
	fwd map[string]string // kind|wert → platzhalter
	rev map[string]string // platzhalter → wert
	n   map[string]int
}

const maxPseudonyms = 5000

// NewPseudonyms legt die Zuordnung an.
func NewPseudonyms() *Pseudonyms { return &Pseudonyms{byID: map[string]*pseudoMap{}} }

// For liefert den Platzhalter für einen Wert.
func (p *Pseudonyms) For(access, kind, value string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	m := p.byID[access]
	if m == nil {
		m = &pseudoMap{fwd: map[string]string{}, rev: map[string]string{}, n: map[string]int{}}
		p.byID[access] = m
	}
	key := kind + "|" + value
	if ph, ok := m.fwd[key]; ok {
		return ph
	}
	if len(m.fwd) >= maxPseudonyms {
		return kind + "-x"
	}
	m.n[kind]++
	ph := kind + "-" + strconv.Itoa(m.n[kind])
	m.fwd[key], m.rev[ph] = ph, value
	return ph
}

// Resolve liefert den echten Wert zu einem Platzhalter.
func (p *Pseudonyms) Resolve(access, placeholder string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if m := p.byID[access]; m != nil {
		v, ok := m.rev[placeholder]
		return v, ok
	}
	return "", false
}
