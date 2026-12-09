DELETE FROM interventions WHERE kind = 'day_report';

ALTER TABLE chat_profiles DROP COLUMN day_report_min;
