ALTER TABLE dialog_messages ADD COLUMN reply_to_id uuid;
ALTER TABLE bot_questions ADD COLUMN dialog_message_id uuid;
