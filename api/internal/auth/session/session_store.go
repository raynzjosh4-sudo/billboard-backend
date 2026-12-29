package session

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"billboard-backent/api/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type SessionStore interface {
	CreateSession(ctx context.Context, userID, deviceID, refreshHash string, expiresAt time.Time) (Session, error)
	CreateSessionWithMeta(ctx context.Context, userID, deviceID, deviceName, ipAddress, refreshHash string, expiresAt time.Time) (Session, error)
	RotateRefreshSession(ctx context.Context, oldHash, newHash string, newExpiresAt time.Time) (Session, error)
	RevokeSessionByHash(ctx context.Context, refreshHash string) error
	ListActiveSessions(ctx context.Context, userID string) ([]Session, error)
	RevokeSessionByID(ctx context.Context, userID, sessionID string) error
	RevokeOtherSessions(ctx context.Context, userID, keepSessionID string) (int, error)
	TouchSession(ctx context.Context, sessionID, ipAddress string) error
}

type PostgresSessionStore struct {
	pool *pgxpool.Pool
}

func NewPostgresSessionStore(pool *pgxpool.Pool) *PostgresSessionStore {
	return &PostgresSessionStore{pool: pool}
}

func (s *PostgresSessionStore) CreateSession(ctx context.Context, userID, deviceID, refreshHash string, expiresAt time.Time) (Session, error) {
	return s.CreateSessionWithMeta(ctx, userID, deviceID, "", "", refreshHash, expiresAt)
}

func (s *PostgresSessionStore) CreateSessionWithMeta(ctx context.Context, userID, deviceID, deviceName, ipAddress, refreshHash string, expiresAt time.Time) (Session, error) {
	var sess Session
	err := s.pool.QueryRow(ctx, `
		INSERT INTO sessions (user_id, device_id, device_name, ip_address, refresh_token_hash, expires_at, last_seen_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW())
		RETURNING id, user_id, device_id, COALESCE(device_name,''), COALESCE(ip_address,''),
		          refresh_token_hash, COALESCE(last_seen_at, created_at), expires_at, revoked_at, created_at
	`, userID, deviceID, deviceName, ipAddress, refreshHash, expiresAt).Scan(
		&sess.ID, &sess.UserID, &sess.DeviceID, &sess.DeviceName, &sess.IPAddress,
		&sess.RefreshTokenHash, &sess.LastSeenAt, &sess.ExpiresAt, &sess.RevokedAt, &sess.CreatedAt,
	)
	return sess, err
}

func (s *PostgresSessionStore) RotateRefreshSession(ctx context.Context, oldHash, newHash string, newExpiresAt time.Time) (Session, error) {
	var sess Session
	err := s.pool.QueryRow(ctx, `
		UPDATE sessions
		SET refresh_token_hash = $2, expires_at = $3, last_seen_at = NOW()
		WHERE refresh_token_hash = $1 AND revoked_at IS NULL AND expires_at > NOW()
		RETURNING id, user_id, device_id, COALESCE(device_name,''), COALESCE(ip_address,''),
		          refresh_token_hash, COALESCE(last_seen_at, created_at), expires_at, revoked_at, created_at
	`, oldHash, newHash, newExpiresAt).Scan(
		&sess.ID, &sess.UserID, &sess.DeviceID, &sess.DeviceName, &sess.IPAddress,
		&sess.RefreshTokenHash, &sess.LastSeenAt, &sess.ExpiresAt, &sess.RevokedAt, &sess.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, db.ErrInvalidToken
	}
	return sess, err
}

func (s *PostgresSessionStore) RevokeSessionByHash(ctx context.Context, refreshHash string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE sessions SET revoked_at = NOW()
		WHERE refresh_token_hash = $1 AND revoked_at IS NULL
	`, refreshHash)
	return err
}

func (s *PostgresSessionStore) ListActiveSessions(ctx context.Context, userID string) ([]Session, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, device_id, COALESCE(device_name,''), COALESCE(ip_address,''),
		       refresh_token_hash, COALESCE(last_seen_at, created_at), expires_at, revoked_at, created_at
		FROM sessions
		WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > NOW()
		ORDER BY last_seen_at DESC, created_at DESC
		LIMIT 30
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Session, 0)
	for rows.Next() {
		var sess Session
		if err := rows.Scan(
			&sess.ID, &sess.UserID, &sess.DeviceID, &sess.DeviceName, &sess.IPAddress,
			&sess.RefreshTokenHash, &sess.LastSeenAt, &sess.ExpiresAt, &sess.RevokedAt, &sess.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

func (s *PostgresSessionStore) RevokeSessionByID(ctx context.Context, userID, sessionID string) error {
	if _, err := uuid.Parse(sessionID); err != nil {
		return db.ErrNotFound
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE sessions SET revoked_at = NOW()
		WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL
	`, sessionID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return db.ErrNotFound
	}
	return nil
}

