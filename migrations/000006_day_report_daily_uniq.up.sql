DROP INDEX IF EXISTS interventions_scheduled_daily_uniq;

CREATE UNIQUE INDEX interventions_scheduled_daily_uniq ON interventions (chat_profile_id, kind, local_date)
    WHERE kind IN ('morning_plan', 'evening_review', 'day_report');
