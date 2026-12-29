package statuscomments

import (
	"context"
	"errors"

	"billboard-backent/api/internal/notifications"
	"billboard-backent/api/internal/platform/counters"
	"billboard-backent/api/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresCommentStore struct {
	pool    *pgxpool.Pool
	flusher *counters.CounterFlusher
	notifs  notifications.NotificationStore
}

func NewPostgresCommentStore(pool *pgxpool.Pool) *PostgresCommentStore {
	return &PostgresCommentStore{pool: pool}
}

func (s *PostgresCommentStore) SetCounterFlusher(flusher *counters.CounterFlusher) {
	s.flusher = flusher
}

func (s *PostgresCommentStore) SetNotificationsStore(store notifications.NotificationStore) {
	s.notifs = store
}

const commentSelectCols = `
	SELECT c.id::text, c.status_id::text, c.author_id::text,
	       u.username, COALESCE(u.display_name, ''), COALESCE(u.avatar_url, ''),
	       COALESCE(c.parent_comment_id::text, ''), COALESCE(c.root_comment_id::text, ''),
	       COALESCE(NULLIF(pu.display_name, ''), CASE WHEN pu.username IS NOT NULL THEN '@' || pu.username ELSE '' END, ''),
	       COALESCE(LEFT(pc.body, 120), ''),
	       c.body, c.likes_count,
	       EXISTS(SELECT 1 FROM status_comment_likes l WHERE l.comment_id = c.id AND l.user_id = $1) AS is_liked,
	       (c.author_id = st.user_id) AS is_creator,
	       c.is_pinned, c.liked_by_creator, (c.edited_at IS NOT NULL) AS is_edited,
	       c.created_at
	FROM status_comments c
	JOIN users u ON u.id = c.author_id
	JOIN statuses st ON st.id = c.status_id
	LEFT JOIN status_comments pc ON pc.id = c.parent_comment_id
	LEFT JOIN users pu ON pu.id = pc.author_id
	LEFT JOIN status_comments root ON root.id = COALESCE(c.root_comment_id, c.parent_comment_id, c.id)`

func scanComment(row pgx.Row) (Comment, error) {
	var c Comment
	err := row.Scan(
		&c.ID, &c.StatusID, &c.AuthorID,
		&c.AuthorUsername, &c.AuthorName, &c.AuthorAvatarURL,
		&c.ParentCommentID, &c.RootCommentID, &c.ReplyToName, &c.ReplyToBody,
		&c.Body, &c.LikesCount,
		&c.IsLiked, &c.IsCreator, &c.IsPinned, &c.LikedByCreator, &c.IsEdited,
		&c.CreatedAt,
	)
	return c, err
}

