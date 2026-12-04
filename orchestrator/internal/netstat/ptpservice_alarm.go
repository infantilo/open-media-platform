package netstat

import (
	"sort"
	"time"
)

// ServiceHold: so lange muss der PTP-Dienst eines Hosts unsynchron sein, bevor Alarm ausgelöst wird (OMP-Vorgabe, wie
// bei den PTP-Uhren der Nodes).
const ServiceHold = 5 * time.Second

// ServiceReading ist ein Host in einem Takt. Fresh=false: der Host meldet gerade nicht (Zustand bleibt, den Ausfall
// meldet der Host-Alarm). Fresh mit Service=nil: Abfrage ausgeschaltet.
type ServiceReading struct {
	HostID, Host string
	Fresh        bool
	Service      *PTPService
}

// ServiceEdge ist ein Beginn (Raised) oder Ende eines Alarms.
type ServiceEdge struct {
	HostID, Host string
	Raised       bool
	Domain       int
	Error        string // wie PTPService.Error, nur bei Raised
}

// ServiceAlarm merkt sich je Host den laufenden Zustand. Nicht nebenläufig nutzen.
type ServiceAlarm struct {
	since map[string]time.Time
	open  map[string]bool
}

func (a *ServiceAlarm) Evaluate(now time.Time, readings []ServiceReading) []ServiceEdge {
	if a.since == nil {
		a.since, a.open = map[string]time.Time{}, map[string]bool{}
	}
	sort.Slice(readings, func(i, j int) bool { return readings[i].HostID < readings[j].HostID })
	var out []ServiceEdge
	for _, r := range readings {
		s := r.Service
		switch {
		case !r.Fresh:
			delete(a.since, r.HostID)
		case s == nil || (s.Error == "" && s.Synced):
			delete(a.since, r.HostID)
			if a.open[r.HostID] {
				delete(a.open, r.HostID)
				e := ServiceEdge{HostID: r.HostID, Host: r.Host}
				if s != nil {
					e.Domain = s.Domain
				}
				out = append(out, e)
			}
		default:
			start, ok := a.since[r.HostID]
			if !ok {
				a.since[r.HostID], start = now, now
			}
			if !a.open[r.HostID] && now.Sub(start) >= ServiceHold {
				a.open[r.HostID] = true
				out = append(out, ServiceEdge{HostID: r.HostID, Host: r.Host, Raised: true, Domain: s.Domain, Error: s.Error})
			}
		}
	}
	return out
}
