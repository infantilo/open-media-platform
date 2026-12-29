package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/backup"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/catalogdist"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/clusterupdate"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/funcdir"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hostsoftware"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/httpapi"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/nodeversions"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/safego"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/supervisorclient"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/updates"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/version"
	"github.com/infantilo/openmediaplatform/update"
)

// startMaintenance: Sicherung, Updates, Katalog-Verteilung und Versionen.
func (a *app) startMaintenance() {
	cfg := a.cfg
	ctx := a.ctx
	hostMetricsTracker := a.hostMetricsTracker
	database := a.database
	nodeHTTPClient := a.nodeHTTPClient
	clusterNode := a.clusterNode
	launcherNATS := a.launcherNATS
	launcherSvc := a.launcherSvc
	jwtSecret := a.jwtSecret
	domainAuditStore := a.domainAuditStore
	hostStore := a.hostStore
	placementEngine := a.placementEngine
	backupSvc := backup.NewService(backup.ParsePatroniNodes(cfg.PatroniNodes), cfg.BackupDir, cfg.BackupKeep).WithExtras(cfg.BackupKeyFiles, cfg.BackupPassphrase, cfg.BackupCopyDir)
	backupSvc.Warn = func(msg string, err error) { slog.Warn(msg, "error", err) }
	if cfg.BackupPassphrase == "" {
		slog.Info("backup: ohne OMP_BACKUP_PASSPHRASE kein Schlüsselbündel (Update-Schlüssel, mTLS-CA, Dateigeheimnisse sind nicht gesichert)")
	}
	if cfg.BackupIntervalHours > 0 {
		go runWhileLeader(ctx, clusterNode, "backup", func(ctx context.Context) {
			backup.RunSchedule(ctx, time.Duration(cfg.BackupIntervalHours)*time.Hour, 10*time.Minute, time.Hour, backupSvc.Newest,
				func(ctx context.Context) (string, error) {
					r, err := backupSvc.Create(ctx)
					return r.Name, err
				})
		})
	}
	supervisorClient := supervisorclient.New(cfg.SupervisorURL)
	updateDist := &updates.Distributor{
		Downloads: updates.NewDownloads(),
		Hosts: func() ([]updates.HostRef, error) {
			hs, err := hostStore.ListHosts()
			if err != nil {
				return nil, err
			}
			out := make([]updates.HostRef, 0, len(hs))
			for _, h := range hs {
				out = append(out, updates.HostRef{ID: h.ID, Label: h.Label})
			}
			return out, nil
		},
		Online: func(hostID string) bool {
			m, ok := hostMetricsTracker.Get(hostID)
			return ok && time.Since(m.ReceivedAt) < 20*time.Second
		},
		Request: func(subject string, data []byte, timeout time.Duration) ([]byte, error) {
			if launcherNATS == nil {
				return nil, errors.New("kein NATS verbunden")
			}
			return launcherNATS.RequestBytes(subject, data, timeout)
		},
	}
	// Kap. 85: importierte Container-Microservices auf Hosts verteilen. Soll-Zustand in Postgres, Abgleich nur auf dem Leader.
	catalogDist := &catalogdist.Service{
		Repo:   catalogdist.NewStore(database),
		Tokens: updates.NewDownloads(),
		Dir:    catalogBundleDir(cfg.UpdateDir),
		Hosts: func() ([]catalogdist.HostRef, error) {
			hs, err := updateDist.Hosts()
			if err != nil {
				return nil, err
			}
			out := make([]catalogdist.HostRef, 0, len(hs))
			for _, h := range hs {
				out = append(out, catalogdist.HostRef{ID: h.ID, Label: h.Label})
			}
			return out, nil
		},
		Online:  updateDist.Online,
		Request: updateDist.Request,
		Entry: func(typ, version string) (json.RawMessage, string, string, bool) {
			if e, ok := launcherSvc.ImportedEntry(typ, version); ok && e.Image != "" && e.Version == version {
				raw, err := json.Marshal(e)
				if err != nil {
					return nil, "", "", false
				}
				return raw, e.Image, e.Label, true
			}
			return nil, "", "", false
		},
	}
	// Kap. 85: Anzeige „welcher Host läuft mit welcher Version“ (Hosts-Tab).
	hostSoftwareSvc := &hostsoftware.Service{
		Hosts: func() ([]hostsoftware.HostRef, error) {
			hs, err := updateDist.Hosts()
			out := make([]hostsoftware.HostRef, 0, len(hs))
			for _, h := range hs {
				out = append(out, hostsoftware.HostRef{ID: h.ID, Label: h.Label})
			}
			return out, err
		},
		Online:  updateDist.Online,
		Request: updateDist.Request,
		Orchestrator: func() hostsoftware.Build {
			v := version.Current()
			return hostsoftware.Build{Version: v.Version, Commit: v.Commit, BuiltAt: v.BuiltAt, Release: v.Release}
		},
		Local: func() hostsoftware.Host {
			v := version.Current()
			h := hostsoftware.Host{Label: "Orchestrator", Nodes: []hostsoftware.Node{}, Agent: &hostsoftware.Build{Version: v.Version, Commit: v.Commit, BuiltAt: v.BuiltAt, Release: v.Release}}
			running, outdated := map[string]int{}, map[string]int{}
			for _, in := range httpapi.InstancesWithMetrics(launcherSvc, hostMetricsTracker) {
				if in.HostID != "" {
					continue
				}
				running[in.Type]++
				if in.Outdated {
					outdated[in.Type]++
				}
			}
			for _, e := range launcherSvc.Catalog() {
				n := hostsoftware.Node{Type: e.Type, Runner: e.Runner, Running: running[e.Type], Outdated: outdated[e.Type]}
				if n.Runner == "" {
					n.Runner = "process"
				}
				if e.Runner == "podman" {
					n.Version, n.Source = e.Version, "image"
				} else if len(e.Command) > 0 {
					n.Binary = filepath.Base(e.Command[0])
					st := update.StampOf(e.Command[0])
					n.Version, n.Commit, n.BuiltAt, n.Modified, n.Error = st.Version, st.Commit, st.BuiltAt, st.Modified, st.Error
					n.Size = st.Size
					if st.Error == "" {
						n.Source = "binary"
					}
				}
				h.Nodes = append(h.Nodes, n)
			}
			return h
		},
	}
	launcherSvc.SetRemoteTypeCheck(catalogDist.CheckStart)
	placementEngine.SetTypeAvailability(func(nodeType, hostID string) (bool, bool) {
		if e, ok := launcherSvc.ImportedEntry(nodeType, ""); ok {
			return true, catalogDist.InstalledOn(nodeType, e.Version, hostID)
		}
		return false, false
	})
	go runWhileLeader(ctx, clusterNode, "catalog-distribution", catalogDist.Run)
	// Kap. 111: Verzeichnis fremder Medienfunktionen. Lädt nur auf Knopfdruck eines Administrators etwas aus dem Netz.
	funcdir.Release = version.Release
	functionDir := &funcdir.Service{Store: funcdir.NewStore(database), Catalog: launcherSvc, Dist: catalogDist, Images: funcdir.PodmanImages{},
		Audit: func(actor, objectID, action string, details map[string]any) {
			domainAuditStore.Log(actor, "function_directory", objectID, action, details)
		}}
	if err := functionDir.SyncFixed(os.Getenv("OMP_FUNCTION_DIRECTORIES")); err != nil {
		slog.Warn("function directory: sources from OMP_FUNCTION_DIRECTORIES not applied", "error", err)
	}
	// Kapitel 28: Versionsspeicher für Node-Binaries; produktive Version gilt für
	// neu gestartete lokale Instanzen. Gestempelte, installierte Binaries werden
	// im Hintergrund archiviert (Rückkehr nach einem Update).
	nodeVersionStore := nodeversions.New(cfg.NodeVersionsDir)
	launcherSvc.SetBinaryResolver(nodeVersionStore.Resolve)
	launcherSvc.SetBinaryLookup(func(name, id string) (string, bool) {
		p, err := nodeVersionStore.Path(name, id)
		return p, err == nil
	})
	safego.Go("nodeversions.registerInstalled", func() {
		paths := map[string]string{}
		for _, c := range launcherSvc.Catalog() {
			if (c.Runner == "process" || c.Runner == "") && len(c.Command) > 0 {
				paths[filepath.Base(c.Command[0])] = c.Command[0]
			}
		}
		added, _ := nodeVersionStore.RegisterInstalled(paths)
		if len(added) > 0 {
			slog.Info("node-versionen: installierte Binaries archiviert", "count", len(added))
		}
	})
	updateSvc := updates.New(cfg.UpdateDir, cfg.UpdatePubKeyFile, cfg.UpdateAllowUnsigned, runtime.GOOS+"/"+runtime.GOARCH, 0)

	// Cluster-Rolling-Update (Kap. 84): Zustand in Postgres, Treiber nur auf dem Leader.
	clusterRolloutToken := clusterupdate.DeriveToken(jwtSecret)
	clusterRollout := &clusterupdate.Driver{
		Store: clusterupdate.NewPGStore(database),
		Members: &clusterupdate.HTTPMembers{
			Client: nodeHTTPClient,
			Token:  clusterRolloutToken,
			IssueURL: func(packageID string) string {
				return strings.TrimRight(cfg.OrchestratorURL, "/") + "/api/v1/host-updates/" + packageID + "?token=" + updateDist.Downloads.Issue(packageID)
			},
		},
		Local: clusterNode,
		Hosts: &clusterupdate.DistributorHosts{Dist: updateDist, Get: updateSvc.Get},
	}
	go runWhileLeader(ctx, clusterNode, "cluster-rollout", clusterRollout.Run)
	// Follower melden ihre HTTP-Adresse dem Leader (Cluster ohne Join gegründet): sonst fehlt sie im FSM und der Rollout
	// kann dieses Mitglied nicht ansteuern.
	go announceToLeader(ctx, clusterNode, cfg.OrchestratorURL, clusterRollout.Members.(*clusterupdate.HTTPMembers))

	a.backupSvc = backupSvc
	a.supervisorClient = supervisorClient
	a.updateDist = updateDist
	a.catalogDist = catalogDist
	a.hostSoftwareSvc = hostSoftwareSvc
	a.functionDir = functionDir
	a.nodeVersionStore = nodeVersionStore
	a.updateSvc = updateSvc
	a.clusterRolloutToken = clusterRolloutToken
	a.clusterRollout = clusterRollout
}
