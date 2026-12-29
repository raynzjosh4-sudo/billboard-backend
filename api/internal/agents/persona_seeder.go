package agents

import (
	"context"
	"encoding/json"
	"math/rand"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type SeedResult struct {
	SeededUsers int
	FollowEdges int
	PoolStats   AgentPoolStats
}

// SeedPersonasIdempotent inserts or updates all 1,000 automated users, counters,
// personas, and an initial sparse topic-matched follow graph using batched Postgres calls.
func SeedPersonasIdempotent(ctx context.Context, pool *pgxpool.Pool, specs []PersonaSeedSpec) (SeedResult, error) {
	store := NewPostgresAgentStore(pool)
	if err := store.EnsureAgentsSchema(ctx); err != nil {
		return SeedResult{}, err
	}

	userIDs := make([]string, len(specs))
	byTopic := make(map[string][]string)

	const chunkSize = 100
	for start := 0; start < len(specs); start += chunkSize {
		end := min(len(specs), start+chunkSize)
		if err := upsertUsersBatch(ctx, pool, specs[start:end], userIDs[start:end]); err != nil {
			return SeedResult{}, err
		}
		if err := upsertPersonaDetailsBatch(ctx, pool, specs[start:end], userIDs[start:end]); err != nil {
			return SeedResult{}, err
		}
		for i := start; i < end; i++ {
			for _, topic := range specs[i].Topics {
				byTopic[topic] = append(byTopic[topic], userIDs[i])
			}
		}
	}

	edges, err := seedSparseFollowGraphBatch(ctx, pool, specs, userIDs, byTopic)
	if err != nil {
		return SeedResult{}, err
	}

	_, _ = pool.Exec(ctx, `
		UPDATE user_counters uc
		SET
			followers_count = COALESCE((SELECT COUNT(*) FROM follows f WHERE f.followee_id = uc.user_id), 0)::int,
			following_count = COALESCE((SELECT COUNT(*) FROM follows f WHERE f.follower_id = uc.user_id), 0)::int,
			updated_at = NOW()
		FROM users u
		WHERE u.id = uc.user_id AND u.is_agent = TRUE`)

	stats, err := store.SyncAgentPool(ctx)
	if err != nil {
		return SeedResult{}, err
	}
	return SeedResult{
		SeededUsers: len(specs),
		FollowEdges: edges,
		PoolStats:   stats,
	}, nil
}

func upsertUsersBatch(ctx context.Context, pool *pgxpool.Pool, chunk []PersonaSeedSpec, outIDs []string) error {
	batch := &pgx.Batch{}
	for _, sp := range chunk {
		interestsJSON, _ := json.Marshal(sp.Topics)
		batch.Queue(`
			INSERT INTO users (
				email, username, display_name, bio, country_code, location_label,
				avatar_url, is_public, is_agent, interests, language_code, last_active_at
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, TRUE, TRUE, $8::jsonb, 'en', NOW())
			ON CONFLICT (email) DO UPDATE SET
				username = EXCLUDED.username,
				display_name = EXCLUDED.display_name,
				bio = EXCLUDED.bio,
				country_code = EXCLUDED.country_code,
				location_label = EXCLUDED.location_label,
				avatar_url = CASE WHEN EXCLUDED.avatar_url <> '' THEN EXCLUDED.avatar_url ELSE users.avatar_url END,
				is_agent = TRUE,
				interests = EXCLUDED.interests,
				updated_at = NOW()
			RETURNING id::text`,
			sp.Email, sp.Username, sp.DisplayName, sp.Bio, sp.CountryCode, sp.LocationLabel,
			sp.AvatarURL, string(interestsJSON),
		)
	}
	br := pool.SendBatch(ctx, batch)
	defer func() { _ = br.Close() }()
	for i := range chunk {
		if err := br.QueryRow().Scan(&outIDs[i]); err != nil {
			return err
		}
	}
	return br.Close()
}

func upsertPersonaDetailsBatch(ctx context.Context, pool *pgxpool.Pool, chunk []PersonaSeedSpec, ids []string) error {
	batch := &pgx.Batch{}
	for i, sp := range chunk {
		uid := ids[i]
		batch.Queue(`
			INSERT INTO user_counters (user_id, followers_count, following_count, active_statuses_count)
			VALUES ($1, 0, 0, 0)
			ON CONFLICT (user_id) DO NOTHING`, uid)
		batch.Queue(`
			INSERT INTO agent_personas (
				user_id, slot_order, activity_tier, topics, tone_prompt,
				active_start_hour, active_end_hour
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (slot_order) DO UPDATE SET
				user_id = EXCLUDED.user_id,
				activity_tier = EXCLUDED.activity_tier,
				topics = EXCLUDED.topics,
				tone_prompt = EXCLUDED.tone_prompt,
				active_start_hour = EXCLUDED.active_start_hour,
				active_end_hour = EXCLUDED.active_end_hour`,
			uid, sp.SlotOrder, sp.ActivityTier, sp.Topics, sp.TonePrompt,
			sp.ActiveStartHour, sp.ActiveEndHour,
		)
	}
	br := pool.SendBatch(ctx, batch)
	defer func() { _ = br.Close() }()
	for i := 0; i < len(chunk)*2; i++ {
		if _, err := br.Exec(); err != nil {
			return err
		}
	}
	return br.Close()
}

func seedSparseFollowGraphBatch(
	ctx context.Context,
	pool *pgxpool.Pool,
	specs []PersonaSeedSpec,
	userIDs []string,
	byTopic map[string][]string,
) (int, error) {
	rng := rand.New(rand.NewSource(991122))
	batch := &pgx.Batch{}
	queued := 0
	edges := 0

	flushBatch := func() error {
		if queued == 0 {
			return nil
		}
		br := pool.SendBatch(ctx, batch)
		for k := 0; k < queued; k++ {
			if tag, err := br.Exec(); err == nil && tag.RowsAffected() > 0 {
				edges++
			}
		}
		err := br.Close()
		batch = &pgx.Batch{}
		queued = 0
		return err
	}

	for i, sp := range specs {
		if len(sp.Topics) == 0 {
			continue
		}
		candidates := byTopic[sp.Topics[0]]
		if len(candidates) <= 1 {
			continue
		}
		targetFollows := 4 + rng.Intn(5)
		for j := 0; j < targetFollows; j++ {
			followeeID := candidates[rng.Intn(len(candidates))]
			if followeeID == userIDs[i] {
				continue
			}
			batch.Queue(`
				INSERT INTO follows (follower_id, followee_id)
				VALUES ($1, $2)
				ON CONFLICT (follower_id, followee_id) DO NOTHING`, userIDs[i], followeeID)
			queued++
			if queued >= 300 {
				if err := flushBatch(); err != nil {
					return edges, err
				}
			}
		}
	}
	if err := flushBatch(); err != nil {
		return edges, err
	}
	return edges, nil
}
