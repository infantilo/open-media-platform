// Package db verbindet den Orchestrator mit PostgreSQL (UMSETZUNG.md D1,
// ARCHITECTURE.md §4.4) und wendet Schema-Migrationen an — Grundlage für
// layouts.Store/snapshots.Store, die ab D1 SQL statt Dateien nutzen.
//
// Bewusst kein Migrations-Framework (golang-migrate/goose o. Ä.): die
// Minimal-Dependency-Regel (UMSETZUNG.md §0 Punkt 5) verlangt eine
// Begründung vor jedem `go get` — für den hier gebrauchten Umfang (ein
// paar sequenzielle .sql-Dateien, kein Down-Migrations-Bedarf, kein
// Multi-DB-Support) wäre ein Framework Overhead ohne Gegenwert. Der
// Postgres-Treiber selbst ist die eine, unvermeidbare Ausnahme (reiner
// Wire-Protocol-Treiber für `database/sql`) — dieselbe Kategorie
// Ausnahme wie `nats.go` in `internal/eventbus` (docs/decisions.md,
// Schritt A6).
//
// `jackc/pgx/v5/stdlib` ersetzt seit D15 (ARCHITECTURE.md §19.3,
// UMSETZUNG.md D15, 2026-08-18) das bisherige `lib/pq` — nicht wegen
// Performance/API-Komfort, sondern weil `lib/pq` (seit Jahren im reinen
// Wartungsmodus) keine mehrere Hosts in einer einzigen DSN unterstützt.
// Postgres-HA (Patroni, 3 Knoten) braucht genau das: `Connect()` bekommt
// jetzt eine kommagetrennte Host-Liste + `target_session_attrs=read-write`
// (Postgres-Standardparameter seit v10, von pgx über die interne
// pgconn-DSN-Auswertung unterstützt) — der Pool verbindet sich beim
// (Re-)Connect automatisch mit dem Knoten, der gerade tatsächlich
// beschreibbar ist (Patronis aktueller Primary), ohne eigenen
// Discovery-Code. Gleiches Muster wie bei NATS/nats.go (D14) und
// async-nats (D14, SDK) — der jeweilige Client übernimmt die
// Mehr-Knoten-Auswahl selbst, kein zusätzlicher Proxy (HAProxy o. Ä.,
// sonst der übliche Patroni-Begleiter) nötig.
package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// migrationLockKey ist ein für dieses Projekt fest gewählter
// `pg_advisory_lock`-Schlüssel (beliebige, aber stabile int64-Zahl —
// kein Bezug zu Daten, nur Namensraum-Trennung falls dieselbe Postgres-
// Instanz später weitere, unabhängig gelockte Anwendungen bedient).
// Serialisiert `Migrate()` über parallele Aufrufer hinweg (mehrere
// Orchestrator-Prozesse, aber auch mehrere Go-Testpakete, die dieselbe
// Dev-Datenbank verwenden — `go test ./...` startet jedes Paket als
// eigenen Prozess und lief ohne diesen Lock in einen echten Race
// (`CREATE TABLE IF NOT EXISTS` ist in Postgres NICHT race-frei gegen
// gleichzeitige Erstversuche, siehe docs/decisions.md D1). Dieselbe
// Technik war ursprünglich auch als Baustein für die Orchestrator-HA-
// Leader-Wahl vorgesehen; diese läuft inzwischen über Raft statt Postgres
// (ARCHITECTURE.md §19.3, 2026-08-18, D12) — hier bleibt der Advisory-Lock
// nur für seinen ursprünglichen Zweck (Migrations-Serialisierung).
const migrationLockKey = 84271936

// Connect öffnet den Postgres-Pool. `database/sql` verbindet lazy (der
// erste echte Query-Fehler zeigt Erreichbarkeitsprobleme), deshalb
// zusätzlich ein `Ping()`, damit ein nicht erreichbarer Postgres beim
// Start sofort auffällt statt erst beim ersten API-Aufruf.
func Connect(dsn string) (*sql.DB, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("db: open: %w", err)
	}
	withTimeouts(cfg)
	db := stdlib.OpenDB(*cfg)
	// Pool-Grenzen: ohne Limit öffnet jede parallele Anfrage eine eigene
	// Verbindung und kann Postgres' max_connections (Standard 100) ausreizen.
	db.SetMaxOpenConns(envInt("OMP_DB_MAX_OPEN_CONNS", 40))
	db.SetMaxIdleConns(envInt("OMP_DB_MAX_IDLE_CONNS", 10))
	db.SetConnMaxIdleTime(5 * time.Minute)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("db: ping: %w", err)
	}
	return db, nil
}

