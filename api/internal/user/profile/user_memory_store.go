package profile

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"billboard-backent/api/internal/platform/db"
	"github.com/google/uuid"
)

type MemoryUserStore struct {
	mu           sync.RWMutex
	usersByID    map[string]User
	usersBySub   map[string]string
	usersByEmail map[string]string
	usersByPhone map[string]string
	usernames    map[string]struct{}
}

func NewMemoryUserStore() *MemoryUserStore {
	return &MemoryUserStore{
		usersByID:    make(map[string]User),
		usersBySub:   make(map[string]string),
		usersByEmail: make(map[string]string),
		usersByPhone: make(map[string]string),
		usernames:    make(map[string]struct{}),
	}
}

func (s *MemoryUserStore) UpsertGoogleUser(_ context.Context, id GoogleIdentity) (User, bool, error) {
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
	username := s.uniqueUsernameLocked(db.DeriveUsernameFromEmail(id.Email))
	user := User{
		ID:                 uuid.NewString(),
		GoogleSub:          id.Sub,
		HasGoogle:          true,
		Email:              id.Email,
		Username:           username,
		DisplayName:        id.DisplayName,
		AvatarURL:          id.AvatarURL,
		IsPublic:           true,
		DefaultAudience:    "public",
		AllowComments:      true,
		AllowReactions:     true,
		ShowLocation:       true,
		SaveAudience:       "everyone",
		AllowSharing:       true,
		LoginAlertsEnabled: true,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	s.usersByID[user.ID] = user
	s.usersBySub[id.Sub] = user.ID
	s.usersByEmail[id.Email] = user.ID
	s.usernames[username] = struct{}{}
	return user, true, nil
}

func (s *MemoryUserStore) UpsertEmailUser(_ context.Context, emailAddress, displayName string) (User, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if existingID, ok := s.usersByEmail[emailAddress]; ok {
		return s.usersByID[existingID], false, nil
	}

	now := time.Now().UTC()
	username := s.uniqueUsernameLocked(db.DeriveUsernameFromEmail(emailAddress))
	user := User{
		ID:                 uuid.NewString(),
		Email:              emailAddress,
		Username:           username,
		DisplayName:        displayName,
		IsPublic:           true,
		DefaultAudience:    "public",
		AllowComments:      true,
		AllowReactions:     true,
		ShowLocation:       true,
		SaveAudience:       "everyone",
		AllowSharing:       true,
		LoginAlertsEnabled: true,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	s.usersByID[user.ID] = user
	s.usersByEmail[emailAddress] = user.ID
	s.usernames[username] = struct{}{}
	return user, true, nil
}

func (s *MemoryUserStore) UpsertPhoneUser(_ context.Context, phoneE164, countryCode, displayName string) (User, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if existingID, ok := s.usersByPhone[phoneE164]; ok {
		return s.usersByID[existingID], false, nil
	}
	baseHandle := "user"
	if len(phoneE164) >= 4 {
		baseHandle = "u" + phoneE164[len(phoneE164)-4:]
	}
	now := time.Now().UTC()
	username := s.uniqueUsernameLocked(baseHandle)
	user := User{
		ID:                 uuid.NewString(),
		Phone:              phoneE164,
		Username:           username,
		DisplayName:        displayName,
		CountryCode:        countryCode,
		IsPublic:           true,
		DefaultAudience:    "public",
		AllowComments:      true,
		AllowReactions:     true,
		ShowLocation:       true,
		SaveAudience:       "everyone",
		AllowSharing:       true,
		LoginAlertsEnabled: true,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	s.usersByID[user.ID] = user
	s.usersByPhone[phoneE164] = user.ID
	s.usernames[username] = struct{}{}
	return user, true, nil
}

func (s *MemoryUserStore) GetUserByID(_ context.Context, userID string) (User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.usersByID[userID]
	if !ok {
		return User{}, db.ErrNotFound
	}
	return u, nil
}

func (s *MemoryUserStore) UpdateUserCountry(_ context.Context, userID, countryCode string) (User, error) {
	return s.updateField(userID, func(u *User) { u.CountryCode = countryCode })
}

func (s *MemoryUserStore) UpdateUserDisplayName(_ context.Context, userID, displayName string) (User, error) {
	return s.updateField(userID, func(u *User) { u.DisplayName = displayName })
}

func (s *MemoryUserStore) UpdateUserUsername(_ context.Context, userID, username string) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.usersByID[userID]
	if !ok {
		return User{}, db.ErrNotFound
	}
	if u.Username != username {
		if _, exists := s.usernames[username]; exists {
			return User{}, db.ErrUsernameTaken
		}
		delete(s.usernames, u.Username)
		s.usernames[username] = struct{}{}
		u.Username = username
	}
	u.UpdatedAt = time.Now().UTC()
	s.usersByID[userID] = u
	return u, nil
}

func (s *MemoryUserStore) UpdateUserBio(_ context.Context, userID, bio string) (User, error) {
	return s.updateField(userID, func(u *User) { u.Bio = bio })
}

func (s *MemoryUserStore) UpdateUserLocation(_ context.Context, userID, locationLabel string) (User, error) {
	return s.updateField(userID, func(u *User) { u.LocationLabel = locationLabel })
}

func (s *MemoryUserStore) UpdateUserAvatar(_ context.Context, userID, avatarURL string) (User, error) {
	return s.updateField(userID, func(u *User) { u.AvatarURL = avatarURL })
}

func (s *MemoryUserStore) UpdateUserPrivacySettings(_ context.Context, userID string, in PrivacySettingsInput) (User, error) {
	return s.updateField(userID, func(u *User) {
		u.IsPublic = in.IsPublic
		u.DefaultAudience = in.DefaultAudience
		u.AllowComments = in.AllowComments
		u.AllowReactions = in.AllowReactions
		u.ShowLocation = in.ShowLocation
		u.AllowSharing = in.AllowSharing
		if in.SaveAudience != "" {
			u.SaveAudience = in.SaveAudience
		}
	})
}

func (s *MemoryUserStore) UpdateLoginAlerts(_ context.Context, userID string, enabled bool) (User, error) {
	return s.updateField(userID, func(u *User) { u.LoginAlertsEnabled = enabled })
}

func (s *MemoryUserStore) TouchUserActivity(_ context.Context, _ string) error {
	return nil
}

func (s *MemoryUserStore) LinkGoogleToUser(_ context.Context, userID, googleSub, emailAddress string) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.usersByID[userID]
	if !ok {
		return User{}, db.ErrNotFound
	}
	if owner, exists := s.usersBySub[googleSub]; exists && owner != userID {
		return User{}, db.ErrIdentityInUse
	}
	if u.Email == "" {
		if owner, exists := s.usersByEmail[emailAddress]; exists && owner != userID {
			return User{}, db.ErrIdentityInUse
		}
		u.Email = emailAddress
		s.usersByEmail[emailAddress] = userID
	}
	u.GoogleSub = googleSub
	u.HasGoogle = true
	u.UpdatedAt = time.Now().UTC()
	s.usersBySub[googleSub] = userID
	s.usersByID[userID] = u
	return u, nil
}

func (s *MemoryUserStore) LinkEmailToUser(_ context.Context, userID, emailAddress string) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.usersByID[userID]
	if !ok {
		return User{}, db.ErrNotFound
	}
	if owner, exists := s.usersByEmail[emailAddress]; exists && owner != userID {
		return User{}, db.ErrIdentityInUse
	}
	if u.Email != "" && u.Email != emailAddress {
		delete(s.usersByEmail, u.Email)
	}
	u.Email = emailAddress
	u.UpdatedAt = time.Now().UTC()
	s.usersByEmail[emailAddress] = userID
	s.usersByID[userID] = u
	return u, nil
}

