-- Billboard Migration 012: 1,000-Account Rolling Simulation Engine (Supabase PostgreSQL / Cloud Run)
-- Isolates synthetic accounts via users.is_agent, replaces deleted bots via soft retirement,
-- tracks Erlang Bell + Postgres comment interactions, and provides atomic daily LLM budget caps.

-- 1. Isolate real vs automated accounts cleanly on users
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS is_agent BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_users_is_agent
    ON users (is_agent);

-- 2. Runtime controls & daily LLM circuit breaker (tunable without redeploying Go)
CREATE TABLE IF NOT EXISTS agent_config (
    id                    INT PRIMARY KEY CHECK (id = 1),
    simulation_enabled    BOOLEAN NOT NULL DEFAULT TRUE,
    target_population     INT NOT NULL DEFAULT 1000,
    quota_mode            TEXT NOT NULL DEFAULT 'total_real' CHECK (quota_mode IN ('total_real', 'active_14d')),
    max_llm_calls_per_day INT NOT NULL DEFAULT 800,
    llm_calls_today       INT NOT NULL DEFAULT 0,
    llm_budget_date       DATE NOT NULL DEFAULT CURRENT_DATE,
    max_bot_thread_depth  INT NOT NULL DEFAULT 3,
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO agent_config (id) VALUES (1)
ON CONFLICT (id) DO NOTHING;

-- 3. Persona definition, EAT active schedule, and soft-retirement state
CREATE TABLE IF NOT EXISTS agent_personas (
    user_id                  UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    slot_order               INT NOT NULL UNIQUE CHECK (slot_order >= 1),
    activity_tier            TEXT NOT NULL CHECK (activity_tier IN ('creator', 'chatter', 'quiet')),
    topics                   TEXT[] NOT NULL DEFAULT '{}',
    tone_prompt              TEXT NOT NULL,
    active_start_hour        INT NOT NULL DEFAULT 7,   -- Africa/Kampala (UTC+3)
    active_end_hour          INT NOT NULL DEFAULT 22,
    is_retired               BOOLEAN NOT NULL DEFAULT FALSE,
    retired_at               TIMESTAMPTZ,
    last_action_at           TIMESTAMPTZ,
    last_real_interaction_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_agent_personas_active
    ON agent_personas (activity_tier, is_retired, last_action_at);

-- 4. Postgres-backed delayed task queue (FOR UPDATE SKIP LOCKED; avoids Redis/Kafka on Day 1)
CREATE TABLE IF NOT EXISTS agent_jobs (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    job_type          TEXT NOT NULL CHECK (
        job_type IN ('post_status', 'comment_status', 'reply_comment', 'bot_bell', 'reply_bell', 'react_view', 'follow_creator')
    ),
    actor_id          UUID NOT NULL REFERENCES agent_personas(user_id) ON DELETE CASCADE,
    target_user_id    UUID REFERENCES users(id) ON DELETE SET NULL,
    target_status_id  UUID REFERENCES statuses(id) ON DELETE CASCADE,
    target_comment_id UUID REFERENCES status_comments(id) ON DELETE CASCADE,
    target_bell_id    TEXT NOT NULL DEFAULT '',
    seed_note         TEXT NOT NULL DEFAULT '',
    thread_id         UUID,
    depth             INT NOT NULL DEFAULT 0,
    run_after         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    status            TEXT NOT NULL DEFAULT 'pending' CHECK (
        status IN ('pending', 'processing', 'done', 'skipped', 'failed')
    ),
    attempts          INT NOT NULL DEFAULT 0,
    last_error        TEXT NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_agent_jobs_ready
    ON agent_jobs (run_after)
    WHERE status = 'pending';

-- 5. Curated R2 photo assets usable by automated creators (zero external hotlinking)
CREATE TABLE IF NOT EXISTS agent_media_assets (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    topic          TEXT NOT NULL DEFAULT '',
    media_url      TEXT NOT NULL UNIQUE,
    thumb_url      TEXT NOT NULL DEFAULT '',
    dominant_color TEXT NOT NULL DEFAULT '#1877F2',
    media_width    INT NOT NULL DEFAULT 720,
    media_height   INT NOT NULL DEFAULT 1280,
    caption_hint   TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 6. 1-for-1 dynamic scaling: active_agents = max(0, target_population - real_users)
CREATE OR REPLACE FUNCTION sync_agent_pool()
RETURNS TABLE(real_users INT, active_agents INT, retired_agents INT)
LANGUAGE plpgsql
AS $$
DECLARE
    v_target INT;
    v_mode   TEXT;
    v_real   INT;
    v_quota  INT;
BEGIN
    SELECT target_population, quota_mode INTO v_target, v_mode
    FROM agent_config
    WHERE id = 1;

    IF v_mode = 'active_14d' THEN
        SELECT COUNT(*)::int INTO v_real
        FROM users
        WHERE is_agent = FALSE
          AND last_active_at > NOW() - INTERVAL '14 days';
    ELSE
        SELECT COUNT(*)::int INTO v_real
        FROM users
        WHERE is_agent = FALSE;
    END IF;

    v_quota := GREATEST(0, COALESCE(v_target, 1000) - COALESCE(v_real, 0));

    -- Prefer keeping bots that recently interacted with a real human (Erlang Bells or comments)
    -- so live conversations don't cut off abruptly as signups grow.
    WITH ranked AS (
        SELECT
            ap.user_id,
            ROW_NUMBER() OVER (
                ORDER BY
                    CASE
                        WHEN ap.last_real_interaction_at IS NOT NULL
                         AND ap.last_real_interaction_at > NOW() - INTERVAL '48 hours'
                        THEN 0 ELSE 1
                    END ASC,
                    ap.slot_order ASC
            ) AS keep_rank
        FROM agent_personas ap
    )
    UPDATE agent_personas ap
    SET
        is_retired = (r.keep_rank > v_quota),
        retired_at = CASE
            WHEN r.keep_rank > v_quota THEN COALESCE(ap.retired_at, NOW())
            ELSE NULL
        END
    FROM ranked r
    WHERE ap.user_id = r.user_id;

    RETURN QUERY
    SELECT
        v_real,
        (SELECT COUNT(*)::int FROM agent_personas WHERE is_retired = FALSE),
        (SELECT COUNT(*)::int FROM agent_personas WHERE is_retired = TRUE);
END;
$$;

-- 7. Strict real-user-only analytics view (use for traction & payment-partner reporting)
CREATE OR REPLACE VIEW real_user_metrics AS
SELECT
    COUNT(*)::int AS total_real_users,
    COUNT(*) FILTER (WHERE last_active_at > NOW() - INTERVAL '14 days')::int AS active_real_users_14d
FROM users
WHERE is_agent = FALSE;




$headers = @{ "X-Internal-Secret" = "<ABvqBvc3tR5labXXVEaSrkVA9TpPeAP6MrFSRLK8j4Q=>" }
Invoke-RestMethod -Method Post -Uri "https://billboard-backend-yspr.onrender.com/internal/agents/tick" -Headers $headers