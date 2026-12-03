package netstat

import "sort"

// PTPNode ist der PTP-Stand eines Nodes (Health-Feld `net.ptp`). HostID/Host ergänzt der Aufrufer.
type PTPNode struct {
	NodeID          string  `json:"nodeId"`
	Node            string  `json:"node"`
	HostID          string  `json:"hostId"`
	Host            string  `json:"host"`
	Domain          int     `json:"domain"`
	Synced          bool    `json:"synced"`
	GMID            *string `json:"gmid"`
	DiscontinuityNs *int64  `json:"discontinuityNs"`
	MeanPathDelayNs *uint64 `json:"meanPathDelayNs"`
}

// HostRef nennt einen Host samt Kernel-Uhr des Host-Agents (nil = nicht gemeldet).
type HostRef struct {
	ID, Name   string
	ClockSync  *bool
	EstErrorUs *int64
}

// Zustände eines Hosts je Domain.
const (
	PTPLocked   = "Locked"
	PTPUnlocked = "Unlocked"
	PTPDisagree = "Disagree"
	PTPNone     = "NoPtp"
)

// PTPHost ist die Verdichtung je Host und Domain.
type PTPHost struct {
	HostID     string   `json:"hostId"`
	Host       string   `json:"host"`
	Domain     *int     `json:"domain"`
	State      string   `json:"state"`
	GMIDs      []string `json:"gmids"`
	Nodes      int      `json:"nodes"`
	ClockSync  *bool    `json:"hostClockSynced"`
	EstErrorUs *int64   `json:"hostClockEstErrorUs"`
}

// PTPView ist die Antwort von GET /api/v1/net/ptp.
type PTPView struct {
	Hosts []PTPHost `json:"hosts"`
	Nodes []PTPNode `json:"nodes"`
}

// PTPNodes liefert die aktuellen PTP-Einträge (ohne Host-Zuordnung), stabil sortiert.
func (s *Store) PTPNodes() []PTPNode {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []PTPNode{}
	for id, e := range s.nodes {
		if s.now().Sub(e.at) > StaleAfter {
			delete(s.nodes, id)
			continue
		}
		if e.ptp != nil {
			out = append(out, *e.ptp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].NodeID < out[j].NodeID })
	return out
}

// Disagreeing: Domains, in denen synchrone Nodes verschiedene Grandmaster sehen (auf einem oder zwischen Hosts).
func Disagreeing(nodes []PTPNode) map[int][]string {
	seen := map[int]map[string]bool{}
	for _, n := range nodes {
		if n.Synced && n.GMID != nil {
			if seen[n.Domain] == nil {
				seen[n.Domain] = map[string]bool{}
			}
			seen[n.Domain][*n.GMID] = true
		}
	}
	out := map[int][]string{}
	for d, ids := range seen {
		if len(ids) > 1 {
			out[d] = sortedKeys(ids)
		}
	}
	return out
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Aggregate verdichtet je Host und Domain; Hosts ohne PTP-Node erscheinen als NoPtp. Unlocked geht vor Disagree.
func Aggregate(nodes []PTPNode, hosts []HostRef) PTPView {
	disagree := Disagreeing(nodes)
	view := PTPView{Hosts: []PTPHost{}, Nodes: nodes}
	for _, h := range hosts {
		byDomain := map[int][]PTPNode{}
		for _, n := range nodes {
			if n.HostID == h.ID {
				byDomain[n.Domain] = append(byDomain[n.Domain], n)
			}
		}
		base := PTPHost{HostID: h.ID, Host: h.Name, GMIDs: []string{}, ClockSync: h.ClockSync, EstErrorUs: h.EstErrorUs}
		if len(byDomain) == 0 {
			base.State = PTPNone
			view.Hosts = append(view.Hosts, base)
			continue
		}
		domains := make([]int, 0, len(byDomain))
		for d := range byDomain {
			domains = append(domains, d)
		}
		sort.Ints(domains)
		for _, d := range domains {
			e := base
			domain := d
			e.Domain, e.Nodes, e.State = &domain, len(byDomain[d]), PTPLocked
			ids := map[string]bool{}
			for _, n := range byDomain[d] {
				if n.GMID != nil {
					ids[*n.GMID] = true
				}
				if !n.Synced {
					e.State = PTPUnlocked
				}
			}
			e.GMIDs = sortedKeys(ids)
			if _, ok := disagree[d]; ok && e.State == PTPLocked {
				e.State = PTPDisagree
			}
			view.Hosts = append(view.Hosts, e)
		}
	}
	return view
}
