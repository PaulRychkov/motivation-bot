CREATE TABLE food_factors (
    chat_id integer NOT NULL,
    scope text NOT NULL CHECK (scope IN ('all', 'group', 'dish')),
    key text NOT NULL,
    log_factor real NOT NULL,
    weight real NOT NULL,
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (chat_id, scope, key)
);
