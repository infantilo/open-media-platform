-- Quellen des Funktionsverzeichnisses (Kap. 111). document ist der zuletzt geladene Stand (index.json oder eine einzelne Funktion),
-- damit die Ansicht ohne Netz und auf jedem Cluster-Mitglied funktioniert. fixed: aus OMP_FUNCTION_DIRECTORIES, nicht über die
-- Oberfläche änderbar.
CREATE TABLE IF NOT EXISTS function_directory_sources (
    id          TEXT PRIMARY KEY,
    kind        TEXT NOT NULL,                  -- url | dir | file
    name        TEXT NOT NULL,
    location    TEXT NOT NULL DEFAULT '',       -- Adresse oder Ordner
    internal    BOOLEAN NOT NULL DEFAULT false, -- eigenes Netz: private Adressen erlaubt
    fixed       BOOLEAN NOT NULL DEFAULT false,
    document    TEXT NOT NULL DEFAULT '',
    fetched_at  TIMESTAMPTZ,
    last_error  TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
