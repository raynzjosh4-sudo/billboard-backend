package profile

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"billboard-backent/api/internal/platform/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresUserStore struct {
	pool *pgxpool.Pool
}

func NewPostgresUserStore(pool *pgxpool.Pool) *PostgresUserStore {
	return &PostgresUserStore{pool: pool}
}

func (s *PostgresUserStore) UpsertGoogleUser(ctx context.Context, id GoogleIdentity) (User, bool, error) {
	var u User
	err := scanUserRow(s.pool.QueryRow(ctx, `
		SELECT `+userSelectCols+`
		FROM users
		WHERE google_sub = $1 OR email = $2
		LIMIT 1
	`, id.Sub, id.Email), &u)
	if err == nil {
		if u.GoogleSub == "" {
			_, _ = s.pool.Exec(ctx, `UPDATE users SET google_sub = $1, updated_at = NOW() WHERE id = $2`, id.Sub, u.ID)
			u.GoogleSub = id.Sub
		}
		u.HasGoogle = u.GoogleSub != ""
		return u, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return User{}, false, err
	}

	username, err := s.findUniqueUsername(ctx, db.DeriveUsernameFromEmail(id.Email))
	if err != nil {
		return User{}, false, err
	}

	err = scanUserRow(s.pool.QueryRow(ctx, `
		INSERT INTO users (google_sub, email, username, display_name, avatar_url)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING `+userSelectCols,
		id.Sub, id.Email, username, id.DisplayName, id.AvatarURL,
	), &u)
	if err != nil {
		return User{}, false, err
	}
	_, _ = s.pool.Exec(ctx, `INSERT INTO notification_prefs (user_id) VALUES ($1) ON CONFLICT DO NOTHING`, u.ID)
	u.HasGoogle = u.GoogleSub != ""
	return u, true, nil
}

func (s *PostgresUserStore) UpsertEmailUser(ctx context.Context, emailAddress, displayName string) (User, bool, error) {
	var u User
	err := scanUserRow(s.pool.QueryRow(ctx, `
		SELECT `+userSelectCols+`
		FROM users
		WHERE email = $1
		LIMIT 1
	`, emailAddress), &u)
	if err == nil {
		u.HasGoogle = u.GoogleSub != ""
		return u, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return User{}, false, err
	}

	username, err := s.findUniqueUsername(ctx, db.DeriveUsernameFromEmail(emailAddress))
	if err != nil {
		return User{}, false, err
	}
	err = scanUserRow(s.pool.QueryRow(ctx, `
		INSERT INTO users (email, username, display_name)
		VALUES ($1, $2, $3)
		RETURNING `+userSelectCols,
		emailAddress, username, displayName,
	), &u)
	if err != nil {
		return User{}, false, err
	}
	_, _ = s.pool.Exec(ctx, `INSERT INTO notification_prefs (user_id) VALUES ($1) ON CONFLICT DO NOTHING`, u.ID)
	return u, true, nil
}

func (s *PostgresUserStore) UpsertPhoneUser(ctx context.Context, phoneE164, countryCode, displayName string) (User, bool, error) {
	var u User
	err := scanUserRow(s.pool.QueryRow(ctx, `
		SELECT `+userSelectCols+`
		FROM users
		WHERE phone = $1
		LIMIT 1
	`, phoneE164), &u)
	if err == nil {
		u.HasGoogle = u.GoogleSub != ""
		return u, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return User{}, false, err
	}

	baseHandle := "user"
	if len(phoneE164) >= 4 {
		baseHandle = "u" + phoneE164[len(phoneE164)-4:]
	}
	username, err := s.findUniqueUsername(ctx, baseHandle)
	if err != nil {
		return User{}, false, err
	}
	err = scanUserRow(s.pool.QueryRow(ctx, `
		INSERT INTO users (phone, username, display_name, country_code)
		VALUES ($1, $2, $3, $4)
		RETURNING `+userSelectCols,
		phoneE164, username, displayName, countryCode,
	), &u)
	if err != nil {
		return User{}, false, err
	}
	_, _ = s.pool.Exec(ctx, `INSERT INTO notification_prefs (user_id) VALUES ($1) ON CONFLICT DO NOTHING`, u.ID)
	return u, true, nil
}

func (s *PostgresUserStore) GetUserByID(ctx context.Context, userID string) (User, error) {
	return s.getUserWhere(ctx, "id = $1", userID)
}

func (s *PostgresUserStore) GetUserByEmail(ctx context.Context, emailAddress string) (User, error) {
	clean := strings.ToLower(strings.TrimSpace(emailAddress))
	if clean == "" {
		return User{}, db.ErrNotFound
	}
	return s.getUserWhere(ctx, "LOWER(email) = $1", clean)
}

