-- Billboard Migration 009: WhatsApp-grade threaded comments, pins, creator likes,
-- 15-minute edits, and comment reports. Standard PostgreSQL only.

CREATE TABLE IF NOT EXISTS status_comments (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    status_id         UUID NOT NULL REFERENCES statuses(id) ON DELETE CASCADE,
    author_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    parent_comment_id UUID REFERENCES status_comments(id) ON DELETE CASCADE,
    body              TEXT NOT NULL,
    likes_count       INT NOT NULL DEFAULT 0,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS status_comment_likes (
    comment_id UUID NOT NULL REFERENCES status_comments(id) ON DELETE CASCADE,
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (comment_id, user_id)
);

ALTER TABLE status_comments
    ADD COLUMN IF NOT EXISTS root_comment_id  UUID REFERENCES status_comments(id) ON DELETE CASCADE,
    ADD COLUMN IF NOT EXISTS is_pinned        BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS liked_by_creator BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS edited_at        TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_status_comments_thread
    ON status_comments (status_id, is_pinned DESC, root_comment_id, created_at ASC);

CREATE TABLE IF NOT EXISTS status_comment_reports (
    comment_id  UUID NOT NULL REFERENCES status_comments(id) ON DELETE CASCADE,
    reporter_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    reason      TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (comment_id, reporter_id)
);
