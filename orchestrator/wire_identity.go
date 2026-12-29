package main

import (
	"context"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/accessrules"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/assetlinks"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/audit"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/directory"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/domainaudit"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/groups"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/httpapi"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/organizations"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/storagebackends"
)

// startIdentity: Anmeldung, Rechte, Verzeichnisdienst, Audit und Speicher-Backends.
func (a *app) startIdentity() {
	cfg := a.cfg
	ctx := a.ctx
	hub := a.hub
	database := a.database
	secretBox := a.secretBox
	jwtSecret := a.jwtSecret
	nodeOptionStore := a.nodeOptionStore
	// Nutzer-/Rollenmodell (ARCHITECTURE.md §12, UMSETZUNG.md D3 Teil 2)
	// — ersetzt die bisherige data/role-bindings.json (C13-Stub) durch
	// die authz-Tabelle; JWTSecret hat Vorrang vor JWTSecretFile (echte
	// Deployments speisen ein eigenes Secret ein statt eines
	// auto-generierten).
	if v, err := strconv.Atoi(os.Getenv("OMP_AUTH_MIN_PASSWORD")); err == nil && v >= 8 {
		auth.MinPasswordLength = v
	}
	authSvc := auth.NewService(auth.NewStore(database), jwtSecret)
	// Signaturschlüssel rotierbar halten — nicht, wenn das Geheimnis fest per OMP_AUTH_JWT_SECRET vorgegeben ist.
	var rotateSigningKey func(context.Context, bool) error
	if cfg.JWTSecret == "" {
		ring, err := auth.NewKeyRing(context.Background(), database, secretBox, jwtSecret)
		if err != nil {
			slog.Error("token signing keys unavailable", "error", err)
			os.Exit(1)
		}
		authSvc.UseKeyRing(ring)
		rotateSigningKey = ring.Rotate
	}
	authzStore := authz.NewStore(database)
	// Neustart einer freistehenden Instanz vergibt eine neue ID: ihre Rechte gehen mit, sonst darf eine Automation danach nichts mehr steuern.
	nodeOptionStore.OnMove = authzStore.MoveInstanceBindings
	// Active-Directory-/LDAP-Anmeldung (internal/directory): Einstellungen in der Oberfläche (Tabelle directory_config),
	// Rückfall auf OMP_LDAP_*; Änderungen wirken sofort. Fehlkonfiguration beendet den Start nicht (lokale Konten bleiben).
	dirMap := directory.NewMapStore(database)
	dirMap.OnChange = authzStore.Invalidate
	var envUrls []string
	for _, u := range strings.Split(cfg.LDAPURL, ",") {
		if u = strings.TrimSpace(u); u != "" {
			envUrls = append(envUrls, u)
		}
	}
	dirMgr, derr := directory.NewManager(database, cfg.StorageSecretKey, directory.Settings{
		Enabled: len(envUrls) > 0, URLs: envUrls, StartTLS: cfg.LDAPStartTLS, AllowPlain: cfg.LDAPAllowPlain, CAFile: cfg.LDAPCAFile,
		BaseDN: cfg.LDAPBaseDN, BindDN: cfg.LDAPBindDN, UserFilter: cfg.LDAPUserFilter, UserAttr: cfg.LDAPUserAttr,
		GroupBaseDN: cfg.LDAPGroupBaseDN, GroupFilter: cfg.LDAPGroupFilter, RequiredGroup: cfg.LDAPRequiredGroup, TimeoutS: cfg.LDAPTimeoutS,
	}, cfg.LDAPBindPassword)
	if derr != nil {
		slog.Error("LDAP/Active Directory: OMP_STORAGE_SECRET_KEY ungültig, Verzeichnis-Anmeldung bleibt aus", "err", derr)
		os.Exit(1)
	}
	if err := dirMgr.Reload(ctx); err != nil {
		slog.Error("LDAP/Active Directory: Konfiguration unbrauchbar, Verzeichnis-Anmeldung bleibt aus", "err", err)
	} else if dirMgr.Enabled() {
		slog.Info("LDAP/Active Directory: Anmeldung aktiv")
	}
	authSvc.SetDirectory(dirMgr, dirMap)
	go dirMgr.Watch(ctx, 20*time.Second)
	// Kapitel 21 B14 (Nachtrag 283) — s. internal/organizations-Paketdoku.
	orgStore := organizations.NewStore(database)
	// Nutzerauftrag 2026-09-24: gruppenbasierte Rechteverwaltung — s.
	// internal/groups-Paketdoku. Unconditional wie orgStore (kein Env-
	// Var-Gate wie bei den Storage-Backends, da Gruppen kein Secret
	// verschlüsseln und keine externe Infrastruktur brauchen).
	groupStore := groups.NewStore(database)
	// Zugriffsregeln: wer welche Quellen/Senken sehen und schalten darf (Whitelist/Blacklist je Nutzer, Gruppe, global)
	accessRuleStore := accessrules.NewStore(database)
	accessEngine := &accessrules.Engine{Store: accessRuleStore, GroupIDs: func(username string) []string {
		gs, err := groupStore.GroupsForUser(username)
		if err != nil {
			return nil
		}
		ids := make([]string, 0, len(gs))
		for _, g := range gs {
			ids = append(ids, g.ID)
		}
		return ids
	}}
	groupStore.OnChange = authzStore.Invalidate // Audit H7: Mitgliedschaftsänderung verwirft den Rechte-Cache sofort
	auditStore := audit.NewStore(database, hub)
	// S5 (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md): Startup- + täglicher
	// Retention-Lauf, löscht Audit-Zeilen älter als cfg.AuditRetentionDays.
	// Fachliches Domain-Audit (Kapitel 21 B13), additiv zu auditStore oben
	// — s. internal/domainaudit-Paketdoku. Teilt sich cfg.AuditRetentionDays
	// (kein eigener Konfigurationswert: reine Verdopplung ohne fachlichen
	// Unterschied zwischen den beiden Aufbewahrungsfristen).
	domainAuditStore := domainaudit.NewStore(database, hub)

	// Asset<->Workflow-Verknüpfung (Kapitel 21 B10, Nachtrag 277,
	// Nutzerentscheidung 2026-09-23: generische Link-API).
	assetLinkStore := assetlinks.NewStore(database)

	// Storage-Backend-Registry (Nutzerauftrag 2026-09-24: super-admin-
	// verwaltete, live hinzufügbare/entfernbare S3/MinIO-Ziele — löst
	// Kapitel 21 B5s einzelnes, fest über OMP_MINIO_* konfiguriertes
	// objectstore.Client ab, Nachtrag 280/285). Additiv wie mTLS: leerer
	// OMP_STORAGE_SECRET_KEY lässt storageBackendStore als nil-Interface,
	// sowohl die Verwaltungs- als auch die Presigned-URL-Endpunkte
	// antworten dann 503/404 statt zu crashen. Ein GESETZTER, aber
	// ungültiger Schlüssel (falsche Länge/Kodierung) ist dagegen fatal —
	// anders als "Feature nicht konfiguriert" deutet das auf einen
	// Tippfehler hin, den ein Admin sofort sehen soll, nicht erst beim
	// ersten fehlschlagenden Backend-Zugriff.
	// storageBackendSvc bleibt bewusst ein Interface-Wert (nicht der
	// konkrete *storagebackends.Store), obwohl storageBackendStore unten
	// selbst schon der konkrete Typ ist — ein nil *storagebackends.Store
	// in ein Interface eingepackt wäre NICHT `== nil` (klassische Go-
	// Falle), server.go's `if options.storageBackends != nil` würde dann
	// fälschlich "aktiv" sehen, obwohl gar kein Store existiert. Diese
	// Variable wird nur zugewiesen, wenn wirklich ein Store entstand.
	var storageBackendSvc httpapi.StorageBackendService
	var storageBackendStore *storagebackends.Store
	if cfg.StorageSecretKey != "" {
		var err error
		storageBackendStore, err = storagebackends.NewStore(database, cfg.StorageSecretKey)
		if err != nil {
			slog.Error("storage backends: invalid OMP_STORAGE_SECRET_KEY", "error", err)
			os.Exit(1)
		}

		// Einmalige Migrations-Komfortfunktion: ein bestehendes Dev-Setup
		// mit den alten OMP_MINIO_*-Variablen, aber noch ohne ein einziges
		// registriertes Backend, bekommt automatisch einen sichtbaren,
		// voll bedienbaren Eintrag dafür — kein "hidden config" mehr (s.
		// Nutzerauftrag), sondern ab dem ersten Start in der UI (Admin-
		// istration > Storage) sichtbar und danach normal editierbar/
		// löschbar wie jedes andere Backend.
		if existing, err := storageBackendStore.List(); err == nil && len(existing) == 0 && cfg.MinioEndpoint != "" {
			seedInput := storagebackends.Input{
				Name: "Default (aus OMP_MINIO_* migriert)", Provider: "minio",
				Endpoint: cfg.MinioEndpoint, Bucket: cfg.MinioBucket,
				AccessKey: cfg.MinioAccessKey, SecretKey: cfg.MinioSecretKey, UseSSL: cfg.MinioUseSSL,
			}
			if seeded, err := storageBackendStore.Create(ctx, seedInput, "system"); err != nil {
				slog.Warn("storage backends: could not auto-migrate legacy OMP_MINIO_* config", "error", err)
			} else {
				slog.Info("storage backends: auto-migrated legacy OMP_MINIO_* config into a visible backend",
					"id", seeded.ID, "name", seeded.Name, "hint", "safe to remove OMP_MINIO_* once confirmed working in Administration > Storage")
			}
		}

		activeCount := 0
		if failed, err := storageBackendStore.WarmAll(ctx); err != nil {
			slog.Warn("storage backends: could not list backends to pre-warm", "error", err)
		} else if len(failed) > 0 {
			slog.Warn("storage backends: some backends are currently unreachable (will retry lazily on first use)", "backends", failed)
		} else if all, err := storageBackendStore.List(); err == nil {
			activeCount = len(all)
		}
		slog.Info("storage backends: enabled", "count", activeCount)
		storageBackendSvc = storageBackendStore
	} else {
		slog.Info("storage backends: disabled (OMP_STORAGE_SECRET_KEY unset) — set it to a base64-encoded 32-byte key to enable Administration > Storage")
	}

	a.authSvc = authSvc
	a.rotateSigningKey = rotateSigningKey
	a.authzStore = authzStore
	a.dirMap = dirMap
	a.dirMgr = dirMgr
	a.orgStore = orgStore
	a.groupStore = groupStore
	a.accessRuleStore = accessRuleStore
	a.accessEngine = accessEngine
	a.auditStore = auditStore
	a.domainAuditStore = domainAuditStore
	a.assetLinkStore = assetLinkStore
	a.storageBackendSvc = storageBackendSvc
	a.storageBackendStore = storageBackendStore
}
