package statusmodel

import (
	"context"
	"encoding/json"
	"errors"

	"billboard-backent/api/internal/platform/counters"
	"billboard-backent/api/internal/platform/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStatusStore struct {
	pool    *pgxpool.Pool
	flusher *counters.CounterFlusher
}

func NewPostgresStatusStore(pool *pgxpool.Pool) *PostgresStatusStore {
	return &PostgresStatusStore{pool: pool}
}

func (s *PostgresStatusStore) SetCounterFlusher(flusher *counters.CounterFlusher) {
	s.flusher = flusher
}

const statusSelectColumns = `
	st.id, st.user_id, st.kind, st.caption, st.media_url, st.thumb_url, st.hls_url, st.processing_state,
	st.dominant_color, st.media_width, st.media_height, st.duration_ms, st.audience, st.poll_scope,
	st.location_label, st.meta_json, st.media_items_json, COALESCE(st.idempotency_key, ''),
	st.status_state,
	COALESCE(
		NULLIF(sc.unique_viewers_count, 0),
		(SELECT COUNT(DISTINCT sa.actor_id)::int FROM status_activity sa
		 WHERE sa.status_id = st.id AND sa.action_type = 'view' AND sa.actor_id <> st.user_id),
		0
	),
	COALESCE(sc.reactions_count, st.reactions_count, 0),
	(SELECT COUNT(*)::int FROM status_comments cm WHERE cm.status_id = st.id),
	COALESCE(sc.shares_count, 0),
	COALESCE(
		NULLIF(sc.replies_count, 0),
		(SELECT COUNT(*)::int FROM status_comments cm
		 WHERE cm.status_id = st.id AND cm.parent_comment_id IS NOT NULL),
		0
	),
	st.created_at, st.expires_at
`

const statusReturningColumns = `
	id, user_id, kind, caption, media_url, thumb_url, hls_url, processing_state,
	dominant_color, media_width, media_height, duration_ms, audience, poll_scope,
	location_label, meta_json, media_items_json, COALESCE(idempotency_key, ''),
	status_state, views_count, reactions_count, comments_count, 0, 0, created_at, expires_at
`

func (s *PostgresStatusStore) CreateStatus(ctx context.Context, in CreateStatusInput) (Status, bool, error) {
	if in.IdempotencyKey != "" {
		existing, err := s.findByIdempotencyKey(ctx, in.UserID, in.IdempotencyKey)
		if err == nil {
			return existing, true, nil
		}
		if !errors.Is(err, db.ErrNotFound) {
			return Status{}, false, err
		}
	}

	meta := in.MetaJSON
	if len(meta) == 0 {
		meta = json.RawMessage(`{}`)
	}
	items := in.MediaItemsJSON
	if len(items) == 0 {
		items = json.RawMessage(`[]`)
	}
	procState := in.ProcessingState
	if procState == "" {
		procState = ProcessingReady
	}
	var idemArg any
	if in.IdempotencyKey != "" {
		idemArg = in.IdempotencyKey
	}

	row := s.pool.QueryRow(ctx, `
		INSERT INTO statuses (
			user_id, kind, caption, media_url, thumb_url, hls_url, processing_state,
			dominant_color, media_width, media_height, duration_ms, audience, poll_scope,
			location_label, meta_json, media_items_json, idempotency_key, expires_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
		RETURNING `+statusReturningColumns,
		in.UserID, in.Kind, in.Caption, in.MediaURL, in.ThumbURL, in.HLSURL, procState,
		in.DominantColor, in.MediaWidth, in.MediaHeight, in.DurationMs, in.Audience, in.PollScope,
		in.LocationLabel, meta, items, idemArg, in.ExpiresAt,
	)
	created, err := scanStatus(row)
	if err != nil {
		return Status{}, false, err
	}
	return created, false, nil
}

