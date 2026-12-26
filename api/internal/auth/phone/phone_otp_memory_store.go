package phoneauth

import (
	"context"
	"sync"
	"time"

	"billboard-backent/api/internal/platform/db"
	"github.com/google/uuid"
)

type MemoryPhoneOTPStore struct {
	mu      sync.Mutex
	records []PhoneOTPRecord
}

func NewMemoryPhoneOTPStore() *MemoryPhoneOTPStore {
	return &MemoryPhoneOTPStore{}
}

func (s *MemoryPhoneOTPStore) CreatePhoneOTP(_ context.Context, phoneE164, codeHash string, expiresAt time.Time) (PhoneOTPRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := PhoneOTPRecord{
		ID:        uuid.NewString(),
		Phone:     phoneE164,
		CodeHash:  codeHash,
		Attempts:  0,
		ExpiresAt: expiresAt,
		CreatedAt: time.Now().UTC(),
	}
	s.records = append(s.records, rec)
	return rec, nil
}

func (s *MemoryPhoneOTPStore) GetLatestActivePhoneOTP(_ context.Context, phoneE164 string) (PhoneOTPRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	for i := len(s.records) - 1; i >= 0; i-- {
		r := s.records[i]
		if r.Phone == phoneE164 && r.ConsumedAt == nil && r.ExpiresAt.After(now) {
			return r, nil
		}
	}
	return PhoneOTPRecord{}, db.ErrNotFound
}

func (s *MemoryPhoneOTPStore) GetLatestCreatedAt(_ context.Context, phoneE164 string) (time.Time, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.records) - 1; i >= 0; i-- {
		r := s.records[i]
		if r.Phone == phoneE164 {
			return r.CreatedAt, true, nil
		}
	}
	return time.Time{}, false, nil
}

func (s *MemoryPhoneOTPStore) IncrementPhoneOTPAttempts(_ context.Context, otpID string) (int, error) {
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

func (s *MemoryPhoneOTPStore) ConsumePhoneOTP(_ context.Context, otpID string) error {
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
