package notifications

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresNotificationStore struct {
	pool *pgxpool.Pool
}

func NewPostgresNotificationStore(pool *pgxpool.Pool) *PostgresNotificationStore {
	return &PostgresNotificationStore{pool: pool}
}

// EnsureNotificationsSchema creates the notifications table idempotently on server startup.
func (s *PostgresNotificationStore) EnsureNotificationsSchema(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS notifications (
			id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			recipient_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			actor_id     UUID REFERENCES users(id) ON DELETE SET NULL,
			type         TEXT NOT NULL,
			status_id    UUID REFERENCES statuses(id) ON DELETE CASCADE,
			comment_id   UUID REFERENCES status_comments(id) ON DELETE CASCADE,
			bell_id      TEXT NOT NULL DEFAULT '',
			title        TEXT NOT NULL DEFAULT '',
			body         TEXT NOT NULL DEFAULT '',
			emoji        TEXT NOT NULL DEFAULT '',
			is_read      BOOLEAN NOT NULL DEFAULT FALSE,
			created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_notifications_recipient_created
			ON notifications (recipient_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_notifications_recipient_unread
			ON notifications (recipient_id, is_read)
			WHERE is_read = FALSE`,
	}
	for _, stmt := range stmts {
		if _, err := s.pool.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func uuidOrNil(raw string) any {
	if raw == "" {
		return nil
	}
	if _, err := uuid.Parse(raw); err != nil {
		return nil
	}
	return raw
}

func (s *PostgresNotificationStore) EmitNotification(ctx context.Context, in EmitInput) error {
	if in.RecipientID == "" || (in.RecipientID == in.ActorID && in.Type != "login_alert") {
		return nil
	}
	if _, err := uuid.Parse(in.RecipientID); err != nil {
		return nil
	}
	body := truncateRunes(in.Body, 240)
	emoji := truncateRunes(in.Emoji, 16)
	title := truncateRunes(in.Title, 100)
	actorArg := uuidOrNil(in.ActorID)
	statusArg := uuidOrNil(in.StatusID)
	commentArg := uuidOrNil(in.CommentID)

	// Deduplicate repeatable events so changing an emoji, saving twice, or re-liking never spams the inbox.
	if in.Type == "status_reaction" || in.Type == "comment_like" || in.Type == "follow" || in.Type == "status_save" {
		tag, err := s.pool.Exec(ctx, `
			UPDATE notifications
			SET body = $4, emoji = $5, is_read = FALSE, created_at = NOW()
			WHERE recipient_id = $1
			  AND actor_id IS NOT DISTINCT FROM $2::uuid
			  AND type = $3
			  AND status_id IS NOT DISTINCT FROM $6::uuid
			  AND comment_id IS NOT DISTINCT FROM $7::uuid`,
			in.RecipientID, actorArg, in.Type, body, emoji, statusArg, commentArg,
		)
		if err == nil && tag.RowsAffected() > 0 {
			return nil
		}
	}

	_, err := s.pool.Exec(ctx, `
		INSERT INTO notifications (recipient_id, actor_id, type, status_id, comment_id, bell_id, title, body, emoji)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		in.RecipientID, actorArg, in.Type, statusArg, commentArg, in.BellID, title, body, emoji,
	)
	return err
}

func (s *PostgresNotificationStore) ListNotifications(
	ctx context.Context,
	recipientID string,
	limit, offset int,
	sinceMs int64,
) ([]Notification, int, bool, error) {
	if limit <= 0 || limit > 50 {
		limit = 30
	}
	if offset < 0 {
		offset = 0
	}
	unread, _ := s.GetUnreadCount(ctx, recipientID)

	var args []any
	where := `n.recipient_id = $1`
	args = append(args, recipientID)
	if sinceMs > 0 {
		sinceTime := time.UnixMilli(sinceMs).UTC()
		where += ` AND n.created_at > $2`
		args = append(args, sinceTime)
		args = append(args, limit+1, offset)
	} else {
		args = append(args, limit+1, offset)
	}

	limitArg := `$2 OFFSET $3`
	if sinceMs > 0 {
		limitArg = `$3 OFFSET $4`
	}

	rows, err := s.pool.Query(ctx, `
		SELECT n.id::text, n.recipient_id::text,
		       COALESCE(n.actor_id::text, ''),
		       COALESCE(u.username, ''), COALESCE(u.display_name, ''), COALESCE(u.avatar_url, ''),
		       n.type, COALESCE(n.status_id::text, ''), COALESCE(n.comment_id::text, ''),
		       COALESCE(n.bell_id, ''), COALESCE(n.title, ''), COALESCE(n.body, ''),
		       COALESCE(n.emoji, ''), n.is_read, n.created_at
		FROM notifications n
		LEFT JOIN users u ON u.id = n.actor_id
		WHERE `+where+`
		ORDER BY n.created_at DESC
		LIMIT `+limitArg, args...)
	if err != nil {
		return nil, unread, false, err
	}
	defer rows.Close()

	out := make([]Notification, 0)
	for rows.Next() {
		var n Notification
		if err := rows.Scan(
			&n.ID, &n.RecipientID, &n.ActorID,
			&n.ActorUsername, &n.ActorName, &n.ActorAvatarURL,
			&n.Type, &n.StatusID, &n.CommentID,
			&n.BellID, &n.Title, &n.Body,
			&n.Emoji, &n.IsRead, &n.CreatedAt,
		); err != nil {
			return nil, unread, false, err
		}
		out = append(out, n)
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	return out, unread, hasMore, rows.Err()
}

func (s *PostgresNotificationStore) GetUnreadCount(ctx context.Context, recipientID string) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*)::int FROM notifications
		WHERE recipient_id = $1 AND is_read = FALSE`, recipientID).Scan(&count)
	return count, err
}

func (s *PostgresNotificationStore) MarkRead(ctx context.Context, recipientID, notifID string) error {
	if _, err := uuid.Parse(notifID); err != nil {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE notifications SET is_read = TRUE
		WHERE id = $1 AND recipient_id = $2`, notifID, recipientID)
	return err
}

func (s *PostgresNotificationStore) MarkAllRead(ctx context.Context, recipientID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE notifications SET is_read = TRUE
		WHERE recipient_id = $1 AND is_read = FALSE`, recipientID)
	return err
}

func (s *PostgresNotificationStore) DeleteNotification(ctx context.Context, recipientID, notifID string) error {
	if _, err := uuid.Parse(notifID); err != nil {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
		DELETE FROM notifications
		WHERE id = $1 AND recipient_id = $2`, notifID, recipientID)
	return err
}

func (s *PostgresNotificationStore) ClearAllNotifications(ctx context.Context, recipientID string) error {
	_, err := s.pool.Exec(ctx, `
		DELETE FROM notifications
		WHERE recipient_id = $1`, recipientID)
	return err
}
