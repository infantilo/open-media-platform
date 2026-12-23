package workflows

import (
	"log/slog"
	"net"
	"net/url"
	"os"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/safego"
)

// Schneller Weg der Host-Ausfallerkennung (Review 2026-12-23, Abschnitt 7 Rang 5): fehlen die Sekunden-Lebenszeichen
// eines Hosts UND antwortet der Port der Primärinstanz nicht, wird ein Standby schon nach wenigen Sekunden übernommen
// statt erst nach hostOfflineTimeout. Zwei Merkmale, damit ein hängender Agent allein nichts umschaltet. Umzüge ohne
// Standby bleiben bei ihrer längeren Frist.

// HostBeats liefert das Alter der Lebenszeichen (*hosts.Beats).
type HostBeats interface {
	Age(hostID string) (time.Duration, bool)
}

// SetHostBeats verdrahtet die Lebenszeichen (vor RunFailoverWatcher).
func (s *Service) SetHostBeats(b HostBeats) { s.hostBeats = b }

const fastCheckInterval = time.Second

// fastFailoverAfter: OMP_FAILOVER_FAST_AFTER (Go-Dauer, Standard 6s, mindestens 3s, "off" = aus).
func fastFailoverAfter() time.Duration {
	v := os.Getenv("OMP_FAILOVER_FAST_AFTER")
	if v == "off" || v == "0" {
		return 0
	}
	if d, err := time.ParseDuration(v); err == nil && d >= 3*time.Second {
		return d
	}
	return 6 * time.Second
}

// reachable: antwortet unter der Adresse jemand auf TCP?
var reachable = func(apiBaseURL string) bool {
	u, err := url.Parse(apiBaseURL)
	if err != nil || u.Host == "" {
		return false
	}
	c, err := net.DialTimeout("tcp", u.Host, time.Second)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func (s *Service) beatSilent(hostID string, after time.Duration) bool {
	age, ok := s.hostBeats.Age(hostID)
	return ok && age >= after
}

func (s *Service) fastFailoverTick() {
	after := fastFailoverAfter()
	if s.hostBeats == nil || after == 0 || !s.busReady() {
		return
	}
	wfs, err := s.store.List()
	if err != nil {
		return
	}
	lost, busy := map[string]bool{}, map[string]bool{}
	for _, wf := range wfs {
		if wf.Status != StatusStarted {
			continue
		}
		for _, rt := range wf.Runtime {
			if rt.InstanceID != "" && rt.HostID != "" {
				busy[rt.HostID] = true
				if s.beatSilent(rt.HostID, after) {
					lost[rt.HostID] = true
				}
			}
		}
	}
	if len(lost) == 0 || massLoss(len(lost), len(busy)) {
		return
	}
	for _, wf := range wfs {
		if wf.Status != StatusStarted {
			continue
		}
		for _, role := range wf.Definition.Roles {
			standbyRole := s.standbyRoleFor(wf, role.Name)
			rt := wf.Runtime[role.Name]
			if standbyRole == "" || rt.StandbyActive || !lost[rt.HostID] || lost[wf.Runtime[standbyRole].HostID] {
				continue
			}
			if node, ok := s.nodeForRole(wf, role.Name); ok && reachable(node.APIBaseURL) {
				continue // nur der Agent schweigt, die Instanz lebt
			}
			key := wf.ID + "|" + role.Name
			if _, running := s.fastRunning.LoadOrStore(key, true); running {
				continue
			}
			slog.Warn("workflows: host silent and instance unreachable, fast failover", "workflow", wf.ID, "role", role.Name, "host", rt.HostID)
			wf, primary := wf, role.Name
			safego.Go("workflows.promoteStandby", func() {
				defer s.fastRunning.Delete(key)
				s.promoteStandby(wf, primary, standbyRole, "host-offline")
			})
		}
	}
}
