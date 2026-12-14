ALTER TABLE dialog_messages ADD COLUMN origin text NOT NULL DEFAULT 'dialog';
ALTER TABLE dialog_messages ADD COLUMN run_id text;
ALTER TABLE dialog_messages ADD COLUMN form_id text;
ALTER TABLE dialog_messages ADD COLUMN attachments text;
ALTER TABLE dialog_messages ADD COLUMN telegram_message_id integer;
ALTER TABLE dialog_messages ADD COLUMN original_content text;
ALTER TABLE dialog_messages ADD COLUMN edited_at datetime;
ALTER TABLE dialog_messages ADD COLUMN deleted_at datetime;

CREATE TABLE agent_runs (
    id text PRIMARY KEY,
    chat_id integer NOT NULL,
    thread text NOT NULL,
    kind text NOT NULL,
    title text NOT NULL,
    status text NOT NULL DEFAULT 'running',
    result text NOT NULL DEFAULT '',
    model text NOT NULL DEFAULT '',
    prompt_tokens integer NOT NULL DEFAULT 0,
    completion_tokens integer NOT NULL DEFAULT 0,
    cached_tokens integer NOT NULL DEFAULT 0,
    cost_usd real NOT NULL DEFAULT 0,
    model_calls integer NOT NULL DEFAULT 0,
    tool_calls integer NOT NULL DEFAULT 0,
    started_at datetime NOT NULL,
    finished_at datetime,
    created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX agent_runs_thread_idx ON agent_runs (chat_id, thread, started_at DESC);

CREATE TABLE agent_steps (
    id text PRIMARY KEY,
    run_id text NOT NULL REFERENCES agent_runs (id) ON DELETE CASCADE,
    seq integer NOT NULL,
    kind text NOT NULL,
    name text NOT NULL DEFAULT '',
    input text NOT NULL DEFAULT '',
    output text NOT NULL DEFAULT '',
    thinking text NOT NULL DEFAULT '',
    error text NOT NULL DEFAULT '',
    prompt_tokens integer NOT NULL DEFAULT 0,
    completion_tokens integer NOT NULL DEFAULT 0,
    cached_tokens integer NOT NULL DEFAULT 0,
    cost_usd real NOT NULL DEFAULT 0,
    started_at datetime NOT NULL,
    duration_ms integer NOT NULL DEFAULT 0,
    CONSTRAINT agent_steps_order UNIQUE (run_id, seq)
);

CREATE TABLE forms (
    id text PRIMARY KEY,
    chat_id integer NOT NULL,
    kind text NOT NULL,
    title text NOT NULL,
    state text NOT NULL,
    status text NOT NULL DEFAULT 'open',
    subject text NOT NULL DEFAULT '',
    dialog_message_id text,
    created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX forms_subject_idx ON forms (chat_id, kind, subject) WHERE subject <> '';

CREATE TABLE attachments (
    id text PRIMARY KEY,
    chat_id integer NOT NULL,
    mime text NOT NULL,
    body blob NOT NULL,
    thumb blob,
    created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE day_starts (
    chat_id integer NOT NULL,
    date text NOT NULL,
    starts_at datetime NOT NULL,
    source text NOT NULL,
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (chat_id, date)
);
