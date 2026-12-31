-- Lückenloser Abruf des Sendeprotokolls: jede Änderung eines Eintrags bekommt eine neue, je Kanal aufsteigende Nummer.
CREATE SEQUENCE IF NOT EXISTS playout_asrun_change_seq;
ALTER TABLE playout_asrun ADD COLUMN IF NOT EXISTS change_seq BIGINT NOT NULL DEFAULT nextval('playout_asrun_change_seq');
CREATE INDEX IF NOT EXISTS playout_asrun_changes ON playout_asrun (channel_id, change_seq);
