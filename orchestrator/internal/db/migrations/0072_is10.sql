-- AMWA IS-10: Zustand des Autorisierungsservers (Clients, Einmal-Codes, Refresh-/Registrierungs-Tokens, Signaturschlüssel).
-- Eine Tabelle für alle Arten; expires_at NULL = läuft nicht ab.
CREATE TABLE is10_objects (
    kind       TEXT NOT NULL,
    id         TEXT NOT NULL,
    data       JSONB NOT NULL,
    expires_at TIMESTAMPTZ,
    PRIMARY KEY (kind, id)
);
