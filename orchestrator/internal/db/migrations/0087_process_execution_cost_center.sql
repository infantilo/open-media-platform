-- Kostenstelle, die beim Start eines Prozesslaufs gewählt wurde (Abrechnung); leer = Zuordnung des Prozesses.
ALTER TABLE process_executions ADD COLUMN IF NOT EXISTS cost_center_id TEXT NOT NULL DEFAULT '';
