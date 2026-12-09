ALTER TYPE intervention_kind ADD VALUE IF NOT EXISTS 'day_report';

ALTER TABLE chat_profiles
    ADD COLUMN day_report_min integer,
    ADD CONSTRAINT chat_profiles_day_report_range CHECK (day_report_min IS NULL OR (day_report_min >= 0 AND day_report_min <= 1439));
