package agents

import (
	"context"
	"log/slog"
	"time"

	statusmodel "billboard-backent/api/internal/status/model"
)

// AgentHooks coordinates real-user triggers into the simulation engine asynchronously
// so onboarding, commenting, posting, and Bell chats stay low-latency.
type AgentHooks struct {
	store    AgentStore
	statuses statusmodel.StatusStore
	logger   *slog.Logger
}

func NewAgentHooks(store AgentStore, statuses statusmodel.StatusStore, logger *slog.Logger) *AgentHooks {
	return &AgentHooks{store: store, statuses: statuses, logger: logger}
}

func (h *AgentHooks) HandleRealUserOnboardedAsync() {
	if h == nil || h.store == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if stats, err := h.store.SyncAgentPool(ctx); err != nil && h.logger != nil {
			h.logger.Warn("sync_agent_pool_on_signup_failed", "err", err)
		} else if h.logger != nil {
			h.logger.Info("agent_pool_scaled_on_signup", "real_users", stats.RealUsers, "active_agents", stats.ActiveAgents)
		}
	}()
}

// HandleStatusCreatedAsync schedules at most 1-2 comments and 2 reactions from active bots
// when a real user publishes a status so new signups never feel ignored.
func (h *AgentHooks) HandleStatusCreatedAsync(authorID, statusID, caption string) {
	if h == nil || h.store == nil || authorID == "" || statusID == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		h.ScheduleRealStatusBoost(ctx, authorID, statusID, caption)
	}()
}

func (h *AgentHooks) ScheduleRealStatusBoost(ctx context.Context, authorID, statusID, caption string) {
	isAgent, _ := h.store.IsAgentUser(ctx, authorID)
	if isAgent {
		return
	}
	botComments, _ := h.store.CountRecentBotCommentsOnStatus(ctx, statusID)
	if botComments >= 2 {
		return
	}
	now := time.Now().UTC()
	eatHour := now.In(eatLocation).Hour()

	chatters, _ := h.store.PickDueAgentsForPlanning(ctx, TierChatter, eatHour, 30*time.Minute, 2-botComments)
	for _, bot := range chatters {
		_ = h.store.EnqueueJob(ctx, EnqueueJobInput{
			JobType:        JobCommentStatus,
			ActorID:        bot.UserID,
			TargetUserID:   &authorID,
			TargetStatusID: &statusID,
			SeedNote:       truncateRunes(caption, 160),
			Depth:          0,
			RunAfter:       now.Add(jitterDuration(45*time.Second, 4*time.Minute)),
		})
	}
	reactors, _ := h.store.PickDueAgentsForPlanning(ctx, TierQuiet, eatHour, 30*time.Minute, 2)
	for _, bot := range reactors {
		_ = h.store.EnqueueJob(ctx, EnqueueJobInput{
			JobType:        JobReactView,
			ActorID:        bot.UserID,
			TargetUserID:   &authorID,
			TargetStatusID: &statusID,
			RunAfter:       now.Add(jitterDuration(20*time.Second, 3*time.Minute)),
		})
	}
}

func (h *AgentHooks) HandleCommentCreatedAsync(authorID, statusID, commentID, parentCommentID, body string) {
	if h == nil || h.store == nil || h.statuses == nil || authorID == "" || statusID == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = h.ScheduleRealCommentReply(ctx, authorID, statusID, commentID, parentCommentID, body)
	}()
}

func (h *AgentHooks) ScheduleRealCommentReply(
	ctx context.Context, authorID, statusID, commentID, parentCommentID, body string,
) error {
	authorIsBot, _ := h.store.IsAgentUser(ctx, authorID)
	if authorIsBot {
		return nil
	}
	recentCnt, _ := h.store.CountRecentJobsTargetingFromReal(ctx, authorID, 10*time.Minute)
	if recentCnt >= 4 {
		return nil
	}
	st, err := h.statuses.GetStatusByID(ctx, statusID)
	if err != nil || st.UserID == "" || st.UserID == authorID {
		return nil
	}
	ownerIsBot, _ := h.store.IsAgentUser(ctx, st.UserID)
	if !ownerIsBot {
		return nil
	}
	_ = h.store.TouchRealInteraction(ctx, st.UserID)
	return h.store.EnqueueJob(ctx, EnqueueJobInput{
		JobType:         JobReplyComment,
		ActorID:         st.UserID,
		TargetUserID:    &authorID,
		TargetStatusID:  &statusID,
		TargetCommentID: &commentID,
		SeedNote:        truncateRunes(body, 220),
		Depth:           0,
		RunAfter:        time.Now().UTC().Add(jitterDuration(30*time.Second, 3*time.Minute)),
	})
}

func (h *AgentHooks) HandleBellActivityAsync(senderID, recipientID, bellID, note string) {
	if h == nil || h.store == nil || senderID == "" || recipientID == "" || bellID == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = h.ScheduleRealBellReply(ctx, senderID, recipientID, bellID, note)
	}()
}

func (h *AgentHooks) ScheduleRealBellReply(ctx context.Context, senderID, recipientID, bellID, note string) error {
	senderIsBot, _ := h.store.IsAgentUser(ctx, senderID)
	recipientIsBot, _ := h.store.IsAgentUser(ctx, recipientID)
	if senderIsBot || !recipientIsBot {
		return nil
	}
	_ = h.store.TouchRealInteraction(ctx, recipientID)
	recentCnt, _ := h.store.CountRecentJobsTargetingFromReal(ctx, senderID, 10*time.Minute)
	if recentCnt >= 4 {
		return nil
	}
	return h.store.EnqueueJob(ctx, EnqueueJobInput{
		JobType:      JobReplyBell,
		ActorID:      recipientID,
		TargetUserID: &senderID,
		TargetBellID: bellID,
		SeedNote:     truncateRunes(note, 220),
		Depth:        0,
		RunAfter:     time.Now().UTC().Add(jitterDuration(25*time.Second, 150*time.Second)),
	})
}
