-- Medien-Metadaten externer Systeme: Vorgaben je Medienkennung für gelieferte Sendelisten.
CREATE TABLE IF NOT EXISTS external_media (
    media_id   TEXT PRIMARY KEY,
    data       JSONB NOT NULL,
    updated_by TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
