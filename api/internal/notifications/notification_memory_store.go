package notifications

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

type MemoryNotificationStore struct {
	mu    sync.RWMutex
	items []Notification
}

func NewMemoryNotificationStore() *MemoryNotificationStore {
	return &MemoryNotificationStore{items: []Notification{}}
}

func (s *MemoryNotificationStore) EmitNotification(_ context.Context, in EmitInput) error {
	if in.RecipientID == "" || (in.RecipientID == in.ActorID && in.Type != "login_alert") {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if in.Type == "status_reaction" || in.Type == "comment_like" || in.Type == "follow" || in.Type == "status_save" {
		for i := range s.items {
			it := &s.items[i]
			if it.RecipientID == in.RecipientID && it.ActorID == in.ActorID &&
				it.Type == in.Type && it.StatusID == in.StatusID && it.CommentID == in.CommentID {
				it.Body = truncateRunes(in.Body, 240)
				it.Emoji = truncateRunes(in.Emoji, 16)
				it.IsRead = false
				it.CreatedAt = time.Now().UTC()
				return nil
			}
		}
	}

	s.items = append(s.items, Notification{
		ID:            uuid.NewString(),
		RecipientID:   in.RecipientID,
		ActorID:       in.ActorID,
		ActorUsername: "user",
		ActorName:     "User",
		Type:          in.Type,
		StatusID:      in.StatusID,
		CommentID:     in.CommentID,
		BellID:        in.BellID,
		Title:         in.Title,
		Body:          truncateRunes(in.Body, 240),
		Emoji:         truncateRunes(in.Emoji, 16),
		IsRead:        false,
		CreatedAt:     time.Now().UTC(),
	})
	return nil
}

func (s *MemoryNotificationStore) ListNotifications(_ context.Context, recipientID string, limit, offset int, sinceMs int64) ([]Notification, int, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 50 {
		limit = 30
	}
	if offset < 0 {
		offset = 0
	}
	unread := 0
	filtered := make([]Notification, 0)
	for _, it := range s.items {
		if it.RecipientID != recipientID {
			continue
		}
		if !it.IsRead {
			unread++
		}
		if sinceMs > 0 && it.CreatedAt.UnixMilli() <= sinceMs {
			continue
		}
		filtered = append(filtered, it)
	}
	sort.SliceStable(filtered, func(i, j int) bool { return filtered[i].CreatedAt.After(filtered[j].CreatedAt) })
	if offset >= len(filtered) {
		return []Notification{}, unread, false, nil
	}
	end := min(offset+limit, len(filtered))
	out := make([]Notification, end-offset)
	copy(out, filtered[offset:end])
	return out, unread, end < len(filtered), nil
}

func (s *MemoryNotificationStore) GetUnreadCount(_ context.Context, recipientID string) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, it := range s.items {
		if it.RecipientID == recipientID && !it.IsRead {
			n++
		}
	}
	return n, nil
}

func (s *MemoryNotificationStore) MarkRead(_ context.Context, recipientID, notifID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == notifID && s.items[i].RecipientID == recipientID {
			s.items[i].IsRead = true
		}
	}
	return nil
}

func (s *MemoryNotificationStore) MarkAllRead(_ context.Context, recipientID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].RecipientID == recipientID {
			s.items[i].IsRead = true
		}
	}
	return nil
}

func (s *MemoryNotificationStore) DeleteNotification(_ context.Context, recipientID, notifID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	filtered := s.items[:0]
	for _, it := range s.items {
		if it.RecipientID == recipientID && it.ID == notifID {
			continue
		}
		filtered = append(filtered, it)
	}
	s.items = filtered
	return nil
}

func (s *MemoryNotificationStore) ClearAllNotifications(_ context.Context, recipientID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	filtered := s.items[:0]
	for _, it := range s.items {
		if it.RecipientID == recipientID {
			continue
		}
		filtered = append(filtered, it)
	}
	s.items = filtered
	return nil
}
