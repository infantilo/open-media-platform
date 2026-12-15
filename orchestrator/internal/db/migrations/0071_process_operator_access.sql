-- Prozesse für Operatoren: ein Prozess wird auf dem Dashboard zum Start angeboten ({enabled, users, groups}; leere Listen = alle
-- angemeldeten Personen). NULL = nicht angeboten.
ALTER TABLE process_definitions ADD COLUMN IF NOT EXISTS operator_access JSONB;
