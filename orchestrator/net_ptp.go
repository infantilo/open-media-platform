package main

// Kapitel 115.9: PTP je Host verdichten und bei verschiedenen Grandmastern warnen.

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/alertsink"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/netstat"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
)

func ptpView(store *netstat.Store, nodes *registry.Store, instances *launcher.Launcher, hostStore *hosts.Store, metrics *hosts.Tracker) func() netstat.PTPView {
	return func() netstat.PTPView {
		refs := []netstat.HostRef{}
		add := func(id, name string) {
			r := netstat.HostRef{ID: id, Name: name}
			if m, ok := metrics.Get(id); ok && m.Clock != nil && time.Since(m.ReceivedAt) < 30*time.Second {
				synced, est := m.Clock.Synced, m.Clock.EstErrorUs
				r.ClockSync, r.EstErrorUs = &synced, &est
			}
			r.Service = ptpServiceOf(metrics, id)
			refs = append(refs, r)
		}
		names := map[string]string{"": "local"}
		if all, err := hostStore.ListHosts(); err == nil {
			for _, h := range all {
				names[h.ID] = h.Label
				add(h.ID, h.Label)
			}
		}
		byInstance := map[string]string{}
		for _, in := range instances.List() {
			byInstance[in.ID] = in.HostID
		}
		list := store.PTPNodes()
		local := false
		for i := range list {
			if n, ok := nodes.Get(list[i].NodeID); ok {
				list[i].HostID = byInstance[n.InstanceID]
			}
			list[i].Host = names[list[i].HostID]
			local = local || list[i].HostID == ""
		}
		// Auf dem Rechner des Orchestrators gestartete Nodes haben keine Host-ID.
		if local {
			add("", "local")
		}
		return netstat.Aggregate(list, refs)
	}
}

// watchPTPAgreement meldet je Domain den Beginn und das Ende uneiniger Grandmaster und je Host einen nicht
// synchronen PTP-Dienst.
func watchPTPAgreement(ctx context.Context, every time.Duration, store *netstat.Store, hostStore *hosts.Store, metrics *hosts.Tracker, sink *alertsink.Sink) {
	open := map[int]bool{}
	var services netstat.ServiceAlarm
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		names := map[string]string{"": "local"}
		if all, err := hostStore.ListHosts(); err == nil {
			for _, h := range all {
				names[h.ID] = h.Label
			}
		}
		refs := []netstat.HostRef{}
		readings := []netstat.ServiceReading{}
		for id, name := range names {
			s := ptpServiceOf(metrics, id)
			refs = append(refs, netstat.HostRef{ID: id, Service: s})
			m, ok := metrics.Get(id)
			readings = append(readings, netstat.ServiceReading{HostID: id, Host: name, Fresh: ok && time.Since(m.ReceivedAt) < 30*time.Second, Service: s})
		}
		for _, e := range services.Evaluate(time.Now(), readings) {
			sink.Send(ptpServiceAlert(e))
		}
		now := netstat.Disagreeing(append(store.PTPNodes(), netstat.ServiceNodes(refs)...))
		for d, ids := range now {
			if !open[d] {
				open[d] = true
				sink.Send(alertsink.Alert{Kind: "ptp-gm-disagree", Severity: alertsink.SevWarning, Subject: "ptp-domain-" + strconv.Itoa(d),
					Message: fmt.Sprintf("PTP-Domain %d: verschiedene Grandmaster (%s)", d, strings.Join(ids, ", "))})
			}
		}
		for d := range open {
			if _, still := now[d]; !still {
				delete(open, d)
				sink.Send(alertsink.Alert{Kind: "ptp-gm-disagree", Severity: alertsink.SevInfo, Subject: "ptp-domain-" + strconv.Itoa(d),
					Message: fmt.Sprintf("PTP-Domain %d: wieder ein gemeinsamer Grandmaster", d)})
			}
		}
	}
}

// ptpServiceOf: letzter, frischer Stand des PTP-Dienstes eines Hosts (nil = Abfrage aus oder Host still).
func ptpServiceOf(metrics *hosts.Tracker, id string) *netstat.PTPService {
	if m, ok := metrics.Get(id); ok && time.Since(m.ReceivedAt) < 30*time.Second {
		return m.PTPService
	}
	return nil
}

func ptpServiceAlert(e netstat.ServiceEdge) alertsink.Alert {
	a := alertsink.Alert{Kind: "ptp-service-unlocked", Severity: alertsink.SevCritical, Subject: "host-" + e.HostID, Name: e.Host}
	switch {
	case !e.Raised:
		a.Severity, a.Message = alertsink.SevInfo, "PTP-Dienst: wieder in Ordnung oder Abfrage abgeschaltet"
	case e.Error == "no-pmc":
		a.Message = "PTP-Dienst: Werkzeug pmc nicht gefunden"
	case e.Error != "":
		a.Message = fmt.Sprintf("PTP-Dienst (Domain %d) antwortet nicht", e.Domain)
	default:
		a.Message = fmt.Sprintf("PTP-Dienst (Domain %d) nicht synchron", e.Domain)
	}
	return a
}
