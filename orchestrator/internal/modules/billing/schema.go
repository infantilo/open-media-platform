package billing

import "github.com/infantilo/openmediaplatform/orchestrator/internal/module"

// Migrations implementiert module.Migrator.
func (*Module) Migrations() []module.Migration {
	return []module.Migration{{Version: 1, Name: "billing", SQL: schemaV1}, {Version: 2, Name: "billing-usage-kinds", SQL: schemaV2}}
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

// V2: neue Verbrauchsarten, Kostenstellen-Kette, Zählerstände, Tarife/Sätze mit Gültigkeit, Monatsabschluss.
const schemaV2 = `
ALTER TABLE billing_usage
    ADD COLUMN IF NOT EXISTS chain         TEXT NOT NULL DEFAULT '', -- mögliche Kostenstellen-Träger, "art:id|art:id"
    ADD COLUMN IF NOT EXISTS bytes         DOUBLE PRECISION NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS gb_hours      DOUBLE PRECISION NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS media_seconds DOUBLE PRECISION NOT NULL DEFAULT 0;
UPDATE billing_usage SET chain = subject_type || ':' || subject_id WHERE chain = '';
-- Zählerstand je Quelle: gebucht wird nur der Zuwachs, auch über einen Neustart hinweg.
CREATE TABLE IF NOT EXISTS billing_meters (
    key        TEXT PRIMARY KEY,
    wall_s     DOUBLE PRECISION NOT NULL DEFAULT 0,
    cpu_s      DOUBLE PRECISION NOT NULL DEFAULT 0,
    done       BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO billing_meters (key, done) SELECT 'run:' || execution_id, true FROM billing_booked_runs ON CONFLICT DO NOTHING;
DROP TABLE billing_booked_runs;
CREATE TABLE IF NOT EXISTS billing_tariffs (valid_from DATE PRIMARY KEY, data JSONB NOT NULL, created_by TEXT NOT NULL DEFAULT '');
ALTER TABLE billing_rates ADD COLUMN IF NOT EXISTS valid_from DATE NOT NULL DEFAULT '2000-01-01';
ALTER TABLE billing_rates DROP CONSTRAINT billing_rates_pkey, ADD PRIMARY KEY (subject_type, subject_id, valid_from);
ALTER TABLE billing_items ADD COLUMN IF NOT EXISTS basis DOUBLE PRECISION NOT NULL DEFAULT 0;
CREATE TABLE IF NOT EXISTS billing_closings (
    month     TEXT PRIMARY KEY, -- JJJJ-MM
    report    JSONB NOT NULL,
    closed_by TEXT NOT NULL,
    closed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
`
