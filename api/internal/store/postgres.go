package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"billboard-backent/api/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore talks to Supabase PostgreSQL (or standalone PostgreSQL at 10k+ users)
// via standard pgx/v5 wire protocol — zero vendor lock-in.
type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(ctx context.Context, databaseURL string) (*PostgresStore, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &PostgresStore{pool: pool}, nil
}

func (s *PostgresStore) Close() { s.pool.Close() }

func (s *PostgresStore) UpsertGoogleUser(ctx context.Context, id model.GoogleIdentity) (model.User, bool, error) {
	var u model.User
	err := s.pool.QueryRow(ctx, `
		SELECT id, COALESCE(google_sub,''), COALESCE(email,''), COALESCE(phone,''),
		       username, display_name, bio, country_code, location_label, avatar_url,
		       is_public, created_at, updated_at
		FROM users
		WHERE google_sub = $1 OR email = $2
		LIMIT 1
	`, id.Sub, id.Email).Scan(
		&u.ID, &u.GoogleSub, &u.Email, &u.Phone,
		&u.Username, &u.DisplayName, &u.Bio, &u.CountryCode, &u.LocationLabel, &u.AvatarURL,
		&u.IsPublic, &u.CreatedAt, &u.UpdatedAt,
	)
	if err == nil {
		if u.GoogleSub == "" {
			_, _ = s.pool.Exec(ctx, `UPDATE users SET google_sub = $1, updated_at = NOW() WHERE id = $2`, id.Sub, u.ID)
			u.GoogleSub = id.Sub
		}
		return u, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return model.User{}, false, err
	}

	username, err := s.findUniqueUsername(ctx, baseUsernameFromEmail(id.Email))
	if err != nil {
		return model.User{}, false, err
	}

	err = s.pool.QueryRow(ctx, `
		INSERT INTO users (google_sub, email, username, display_name, avatar_url)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, COALESCE(google_sub,''), COALESCE(email,''), COALESCE(phone,''),
		          username, display_name, bio, country_code, location_label, avatar_url,
		          is_public, created_at, updated_at
	`, id.Sub, id.Email, username, id.DisplayName, id.AvatarURL).Scan(
		&u.ID, &u.GoogleSub, &u.Email, &u.Phone,
		&u.Username, &u.DisplayName, &u.Bio, &u.CountryCode, &u.LocationLabel, &u.AvatarURL,
		&u.IsPublic, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return model.User{}, false, err
	}
	_, _ = s.pool.Exec(ctx, `INSERT INTO notification_prefs (user_id) VALUES ($1) ON CONFLICT DO NOTHING`, u.ID)
	return u, true, nil
}

func (s *PostgresStore) GetUserByID(ctx context.Context, userID string) (model.User, error) {
	var u model.User
	err := s.pool.QueryRow(ctx, `
		SELECT id, COALESCE(google_sub,''), COALESCE(email,''), COALESCE(phone,''),
		       username, display_name, bio, country_code, location_label, avatar_url,
		       is_public, created_at, updated_at
		FROM users WHERE id = $1
	`, userID).Scan(
		&u.ID, &u.GoogleSub, &u.Email, &u.Phone,
		&u.Username, &u.DisplayName, &u.Bio, &u.CountryCode, &u.LocationLabel, &u.AvatarURL,
		&u.IsPublic, &u.CreatedAt, &u.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.User{}, ErrNotFound
	}
	return u, err
}

func (s *PostgresStore) CreateSession(ctx context.Context, userID, deviceID, refreshHash string, expiresAt time.Time) (model.Session, error) {
	var sess model.Session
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

func (s *PostgresStore) RotateSession(ctx context.Context, oldHash, newHash string, newExpiresAt time.Time) (model.Session, model.User, error) {
	var sess model.Session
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
		return model.Session{}, model.User{}, ErrInvalidToken
	}
	if err != nil {
		return model.Session{}, model.User{}, err
	}
	user, err := s.GetUserByID(ctx, sess.UserID)
	return sess, user, err
}

func (s *PostgresStore) RevokeSessionByHash(ctx context.Context, refreshHash string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE sessions SET revoked_at = NOW()
		WHERE refresh_token_hash = $1 AND revoked_at IS NULL
	`, refreshHash)
	return err
}

func (s *PostgresStore) findUniqueUsername(ctx context.Context, base string) (string, error) {
	for i := 0; i < 100; i++ {
		candidate := base
		if i > 0 {
			candidate = fmt.Sprintf("%s%d", base, i)
		}
		var exists bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE username = $1)`, candidate).Scan(&exists); err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
	}
	return fmt.Sprintf("%s.%d", base, time.Now().Unix()%10000), nil
}