// withTimeouts setzt Grenzen für Verbindungsaufbau, Abfragen und Sperren, sonst blockiert eine hängende Datenbank
// z. B. Instanzliste und Stop für immer (Review 2026-12-23). Angaben in der DSN haben Vorrang;
// OMP_DB_STATEMENT_TIMEOUT_MS=0 schaltet die Abfragegrenze ab.
func withTimeouts(cfg *pgx.ConnConfig) {
	if cfg.ConnectTimeout == 0 {
		cfg.ConnectTimeout = 5 * time.Second
	}
	set := func(name string, ms int) {
		if _, ok := cfg.RuntimeParams[name]; !ok && ms > 0 {
			cfg.RuntimeParams[name] = strconv.Itoa(ms)
		}
	}
	statement := 60000
	if v, err := strconv.Atoi(os.Getenv("OMP_DB_STATEMENT_TIMEOUT_MS")); err == nil {
		statement = v
	}
	set("statement_timeout", statement)
	set("lock_timeout", min(statement, 15000))
}

// Migrate wendet alle noch nicht angewendeten Dateien aus migrations/
// an (lexikalische Reihenfolge, deshalb das `NNNN_`-Präfix in den
// Dateinamen) — verfolgt per `schema_migrations`-Tabelle, welche Version
// bereits lief. Läuft komplett auf einer einzigen, per
// `pg_advisory_lock` gesperrten Verbindung (s. `migrationLockKey`) —
// advisory locks sind session-/verbindungsgebunden, ein Pool-Zugriff über
// `*sql.DB` direkt würde die Sperre nicht zuverlässig durchsetzen. Jede
// Datei läuft zusätzlich in einer eigenen Transaktion; schlägt eine fehl,
// bleiben bereits angewendete frühere Migrationen bestehen (kein
// Rollback über Dateigrenzen hinweg nötig, da jede Datei für sich atomar
// ist).
func Migrate(db *sql.DB) error {
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("db: acquire connection: %w", err)
	}
	defer conn.Close()
	// Migrationen und das Warten auf die Migrationssperre dürfen länger dauern als eine Abfrage.
	if _, err := conn.ExecContext(ctx, `SET statement_timeout = 0; SET lock_timeout = 0`); err != nil {
		return fmt.Errorf("db: migration timeouts: %w", err)
	}
	defer func() { _, _ = conn.ExecContext(ctx, `RESET statement_timeout; RESET lock_timeout`) }()

	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, migrationLockKey); err != nil {
		return fmt.Errorf("db: acquire migration lock: %w", err)
	}
	defer func() {
		_, _ = conn.ExecContext(ctx, `SELECT pg_advisory_unlock($1)`, migrationLockKey)
	}()

	if _, err := conn.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version     TEXT PRIMARY KEY,
			applied_at  TIMESTAMPTZ NOT NULL DEFAULT now()
		)
	`); err != nil {
		return fmt.Errorf("db: create schema_migrations: %w", err)
	}

	if _, err := conn.ExecContext(ctx, `ALTER TABLE schema_migrations ADD COLUMN IF NOT EXISTS breaking BOOLEAN NOT NULL DEFAULT false`); err != nil {
		return fmt.Errorf("db: extend schema_migrations: %w", err)
	}
	if _, breaking, err := unknownApplied(ctx, conn); err != nil {
		return err
	} else if len(breaking) > 0 {
		return fmt.Errorf("%w (incompatible migrations: %s)", ErrSchemaTooNew, strings.Join(breaking, ", "))
	}

	names, err := embeddedMigrations()
	if err != nil {
		return err
	}

	for _, name := range names {
		var applied bool
		if err := conn.QueryRowContext(ctx,
			`SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)`, name,
		).Scan(&applied); err != nil {
			return fmt.Errorf("db: check migration %s: %w", name, err)
		}
		if applied {
			continue
		}

		sqlBytes, err := migrationFiles.ReadFile("migrations/" + name)
		if err != nil {
			return fmt.Errorf("db: read migration %s: %w", name, err)
		}

		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("db: begin migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, string(sqlBytes)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("db: apply migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, breaking) VALUES ($1, $2)`, name, isBreaking(string(sqlBytes))); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("db: record migration %s: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("db: commit migration %s: %w", name, err)
		}
	}
	return nil
}

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}