func (s *PostgresStatusStore) findByIdempotencyKey(ctx context.Context, userID, key string) (Status, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT `+statusSelectColumns+`
		FROM statuses st
		LEFT JOIN status_counters sc ON sc.status_id = st.id
		WHERE st.user_id = $1 AND st.idempotency_key = $2 AND st.status_state = 'active'
		LIMIT 1`, userID, key)
	st, err := scanStatus(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Status{}, db.ErrNotFound
	}
	if err == nil {
		s.applyPendingDelta(&st)
	}
	return st, err
}

func (s *PostgresStatusStore) ListActiveStatusesByUser(
	ctx context.Context,
	userID string,
	includeProcessing bool,
	limit int,
) ([]Status, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	query := `
		SELECT ` + statusSelectColumns + `
		FROM statuses st
		LEFT JOIN status_counters sc ON sc.status_id = st.id
		WHERE st.user_id = $1
		  AND st.status_state = 'active'
		  AND st.expires_at > NOW()`
	if !includeProcessing {
		query += ` AND st.processing_state = 'ready'`
	}
	query += ` ORDER BY st.created_at DESC LIMIT $2`

	rows, err := s.pool.Query(ctx, query, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]Status, 0)
	for rows.Next() {
		st, scanErr := scanStatus(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		s.applyPendingDelta(&st)
		list = append(list, st)
	}
	return list, rows.Err()
}

func (s *PostgresStatusStore) GetStatusByID(ctx context.Context, statusID string) (Status, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT `+statusSelectColumns+`
		FROM statuses st
		LEFT JOIN status_counters sc ON sc.status_id = st.id
		WHERE st.id = $1 AND st.status_state = 'active'`, statusID)
	st, err := scanStatus(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Status{}, db.ErrNotFound
	}
	if err == nil {
		s.applyPendingDelta(&st)
	}
	return st, err
}

func (s *PostgresStatusStore) MarkStatusHLSReady(
	ctx context.Context,
	statusID, hlsURL, thumbURL, processingState string,
) (Status, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE statuses
		SET hls_url = CASE WHEN $2 <> '' THEN $2 ELSE hls_url END,
		    thumb_url = CASE WHEN $3 <> '' THEN $3 ELSE thumb_url END,
		    processing_state = CASE WHEN $4 <> '' THEN $4 ELSE processing_state END
		WHERE id = $1 AND status_state = 'active'
		RETURNING `+statusReturningColumns,
		statusID, hlsURL, thumbURL, processingState,
	)
	st, err := scanStatus(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Status{}, db.ErrNotFound
	}
	if err == nil {
		s.applyPendingDelta(&st)
	}
	return st, err
}

func (s *PostgresStatusStore) DeleteStatusOwned(ctx context.Context, statusID, ownerID string) (Status, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE statuses
		SET status_state = 'deleted'
		WHERE id = $1 AND user_id = $2 AND status_state = 'active'
		RETURNING `+statusReturningColumns, statusID, ownerID)
	st, err := scanStatus(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Status{}, db.ErrNotFound
	}
	if err == nil {
		s.applyPendingDelta(&st)
	}
	return st, err
}

func (s *PostgresStatusStore) applyPendingDelta(st *Status) {
	if s.flusher == nil || st == nil {
		return
	}
	d := s.flusher.PendingStatusDelta(st.ID)
	st.ViewsCount = max(0, st.ViewsCount+int(d.UniqueViewers))
	st.ReactionsCount = max(0, st.ReactionsCount+int(d.Reactions))
	st.CommentsCount = max(0, st.CommentsCount+int(d.Comments))
	st.SharesCount = max(0, st.SharesCount+int(d.Shares))
	st.RepliesCount = max(0, st.RepliesCount+int(d.Replies))
}

func scanStatus(row pgx.Row) (Status, error) {
	var st Status
	err := row.Scan(
		&st.ID, &st.UserID, &st.Kind, &st.Caption, &st.MediaURL, &st.ThumbURL, &st.HLSURL,
		&st.ProcessingState, &st.DominantColor, &st.MediaWidth, &st.MediaHeight, &st.DurationMs,
		&st.Audience, &st.PollScope, &st.LocationLabel, &st.MetaJSON, &st.MediaItemsJSON,
		&st.IdempotencyKey, &st.StatusState, &st.ViewsCount, &st.ReactionsCount,
		&st.CommentsCount, &st.SharesCount, &st.RepliesCount, &st.CreatedAt, &st.ExpiresAt,
	)
	st.CanSave = true
	st.AllowSharing = true
	return st, err
}
