-- Billboard Migration 008: Threaded status comments, comment likes,
-- and deduplicated status_activity lookup index. Standard PostgreSQL only.

CREATE TABLE IF NOT EXISTS status_comments (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    status_id         UUID NOT NULL REFERENCES statuses(id) ON DELETE CASCADE,
    author_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    parent_comment_id UUID REFERENCES status_comments(id) ON DELETE CASCADE,
    body              TEXT NOT NULL,
    likes_count       INT NOT NULL DEFAULT 0,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_status_comments_status_created
    ON status_comments (status_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_status_comments_status_top
    ON status_comments (status_id, likes_count DESC, created_at DESC);

CREATE TABLE IF NOT EXISTS status_comment_likes (
    comment_id UUID NOT NULL REFERENCES status_comments(id) ON DELETE CASCADE,
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (comment_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_status_activity_dedup
    ON status_activity (status_id, actor_id, action_type);
