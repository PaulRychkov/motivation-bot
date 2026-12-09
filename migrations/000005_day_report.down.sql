DELETE FROM interventions WHERE kind = 'day_report';

ALTER TABLE chat_profiles
    DROP CONSTRAINT IF EXISTS chat_profiles_day_report_range,
    DROP COLUMN IF EXISTS day_report_min;
