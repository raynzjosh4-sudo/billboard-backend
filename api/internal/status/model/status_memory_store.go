package statusmodel

import (
	"context"
	"encoding/json"
	"sort"
	"sync"
	"time"

	"billboard-backent/api/internal/platform/db"
	"github.com/google/uuid"
)

type MemoryStatusStore struct {
	mu       sync.RWMutex
	statuses map[string]Status
	idemKeys map[string]string
}

func NewMemoryStatusStore() *MemoryStatusStore {
	return &MemoryStatusStore{
		statuses: make(map[string]Status),
		idemKeys: make(map[string]string),
	}
}

func (s *MemoryStatusStore) CreateStatus(_ context.Context, in CreateStatusInput) (Status, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if in.IdempotencyKey != "" {
		k := in.UserID + "|" + in.IdempotencyKey
		if existingID, ok := s.idemKeys[k]; ok {
			if existing, exists := s.statuses[existingID]; exists && existing.StatusState == StateActive {
				return existing, true, nil
			}
		}
	}

	now := time.Now().UTC()
	meta := in.MetaJSON
	if len(meta) == 0 {
		meta = json.RawMessage(`{}`)
	}
	items := in.MediaItemsJSON
	if len(items) == 0 {
		items = json.RawMessage(`[]`)
	}
	procState := in.ProcessingState
	if procState == "" {
		procState = ProcessingReady
	}
	st := Status{
		ID:              uuid.NewString(),
		UserID:          in.UserID,
		Kind:            in.Kind,
		Caption:         in.Caption,
		MediaURL:        in.MediaURL,
		ThumbURL:        in.ThumbURL,
		HLSURL:          in.HLSURL,
		ProcessingState: procState,
		DominantColor:   in.DominantColor,
		MediaWidth:      in.MediaWidth,
		MediaHeight:     in.MediaHeight,
		DurationMs:      in.DurationMs,
		Audience:        in.Audience,
		PollScope:       in.PollScope,
		LocationLabel:   in.LocationLabel,
		MetaJSON:        meta,
		MediaItemsJSON:  items,
		IdempotencyKey:  in.IdempotencyKey,
		StatusState:     StateActive,
		CanSave:         true,
		AllowSharing:    true,
		CreatedAt:       now,
		ExpiresAt:       in.ExpiresAt,
	}
	s.statuses[st.ID] = st
	if in.IdempotencyKey != "" {
		s.idemKeys[in.UserID+"|"+in.IdempotencyKey] = st.ID
	}
	return st, false, nil
}

func (s *MemoryStatusStore) ListActiveStatusesByUser(
	_ context.Context,
	userID string,
	includeProcessing bool,
	limit int,
) ([]Status, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if limit <= 0 || limit > 100 {
		limit = 50
	}
	now := time.Now().UTC()
	out := make([]Status, 0)
	for _, st := range s.statuses {
		if st.UserID != userID || st.StatusState != StateActive || !st.ExpiresAt.After(now) {
			continue
		}
		if !includeProcessing && st.ProcessingState != ProcessingReady {
			continue
		}
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStatusStore) GetStatusByID(_ context.Context, statusID string) (Status, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	st, ok := s.statuses[statusID]
	if !ok || st.StatusState != StateActive {
		return Status{}, db.ErrNotFound
	}
	return st, nil
}

func (s *MemoryStatusStore) MarkStatusHLSReady(_ context.Context, statusID, hlsURL, thumbURL, processingState string) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	st, ok := s.statuses[statusID]
	if !ok || st.StatusState != StateActive {
		return Status{}, db.ErrNotFound
	}
	if hlsURL != "" {
		st.HLSURL = hlsURL
	}
	if thumbURL != "" {
		st.ThumbURL = thumbURL
	}
	if processingState != "" {
		st.ProcessingState = processingState
	}
	s.statuses[statusID] = st
	return st, nil
}

func (s *MemoryStatusStore) DeleteStatusOwned(_ context.Context, statusID, ownerID string) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	st, ok := s.statuses[statusID]
	if !ok || st.StatusState != StateActive || st.UserID != ownerID {
		return Status{}, db.ErrNotFound
	}
	st.StatusState = StateDeleted
	s.statuses[statusID] = st
	return st, nil
}
