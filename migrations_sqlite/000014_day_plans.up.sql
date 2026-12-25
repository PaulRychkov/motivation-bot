CREATE TABLE day_plans (
    chat_id integer NOT NULL,
    date text NOT NULL,
    slots integer NOT NULL CHECK (slots > 0),
    tasks text NOT NULL,
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (chat_id, date)
);
