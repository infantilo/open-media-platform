-- Befristete Messpunkte (Messtechnik 5.3): welche Scope-Instanz wann wieder beendet wird.
CREATE TABLE diag_probes (
    instance_id  text PRIMARY KEY,
    sender_id    text NOT NULL,
    source_label text NOT NULL,
    created_by   text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL
);
