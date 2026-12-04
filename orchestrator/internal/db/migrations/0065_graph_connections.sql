-- Gemerkte IS-05-Verbindungen (je Empfänger-Port eine): nach einem Neustart des Rechners bzw. eines Hosts stellt der
-- Orchestrator daraus wieder her, was fehlt — auch von Hand gezogene Verbindungen. Gemerkt wird Instanz + Portname,
-- nicht die IS-04-ID: einzeln gestartete Nodes würfeln ihre IDs bei jedem Prozessstart neu. Ein Stoppen und Starten
-- ergibt neue Instanz-IDs, alte Einträge passen dann nicht mehr.
CREATE TABLE IF NOT EXISTS graph_connections (
    receiver_instance TEXT NOT NULL,
    receiver_port     TEXT NOT NULL,
    sender_instance   TEXT NOT NULL,
    sender_port       TEXT NOT NULL,
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (receiver_instance, receiver_port)
);
