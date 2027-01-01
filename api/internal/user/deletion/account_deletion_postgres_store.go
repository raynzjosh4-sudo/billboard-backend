package deletion

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresAccountDeletionStore struct {
	pool *pgxpool.Pool
}

func NewPostgresAccountDeletionStore(pool *pgxpool.Pool) *PostgresAccountDeletionStore {
	return &PostgresAccountDeletionStore{pool: pool}
}

func (s *PostgresAccountDeletionStore) EnsureSchema(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS public.account_deletion_requests (
			id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			reference_code  TEXT UNIQUE NOT NULL,
			matched_user_id UUID,
			identifier_hash TEXT NOT NULL DEFAULT '',
			identifier_mask TEXT NOT NULL DEFAULT '',
			identifier_type TEXT NOT NULL DEFAULT 'email',
			contact_email   TEXT NOT NULL DEFAULT '',
			reason          TEXT NOT NULL DEFAULT '',
			method          TEXT NOT NULL DEFAULT 'web_email_otp',
			status          TEXT NOT NULL DEFAULT 'pending_verification',
			verified_at     TIMESTAMPTZ,
			completed_at    TIMESTAMPTZ,
			created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_account_deletion_ref ON public.account_deletion_requests (reference_code)`,
		`ALTER TABLE public.account_deletion_requests ENABLE ROW LEVEL SECURITY`,
	}
	for _, stmt := range stmts {
		if _, err := s.pool.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func (s *PostgresAccountDeletionStore) CreateDeletionRequest(ctx context.Context, req DeletionRequest) (DeletionRequest, error) {
	var matchedID any
	if req.MatchedUserID != "" {
		matchedID = req.MatchedUserID
	}
	var saved DeletionRequest
	err := s.pool.QueryRow(ctx, `
		INSERT INTO public.account_deletion_requests (
			reference_code, matched_user_id, identifier_hash, identifier_mask,
			identifier_type, contact_email, reason, method, status, verified_at, completed_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		RETURNING id, reference_code, identifier_mask, identifier_type, reason, method, status, verified_at, completed_at, created_at
	`,
		req.ReferenceCode, matchedID, req.IdentifierHash, req.IdentifierMask,
		req.IdentifierType, req.ContactEmail, req.Reason, req.Method, req.Status, req.VerifiedAt, req.CompletedAt,
	).Scan(
		&saved.ID, &saved.ReferenceCode, &saved.IdentifierMask, &saved.IdentifierType,
		&saved.Reason, &saved.Method, &saved.Status, &saved.VerifiedAt, &saved.CompletedAt, &saved.CreatedAt,
	)
	if err != nil {
		return DeletionRequest{}, err
	}
	saved.MatchedUserID = req.MatchedUserID
	saved.IdentifierHash = req.IdentifierHash
	saved.ContactEmail = req.ContactEmail
	return saved, nil
}
