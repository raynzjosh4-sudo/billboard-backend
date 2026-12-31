package social

import (
	"context"
	"slices"
	"strings"
	"sync"

	"billboard-backent/api/internal/platform/counters"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DiscoveredCreator struct {
	ID             string `json:"id"`
	Username       string `json:"username"`
	DisplayName    string `json:"display_name"`
	AvatarURL      string `json:"avatar_url"`
	CountryCode    string `json:"country_code"`
	LocationLabel  string `json:"location_label"`
	IsPublic       bool   `json:"is_public"`
	IsAgent        bool   `json:"is_agent,omitempty"`
	IsFollowing    bool   `json:"is_following"`
	MutualCount    int    `json:"mutual_count"`
	Reason         string `json:"reason"`
	FromContacts   bool   `json:"from_contacts"`
	ActiveStatuses int    `json:"active_statuses"`
}

type PublicProfile struct {
	ID             string `json:"id"`
	Username       string `json:"username"`
	DisplayName    string `json:"display_name"`
	Bio            string `json:"bio"`
	AvatarURL      string `json:"avatar_url"`
	CountryCode    string `json:"country_code"`
	LocationLabel  string `json:"location_label"`
	IsPublic       bool   `json:"is_public"`
	IsAgent        bool   `json:"is_agent,omitempty"`
	IsActive       bool   `json:"is_active"`
	IsFollowing    bool   `json:"is_following"`
	FollowersCount int    `json:"followers_count"`
	FollowingCount int    `json:"following_count"`
	ActiveStatuses int    `json:"active_statuses"`
}

type ContactHashEntry struct {
	Hash string `json:"hash"`
	Kind string `json:"kind"` // phone | email
}

type SocialStore interface {
	FollowUser(ctx context.Context, followerID, followeeID string) error
	UnfollowUser(ctx context.Context, followerID, followeeID string) error
	IsFollowing(ctx context.Context, followerID, followeeID string) (bool, error)
	BlockUser(ctx context.Context, blockerID, blockedID string) error
	UnblockUser(ctx context.Context, blockerID, blockedID string) error
	MuteUser(ctx context.Context, muterID, mutedID string) error
	UnmuteUser(ctx context.Context, muterID, mutedID string) error
	UpdateUserInterests(ctx context.Context, userID string, interests []string) error
	UpdateUserLanguage(ctx context.Context, userID, langCode string) error
	GetUserInterests(ctx context.Context, userID string) ([]string, error)
	ReplaceContactHashes(ctx context.Context, ownerID string, entries []ContactHashEntry) error
	DeleteContactHashes(ctx context.Context, ownerID string) error
	MatchContactUsers(ctx context.Context, ownerID string, hashes []string) ([]DiscoveredCreator, error)
	ListSyncedContactMatches(ctx context.Context, ownerID string) ([]DiscoveredCreator, error)
	DiscoverCreators(ctx context.Context, viewerID, viewerCountry string, limit, offset int) ([]DiscoveredCreator, error)
	ListFollowers(ctx context.Context, viewerID, targetID string, limit, offset int) ([]DiscoveredCreator, error)
	ListFollowing(ctx context.Context, viewerID, targetID string, limit, offset int) ([]DiscoveredCreator, error)
	GetPublicProfile(ctx context.Context, viewerID, targetID string) (PublicProfile, error)
	GetPublicProfileByUsername(ctx context.Context, viewerID, username string) (PublicProfile, error)
	GetAudienceLists(ctx context.Context, ownerID string) (excludedIDs []string, closeFriendIDs []string, err error)
	ReplaceAudienceExclusions(ctx context.Context, ownerID string, excludedIDs []string) error
	ReplaceCloseFriends(ctx context.Context, ownerID string, friendIDs []string) error
}

// MemorySocialStore powers fast local unit tests without Postgres.
type MemorySocialStore struct {
	mu           sync.RWMutex
	follows      map[string]map[string]bool
	blocks       map[string]map[string]bool
	mutes        map[string]map[string]bool
	interests    map[string][]string
	languages    map[string]string
	contacts     map[string][]ContactHashEntry
	exclusions   map[string][]string
	closeFriends map[string][]string
}

func NewMemorySocialStore() *MemorySocialStore {
	return &MemorySocialStore{
		follows:      map[string]map[string]bool{},
		blocks:       map[string]map[string]bool{},
		mutes:        map[string]map[string]bool{},
		interests:    map[string][]string{},
		languages:    map[string]string{},
		contacts:     map[string][]ContactHashEntry{},
		exclusions:   map[string][]string{},
		closeFriends: map[string][]string{},
	}
}

func (s *MemorySocialStore) FollowUser(_ context.Context, followerID, followeeID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.follows[followerID] == nil {
		s.follows[followerID] = map[string]bool{}
	}
	s.follows[followerID][followeeID] = true
	return nil
}

func (s *MemorySocialStore) UnfollowUser(_ context.Context, followerID, followeeID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.follows[followerID], followeeID)
	return nil
}

