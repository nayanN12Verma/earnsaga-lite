CREATE TABLE user_survey_responses (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    incent_experience TEXT
        CHECK (incent_experience IN ('many_times', 'few_times', 'never', 'not_sure')),
    vpn_usage TEXT
        CHECK (vpn_usage IN ('yes', 'no')),
    join_reason TEXT
        CHECK (join_reason IN ('earn_rewards', 'test_system', 'other')),
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'completed', 'skipped')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
