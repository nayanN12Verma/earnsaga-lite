CREATE TABLE user_preferences (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    gender TEXT NOT NULL DEFAULT 'prefer_not_to_say'
        CHECK (gender IN ('female', 'male', 'prefer_not_to_say')),
    age_group TEXT NOT NULL DEFAULT 'prefer_not_to_say'
        CHECK (age_group IN ('16_20', '21_29', '30_49', '50_plus', 'prefer_not_to_say')),
    device TEXT NOT NULL DEFAULT 'neither'
        CHECK (device IN ('ios', 'android', 'neither')),
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'completed', 'skipped')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
