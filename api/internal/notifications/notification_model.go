package notifications

import (
	"context"
	"time"
)

type Notification struct {
	ID              string    `json:"id"`
	RecipientID     string    `json:"recipient_id"`
	ActorID         string    `json:"actor_id"`
	ActorUsername   string    `json:"actor_username"`
	ActorName       string    `json:"actor_name"`
	ActorAvatarURL  string    `json:"actor_avatar_url"`
	Type            string    `json:"type"`
	StatusID        string    `json:"status_id"`
	CommentID       string    `json:"comment_id"`
	BellID          string    `json:"bell_id"`
	Title           string    `json:"title"`
	Body            string    `json:"body"`
	Emoji           string    `json:"emoji"`
	IsRead          bool      `json:"is_read"`
	CreatedAt       time.Time `json:"created_at"`
}

type EmitInput struct {
	RecipientID string
	ActorID     string
	Type        string // comment | comment_reply | comment_like | status_reaction | status_reply | bell | follow | mention | login_alert
	StatusID    string
	CommentID   string
	BellID      string
	Title       string
	Body        string
	Emoji       string
}

type NotificationStore interface {
	EmitNotification(ctx context.Context, in EmitInput) error
	ListNotifications(ctx context.Context, recipientID string, limit, offset int, sinceMs int64) ([]Notification, int, bool, error)
	GetUnreadCount(ctx context.Context, recipientID string) (int, error)
	MarkRead(ctx context.Context, recipientID, notifID string) error
	MarkAllRead(ctx context.Context, recipientID string) error
	DeleteNotification(ctx context.Context, recipientID, notifID string) error
	ClearAllNotifications(ctx context.Context, recipientID string) error
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
