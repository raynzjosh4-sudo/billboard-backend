package agents

import (
	"context"
	"time"
)

type EnqueueJobInput struct {
	JobType         string
	ActorID         string
	TargetUserID    *string
	TargetStatusID  *string
	TargetCommentID *string
	TargetBellID    string
	SeedNote        string
	ThreadID        *string
	Depth           int
	RunAfter        time.Time
}

type AgentStore interface {
	EnsureAgentsSchema(ctx context.Context) error
	GetConfig(ctx context.Context) (AgentConfig, error)
	SyncAgentPool(ctx context.Context) (AgentPoolStats, error)
	ReserveLLMBudget(ctx context.Context) (bool, error)

	EnqueueJob(ctx context.Context, in EnqueueJobInput) error
	ClaimDueJobs(ctx context.Context, limit int) ([]AgentJob, error)
	RescueStaleProcessingJobs(ctx context.Context, olderThan time.Duration) (int, error)
	CompleteJob(ctx context.Context, jobID, status, errMsg string) error
	CountPendingJobsByType(ctx context.Context) (map[string]int, error)

	GetPersona(ctx context.Context, userID string) (AgentPersona, error)
	TouchPersonaAction(ctx context.Context, userID string) error
	TouchRealInteraction(ctx context.Context, botUserID string) error
	PickDueAgentsForPlanning(ctx context.Context, tier string, eatHour int, cooldown time.Duration, limit int) ([]AgentPersona, error)

	PickRecentActiveStatusTarget(ctx context.Context, excludeActorID string, topics []string) (*StatusTargetCandidate, error)
	PickRecentCommentTarget(ctx context.Context, statusID, excludeActorID string) (*CommentTargetCandidate, error)
	PickPeerCreator(ctx context.Context, excludeActorID string, topics []string, preferAgents bool) (*PeerCreatorCandidate, error)
	PickRandomMediaAsset(ctx context.Context, topics []string) (*AgentMediaAsset, error)

	IsAgentUser(ctx context.Context, userID string) (bool, error)
	CountRecentJobsTargetingFromReal(ctx context.Context, realUserID string, window time.Duration) (int, error)
	CountRecentBotCommentsOnStatus(ctx context.Context, statusID string) (int, error)
	RecordAgentViewAndReact(ctx context.Context, actorID, statusID, emoji string) (statusOwnerID string, createdReaction bool, err error)
}
