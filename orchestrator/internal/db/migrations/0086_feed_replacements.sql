-- Kurzfristiger Tausch (z. B. Werbung): die Grundliste bleibt unverändert, der Ersatz liegt daneben.
CREATE TABLE IF NOT EXISTS feed_replacements (
    channel_id     TEXT   NOT NULL,
    target_kind    TEXT   NOT NULL,             -- block | event
    target         TEXT   NOT NULL,             -- blockKey bzw. externalKey
    replacement_id TEXT   NOT NULL,
    revision       BIGINT NOT NULL,
    data           JSONB  NOT NULL,
    seq            BIGINT NOT NULL,             -- Zustellstand, ab dem er enthalten ist
    state          TEXT   NOT NULL DEFAULT 'active',  -- active | expired
    updated_by     TEXT   NOT NULL,
    updated_at     TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (channel_id, target_kind, target)
);
