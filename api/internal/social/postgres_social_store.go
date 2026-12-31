package social

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (s *PostgresSocialStore) FollowUser(ctx context.Context, followerID, followeeID string) error {
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO follows (follower_id, followee_id)
		VALUES ($1, $2)
		ON CONFLICT (follower_id, followee_id) DO NOTHING`, followerID, followeeID)
	if err == nil && tag.RowsAffected() > 0 && s.flusher != nil {
		s.flusher.AddUserFollowers(followeeID, 1)
		s.flusher.AddUserFollowing(followerID, 1)
	}
	return err
}

func (s *PostgresSocialStore) UnfollowUser(ctx context.Context, followerID, followeeID string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM follows WHERE follower_id = $1 AND followee_id = $2`, followerID, followeeID)
	if err == nil && tag.RowsAffected() > 0 && s.flusher != nil {
		s.flusher.AddUserFollowers(followeeID, -1)
		s.flusher.AddUserFollowing(followerID, -1)
	}
	return err
}

func (s *PostgresSocialStore) IsFollowing(ctx context.Context, followerID, followeeID string) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM follows WHERE follower_id = $1 AND followee_id = $2)`,
		followerID, followeeID).Scan(&exists)
	return exists, err
}

func (s *PostgresSocialStore) BlockUser(ctx context.Context, blockerID, blockedID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		INSERT INTO user_blocks (blocker_id, blocked_id) VALUES ($1, $2)
		ON CONFLICT (blocker_id, blocked_id) DO NOTHING`, blockerID, blockedID); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `
		DELETE FROM follows
		WHERE (follower_id = $1 AND followee_id = $2)
		   OR (follower_id = $2 AND followee_id = $1)
		RETURNING follower_id::text, followee_id::text`, blockerID, blockedID)
	if err != nil {
		return err
	}
	type edge struct{ follower, followee string }
	var removed []edge
	for rows.Next() {
		var e edge
		if scanErr := rows.Scan(&e.follower, &e.followee); scanErr != nil {
			rows.Close()
			return scanErr
		}
		removed = append(removed, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if s.flusher != nil {
		for _, e := range removed {
			s.flusher.AddUserFollowing(e.follower, -1)
			s.flusher.AddUserFollowers(e.followee, -1)
		}
	}
	return nil
}

func (s *PostgresSocialStore) UnblockUser(ctx context.Context, blockerID, blockedID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM user_blocks WHERE blocker_id = $1 AND blocked_id = $2`, blockerID, blockedID)
	return err
}

func (s *PostgresSocialStore) MuteUser(ctx context.Context, muterID, mutedID string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO user_mutes (muter_id, muted_id) VALUES ($1, $2)
		ON CONFLICT (muter_id, muted_id) DO NOTHING`, muterID, mutedID)
	return err
}

func (s *PostgresSocialStore) UnmuteUser(ctx context.Context, muterID, mutedID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM user_mutes WHERE muter_id = $1 AND muted_id = $2`, muterID, mutedID)
	return err
}

func (s *PostgresSocialStore) UpdateUserInterests(ctx context.Context, userID string, interests []string) error {
	raw, err := json.Marshal(interests)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `UPDATE users SET interests = $2::jsonb, updated_at = NOW() WHERE id = $1`, userID, string(raw))
	return err
}

func (s *PostgresSocialStore) UpdateUserLanguage(ctx context.Context, userID, langCode string) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET language_code = $2, updated_at = NOW() WHERE id = $1`, userID, strings.ToLower(strings.TrimSpace(langCode)))
	return err
}

func (s *PostgresSocialStore) GetUserInterests(ctx context.Context, userID string) ([]string, error) {
	var raw []byte
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(interests, '[]'::jsonb) FROM users WHERE id = $1`, userID).Scan(&raw); err != nil {
		return nil, err
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		return []string{}, nil
	}
	return out, nil
}

func (s *PostgresSocialStore) ReplaceContactHashes(ctx context.Context, ownerID string, entries []ContactHashEntry) error {
	if len(entries) == 0 {
		return nil
	}
	hashes := make([]string, len(entries))
	kinds := make([]string, len(entries))
	for i, entry := range entries {
		hashes[i] = entry.Hash
		kinds[i] = entry.Kind
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO user_contact_hashes (owner_user_id, contact_hash, kind, updated_at)
		SELECT $1, h, k, NOW()
		FROM unnest($2::text[], $3::text[]) AS t(h, k)
		ON CONFLICT (owner_user_id, contact_hash) DO UPDATE SET updated_at = NOW()`,
		ownerID, hashes, kinds)
	return err
}

