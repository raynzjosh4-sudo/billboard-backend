package statuscomments

import "context"

// EnsureCommentsSchema applies idempotent DDL on startup so Render deployments never hit 500
// errors even if optional migration scripts were not manually executed first.
func (s *PostgresCommentStore) EnsureCommentsSchema(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS status_comments (
			id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			status_id         UUID NOT NULL REFERENCES statuses(id) ON DELETE CASCADE,
			author_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			parent_comment_id UUID REFERENCES status_comments(id) ON DELETE CASCADE,
			body              TEXT NOT NULL,
			likes_count       INT NOT NULL DEFAULT 0,
			created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE TABLE IF NOT EXISTS status_comment_likes (
			comment_id UUID NOT NULL REFERENCES status_comments(id) ON DELETE CASCADE,
			user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (comment_id, user_id)
		)`,
		`CREATE TABLE IF NOT EXISTS status_comment_reports (
			comment_id  UUID NOT NULL REFERENCES status_comments(id) ON DELETE CASCADE,
			reporter_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			reason      TEXT NOT NULL DEFAULT '',
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (comment_id, reporter_id)
		)`,
		`CREATE TABLE IF NOT EXISTS user_blocks (
			blocker_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			blocked_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (blocker_id, blocked_id)
		)`,
		`ALTER TABLE status_comments
			ADD COLUMN IF NOT EXISTS root_comment_id  UUID REFERENCES status_comments(id) ON DELETE CASCADE,
			ADD COLUMN IF NOT EXISTS is_pinned        BOOLEAN NOT NULL DEFAULT FALSE,
			ADD COLUMN IF NOT EXISTS liked_by_creator BOOLEAN NOT NULL DEFAULT FALSE,
			ADD COLUMN IF NOT EXISTS edited_at        TIMESTAMPTZ`,
		`CREATE INDEX IF NOT EXISTS idx_status_comments_status_created
			ON status_comments (status_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_status_comments_status_top
			ON status_comments (status_id, likes_count DESC, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_status_comments_thread
			ON status_comments (status_id, is_pinned DESC, root_comment_id, created_at ASC)`,
		`CREATE INDEX IF NOT EXISTS idx_status_activity_dedup
			ON status_activity (status_id, actor_id, action_type)`,
	}
	for _, stmt := range stmts {
		if _, err := s.pool.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}
