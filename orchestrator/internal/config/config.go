// Package config lädt die Orchestrator-Konfiguration aus Umgebungsvariablen.
package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// defaultNatsURL zeigt auf den per `make up` gestarteten Drei-Knoten-
// NATS-Cluster (ARCHITECTURE.md §19.3 Punkt 7, UMSETZUNG.md D14) —
// Ports/Adressen exakt wie in `Makefile`s `up`-Target (Client-Ports
// 4222/4223/4224). `nats.go` teilt die kommagetrennte Liste selbst auf.
const defaultNatsURL = "nats://localhost:4222,nats://localhost:4223,nats://localhost:4224"

// defaultPostgresURL zeigt auf den per `make up`/`make postgres-up`
// gestarteten Patroni-Dreiknoten-Cluster (ARCHITECTURE.md §19.3,
// UMSETZUNG.md D15) — Ports exakt wie in `Makefile`s `postgres-up`-Target
// (5432/5442/5452). `target_session_attrs=read-write` (Postgres-
// Standardparameter seit v10) sorgt dafür, dass sich der `pgx`-Treiber
// (seit D15 statt `lib/pq`, s. internal/db-Kopfkommentar) beim
// (Re-)Connect immer mit dem Knoten verbindet, der gerade tatsächlich
// beschreibbar ist — Patronis aktueller Primary, unabhängig davon, ob
// das noch Knoten 1 ist oder ein nach einer Promotion neuer. Kein
// eigener Discovery-Code nötig, gleiches Prinzip wie die kommagetrennte
// NatsURL oben (D14).
const defaultPostgresURL = "postgres://omp:omp@localhost:5432,localhost:5442,localhost:5452/omp?sslmode=disable&target_session_attrs=read-write"