func (s *PostgresSocialStore) DeleteContactHashes(ctx context.Context, ownerID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM user_contact_hashes WHERE owner_user_id = $1`, ownerID)
	return err
}

func (s *PostgresSocialStore) MatchContactUsers(ctx context.Context, ownerID string, hashes []string) ([]DiscoveredCreator, error) {
	if len(hashes) == 0 {
		return []DiscoveredCreator{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.username, u.display_name, u.avatar_url, u.country_code, u.location_label,
		       u.is_public,
		       EXISTS(SELECT 1 FROM follows f WHERE f.follower_id = $1 AND f.followee_id = u.id) AS is_following,
		       (SELECT COUNT(*) FROM follows mf
		         WHERE mf.followee_id = u.id
		           AND mf.follower_id IN (SELECT followee_id FROM follows WHERE follower_id = $1))::int AS mutual_count,
		       (SELECT COUNT(*) FROM statuses st
		         WHERE st.user_id = u.id AND st.status_state = 'active' AND st.expires_at > NOW())::int AS active_statuses
		FROM users u
		WHERE u.id <> $1
		  AND (u.phone_hash = ANY($2) OR u.email_hash = ANY($2))
		  AND NOT EXISTS (
		      SELECT 1 FROM user_blocks b
		      WHERE (b.blocker_id = $1 AND b.blocked_id = u.id)
		         OR (b.blocker_id = u.id AND b.blocked_id = $1)
		  )
		ORDER BY active_statuses DESC, mutual_count DESC, u.created_at DESC
		LIMIT 60`, ownerID, hashes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DiscoveredCreator, 0)
	for rows.Next() {
		var c DiscoveredCreator
		if err := rows.Scan(
			&c.ID, &c.Username, &c.DisplayName, &c.AvatarURL, &c.CountryCode,
			&c.LocationLabel, &c.IsPublic, &c.IsFollowing, &c.MutualCount, &c.ActiveStatuses,
		); err != nil {
			return nil, err
		}
		c.FromContacts = true
		if c.MutualCount > 0 {
			c.Reason = "From your contacts · mutual friends"
		} else {
			c.Reason = "From your contacts"
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *PostgresSocialStore) DiscoverCreators(ctx context.Context, viewerID, viewerCountry string, limit, offset int) ([]DiscoveredCreator, error) {
	if limit <= 0 || limit > 60 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.username, u.display_name, u.avatar_url, u.country_code, u.location_label,
		       u.is_public, COALESCE(u.is_agent, FALSE),
		       EXISTS(SELECT 1 FROM follows f WHERE f.follower_id = $1 AND f.followee_id = u.id) AS is_following,
		       EXISTS(SELECT 1 FROM user_contact_hashes ch
		               WHERE ch.owner_user_id = $1
		                 AND (ch.contact_hash = u.phone_hash OR ch.contact_hash = u.email_hash)) AS from_contacts,
		       (SELECT COUNT(*) FROM follows mf
		         WHERE mf.followee_id = u.id
		           AND mf.follower_id IN (SELECT followee_id FROM follows WHERE follower_id = $1))::int AS mutual_count,
		       (SELECT COUNT(*) FROM statuses st
		         WHERE st.user_id = u.id AND st.status_state = 'active' AND st.expires_at > NOW())::int AS active_statuses
		FROM users u
		WHERE u.id <> $1
		  AND NOT EXISTS (
		      SELECT 1 FROM agent_personas ap
		      WHERE ap.user_id = u.id AND ap.is_retired = TRUE
		  )
		  AND NOT EXISTS (
		      SELECT 1 FROM follows f
		      WHERE f.follower_id = $1 AND f.followee_id = u.id
		  )
		  AND NOT EXISTS (
		      SELECT 1 FROM user_blocks b
		      WHERE (b.blocker_id = $1 AND b.blocked_id = u.id)
		         OR (b.blocker_id = u.id AND b.blocked_id = $1)
		  )
		ORDER BY from_contacts DESC,
		         mutual_count DESC,
		         (CASE WHEN COALESCE(u.is_agent, FALSE) = FALSE THEN 0 ELSE 1 END) ASC,
		         (CASE WHEN $2 <> '' AND u.country_code = $2 THEN 1 ELSE 0 END) DESC,
		         active_statuses DESC,
		         u.created_at DESC
		LIMIT $3 OFFSET $4`, viewerID, viewerCountry, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DiscoveredCreator, 0)
	for rows.Next() {
		var c DiscoveredCreator
		if err := rows.Scan(
			&c.ID, &c.Username, &c.DisplayName, &c.AvatarURL, &c.CountryCode,
			&c.LocationLabel, &c.IsPublic, &c.IsAgent, &c.IsFollowing, &c.FromContacts,
			&c.MutualCount, &c.ActiveStatuses,
		); err != nil {
			return nil, err
		}
		switch {
		case c.FromContacts:
			c.Reason = "From your contacts"
		case c.MutualCount > 0:
			c.Reason = "Mutual friends"
		case viewerCountry != "" && c.CountryCode == viewerCountry && c.LocationLabel != "":
			c.Reason = "Near " + c.LocationLabel
		case viewerCountry != "" && c.CountryCode == viewerCountry:
			c.Reason = "In your country"
		default:
			c.Reason = "Active on Billboard"
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *PostgresSocialStore) ListFollowers(ctx context.Context, viewerID, targetID string, limit, offset int) ([]DiscoveredCreator, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	if offset < 0 {
		offset = 0
	}
	return s.queryFollowConnections(ctx, viewerID, targetID, true, limit, offset)
}

func (s *PostgresSocialStore) ListFollowing(ctx context.Context, viewerID, targetID string, limit, offset int) ([]DiscoveredCreator, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	if offset < 0 {
		offset = 0
	}
	return s.queryFollowConnections(ctx, viewerID, targetID, false, limit, offset)
}

func (s *PostgresSocialStore) queryFollowConnections(
	ctx context.Context,
	viewerID, targetID string,
	followers bool,
	limit, offset int,
) ([]DiscoveredCreator, error) {
	joinClause := "JOIN follows edge ON edge.follower_id = u.id"
	whereClause := "WHERE edge.followee_id = $2"
	if !followers {
		joinClause = "JOIN follows edge ON edge.followee_id = u.id"
		whereClause = "WHERE edge.follower_id = $2"
	}
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.username, u.display_name, u.avatar_url, u.country_code,
		       COALESCE(u.location_label, ''), u.is_public,
		       EXISTS(SELECT 1 FROM follows f WHERE f.follower_id = $1 AND f.followee_id = u.id) AS is_following,
		       COALESCE(uc.active_statuses_count, 0) AS active_statuses
		FROM users u
		`+joinClause+`
		LEFT JOIN user_counters uc ON uc.user_id = u.id
		`+whereClause+`
		  AND NOT EXISTS (
		      SELECT 1 FROM user_blocks b
		      WHERE (b.blocker_id = $1 AND b.blocked_id = u.id)
		         OR (b.blocker_id = u.id AND b.blocked_id = $1)
		  )
		ORDER BY edge.created_at DESC
		LIMIT $3 OFFSET $4`, viewerID, targetID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DiscoveredCreator, 0)
	for rows.Next() {
		var c DiscoveredCreator
		if err := rows.Scan(
			&c.ID, &c.Username, &c.DisplayName, &c.AvatarURL, &c.CountryCode,
			&c.LocationLabel, &c.IsPublic, &c.IsFollowing, &c.ActiveStatuses,
		); err != nil {
			return nil, err
		}
		if followers {
			c.Reason = "Follower"
		} else {
			c.Reason = "Following"
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *PostgresSocialStore) GetPublicProfile(ctx context.Context, viewerID, targetID string) (PublicProfile, error) {
	return s.scanPublicProfile(ctx, viewerID, `u.id = $2`, targetID)
}

func (s *PostgresSocialStore) GetPublicProfileByUsername(ctx context.Context, viewerID, handle string) (PublicProfile, error) {
	clean := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(handle)), "@")
	if clean == "" {
		return PublicProfile{}, pgx.ErrNoRows
	}
	return s.scanPublicProfile(ctx, viewerID, `LOWER(u.username) = $2`, clean)
}

