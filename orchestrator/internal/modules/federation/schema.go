package federation

// Die Kennung steht in der Datenbank: sie übersteht Neustart und Leaderwechsel. `db_system` ist die Kennung des Datenbankclusters
// (Replikate teilen sie, neu Aufgesetztes nicht) und löst eine neue Epoche aus.
const schemaV1 = `
CREATE TABLE IF NOT EXISTS federation_identity (
	one       BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (one),
	id        TEXT NOT NULL,
	name      TEXT NOT NULL DEFAULT '',
	epoch     TEXT NOT NULL,
	clock     TEXT NOT NULL DEFAULT 'unknown',
	db_system TEXT NOT NULL DEFAULT ''
);
`
