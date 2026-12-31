-- Zustellung der Sendelisten: letzter Fehler und seit wann ein Stand offen ist.
ALTER TABLE feed_delivery ADD COLUMN IF NOT EXISTS last_error TEXT NOT NULL DEFAULT '';
ALTER TABLE feed_delivery ADD COLUMN IF NOT EXISTS delivered_at TIMESTAMPTZ;