func (s *PostgresSocialStore) scanPublicProfile(ctx context.Context, viewerID, whereClause string, arg string) (PublicProfile, error) {
	var p PublicProfile
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.username, u.display_name, COALESCE(u.bio, ''), u.avatar_url,
		       u.country_code, COALESCE(u.location_label, ''), u.is_public, COALESCE(u.is_agent, FALSE),
		       COALESCE(u.last_active_at > NOW() - INTERVAL '5 minutes', FALSE) AS is_active,
		       EXISTS(SELECT 1 FROM follows f WHERE f.follower_id = $1 AND f.followee_id = u.id) AS is_following,
		       COALESCE(uc.followers_count, 0),
		       COALESCE(uc.following_count, 0),
		       COALESCE(uc.active_statuses_count, 0)
		FROM users u
		LEFT JOIN user_counters uc ON uc.user_id = u.id
		WHERE `+whereClause, viewerID, arg).Scan(
		&p.ID, &p.Username, &p.DisplayName, &p.Bio, &p.AvatarURL,
		&p.CountryCode, &p.LocationLabel, &p.IsPublic, &p.IsAgent, &p.IsActive,
		&p.IsFollowing, &p.FollowersCount, &p.FollowingCount, &p.ActiveStatuses,
	)
	if err == nil && s.flusher != nil {
		delta := s.flusher.PendingUserDelta(p.ID)
		p.FollowersCount = max(0, p.FollowersCount+int(delta.Followers))
		p.FollowingCount = max(0, p.FollowingCount+int(delta.Following))
		p.ActiveStatuses = max(0, p.ActiveStatuses+int(delta.ActiveStatuses))
	}
	return p, err
}
