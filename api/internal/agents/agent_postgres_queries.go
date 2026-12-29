package agents

import (
	"context"
	"errors"
	"time"

	"billboard-backent/api/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *PostgresAgentStore) CountPendingJobsByType(ctx context.Context) (map[string]int, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT job_type, COUNT(*)::int FROM agent_jobs
		WHERE status IN ('pending', 'processing')
		GROUP BY job_type`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var jt string
		var cnt int
		if err := rows.Scan(&jt, &cnt); err != nil {
			return nil, err
		}
		out[jt] = cnt
	}
	return out, rows.Err()
}

func (s *PostgresAgentStore) GetPersona(ctx context.Context, userID string) (AgentPersona, error) {
	var p AgentPersona
	err := s.pool.QueryRow(ctx, `
		SELECT ap.user_id::text, ap.slot_order, u.username, u.display_name, COALESCE(u.bio, ''),
		       u.country_code, COALESCE(u.location_label, ''), COALESCE(u.avatar_url, ''),
		       ap.activity_tier, ap.topics, ap.tone_prompt, ap.active_start_hour, ap.active_end_hour,
		       ap.is_retired, ap.last_action_at, ap.last_real_interaction_at
		FROM agent_personas ap
		JOIN users u ON u.id = ap.user_id
		WHERE ap.user_id = $1`, userID).Scan(
		&p.UserID, &p.SlotOrder, &p.Username, &p.DisplayName, &p.Bio,
		&p.CountryCode, &p.LocationLabel, &p.AvatarURL,
		&p.ActivityTier, &p.Topics, &p.TonePrompt, &p.ActiveStartHour, &p.ActiveEndHour,
		&p.IsRetired, &p.LastActionAt, &p.LastRealInteractionAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return AgentPersona{}, db.ErrNotFound
	}
	return p, err
}

func (s *PostgresAgentStore) TouchPersonaAction(ctx context.Context, userID string) error {
	_, err := s.pool.Exec(ctx, `UPDATE agent_personas SET last_action_at = NOW() WHERE user_id = $1`, userID)
	if err == nil {
		_, _ = s.pool.Exec(ctx, `UPDATE users SET last_active_at = NOW() WHERE id = $1`, userID)
	}
	return err
}

func (s *PostgresAgentStore) TouchRealInteraction(ctx context.Context, botUserID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE agent_personas SET last_real_interaction_at = NOW() WHERE user_id = $1`, botUserID)
	return err
}

