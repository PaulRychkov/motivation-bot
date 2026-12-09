ALTER TABLE chat_profiles ADD COLUMN day_report_min integer CHECK (day_report_min IS NULL OR (day_report_min >= 0 AND day_report_min <= 1439));

CREATE TEMP TABLE dialog_intervention_links AS
    SELECT id, intervention_id FROM dialog_messages WHERE intervention_id IS NOT NULL;

CREATE TABLE interventions_rebuilt (
    id text PRIMARY KEY,
    chat_profile_id text NOT NULL REFERENCES chat_profiles (id),
    kind text NOT NULL CHECK (kind IN ('morning_plan','evening_review','deadline_reminder','free_ping','question','praise','day_report')),
    triggered_by text NOT NULL CHECK (triggered_by IN ('schedule','agent')),
    task_source text,
    task_external_id text,
    target_date text,
    stage text,
    snooze_until datetime,
    body text NOT NULL,
    tone text NOT NULL CHECK (tone IN ('gentle','neutral','energetic','strict','humorous')),
    telegram_message_id integer,
    sent_at datetime NOT NULL,
    window_ends_at datetime NOT NULL,
    outcome text NOT NULL DEFAULT 'pending' CHECK (outcome IN ('pending','activated','partial','ignored','refused','rescheduled')),
    evidence text NOT NULL DEFAULT '[]',
    outcome_at datetime,
    local_date text NOT NULL,
    created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT interventions_task_pair CHECK ((task_source IS NULL) = (task_external_id IS NULL)),
    CONSTRAINT interventions_window_after_sent CHECK (window_ends_at > sent_at)
);

INSERT INTO interventions_rebuilt (id, chat_profile_id, kind, triggered_by, task_source, task_external_id, target_date, body, tone, telegram_message_id, sent_at, window_ends_at, outcome, evidence, outcome_at, local_date, created_at, updated_at)
    SELECT id, chat_profile_id, kind, triggered_by, task_source, task_external_id, target_date, body, tone, telegram_message_id, sent_at, window_ends_at, outcome, evidence, outcome_at, local_date, created_at, updated_at
    FROM interventions;

DROP TABLE interventions;

ALTER TABLE interventions_rebuilt RENAME TO interventions;

UPDATE dialog_messages
    SET intervention_id = (SELECT l.intervention_id FROM dialog_intervention_links l WHERE l.id = dialog_messages.id)
    WHERE id IN (SELECT id FROM dialog_intervention_links);

DROP TABLE dialog_intervention_links;

CREATE UNIQUE INDEX interventions_scheduled_daily_uniq ON interventions (chat_profile_id, kind, local_date)
    WHERE kind IN ('morning_plan', 'evening_review', 'day_report');
CREATE INDEX interventions_profile_sent_idx ON interventions (chat_profile_id, sent_at DESC);
CREATE INDEX interventions_pending_window_idx ON interventions (window_ends_at) WHERE outcome = 'pending';
CREATE INDEX interventions_task_idx ON interventions (task_source, task_external_id) WHERE task_source IS NOT NULL;
CREATE INDEX interventions_task_stage_idx ON interventions (chat_profile_id, task_external_id, target_date, stage) WHERE task_external_id IS NOT NULL;
CREATE INDEX interventions_snooze_idx ON interventions (task_external_id, snooze_until) WHERE snooze_until IS NOT NULL;
