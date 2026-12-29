package agents

import (
	"context"
	"errors"
	"strings"
	"time"

	"billboard-backent/api/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresAgentStore struct {
	pool *pgxpool.Pool
}

func NewPostgresAgentStore(pool *pgxpool.Pool) *PostgresAgentStore {
	return &PostgresAgentStore{pool: pool}
}

// EnsureAgentsSchema idempotently provisions simulation columns, tables, and sync_agent_pool() on startup.
func (s *PostgresAgentStore) EnsureAgentsSchema(ctx context.Context) error {
	stmts := []string{
		`ALTER TABLE users ADD COLUMN IF NOT EXISTS is_agent BOOLEAN NOT NULL DEFAULT FALSE`,
		`CREATE INDEX IF NOT EXISTS idx_users_is_agent ON users (is_agent)`,
		`CREATE TABLE IF NOT EXISTS agent_config (
			id                    INT PRIMARY KEY CHECK (id = 1),
			simulation_enabled    BOOLEAN NOT NULL DEFAULT TRUE,
			target_population     INT NOT NULL DEFAULT 1000,
			quota_mode            TEXT NOT NULL DEFAULT 'total_real' CHECK (quota_mode IN ('total_real', 'active_14d')),
			max_llm_calls_per_day INT NOT NULL DEFAULT 800,
			llm_calls_today       INT NOT NULL DEFAULT 0,
			llm_budget_date       DATE NOT NULL DEFAULT CURRENT_DATE,
			max_bot_thread_depth  INT NOT NULL DEFAULT 3,
			updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`INSERT INTO agent_config (id) VALUES (1) ON CONFLICT (id) DO NOTHING`,
		`CREATE TABLE IF NOT EXISTS agent_personas (
			user_id                  UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			slot_order               INT NOT NULL UNIQUE CHECK (slot_order >= 1),
			activity_tier            TEXT NOT NULL CHECK (activity_tier IN ('creator', 'chatter', 'quiet')),
			topics                   TEXT[] NOT NULL DEFAULT '{}',
			tone_prompt              TEXT NOT NULL,
			active_start_hour        INT NOT NULL DEFAULT 7,
			active_end_hour          INT NOT NULL DEFAULT 22,
			is_retired               BOOLEAN NOT NULL DEFAULT FALSE,
			retired_at               TIMESTAMPTZ,
			last_action_at           TIMESTAMPTZ,
			last_real_interaction_at TIMESTAMPTZ
		)`,
		`CREATE INDEX IF NOT EXISTS idx_agent_personas_active ON agent_personas (activity_tier, is_retired, last_action_at)`,
		`CREATE TABLE IF NOT EXISTS agent_jobs (
			id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			job_type          TEXT NOT NULL CHECK (
				job_type IN ('post_status', 'comment_status', 'reply_comment', 'bot_bell', 'reply_bell', 'react_view', 'follow_creator')
			),
			actor_id          UUID NOT NULL REFERENCES agent_personas(user_id) ON DELETE CASCADE,
			target_user_id    UUID REFERENCES users(id) ON DELETE SET NULL,
			target_status_id  UUID REFERENCES statuses(id) ON DELETE CASCADE,
			target_comment_id UUID REFERENCES status_comments(id) ON DELETE CASCADE,
			target_bell_id    TEXT NOT NULL DEFAULT '',
			seed_note         TEXT NOT NULL DEFAULT '',
			thread_id         UUID,
			depth             INT NOT NULL DEFAULT 0,
			run_after         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			status            TEXT NOT NULL DEFAULT 'pending' CHECK (
				status IN ('pending', 'processing', 'done', 'skipped', 'failed')
			),
			attempts          INT NOT NULL DEFAULT 0,
			last_error        TEXT NOT NULL DEFAULT '',
			created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_agent_jobs_ready ON agent_jobs (run_after) WHERE status = 'pending'`,
		`CREATE TABLE IF NOT EXISTS agent_media_assets (
			id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			topic          TEXT NOT NULL DEFAULT '',
			media_url      TEXT NOT NULL UNIQUE,
			thumb_url      TEXT NOT NULL DEFAULT '',
			dominant_color TEXT NOT NULL DEFAULT '#1877F2',
			media_width    INT NOT NULL DEFAULT 720,
			media_height   INT NOT NULL DEFAULT 1280,
			caption_hint   TEXT NOT NULL DEFAULT '',
			created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
	}
	for _, stmt := range stmts {
		if _, err := s.pool.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func (s *PostgresAgentStore) GetConfig(ctx context.Context) (AgentConfig, error) {
	var c AgentConfig
	err := s.pool.QueryRow(ctx, `
		SELECT simulation_enabled, target_population, quota_mode,
		       max_llm_calls_per_day,
		       CASE WHEN llm_budget_date < CURRENT_DATE THEN 0 ELSE llm_calls_today END,
		       max_bot_thread_depth
		FROM agent_config WHERE id = 1`).Scan(
		&c.SimulationEnabled, &c.TargetPopulation, &c.QuotaMode,
		&c.MaxLLMCallsPerDay, &c.LLMCallsToday, &c.MaxBotThreadDepth,
	)
	return c, err
}

func (s *PostgresAgentStore) SyncAgentPool(ctx context.Context) (AgentPoolStats, error) {
	var stats AgentPoolStats
	err := s.pool.QueryRow(ctx, `SELECT real_users, active_agents, retired_agents FROM sync_agent_pool()`).Scan(
		&stats.RealUsers, &stats.ActiveAgents, &stats.RetiredAgents,
	)
	if err == nil {
		return stats, nil
	}
	// Fallback Go implementation if migration 012 SQL function was not yet executed manually.
	cfg, cfgErr := s.GetConfig(ctx)
	if cfgErr != nil {
		return AgentPoolStats{}, err
	}
	var realUsers int
	if cfg.QuotaMode == "active_14d" {
		_ = s.pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM users WHERE is_agent = FALSE AND last_active_at > NOW() - INTERVAL '14 days'`).Scan(&realUsers)
	} else {
		_ = s.pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM users WHERE is_agent = FALSE`).Scan(&realUsers)
	}
	quota := max(0, cfg.TargetPopulation-realUsers)
	if _, uErr := s.pool.Exec(ctx, `
		WITH ranked AS (
			SELECT ap.user_id,
			       ROW_NUMBER() OVER (
			           ORDER BY CASE WHEN ap.last_real_interaction_at IS NOT NULL
			                          AND ap.last_real_interaction_at > NOW() - INTERVAL '48 hours'
			                         THEN 0 ELSE 1 END ASC, ap.slot_order ASC
			       ) AS keep_rank
			FROM agent_personas ap
		)
		UPDATE agent_personas ap
		SET is_retired = (r.keep_rank > $1),
		    retired_at = CASE WHEN r.keep_rank > $1 THEN COALESCE(ap.retired_at, NOW()) ELSE NULL END
		FROM ranked r WHERE ap.user_id = r.user_id`, quota); uErr != nil {
		return AgentPoolStats{}, uErr
	}
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM agent_personas WHERE is_retired = FALSE`).Scan(&stats.ActiveAgents)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM agent_personas WHERE is_retired = TRUE`).Scan(&stats.RetiredAgents)
	stats.RealUsers = realUsers
	return stats, nil
}

func (s *PostgresAgentStore) ReserveLLMBudget(ctx context.Context) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE agent_config
		SET llm_calls_today = CASE
		        WHEN llm_budget_date < CURRENT_DATE THEN 1
		        ELSE llm_calls_today + 1
		    END,
		    llm_budget_date = CURRENT_DATE,
		    updated_at = NOW()
		WHERE id = 1
		  AND simulation_enabled = TRUE
		  AND (llm_budget_date < CURRENT_DATE OR llm_calls_today < max_llm_calls_per_day)`)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *PostgresAgentStore) EnqueueJob(ctx context.Context, in EnqueueJobInput) error {
	if _, err := uuid.Parse(in.ActorID); err != nil {
		return nil
	}
	runAfter := in.RunAfter
	if runAfter.IsZero() {
		runAfter = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO agent_jobs (
			job_type, actor_id, target_user_id, target_status_id, target_comment_id,
			target_bell_id, seed_note, thread_id, depth, run_after
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		in.JobType, in.ActorID, nullableUUID(in.TargetUserID), nullableUUID(in.TargetStatusID),
		nullableUUID(in.TargetCommentID), in.TargetBellID, truncateRunes(in.SeedNote, 280),
		nullableUUID(in.ThreadID), in.Depth, runAfter.UTC(),
	)
	return err
}

func (s *PostgresAgentStore) ClaimDueJobs(ctx context.Context, limit int) ([]AgentJob, error) {
	if limit <= 0 || limit > 40 {
		limit = 12
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		WITH picked AS (
			SELECT j.id
			FROM agent_jobs j
			JOIN agent_personas ap ON ap.user_id = j.actor_id
			WHERE j.status = 'pending'
			  AND j.run_after <= NOW()
			  AND (
			      ap.is_retired = FALSE
			      OR (j.job_type IN ('reply_bell', 'reply_comment')
			          AND ap.last_real_interaction_at > NOW() - INTERVAL '48 hours')
			  )
			ORDER BY j.run_after ASC
			LIMIT $1
			FOR UPDATE OF j SKIP LOCKED
		)
		UPDATE agent_jobs j
		SET status = 'processing', attempts = j.attempts + 1
		FROM picked
		WHERE j.id = picked.id
		RETURNING j.id::text, j.job_type, j.actor_id::text,
		          j.target_user_id::text, j.target_status_id::text, j.target_comment_id::text,
		          COALESCE(j.target_bell_id, ''), COALESCE(j.seed_note, ''),
		          j.thread_id::text, j.depth, j.attempts`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	jobs := make([]AgentJob, 0, limit)
	for rows.Next() {
		var jb AgentJob
		if err := rows.Scan(
			&jb.ID, &jb.JobType, &jb.ActorID,
			&jb.TargetUserID, &jb.TargetStatusID, &jb.TargetCommentID,
			&jb.TargetBellID, &jb.SeedNote, &jb.ThreadID, &jb.Depth, &jb.Attempts,
		); err != nil {
			return nil, err
		}
		jobs = append(jobs, jb)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return jobs, nil
}

func (s *PostgresAgentStore) RescueStaleProcessingJobs(ctx context.Context, olderThan time.Duration) (int, error) {
	cutoff := time.Now().UTC().Add(-olderThan)
	tag, err := s.pool.Exec(ctx, `
		UPDATE agent_jobs
		SET status = CASE WHEN attempts >= 3 THEN 'failed' ELSE 'pending' END,
		    last_error = CASE WHEN attempts >= 3 THEN 'stale processing timeout' ELSE last_error END
		WHERE status = 'processing' AND created_at < $1`, cutoff)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (s *PostgresAgentStore) CompleteJob(ctx context.Context, jobID, status, errMsg string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE agent_jobs SET status = $2, last_error = $3 WHERE id = $1`,
		jobID, status, truncateRunes(strings.TrimSpace(errMsg), 240),
	)
	return err
}

func nullableUUID(ptr *string) any {
	if ptr == nil {
		return nil
	}
	clean := strings.TrimSpace(*ptr)
	if clean == "" {
		return nil
	}
	if _, err := uuid.Parse(clean); err != nil {
		return nil
	}
	return clean
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen])
}

var _ = errors.Is
var _ = db.ErrNotFound
