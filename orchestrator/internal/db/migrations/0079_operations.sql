-- Kap. 156: dauerhafte Vorgänge (Start, Stop, …) je Workflow. Höchstens ein laufender je Workflow.
CREATE TABLE operations (
    id          BIGSERIAL PRIMARY KEY,
    kind        TEXT NOT NULL,
    workflow_id TEXT NOT NULL,
    trigger     TEXT NOT NULL DEFAULT '',
    state       TEXT NOT NULL DEFAULT 'running', -- running | done | failed | interrupted
    steps       JSONB NOT NULL DEFAULT '[]',
    error       TEXT NOT NULL DEFAULT '',
    owner       TEXT NOT NULL DEFAULT '',        -- Orchestrator und Prozesslauf (Amtszeit)
    started_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX operations_one_running ON operations (workflow_id) WHERE state = 'running';
CREATE INDEX operations_workflow ON operations (workflow_id, id DESC);