// Config bündelt die zur Laufzeit veränderbaren Einstellungen des
// Orchestrators. Alle Felder haben sinnvolle Defaults für den lokalen
// Dev-Betrieb (siehe Load).
type Config struct {
	// Listen ist die Adresse, auf der der HTTP-Server lauscht (net/http-Syntax).
	Listen string
	// RegistryURL zeigt auf die NMOS-Registry (IS-04 Query/Registration API).
	RegistryURL string
	// RegistrySubscribe: Änderungen per Query-API-Abo (WebSocket) statt Abfragen (OMP_REGISTRY_SUBSCRIBE, Default an).
	RegistrySubscribe bool
	// OrchestratorURL ist die von gestarteten Instanzen erreichbare
	// Basis-URL des Orchestrators selbst (ARCHITECTURE.md §24.1,
	// UMSETZUNG.md C16) — genutzt von Control-Plane-Nodes
	// (z. B. omp-playout-automation), die den generischen Node-Proxy
	// (A8) statt eines direkten Node-zu-Node-Zugriffs ansprechen sollen.
	// Gleiches Muster wie RegistryURL: vom Launcher an jede gestartete
	// Instanz als OMP_ORCHESTRATOR_URL durchgereicht.
	OrchestratorURL string
	// NatsURL zeigt auf den NATS-Event-Bus — seit D14 (ARCHITECTURE.md
	// §19.3 Punkt 7, NATS-Clustering) im Default eine kommagetrennte
	// Liste aller drei Dev-Cluster-Knoten statt einer einzelnen Adresse.
	// `nats.go` teilt eine solche Liste selbst auf (`processUrlString`)
	// und wählt/failt automatisch zwischen den Servern um — kein
	// Code-Unterschied zum Ein-Knoten-Fall nötig, nur der Wert ändert
	// sich. Ein einzelner Eintrag (kein Komma) funktioniert unverändert.
	NatsURL string
	// NodeNatsURL ist die Adresse, die gestartete Nodes als OMP_NATS_URL bekommen (OMP_NODE_NATS_URL, Standard:
	// NatsURL). Bei NATS mit Anmeldung stehen hier die Zugangsdaten des eingeschränkten Node-Benutzers.
	NodeNatsURL string
	// UIDir ist das Verzeichnis, aus dem die UI-Shell statisch ausgeliefert wird.
	UIDir string
	// CatalogPath zeigt auf die Katalog-Datei des Instanz-Launchers
	// (UMSETZUNG.md C8) — Node-Typen, die sich aus der GUI heraus
	// starten lassen.
	CatalogPath string
	// PostgresURL ist die Verbindungs-DSN für Layouts/Snapshots
	// (UMSETZUNG.md D1, ARCHITECTURE.md §4.4) sowie seit S4
	// (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md) den Instanz-Launcher-
	// Zustand (vorher data/instances.json, C8) — kein separates DataDir
	// mehr nötig, dieses Feld wurde mit S4 entfernt (nichts referenzierte
	// es mehr; role-bindings.json war bereits mit D3 Teil 2 durch die
	// authz-Tabelle ersetzt). Default zeigt seit D15 (ARCHITECTURE.md
	// §19.3) auf den Patroni-Dreiknoten-Cluster statt eines Einzelknotens
	// (defaultPostgresURL-Doku oben).
	PostgresURL string
	// MTLSEnabled schaltet mTLS zwischen Orchestrator und Nodes ein
	// (UMSETZUNG.md D3, ARCHITECTURE.md §4.6) — Default **aus**, bewusst
	// additiv: ohne gesetztes OMP_MTLS_ENABLED verhält sich der
	// Orchestrator exakt wie vor D3 (reines HTTP, keine Zertifikate
	// nötig). Betrifft nur die Orchestrator→Node-Richtung (generischer
	// Proxy, IS-05-Client, Snapshot-Node-Client) — die vom Browser
	// erreichte Orchestrator-API selbst bleibt unverändert (das ist
	// IS-10/OAuth2-Scope, nicht Teil dieses Schritts, s.
	// docs/decisions.md D3).
	MTLSEnabled bool
	// MTLSCertFile/MTLSKeyFile sind das eigene Client-Zertifikat des
	// Orchestrators (von step-ca ausgestellt, deploy/dev/mtls-issue-
	// cert.sh); MTLSCAFile ist das Root-CA-Zertifikat, gegen das
	// Node-Server-Zertifikate verifiziert werden.
	MTLSCertFile string
	MTLSKeyFile  string
	MTLSCAFile   string
	// RegistryTLSEnabled schaltet TLS-Verifikation für die Verbindung
	// Orchestrator→NMOS-Registry ein (AMWA BCP-003-01, UMSETZUNG.md D16)
	// — unabhängig von MTLSEnabled (das betrifft nur Orchestrator↔Node,
	// s. Kommentar in main.go zu D3: die Registry-Verbindung war dort
	// bewusst ausgeklammert). Default **aus**, additiv wie MTLSEnabled:
	// ohne OMP_REGISTRY_TLS_ENABLED bleibt RegistryURL unverändert
	// Klartext-HTTP. Kein eigenes Client-Zertifikat nötig (anders als
	// MTLSEnabled/mTLS) — BCP-003-01 verlangt server-seitiges TLS für
	// NMOS-APIs, keine gegenseitige Authentifizierung; RegistryTLSCAFile
	// reused denselben step-ca-Root wie MTLSCAFile, weil dieselbe
	// Dev-CA beide Zertifikate ausstellt (deploy/dev/mtls-issue-cert.sh).
	RegistryTLSEnabled bool
	RegistryTLSCAFile  string
	// NatsTLSEnabled schaltet mTLS für die NATS-Verbindung
	// (Orchestrator→Event-Bus) ein (ARCHITECTURE.md §20.4 Restlücke
	// "NATS-Verschlüsselung") — unabhängig von MTLSEnabled (andere
	// Strecke, anderes Zertifikat, andere `make nats-tls-up`-
	// Gegenstelle). Default **aus**, additiv wie MTLSEnabled/
	// RegistryTLSEnabled: ohne OMP_NATS_TLS_ENABLED bleibt NatsURL
	// unverändert Klartext, auch wenn ein `tls://`-Schema drinsteht.
	// Echtes mTLS (nicht nur Server-TLS wie bei RegistryTLSEnabled),
	// weil der NATS-Server per `--tlsverify` (s. `make nats-tls-up`)
	// ein Client-Zertifikat verlangt — NatsTLSCertFile/-KeyFile sind
	// bewusst EIN geteiltes "nats-client"-Zertifikat für Orchestrator/
	// host-agent/jede Rust-Node-Instanz (Scope-Vereinfachung, keine
	// echte Pro-Instanz-Identität, s. deploy/dev/mtls-issue-cert.sh-
	// Aufruf in `make mtls-issue-certs`), nicht das eigene
	// MTLSCertFile-Zertifikat (andere Gegenstelle, andere SANs).
	NatsTLSEnabled  bool
	NatsTLSCertFile string
	NatsTLSKeyFile  string
	NatsTLSCAFile   string
	// JWTSecret ist ein direkt gesetztes HMAC-Secret für die
	// Token-Signierung (UMSETZUNG.md D3 Teil 2) — für echte Deployments,
	// die ein Secret aus einer eigenen Verwaltung (Vault, K8s-Secret, …)
	// einspeisen wollen. Leer im Dev-Default: dann greift
	// JWTSecretFile.
	JWTSecret string
	// JWTSecretFile ist der Pfad, unter dem der Orchestrator ein
	// automatisch generiertes Token-Secret persistiert, falls JWTSecret
	// leer ist (auth.LoadOrCreateSecret) — Zero-Config-Dev-Default,
	// gleiches Muster wie CatalogPath.
	JWTSecretFile string
	// PlacementCPUThreshold/PlacementMemThreshold (Prozent) markieren
	// einen Host mit laufenden Instanzen als überlastet (ARCHITECTURE.md
	// §6.1, UMSETZUNG.md D6 Teil 3 — erste, advisory-only Ausbaustufe).
	// PlacementHealthyCPUThreshold/PlacementHealthyMemThreshold legen
	// fest, ab wann ein anderer Host als Ausweichziel vorgeschlagen wird
	// (bewusst mit Abstand unter den Alarm-Schwellwerten, s.
	// placement.Thresholds-Doku).
	PlacementCPUThreshold        float64
	PlacementMemThreshold        float64
	PlacementHealthyCPUThreshold float64
	PlacementHealthyMemThreshold float64
	// PlacementNetThreshold/PlacementHealthyNetThreshold (Nutzerauftrag
	// 2026-09-02): dieselbe Rolle wie die CPU-Variante oben, nur gegen
	// die per Host-Agent gemessene NIC-Auslastung (s.
	// placement.Thresholds.NetPercent-Doku) — wirkungslos auf Hosts ohne
	// konfiguriertes Netz-Interface (OMP_HOST_AGENT_NET_IFACE).
	PlacementNetThreshold        float64
	PlacementHealthyNetThreshold float64
	// PlacementGpuThreshold/PlacementHealthyGpuThreshold (Nutzerauftrag
	// 2026-09-17, "GPU-Telemetrie im Placement jetzt umsetzen"): dieselbe
	// Rolle wie die Net-Variante oben, nur gegen die per Host-Agent
	// gemessene GPU-Auslastung (s. placement.Thresholds.GpuPercent-Doku)
	// — wirkungslos auf Hosts ohne konfigurierten GPU-Index
	// (OMP_HOST_AGENT_GPU_INDEX).
	PlacementGpuThreshold        float64
	PlacementHealthyGpuThreshold float64
	// AuditRetentionDays ist die Aufbewahrungsdauer des Audit-Logs (S5,
	// docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md) — audit.Store.RunRetention
	// löscht täglich Zeilen, die älter sind. <= 0 deaktiviert die
	// Löschung (s. audit.Store.PurgeOlderThan).
	AuditRetentionDays int
	// IncidentRetentionDays: Aufbewahrung geschlossener Störungsfälle (<= 0 = nie löschen).
	IncidentRetentionDays int
	// LogRetentionHours ist die Aufbewahrungsdauer des zentralen
	// Log-Kanals (ARCHITECTURE.md §25.2, UMSETZUNG.md D19) — deutlich
	// kürzer bemessen als AuditRetentionDays (Stunden statt Tage): das
	// Log-Volumen liegt um Größenordnungen höher, für eine
	// Störungsanalyse reichen wenige Tage. Gleiche Semantik wie
	// AuditRetentionDays (<= 0 deaktiviert die Löschung), zusätzlich der
	// JetStream-Stream-MaxAge (logbus.NewPublisher).
	LogRetentionHours int
	// WorkflowRunRetentionDays: Aufbewahrung der Lauf-Historie der Workflows
	// (Tabelle workflow_runs, Scheduler: geplant vs. real); <= 0 löscht nie.
	WorkflowRunRetentionDays int
	// OutboxRetentionDays / HostTokenRetentionDays / ProcessExecutionRetentionDays:
	// Aufbewahrung versendeter Outbox-Zeilen, verbrauchter Host-Einmaltokens
	// bzw. abgeschlossener Prozess-Ausführungen (internal/housekeeping);
	// <= 0 löscht nie.
	OutboxRetentionDays           int
	HostTokenRetentionDays        int
	ProcessExecutionRetentionDays int
	// Weitere Fristen (Tage, 0 = nie) und Grenzen der Logdateien in .run (internal/logrotate).
	ASRunRetentionDays          int
	PlayoutJournalRetentionDays int
	JobRetentionDays            int
	LogFileMaxMB                int
	LogFileKeep                 int
	LogDir                      string
	// BackupDir/PatroniNodes/BackupKeep (Nutzerwunsch 2026-08-13: Backup
	// über das Browser-UI) — spiegeln exakt deploy/dev/backup-omp.shs
	// BACKUP_DIR/BACKUP_KEEP, beide Wege teilen sich denselben Ordner und
	// dieselbe Rotation. Default relativ zum orchestrator/-Arbeits-
	// verzeichnis (Dev-Fallback, gleiches Muster wie UIDir/CatalogPath
	// oben) — start-omp.sh exportiert den tatsächlichen absoluten Pfad.
	BackupDir string
	// PatroniNodes ersetzt seit D15 (ARCHITECTURE.md §19.3) das frühere
	// PostgresContainer (ein fester Container-Name "omp-postgres" ergibt
	// keinen Sinn mehr — welcher der drei Patroni-Knoten gerade
	// tatsächlich Primary ist, wechselt bei jedem Failover). Format:
	// kommagetrennte "container=patroni-rest-url"-Paare; internal/backup
	// fragt bei jedem Backup/Restore neu über die REST-API nach ("/primary"
	// antwortet nur 200 auf dem aktuellen Primary), statt einen Knoten
	// fest anzunehmen. Defaults exakt wie in `Makefile`s
	// `postgres-up`-Target (REST-Ports 8008/8018/8028).
	PatroniNodes string
	BackupKeep   int
	// MxlHistoryMs: Puffer je MXL-Fluss in ms (MXL-Domänenoption history_duration; MXL-Standard 200).
	MxlHistoryMs int
	// Audit M8: Schlüsselbündel (verschlüsselt) neben jeder Sicherung und Kopie auf ein Fremdziel.
	BackupKeyFiles []string
	// Audit H1: zweiter Ursprung für Node-Oberflächen (internal/uiorigin). UIOriginListen leer = aus (Oberflächen laufen wie bisher in der Shell).
	UIOriginListen   string
	UIOriginURL      string
	UIIsolationTypes []string
	UIIsolationExtra []string
	BackupPassphrase string
	BackupCopyDir    string
	// BackupIntervalHours: geplante Sicherungen (Audit M8); 0 = aus. Standard 24.
	BackupIntervalHours int
	// SupervisorURL zeigt auf den eigenständigen Backup/Restore-
	// Supervisor-Prozess (supervisor/main.go, Nutzerwunsch 2026-08-13) —
	// lauscht nur auf 127.0.0.1, s. dessen Kopfkommentar zur
	// Vertrauensgrenze.
	SupervisorURL string
	// UpdateDir/UpdatePubKeyFile/UpdateAllowUnsigned steuern das
	// System-Update per Browser-Upload (docs/entwuerfe/ENTWURF-SYSTEM-UPDATE.md):
	// Ablage der Pakete, Datei mit den vertrauenswürdigen Ed25519-
	// Public-Keys (einer pro Zeile) und der Dev-Schalter für unsignierte
	// Pakete. Ohne Schlüssel und ohne AllowUnsigned wird jedes Paket
	// abgelehnt. start-omp.sh exportiert absolute Pfade.
	UpdateDir string
	// NodeVersionsDir: Versionsspeicher für Node-Binaries (Kapitel 28).
	NodeVersionsDir     string
	UpdatePubKeyFile    string
	UpdateAllowUnsigned bool
	// BootstrapOpen / BootstrapToken (Audit 2026-10-23 H2): solange kein Nutzer existiert, ist die API offen
	// (Erstanlage des Administrators). Das gilt nur für lokale Anfragen (Loopback ohne Proxy-Kopfzeilen), für
	// entfernte nur mit BootstrapOpen (OMP_BOOTSTRAP_OPEN=1) oder Kopfzeile X-Bootstrap-Token = BootstrapToken.
	BootstrapOpen  bool
	BootstrapToken string
	// Active-Directory-/LDAP-Anmeldung (Nutzerauftrag 2026-11-11, internal/directory). LDAPURL leer = aus.
	// OMP_LDAP_URL ("ldaps://dc1:636,ldaps://dc2:636"), OMP_LDAP_BASE_DN, OMP_LDAP_BIND_DN/_BIND_PASSWORD (Dienstkonto),
	// OMP_LDAP_USER_FILTER ({user}), OMP_LDAP_USER_ATTR, OMP_LDAP_GROUP_BASE_DN, OMP_LDAP_GROUP_FILTER ({dn}),
	// OMP_LDAP_REQUIRED_GROUP, OMP_LDAP_CA_FILE, OMP_LDAP_STARTTLS=1, OMP_LDAP_ALLOW_PLAIN=1 (nur Labor), OMP_LDAP_TIMEOUT_S.
	LDAPURL, LDAPBaseDN, LDAPBindDN, LDAPBindPassword, LDAPUserFilter, LDAPUserAttr string
	LDAPGroupBaseDN, LDAPGroupFilter, LDAPRequiredGroup, LDAPCAFile                 string
	LDAPStartTLS, LDAPAllowPlain                                                    bool
	LDAPTimeoutS                                                                    int
	// MetricsToken (Audit 2026-10-23, niedrig): gesetzt = /metrics verlangt „Authorization: Bearer <Token>“ (Prometheus
	// `authorization: credentials`). Leer = offen wie bisher (Netzwerk-Isolation).
	MetricsToken string
	// ClusterNodeID/ClusterRaftAddr/ClusterDataDir/ClusterPeers steuern
	// die Raft-Konsens-Schicht zwischen Orchestrator-Instanzen
	// (ARCHITECTURE.md §19.3, UMSETZUNG.md D12) — läuft immer (kein
	// Ein-/Ausschalter wie MTLSEnabled: ein Ein-Knoten-Cluster IST der
	// Normalfall, s. cluster.Config-Doku), nicht optional wie mTLS.
	// ClusterPeers leer bedeutet Ein-Knoten-Cluster (heutiges
	// Single-Host-Dev-Verhalten unverändert); gesetzt bedeutet
	// statisches Gründungs-Bootstrap mit dieser Mitgliederliste (D12
	// Teil 1). ClusterJoin (D12 Teil 2) ist das Gegenteil von
	// ClusterPeers-Bootstrap: statt sich selbst zu bootstrappen, wartet
	// die Instanz passiv, bis eine bestehende Leader-Instanz sie per
	// POST /api/v1/cluster/join aufnimmt (Operator-Aktion, s.
	// cluster.Config.SkipBootstrap-Doku) — beide Felder ergeben nur
	// gemeinsam Sinn, wenn ClusterJoin true ist, ist ClusterPeers
	// wirkungslos (New() bootstrapt dann gar nicht).
	ClusterNodeID   string
	ClusterRaftAddr string
	ClusterDataDir  string
	ClusterPeers    string
	ClusterJoin     bool

	// MinIO/S3-Objektspeicher (Kapitel 21 B5, Nachtrag 280) — additiv
	// wie MTLSEnabled: leeres MinioEndpoint heißt "Feature deaktiviert",
	// kein impliziter Zwang, `make s3-up` zu betreiben, um den Rest
	// von OMP zu nutzen (s. internal/objectstore-Paketdoku).
	MinioEndpoint  string
	MinioAccessKey string
	MinioSecretKey string
	MinioBucket    string
	MinioUseSSL    bool

	// StorageSecretKey (Kapitel 21, Nutzerauftrag 2026-09-24: super-
	// admin-verwaltete Storage-Backends, live hinzufügbar/entfernbar
	// ohne Neustart) — Base64-kodierter AES-256-Masterschlüssel, mit dem
	// internal/storagebackends die S3-Secret-Keys der einzelnen
	// Backends verschlüsselt in Postgres ablegt. Leer heißt "Feature
	// deaktiviert" (gleiche additive Linie wie MinioEndpoint) — dieser
	// EINE Wert bleibt bewusst außerhalb der UI (er verschlüsselt die
	// Backend-Secrets selbst, kann sich also nicht selbst dort
	// verwalten, wie bei jedem Secret-Management-System), alles darüber
	// hinaus ist voll UI-verwaltet, keine weiteren versteckten Configs.
	StorageSecretKey string
}

