package billing

import (
	"context"
	"time"
)

// Arten von Verursachern.
const (
	SubjectEvent    = "event"
	SubjectWorkflow = "workflow"
	SubjectInstance = "instance" // einzeln (ohne Workflow) gestarteter Node
	SubjectProcess  = "process"  // Zuordnung je Prozessdefinition
	SubjectIdle     = "idle"     // Verbrauch eines Rechners, der keiner Instanz zugerechnet wird
)

var assignable = map[string]bool{SubjectEvent: true, SubjectWorkflow: true, SubjectInstance: true, SubjectProcess: true, SubjectIdle: true}

// Subject ist etwas, dem eine Kostenstelle zugeordnet werden kann.
type Subject struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Running ist eine laufende Instanz mit ihrem Verursacher.
type Running struct {
	Subject Subject
	HostID  string   // "" = Rechner des Orchestrators
	Cores   *float64 // belegte CPU-Kerne; nil = unbekannt
	// CostCenter: für diesen Lauf festgelegt (Zeitplan); leer = Zuordnung des Verursachers.
	CostCenter string
}

// Host ist die aktuelle Leistungsaufnahme eines Rechners.
type Host struct {
	Name      string
	PowerW    *float64 // nil = nicht messbar
	BusyCores float64
}

// Finished ist ein beendeter Prozesslauf.
type Finished struct {
	ExecutionID string
	Process     Subject
	CompletedAt time.Time
	Duration    time.Duration
}

// Source ist die Sicht des Kerns auf das, was gerade läuft.
type Source interface {
	Snapshot(ctx context.Context) ([]Running, map[string]Host, error)
	Finished(ctx context.Context, since time.Time) ([]Finished, error)
	Subjects(ctx context.Context) ([]Subject, error)
}

type usage struct {
	CostCenter                                       string
	Subject                                          Subject
	Seconds, NodeSeconds, CoreSeconds, Energy, Guess float64
}

// account verteilt einen Zeitabschnitt auf die Verursacher. Gemessene Leistung wird nach dem Anteil an der belegten
// CPU-Zeit verteilt, der Rest ist Leerlauf; ohne Messung zählt `wattsPerCore` als Schätzung (0 = keine).
func account(running []Running, hosts map[string]Host, dt time.Duration, wattsPerCore float64) []usage {
	sec := dt.Seconds()
	used := map[string]float64{}
	for _, r := range running {
		if r.Cores != nil {
			used[r.HostID] += *r.Cores
		}
	}
	by := map[[3]string]*usage{}
	var order [][3]string
	get := func(s Subject, cc string) *usage {
		k := [3]string{s.Type, s.ID, cc}
		if by[k] == nil {
			by[k] = &usage{Subject: s, CostCenter: cc}
			order = append(order, k)
		}
		return by[k]
	}
	attributed := map[string]float64{}
	for _, r := range running {
		u := get(r.Subject, r.CostCenter)
		u.Seconds = sec // Laufzeit des Verursachers, nicht je Node
		u.NodeSeconds += sec
		if r.Cores == nil {
			continue
		}
		u.CoreSeconds += *r.Cores * sec
		h := hosts[r.HostID]
		if h.PowerW == nil {
			u.Guess += wattsPerCore * *r.Cores * sec / 3600
			continue
		}
		// Nenner mindestens so groß wie die Summe aller Instanzen: nie mehr als 100 % verteilen.
		if busy := max(h.BusyCores, used[r.HostID]); busy > 0 {
			w := *h.PowerW * *r.Cores / busy
			u.Energy += w * sec / 3600
			attributed[r.HostID] += w
		}
	}
	for id, h := range hosts {
		if h.PowerW == nil {
			continue
		}
		if rest := *h.PowerW - attributed[id]; rest > 0 {
			u := get(Subject{Type: SubjectIdle, ID: id, Name: h.Name}, "")
			u.Seconds, u.Energy = sec, rest*sec/3600
		}
	}
	out := make([]usage, 0, len(order))
	for _, k := range order {
		out = append(out, *by[k])
	}
	return out
}

// Record schreibt den Abschnitt [now-dt, now] ins Verbrauchsbuch und bucht neu beendete Prozessläufe.
func (m *Module) Record(ctx context.Context, now time.Time, dt time.Duration) error {
	t, err := m.tariffs()
	if err != nil {
		return err
	}
	running, hosts, err := m.Source.Snapshot(ctx)
	if err != nil {
		return err
	}
	for _, u := range account(running, hosts, dt, t.WattsPerCore) {
		if err := m.st.AddUsage(ctx, now, u, 0); err != nil {
			return err
		}
	}
	done, err := m.Source.Finished(ctx, now.Add(-48*time.Hour))
	if err != nil {
		return err
	}
	for _, f := range done {
		if err := m.st.BookRun(ctx, f); err != nil {
			return err
		}
	}
	return nil
}
