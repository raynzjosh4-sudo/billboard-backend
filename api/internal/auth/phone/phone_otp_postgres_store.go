package phoneauth

import (
	"context"
	"errors"
	"time"

	"billboard-backent/api/internal/platform/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresPhoneOTPStore struct {
	pool *pgxpool.Pool
}

func NewPostgresPhoneOTPStore(pool *pgxpool.Pool) *PostgresPhoneOTPStore {
	return &PostgresPhoneOTPStore{pool: pool}
}

func (s *PostgresPhoneOTPStore) CreatePhoneOTP(ctx context.Context, phoneE164, codeHash string, expiresAt time.Time) (PhoneOTPRecord, error) {
	var rec PhoneOTPRecord
	err := s.pool.QueryRow(ctx, `
		INSERT INTO phone_otp_codes (phone, code_hash, expires_at)
		VALUES ($1, $2, $3)
		RETURNING id, phone, code_hash, attempts, expires_at, consumed_at, created_at
	`, phoneE164, codeHash, expiresAt).Scan(
		&rec.ID, &rec.Phone, &rec.CodeHash,
		&rec.Attempts, &rec.ExpiresAt, &rec.ConsumedAt, &rec.CreatedAt,
	)
	return rec, err
}

func (s *PostgresPhoneOTPStore) GetLatestActivePhoneOTP(ctx context.Context, phoneE164 string) (PhoneOTPRecord, error) {
	var rec PhoneOTPRecord
	err := s.pool.QueryRow(ctx, `
		SELECT id, phone, code_hash, attempts, expires_at, consumed_at, created_at
		FROM phone_otp_codes
		WHERE phone = $1 AND consumed_at IS NULL AND expires_at > NOW()
		ORDER BY created_at DESC
		LIMIT 1
	`, phoneE164).Scan(
		&rec.ID, &rec.Phone, &rec.CodeHash,
		&rec.Attempts, &rec.ExpiresAt, &rec.ConsumedAt, &rec.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return PhoneOTPRecord{}, db.ErrNotFound
	}
	return rec, err
}

func (s *PostgresPhoneOTPStore) GetLatestCreatedAt(ctx context.Context, phoneE164 string) (time.Time, bool, error) {
	var createdAt time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT created_at FROM phone_otp_codes
		WHERE phone = $1
		ORDER BY created_at DESC
		LIMIT 1
	`, phoneE164).Scan(&createdAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	return createdAt, true, nil
}

func (s *PostgresPhoneOTPStore) IncrementPhoneOTPAttempts(ctx context.Context, otpID string) (int, error) {
	var attempts int
	err := s.pool.QueryRow(ctx, `
		UPDATE phone_otp_codes
		SET attempts = attempts + 1
		WHERE id = $1
		RETURNING attempts
	`, otpID).Scan(&attempts)
	return attempts, err
}

func (s *PostgresPhoneOTPStore) ConsumePhoneOTP(ctx context.Context, otpID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE phone_otp_codes SET consumed_at = NOW()
		WHERE id = $1 AND consumed_at IS NULL
	`, otpID)
	return err
}
