package store

import (
	"context"
	"errors"

	"billboard-backent/api/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func (s *PostgresStore) UpdateUserCountry(ctx context.Context, userID, countryCode string) (model.User, error) {
	return s.execUserUpdate(ctx, `
		UPDATE users SET country_code = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING id, COALESCE(google_sub,''), COALESCE(email,''), COALESCE(phone,''),
		          username, display_name, bio, country_code, location_label, avatar_url,
		          is_public, created_at, updated_at
	`, userID, countryCode)
}

func (s *PostgresStore) UpdateUserDisplayName(ctx context.Context, userID, displayName string) (model.User, error) {
	return s.execUserUpdate(ctx, `
		UPDATE users SET display_name = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING id, COALESCE(google_sub,''), COALESCE(email,''), COALESCE(phone,''),
		          username, display_name, bio, country_code, location_label, avatar_url,
		          is_public, created_at, updated_at
	`, userID, displayName)
}

func (s *PostgresStore) UpdateUserUsername(ctx context.Context, userID, username string) (model.User, error) {
	return s.execUserUpdate(ctx, `
		UPDATE users SET username = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING id, COALESCE(google_sub,''), COALESCE(email,''), COALESCE(phone,''),
		          username, display_name, bio, country_code, location_label, avatar_url,
		          is_public, created_at, updated_at
	`, userID, username)
}

func (s *PostgresStore) UpdateUserBio(ctx context.Context, userID, bio string) (model.User, error) {
	return s.execUserUpdate(ctx, `
		UPDATE users SET bio = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING id, COALESCE(google_sub,''), COALESCE(email,''), COALESCE(phone,''),
		          username, display_name, bio, country_code, location_label, avatar_url,
		          is_public, created_at, updated_at
	`, userID, bio)
}

func (s *PostgresStore) UpdateUserLocation(ctx context.Context, userID, locationLabel string) (model.User, error) {
	return s.execUserUpdate(ctx, `
		UPDATE users SET location_label = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING id, COALESCE(google_sub,''), COALESCE(email,''), COALESCE(phone,''),
		          username, display_name, bio, country_code, location_label, avatar_url,
		          is_public, created_at, updated_at
	`, userID, locationLabel)
}

func (s *PostgresStore) UpdateUserAvatar(ctx context.Context, userID, avatarURL string) (model.User, error) {
	return s.execUserUpdate(ctx, `
		UPDATE users SET avatar_url = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING id, COALESCE(google_sub,''), COALESCE(email,''), COALESCE(phone,''),
		          username, display_name, bio, country_code, location_label, avatar_url,
		          is_public, created_at, updated_at
	`, userID, avatarURL)
}

func (s *PostgresStore) execUserUpdate(ctx context.Context, query, userID, value string) (model.User, error) {
	var u model.User
	err := s.pool.QueryRow(ctx, query, userID, value).Scan(
		&u.ID, &u.GoogleSub, &u.Email, &u.Phone,
		&u.Username, &u.DisplayName, &u.Bio, &u.CountryCode, &u.LocationLabel, &u.AvatarURL,
		&u.IsPublic, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return model.User{}, ErrNotFound
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return model.User{}, ErrUsernameTaken
		}
		return model.User{}, err
	}
	return u, nil
}
