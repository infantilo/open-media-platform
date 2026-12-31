package billing

import "github.com/infantilo/openmediaplatform/orchestrator/internal/module"

// Migrations implementiert module.Migrator.
func (*Module) Migrations() []module.Migration {
	return []module.Migration{{Version: 1, Name: "billing", SQL: schemaV1}}
}

const schemaV1 = `
CREATE TABLE IF NOT EXISTS billing_cost_centers (
    id         TEXT PRIMARY KEY,
    number     TEXT NOT NULL UNIQUE,
    name       TEXT NOT NULL,
    kind       TEXT NOT NULL,
    active     BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS billing_assignments (
    subject_type   TEXT NOT NULL,
    subject_id     TEXT NOT NULL,
    cost_center_id TEXT NOT NULL REFERENCES billing_cost_centers(id) ON DELETE CASCADE,
    PRIMARY KEY (subject_type, subject_id)
);
CREATE TABLE IF NOT EXISTS billing_rates (
    subject_type TEXT NOT NULL,
    subject_id   TEXT NOT NULL,
    per_hour     DOUBLE PRECISION NOT NULL,
    PRIMARY KEY (subject_type, subject_id)
);
CREATE TABLE IF NOT EXISTS billing_usage (
    hour           TIMESTAMPTZ NOT NULL,
    subject_type   TEXT NOT NULL,
    subject_id     TEXT NOT NULL,
    subject_name   TEXT NOT NULL,
    cost_center_id TEXT NOT NULL DEFAULT '',
    fixed          BOOLEAN NOT NULL DEFAULT false, -- aus einem Zeitplan: wird nicht umgebucht
    seconds        DOUBLE PRECISION NOT NULL DEFAULT 0,
    node_seconds   DOUBLE PRECISION NOT NULL DEFAULT 0,
    core_seconds   DOUBLE PRECISION NOT NULL DEFAULT 0,
    energy_wh      DOUBLE PRECISION NOT NULL DEFAULT 0,
    energy_est_wh  DOUBLE PRECISION NOT NULL DEFAULT 0,
    runs           INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (hour, subject_type, subject_id, cost_center_id, fixed)
);
CREATE TABLE IF NOT EXISTS billing_booked_runs (
    execution_id TEXT PRIMARY KEY,
    booked_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS billing_items (
    id             TEXT PRIMARY KEY,
    cost_center_id TEXT NOT NULL DEFAULT '',
    day            DATE NOT NULL,
    label          TEXT NOT NULL,
    amount         DOUBLE PRECISION NOT NULL,
    monthly        BOOLEAN NOT NULL DEFAULT false,
    split          TEXT NOT NULL DEFAULT '', -- Umlage nach Nutzung: hours | coreHours | energy
    until          DATE,
    created_by     TEXT NOT NULL DEFAULT ''
);
`
