-- KI-Zugang Stufe 2 (UMSETZUNG.md Kap. 119.9): Vorschläge. Sie ändern nichts; ein Mensch übernimmt sie über die vorhandenen Routen.
CREATE TABLE agent_proposals (
    id          TEXT PRIMARY KEY,
    username    TEXT NOT NULL,
    org_id      TEXT NOT NULL DEFAULT '',
    access_id   TEXT NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('workflow', 'playlist')),
    name        TEXT NOT NULL DEFAULT '',
    target      TEXT NOT NULL DEFAULT '',
    content     JSONB NOT NULL,
    issues      JSONB NOT NULL DEFAULT '[]',
    valid       BOOLEAN NOT NULL,
    status      TEXT NOT NULL DEFAULT 'offen' CHECK (status IN ('offen', 'uebernommen', 'verworfen')),
    decided_by  TEXT NOT NULL DEFAULT '',
    decided_at  TIMESTAMPTZ,
    result_ref  TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at  TIMESTAMPTZ NOT NULL
);
CREATE INDEX agent_proposals_owner ON agent_proposals (username, created_at DESC);
