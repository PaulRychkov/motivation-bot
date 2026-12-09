CREATE TABLE device_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    chat_id bigint NOT NULL,
    device_id text NOT NULL,
    source text NOT NULL,
    kind text NOT NULL,
    package text NOT NULL DEFAULT '',
    label text NOT NULL DEFAULT '',
    category text NOT NULL DEFAULT '',
    state text NOT NULL DEFAULT '',
    title text NOT NULL DEFAULT '',
    artist text NOT NULL DEFAULT '',
    detail jsonb NOT NULL DEFAULT '{}',
    occurred_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT device_events_dedupe_uniq UNIQUE (device_id, occurred_at, kind, package, title)
);

CREATE INDEX device_events_chat_time_idx ON device_events (chat_id, occurred_at);
