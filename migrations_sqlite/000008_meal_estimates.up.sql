CREATE TABLE meal_estimates (
    chat_id integer NOT NULL,
    record text NOT NULL,
    date text NOT NULL,
    title text NOT NULL DEFAULT '',
    state text NOT NULL,
    first_kcal real NOT NULL,
    current_kcal real NOT NULL,
    lower_kcal real NOT NULL DEFAULT 0,
    upper_kcal real NOT NULL DEFAULT 0,
    closed boolean NOT NULL DEFAULT 0,
    revised boolean NOT NULL DEFAULT 0,
    recorded_at datetime NOT NULL,
    created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (chat_id, record)
);

CREATE INDEX meal_estimates_recent_idx ON meal_estimates (chat_id, updated_at DESC);
CREATE INDEX meal_estimates_revised_idx ON meal_estimates (chat_id, updated_at DESC) WHERE revised;

CREATE TABLE food_factors (
    chat_id integer NOT NULL,
    scope text NOT NULL CHECK (scope IN ('all', 'group', 'dish')),
    key text NOT NULL,
    log_factor real NOT NULL,
    weight real NOT NULL,
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (chat_id, scope, key)
);
