package main

import (
	"context"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/hostcmd"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/ioports"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/placement"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/profiles"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/safego"
)

// startHosts: Hosts, I/O-Karten, Verbrauchsprofile und Platzierung.
func (a *app) startHosts() {
	cfg := a.cfg
	ctx := a.ctx
	hub := a.hub
	hostMetricsTracker := a.hostMetricsTracker
	hostHistory := a.hostHistory
	nc := a.nc
	database := a.database
	jobsMod := a.jobsMod
	clusterNode := a.clusterNode
	graphSvc := a.graphSvc
	launcherSvc := a.launcherSvc
	// Remote-Host-Erkennung (ARCHITECTURE.md §18, UMSETZUNG.md D6 Teil 1).
	hostStore := hosts.NewStore(database)
	if nc != nil {
		sg := &hostcmd.Signer{Conn: nc, Keys: hostStore, Term: clusterNode.Term}
		hostSigner.Store(sg)
		// Hosts aus der Zeit vor der Signatur bekommen ihren Schlüssel, sobald sie online sind (nicht erst beim ersten Kommando).
		safego.Go("hostcmd.provision", func() {
			tick := time.NewTicker(20 * time.Second)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
					hs, err := hostStore.ListHosts()
					if err != nil {
						continue
					}
					for _, h := range hs {
						if m, ok := hostMetricsTracker.Get(h.ID); ok && time.Since(m.ReceivedAt) < 15*time.Second {
							sg.EnsureProvisioned(h.ID, 3*time.Second)
						}
					}
				}
			}
		})
	}

	// I/O-Karten als erstklassige Host-Ressource (ARCHITECTURE.md §6.1
	// Erweiterung 2026-07-10, UMSETZUNG.md D13) — Postgres-Atomarität
	// reicht für "genau einmal cluster-weit geclaimt" bereits aus (s.
	// internal/ioports-Paketkommentar), kein Bezug zur Raft-Cluster-
	// Schicht (D12) nötig.
	ioPortStore := ioports.NewStore(database)

	// Verbrauchsprofile pro Node-Typ (Kapitel 14 Teil 3, docs/END-GOAL-
	// FEATURES.md §14.3c) — tastet dieselben Instanz-/Host-Telemetrie-
	// Quellen ab wie placementEngine (unten), aggregiert sie aber pro
	// (Typ,Host) statt pro Host zu warnen. Eigenständiges Paket statt
	// Erweiterung von placement (andere Zuständigkeit: Datengrundlage/
	// Schätzung, nicht Alarm/Vorschlag). Vor placementEngine konstruiert
	// (Kapitel 14 Teil 4): dessen CheckHost braucht profileStore als
	// ProfileReader, um den Bedarf des zu startenden Node-Typs auf die
	// Host-Momentwerte zu projizieren, statt nur mit ihnen allein zu
	// rechnen.
	profileStore := profiles.NewStore(database)
	jobsMod.History, jobsMod.Profiles = hostHistory, profileStore
	// Trend-Daten (Kapitel 54): Stundenwerte der Host-Telemetrie in Postgres (30 Tage) — überleben Neustarts, Grundlage der
	// Auto-Kalibrierung der Live-Reserve und der 7-/30-Tage-Ansicht.
	hourStore := hosts.NewHourStore(database)
	if rows, herr := hourStore.Load(ctx, time.Now().Add(-30*24*time.Hour)); herr != nil {
		slog.Warn("trend: Stundenwerte nicht lesbar", "error", herr)
	} else {
		for id, r := range rows {
			hostHistory.Seed(id, r)
		}
	}
	hostHistory.OnHour = func(id string, row hosts.HourRow) {
		if serr := hourStore.Save(id, row); serr != nil {
			slog.Warn("trend: Stundenwert nicht gespeichert", "host", id, "error", serr)
		}
	}
	// Der Orchestrator-Rechner selbst ist kein Host-Agent und sendet keine Telemetrie über NATS: hier alle 5 s ins Verlaufsmodell
	// eintragen (Host-ID "local"), samt Live-Anteil der lokal gestarteten Instanzen.
	go recordLocalHost(ctx, launcherSvc, hostHistory)
	profileCollector := profiles.NewCollector(launcherSvc, hostMetricsTracker, profileStore)
	go profileCollector.Run(ctx)

	// Resource-Aware Placement — advisory-only Ausbaustufe (ARCHITECTURE.md
	// §6.1, UMSETZUNG.md D6 Teil 3): beobachtet die seit D6 Teil 1
	// vorhandene Host-Telemetrie, warnt aber nur — kein automatischer
	// Eingriff, s. Paketkommentar internal/placement. Vor workflowSvc
	// konstruiert (D7 Teil 2): dessen Ressourcen-Vorprüfung nutzt dieselbe
	// Engine (CheckHost) als harte Start-Vorbedingung.
	placementThresholds := placement.Thresholds{
		CPUPercent:        cfg.PlacementCPUThreshold,
		MemPercent:        cfg.PlacementMemThreshold,
		NetPercent:        cfg.PlacementNetThreshold,
		GpuPercent:        cfg.PlacementGpuThreshold,
		HealthyCPUPercent: cfg.PlacementHealthyCPUThreshold,
		HealthyMemPercent: cfg.PlacementHealthyMemThreshold,
		HealthyNetPercent: cfg.PlacementHealthyNetThreshold,
		HealthyGpuPercent: cfg.PlacementHealthyGpuThreshold,
	}
	// Kap. 157: läuft auf diesem Rechner ein Host-Agent, übernimmt er die lokalen Starts (Vorgabe: aus). Er ist dann in
	// der Platzierung kein eigener Host.
	var placementHosts placement.HostLister = hostStore
	if agent := os.Getenv("OMP_LOCAL_AGENT_HOST"); agent != "" {
		launcherSvc.SetLocalAgent(func() (string, error) { return hosts.LocalAgentID(hostStore, agent) })
		placementHosts = hosts.Without(hostStore, agent)
		slog.Info("local instances are run by the host agent on this machine", "host", agent)
	}
	placementEngine := placement.NewEngine(placementHosts, hostMetricsTracker, launcherSvc, hub, placementThresholds, profileStore)
	// Trend-Vorwarnung (Kapitel 54): OMP_PLACEMENT_PREDICT = off | warn (Standard: Alarm + Vorschlag) | act (auch automatische
	// Eskalation der Rolle, bevor die Schwelle erreicht ist); OMP_PLACEMENT_PREDICT_HORIZON_MIN = Vorlauf in Minuten (Standard 60).
	prediction := placement.DefaultPrediction
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("OMP_PLACEMENT_PREDICT"))); v == "off" || v == "warn" || v == "act" {
		prediction.Mode = v
	}
	if v, perr := strconv.Atoi(os.Getenv("OMP_PLACEMENT_PREDICT_HORIZON_MIN")); perr == nil && v >= 5 && v <= 480 {
		prediction.Horizon = time.Duration(v) * time.Minute
	}
	placementEngine.SetPrediction(hostHistory, prediction)
	launcherSvc.SetStartReserver(placementEngine)
	// D12 Teil 3: nur die aktuelle Leader-Instanz wertet aus/löst
	// Migrations-Empfehlungen aus (s. runWhileLeader-Doku) — ohne dieses
	// Gating würde jede Cluster-Instanz unabhängig denselben Alarm
	// erkennen und unabhängig eine Migration anstoßen (migration.go:
	// claimMigrationAttempt schützt nur innerhalb EINES Prozesses, nicht
	// clusterweit).
	// Instanzen auf Hosts kommen später und vielleicht ohne Neustart zurück: nur Fehlendes verbinden.
	launcherSvc.SetRemoteRestoredHook(func(instanceID string) {
		safego.Go("graph.restoreRemote", func() {
			restoreCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
			defer cancel()
			if missing := graphSvc.Restore(restoreCtx, graphSvc.Recall([]string{instanceID}), false); missing > 0 {
				slog.Warn("graph: connections not restored after host restart", "instance", instanceID, "missing", missing)
			}
		})
	})
	go runWhileLeader(ctx, clusterNode, "restore-remote", func(ctx context.Context) {
		launcherSvc.RestoreRemote()
		<-ctx.Done()
	})

	a.hostStore = hostStore
	a.ioPortStore = ioPortStore
	a.profileStore = profileStore
	a.placementThresholds = placementThresholds
	a.placementEngine = placementEngine
}
