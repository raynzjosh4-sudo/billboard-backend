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
		`DELETE FROM status_views sv
			USING statuses st
			WHERE sv.status_id = st.id AND sv.viewer_id = st.user_id`,
		`INSERT INTO status_views (status_id, viewer_id, created_at)
			SELECT sa.status_id, sa.actor_id, MIN(sa.created_at)
			FROM status_activity sa
			JOIN statuses st ON st.id = sa.status_id
			WHERE sa.action_type = 'view' AND sa.actor_id <> st.user_id
			GROUP BY sa.status_id, sa.actor_id
			ON CONFLICT (status_id, viewer_id) DO NOTHING`,
		`UPDATE status_counters sc
			SET unique_viewers_count = COALESCE(sub.uq_cnt, 0),
			    views_count = COALESCE(sub.uq_cnt, 0)
			FROM (
				SELECT st.id AS sid, COUNT(DISTINCT sv.viewer_id)::int AS uq_cnt
				FROM statuses st
				LEFT JOIN status_views sv ON sv.status_id = st.id
				GROUP BY st.id
			) sub
			WHERE sc.status_id = sub.sid
			  AND (sc.unique_viewers_count <> sub.uq_cnt OR sc.views_count <> sub.uq_cnt)`,
		`UPDATE statuses st
			SET views_count = COALESCE(sub.uq_cnt, 0)
			FROM (
				SELECT sv.status_id AS sid, COUNT(DISTINCT sv.viewer_id)::int AS uq_cnt
				FROM status_views sv
				GROUP BY sv.status_id
			) sub
			WHERE st.id = sub.sid AND st.views_count <> sub.uq_cnt`,
		`UPDATE statuses st
			SET comments_count = COALESCE(sub.cm_cnt, 0)
			FROM (
				SELECT st2.id AS sid, COUNT(cm.id)::int AS cm_cnt
				FROM statuses st2
				LEFT JOIN status_comments cm ON cm.status_id = st2.id
				GROUP BY st2.id
			) sub
			WHERE st.id = sub.sid AND st.comments_count <> sub.cm_cnt`,
		`UPDATE status_counters sc
			SET comments_count = COALESCE(sub.cm_cnt, 0),
			    replies_count  = COALESCE(sub.rp_cnt, 0)
			FROM (
				SELECT st2.id AS sid,
				       COUNT(cm.id)::int AS cm_cnt,
				       COUNT(cm.id) FILTER (WHERE cm.parent_comment_id IS NOT NULL)::int AS rp_cnt
				FROM statuses st2
				LEFT JOIN status_comments cm ON cm.status_id = st2.id
				GROUP BY st2.id
			) sub
			WHERE sc.status_id = sub.sid
			  AND (sc.comments_count <> sub.cm_cnt OR sc.replies_count <> sub.rp_cnt)`,
	}
	for _, stmt := range stmts {
		if _, err := s.pool.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}
