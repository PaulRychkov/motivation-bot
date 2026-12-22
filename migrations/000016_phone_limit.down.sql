ALTER TABLE chat_profiles
    DROP CONSTRAINT IF EXISTS chat_profiles_phone_limit_range,
    DROP COLUMN IF EXISTS phone_limit_min;
