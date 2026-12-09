CREATE TABLE device_events (
    id text PRIMARY KEY,
    chat_id integer NOT NULL,
    device_id text NOT NULL,
    source text NOT NULL,
    kind text NOT NULL,
    package text NOT NULL DEFAULT '',
    label text NOT NULL DEFAULT '',
    category text NOT NULL DEFAULT '',
    state text NOT NULL DEFAULT '',
    title text NOT NULL DEFAULT '',
    artist text NOT NULL DEFAULT '',
    detail text NOT NULL DEFAULT '{}',
    occurred_at datetime NOT NULL,
    created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT device_events_dedupe_uniq UNIQUE (device_id, occurred_at, kind, package, title)
);

CREATE INDEX device_events_chat_time_idx ON device_events (chat_id, occurred_at);
