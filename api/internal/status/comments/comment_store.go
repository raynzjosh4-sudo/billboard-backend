package statuscomments

import (
	"context"
	"errors"
	"sync"
	"time"

	"billboard-backent/api/internal/platform/counters"
	"billboard-backent/api/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Comment struct {
	ID              string    `json:"id"`
	StatusID        string    `json:"status_id"`
	AuthorID        string    `json:"author_id"`
	AuthorUsername  string    `json:"author_username"`
	AuthorName      string    `json:"author_name"`
	AuthorAvatarURL string    `json:"author_avatar_url"`
	ParentCommentID string    `json:"parent_comment_id"`
	Body            string    `json:"body"`
	LikesCount      int       `json:"likes_count"`
	IsLiked         bool      `json:"is_liked"`
	IsCreator       bool      `json:"is_creator"`
	CreatedAt       time.Time `json:"created_at"`
}

type CommentStore interface {
	ListComments(ctx context.Context, viewerID, statusID, sortBy string, limit, offset int) ([]Comment, int, error)
	CreateComment(ctx context.Context, authorID, statusID, parentCommentID, body string) (Comment, int, error)
	SetCommentLiked(ctx context.Context, userID, commentID string, like bool) (int, error)
	DeleteComment(ctx context.Context, requesterID, commentID string) error
}

type MemoryCommentStore struct {
	mu       sync.RWMutex
	comments map[string][]Comment
}

func NewMemoryCommentStore() *MemoryCommentStore {
	return &MemoryCommentStore{comments: map[string][]Comment{}}
}

func (s *MemoryCommentStore) ListComments(_ context.Context, _, statusID, _ string, limit, offset int) ([]Comment, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	all := s.comments[statusID]
	total := len(all)
	if offset >= total {
		return []Comment{}, total, nil
	}
	end := min(offset+limit, total)
	out := make([]Comment, end-offset)
	copy(out, all[offset:end])
	return out, total, nil
}

func (s *MemoryCommentStore) CreateComment(_ context.Context, authorID, statusID, parentCommentID, body string) (Comment, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := Comment{
		ID:              uuid.NewString(),
		StatusID:        statusID,
		AuthorID:        authorID,
		AuthorUsername:  "user",
		ParentCommentID: parentCommentID,
		Body:            body,
		CreatedAt:       time.Now().UTC(),
	}
	s.comments[statusID] = append([]Comment{c}, s.comments[statusID]...)
	return c, len(s.comments[statusID]), nil
}

func (s *MemoryCommentStore) SetCommentLiked(_ context.Context, _, _ string, like bool) (int, error) {
	if like {
		return 1, nil
	}
	return 0, nil
}

func (s *MemoryCommentStore) DeleteComment(_ context.Context, requesterID, commentID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for sid, list := range s.comments {
		for i, c := range list {
			if c.ID == commentID && c.AuthorID == requesterID {
				s.comments[sid] = append(list[:i], list[i+1:]...)
				return nil
			}
		}
	}
	return db.ErrNotFound
}

type PostgresCommentStore struct {
	pool    *pgxpool.Pool
	flusher *counters.CounterFlusher
}

func NewPostgresCommentStore(pool *pgxpool.Pool) *PostgresCommentStore {
	return &PostgresCommentStore{pool: pool}
}

func (s *PostgresCommentStore) SetCounterFlusher(flusher *counters.CounterFlusher) {
	s.flusher = flusher
}