func (s *PostgresAgentStore) PickDueAgentsForPlanning(
	ctx context.Context, tier string, eatHour int, cooldown time.Duration, limit int,
) ([]AgentPersona, error) {
	cutoff := time.Now().UTC().Add(-cooldown)
	rows, err := s.pool.Query(ctx, `
		SELECT ap.user_id::text, ap.slot_order, u.username, u.display_name, COALESCE(u.bio, ''),
		       u.country_code, COALESCE(u.location_label, ''), COALESCE(u.avatar_url, ''),
		       ap.activity_tier, ap.topics, ap.tone_prompt, ap.active_start_hour, ap.active_end_hour,
		       ap.is_retired, ap.last_action_at, ap.last_real_interaction_at
		FROM agent_personas ap
		JOIN users u ON u.id = ap.user_id
		WHERE ap.is_retired = FALSE
		  AND ap.activity_tier = $1
		  AND $2 BETWEEN ap.active_start_hour AND ap.active_end_hour
		  AND (ap.last_action_at IS NULL OR ap.last_action_at < $3)
		  AND NOT EXISTS (
		      SELECT 1 FROM agent_jobs j
		      WHERE j.actor_id = ap.user_id AND j.status IN ('pending', 'processing')
		  )
		ORDER BY COALESCE(ap.last_action_at, TO_TIMESTAMP(0)) ASC, RANDOM()
		LIMIT $4`, tier, eatHour, cutoff, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AgentPersona, 0, limit)
	for rows.Next() {
		var p AgentPersona
		if err := rows.Scan(
			&p.UserID, &p.SlotOrder, &p.Username, &p.DisplayName, &p.Bio,
			&p.CountryCode, &p.LocationLabel, &p.AvatarURL,
			&p.ActivityTier, &p.Topics, &p.TonePrompt, &p.ActiveStartHour, &p.ActiveEndHour,
			&p.IsRetired, &p.LastActionAt, &p.LastRealInteractionAt,
		); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *PostgresAgentStore) PickRecentActiveStatusTarget(
	ctx context.Context, excludeActorID string, topics []string,
) (*StatusTargetCandidate, error) {
	var c StatusTargetCandidate
	err := s.pool.QueryRow(ctx, `
		SELECT st.id::text, st.user_id::text,
		       COALESCE(NULLIF(u.display_name, ''), u.username), u.is_agent,
		       st.kind, COALESCE(st.caption, ''), COALESCE(st.topic, ''), COALESCE(st.location_label, '')
		FROM statuses st
		JOIN users u ON u.id = st.user_id
		WHERE st.user_id <> $1
		  AND st.status_state = 'active'
		  AND st.processing_state = 'ready'
		  AND COALESCE(st.allow_comments, TRUE) = TRUE
		  AND st.expires_at > NOW()
		  AND NOT EXISTS (
		      SELECT 1 FROM status_activity sa
		      WHERE sa.status_id = st.id AND sa.actor_id = $1 AND sa.action_type = 'view'
		  )
		ORDER BY (CASE WHEN COALESCE(st.topic, '') <> '' AND st.topic = ANY($2) THEN 0 ELSE 1 END) ASC,
		         (CASE WHEN u.is_agent = FALSE THEN 0 ELSE 1 END) ASC,
		         st.created_at DESC
		LIMIT 1`, excludeActorID, topics).Scan(
		&c.StatusID, &c.AuthorID, &c.AuthorName, &c.AuthorIsBot,
		&c.Kind, &c.Caption, &c.Topic, &c.Location,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *PostgresAgentStore) PickRecentCommentTarget(
	ctx context.Context, statusID, excludeActorID string,
) (*CommentTargetCandidate, error) {
	if _, err := uuid.Parse(statusID); err != nil {
		return nil, nil
	}
	var c CommentTargetCandidate
	err := s.pool.QueryRow(ctx, `
		SELECT c.id::text, c.status_id::text, c.author_id::text,
		       COALESCE(NULLIF(u.display_name, ''), u.username),
		       c.body, COALESCE(st.caption, '')
		FROM status_comments c
		JOIN users u ON u.id = c.author_id
		JOIN statuses st ON st.id = c.status_id
		WHERE c.status_id = $1 AND c.author_id <> $2
		ORDER BY c.created_at DESC
		LIMIT 1`, statusID, excludeActorID).Scan(
		&c.CommentID, &c.StatusID, &c.AuthorID, &c.AuthorName, &c.Body, &c.StatusTitle,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *PostgresAgentStore) PickPeerCreator(
	ctx context.Context, excludeActorID string, topics []string, preferAgents bool,
) (*PeerCreatorCandidate, error) {
	var c PeerCreatorCandidate
	err := s.pool.QueryRow(ctx, `
		SELECT u.id::text, COALESCE(NULLIF(u.display_name, ''), u.username),
		       u.username, COALESCE(ap.topics, '{}'), u.is_agent
		FROM users u
		LEFT JOIN agent_personas ap ON ap.user_id = u.id
		WHERE u.id <> $1
		  AND u.is_public = TRUE
		  AND (u.is_agent = FALSE OR COALESCE(ap.is_retired, FALSE) = FALSE)
		  AND ($2 = FALSE OR u.is_agent = TRUE)
		ORDER BY (CASE WHEN ap.topics IS NOT NULL AND ap.topics && $3 THEN 0 ELSE 1 END) ASC,
		         RANDOM()
		LIMIT 1`, excludeActorID, preferAgents, topics).Scan(
		&c.UserID, &c.DisplayName, &c.Username, &c.Topics, &c.IsAgent,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *PostgresAgentStore) PickRandomMediaAsset(ctx context.Context, topics []string) (*AgentMediaAsset, error) {
	var a AgentMediaAsset
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, topic, media_url, thumb_url, dominant_color, media_width, media_height, caption_hint
		FROM agent_media_assets
		ORDER BY (CASE WHEN topic <> '' AND topic = ANY($1) THEN 0 ELSE 1 END) ASC, RANDOM()
		LIMIT 1`, topics).Scan(
		&a.ID, &a.Topic, &a.MediaURL, &a.ThumbURL, &a.DominantColor,
		&a.MediaWidth, &a.MediaHeight, &a.CaptionHint,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *PostgresAgentStore) IsAgentUser(ctx context.Context, userID string) (bool, error) {
	if _, err := uuid.Parse(userID); err != nil {
		return false, nil
	}
	var isAgent bool
	err := s.pool.QueryRow(ctx, `SELECT is_agent FROM users WHERE id = $1`, userID).Scan(&isAgent)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return isAgent, err
}

func (s *PostgresAgentStore) CountRecentJobsTargetingFromReal(
	ctx context.Context, realUserID string, window time.Duration,
) (int, error) {
	cutoff := time.Now().UTC().Add(-window)
	var cnt int
	err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*)::int FROM agent_jobs
		WHERE target_user_id = $1 AND created_at >= $2`, realUserID, cutoff).Scan(&cnt)
	return cnt, err
}

func (s *PostgresAgentStore) CountRecentBotCommentsOnStatus(ctx context.Context, statusID string) (int, error) {
	var cnt int
	err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*)::int
		FROM status_comments sc
		JOIN users u ON u.id = sc.author_id
		WHERE sc.status_id = $1 AND u.is_agent = TRUE`, statusID).Scan(&cnt)
	return cnt, err
}

func (s *PostgresAgentStore) RecordAgentViewAndReact(
	ctx context.Context, actorID, statusID, emoji string,
) (string, bool, error) {
	var ownerID string
	var allowReact bool
	if err := s.pool.QueryRow(ctx, `
		SELECT user_id::text, COALESCE(allow_reactions, TRUE)
		FROM statuses WHERE id = $1`, statusID).Scan(&ownerID, &allowReact); err != nil {
		return "", false, err
	}
	if ownerID == actorID {
		return ownerID, false, nil
	}

	viewTag, _ := s.pool.Exec(ctx, `
		INSERT INTO status_views (status_id, viewer_id)
		VALUES ($1, $2) ON CONFLICT (status_id, viewer_id) DO NOTHING`, statusID, actorID)
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO status_activity (status_id, actor_id, action_type, detail_text)
		SELECT $1, $2, 'view', ''
		WHERE NOT EXISTS (
			SELECT 1 FROM status_activity
			WHERE status_id = $1 AND actor_id = $2 AND action_type = 'view'
		)`, statusID, actorID)

	viewDelta := 0
	if viewTag.RowsAffected() > 0 {
		viewDelta = 1
	}
	reactDelta := 0
	createdReaction := false
	if allowReact && emoji != "" {
		var exists int
		if s.pool.QueryRow(ctx, `
			SELECT 1 FROM status_activity
			WHERE status_id = $1 AND actor_id = $2 AND action_type = 'reaction'
			LIMIT 1`, statusID, actorID).Scan(&exists) != nil {
			if _, err := s.pool.Exec(ctx, `
				INSERT INTO status_activity (status_id, actor_id, action_type, detail_text)
				VALUES ($1, $2, 'reaction', $3)`, statusID, actorID, emoji); err == nil {
				reactDelta = 1
				createdReaction = true
			}
		}
	}

	if viewDelta > 0 || reactDelta > 0 {
		_, _ = s.pool.Exec(ctx, `
			INSERT INTO status_counters (status_id, views_count, unique_viewers_count, reactions_count)
			VALUES ($1, $2, $2, $3)
			ON CONFLICT (status_id) DO UPDATE SET
				views_count = status_counters.views_count + EXCLUDED.views_count,
				unique_viewers_count = status_counters.unique_viewers_count + EXCLUDED.unique_viewers_count,
				reactions_count = status_counters.reactions_count + EXCLUDED.reactions_count,
				updated_at = NOW()`, statusID, viewDelta, reactDelta)
	}
	return ownerID, createdReaction, nil
}
