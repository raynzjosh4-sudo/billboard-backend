-- Billboard PostgreSQL Schema (Supabase & Standalone PostgreSQL compatible)
-- Zero Supabase-proprietary lock-in: stores ONLY text data, metadata, and R2 URL paths.
-- Run this once in Supabase SQL Editor (or psql when migrating at 10k+ users).

CREATE EXTENSION IF NOT EXISTS "pgcrypto";

-- 1. Users (supports Google, Email OTP, and Phone OTP; per-field profile updates)
CREATE TABLE IF NOT EXISTS users (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    google_sub      TEXT UNIQUE,
    email           TEXT UNIQUE,
    phone           TEXT UNIQUE,
    username        TEXT UNIQUE NOT NULL,
    display_name    TEXT NOT NULL DEFAULT '',
    bio             TEXT NOT NULL DEFAULT '',
    country_code    TEXT NOT NULL DEFAULT '',
    location_label  TEXT NOT NULL DEFAULT '',
    avatar_url      TEXT NOT NULL DEFAULT '',
    is_public       BOOLEAN NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 2. Device Sessions (supports multiple accounts per phone + refresh token rotation)
CREATE TABLE IF NOT EXISTS sessions (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id             UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_id           TEXT NOT NULL DEFAULT '',
    refresh_token_hash  TEXT UNIQUE NOT NULL,
    expires_at          TIMESTAMPTZ NOT NULL,
    revoked_at          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id);

-- 3. Follow Graph
CREATE TABLE IF NOT EXISTS follows (
    follower_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    followee_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (follower_id, followee_id)
);
CREATE INDEX IF NOT EXISTS idx_follows_followee ON follows(followee_id);

-- 4. 24-Hour Statuses (text + R2 URL paths + exact media dimensions ONLY)
CREATE TABLE IF NOT EXISTS statuses (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind            TEXT NOT NULL, -- photo | video | text | voice | collage | poll
    caption         TEXT NOT NULL DEFAULT '',
    media_url       TEXT NOT NULL DEFAULT '',
    thumb_url       TEXT NOT NULL DEFAULT '',
    media_width     INT NOT NULL DEFAULT 0,
    media_height    INT NOT NULL DEFAULT 0,
    duration_ms     INT NOT NULL DEFAULT 0,
    audience        TEXT NOT NULL DEFAULT 'public', -- public | followers_except | close_friends
    poll_scope      TEXT NOT NULL DEFAULT '',
    location_label  TEXT NOT NULL DEFAULT '',
    meta_json       JSONB NOT NULL DEFAULT '{}'::jsonb, -- stickers, music, mentions, bg color/font
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at      TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_statuses_active ON statuses(expires_at DESC, user_id);

-- 5. Status Activity (views, reactions, comments, shares — paginated in Android split-view sheet)
CREATE TABLE IF NOT EXISTS status_activity (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    status_id   UUID NOT NULL REFERENCES statuses(id) ON DELETE CASCADE,
    actor_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    action_type TEXT NOT NULL, -- view | reaction | comment | reply | share
    detail_text TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_status_activity_lookup
    ON status_activity(status_id, action_type, created_at DESC);

-- 6. Polls (optional R2 image URL per option)
CREATE TABLE IF NOT EXISTS poll_options (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    status_id   UUID NOT NULL REFERENCES statuses(id) ON DELETE CASCADE,
    label       TEXT NOT NULL,
    image_url   TEXT NOT NULL DEFAULT '',
    sort_order  INT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS poll_votes (
    status_id   UUID NOT NULL REFERENCES statuses(id) ON DELETE CASCADE,
    option_id   UUID NOT NULL REFERENCES poll_options(id) ON DELETE CASCADE,
    voter_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (status_id, voter_id)
);

-- 7. Notification Preferences & Device Push Tokens (FCM)
CREATE TABLE IF NOT EXISTS notification_prefs (
    user_id         UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    bells           BOOLEAN NOT NULL DEFAULT TRUE,
    status_replies  BOOLEAN NOT NULL DEFAULT TRUE,
    followers       BOOLEAN NOT NULL DEFAULT TRUE,
    reactions       BOOLEAN NOT NULL DEFAULT TRUE,
    comments        BOOLEAN NOT NULL DEFAULT TRUE,
    mentions        BOOLEAN NOT NULL DEFAULT FALSE,
    interactive     BOOLEAN NOT NULL DEFAULT TRUE,
    reminders       BOOLEAN NOT NULL DEFAULT TRUE,
    in_app_banner   BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS device_push_tokens (
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_id   TEXT NOT NULL,
    fcm_token   TEXT NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, device_id)
);

-- Note: Ephemeral Bells & Pings live in Erlang/OTP ETS with 24h / linked-status TTL timers.
-- They are intentionally NOT stored forever in PostgreSQL.
