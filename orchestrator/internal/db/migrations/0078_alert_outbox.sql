-- Externe Alarme bis zur Zustellung (Kap. 148): übersteht Neustart, Leaderwechsel und ein länger fehlendes Ziel.
CREATE TABLE alert_outbox (
    id              bigserial PRIMARY KEY,
    dedupe_key      text NOT NULL UNIQUE,
    alert           jsonb NOT NULL,
    rank            int NOT NULL,
    webhook_done    boolean NOT NULL DEFAULT false,
    mail_done       boolean NOT NULL DEFAULT false,
    attempts        int NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    created_at      timestamptz NOT NULL DEFAULT now(),
    done_at         timestamptz
);
CREATE INDEX alert_outbox_due ON alert_outbox (rank, id) WHERE done_at IS NULL;

-- Zuletzt gemeldeter Zustand je Host: ein neuer Leader vergleicht damit statt mit seinem leeren Speicher.
CREATE TABLE alert_host_state (
    host_id text PRIMARY KEY,
    online  boolean NOT NULL
);
