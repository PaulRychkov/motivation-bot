CREATE TABLE dialog_orders (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    chat_profile_id uuid NOT NULL REFERENCES chat_profiles (id),
    status text NOT NULL CHECK (status IN ('open', 'answered', 'dropped')),
    task text NOT NULL DEFAULT '',
    said jsonb NOT NULL DEFAULT '[]',
    needs jsonb NOT NULL DEFAULT '[]',
    format jsonb NOT NULL DEFAULT '{}',
    complaint boolean NOT NULL DEFAULT false,
    effects jsonb NOT NULL DEFAULT '[]',
    rejected jsonb NOT NULL DEFAULT '[]',
    attachments jsonb NOT NULL DEFAULT '[]',
    channel text NOT NULL DEFAULT '',
    reply_to bigint,
    message_id bigint NOT NULL DEFAULT 0,
    attempts integer NOT NULL DEFAULT 0,
    last_reason text NOT NULL DEFAULT '',
    next_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    closed_at timestamptz
);

CREATE INDEX dialog_orders_recent_idx ON dialog_orders (chat_profile_id, created_at DESC);
CREATE INDEX dialog_orders_due_idx ON dialog_orders (next_at) WHERE status = 'open';
