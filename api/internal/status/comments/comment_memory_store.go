package statuscomments

import (
	"context"
	"sort"
	"sync"
	"time"

	"billboard-backent/api/internal/platform/db"
	"github.com/google/uuid"
)

type MemoryCommentStore struct {
	mu       sync.RWMutex
	comments map[string][]Comment
	likes    map[string]map[string]bool
	reports  map[string]map[string]bool
}

func NewMemoryCommentStore() *MemoryCommentStore {
	return &MemoryCommentStore{
		comments: map[string][]Comment{},
		likes:    map[string]map[string]bool{},
		reports:  map[string]map[string]bool{},
	}
}

func (s *MemoryCommentStore) ListComments(_ context.Context, viewerID, statusID, sortBy string, limit, offset int) ([]Comment, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if limit <= 0 || limit > 50 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	visible := make([]Comment, 0, len(s.comments[statusID]))
	for _, c := range s.comments[statusID] {
		if s.reports[c.ID][viewerID] {
			continue
		}
		c.IsLiked = s.likes[c.ID][viewerID]
		visible = append(visible, c)
	}

	roots := make([]Comment, 0)
	replies := map[string][]Comment{}
	for _, c := range visible {
		if c.ParentCommentID == "" {
			roots = append(roots, c)
		} else {
			key := c.RootCommentID
			if key == "" {
				key = c.ParentCommentID
			}
			replies[key] = append(replies[key], c)
		}
	}

	sort.SliceStable(roots, func(i, j int) bool {
		if roots[i].IsPinned != roots[j].IsPinned {
			return roots[i].IsPinned
		}
		if sortBy == "top" && roots[i].LikesCount != roots[j].LikesCount {
			return roots[i].LikesCount > roots[j].LikesCount
		}
		return roots[i].CreatedAt.After(roots[j].CreatedAt)
	})

	ordered := make([]Comment, 0, len(visible))
	used := map[string]bool{}
	for _, root := range roots {
		ordered = append(ordered, root)
		used[root.ID] = true
		kids := replies[root.ID]
		sort.SliceStable(kids, func(i, j int) bool { return kids[i].CreatedAt.Before(kids[j].CreatedAt) })
		for _, k := range kids {
			ordered = append(ordered, k)
			used[k.ID] = true
		}
	}
	for _, c := range visible {
		if !used[c.ID] {
			ordered = append(ordered, c)
		}
	}

	total := len(ordered)
	if offset >= total {
		return []Comment{}, total, nil
	}
	end := min(offset+limit, total)
	out := make([]Comment, end-offset)
	copy(out, ordered[offset:end])
	return out, total, nil
}

func (s *MemoryCommentStore) CreateComment(_ context.Context, authorID, statusID, parentCommentID, body string) (Comment, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var rootID, replyName, replyBody string
	if parentCommentID != "" {
		found := false
		for _, existing := range s.comments[statusID] {
			if existing.ID == parentCommentID {
				rootID = existing.RootCommentID
				if rootID == "" {
					rootID = existing.ID
				}
				if existing.AuthorName != "" {
					replyName = existing.AuthorName
				} else {
					replyName = "@" + existing.AuthorUsername
				}
				replyBody = truncateRunes(existing.Body, 120)
				found = true
				break
			}
		}
		if !found {
			return Comment{}, 0, db.ErrNotFound
		}
	}

	c := Comment{
		ID:              uuid.NewString(),
		StatusID:        statusID,
		AuthorID:        authorID,
		AuthorUsername:  "user",
		AuthorName:      "User",
		ParentCommentID: parentCommentID,
		RootCommentID:   rootID,
		ReplyToName:     replyName,
		ReplyToBody:     replyBody,
		Body:            body,
		CreatedAt:       time.Now().UTC(),
	}
	s.comments[statusID] = append(s.comments[statusID], c)
	return c, len(s.comments[statusID]), nil
}

func (s *MemoryCommentStore) EditComment(_ context.Context, authorID, commentID, newBody string) (Comment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for sid, list := range s.comments {
		for i, c := range list {
			if c.ID != commentID {
				continue
			}
			if c.AuthorID != authorID {
				return Comment{}, ErrForbidden
			}
			if time.Since(c.CreatedAt) > EditWindow {
				return Comment{}, ErrEditWindowExpired
			}
			list[i].Body = newBody
			list[i].IsEdited = true
			s.comments[sid] = list
			return list[i], nil
		}
	}
	return Comment{}, db.ErrNotFound
}

func (s *MemoryCommentStore) SetCommentLiked(_ context.Context, userID, commentID string, like bool) (int, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for sid, list := range s.comments {
		for i, c := range list {
			if c.ID != commentID {
				continue
			}
			if s.likes[commentID] == nil {
				s.likes[commentID] = map[string]bool{}
			}
			wasLiked := s.likes[commentID][userID]
			if like && !wasLiked {
				s.likes[commentID][userID] = true
				list[i].LikesCount++
			} else if !like && wasLiked {
				delete(s.likes[commentID], userID)
				if list[i].LikesCount > 0 {
					list[i].LikesCount--
				}
			}
			if list[i].IsCreator && c.AuthorID == userID {
				list[i].LikedByCreator = like
			}
			s.comments[sid] = list
			return list[i].LikesCount, list[i].LikedByCreator, nil
		}
	}
	return 0, false, db.ErrNotFound
}

func (s *MemoryCommentStore) SetCommentPinned(_ context.Context, _ string, commentID string, pin bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for sid, list := range s.comments {
		targetIdx := -1
		for i, c := range list {
			if c.ID == commentID {
				targetIdx = i
				break
			}
		}
		if targetIdx < 0 {
			continue
		}
		if list[targetIdx].ParentCommentID != "" {
			return ErrForbidden
		}
		for i := range list {
			if pin {
				list[i].IsPinned = (i == targetIdx)
			} else if i == targetIdx {
				list[i].IsPinned = false
			}
		}
		s.comments[sid] = list
		return nil
	}
	return db.ErrNotFound
}

func (s *MemoryCommentStore) DeleteComment(_ context.Context, requesterID, commentID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for sid, list := range s.comments {
		found := false
		for _, c := range list {
			if c.ID == commentID {
				if c.AuthorID != requesterID {
					return 0, db.ErrNotFound
				}
				found = true
				break
			}
		}
		if !found {
			continue
		}
		kept := make([]Comment, 0, len(list))
		for _, c := range list {
			if c.ID == commentID || c.ParentCommentID == commentID || c.RootCommentID == commentID {
				delete(s.likes, c.ID)
				delete(s.reports, c.ID)
				continue
			}
			kept = append(kept, c)
		}
		s.comments[sid] = kept
		return len(kept), nil
	}
	return 0, db.ErrNotFound
}

func (s *MemoryCommentStore) ReportComment(_ context.Context, reporterID, commentID, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, list := range s.comments {
		for _, c := range list {
			if c.ID == commentID {
				if s.reports[commentID] == nil {
					s.reports[commentID] = map[string]bool{}
				}
				s.reports[commentID][reporterID] = true
				return nil
			}
		}
	}
	return db.ErrNotFound
}
