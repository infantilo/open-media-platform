-- Dienstzugänge für externe Systeme (z. B. eine Datendrehscheibe): eigener, widerrufbarer Token mit Freigaben je Kanal.
CREATE TABLE IF NOT EXISTS service_access (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    token_hash   TEXT NOT NULL UNIQUE,
    prev_hash    TEXT NOT NULL DEFAULT '',
    prev_until   TIMESTAMPTZ,
    scopes       JSONB NOT NULL,
    channels     JSONB NOT NULL,
    cidrs        JSONB NOT NULL,
    org_id       TEXT NOT NULL,
    created_by   TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL,
    expires_at   TIMESTAMPTZ NOT NULL,
    revoked_at   TIMESTAMPTZ,
    last_used_at TIMESTAMPTZ,
    last_ip      TEXT NOT NULL DEFAULT ''
);
-- Ein Name steht nur einmal für einen aktiven Zugang (er erscheint im Audit als service:<name>).
CREATE UNIQUE INDEX IF NOT EXISTS service_access_name ON service_access (name) WHERE revoked_at IS NULL;
