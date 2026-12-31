package statusinteractions

import (
	"context"
	"encoding/json"
	"sort"
	"sync"
	"time"

	statusmodel "billboard-backent/api/internal/status/model"
	"github.com/google/uuid"
)

type PollVoteResult struct {
	StatusID      string `json:"status_id"`
	StickerID     string `json:"sticker_id"`
	SelectedIndex int    `json:"selected_index"`
	Counts        []int  `json:"counts"`
}

type QuestionAnswerRecord struct {
	ID             string    `json:"id"`
	StatusID       string    `json:"status_id"`
	StickerID      string    `json:"sticker_id"`
	AuthorID       string    `json:"author_id"`
	AuthorUsername string    `json:"author_username"`
	AuthorName     string    `json:"author_name"`
	AuthorAvatar   string    `json:"author_avatar_url"`
	Prompt         string    `json:"prompt"`
	Answer         string    `json:"answer"`
	CreatedAt      time.Time `json:"created_at"`
}

type BellPollTally struct {
	PollID          string `json:"poll_id"`
	Counts          []int  `json:"counts"`
	SelectedIndices []int  `json:"selected_indices"`
}

type InteractionStore interface {
	CastPollVote(ctx context.Context, statusID, stickerID, voterID string, optionIndex, optionCount int) (PollVoteResult, error)
	SaveQuestionAnswer(ctx context.Context, statusID, stickerID, authorID, prompt, answer string) (QuestionAnswerRecord, error)
	ListQuestionAnswers(ctx context.Context, statusID, stickerID, viewerID string, isOwner bool, limit, offset int) ([]QuestionAnswerRecord, error)
	HydrateStatusMetas(ctx context.Context, viewerID string, statuses []*statusmodel.Status) error
	ToggleBellPollVote(ctx context.Context, bellID, pollID, voterID string, optionIndex int, allowMulti bool) (BellPollTally, error)
	ListBellPollTallies(ctx context.Context, viewerID string, bellIDs []string) (map[string][]BellPollTally, error)
}

type MemoryInteractionStore struct {
	mu          sync.RWMutex
	pollVotes   map[string]map[string]int            // statusID|stickerID -> voterID -> optionIndex
	pollCounts  map[string]int                       // statusID|stickerID -> optionCount
	qAnswers    map[string][]QuestionAnswerRecord    // statusID|stickerID -> chronological list
	bellVotes   map[string]map[string]map[int]bool   // bellID|pollID -> voterID -> set[optionIndex]
	bellMaxOpts map[string]int                       // bellID|pollID -> maxOptionIndex seen
}

func NewMemoryInteractionStore() *MemoryInteractionStore {
	return &MemoryInteractionStore{
		pollVotes:   map[string]map[string]int{},
		pollCounts:  map[string]int{},
		qAnswers:    map[string][]QuestionAnswerRecord{},
		bellVotes:   map[string]map[string]map[int]bool{},
		bellMaxOpts: map[string]int{},
	}
}

func (s *MemoryInteractionStore) CastPollVote(
	_ context.Context,
	statusID, stickerID, voterID string,
	optionIndex, optionCount int,
) (PollVoteResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := statusID + "|" + stickerID
	voters, ok := s.pollVotes[key]
	if !ok {
		voters = map[string]int{}
		s.pollVotes[key] = voters
	}
	voters[voterID] = optionIndex
	if optionCount > s.pollCounts[key] {
		s.pollCounts[key] = optionCount
	}
	size := max(s.pollCounts[key], optionIndex+1)
	counts := make([]int, size)
	for _, idx := range voters {
		if idx >= 0 && idx < len(counts) {
			counts[idx]++
		}
	}
	return PollVoteResult{
		StatusID:      statusID,
		StickerID:     stickerID,
		SelectedIndex: optionIndex,
		Counts:        counts,
	}, nil
}

func (s *MemoryInteractionStore) SaveQuestionAnswer(
	_ context.Context,
	statusID, stickerID, authorID, prompt, answer string,
) (QuestionAnswerRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec := QuestionAnswerRecord{
		ID:        uuid.NewString(),
		StatusID:  statusID,
		StickerID: stickerID,
		AuthorID:  authorID,
		Prompt:    prompt,
		Answer:    answer,
		CreatedAt: time.Now().UTC(),
	}
	key := statusID + "|" + stickerID
	s.qAnswers[key] = append([]QuestionAnswerRecord{rec}, s.qAnswers[key]...)
	return rec, nil
}