func (s *PostgresSessionStore) RevokeOtherSessions(ctx context.Context, userID, keepSessionID string) (int, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE sessions SET revoked_at = NOW()
		WHERE user_id = $1 AND id::text <> $2 AND revoked_at IS NULL
	`, userID, keepSessionID)
	return int(tag.RowsAffected()), err
}

func (s *PostgresSessionStore) TouchSession(ctx context.Context, sessionID, ipAddress string) error {
	if _, err := uuid.Parse(sessionID); err != nil {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE sessions
		SET last_seen_at = NOW(),
		    ip_address = CASE WHEN $2 <> '' THEN $2 ELSE ip_address END
		WHERE id = $1 AND revoked_at IS NULL
		  AND (last_seen_at IS NULL OR last_seen_at < NOW() - INTERVAL '45 seconds')
	`, sessionID, ipAddress)
	return err
}

type MemorySessionStore struct {
	mu           sync.Mutex
	sessionsByID map[string]Session
	sessionHash  map[string]string
}

func NewMemorySessionStore() *MemorySessionStore {
	return &MemorySessionStore{
		sessionsByID: make(map[string]Session),
		sessionHash:  make(map[string]string),
	}
}

func (s *MemorySessionStore) CreateSession(ctx context.Context, userID, deviceID, refreshHash string, expiresAt time.Time) (Session, error) {
	return s.CreateSessionWithMeta(ctx, userID, deviceID, "", "", refreshHash, expiresAt)
}

func (s *MemorySessionStore) CreateSessionWithMeta(_ context.Context, userID, deviceID, deviceName, ipAddress, refreshHash string, expiresAt time.Time) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	sess := Session{
		ID:               uuid.NewString(),
		UserID:           userID,
		DeviceID:         deviceID,
		DeviceName:       deviceName,
		IPAddress:        ipAddress,
		RefreshTokenHash: refreshHash,
		LastSeenAt:       now,
		ExpiresAt:        expiresAt,
		CreatedAt:        now,
	}
	s.sessionsByID[sess.ID] = sess
	s.sessionHash[refreshHash] = sess.ID
	return sess, nil
}

func (s *MemorySessionStore) RotateRefreshSession(_ context.Context, oldHash, newHash string, newExpiresAt time.Time) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sessID, ok := s.sessionHash[oldHash]
	if !ok {
		return Session{}, db.ErrInvalidToken
	}
	sess := s.sessionsByID[sessID]
	if sess.RevokedAt != nil || time.Now().UTC().After(sess.ExpiresAt) {
		return Session{}, db.ErrInvalidToken
	}
	delete(s.sessionHash, oldHash)
	sess.RefreshTokenHash = newHash
	sess.ExpiresAt = newExpiresAt
	sess.LastSeenAt = time.Now().UTC()
	s.sessionsByID[sess.ID] = sess
	s.sessionHash[newHash] = sess.ID
	return sess, nil
}

func (s *MemorySessionStore) RevokeSessionByHash(_ context.Context, refreshHash string) error {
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

func (s *MemorySessionStore) ListActiveSessions(_ context.Context, userID string) ([]Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	out := make([]Session, 0)
	for _, sess := range s.sessionsByID {
		if sess.UserID == userID && sess.RevokedAt == nil && now.Before(sess.ExpiresAt) {
			out = append(out, sess)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeenAt.After(out[j].LastSeenAt) })
	return out, nil
}

func (s *MemorySessionStore) RevokeSessionByID(_ context.Context, userID, sessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessionsByID[sessionID]
	if !ok || sess.UserID != userID || sess.RevokedAt != nil {
		return db.ErrNotFound
	}
	now := time.Now().UTC()
	sess.RevokedAt = &now
	s.sessionsByID[sessionID] = sess
	delete(s.sessionHash, sess.RefreshTokenHash)
	return nil
}

func (s *MemorySessionStore) RevokeOtherSessions(_ context.Context, userID, keepSessionID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	count := 0
	for id, sess := range s.sessionsByID {
		if sess.UserID == userID && id != keepSessionID && sess.RevokedAt == nil {
			sess.RevokedAt = &now
			s.sessionsByID[id] = sess
			delete(s.sessionHash, sess.RefreshTokenHash)
			count++
		}
	}
	return count, nil
}

func (s *MemorySessionStore) TouchSession(_ context.Context, sessionID, ipAddress string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess, ok := s.sessionsByID[sessionID]; ok {
		sess.LastSeenAt = time.Now().UTC()
		if ipAddress != "" {
			sess.IPAddress = ipAddress
		}
		s.sessionsByID[sessionID] = sess
	}
	return nil
}
