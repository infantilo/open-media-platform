-- KI-Zugang Stufe 3 (UMSETZUNG.md Kap. 119.12): Anträge auf einzelne Aktionen. Ausgeführt wird erst nach Freigabe durch einen
-- Menschen; „status='wartet'“ wird genau einmal verlassen.
CREATE TABLE agent_actions (
    id            TEXT PRIMARY KEY,
    username      TEXT NOT NULL,
    org_id        TEXT NOT NULL DEFAULT '',
    access_id     TEXT NOT NULL,
    node_id       TEXT NOT NULL,
    node_label    TEXT NOT NULL DEFAULT '',
    kind          TEXT NOT NULL CHECK (kind IN ('param', 'method')),
    name          TEXT NOT NULL,
    unit          TEXT NOT NULL DEFAULT '',
    canonical     TEXT NOT NULL,
    hash          TEXT NOT NULL,
    preconditions JSONB NOT NULL,
    class         TEXT NOT NULL CHECK (class IN ('config', 'onair')),
    reason        TEXT NOT NULL DEFAULT '',
    old_value     JSONB,
    status        TEXT NOT NULL DEFAULT 'wartet' CHECK (status IN ('wartet', 'ausgefuehrt', 'abgelehnt', 'fehlgeschlagen')),
    decided_by    TEXT NOT NULL DEFAULT '',
    decided_at    TIMESTAMPTZ,
    result        TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at    TIMESTAMPTZ NOT NULL
);
CREATE INDEX agent_actions_open ON agent_actions (status, expires_at);
