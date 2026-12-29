package agents

import (
	"crypto/subtle"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"billboard-backent/api/internal/platform/httpkit"
)

type AgentTickHandler struct {
	store          AgentStore
	planner        *Planner
	executor       *Executor
	internalSecret string

	syncMu       sync.Mutex
	lastPoolSync time.Time
}

func NewAgentTickHandler(store AgentStore, executor *Executor, internalSecret string) *AgentTickHandler {
	return &AgentTickHandler{
		store:          store,
		planner:        NewPlanner(store),
		executor:       executor,
		internalSecret: strings.TrimSpace(internalSecret),
	}
}

func (h *AgentTickHandler) HandleTick(w http.ResponseWriter, r *http.Request) {
	if !h.authorizeInternalCaller(r) {
		httpkit.WriteError(w, http.StatusUnauthorized, "unauthorized", "Invalid internal scheduler credential")
		return
	}
	ctx := r.Context()
	cfg, err := h.store.GetConfig(ctx)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "agent_config_error", "Could not load agent config")
		return
	}

	var poolStats *AgentPoolStats
	forceSync := r.URL.Query().Get("sync") == "true"
	if forceSync || h.shouldSyncPool() {
		if st, sErr := h.store.SyncAgentPool(ctx); sErr == nil {
			poolStats = &st
			h.markPoolSynced()
		}
	}

	rescued, _ := h.store.RescueStaleProcessingJobs(ctx, 5*time.Minute)
	planned, _ := h.planner.PlanDueActivities(ctx, cfg)

	limit := 15
	if rawLim := strings.TrimSpace(r.URL.Query().Get("limit")); rawLim != "" {
		if n, err := strconv.Atoi(rawLim); err == nil && n > 0 && n <= 40 {
			limit = n
		}
	}

	jobs, err := h.store.ClaimDueJobs(ctx, limit)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "agent_claim_error", "Could not claim agent jobs")
		return
	}

	var doneCount, skippedCount, failedCount atomic.Int32
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup
	for _, job := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(jb AgentJob) {
			defer wg.Done()
			defer func() { <-sem }()
			switch h.executor.ExecuteJob(ctx, cfg, jb) {
			case JobDone:
				doneCount.Add(1)
			case JobSkipped:
				skippedCount.Add(1)
			default:
				failedCount.Add(1)
			}
		}(job)
	}
	wg.Wait()

	cfgAfter, _ := h.store.GetConfig(ctx)
	resp := map[string]any{
		"ok":                   true,
		"simulation_enabled":   cfgAfter.SimulationEnabled,
		"planned":              planned,
		"rescued":              rescued,
		"claimed":              len(jobs),
		"executed":             doneCount.Load(),
		"skipped":              skippedCount.Load(),
		"failed":               failedCount.Load(),
		"llm_calls_today":      cfgAfter.LLMCallsToday,
		"max_llm_calls_per_day": cfgAfter.MaxLLMCallsPerDay,
	}
	if poolStats != nil {
		resp["pool"] = poolStats
	}
	httpkit.WriteJSON(w, http.StatusOK, resp)
}

func (h *AgentTickHandler) authorizeInternalCaller(r *http.Request) bool {
	if h.internalSecret == "" {
		return false
	}
	provided := strings.TrimSpace(r.Header.Get("X-Internal-Secret"))
	if provided == "" {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
			provided = strings.TrimSpace(auth[7:])
		}
	}
	if provided == "" || len(provided) != len(h.internalSecret) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(h.internalSecret)) == 1
}

func (h *AgentTickHandler) shouldSyncPool() bool {
	h.syncMu.Lock()
	defer h.syncMu.Unlock()
	return h.lastPoolSync.IsZero() || time.Since(h.lastPoolSync) >= 15*time.Minute
}

func (h *AgentTickHandler) markPoolSynced() {
	h.syncMu.Lock()
	defer h.syncMu.Unlock()
	h.lastPoolSync = time.Now().UTC()
}
