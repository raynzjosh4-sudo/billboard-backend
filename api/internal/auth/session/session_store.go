package session

import (
	"context"
	"errors"
	"sync"
	"time"

	"billboard-backent/api/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type SessionStore interface {
	CreateSession(ctx context.Context, userID, deviceID, refreshHash string, expiresAt time.Time) (Session, error)
	RotateRefreshSession(ctx context.Context, oldHash, newHash string, newExpiresAt time.Time) (Session, error)
	RevokeSessionByHash(ctx context.Context, refreshHash string) error
}

type PostgresSessionStore struct {
	pool *pgxpool.Pool
}

func NewPostgresSessionStore(pool *pgxpool.Pool) *PostgresSessionStore {
	return &PostgresSessionStore{pool: pool}
}

func (s *PostgresSessionStore) CreateSession(ctx context.Context, userID, deviceID, refreshHash string, expiresAt time.Time) (Session, error) {
	var sess Session
	err := s.pool.QueryRow(ctx, `
		INSERT INTO sessions (user_id, device_id, refresh_token_hash, expires_at)
		VALUES ($1, $2, $3, $4)
		RETURNING id, user_id, device_id, refresh_token_hash, expires_at, revoked_at, created_at
	`, userID, deviceID, refreshHash, expiresAt).Scan(
		&sess.ID, &sess.UserID, &sess.DeviceID, &sess.RefreshTokenHash,
		&sess.ExpiresAt, &sess.RevokedAt, &sess.CreatedAt,
	)
	return sess, err
}

func (s *PostgresSessionStore) RotateRefreshSession(ctx context.Context, oldHash, newHash string, newExpiresAt time.Time) (Session, error) {
	var sess Session
	err := s.pool.QueryRow(ctx, `
		UPDATE sessions
		SET refresh_token_hash = $2, expires_at = $3
		WHERE refresh_token_hash = $1 AND revoked_at IS NULL AND expires_at > NOW()
		RETURNING id, user_id, device_id, refresh_token_hash, expires_at, revoked_at, created_at
	`, oldHash, newHash, newExpiresAt).Scan(
		&sess.ID, &sess.UserID, &sess.DeviceID, &sess.RefreshTokenHash,
		&sess.ExpiresAt, &sess.RevokedAt, &sess.CreatedAt,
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

func (s *MemorySessionStore) CreateSession(_ context.Context, userID, deviceID, refreshHash string, expiresAt time.Time) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := Session{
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