// Load liest die Konfiguration aus den Umgebungsvariablen OMP_LISTEN,
// OMP_ORCHESTRATOR_URL, OMP_REGISTRY_URL, OMP_NATS_URL, OMP_UI_DIR,
// OMP_CATALOG_PATH, OMP_POSTGRES_URL, OMP_MTLS_*, OMP_REGISTRY_TLS_*
// (ARCHITECTURE.md §4.6, UMSETZUNG.md D16), OMP_AUTH_JWT_*,
// OMP_PLACEMENT_*, OMP_AUDIT_RETENTION_DAYS, OMP_BACKUP_DIR/
// OMP_POSTGRES_PATRONI_NODES/OMP_BACKUP_KEEP und OMP_NODE_ID/
// OMP_RAFT_LISTEN/OMP_RAFT_DATA_DIR/OMP_CLUSTER_PEERS/OMP_CLUSTER_JOIN
// (ARCHITECTURE.md §19.3, UMSETZUNG.md D12); fehlende Werte
// fallen auf Defaults für den lokalen Dev-Betrieb zurück (Registry/
// NATS-Ports aus UMSETZUNG.md A2/A3, Postgres-Port aus D1, alle Pfade
// relativ zum orchestrator/-Arbeitsverzeichnis).
func Load() Config {
	mtlsEnabled, _ := strconv.ParseBool(getEnv("OMP_MTLS_ENABLED", "false"))
	registryTLSEnabled, _ := strconv.ParseBool(getEnv("OMP_REGISTRY_TLS_ENABLED", "false"))
	natsTLSEnabled, _ := strconv.ParseBool(getEnv("OMP_NATS_TLS_ENABLED", "false"))
	// ClusterNodeID zuerst aufgelöst, weil ClusterDataDirs Default davon
	// abhängt (../data/raft/<nodeID> statt eines von OMP_NODE_ID
	// unabhängigen fixen Pfades — sonst würden zwei Instanzen mit
	// unterschiedlichem OMP_NODE_ID, aber ohne explizit gesetztem
	// OMP_RAFT_DATA_DIR, versehentlich denselben Log/Snapshot-Ordner
	// teilen).
	registrySubscribe, err := strconv.ParseBool(getEnv("OMP_REGISTRY_SUBSCRIBE", "true"))
	if err != nil {
		registrySubscribe = true
	}
	clusterNodeID := getEnv("OMP_NODE_ID", "node-1")
	clusterJoin, _ := strconv.ParseBool(getEnv("OMP_CLUSTER_JOIN", "false"))
	minioUseSSL, _ := strconv.ParseBool(getEnv("OMP_MINIO_USE_SSL", "false"))
	return Config{
		Listen:             getEnv("OMP_LISTEN", ":8000"),
		OrchestratorURL:    getEnv("OMP_ORCHESTRATOR_URL", "http://localhost:8000"),
		RegistryURL:        getEnv("OMP_REGISTRY_URL", "http://127.0.0.1:8010"),
		RegistrySubscribe:  registrySubscribe,
		NatsURL:            getEnv("OMP_NATS_URL", defaultNatsURL),
		NodeNatsURL:        getEnv("OMP_NODE_NATS_URL", getEnv("OMP_NATS_URL", defaultNatsURL)),
		UIDir:              getEnv("OMP_UI_DIR", "../ui"),
		CatalogPath:        getEnv("OMP_CATALOG_PATH", "../deploy/catalog.json"),
		PostgresURL:        getEnv("OMP_POSTGRES_URL", defaultPostgresURL),
		MTLSEnabled:        mtlsEnabled,
		MTLSCertFile:       getEnv("OMP_MTLS_CERT_FILE", "../.run/mtls/orchestrator.crt"),
		MTLSKeyFile:        getEnv("OMP_MTLS_KEY_FILE", "../.run/mtls/orchestrator.key"),
		MTLSCAFile:         getEnv("OMP_MTLS_CA_FILE", "../.run/mtls/root_ca.crt"),
		RegistryTLSEnabled: registryTLSEnabled,
		RegistryTLSCAFile:  getEnv("OMP_REGISTRY_TLS_CA_FILE", "../.run/mtls/root_ca.crt"),
		NatsTLSEnabled:     natsTLSEnabled,
		NatsTLSCertFile:    getEnv("OMP_NATS_TLS_CERT_FILE", "../.run/mtls/nats-client.crt"),
		NatsTLSKeyFile:     getEnv("OMP_NATS_TLS_KEY_FILE", "../.run/mtls/nats-client.key"),
		NatsTLSCAFile:      getEnv("OMP_NATS_TLS_CA_FILE", "../.run/mtls/root_ca.crt"),
		JWTSecret:          getEnv("OMP_AUTH_JWT_SECRET", ""),
		JWTSecretFile:      getEnv("OMP_AUTH_JWT_SECRET_FILE", "../data/auth-jwt-secret"),
		// Defaults spiegeln placement.DefaultThresholds (bewusst hier
		// dupliziert statt importiert, config bleibt frei von
		// Business-Logik-Abhängigkeiten, gleiches Muster wie die
		// remoteCommand-Duplikation zwischen launcher und host-agent).
		PlacementCPUThreshold:        getEnvFloat("OMP_PLACEMENT_CPU_THRESHOLD", 85),
		PlacementMemThreshold:        getEnvFloat("OMP_PLACEMENT_MEM_THRESHOLD", 90),
		PlacementHealthyCPUThreshold: getEnvFloat("OMP_PLACEMENT_HEALTHY_CPU_THRESHOLD", 60),
		PlacementHealthyMemThreshold: getEnvFloat("OMP_PLACEMENT_HEALTHY_MEM_THRESHOLD", 70),
		PlacementNetThreshold:        getEnvFloat("OMP_PLACEMENT_NET_THRESHOLD", 85),
		PlacementHealthyNetThreshold: getEnvFloat("OMP_PLACEMENT_HEALTHY_NET_THRESHOLD", 60),
		PlacementGpuThreshold:        getEnvFloat("OMP_PLACEMENT_GPU_THRESHOLD", 85),
		PlacementHealthyGpuThreshold: getEnvFloat("OMP_PLACEMENT_HEALTHY_GPU_THRESHOLD", 60),
		// Default spiegelt audit.DefaultRetentionDays (bewusst hier
		// dupliziert statt importiert, gleiches Muster wie die
		// Placement-Defaults oben — config bleibt frei von
		// Business-Logik-Abhängigkeiten).
		AuditRetentionDays:            getEnvInt("OMP_AUDIT_RETENTION_DAYS", 90),
		IncidentRetentionDays:         getEnvInt("OMP_INCIDENT_RETENTION_DAYS", 180),
		LogRetentionHours:             getEnvInt("OMP_LOG_RETENTION_HOURS", 72),
		WorkflowRunRetentionDays:      getEnvInt("OMP_WORKFLOW_RUN_RETENTION_DAYS", 30),
		OutboxRetentionDays:           getEnvInt("OMP_OUTBOX_RETENTION_DAYS", 14),
		HostTokenRetentionDays:        getEnvInt("OMP_HOST_TOKEN_RETENTION_DAYS", 7),
		ProcessExecutionRetentionDays: getEnvInt("OMP_PROCESS_EXECUTION_RETENTION_DAYS", 180),
		ASRunRetentionDays:            getEnvInt("OMP_ASRUN_RETENTION_DAYS", 90),
		PlayoutJournalRetentionDays:   getEnvInt("OMP_PLAYOUT_JOURNAL_RETENTION_DAYS", 30),
		JobRetentionDays:              getEnvInt("OMP_JOB_RETENTION_DAYS", 90),
		LogFileMaxMB:                  getEnvInt("OMP_LOG_FILE_MAX_MB", 50),
		LogFileKeep:                   getEnvInt("OMP_LOG_FILE_KEEP", 5),
		LogDir:                        getEnv("OMP_LOG_DIR", stderrDir("../.run")),
		BackupDir:                     getEnv("OMP_BACKUP_DIR", "../.backups"),
		PatroniNodes: getEnv("OMP_POSTGRES_PATRONI_NODES",
			"omp-patroni-1=http://127.0.0.1:8008,omp-patroni-2=http://127.0.0.1:8018,omp-patroni-3=http://127.0.0.1:8028"),
		// Default spiegelt backup-omp.shs BACKUP_KEEP=14 (bewusst hier
		// dupliziert statt importiert, gleiches Muster wie die
		// Placement-/Audit-Defaults oben).
		BackupKeep:          getEnvInt("OMP_BACKUP_KEEP", 14),
		MxlHistoryMs:        getEnvInt("OMP_MXL_HISTORY_MS", 200),
		BackupIntervalHours: getEnvInt("OMP_BACKUP_INTERVAL_HOURS", 24),
		BackupKeyFiles:      backupKeyFiles(),
		UIOriginListen:      getEnv("OMP_UI_ORIGIN_LISTEN", ""),
		UIOriginURL:         getEnv("OMP_UI_ORIGIN_URL", ""),
		UIIsolationTypes:    splitList(getEnv("OMP_UI_ISOLATION_TYPES", "*")),
		UIIsolationExtra:    splitList(getEnv("OMP_UI_ISOLATION_EXTRA_PATHS", "/api/v1/events")),
		BackupPassphrase:    backupPassphrase(),
		BackupCopyDir:       getEnv("OMP_BACKUP_COPY_DIR", ""),
		SupervisorURL:       getEnv("OMP_SUPERVISOR_URL", "http://127.0.0.1:8091"),
		UpdateDir:           getEnv("OMP_UPDATE_DIR", "../.updates"),
		NodeVersionsDir:     getEnv("OMP_NODE_VERSIONS_DIR", "../.node-versions"),
		UpdatePubKeyFile:    getEnv("OMP_UPDATE_PUBKEY_FILE", "../.run/update-trusted.pub"),
		BootstrapOpen: func() bool {
			v, _ := strconv.ParseBool(getEnv("OMP_BOOTSTRAP_OPEN", "false"))
			return v
		}(),
		BootstrapToken:    getEnv("OMP_BOOTSTRAP_TOKEN", ""),
		MetricsToken:      getEnv("OMP_METRICS_TOKEN", ""),
		LDAPURL:           getEnv("OMP_LDAP_URL", ""),
		LDAPBaseDN:        getEnv("OMP_LDAP_BASE_DN", ""),
		LDAPBindDN:        getEnv("OMP_LDAP_BIND_DN", ""),
		LDAPBindPassword:  getEnv("OMP_LDAP_BIND_PASSWORD", ""),
		LDAPUserFilter:    getEnv("OMP_LDAP_USER_FILTER", ""),
		LDAPUserAttr:      getEnv("OMP_LDAP_USER_ATTR", ""),
		LDAPGroupBaseDN:   getEnv("OMP_LDAP_GROUP_BASE_DN", ""),
		LDAPGroupFilter:   getEnv("OMP_LDAP_GROUP_FILTER", ""),
		LDAPRequiredGroup: getEnv("OMP_LDAP_REQUIRED_GROUP", ""),
		LDAPCAFile:        getEnv("OMP_LDAP_CA_FILE", ""),
		LDAPStartTLS:      getEnv("OMP_LDAP_STARTTLS", "") == "1",
		LDAPAllowPlain:    getEnv("OMP_LDAP_ALLOW_PLAIN", "") == "1",
		LDAPTimeoutS:      getEnvInt("OMP_LDAP_TIMEOUT_S", 8),
		UpdateAllowUnsigned: func() bool {
			v, _ := strconv.ParseBool(getEnv("OMP_UPDATE_ALLOW_UNSIGNED", "false"))
			return v
		}(),
		// Defaults ergeben einen einzelnen Ein-Knoten-Cluster auf einer
		// unbenutzten lokalen Adresse — identisch zum heutigen
		// Single-Host-Dev-Verhalten, solange nicht mehrere Instanzen
		// gleichzeitig gestartet werden (dann müssen alle drei
		// OMP_CLUSTER_*-Werte pro Instanz eindeutig gesetzt werden, s.
		// UMSETZUNG.md D12 Teil 1 Verifikation).
		ClusterNodeID:   clusterNodeID,
		ClusterRaftAddr: getEnv("OMP_RAFT_LISTEN", "127.0.0.1:8300"),
		ClusterDataDir:  getEnv("OMP_RAFT_DATA_DIR", "../data/raft/"+clusterNodeID),
		ClusterPeers:    getEnv("OMP_CLUSTER_PEERS", ""),
		ClusterJoin:     clusterJoin,
		// Defaults passen zu `make s3-up` (s. Makefile) — ein Dev-
		// Setup, das MinIO per Makefile startet, braucht dafür keine
		// zusätzliche OMP_MINIO_*-Konfiguration.
		MinioEndpoint:    getEnv("OMP_MINIO_ENDPOINT", ""),
		MinioAccessKey:   getEnv("OMP_MINIO_ACCESS_KEY", "omp-minio-dev"),
		MinioSecretKey:   getEnv("OMP_MINIO_SECRET_KEY", "omp-minio-dev-pass"),
		MinioBucket:      getEnv("OMP_MINIO_BUCKET", "omp-assets"),
		MinioUseSSL:      minioUseSSL,
		StorageSecretKey: getEnv("OMP_STORAGE_SECRET_KEY", ""),
	}
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func getEnvFloat(key string, fallback float64) float64 {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return fallback
	}
	return f
}

