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

// schemaV2: Kopplung. Geheimnisse stehen nicht in der Datenbank: von Einladungen nur der Hash, vom eigenen Zertifikat nur der
// Fingerabdruck.
const schemaV2 = `
ALTER TABLE federation_identity ADD COLUMN IF NOT EXISTS own_fp TEXT NOT NULL DEFAULT '';
ALTER TABLE federation_identity ADD COLUMN IF NOT EXISTS next_fp TEXT NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS federation_invites (
	token_hash TEXT PRIMARY KEY,
	expires_at TIMESTAMPTZ NOT NULL,
	used_at    TIMESTAMPTZ,
	created_by TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS federation_partners (
	id               TEXT PRIMARY KEY,
	site_id          TEXT NOT NULL,
	name             TEXT NOT NULL DEFAULT '',
	fingerprint      TEXT NOT NULL,
	next_fingerprint TEXT NOT NULL DEFAULT '',
	urls             JSONB NOT NULL DEFAULT '[]',
	level            TEXT NOT NULL DEFAULT 'read',
	local_confirmed  BOOLEAN NOT NULL DEFAULT FALSE,
	remote_confirmed BOOLEAN NOT NULL DEFAULT FALSE,
	revoked_at       TIMESTAMPTZ,
	last_contact     TIMESTAMPTZ,
	last_error       TEXT NOT NULL DEFAULT '',
	created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS federation_partners_site ON federation_partners (site_id) WHERE revoked_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS federation_partners_fp ON federation_partners (fingerprint) WHERE revoked_at IS NULL;
`

// schemaV3: eigene Angebote und der Abgleichstand je Partner.
const schemaV3 = `
CREATE TABLE IF NOT EXISTS federation_offers (
	id               TEXT PRIMARY KEY,
	name             TEXT NOT NULL,
	workflow_id      TEXT NOT NULL,
	output           TEXT NOT NULL,
	partners         JSONB NOT NULL DEFAULT '[]',
	valid_from       TIMESTAMPTZ,
	valid_to         TIMESTAMPTZ,
	max_bookings     INTEGER NOT NULL DEFAULT 1,
	max_bitrate_kbps INTEGER NOT NULL DEFAULT 0,
	created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS federation_peers (
	partner_id TEXT PRIMARY KEY REFERENCES federation_partners(id) ON DELETE CASCADE,
	epoch      TEXT NOT NULL DEFAULT '',
	old_epochs JSONB NOT NULL DEFAULT '[]',
	revision   BIGINT NOT NULL DEFAULT 0,
	doc        JSONB,
	pending    JSONB,
	verdict    TEXT NOT NULL DEFAULT '',
	synced_at  TIMESTAMPTZ,
	own_rev    BIGINT NOT NULL DEFAULT 0,
	own_hash   TEXT NOT NULL DEFAULT ''
);
`

// schemaV4: eigene Buchungswünsche und eigene Entscheidungen; „ohne Rückfrage“ je Angebot.
const schemaV4 = `
ALTER TABLE federation_offers ADD COLUMN IF NOT EXISTS auto_approve BOOLEAN NOT NULL DEFAULT FALSE;
CREATE TABLE IF NOT EXISTS federation_bookings (
	id         TEXT PRIMARY KEY,
	partner_id TEXT NOT NULL REFERENCES federation_partners(id) ON DELETE CASCADE,
	offer_ids  JSONB NOT NULL,
	starts     TIMESTAMPTZ NOT NULL,
	ends       TIMESTAMPTZ NOT NULL,
	purpose    TEXT NOT NULL DEFAULT '',
	transport  TEXT NOT NULL DEFAULT 'srt',
	cancelled  BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE TABLE IF NOT EXISTS federation_decisions (
	partner_id TEXT NOT NULL REFERENCES federation_partners(id) ON DELETE CASCADE,
	booking_id TEXT NOT NULL,
	accepted   BOOLEAN NOT NULL,
	reason     TEXT NOT NULL DEFAULT '',
	conditions TEXT NOT NULL DEFAULT '',
	offer_ids  JSONB NOT NULL,
	starts     TIMESTAMPTZ NOT NULL,
	ends       TIMESTAMPTZ NOT NULL,
	decided_by TEXT NOT NULL DEFAULT '',
	decided_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (partner_id, booking_id)
);
`

// schemaV5: Streckenenden. Keine Geheimnisse — die Passphrase steht nur in einer Datei beim Node.
const schemaV5 = `
CREATE TABLE IF NOT EXISTS federation_links (
	partner_id       TEXT NOT NULL REFERENCES federation_partners(id) ON DELETE CASCADE,
	booking_id       TEXT NOT NULL,
	role             TEXT NOT NULL,
	workflow_id      TEXT NOT NULL DEFAULT '',
	uri              TEXT NOT NULL DEFAULT '',
	state            TEXT NOT NULL DEFAULT 'idle',
	error            TEXT NOT NULL DEFAULT '',
	ends             TIMESTAMPTZ NOT NULL,
	max_bitrate_kbps INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (partner_id, booking_id)
);
`
