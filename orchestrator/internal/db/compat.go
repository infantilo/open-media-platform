package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Kap. 153: Eine Datenbank kann neuer sein als das Programm (Rücksprung nach einem Update, gemischter Cluster).
// Vorgabe: Migrationen sind abwärtsverträglich, das ältere Programm läuft mit Hinweis weiter. Ist eine es nicht, trägt
// ihre Datei die Zeile BreakingMarker; ein Programm, das sie nicht kennt, startet dann nicht.

// BreakingMarker: eigene Zeile in einer Migration, mit der ein älteres Programm nicht mehr arbeiten kann.
const BreakingMarker = "-- omp:breaking"

// ErrSchemaTooNew: die Datenbank verlangt eine neuere Version des Programms.
var ErrSchemaTooNew = errors.New("db: the database requires a newer orchestrator version")

func isBreaking(sqlText string) bool {
	for _, line := range strings.Split(sqlText, "\n") {
		if strings.TrimSpace(line) == BreakingMarker {
			return true
		}
	}
	return false
}

func embeddedMigrations() ([]string, error) {
	entries, err := migrationFiles.ReadDir("migrations")
	if err != nil {
		return nil, fmt.Errorf("db: read embedded migrations: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	return names, nil
}

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// unknownApplied: angewendete Migrationen, die dieses Programm nicht kennt; breaking, wenn eine davon es ausschließt.
func unknownApplied(ctx context.Context, q querier) (unknown []string, breaking []string, err error) {
	known, err := embeddedMigrations()
	if err != nil {
		return nil, nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT version, breaking FROM schema_migrations ORDER BY version`)
	if err != nil {
		return nil, nil, fmt.Errorf("db: read applied migrations: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var v string
		var b bool
		if err := rows.Scan(&v, &b); err != nil {
			return nil, nil, fmt.Errorf("db: read applied migrations: %w", err)
		}
		if !slices.Contains(known, v) {
			unknown = append(unknown, v)
			if b {
				breaking = append(breaking, v)
			}
		}
	}
	return unknown, breaking, rows.Err()
}

// Ahead liefert die Migrationen der Datenbank, die dieses Programm nicht kennt (leer = gleich alt oder älter).
func Ahead(ctx context.Context, db *sql.DB) ([]string, error) {
	unknown, _, err := unknownApplied(ctx, db)
	return unknown, err
}