func (s *PostgresUserStore) GetUserByUsername(ctx context.Context, username string) (User, error) {
	clean := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(username)), "@")
	if clean == "" {
		return User{}, db.ErrNotFound
	}
	return s.getUserWhere(ctx, "LOWER(username) = $1", clean)
}

func (s *PostgresUserStore) GetUserByPhone(ctx context.Context, phoneE164 string) (User, error) {
	clean := strings.TrimSpace(phoneE164)
	if clean == "" {
		return User{}, db.ErrNotFound
	}
	return s.getUserWhere(ctx, "phone = $1", clean)
}

func (s *PostgresUserStore) DeleteUserByID(ctx context.Context, userID string) (User, error) {
	var u User
	err := scanUserRow(s.pool.QueryRow(ctx, `
		DELETE FROM users
		WHERE id = $1
		RETURNING `+userSelectCols,
		userID,
	), &u)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, db.ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	u.HasGoogle = u.GoogleSub != ""
	return u, nil
}

func (s *PostgresUserStore) getUserWhere(ctx context.Context, condition string, arg any) (User, error) {
	var u User
	err := scanUserRow(s.pool.QueryRow(ctx, `
		SELECT `+userSelectCols+`
		FROM users WHERE `+condition+`
		LIMIT 1
	`, arg), &u)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, db.ErrNotFound
	}
	u.HasGoogle = u.GoogleSub != ""
	return u, err
}

func (s *PostgresUserStore) UpdateUserCountry(ctx context.Context, userID, countryCode string) (User, error) {
	return s.updateSingleColumn(ctx, "country_code", userID, countryCode)
}

func (s *PostgresUserStore) UpdateUserDisplayName(ctx context.Context, userID, displayName string) (User, error) {
	return s.updateSingleColumn(ctx, "display_name", userID, displayName)
}

func (s *PostgresUserStore) UpdateUserUsername(ctx context.Context, userID, username string) (User, error) {
	return s.updateSingleColumn(ctx, "username", userID, username)
}

func (s *PostgresUserStore) UpdateUserBio(ctx context.Context, userID, bio string) (User, error) {
	return s.updateSingleColumn(ctx, "bio", userID, bio)
}

func (s *PostgresUserStore) UpdateUserLocation(ctx context.Context, userID, locationLabel string) (User, error) {
	return s.updateSingleColumn(ctx, "location_label", userID, locationLabel)
}

func (s *PostgresUserStore) UpdateUserAvatar(ctx context.Context, userID, avatarURL string) (User, error) {
	return s.updateSingleColumn(ctx, "avatar_url", userID, avatarURL)
}

func (s *PostgresUserStore) LinkGoogleToUser(ctx context.Context, userID, googleSub, emailAddress string) (User, error) {
	var u User
	err := scanUserRow(s.pool.QueryRow(ctx, `
		UPDATE users
		SET google_sub = $2,
		    email = CASE WHEN COALESCE(email, '') = '' THEN $3 ELSE email END,
		    updated_at = NOW()
		WHERE id = $1
		RETURNING `+userSelectCols,
		userID, googleSub, emailAddress,
	), &u)
	if err != nil {
		return User{}, mapLinkError(err)
	}
	u.HasGoogle = u.GoogleSub != ""
	return u, nil
}

func (s *PostgresUserStore) LinkEmailToUser(ctx context.Context, userID, emailAddress string) (User, error) {
	u, err := s.updateSingleColumn(ctx, "email", userID, emailAddress)
	if errors.Is(err, db.ErrUsernameTaken) {
		return User{}, db.ErrIdentityInUse
	}
	u.HasGoogle = u.GoogleSub != ""
	return u, err
}

func (s *PostgresUserStore) LinkPhoneToUser(ctx context.Context, userID, phoneE164 string) (User, error) {
	u, err := s.updateSingleColumn(ctx, "phone", userID, phoneE164)
	if errors.Is(err, db.ErrUsernameTaken) {
		return User{}, db.ErrIdentityInUse
	}
	u.HasGoogle = u.GoogleSub != ""
	return u, err
}

func mapLinkError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return db.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return db.ErrIdentityInUse
	}
	return err
}

func (s *PostgresUserStore) updateSingleColumn(ctx context.Context, column, userID, value string) (User, error) {
	query := fmt.Sprintf(`
		UPDATE users SET %s = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING %s
	`, column, userSelectCols)

	var u User
	err := scanUserRow(s.pool.QueryRow(ctx, query, userID, value), &u)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, db.ErrNotFound
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return User{}, db.ErrUsernameTaken
		}
		return User{}, err
	}
	u.HasGoogle = u.GoogleSub != ""
	return u, nil
}

func (s *PostgresUserStore) findUniqueUsername(ctx context.Context, base string) (string, error) {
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
