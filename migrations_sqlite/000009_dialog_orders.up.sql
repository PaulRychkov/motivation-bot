CREATE TABLE dialog_orders (
    id text PRIMARY KEY,
    chat_profile_id text NOT NULL REFERENCES chat_profiles (id),
    status text NOT NULL CHECK (status IN ('open', 'answered', 'dropped')),
    task text NOT NULL DEFAULT '',
    said text NOT NULL DEFAULT '[]',
    needs text NOT NULL DEFAULT '[]',
    format text NOT NULL DEFAULT '{}',
    complaint integer NOT NULL DEFAULT 0,
    effects text NOT NULL DEFAULT '[]',
    rejected text NOT NULL DEFAULT '[]',
    attachments text NOT NULL DEFAULT '[]',
    channel text NOT NULL DEFAULT '',
    reply_to integer,
    message_id integer NOT NULL DEFAULT 0,
    attempts integer NOT NULL DEFAULT 0,
    last_reason text NOT NULL DEFAULT '',
    next_at datetime,
    created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    closed_at datetime
);

CREATE INDEX dialog_orders_recent_idx ON dialog_orders (chat_profile_id, created_at DESC);
CREATE INDEX dialog_orders_due_idx ON dialog_orders (next_at) WHERE status = 'open';
