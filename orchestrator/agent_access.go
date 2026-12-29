package main

import (
	"context"
	"database/sql"
	"log/slog"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/agentaccess"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/alertsink"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/cluster"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/domainaudit"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/httpapi"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

// newAgentAccess baut den KI-Zugang (UMSETZUNG.md Kap. 119) auf; nur bei eingeschaltetem Modul `agentaccess` aufrufen.
func newAgentAccess(database *sql.DB, authzStore *authz.Store, kv module.NodeSettings, hostStore *hosts.Store) (*agentaccess.Store, httpapi.AgentAccess) {
	users := auth.NewStore(database)
	settings := agentaccess.NewSettingsStore(kv)
	store := agentaccess.NewStore(database, users, authzStore, settings)
	names := func(ctx context.Context) (userNames, hostNames []string) {
		if list, err := users.List(ctx); err == nil {
			for _, u := range list {
				userNames = append(userNames, u.Username)
			}
		}
		if list, err := hostStore.ListHosts(); err == nil {
			for _, h := range list {
				hostNames = append(hostNames, h.Label, h.Hostname)
			}
		}
		return userNames, hostNames
	}
	return store, httpapi.AgentAccess{Store: store, Settings: settings, Names: names}
}

// watchAgentExpiry meldet einmal je Zugang, dass er bald abläuft (Audit und Benachrichtigungsweg; die Oberfläche zeigt es zusätzlich).
func watchAgentExpiry(ctx context.Context, clusterNode *cluster.Node, store *agentaccess.Store, sink *alertsink.Sink, audit *domainaudit.Store) {
	alertsink.RegisterKind(alertsink.KindInfo{Kind: "agent-access-expiring", Severity: alertsink.SevInfo, Group: "user", Label: "KI-Zugang läuft ab", LabelEN: "AI access expiring", OptIn: true})
	runWhileLeader(ctx, clusterNode, "agent-access-expiry", func(ctx context.Context) {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			list, err := store.ExpiringUnnotified(ctx, time.Duration(store.Settings.Get().NotifyLeadHours)*time.Hour)
			if err != nil {
				slog.Warn("agent access: expiry check failed", "error", err)
			}
			for _, g := range list {
				msg := "KI-Zugang von " + g.Username + " läuft am " + g.ExpiresAt.Local().Format("02.01.2006 15:04") + " ab"
				audit.Log(g.Username, "agent_access", g.ID, "expires-soon", map[string]any{"expiresAt": g.ExpiresAt})
				sink.Send(alertsink.Alert{Kind: "agent-access-expiring", Severity: "info", Subject: g.ID, Name: g.Note, Message: msg})
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}
