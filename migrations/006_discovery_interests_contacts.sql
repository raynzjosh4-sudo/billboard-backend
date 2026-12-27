-- Billboard Migration 006: Contact Sync (hashed), Discovery, Interests, Privacy Lists & Signals
-- Standard PostgreSQL only — zero Supabase lock-in.

CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- 1. Optional discovery columns on users (zero signup friction — updated lazily via API)
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS phone_hash    TEXT,
    ADD COLUMN IF NOT EXISTS email_hash    TEXT,
    ADD COLUMN IF NOT EXISTS interests     JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS language_code TEXT NOT NULL DEFAULT 'en';

CREATE INDEX IF NOT EXISTS idx_users_phone_hash ON users(phone_hash) WHERE phone_hash IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_users_email_hash ON users(email_hash) WHERE email_hash IS NOT NULL;

-- Backfill normalized SHA-256 hashes for existing users with phone/email
UPDATE users
SET phone_hash = encode(digest(regexp_replace(phone, '[^0-9+]', '', 'g'), 'sha256'), 'hex')
WHERE phone IS NOT NULL AND phone <> '' AND phone_hash IS NULL;

UPDATE users
SET email_hash = encode(digest(lower(trim(email)), 'sha256'), 'hex')
WHERE email IS NOT NULL AND email <> '' AND email_hash IS NULL;

-- 2. Discovery & 5-stage distribution columns on statuses
ALTER TABLE statuses
    ADD COLUMN IF NOT EXISTS topic               TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS language_code       TEXT NOT NULL DEFAULT 'en',
    ADD COLUMN IF NOT EXISTS distribution_stage  TEXT NOT NULL DEFAULT 'initial_test', -- initial_test | region_topic | cross_region | cooling
    ADD COLUMN IF NOT EXISTS moderation_state    TEXT NOT NULL DEFAULT 'allowed',      -- allowed | limited | age_gated | under_review | removed
    ADD COLUMN IF NOT EXISTS quality_score       REAL NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS rewatches_count     INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS shares_count        INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS fast_skips_count    INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS reports_count       INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS profile_visits_count INT NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_statuses_discovery
    ON statuses (expires_at DESC, quality_score DESC, created_at DESC)
    WHERE status_state = 'active' AND processing_state = 'ready' AND moderation_state = 'allowed';

-- 3. Privacy-first hashed contacts (zero raw phone numbers or names stored)
CREATE TABLE IF NOT EXISTS user_contact_hashes (
    owner_user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    contact_hash  TEXT NOT NULL,
    kind          TEXT NOT NULL DEFAULT 'phone', -- phone | email
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (owner_user_id, contact_hash)
);
CREATE INDEX IF NOT EXISTS idx_contact_hashes_lookup ON user_contact_hashes(contact_hash);

-- 4. Privacy & safety lists
CREATE TABLE IF NOT EXISTS close_friends (
    owner_user_id  UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    friend_user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (owner_user_id, friend_user_id)
);

CREATE TABLE IF NOT EXISTS audience_exclusions (
    owner_user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    excluded_user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (owner_user_id, excluded_user_id)
);

CREATE TABLE IF NOT EXISTS user_blocks (
    blocker_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    blocked_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (blocker_id, blocked_id)
);

CREATE TABLE IF NOT EXISTS user_mutes (
    muter_id   UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    muted_id   UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (muter_id, muted_id)
);

-- 5. Viewer feedback signals (Not interested / Show fewer / Report)
CREATE TABLE IF NOT EXISTS status_feedback (
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    status_id  UUID NOT NULL REFERENCES statuses(id) ON DELETE CASCADE,
    action     TEXT NOT NULL, -- not_interested | show_fewer | report
    reason     TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, status_id, action)
);

-- 6. Fast viewed lookup index on status_activity
CREATE INDEX IF NOT EXISTS idx_status_activity_actor_type
    ON status_activity (actor_id, action_type, status_id);

-- 7. Lightweight aggregate analytics snapshot preserved after 24h expiry (Concept Doc §13.7)
CREATE TABLE IF NOT EXISTS status_analytics_snapshots (
    status_id            UUID PRIMARY KEY,
    user_id              UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind                 TEXT NOT NULL DEFAULT '',
    topic                TEXT NOT NULL DEFAULT '',
    views_count          INT NOT NULL DEFAULT 0,
    reactions_count      INT NOT NULL DEFAULT 0,
    comments_count       INT NOT NULL DEFAULT 0,
    shares_count         INT NOT NULL DEFAULT 0,
    rewatches_count      INT NOT NULL DEFAULT 0,
    profile_visits_count INT NOT NULL DEFAULT 0,
    distribution_stage   TEXT NOT NULL DEFAULT 'initial_test',
    created_at           TIMESTAMPTZ NOT NULL,
    expired_at           TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_analytics_snapshots_user ON status_analytics_snapshots(user_id, created_at DESC);