func (s *MemoryInteractionStore) ListQuestionAnswers(
	_ context.Context,
	statusID, stickerID, viewerID string,
	isOwner bool,
	limit, offset int,
) ([]QuestionAnswerRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	all := s.qAnswers[statusID+"|"+stickerID]
	filtered := make([]QuestionAnswerRecord, 0, len(all))
	for _, item := range all {
		if isOwner || item.AuthorID == viewerID {
			filtered = append(filtered, item)
		}
	}
	if offset >= len(filtered) {
		return []QuestionAnswerRecord{}, nil
	}
	end := min(len(filtered), offset+limit)
	return filtered[offset:end], nil
}

func (s *MemoryInteractionStore) HydrateStatusMetas(
	_ context.Context,
	viewerID string,
	statuses []*statusmodel.Status,
) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, st := range statuses {
		if st == nil || len(st.MetaJSON) == 0 {
			continue
		}
		pollCounts := map[string]map[int]int{}
		pollMine := map[string]int{}
		answersMine := map[string]string{}

		prefix := st.ID + "|"
		for k, voters := range s.pollVotes {
			if len(k) > len(prefix) && k[:len(prefix)] == prefix {
				sid := k[len(prefix):]
				cMap := map[int]int{}
				for uid, optIdx := range voters {
					cMap[optIdx]++
					if uid == viewerID {
						pollMine[sid] = optIdx
					}
				}
				pollCounts[sid] = cMap
			}
		}
		for k, items := range s.qAnswers {
			if len(k) > len(prefix) && k[:len(prefix)] == prefix {
				sid := k[len(prefix):]
				for _, item := range items {
					if item.AuthorID == viewerID {
						answersMine[sid] = item.Answer
						break
					}
				}
			}
		}
		if len(pollCounts) > 0 || len(pollMine) > 0 || len(answersMine) > 0 {
			st.MetaJSON = json.RawMessage(HydrateMetaWithMaps(st.MetaJSON, pollCounts, pollMine, answersMine))
		}
	}
	return nil
}

func (s *MemoryInteractionStore) ToggleBellPollVote(
	_ context.Context,
	bellID, pollID, voterID string,
	optionIndex int,
	allowMulti bool,
) (BellPollTally, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := bellID + "|" + pollID
	byVoter, ok := s.bellVotes[key]
	if !ok {
		byVoter = map[string]map[int]bool{}
		s.bellVotes[key] = byVoter
	}
	picked, ok := byVoter[voterID]
	if !ok {
		picked = map[int]bool{}
		byVoter[voterID] = picked
	}
	if allowMulti {
		if picked[optionIndex] {
			delete(picked, optionIndex)
		} else {
			picked[optionIndex] = true
		}
	} else {
		wasSelected := picked[optionIndex]
		for k := range picked {
			delete(picked, k)
		}
		if !wasSelected {
			picked[optionIndex] = true
		}
	}
	if optionIndex+1 > s.bellMaxOpts[key] {
		s.bellMaxOpts[key] = optionIndex + 1
	}
	return buildMemoryBellTally(pollID, byVoter, picked, s.bellMaxOpts[key]), nil
}

func (s *MemoryInteractionStore) ListBellPollTallies(
	_ context.Context,
	viewerID string,
	bellIDs []string,
) (map[string][]BellPollTally, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := map[string][]BellPollTally{}
	wanted := map[string]bool{}
	for _, id := range bellIDs {
		wanted[id] = true
	}
	for k, byVoter := range s.bellVotes {
		for bellID := range wanted {
			prefix := bellID + "|"
			if len(k) > len(prefix) && k[:len(prefix)] == prefix {
				pollID := k[len(prefix):]
				picked := byVoter[viewerID]
				tally := buildMemoryBellTally(pollID, byVoter, picked, s.bellMaxOpts[k])
				out[bellID] = append(out[bellID], tally)
			}
		}
	}
	return out, nil
}

func buildMemoryBellTally(
	pollID string,
	byVoter map[string]map[int]bool,
	viewerPicked map[int]bool,
	minLen int,
) BellPollTally {
	size := minLen
	for _, opts := range byVoter {
		for idx := range opts {
			if idx+1 > size {
				size = idx + 1
			}
		}
	}
	counts := make([]int, size)
	for _, opts := range byVoter {
		for idx := range opts {
			if idx >= 0 && idx < len(counts) {
				counts[idx]++
			}
		}
	}
	selected := make([]int, 0, len(viewerPicked))
	for idx := range viewerPicked {
		selected = append(selected, idx)
	}
	sort.Ints(selected)
	return BellPollTally{
		PollID:          pollID,
		Counts:          counts,
		SelectedIndices: selected,
	}
}
