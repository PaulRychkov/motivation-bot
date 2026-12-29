ALTER TABLE event_runs ADD COLUMN start_by_plan boolean NOT NULL DEFAULT 0;
ALTER TABLE event_runs ADD COLUMN end_by_plan boolean NOT NULL DEFAULT 0;
