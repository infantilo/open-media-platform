-- Höchste gelöschte Änderungsnummer je Kanal: wer mit einer älteren Fortsetzungsmarke abruft, hat Zeilen verpasst (HTTP 410).
CREATE TABLE IF NOT EXISTS playout_asrun_pruned (channel_id TEXT PRIMARY KEY, change_seq BIGINT NOT NULL);

CREATE OR REPLACE FUNCTION playout_asrun_remember_pruned() RETURNS trigger AS $$
BEGIN
    INSERT INTO playout_asrun_pruned (channel_id, change_seq)
    SELECT channel_id, max(change_seq) FROM gone GROUP BY channel_id
    ON CONFLICT (channel_id) DO UPDATE SET change_seq = GREATEST(playout_asrun_pruned.change_seq, EXCLUDED.change_seq);
    RETURN NULL;
END $$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS playout_asrun_pruned_trg ON playout_asrun;
CREATE TRIGGER playout_asrun_pruned_trg AFTER DELETE ON playout_asrun
    REFERENCING OLD TABLE AS gone FOR EACH STATEMENT EXECUTE FUNCTION playout_asrun_remember_pruned();
