package statusactivity

import (
	"context"
	"errors"
	"time"

	"billboard-backent/api/internal/platform/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ActorPreview struct {
	AccountID   string `json:"account_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	AvatarURL   string `json:"avatar_url"`
}

type ActivityItem struct {
	AccountID   string    `json:"account_id"`
	Username    string    `json:"username"`
	DisplayName string    `json:"display_name"`
	AvatarURL   string    `json:"avatar_url"`
	ActionType  string    `json:"action_type"`
	DetailText  string    `json:"detail_text"`
	CreatedAt   time.Time `json:"created_at"`
}

type StatusViewerRow struct {
	AccountID      string    `json:"account_id"`
	Username       string    `json:"username"`
	DisplayName    string    `json:"display_name"`
	AvatarURL      string    `json:"avatar_url"`
	Actions        []string  `json:"actions"`
	DetailText     string    `json:"detail_text"`
	ReactionEmojis string    `json:"reaction_emojis"`
	LastAt         time.Time `json:"last_at"`
}

type ActivityStore interface {
	ListStatusActivity(ctx context.Context, ownerID, statusID, filter string, limit, offset int) ([]ActivityItem, []ActorPreview, bool, error)
	ListMyActiveViewers(ctx context.Context, ownerID, filter string, limit, offset int) ([]StatusViewerRow, bool, error)
}

type MemoryActivityStore struct{}

func NewMemoryActivityStore() *MemoryActivityStore { return &MemoryActivityStore{} }

func (s *MemoryActivityStore) ListStatusActivity(_ context.Context, _, _, _ string, _, _ int) ([]ActivityItem, []ActorPreview, bool, error) {
	return []ActivityItem{}, []ActorPreview{}, false, nil
}

func (s *MemoryActivityStore) ListMyActiveViewers(_ context.Context, _, _ string, _, _ int) ([]StatusViewerRow, bool, error) {
	return []StatusViewerRow{}, false, nil
}

type PostgresActivityStore struct {
	pool *pgxpool.Pool
}

func NewPostgresActivityStore(pool *pgxpool.Pool) *PostgresActivityStore {
	return &PostgresActivityStore{pool: pool}
}

func (s *PostgresActivityStore) ListStatusActivity(
	ctx context.Context,
	ownerID, statusID, filter string,
	limit, offset int,
) ([]ActivityItem, []ActorPreview, bool, error) {
	var stOwner string
	err := s.pool.QueryRow(ctx, `SELECT user_id::text FROM statuses WHERE id = $1`, statusID).Scan(&stOwner)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, false, db.ErrNotFound
	}
	if err != nil {
		return nil, nil, false, err
	}
	if stOwner != ownerID {
		return nil, nil, false, ErrForbidden
	}

	query := `
		SELECT u.id::text, u.username, COALESCE(u.display_name, ''), COALESCE(u.avatar_url, ''),
		       sa.action_type, COALESCE(sa.detail_text, ''), sa.created_at
		FROM status_activity sa
		JOIN users u ON u.id = sa.actor_id
		WHERE sa.status_id = $1
		  AND sa.actor_id <> $2`
	args := []any{statusID, ownerID}
	nextArg := 3
	if filter != "" && filter != "all" {
		query += ` AND sa.action_type = $3`
		args = append(args, filter)
		nextArg = 4
	}
	if nextArg == 3 {
		query += ` ORDER BY sa.created_at DESC LIMIT $3 OFFSET $4`
	} else {
		query += ` ORDER BY sa.created_at DESC LIMIT $4 OFFSET $5`
	}
	args = append(args, limit+1, offset)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, nil, false, err
	}
	defer rows.Close()

	items := make([]ActivityItem, 0)
	for rows.Next() {
		var it ActivityItem
		if err := rows.Scan(
			&it.AccountID, &it.Username, &it.DisplayName, &it.AvatarURL,
			&it.ActionType, &it.DetailText, &it.CreatedAt,
		); err != nil {
			return nil, nil, false, err
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, false, err
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}

	topViewers := make([]ActorPreview, 0, 3)
	if offset == 0 {
		tRows, tErr := s.pool.Query(ctx, `
			SELECT u.id::text, u.username, COALESCE(u.display_name, ''), COALESCE(u.avatar_url, '')
			FROM status_activity sa
			JOIN users u ON u.id = sa.actor_id
			WHERE sa.status_id = $1 AND sa.actor_id <> $2
			GROUP BY u.id, u.username, u.display_name, u.avatar_url
			ORDER BY MAX(sa.created_at) DESC
			LIMIT 3`, statusID, ownerID)
		if tErr == nil {
			for tRows.Next() {
				var p ActorPreview
				if scanErr := tRows.Scan(&p.AccountID, &p.Username, &p.DisplayName, &p.AvatarURL); scanErr == nil {
					topViewers = append(topViewers, p)
				}
			}
			tRows.Close()
		}
	}
	return items, topViewers, hasMore, nil
}

func (s *PostgresActivityStore) ListMyActiveViewers(
	ctx context.Context,
	ownerID, filter string,
	limit, offset int,
) ([]StatusViewerRow, bool, error) {
	query := `
		SELECT u.id::text, u.username, COALESCE(u.display_name, ''), COALESCE(u.avatar_url, ''),
		       ARRAY_AGG(DISTINCT sa.action_type) AS actions,
		       COALESCE(
		           MAX(CASE WHEN sa.action_type IN ('comment','reply') THEN NULLIF(sa.detail_text, '') END),
		           MAX(CASE WHEN sa.action_type <> 'reaction' THEN NULLIF(sa.detail_text, '') END),
		           ''
		       ) AS detail_text,
		       COALESCE(STRING_AGG(CASE WHEN sa.action_type = 'reaction' AND sa.detail_text <> '' THEN sa.detail_text END, ' '), '') AS reaction_emojis,
		       MAX(sa.created_at) AS last_at
		FROM status_activity sa
		JOIN statuses st ON st.id = sa.status_id
		JOIN users u ON u.id = sa.actor_id
		WHERE st.user_id = $1
		  AND st.status_state = 'active'
		  AND st.expires_at > NOW()
		  AND sa.actor_id <> $1`
	args := []any{ownerID}
	if filter != "" && filter != "all" {
		query += ` AND sa.action_type = $2
		GROUP BY u.id, u.username, u.display_name, u.avatar_url
		ORDER BY last_at DESC
		LIMIT $3 OFFSET $4`
		args = append(args, filter, limit+1, offset)
	} else {
		query += `
		GROUP BY u.id, u.username, u.display_name, u.avatar_url
		ORDER BY last_at DESC
		LIMIT $2 OFFSET $3`
		args = append(args, limit+1, offset)
	}

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := make([]StatusViewerRow, 0)
	for rows.Next() {
		var r StatusViewerRow
		if err := rows.Scan(
			&r.AccountID, &r.Username, &r.DisplayName, &r.AvatarURL,
			&r.Actions, &r.DetailText, &r.ReactionEmojis, &r.LastAt,
		); err != nil {
			return nil, false, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	return out, hasMore, nil
}

var ErrForbidden = errors.New("forbidden")
