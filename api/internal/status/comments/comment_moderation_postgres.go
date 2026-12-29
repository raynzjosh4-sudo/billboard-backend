package statuscomments

import (
	"context"
	"errors"

	"billboard-backent/api/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *PostgresCommentStore) DeleteComment(ctx context.Context, requesterID, commentID string) (int, error) {
	if _, err := uuid.Parse(commentID); err != nil {
		return 0, db.ErrNotFound
	}
	var statusID string
	err := s.pool.QueryRow(ctx, `
		DELETE FROM status_comments c
		USING statuses st
		WHERE c.id = $1
		  AND st.id = c.status_id
		  AND (c.author_id = $2 OR st.user_id = $2)
		RETURNING c.status_id::text`, commentID, requesterID).Scan(&statusID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, db.ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	total := s.recomputeStatusCommentsCount(ctx, statusID)
	return total, nil
}

func (s *PostgresCommentStore) ReportComment(ctx context.Context, reporterID, commentID, reason string) error {
	if _, err := uuid.Parse(commentID); err != nil {
		return db.ErrNotFound
	}
	var exists int
	if err := s.pool.QueryRow(ctx, `SELECT 1 FROM status_comments WHERE id = $1`, commentID).Scan(&exists); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.ErrNotFound
		}
		return err
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO status_comment_reports (comment_id, reporter_id, reason)
		VALUES ($1, $2, $3)
		ON CONFLICT (comment_id, reporter_id) DO UPDATE SET reason = EXCLUDED.reason`,
		commentID, reporterID, truncateRunes(reason, 200))
	return err
}

func (s *PostgresCommentStore) recomputeStatusCommentsCount(ctx context.Context, statusID string) int {
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM status_comments WHERE status_id = $1`, statusID).Scan(&total); err != nil {
		return 0
	}
	_, _ = s.pool.Exec(ctx, `UPDATE statuses SET comments_count = $2 WHERE id = $1`, statusID, total)
	return total
}