func (s *MemorySocialStore) IsFollowing(_ context.Context, followerID, followeeID string) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.follows[followerID][followeeID], nil
}

func (s *MemorySocialStore) BlockUser(_ context.Context, blockerID, blockedID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.blocks[blockerID] == nil {
		s.blocks[blockerID] = map[string]bool{}
	}
	s.blocks[blockerID][blockedID] = true
	delete(s.follows[blockerID], blockedID)
	delete(s.follows[blockedID], blockerID)
	return nil
}

func (s *MemorySocialStore) UnblockUser(_ context.Context, blockerID, blockedID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.blocks[blockerID], blockedID)
	return nil
}

func (s *MemorySocialStore) MuteUser(_ context.Context, muterID, mutedID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mutes[muterID] == nil {
		s.mutes[muterID] = map[string]bool{}
	}
	s.mutes[muterID][mutedID] = true
	return nil
}

func (s *MemorySocialStore) UnmuteUser(_ context.Context, muterID, mutedID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.mutes[muterID], mutedID)
	return nil
}

func (s *MemorySocialStore) UpdateUserInterests(_ context.Context, userID string, interests []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.interests[userID] = slices.Clone(interests)
	return nil
}

func (s *MemorySocialStore) UpdateUserLanguage(_ context.Context, userID, langCode string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.languages[userID] = strings.ToLower(strings.TrimSpace(langCode))
	return nil
}

func (s *MemorySocialStore) GetUserInterests(_ context.Context, userID string) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.interests[userID]), nil
}

func (s *MemorySocialStore) ReplaceContactHashes(_ context.Context, ownerID string, entries []ContactHashEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.contacts[ownerID] = slices.Clone(entries)
	return nil
}

func (s *MemorySocialStore) DeleteContactHashes(_ context.Context, ownerID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.contacts, ownerID)
	return nil
}

func (s *MemorySocialStore) MatchContactUsers(_ context.Context, _ string, _ []string) ([]DiscoveredCreator, error) {
	return []DiscoveredCreator{}, nil
}

func (s *MemorySocialStore) ListSyncedContactMatches(_ context.Context, _ string) ([]DiscoveredCreator, error) {
	return []DiscoveredCreator{}, nil
}

func (s *MemorySocialStore) GetAudienceLists(_ context.Context, ownerID string) ([]string, []string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.exclusions[ownerID]), slices.Clone(s.closeFriends[ownerID]), nil
}

func (s *MemorySocialStore) ReplaceAudienceExclusions(_ context.Context, ownerID string, excludedIDs []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.exclusions[ownerID] = slices.Clone(excludedIDs)
	return nil
}

func (s *MemorySocialStore) ReplaceCloseFriends(_ context.Context, ownerID string, friendIDs []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeFriends[ownerID] = slices.Clone(friendIDs)
	return nil
}

func (s *MemorySocialStore) DiscoverCreators(_ context.Context, _ string, _ string, _, _ int) ([]DiscoveredCreator, error) {
	return []DiscoveredCreator{}, nil
}

func (s *MemorySocialStore) ListFollowers(_ context.Context, _, _ string, _, _ int) ([]DiscoveredCreator, error) {
	return []DiscoveredCreator{}, nil
}

func (s *MemorySocialStore) ListFollowing(_ context.Context, _, _ string, _, _ int) ([]DiscoveredCreator, error) {
	return []DiscoveredCreator{}, nil
}

func (s *MemorySocialStore) GetPublicProfile(_ context.Context, _, targetID string) (PublicProfile, error) {
	return PublicProfile{ID: targetID, IsPublic: true}, nil
}

func (s *MemorySocialStore) GetPublicProfileByUsername(_ context.Context, _, _ string) (PublicProfile, error) {
	return PublicProfile{}, pgx.ErrNoRows
}

// PostgresSocialStore implements SocialStore against Supabase / standalone PostgreSQL.
type PostgresSocialStore struct {
	pool    *pgxpool.Pool
	flusher *counters.CounterFlusher
}

func NewPostgresSocialStore(pool *pgxpool.Pool) *PostgresSocialStore {
	return &PostgresSocialStore{pool: pool}
}

func (s *PostgresSocialStore) SetCounterFlusher(flusher *counters.CounterFlusher) {
	s.flusher = flusher
}
