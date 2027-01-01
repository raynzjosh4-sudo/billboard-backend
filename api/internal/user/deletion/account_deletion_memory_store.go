package deletion

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
)

type MemoryAccountDeletionStore struct {
	mu       sync.Mutex
	requests []DeletionRequest
}

func NewMemoryAccountDeletionStore() *MemoryAccountDeletionStore {
	return &MemoryAccountDeletionStore{}
}

func (s *MemoryAccountDeletionStore) EnsureSchema(_ context.Context) error {
	return nil
}

func (s *MemoryAccountDeletionStore) CreateDeletionRequest(_ context.Context, req DeletionRequest) (DeletionRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if req.ID == "" {
		req.ID = uuid.NewString()
	}
	if req.CreatedAt.IsZero() {
		req.CreatedAt = time.Now().UTC()
	}
	s.requests = append(s.requests, req)
	return req, nil
}
