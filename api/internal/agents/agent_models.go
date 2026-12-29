package agents

import (
	"context"
	"time"
)

const (
	TierCreator = "creator"
	TierChatter = "chatter"
	TierQuiet   = "quiet"

	JobPostStatus    = "post_status"
	JobCommentStatus = "comment_status"
	JobReplyComment  = "reply_comment"
	JobBotBell       = "bot_bell"
	JobReplyBell     = "reply_bell"
	JobReactView     = "react_view"
	JobFollowCreator = "follow_creator"

	JobPending    = "pending"
	JobProcessing = "processing"
	JobDone       = "done"
	JobSkipped    = "skipped"
	JobFailed     = "failed"
)

type AgentConfig struct {
	SimulationEnabled  bool   `json:"simulation_enabled"`
	TargetPopulation   int    `json:"target_population"`
	QuotaMode          string `json:"quota_mode"`
	MaxLLMCallsPerDay  int    `json:"max_llm_calls_per_day"`
	LLMCallsToday      int    `json:"llm_calls_today"`
	MaxBotThreadDepth  int    `json:"max_bot_thread_depth"`
}

type AgentPersona struct {
	UserID                string     `json:"user_id"`
	SlotOrder             int        `json:"slot_order"`
	Username              string     `json:"username"`
	DisplayName           string     `json:"display_name"`
	Bio                   string     `json:"bio"`
	CountryCode           string     `json:"country_code"`
	LocationLabel         string     `json:"location_label"`
	AvatarURL             string     `json:"avatar_url"`
	ActivityTier          string     `json:"activity_tier"`
	Topics                []string   `json:"topics"`
	TonePrompt            string     `json:"tone_prompt"`
	ActiveStartHour       int        `json:"active_start_hour"`
	ActiveEndHour         int        `json:"active_end_hour"`
	IsRetired             bool       `json:"is_retired"`
	LastActionAt          *time.Time `json:"last_action_at,omitempty"`
	LastRealInteractionAt *time.Time `json:"last_real_interaction_at,omitempty"`
}

type AgentJob struct {
	ID              string  `json:"id"`
	JobType         string  `json:"job_type"`
	ActorID         string  `json:"actor_id"`
	TargetUserID    *string `json:"target_user_id,omitempty"`
	TargetStatusID  *string `json:"target_status_id,omitempty"`
	TargetCommentID *string `json:"target_comment_id,omitempty"`
	TargetBellID    string  `json:"target_bell_id,omitempty"`
	SeedNote        string  `json:"seed_note,omitempty"`
	ThreadID        *string `json:"thread_id,omitempty"`
	Depth           int     `json:"depth"`
	Attempts        int     `json:"attempts"`
}

type AgentMediaAsset struct {
	ID            string `json:"id"`
	Topic         string `json:"topic"`
	MediaURL      string `json:"media_url"`
	ThumbURL      string `json:"thumb_url"`
	DominantColor string `json:"dominant_color"`
	MediaWidth    int    `json:"media_width"`
	MediaHeight   int    `json:"media_height"`
	CaptionHint   string `json:"caption_hint"`
}

type StatusTargetCandidate struct {
	StatusID     string
	AuthorID     string
	AuthorName   string
	AuthorIsBot  bool
	Kind         string
	Caption      string
	Topic        string
	Location     string
}

type CommentTargetCandidate struct {
	CommentID   string
	StatusID    string
	AuthorID    string
	AuthorName  string
	Body        string
	StatusTitle string
}

type PeerCreatorCandidate struct {
	UserID      string
	DisplayName string
	Username    string
	Topics      []string
	IsAgent     bool
}

type AgentPoolStats struct {
	RealUsers     int `json:"real_users"`
	ActiveAgents  int `json:"active_agents"`
	RetiredAgents int `json:"retired_agents"`
}

type LLMGenerator interface {
	GenerateText(ctx context.Context, systemPrompt, userPrompt string, maxTokens int) (string, error)
}
