package profile

import (
	"context"
	"errors"

	"billboard-backent/api/internal/platform/db"
	"github.com/jackc/pgx/v5"
)

const userSelectCols = `
	id, COALESCE(google_sub,''), COALESCE(email,''), COALESCE(phone,''),
	username, display_name, bio, country_code, location_label, avatar_url,
	is_public, COALESCE(is_agent, FALSE), COALESCE(default_audience, 'public'),
	COALESCE(allow_comments, TRUE), COALESCE(allow_reactions, TRUE),
	COALESCE(show_location, TRUE), COALESCE(save_audience, 'everyone'), COALESCE(allow_sharing, TRUE), COALESCE(login_alerts_enabled, TRUE),
	created_at, updated_at`

func scanUserRow(scanner interface{ Scan(...any) error }, u *User) error {
	return scanner.Scan(
		&u.ID, &u.GoogleSub, &u.Email, &u.Phone,
		&u.Username, &u.DisplayName, &u.Bio, &u.CountryCode, &u.LocationLabel, &u.AvatarURL,
		&u.IsPublic, &u.IsAgent, &u.DefaultAudience,
		&u.AllowComments, &u.AllowReactions, &u.ShowLocation, &u.SaveAudience, &u.AllowSharing, &u.LoginAlertsEnabled,
		&u.CreatedAt, &u.UpdatedAt,
	)
}

// EnsureSettingsSchema idempotently adds privacy, security, presence, and session columns on startup.
func (s *PostgresUserStore) EnsureSettingsSchema(ctx context.Context) error {
	stmts := []string{
		`ALTER TABLE users
			ADD COLUMN IF NOT EXISTS login_alerts_enabled BOOLEAN NOT NULL DEFAULT TRUE,
			ADD COLUMN IF NOT EXISTS default_audience     TEXT NOT NULL DEFAULT 'public',
			ADD COLUMN IF NOT EXISTS allow_comments       BOOLEAN NOT NULL DEFAULT TRUE,
			ADD COLUMN IF NOT EXISTS allow_reactions      BOOLEAN NOT NULL DEFAULT TRUE,
			ADD COLUMN IF NOT EXISTS show_location        BOOLEAN NOT NULL DEFAULT TRUE,
			ADD COLUMN IF NOT EXISTS save_audience        TEXT NOT NULL DEFAULT 'everyone',
			ADD COLUMN IF NOT EXISTS allow_sharing        BOOLEAN NOT NULL DEFAULT TRUE,
			ADD COLUMN IF NOT EXISTS last_active_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()`,
		`ALTER TABLE sessions
			ADD COLUMN IF NOT EXISTS device_name  TEXT NOT NULL DEFAULT '',
			ADD COLUMN IF NOT EXISTS ip_address   TEXT NOT NULL DEFAULT '',
			ADD COLUMN IF NOT EXISTS last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW()`,
	}
	for _, stmt := range stmts {
		if _, err := s.pool.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func (s *PostgresUserStore) UpdateUserPrivacySettings(ctx context.Context, userID string, in PrivacySettingsInput) (User, error) {
	var u User
	err := scanUserRow(s.pool.QueryRow(ctx, `
		UPDATE users
		SET is_public = $2,
		    default_audience = $3,
		    allow_comments = $4,
		    allow_reactions = $5,
		    show_location = $6,
		    save_audience = CASE WHEN $7 <> '' THEN $7 ELSE save_audience END,
		    allow_sharing = $8,
		    updated_at = NOW()
		WHERE id = $1
		RETURNING `+userSelectCols,
		userID, in.IsPublic, in.DefaultAudience, in.AllowComments, in.AllowReactions, in.ShowLocation, in.SaveAudience, in.AllowSharing,
	), &u)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, db.ErrNotFound
	}
	u.HasGoogle = u.GoogleSub != ""
	return u, err
}

func (s *PostgresUserStore) UpdateLoginAlerts(ctx context.Context, userID string, enabled bool) (User, error) {
	var u User
	err := scanUserRow(s.pool.QueryRow(ctx, `
		UPDATE users
		SET login_alerts_enabled = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING `+userSelectCols, userID, enabled), &u)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, db.ErrNotFound
	}
	u.HasGoogle = u.GoogleSub != ""
	return u, err
}

func (s *PostgresUserStore) TouchUserActivity(ctx context.Context, userID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE users
		SET last_active_at = NOW()
		WHERE id = $1 AND (last_active_at IS NULL OR last_active_at < NOW() - INTERVAL '45 seconds')`,
		userID)
	return err
}
