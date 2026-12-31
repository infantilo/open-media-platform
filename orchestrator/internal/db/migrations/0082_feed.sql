-- Zulieferung von Sendelisten durch externe Systeme: Abschnitte je Kanal und der Zustellstand.
CREATE TABLE IF NOT EXISTS feed_parts (
    channel_id TEXT NOT NULL,
    part       TEXT NOT NULL,
    revision   BIGINT NOT NULL,
    start_at   TIMESTAMPTZ NOT NULL,
    hash       TEXT NOT NULL,
    document   JSONB NOT NULL,
    updated_by TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (channel_id, part)
);
CREATE TABLE IF NOT EXISTS feed_delivery (
    channel_id    TEXT PRIMARY KEY,
    seq           BIGINT NOT NULL,
    delivered_seq BIGINT NOT NULL DEFAULT 0
);
