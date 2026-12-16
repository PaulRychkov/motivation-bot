CREATE TABLE meal_estimates (
    chat_id bigint NOT NULL,
    record text NOT NULL,
    date text NOT NULL,
    title text NOT NULL DEFAULT '',
    state jsonb NOT NULL,
    first_kcal double precision NOT NULL,
    current_kcal double precision NOT NULL,
    lower_kcal double precision NOT NULL DEFAULT 0,
    upper_kcal double precision NOT NULL DEFAULT 0,
    closed boolean NOT NULL DEFAULT false,
    revised boolean NOT NULL DEFAULT false,
    recorded_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (chat_id, record)
);

CREATE INDEX meal_estimates_recent_idx ON meal_estimates (chat_id, updated_at DESC);
CREATE INDEX meal_estimates_revised_idx ON meal_estimates (chat_id, updated_at DESC) WHERE revised;

CREATE TABLE food_factors (
    chat_id bigint NOT NULL,
    scope text NOT NULL CHECK (scope IN ('all', 'group', 'dish')),
    key text NOT NULL,
    log_factor double precision NOT NULL,
    weight double precision NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (chat_id, scope, key)
);
