-- Störungsfälle: ein Fall je Ursache (Regel + Stelle), Folgen hängen daran (internal/incidents).
CREATE TABLE IF NOT EXISTS incidents (
    id           BIGSERIAL PRIMARY KEY,
    rule         TEXT NOT NULL,
    root_node    TEXT NOT NULL,
    root_label   TEXT NOT NULL DEFAULT '',
    severity     TEXT NOT NULL,
    state        TEXT NOT NULL,
    opened_at    TIMESTAMPTZ NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL,
    closed_at    TIMESTAMPTZ,
    closed_by    TEXT NOT NULL DEFAULT '',
    occurrences  INTEGER NOT NULL DEFAULT 1,
    affected     JSONB NOT NULL DEFAULT '[]',
    result       JSONB NOT NULL DEFAULT '{}'
);
CREATE INDEX IF NOT EXISTS incidents_state_idx ON incidents (state, last_seen_at DESC);

CREATE TABLE IF NOT EXISTS incident_entries (
    id          BIGSERIAL PRIMARY KEY,
    incident_id BIGINT NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    actor       TEXT NOT NULL DEFAULT '',
    kind        TEXT NOT NULL,
    data        JSONB NOT NULL DEFAULT '{}'
);
CREATE INDEX IF NOT EXISTS incident_entries_incident_idx ON incident_entries (incident_id, at);
