-- Ordner eines Workflows (nur Ordnung in der Oberfläche). Eigene Spalte statt im JSON-Blob: Start/Stop/Scheduler schreiben den
-- Blob über Sekunden aus einem alten Stand zurück und würden die Zuordnung sonst verwerfen.
ALTER TABLE workflows ADD COLUMN IF NOT EXISTS folder TEXT NOT NULL DEFAULT '';
