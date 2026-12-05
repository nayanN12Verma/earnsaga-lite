CREATE EXTENSION IF NOT EXISTS "pgcrypto";
CREATE EXTENSION IF NOT EXISTS "pg_trgm";

CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    google_sub TEXT NOT NULL UNIQUE,
    email TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    avatar_url TEXT NOT NULL DEFAULT '',
    is_admin BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_login_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE wallets (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    balance NUMERIC(18, 4) NOT NULL DEFAULT 0 CHECK (balance >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE offers (
    id BIGSERIAL PRIMARY KEY,
    pubscale_offer_id TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    icon_url TEXT NOT NULL DEFAULT '',
    offer_type TEXT NOT NULL DEFAULT '',
    package_id TEXT NOT NULL DEFAULT '',
    landing_url TEXT NOT NULL DEFAULT '',
    os TEXT NOT NULL DEFAULT '',
    categories TEXT[] NOT NULL DEFAULT '{}',
    geo_include TEXT[] NOT NULL DEFAULT '{}',
    geo_exclude TEXT[] NOT NULL DEFAULT '{}',
    payout_usd NUMERIC(18, 6) NOT NULL DEFAULT 0,
    payout_coins NUMERIC(18, 4) NOT NULL DEFAULT 0,
    coin_currency TEXT NOT NULL DEFAULT 'Coin',
    tracking_url TEXT NOT NULL DEFAULT '',
    tracking_url_base TEXT NOT NULL DEFAULT '',
    conversion_cap_limit INTEGER,
    conversion_cap_duration TEXT,
    pubscale_updated_at TIMESTAMPTZ,
    raw JSONB NOT NULL DEFAULT '{}',
    is_active BOOLEAN NOT NULL DEFAULT FALSE,
    last_synced_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX offers_active_platform_idx ON offers (is_active, os);
CREATE INDEX offers_name_trgm_idx ON offers USING GIN (name gin_trgm_ops);

CREATE TABLE offer_goals (
    id BIGSERIAL PRIMARY KEY,
    offer_id BIGINT NOT NULL REFERENCES offers(id) ON DELETE CASCADE,
    pubscale_goal_id TEXT NOT NULL UNIQUE,
    goal_value TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL,
    instructions TEXT NOT NULL DEFAULT '',
    reward_usd NUMERIC(18, 6) NOT NULL DEFAULT 0,
    reward_coins NUMERIC(18, 4) NOT NULL DEFAULT 0,
    display_order INTEGER NOT NULL DEFAULT 0,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX offer_goals_offer_order_idx ON offer_goals (offer_id, display_order);

CREATE TABLE user_offers (
    id BIGSERIAL PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    offer_id BIGINT NOT NULL REFERENCES offers(id) ON DELETE RESTRICT,
    status TEXT NOT NULL DEFAULT 'in_progress'
        CHECK (status IN ('in_progress', 'completed')),
    tracking_url TEXT NOT NULL,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ,
    UNIQUE (user_id, offer_id)
);

CREATE TABLE transactions (
    id BIGSERIAL PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    amount NUMERIC(18, 4) NOT NULL CHECK (amount > 0),
    transaction_type TEXT NOT NULL DEFAULT 'credit'
        CHECK (transaction_type IN ('credit', 'debit')),
    source TEXT NOT NULL DEFAULT 'pubscale',
    offer_id BIGINT REFERENCES offers(id) ON DELETE SET NULL,
    goal_id BIGINT REFERENCES offer_goals(id) ON DELETE SET NULL,
    callback_token TEXT UNIQUE,
    payout_usd NUMERIC(18, 6),
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX transactions_user_created_idx
    ON transactions (user_id, created_at DESC);
CREATE INDEX transactions_offer_created_idx
    ON transactions (offer_id, created_at DESC);

CREATE TABLE user_goal_progress (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    goal_id BIGINT NOT NULL REFERENCES offer_goals(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'completed'
        CHECK (status IN ('completed')),
    transaction_id BIGINT REFERENCES transactions(id) ON DELETE SET NULL,
    completed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, goal_id)
);

CREATE TABLE s2s_callback_logs (
    id BIGSERIAL PRIMARY KEY,
    token TEXT,
    user_id TEXT,
    query_params JSONB NOT NULL DEFAULT '{}',
    source_ip INET,
    result TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX s2s_callback_logs_token_idx ON s2s_callback_logs (token);

CREATE TABLE events (
    id BIGSERIAL PRIMARY KEY,
    event_type TEXT NOT NULL
        CHECK (event_type IN ('impression', 'click', 'page_view')),
    offer_id BIGINT REFERENCES offers(id) ON DELETE SET NULL,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    occurred_at TIMESTAMPTZ NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX events_analytics_idx
    ON events (occurred_at, offer_id, event_type);
CREATE INDEX events_user_occurred_idx
    ON events (user_id, occurred_at DESC);
