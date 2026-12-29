package agents

import (
	"context"
	"encoding/json"
	"math/rand"

	"github.com/jackc/pgx/v5/pgxpool"
)

type SeedResult struct {
	SeededUsers   int
	FollowEdges   int
	PoolStats     AgentPoolStats
}

// SeedPersonasIdempotent inserts or updates all 1,000 automated users, counters,
// personas, and an initial sparse topic-matched follow graph in Postgres without calling Auth.
func SeedPersonasIdempotent(ctx context.Context, pool *pgxpool.Pool, specs []PersonaSeedSpec) (SeedResult, error) {
	store := NewPostgresAgentStore(pool)
	if err := store.EnsureAgentsSchema(ctx); err != nil {
		return SeedResult{}, err
	}

	userIDs := make([]string, 0, len(specs))
	byTopic := make(map[string][]string)

	for _, sp := range specs {
		interestsJSON, _ := json.Marshal(sp.Topics)
		var uid string
		err := pool.QueryRow(ctx, `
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
		).Scan(&uid)
		if err != nil {
			return SeedResult{}, err
		}

		_, _ = pool.Exec(ctx, `
			INSERT INTO user_counters (user_id, followers_count, following_count, active_statuses_count)
			VALUES ($1, 0, 0, 0)
			ON CONFLICT (user_id) DO NOTHING`, uid)

		if _, err := pool.Exec(ctx, `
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
		); err != nil {
			return SeedResult{}, err
		}

		userIDs = append(userIDs, uid)
		for _, topic := range sp.Topics {
			byTopic[topic] = append(byTopic[topic], uid)
		}
	}

	rng := rand.New(rand.NewSource(991122))
	edges := 0
	for i, sp := range specs {
		followerID := userIDs[i]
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
			if followeeID == followerID {
				continue
			}
			tag, err := pool.Exec(ctx, `
				INSERT INTO follows (follower_id, followee_id)
				VALUES ($1, $2)
				ON CONFLICT (follower_id, followee_id) DO NOTHING`, followerID, followeeID)
			if err == nil && tag.RowsAffected() > 0 {
				edges++
			}
		}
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
