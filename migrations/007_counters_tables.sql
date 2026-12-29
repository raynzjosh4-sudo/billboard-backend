-- Billboard Migration 007: Isolated hot counter tables (user_counters + status_counters)
-- + deduplicated status_views table. Standard PostgreSQL only — zero Supabase lock-in.

-- 1. User counters (3 counters: followers, following, active statuses)
-- Eliminates inline COUNT(*) scans on follows and statuses when loading profiles.
CREATE TABLE IF NOT EXISTS user_counters (
    user_id               UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    followers_count       INT NOT NULL DEFAULT 0,
    following_count       INT NOT NULL DEFAULT 0,
    active_statuses_count INT NOT NULL DEFAULT 0,
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 2. Status counters (10 counters + ranking score/stage)
-- Keeps the statuses table lean and immutable after posting (zero MVCC bloat on viral spikes).
CREATE TABLE IF NOT EXISTS status_counters (
    status_id            UUID PRIMARY KEY REFERENCES statuses(id) ON DELETE CASCADE,
    views_count          INT NOT NULL DEFAULT 0,
    unique_viewers_count INT NOT NULL DEFAULT 0,
    reactions_count      INT NOT NULL DEFAULT 0,
    comments_count       INT NOT NULL DEFAULT 0,
    replies_count        INT NOT NULL DEFAULT 0,
    shares_count         INT NOT NULL DEFAULT 0,
    rewatches_count      INT NOT NULL DEFAULT 0,
    profile_visits_count INT NOT NULL DEFAULT 0,
    fast_skips_count     INT NOT NULL DEFAULT 0,
    reports_count        INT NOT NULL DEFAULT 0,
    quality_score        REAL NOT NULL DEFAULT 0,
    distribution_stage   TEXT NOT NULL DEFAULT 'initial_test',
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_status_counters_score
    ON status_counters (quality_score DESC, updated_at DESC);

-- 3. Deduplicated unique viewers per status
CREATE TABLE IF NOT EXISTS status_views (
    status_id  UUID NOT NULL REFERENCES statuses(id) ON DELETE CASCADE,
    viewer_id  UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (status_id, viewer_id)
);

-- 4. Idempotent backfill from existing tables
INSERT INTO user_counters (user_id, followers_count, following_count, active_statuses_count, updated_at)
SELECT
    u.id,
    COALESCE((SELECT COUNT(*) FROM follows f WHERE f.followee_id = u.id), 0)::int,
    COALESCE((SELECT COUNT(*) FROM follows f WHERE f.follower_id = u.id), 0)::int,
    COALESCE((SELECT COUNT(*) FROM statuses st WHERE st.user_id = u.id AND st.status_state = 'active' AND st.expires_at > NOW()), 0)::int,
    NOW()
FROM users u
ON CONFLICT (user_id) DO NOTHING;

INSERT INTO status_counters (
    status_id, views_count, unique_viewers_count, reactions_count, comments_count,
    replies_count, shares_count, rewatches_count, profile_visits_count, fast_skips_count,
    reports_count, quality_score, distribution_stage, updated_at
)
SELECT
    st.id,
    COALESCE(st.views_count, 0),
    COALESCE((SELECT COUNT(DISTINCT sa.actor_id) FROM status_activity sa WHERE sa.status_id = st.id AND sa.action_type = 'view'), 0)::int,
    COALESCE(st.reactions_count, 0),
    COALESCE(st.comments_count, 0),
    0,
    COALESCE(st.shares_count, 0),
    COALESCE(st.rewatches_count, 0),
    COALESCE(st.profile_visits_count, 0),
    COALESCE(st.fast_skips_count, 0),
    COALESCE(st.reports_count, 0),
    COALESCE(st.quality_score, 0),
    COALESCE(st.distribution_stage, 'initial_test'),
    NOW()
FROM statuses st
ON CONFLICT (status_id) DO NOTHING;

INSERT INTO status_views (status_id, viewer_id, created_at)
SELECT sa.status_id, sa.actor_id, MIN(sa.created_at)
FROM status_activity sa
WHERE sa.action_type = 'view'
GROUP BY sa.status_id, sa.actor_id
ON CONFLICT (status_id, viewer_id) DO NOTHING;
