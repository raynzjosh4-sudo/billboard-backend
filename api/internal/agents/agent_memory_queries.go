package agents

import (
	"context"
	"strings"
	"time"

	"billboard-backent/api/internal/platform/db"
)

func (m *MemoryAgentStore) GetPersona(_ context.Context, userID string) (AgentPersona, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.personas[userID]
	if !ok {
		return AgentPersona{}, db.ErrNotFound
	}
	return *p, nil
}

func (m *MemoryAgentStore) TouchPersonaAction(_ context.Context, userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.personas[userID]; ok {
		now := time.Now().UTC()
		p.LastActionAt = &now
	}
	return nil
}

func (m *MemoryAgentStore) TouchRealInteraction(_ context.Context, botUserID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.personas[botUserID]; ok {
		now := time.Now().UTC()
		p.LastRealInteractionAt = &now
	}
	return nil
}

func (m *MemoryAgentStore) PickDueAgentsForPlanning(
	_ context.Context, tier string, eatHour int, cooldown time.Duration, limit int,
) ([]AgentPersona, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cutoff := time.Now().UTC().Add(-cooldown)
	hasActiveJob := map[string]bool{}
	for _, j := range m.jobs {
		if j.Status == JobPending || j.Status == JobProcessing {
			hasActiveJob[j.ActorID] = true
		}
	}
	var out []AgentPersona
	for _, p := range m.personas {
		if len(out) >= limit {
			break
		}
		if p.IsRetired || p.ActivityTier != tier || eatHour < p.ActiveStartHour || eatHour > p.ActiveEndHour {
			continue
		}
		if (p.LastActionAt == nil || p.LastActionAt.Before(cutoff)) && !hasActiveJob[p.UserID] {
			out = append(out, *p)
		}
	}
	return out, nil
}

func (m *MemoryAgentStore) PickRecentActiveStatusTarget(
	_ context.Context, excludeActorID string, topics []string,
) (*StatusTargetCandidate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var fallback *StatusTargetCandidate
	for _, st := range m.statuses {
		if st.AuthorID == excludeActorID || m.viewed[st.StatusID+":"+excludeActorID] {
			continue
		}
		cp := st
		if containsTopic(topics, st.Topic) || !st.AuthorIsBot {
			return &cp, nil
		}
		if fallback == nil {
			fallback = &cp
		}
	}
	return fallback, nil
}

func (m *MemoryAgentStore) PickRecentCommentTarget(
	_ context.Context, statusID, excludeActorID string,
) (*CommentTargetCandidate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.comments) - 1; i >= 0; i-- {
		c := m.comments[i]
		if c.StatusID == statusID && c.AuthorID != excludeActorID {
			cp := c
			return &cp, nil
		}
	}
	return nil, nil
}

func (m *MemoryAgentStore) PickPeerCreator(
	_ context.Context, excludeActorID string, topics []string, preferAgents bool,
) (*PeerCreatorCandidate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.personas {
		if p.UserID == excludeActorID || p.IsRetired {
			continue
		}
		if len(topics) == 0 || hasTopicOverlap(p.Topics, topics) {
			return &PeerCreatorCandidate{
				UserID: p.UserID, DisplayName: p.DisplayName, Username: p.Username,
				Topics: p.Topics, IsAgent: true,
			}, nil
		}
	}
	for _, p := range m.personas {
		if p.UserID != excludeActorID && !p.IsRetired {
			return &PeerCreatorCandidate{
				UserID: p.UserID, DisplayName: p.DisplayName, Username: p.Username,
				Topics: p.Topics, IsAgent: true,
			}, nil
		}
	}
	if !preferAgents {
		for uid := range m.realUsers {
			if uid != excludeActorID {
				return &PeerCreatorCandidate{UserID: uid, DisplayName: "Real User", IsAgent: false}, nil
			}
		}
	}
	return nil, nil
}

func (m *MemoryAgentStore) PickRandomMediaAsset(_ context.Context, topics []string) (*AgentMediaAsset, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.media {
		if containsTopic(topics, a.Topic) {
			cp := a
			return &cp, nil
		}
	}
	if len(m.media) > 0 {
		cp := m.media[0]
		return &cp, nil
	}
	return nil, nil
}

func (m *MemoryAgentStore) IsAgentUser(_ context.Context, userID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.realUsers[userID] {
		return false, nil
	}
	_, ok := m.personas[userID]
	return ok, nil
}

func (m *MemoryAgentStore) CountRecentJobsTargetingFromReal(
	_ context.Context, realUserID string, window time.Duration,
) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cutoff := time.Now().UTC().Add(-window)
	cnt := 0
	for _, j := range m.jobs {
		if j.TargetUserID != nil && *j.TargetUserID == realUserID && !j.CreatedAt.Before(cutoff) {
			cnt++
		}
	}
	return cnt, nil
}

func (m *MemoryAgentStore) CountRecentBotCommentsOnStatus(_ context.Context, statusID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cnt := 0
	for _, c := range m.comments {
		if c.StatusID == statusID {
			if _, isBot := m.personas[c.AuthorID]; isBot {
				cnt++
			}
		}
	}
	return cnt, nil
}

func (m *MemoryAgentStore) RecordAgentViewAndReact(
	_ context.Context, actorID, statusID, emoji string,
) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.statuses[statusID]
	if !ok {
		return "", false, db.ErrNotFound
	}
	m.viewed[statusID+":"+actorID] = true
	if st.AuthorID == actorID || strings.TrimSpace(emoji) == "" || m.reacted[statusID+":"+actorID] {
		return st.AuthorID, false, nil
	}
	m.reacted[statusID+":"+actorID] = true
	return st.AuthorID, true, nil
}

func containsTopic(list []string, target string) bool {
	if target == "" {
		return false
	}
	for _, t := range list {
		if strings.EqualFold(t, target) {
			return true
		}
	}
	return false
}

func hasTopicOverlap(a, b []string) bool {
	for _, x := range a {
		if containsTopic(b, x) {
			return true
		}
	}
	return false
}
