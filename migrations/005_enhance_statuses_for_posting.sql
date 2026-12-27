-- Billboard 005: Enhance statuses for offline-first posting, HLS video, and multi-media carousels.
-- Backwards-compatible with 001_initial_schema.sql (safe to run multiple times).

ALTER TABLE statuses
    ADD COLUMN IF NOT EXISTS idempotency_key  TEXT,
    ADD COLUMN IF NOT EXISTS hls_url          TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS processing_state TEXT NOT NULL DEFAULT 'ready',
    ADD COLUMN IF NOT EXISTS dominant_color   TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS media_items_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS status_state     TEXT NOT NULL DEFAULT 'active',
    ADD COLUMN IF NOT EXISTS views_count      INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS reactions_count  INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS comments_count   INT NOT NULL DEFAULT 0;

-- Prevent duplicate posts when an offline Android device retries the same request.
CREATE UNIQUE INDEX IF NOT EXISTS idx_statuses_user_idempotency
    ON statuses(user_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL AND idempotency_key <> '';

-- Fast per-account active status lookups (My status + Creator Profile deck).
CREATE INDEX IF NOT EXISTS idx_statuses_user_active
    ON statuses(user_id, created_at DESC)
    WHERE status_state = 'active';