func (s *PostgresCommentStore) ListComments(
	ctx context.Context,
	viewerID, statusID, sortBy string,
	limit, offset int,
) ([]Comment, int, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM status_comments WHERE status_id = $1`, statusID).Scan(&total); err != nil {
		return nil, 0, err
	}
	orderClause := "ORDER BY c.created_at DESC"
	if sortBy == "top" {
		orderClause = "ORDER BY c.likes_count DESC, c.created_at DESC"
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.id::text, c.status_id::text, c.author_id::text,
		       u.username, COALESCE(u.display_name, ''), COALESCE(u.avatar_url, ''),
		       COALESCE(c.parent_comment_id::text, ''), c.body, c.likes_count,
		       EXISTS(SELECT 1 FROM status_comment_likes l WHERE l.comment_id = c.id AND l.user_id = $1) AS is_liked,
		       (c.author_id = st.user_id) AS is_creator,
		       c.created_at
		FROM status_comments c
		JOIN users u ON u.id = c.author_id
		JOIN statuses st ON st.id = c.status_id
		WHERE c.status_id = $2
		`+orderClause+`
		LIMIT $3 OFFSET $4`, viewerID, statusID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]Comment, 0)
	for rows.Next() {
		var c Comment
		if err := rows.Scan(
			&c.ID, &c.StatusID, &c.AuthorID,
			&c.AuthorUsername, &c.AuthorName, &c.AuthorAvatarURL,
			&c.ParentCommentID, &c.Body, &c.LikesCount,
			&c.IsLiked, &c.IsCreator, &c.CreatedAt,
		); err != nil {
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
	var parentArg any
	if parentCommentID != "" {
		parentArg = parentCommentID
	}
	var c Comment
	err = s.pool.QueryRow(ctx, `
		WITH inserted AS (
			INSERT INTO status_comments (status_id, author_id, parent_comment_id, body)
			VALUES ($1, $2, $3, $4)
			RETURNING id, status_id, author_id, parent_comment_id, body, likes_count, created_at
		)
		SELECT i.id::text, i.status_id::text, i.author_id::text,
		       u.username, COALESCE(u.display_name, ''), COALESCE(u.avatar_url, ''),
		       COALESCE(i.parent_comment_id::text, ''), i.body, i.likes_count,
		       FALSE, (i.author_id = $5), i.created_at
		FROM inserted i
		JOIN users u ON u.id = i.author_id`,
		statusID, authorID, parentArg, body, ownerID,
	).Scan(
		&c.ID, &c.StatusID, &c.AuthorID,
		&c.AuthorUsername, &c.AuthorName, &c.AuthorAvatarURL,
		&c.ParentCommentID, &c.Body, &c.LikesCount,
		&c.IsLiked, &c.IsCreator, &c.CreatedAt,
	)
	if err != nil {
		return Comment{}, 0, err
	}
	if authorID != ownerID {
		_, _ = s.pool.Exec(ctx, `
			INSERT INTO status_activity (status_id, actor_id, action_type, detail_text)
			VALUES ($1, $2, 'comment', $3)`, statusID, authorID, body)
	}
	if s.flusher != nil {
		s.flusher.AddStatusDelta(statusID, counters.StatusDelta{Comments: 1})
	}
	var total int
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM status_comments WHERE status_id = $1`, statusID).Scan(&total)
	return c, total, nil
}

func (s *PostgresCommentStore) SetCommentLiked(ctx context.Context, userID, commentID string, like bool) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	delta := 0
	if like {
		tag, err := tx.Exec(ctx, `
			INSERT INTO status_comment_likes (comment_id, user_id)
			VALUES ($1, $2) ON CONFLICT (comment_id, user_id) DO NOTHING`, commentID, userID)
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() > 0 {
			delta = 1
		}
	} else {
		tag, err := tx.Exec(ctx, `DELETE FROM status_comment_likes WHERE comment_id = $1 AND user_id = $2`, commentID, userID)
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() > 0 {
			delta = -1
		}
	}
	var likesCount int
	err = tx.QueryRow(ctx, `
		UPDATE status_comments
		SET likes_count = GREATEST(0, likes_count + $2)
		WHERE id = $1
		RETURNING likes_count`, commentID, delta).Scan(&likesCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, db.ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	return likesCount, tx.Commit(ctx)
}

func (s *PostgresCommentStore) DeleteComment(ctx context.Context, requesterID, commentID string) error {
	var statusID string
	err := s.pool.QueryRow(ctx, `
		DELETE FROM status_comments c
		USING statuses st
		WHERE c.id = $1
		  AND st.id = c.status_id
		  AND (c.author_id = $2 OR st.user_id = $2)
		RETURNING c.status_id::text`, commentID, requesterID).Scan(&statusID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.ErrNotFound
	}
	if err != nil {
		return err
	}
	if s.flusher != nil {
		s.flusher.AddStatusDelta(statusID, counters.StatusDelta{Comments: -1})
	}
	return nil
}
