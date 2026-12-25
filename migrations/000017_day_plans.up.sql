CREATE TABLE day_plans (
    chat_id bigint NOT NULL,
    date text NOT NULL,
    slots integer NOT NULL CHECK (slots > 0),
    tasks jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (chat_id, date)
);
