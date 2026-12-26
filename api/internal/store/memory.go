package store

import (
	"context"
	"fmt"
	"sync"
	"time"

	"billboard-backent/api/internal/model"
	"github.com/google/uuid"
)

// MemoryStore provides a thread-safe in-memory AuthStore for local development & unit tests.
type MemoryStore struct {
	mu           sync.RWMutex
	usersByID    map[string]model.User
	usersBySub   map[string]string
	usersByEmail map[string]string
	usernames    map[string]struct{}
	sessionsByID map[string]model.Session
	sessionHash  map[string]string
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		usersByID:    make(map[string]model.User),
		usersBySub:   make(map[string]string),
		usersByEmail: make(map[string]string),
		usernames:    make(map[string]struct{}),
		sessionsByID: make(map[string]model.Session),
		sessionHash:  make(map[string]string),
	}
}

func (s *MemoryStore) UpsertGoogleUser(_ context.Context, id model.GoogleIdentity) (model.User, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if existingID, ok := s.usersBySub[id.Sub]; ok {
		return s.usersByID[existingID], false, nil
	}
	if existingID, ok := s.usersByEmail[id.Email]; ok {
		u := s.usersByID[existingID]
		u.GoogleSub = id.Sub
		u.UpdatedAt = time.Now().UTC()
		s.usersByID[u.ID] = u
		s.usersBySub[id.Sub] = u.ID
		return u, false, nil
	}

	now := time.Now().UTC()
	username := s.uniqueUsernameLocked(baseUsernameFromEmail(id.Email))
	user := model.User{
		ID:          uuid.NewString(),
		GoogleSub:   id.Sub,
		Email:       id.Email,
		Username:    username,
		DisplayName: id.DisplayName,
		AvatarURL:   id.AvatarURL,
		IsPublic:    true,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	s.usersByID[user.ID] = user
	s.usersBySub[id.Sub] = user.ID
	s.usersByEmail[id.Email] = user.ID
	s.usernames[username] = struct{}{}
	return user, true, nil
}

func (s *MemoryStore) GetUserByID(_ context.Context, userID string) (model.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.usersByID[userID]
	if !ok {
		return model.User{}, ErrNotFound
	}
	return u, nil
}

func (s *MemoryStore) UpdateUserCountry(_ context.Context, userID, countryCode string) (model.User, error) {
	return s.updateUserField(userID, func(u *model.User) { u.CountryCode = countryCode })
}

func (s *MemoryStore) UpdateUserDisplayName(_ context.Context, userID, displayName string) (model.User, error) {
	return s.updateUserField(userID, func(u *model.User) { u.DisplayName = displayName })
}

func (s *MemoryStore) UpdateUserUsername(_ context.Context, userID, username string) (model.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.usersByID[userID]
	if !ok {
		return model.User{}, ErrNotFound
	}
	if u.Username != username {
		if _, exists := s.usernames[username]; exists {
			return model.User{}, ErrUsernameTaken
		}
		delete(s.usernames, u.Username)
		s.usernames[username] = struct{}{}
		u.Username = username
	}
	u.UpdatedAt = time.Now().UTC()
	s.usersByID[userID] = u
	return u, nil
}

func (s *MemoryStore) UpdateUserBio(_ context.Context, userID, bio string) (model.User, error) {
	return s.updateUserField(userID, func(u *model.User) { u.Bio = bio })
}

func (s *MemoryStore) UpdateUserLocation(_ context.Context, userID, locationLabel string) (model.User, error) {
	return s.updateUserField(userID, func(u *model.User) { u.LocationLabel = locationLabel })
}

func (s *MemoryStore) UpdateUserAvatar(_ context.Context, userID, avatarURL string) (model.User, error) {
	return s.updateUserField(userID, func(u *model.User) { u.AvatarURL = avatarURL })
}

func (s *MemoryStore) updateUserField(userID string, mutate func(*model.User)) (model.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.usersByID[userID]
	if !ok {
		return model.User{}, ErrNotFound
	}
	mutate(&u)
	u.UpdatedAt = time.Now().UTC()
	s.usersByID[userID] = u
	return u, nil
}

func (s *MemoryStore) CreateSession(_ context.Context, userID, deviceID, refreshHash string, expiresAt time.Time) (model.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := model.Session{
		ID:               uuid.NewString(),
		UserID:           userID,
		DeviceID:         deviceID,
		RefreshTokenHash: refreshHash,
		ExpiresAt:        expiresAt,
		CreatedAt:        time.Now().UTC(),
	}
	s.sessionsByID[sess.ID] = sess
	s.sessionHash[refreshHash] = sess.ID
	return sess, nil
}

func (s *MemoryStore) RotateSession(_ context.Context, oldHash, newHash string, newExpiresAt time.Time) (model.Session, model.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sessID, ok := s.sessionHash[oldHash]
	if !ok {
		return model.Session{}, model.User{}, ErrInvalidToken
	}
	sess := s.sessionsByID[sessID]
	if sess.RevokedAt != nil || time.Now().UTC().After(sess.ExpiresAt) {
		return model.Session{}, model.User{}, ErrInvalidToken
	}
	delete(s.sessionHash, oldHash)
	sess.RefreshTokenHash = newHash
	sess.ExpiresAt = newExpiresAt
	s.sessionsByID[sess.ID] = sess
	s.sessionHash[newHash] = sess.ID
	user, ok := s.usersByID[sess.UserID]
	if !ok {
		return model.Session{}, model.User{}, ErrNotFound
	}
	return sess, user, nil
}

func (s *MemoryStore) RevokeSessionByHash(_ context.Context, refreshHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sessID, ok := s.sessionHash[refreshHash]; ok {
		sess := s.sessionsByID[sessID]
		now := time.Now().UTC()
		sess.RevokedAt = &now
		s.sessionsByID[sessID] = sess
		delete(s.sessionHash, refreshHash)
	}
	return nil
}

func (s *MemoryStore) Close() {}

func (s *MemoryStore) uniqueUsernameLocked(base string) string {
	if _, exists := s.usernames[base]; !exists {
		return base
	}
	for i := 1; i < 10000; i++ {
		candidate := fmt.Sprintf("%s%d", base, i)
		if _, exists := s.usernames[candidate]; !exists {
			return candidate
		}
	}
	return base + "." + uuid.NewString()[:6]
}
