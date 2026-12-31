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
	SubjectIngest   = "ingest"   // Aufnahme (Ingest-Zeitplan oder -Auftrag)
	SubjectJob      = "job"      // ffmpeg-Jobs (QC, Proxy, Konvertierung …) je Jobart und Asset
	SubjectSubtitle = "subtitle" // Transkription je Asset (Preis je Medienstunde)
	SubjectTransfer = "transfer" // Dateiübertragungen
	SubjectStorage  = "storage"  // Speicherplatz je Speicherort
	// Nur Träger einer Zuordnung, kein eigener Verursacher:
	SubjectAsset      = "asset"
	SubjectCollection = "collection"
	SubjectJobKind    = "jobkind"
)

var assignable = map[string]bool{SubjectEvent: true, SubjectWorkflow: true, SubjectInstance: true, SubjectProcess: true, SubjectIdle: true,
	SubjectIngest: true, SubjectAsset: true, SubjectCollection: true, SubjectStorage: true, SubjectJobKind: true, SubjectTransfer: true}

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
	// CostCenter: für diesen Lauf festgelegt (Start oder Zeitplan); leer = Zuordnung entlang Chain.
	CostCenter string
	// Chain: Träger einer Kostenstelle in Rangfolge ("art:id"); leer = nur der Verursacher selbst.
	Chain []string
	// Seconds: eigene Laufzeit statt des ganzen Takts (Jobs); solche Laufzeiten addieren sich.
	Seconds *float64
	Runs    int
}

// Host ist die aktuelle Leistungsaufnahme eines Rechners.
type Host struct {
	Name      string
	PowerW    *float64 // nil = nicht messbar
	BusyCores float64
}

// Booking ist ein abgeschlossener Vorgang, der genau einmal gebucht wird (Prozesslauf, Übertragung, Transkription).
type Booking struct {
	Key          string // eindeutig, z. B. "run:<id>"
	Subject      Subject
	Chain        []string
	CostCenter   string
	At           time.Time
	Seconds      float64
	Bytes        float64
	MediaSeconds float64
	Runs         int
}

// Job ist der Zählerstand eines ffmpeg-Jobs (laufend oder beendet), über alle Versuche summiert.
type Job struct {
	ID          string
	Subject     Subject
	Chain       []string
	CostCenter  string
	HostID      string
	WallSeconds float64
	CPUSeconds  float64
	Done        bool
}

// Stored ist belegter Speicher eines Speicherorts, getrennt nach Träger der Kostenstelle.
type Stored struct {
	Subject Subject
	Chain   []string
	Bytes   float64
}

// Source ist die Sicht des Kerns auf das, was läuft und belegt ist.
type Source interface {
	Snapshot(ctx context.Context) ([]Running, map[string]Host, error)
	Jobs(ctx context.Context, since time.Time) ([]Job, error)
	Bookings(ctx context.Context, since time.Time) ([]Booking, error)
	Storage(ctx context.Context) ([]Stored, error)
	Subjects(ctx context.Context) ([]Subject, error)
}

type usage struct {
	CostCenter                                       string
	Subject                                          Subject
	Seconds, NodeSeconds, CoreSeconds, Energy, Guess float64
	Chain                                            []string
	Bytes, GBHours, MediaSeconds                     float64
	Runs                                             int
}

func key(t, id string) string { return t + ":" + id }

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
	get := func(s Subject, cc string, chain []string) *usage {
		k := [3]string{s.Type, s.ID, cc}
		if by[k] == nil {
			if len(chain) == 0 {
				chain = []string{key(s.Type, s.ID)}
			}
			by[k] = &usage{Subject: s, CostCenter: cc, Chain: chain}
			order = append(order, k)
		}
		return by[k]
	}
	attributed := map[string]float64{}
	for _, r := range running {
		u := get(r.Subject, r.CostCenter, r.Chain)
		u.Runs += r.Runs
		if r.Seconds != nil {
			u.Seconds += *r.Seconds
			u.NodeSeconds += *r.Seconds
		} else {
			u.Seconds = sec // Laufzeit des Verursachers, nicht je Node
			u.NodeSeconds += sec
		}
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
			u := get(Subject{Type: SubjectIdle, ID: id, Name: h.Name}, "", nil)
			u.Seconds, u.Energy = sec, rest*sec/3600
		}
	}
	out := make([]usage, 0, len(order))
	for _, k := range order {
		out = append(out, *by[k])
	}
	return out
}

// Fenster, in dem beendete Vorgänge nachgeholt werden (Ausfall, Neustart).
const lookBack = 48 * time.Hour

// Record schreibt den Abschnitt [now-dt, now] ins Verbrauchsbuch: laufende Nodes und Jobs, neu abgeschlossene
// Vorgänge und einmal je Tag den belegten Speicher. Alles in einer Transaktion.
func (m *Module) Record(ctx context.Context, now time.Time, dt time.Duration) error {
	t, err := m.st.TariffAt(ctx, now, m.legacyTariffs)
	if err != nil {
		return err
	}
	running, hosts, err := m.Source.Snapshot(ctx)
	if err != nil {
		return err
	}
	jobs, err := m.Source.Jobs(ctx, now.Add(-lookBack))
	if err != nil {
		return err
	}
	done, err := m.Source.Bookings(ctx, now.Add(-lookBack))
	if err != nil {
		return err
	}
	b, err := m.st.begin(ctx)
	if err != nil {
		return err
	}
	defer b.tx.Rollback()
	moving, err := b.jobDeltas(ctx, jobs, dt)
	if err != nil {
		return err
	}
	for _, u := range account(append(running, moving...), hosts, dt, t.WattsPerCore) {
		if err := b.add(ctx, now, u); err != nil {
			return err
		}
	}
	for _, f := range done {
		if err := b.book(ctx, f); err != nil {
			return err
		}
	}
	if err := b.storage(ctx, now, m.Source.Storage); err != nil {
		return err
	}
	if _, err := b.tx.ExecContext(ctx, `DELETE FROM billing_meters WHERE done AND key<>'jobs-init' AND updated_at < now() - interval '7 days'`); err != nil {
		return err
	}
	return b.tx.Commit()
}
