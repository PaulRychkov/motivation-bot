CREATE TABLE event_runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    chat_id bigint NOT NULL,
    task_id text NOT NULL,
    local_date text NOT NULL,
    started_at timestamptz NOT NULL,
    ended_at timestamptz,
    source text NOT NULL CHECK (source IN ('button','chat')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT event_runs_end_after_start CHECK (ended_at IS NULL OR ended_at > started_at)
);

CREATE INDEX event_runs_chat_date_idx ON event_runs (chat_id, local_date);

CREATE TABLE bot_questions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    chat_id bigint NOT NULL,
    kind text NOT NULL CHECK (kind IN ('event_start')),
    task_id text NOT NULL,
    local_date text NOT NULL,
    body text NOT NULL,
    telegram_message_id bigint,
    asked_at timestamptz NOT NULL,
    answer text CHECK (answer IS NULL OR answer IN ('yes','no')),
    answered_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT bot_questions_answer_pair CHECK ((answer IS NULL) = (answered_at IS NULL))
);

CREATE INDEX bot_questions_chat_task_idx ON bot_questions (chat_id, task_id, local_date);

CREATE TABLE nudge_claims (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    intervention_id uuid NOT NULL REFERENCES interventions (id),
    reason text NOT NULL,
    claim_from timestamptz NOT NULL,
    claim_to timestamptz NOT NULL,
    corrected_at timestamptz,
    correction text,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT nudge_claims_window CHECK (claim_to >= claim_from),
    CONSTRAINT nudge_claims_correction_pair CHECK ((corrected_at IS NULL) = (correction IS NULL))
);

CREATE INDEX nudge_claims_open_idx ON nudge_claims (claim_to) WHERE corrected_at IS NULL;
