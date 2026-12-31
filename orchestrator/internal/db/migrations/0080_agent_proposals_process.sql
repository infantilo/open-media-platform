-- KI-Vorschläge auch für Prozesse; Begründung und Ablösung eines eigenen früheren Vorschlags (Kap. 119).
ALTER TABLE agent_proposals DROP CONSTRAINT IF EXISTS agent_proposals_kind_check;
ALTER TABLE agent_proposals ADD CONSTRAINT agent_proposals_kind_check CHECK (kind IN ('workflow', 'playlist', 'process'));
ALTER TABLE agent_proposals DROP CONSTRAINT IF EXISTS agent_proposals_status_check;
ALTER TABLE agent_proposals ADD CONSTRAINT agent_proposals_status_check CHECK (status IN ('offen', 'uebernommen', 'verworfen', 'ersetzt'));
ALTER TABLE agent_proposals ADD COLUMN IF NOT EXISTS rationale TEXT NOT NULL DEFAULT '';