func (s *PostgresCommentStore) ListComments(
	ctx context.Context,
	viewerID, statusID, sortBy string,
	limit, offset int,
) ([]Comment, int, error) {
	if _, err := uuid.Parse(statusID); err != nil {
		return []Comment{}, 0, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	var total int
	if err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*)::int FROM status_comments c
		WHERE c.status_id = $2
		  AND NOT EXISTS (SELECT 1 FROM status_comment_reports r WHERE r.comment_id = c.id AND r.reporter_id = $1)
		  AND NOT EXISTS (
			SELECT 1 FROM user_blocks b
			WHERE (b.blocker_id = $1 AND b.blocked_id = c.author_id)
			   OR (b.blocker_id = c.author_id AND b.blocked_id = $1)
		  )`, viewerID, statusID).Scan(&total); err != nil {
		return nil, 0, err
	}

	orderClause := `ORDER BY COALESCE(root.is_pinned, c.is_pinned) DESC,
		COALESCE(root.created_at, c.created_at) DESC,
		COALESCE(c.root_comment_id, c.parent_comment_id, c.id),
		CASE WHEN c.parent_comment_id IS NULL THEN 0 ELSE 1 END ASC,
		c.created_at ASC`
	if sortBy == "top" {
		orderClause = `ORDER BY COALESCE(root.is_pinned, c.is_pinned) DESC,
			COALESCE(root.likes_count, c.likes_count) DESC,
			COALESCE(root.created_at, c.created_at) DESC,
			COALESCE(c.root_comment_id, c.parent_comment_id, c.id),
			CASE WHEN c.parent_comment_id IS NULL THEN 0 ELSE 1 END ASC,
			c.created_at ASC`
	}

	rows, err := s.pool.Query(ctx, commentSelectCols+`
		WHERE c.status_id = $2
		  AND NOT EXISTS (SELECT 1 FROM status_comment_reports r WHERE r.comment_id = c.id AND r.reporter_id = $1)
		  AND NOT EXISTS (
			SELECT 1 FROM user_blocks b
			WHERE (b.blocker_id = $1 AND b.blocked_id = c.author_id)
			   OR (b.blocker_id = c.author_id AND b.blocked_id = $1)
		  )
		`+orderClause+`
		LIMIT $3 OFFSET $4`, viewerID, statusID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]Comment, 0)
	for rows.Next() {
		c, err := scanComment(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

func (s *PostgresCommentStore) CreateComment(
	ctx context.Context,
	authorID, statusID, parentCommentID, body string,
) (Comment, int, error) {
	if _, err := uuid.Parse(statusID); err != nil {
		return Comment{}, 0, db.ErrNotFound
	}
	var ownerID string
	err := s.pool.QueryRow(ctx, `
		SELECT user_id::text FROM statuses
		WHERE id = $1 AND status_state = 'active'`, statusID).Scan(&ownerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Comment{}, 0, db.ErrNotFound
	}
	if err != nil {
		return Comment{}, 0, err
	}

	var parentArg, rootArg any
	var replyName, replyBody, parentAuthorID string
	if parentCommentID != "" {
		if _, err := uuid.Parse(parentCommentID); err != nil {
			return Comment{}, 0, db.ErrNotFound
		}
		var rootID string
		err := s.pool.QueryRow(ctx, `
			SELECT COALESCE(c.root_comment_id, c.id)::text,
			       c.author_id::text,
			       COALESCE(NULLIF(u.display_name, ''), '@' || u.username),
			       LEFT(c.body, 120)
			FROM status_comments c
			JOIN users u ON u.id = c.author_id
			WHERE c.id = $1 AND c.status_id = $2`, parentCommentID, statusID).Scan(&rootID, &parentAuthorID, &replyName, &replyBody)
		if errors.Is(err, pgx.ErrNoRows) {
			return Comment{}, 0, db.ErrNotFound
		}
		if err != nil {
			return Comment{}, 0, err
		}
		parentArg = parentCommentID
		rootArg = rootID
	}

	var newID string
	if err := s.pool.QueryRow(ctx, `
		INSERT INTO status_comments (status_id, author_id, parent_comment_id, root_comment_id, body)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id::text`, statusID, authorID, parentArg, rootArg, body).Scan(&newID); err != nil {
		return Comment{}, 0, err
	}

	c, err := scanComment(s.pool.QueryRow(ctx, commentSelectCols+` WHERE c.id = $2`, authorID, newID))
	if err != nil {
		return Comment{}, 0, err
	}
	if c.ReplyToName == "" {
		c.ReplyToName = replyName
		c.ReplyToBody = replyBody
	}
	if authorID != ownerID {
		_, _ = s.pool.Exec(ctx, `
			INSERT INTO status_activity (status_id, actor_id, action_type, detail_text)
			VALUES ($1, $2, 'comment', $3)`, statusID, authorID, body)
	}
	if s.notifs != nil {
		if parentAuthorID != "" && parentAuthorID != authorID {
			_ = s.notifs.EmitNotification(ctx, notifications.EmitInput{
				RecipientID: parentAuthorID,
				ActorID:     authorID,
				Type:        "comment_reply",
				StatusID:    statusID,
				CommentID:   newID,
				Body:        body,
			})
		}
		if ownerID != authorID && ownerID != parentAuthorID {
			_ = s.notifs.EmitNotification(ctx, notifications.EmitInput{
				RecipientID: ownerID,
				ActorID:     authorID,
				Type:        "comment",
				StatusID:    statusID,
				CommentID:   newID,
				Body:        body,
			})
		}
	}
	total := s.recomputeStatusCommentsCount(ctx, statusID)
	return c, total, nil
}

func (s *PostgresCommentStore) EditComment(ctx context.Context, authorID, commentID, newBody string) (Comment, error) {
	if _, err := uuid.Parse(commentID); err != nil {
		return Comment{}, db.ErrNotFound
	}
	var existingAuthor string
	var withinWindow bool
	err := s.pool.QueryRow(ctx, `
		SELECT author_id::text, (created_at > NOW() - INTERVAL '15 minutes')
		FROM status_comments WHERE id = $1`, commentID).Scan(&existingAuthor, &withinWindow)
	if errors.Is(err, pgx.ErrNoRows) {
		return Comment{}, db.ErrNotFound
	}
	if err != nil {
		return Comment{}, err
	}
	if existingAuthor != authorID {
		return Comment{}, ErrForbidden
	}
	if !withinWindow {
		return Comment{}, ErrEditWindowExpired
	}
	if _, err := s.pool.Exec(ctx, `
		UPDATE status_comments SET body = $2, edited_at = NOW() WHERE id = $1`, commentID, newBody); err != nil {
		return Comment{}, err
	}
	return scanComment(s.pool.QueryRow(ctx, commentSelectCols+` WHERE c.id = $2`, authorID, commentID))
}

func (s *PostgresCommentStore) SetCommentLiked(ctx context.Context, userID, commentID string, like bool) (int, bool, error) {
	if _, err := uuid.Parse(commentID); err != nil {
		return 0, false, db.ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var statusOwnerID, commentAuthorID, statusID, commentBody string
	err = tx.QueryRow(ctx, `
		SELECT st.user_id::text, c.author_id::text, c.status_id::text, LEFT(c.body, 120)
		FROM status_comments c
		JOIN statuses st ON st.id = c.status_id WHERE c.id = $1`, commentID).Scan(&statusOwnerID, &commentAuthorID, &statusID, &commentBody)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, db.ErrNotFound
	}
	if err != nil {
		return 0, false, err
	}

	delta := 0
	if like {
		tag, err := tx.Exec(ctx, `
			INSERT INTO status_comment_likes (comment_id, user_id)
			VALUES ($1, $2) ON CONFLICT (comment_id, user_id) DO NOTHING`, commentID, userID)
		if err != nil {
			return 0, false, err
		}
		if tag.RowsAffected() > 0 {
			delta = 1
		}
	} else {
		tag, err := tx.Exec(ctx, `
			DELETE FROM status_comment_likes WHERE comment_id = $1 AND user_id = $2`, commentID, userID)
		if err != nil {
			return 0, false, err
		}
		if tag.RowsAffected() > 0 {
			delta = -1
		}
	}

	var likesCount int
	var likedByCreator bool
	if userID == statusOwnerID {
		err = tx.QueryRow(ctx, `
			UPDATE status_comments
			SET likes_count = GREATEST(0, likes_count + $2), liked_by_creator = $3
			WHERE id = $1
			RETURNING likes_count, liked_by_creator`, commentID, delta, like).Scan(&likesCount, &likedByCreator)
	} else {
		err = tx.QueryRow(ctx, `
			UPDATE status_comments
			SET likes_count = GREATEST(0, likes_count + $2)
			WHERE id = $1
			RETURNING likes_count, liked_by_creator`, commentID, delta).Scan(&likesCount, &likedByCreator)
	}
	if err != nil {
		return 0, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, false, err
	}
	if like && s.notifs != nil && commentAuthorID != userID {
		_ = s.notifs.EmitNotification(ctx, notifications.EmitInput{
			RecipientID: commentAuthorID,
			ActorID:     userID,
			Type:        "comment_like",
			StatusID:    statusID,
			CommentID:   commentID,
			Body:        commentBody,
			Emoji:       "❤️",
		})
	}
	return likesCount, likedByCreator, nil
}

func (s *PostgresCommentStore) SetCommentPinned(ctx context.Context, requesterID, commentID string, pin bool) error {
	if _, err := uuid.Parse(commentID); err != nil {
		return db.ErrNotFound
	}
	var statusID, statusOwnerID string
	var isTopLevel bool
	err := s.pool.QueryRow(ctx, `
		SELECT c.status_id::text, st.user_id::text, (c.parent_comment_id IS NULL)
		FROM status_comments c
		JOIN statuses st ON st.id = c.status_id
		WHERE c.id = $1`, commentID).Scan(&statusID, &statusOwnerID, &isTopLevel)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.ErrNotFound
	}
	if err != nil {
		return err
	}
	if statusOwnerID != requesterID || !isTopLevel {
		return ErrForbidden
	}
	if pin {
		_, err = s.pool.Exec(ctx, `
			UPDATE status_comments
			SET is_pinned = (id = $2)
			WHERE status_id = $1 AND (is_pinned = TRUE OR id = $2)`, statusID, commentID)
		return err
	}
	_, err = s.pool.Exec(ctx, `UPDATE status_comments SET is_pinned = FALSE WHERE id = $1`, commentID)
	return err
}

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
