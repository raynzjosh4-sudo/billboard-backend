package emailauth

import (
	"context"
	"sync"
	"time"

	"billboard-backent/api/internal/platform/db"
	"github.com/google/uuid"
)

type MemoryEmailOTPStore struct {
	mu      sync.Mutex
	records []EmailOTPRecord
}

func NewMemoryEmailOTPStore() *MemoryEmailOTPStore {
	return &MemoryEmailOTPStore{}
}

func (s *MemoryEmailOTPStore) CreateEmailOTP(_ context.Context, email, purpose, codeHash string, expiresAt time.Time) (EmailOTPRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := EmailOTPRecord{
		ID:        uuid.NewString(),
		Email:     email,
		Purpose:   purpose,
		CodeHash:  codeHash,
		Attempts:  0,
		ExpiresAt: expiresAt,
		CreatedAt: time.Now().UTC(),
	}
	s.records = append(s.records, rec)
	return rec, nil
}

func (s *MemoryEmailOTPStore) GetLatestActiveEmailOTP(_ context.Context, email, purpose string) (EmailOTPRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	for i := len(s.records) - 1; i >= 0; i-- {
		r := s.records[i]
		if r.Email == email && r.Purpose == purpose && r.ConsumedAt == nil && r.ExpiresAt.After(now) {
			return r, nil
		}
	}
	return EmailOTPRecord{}, db.ErrNotFound
}

func (s *MemoryEmailOTPStore) GetLatestCreatedAt(_ context.Context, email, purpose string) (time.Time, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.records) - 1; i >= 0; i-- {
		r := s.records[i]
		if r.Email == email && r.Purpose == purpose {
			return r.CreatedAt, true, nil
		}
	}
	return time.Time{}, false, nil
}

func (s *MemoryEmailOTPStore) IncrementEmailOTPAttempts(_ context.Context, otpID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.records {
		if s.records[i].ID == otpID {
			s.records[i].Attempts++
			return s.records[i].Attempts, nil
		}
	}
	return 0, db.ErrNotFound
}

func (s *MemoryEmailOTPStore) ConsumeEmailOTP(_ context.Context, otpID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	for i := range s.records {
		if s.records[i].ID == otpID {
			s.records[i].ConsumedAt = &now
			return nil
		}
	}
	return db.ErrNotFound
}
