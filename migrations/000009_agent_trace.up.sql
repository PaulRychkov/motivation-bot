ALTER TABLE dialog_messages
    ADD COLUMN origin text NOT NULL DEFAULT 'dialog',
    ADD COLUMN run_id uuid,
    ADD COLUMN form_id uuid,
    ADD COLUMN attachments jsonb,
    ADD COLUMN telegram_message_id bigint,
    ADD COLUMN original_content text,
    ADD COLUMN edited_at timestamptz,
    ADD COLUMN deleted_at timestamptz,
    ADD CONSTRAINT dialog_messages_origin CHECK (origin IN ('dialog', 'background', 'button', 'form'));

UPDATE dialog_messages SET origin = 'background' WHERE intervention_id IS NOT NULL AND role = 'assistant';

UPDATE dialog_messages d SET telegram_message_id = i.telegram_message_id
    FROM interventions i WHERE i.id = d.intervention_id AND d.role = 'assistant' AND d.content = i.body;

CREATE TABLE agent_runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    chat_id bigint NOT NULL,
    thread text NOT NULL CHECK (thread IN ('dialog', 'plan', 'watch', 'body', 'data')),
    kind text NOT NULL,
    title text NOT NULL,
    status text NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'done', 'skipped', 'failed')),
    result text NOT NULL DEFAULT '',
    model text NOT NULL DEFAULT '',
    prompt_tokens integer NOT NULL DEFAULT 0,
    completion_tokens integer NOT NULL DEFAULT 0,
    cached_tokens integer NOT NULL DEFAULT 0,
    cost_usd double precision NOT NULL DEFAULT 0,
    model_calls integer NOT NULL DEFAULT 0,
    tool_calls integer NOT NULL DEFAULT 0,
    started_at timestamptz NOT NULL,
    finished_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX agent_runs_thread_idx ON agent_runs (chat_id, thread, started_at DESC);

CREATE TABLE agent_steps (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    run_id uuid NOT NULL REFERENCES agent_runs (id) ON DELETE CASCADE,
    seq integer NOT NULL,
    kind text NOT NULL CHECK (kind IN ('model', 'tool', 'skill', 'check', 'message', 'form', 'log')),
    name text NOT NULL DEFAULT '',
    input text NOT NULL DEFAULT '',
    output text NOT NULL DEFAULT '',
    thinking text NOT NULL DEFAULT '',
    error text NOT NULL DEFAULT '',
    prompt_tokens integer NOT NULL DEFAULT 0,
    completion_tokens integer NOT NULL DEFAULT 0,
    cached_tokens integer NOT NULL DEFAULT 0,
    cost_usd double precision NOT NULL DEFAULT 0,
    started_at timestamptz NOT NULL,
    duration_ms integer NOT NULL DEFAULT 0,
    CONSTRAINT agent_steps_order UNIQUE (run_id, seq)
);

CREATE TABLE forms (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    chat_id bigint NOT NULL,
    kind text NOT NULL,
    title text NOT NULL,
    state jsonb NOT NULL,
    status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'done', 'cancelled')),
    subject text NOT NULL DEFAULT '',
    dialog_message_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX forms_open_idx ON forms (chat_id, kind, created_at DESC) WHERE status = 'open';
CREATE UNIQUE INDEX forms_subject_idx ON forms (chat_id, kind, subject) WHERE subject <> '';

CREATE TABLE attachments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    chat_id bigint NOT NULL,
    mime text NOT NULL,
    body bytea NOT NULL,
    thumb bytea,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE day_starts (
    chat_id bigint NOT NULL,
    date text NOT NULL,
    starts_at timestamptz NOT NULL,
    source text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (chat_id, date)
);
