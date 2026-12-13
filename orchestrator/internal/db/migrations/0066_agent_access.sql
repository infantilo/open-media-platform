-- KI-Zugänge (MCP, UMSETZUNG.md Kap. 119.3): Token nur als Hash. expires_at NULL = unbegrenzt.
CREATE TABLE agent_access (
    id              TEXT PRIMARY KEY,
    token_hash      TEXT NOT NULL UNIQUE,
    username        TEXT NOT NULL,
    user_id         TEXT NOT NULL,
    epoch           BIGINT NOT NULL,
    stage           INTEGER NOT NULL,
    scope           JSONB NOT NULL DEFAULT '{}',
    cidr            TEXT NOT NULL DEFAULT '',
    note            TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL,
    expires_at      TIMESTAMPTZ,
    revoked_at      TIMESTAMPTZ,
    last_used_at    TIMESTAMPTZ,
    last_used_ip    TEXT NOT NULL DEFAULT '',
    use_count       BIGINT NOT NULL DEFAULT 0,
    notified_at     TIMESTAMPTZ
);
CREATE INDEX agent_access_user ON agent_access (username);
ALTER TABLE audit_log ADD COLUMN via TEXT;
