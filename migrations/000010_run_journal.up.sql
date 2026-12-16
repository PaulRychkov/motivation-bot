ALTER TABLE agent_runs
    ADD COLUMN reasoning_tokens integer NOT NULL DEFAULT 0,
    ADD COLUMN repeats integer NOT NULL DEFAULT 1,
    ADD COLUMN last_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN data jsonb;

UPDATE agent_runs SET last_at = COALESCE(finished_at, started_at);

CREATE INDEX agent_runs_kind_idx ON agent_runs (chat_id, kind, started_at DESC);
CREATE INDEX agent_runs_change_idx ON agent_runs (chat_id, thread, last_at DESC);

ALTER TABLE agent_steps
    ADD COLUMN title text NOT NULL DEFAULT '',
    ADD COLUMN summary text NOT NULL DEFAULT '',
    ADD COLUMN model text NOT NULL DEFAULT '',
    ADD COLUMN reasoning_tokens integer NOT NULL DEFAULT 0,
    ADD COLUMN attempts integer NOT NULL DEFAULT 0,
    ADD COLUMN side_effect boolean NOT NULL DEFAULT false,
    ADD COLUMN request jsonb,
    ADD COLUMN response jsonb,
    ADD COLUMN raw_error text NOT NULL DEFAULT '',
    ADD COLUMN truncated boolean NOT NULL DEFAULT false;
