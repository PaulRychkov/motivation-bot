CREATE TABLE food_factors (
    chat_id bigint NOT NULL,
    scope text NOT NULL CHECK (scope IN ('all', 'group', 'dish')),
    key text NOT NULL,
    log_factor double precision NOT NULL,
    weight double precision NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (chat_id, scope, key)
);