// stderrDir: Verzeichnis der Datei, in die stderr geht (Normalfall: `>> .run/orchestrator.log 2>&1`), sonst fallback.
func stderrDir(fallback string) string {
	path, err := os.Readlink("/proc/self/fd/2")
	if err != nil || !filepath.IsAbs(path) || !strings.HasSuffix(path, ".log") {
		return fallback
	}
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
		return fallback
	}
	return filepath.Dir(path)
}

func getEnvInt(key string, fallback int) int {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback
	}
	i, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return i
}

// backupKeyFiles: Dateien/Verzeichnisse für das Schlüsselbündel der Sicherung (OMP_BACKUP_KEY_FILES, Komma-Liste). Standard: Update-Schlüssel,
// Dateigeheimnisse neben dem JWT-Geheimnis, mTLS-CA und step-ca unter .run. Fehlendes wird übersprungen.
func backupKeyFiles() []string {
	if v, ok := os.LookupEnv("OMP_BACKUP_KEY_FILES"); ok {
		var out []string
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	home, _ := os.UserHomeDir()
	jwt := getEnv("OMP_AUTH_JWT_SECRET_FILE", "../data/auth-jwt-secret")
	pub := getEnv("OMP_UPDATE_PUBKEY_FILE", "../.run/update-trusted.pub")
	runDir := filepath.Dir(pub) // dasselbe .run wie der Update-Schlüssel, damit der Pfad zur tatsächlichen Konfiguration passt
	out := []string{jwt, filepath.Join(filepath.Dir(jwt), "service-token"), pub, filepath.Join(runDir, "mtls"), filepath.Join(runDir, "step-ca")}
	if wrap := os.Getenv("OMP_AUTH_SECRET_WRAP_KEY_FILE"); wrap != "" {
		out = append(out, wrap) // ohne ihn ist eine Datenbanksicherung nicht wiederherstellbar
	}
	if home != "" {
		out = append(out, filepath.Join(home, ".omp-update"))
	}
	return out
}

// backupPassphrase: OMP_BACKUP_PASSPHRASE oder der Inhalt der Datei OMP_BACKUP_PASSPHRASE_FILE; leer = kein Schlüsselbündel.
func backupPassphrase() string {
	if v := os.Getenv("OMP_BACKUP_PASSPHRASE"); v != "" {
		return v
	}
	if f := os.Getenv("OMP_BACKUP_PASSPHRASE_FILE"); f != "" {
		if b, err := os.ReadFile(f); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return ""
}

func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// RedactURLs ersetzt Zugangsdaten in einer (ggf. kommagetrennten) Adressliste für Logs und Oberfläche.
func RedactURLs(list string) string {
	parts := strings.Split(list, ",")
	for i, p := range parts {
		scheme, rest := "", p
		if j := strings.Index(p, "://"); j >= 0 {
			scheme, rest = p[:j+3], p[j+3:]
		}
		if at := strings.LastIndex(rest, "@"); at >= 0 {
			parts[i] = scheme + "***@" + rest[at+1:]
		}
	}
	return strings.Join(parts, ",")
}
