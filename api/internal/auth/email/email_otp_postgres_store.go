package emailauth

import (
	"context"
	"errors"
	"time"

	"billboard-backent/api/internal/platform/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresEmailOTPStore struct {
	pool *pgxpool.Pool
}

func NewPostgresEmailOTPStore(pool *pgxpool.Pool) *PostgresEmailOTPStore {
	return &PostgresEmailOTPStore{pool: pool}
}

func (s *PostgresEmailOTPStore) CreateEmailOTP(ctx context.Context, email, purpose, codeHash string, expiresAt time.Time) (EmailOTPRecord, error) {
	var rec EmailOTPRecord
	err := s.pool.QueryRow(ctx, `
		INSERT INTO email_otp_codes (email, purpose, code_hash, expires_at)
		VALUES ($1, $2, $3, $4)
		RETURNING id, email, purpose, code_hash, attempts, expires_at, consumed_at, created_at
	`, email, purpose, codeHash, expiresAt).Scan(
		&rec.ID, &rec.Email, &rec.Purpose, &rec.CodeHash,
		&rec.Attempts, &rec.ExpiresAt, &rec.ConsumedAt, &rec.CreatedAt,
	)
	return rec, err
}

func (s *PostgresEmailOTPStore) GetLatestActiveEmailOTP(ctx context.Context, email, purpose string) (EmailOTPRecord, error) {
	var rec EmailOTPRecord
	err := s.pool.QueryRow(ctx, `
		SELECT id, email, purpose, code_hash, attempts, expires_at, consumed_at, created_at
		FROM email_otp_codes
		WHERE email = $1 AND purpose = $2 AND consumed_at IS NULL AND expires_at > NOW()
		ORDER BY created_at DESC
		LIMIT 1
	`, email, purpose).Scan(
		&rec.ID, &rec.Email, &rec.Purpose, &rec.CodeHash,
		&rec.Attempts, &rec.ExpiresAt, &rec.ConsumedAt, &rec.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return EmailOTPRecord{}, db.ErrNotFound
	}
	return rec, err
}

func (s *PostgresEmailOTPStore) GetLatestCreatedAt(ctx context.Context, email, purpose string) (time.Time, bool, error) {
	var createdAt time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT created_at FROM email_otp_codes
		WHERE email = $1 AND purpose = $2
		ORDER BY created_at DESC
		LIMIT 1
	`, email, purpose).Scan(&createdAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	return createdAt, true, nil
}

func (s *PostgresEmailOTPStore) IncrementEmailOTPAttempts(ctx context.Context, otpID string) (int, error) {
	var attempts int
	err := s.pool.QueryRow(ctx, `
		UPDATE email_otp_codes
		SET attempts = attempts + 1
		WHERE id = $1
		RETURNING attempts
	`, otpID).Scan(&attempts)
	return attempts, err
}

func (s *PostgresEmailOTPStore) ConsumeEmailOTP(ctx context.Context, otpID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE email_otp_codes SET consumed_at = NOW()
		WHERE id = $1 AND consumed_at IS NULL
	`, otpID)
	return err
}
