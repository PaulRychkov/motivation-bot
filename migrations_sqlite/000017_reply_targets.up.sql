ALTER TABLE dialog_messages ADD COLUMN reply_to_id text;
ALTER TABLE bot_questions ADD COLUMN dialog_message_id text;
