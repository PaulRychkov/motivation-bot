DROP TABLE IF EXISTS day_starts;
DROP TABLE IF EXISTS attachments;
DROP TABLE IF EXISTS forms;
DROP TABLE IF EXISTS agent_steps;
DROP TABLE IF EXISTS agent_runs;
ALTER TABLE dialog_messages
    DROP CONSTRAINT IF EXISTS dialog_messages_origin,
    DROP COLUMN IF EXISTS deleted_at,
    DROP COLUMN IF EXISTS edited_at,
    DROP COLUMN IF EXISTS original_content,
    DROP COLUMN IF EXISTS telegram_message_id,
    DROP COLUMN IF EXISTS attachments,
    DROP COLUMN IF EXISTS form_id,
    DROP COLUMN IF EXISTS run_id,
    DROP COLUMN IF EXISTS origin;