func (s *MemoryUserStore) LinkPhoneToUser(_ context.Context, userID, phoneE164 string) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.usersByID[userID]
	if !ok {
		return User{}, db.ErrNotFound
	}
	if owner, exists := s.usersByPhone[phoneE164]; exists && owner != userID {
		return User{}, db.ErrIdentityInUse
	}
	if u.Phone != "" && u.Phone != phoneE164 {
		delete(s.usersByPhone, u.Phone)
	}
	u.Phone = phoneE164
	u.UpdatedAt = time.Now().UTC()
	s.usersByPhone[phoneE164] = userID
	s.usersByID[userID] = u
	return u, nil
}

func (s *MemoryUserStore) updateField(userID string, mutate func(*User)) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.usersByID[userID]
	if !ok {
		return User{}, db.ErrNotFound
	}
	mutate(&u)
	u.UpdatedAt = time.Now().UTC()
	s.usersByID[userID] = u
	if u.Username != "" {
		s.usernames[strings.ToLower(u.Username)] = struct{}{}
	}
	return u, nil
}

func (s *MemoryUserStore) FindUserByUsername(handle string) (User, bool) {
	clean := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(handle)), "@")
	if clean == "" {
		return User{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, u := range s.usersByID {
		if strings.ToLower(strings.TrimSpace(u.Username)) == clean {
			return u, true
		}
	}
	return User{}, false
}

func (s *MemoryUserStore) GetUserByEmail(_ context.Context, emailAddress string) (User, error) {
	clean := strings.ToLower(strings.TrimSpace(emailAddress))
	if clean == "" {
		return User{}, db.ErrNotFound
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for emailKey, uid := range s.usersByEmail {
		if strings.ToLower(emailKey) == clean {
			if u, ok := s.usersByID[uid]; ok {
				return u, nil
			}
		}
	}
	return User{}, db.ErrNotFound
}

func (s *MemoryUserStore) GetUserByUsername(_ context.Context, username string) (User, error) {
	if u, ok := s.FindUserByUsername(username); ok {
		return u, nil
	}
	return User{}, db.ErrNotFound
}

func (s *MemoryUserStore) GetUserByPhone(_ context.Context, phoneE164 string) (User, error) {
	clean := strings.TrimSpace(phoneE164)
	if clean == "" {
		return User{}, db.ErrNotFound
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if uid, ok := s.usersByPhone[clean]; ok {
		if u, found := s.usersByID[uid]; found {
			return u, nil
		}
	}
	return User{}, db.ErrNotFound
}

func (s *MemoryUserStore) DeleteUserByID(_ context.Context, userID string) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.usersByID[userID]
	if !ok {
		return User{}, db.ErrNotFound
	}
	delete(s.usersByID, userID)
	if u.GoogleSub != "" {
		delete(s.usersBySub, u.GoogleSub)
	}
	if u.Email != "" {
		delete(s.usersByEmail, u.Email)
	}
	if u.Phone != "" {
		delete(s.usersByPhone, u.Phone)
	}
	if u.Username != "" {
		delete(s.usernames, strings.ToLower(u.Username))
	}
	return u, nil
}

func (s *MemoryUserStore) uniqueUsernameLocked(base string) string {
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
