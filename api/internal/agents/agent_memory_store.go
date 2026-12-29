package agents

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

type memJobRecord struct {
	AgentJob
	RunAfter  time.Time
	Status    string
	LastError string
	CreatedAt time.Time
}

// MemoryAgentStore is a thread-safe in-memory implementation of AgentStore used for unit and router tests.
type MemoryAgentStore struct {
	mu           sync.Mutex
	cfg          AgentConfig
	budgetDay    string
	realUsers    map[string]bool
	personas     map[string]*AgentPersona
	jobs         []*memJobRecord
	statuses     map[string]StatusTargetCandidate
	comments     []CommentTargetCandidate
	media        []AgentMediaAsset
	viewed       map[string]bool
	reacted      map[string]bool
}

func NewMemoryAgentStore() *MemoryAgentStore {
	return &MemoryAgentStore{
		cfg: AgentConfig{
			SimulationEnabled: true,
			TargetPopulation:  1000,
			QuotaMode:         "total_real",
			MaxLLMCallsPerDay: 800,
			MaxBotThreadDepth: 3,
		},
		budgetDay: time.Now().UTC().Format("2006-01-02"),
		realUsers: map[string]bool{},
		personas:  map[string]*AgentPersona{},
		statuses:  map[string]StatusTargetCandidate{},
		viewed:    map[string]bool{},
		reacted:   map[string]bool{},
	}
}

func (m *MemoryAgentStore) SetConfig(cfg AgentConfig) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cfg = cfg
}

func (m *MemoryAgentStore) RegisterRealUser(userID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.realUsers[userID] = true
}

func (m *MemoryAgentStore) RegisterPersona(p AgentPersona) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := p
	m.personas[p.UserID] = &cp
}

func (m *MemoryAgentStore) RegisterStatus(st StatusTargetCandidate) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.statuses[st.StatusID] = st
}

func (m *MemoryAgentStore) RegisterComment(c CommentTargetCandidate) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.comments = append(m.comments, c)
}

func (m *MemoryAgentStore) AddMediaAsset(a AgentMediaAsset) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.media = append(m.media, a)
}

func (m *MemoryAgentStore) ListJobs() []memJobRecord {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]memJobRecord, len(m.jobs))
	for i, j := range m.jobs {
		out[i] = *j
	}
	return out
}

func (m *MemoryAgentStore) EnsureAgentsSchema(context.Context) error { return nil }

func (m *MemoryAgentStore) GetConfig(context.Context) (AgentConfig, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	today := time.Now().UTC().Format("2006-01-02")
	out := m.cfg
	if m.budgetDay != today {
		out.LLMCallsToday = 0
	}
	return out, nil
}

func (m *MemoryAgentStore) SyncAgentPool(context.Context) (AgentPoolStats, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	realCount := len(m.realUsers)
	quota := max(0, m.cfg.TargetPopulation-realCount)
	list := make([]*AgentPersona, 0, len(m.personas))
	for _, p := range m.personas {
		list = append(list, p)
	}
	cutoff := time.Now().UTC().Add(-48 * time.Hour)
	sort.Slice(list, func(i, j int) bool {
		iKeep := list[i].LastRealInteractionAt != nil && list[i].LastRealInteractionAt.After(cutoff)
		jKeep := list[j].LastRealInteractionAt != nil && list[j].LastRealInteractionAt.After(cutoff)
		if iKeep != jKeep {
			return iKeep
		}
		return list[i].SlotOrder < list[j].SlotOrder
	})
	active, retired := 0, 0
	for idx, p := range list {
		p.IsRetired = (idx + 1) > quota
		if p.IsRetired {
			retired++
		} else {
			active++
		}
	}
	return AgentPoolStats{RealUsers: realCount, ActiveAgents: active, RetiredAgents: retired}, nil
}

func (m *MemoryAgentStore) ReserveLLMBudget(context.Context) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	today := time.Now().UTC().Format("2006-01-02")
	if m.budgetDay != today {
		m.budgetDay = today
		m.cfg.LLMCallsToday = 0
	}
	if !m.cfg.SimulationEnabled || m.cfg.LLMCallsToday >= m.cfg.MaxLLMCallsPerDay {
		return false, nil
	}
	m.cfg.LLMCallsToday++
	return true, nil
}

func (m *MemoryAgentStore) EnqueueJob(_ context.Context, in EnqueueJobInput) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	runAfter := in.RunAfter
	if runAfter.IsZero() {
		runAfter = time.Now().UTC()
	}
	m.jobs = append(m.jobs, &memJobRecord{
		AgentJob: AgentJob{
			ID: uuid.NewString(), JobType: in.JobType, ActorID: in.ActorID,
			TargetUserID: in.TargetUserID, TargetStatusID: in.TargetStatusID,
			TargetCommentID: in.TargetCommentID, TargetBellID: in.TargetBellID,
			SeedNote: in.SeedNote, ThreadID: in.ThreadID, Depth: in.Depth,
		},
		RunAfter: runAfter.UTC(), Status: JobPending, CreatedAt: time.Now().UTC(),
	})
	return nil
}

func (m *MemoryAgentStore) ClaimDueJobs(_ context.Context, limit int) ([]AgentJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if limit <= 0 {
		limit = 12
	}
	now := time.Now().UTC()
	recentCutoff := now.Add(-48 * time.Hour)
	var out []AgentJob
	for _, j := range m.jobs {
		if len(out) >= limit {
			break
		}
		p := m.personas[j.ActorID]
		if j.Status != JobPending || j.RunAfter.After(now) || p == nil {
			continue
		}
		allowRetired := (j.JobType == JobReplyBell || j.JobType == JobReplyComment) &&
			p.LastRealInteractionAt != nil && p.LastRealInteractionAt.After(recentCutoff)
		if p.IsRetired && !allowRetired {
			continue
		}
		j.Status = JobProcessing
		j.Attempts++
		out = append(out, j.AgentJob)
	}
	return out, nil
}

func (m *MemoryAgentStore) RescueStaleProcessingJobs(_ context.Context, olderThan time.Duration) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cutoff := time.Now().UTC().Add(-olderThan)
	rescued := 0
	for _, j := range m.jobs {
		if j.Status == JobProcessing && j.CreatedAt.Before(cutoff) {
			if j.Attempts >= 3 {
				j.Status = JobFailed
				j.LastError = "stale processing timeout"
			} else {
				j.Status = JobPending
			}
			rescued++
		}
	}
	return rescued, nil
}

func (m *MemoryAgentStore) CompleteJob(_ context.Context, jobID, status, errMsg string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.ID == jobID {
			j.Status = status
			j.LastError = errMsg
			break
		}
	}
	return nil
}

func (m *MemoryAgentStore) CountPendingJobsByType(context.Context) (map[string]int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	counts := map[string]int{}
	for _, j := range m.jobs {
		if j.Status == JobPending || j.Status == JobProcessing {
			counts[j.JobType]++
		}
	}
	return counts, nil
}
