package social

import (
	"context"
	"strings"
)

func (s *PostgresSocialStore) ListSyncedContactMatches(ctx context.Context, ownerID string) ([]DiscoveredCreator, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ON (u.id)
		       u.id, u.username, u.display_name, u.avatar_url, u.country_code, u.location_label,
		       u.is_public,
		       EXISTS(SELECT 1 FROM follows f WHERE f.follower_id = $1 AND f.followee_id = u.id) AS is_following,
		       (SELECT COUNT(*) FROM follows mf
		         WHERE mf.followee_id = u.id
		           AND mf.follower_id IN (SELECT followee_id FROM follows WHERE follower_id = $1))::int AS mutual_count,
		       (SELECT COUNT(*) FROM statuses st
		         WHERE st.user_id = u.id AND st.status_state = 'active' AND st.expires_at > NOW())::int AS active_statuses
		FROM user_contact_hashes ch
		JOIN users u ON (ch.contact_hash = u.phone_hash OR ch.contact_hash = u.email_hash)
		WHERE ch.owner_user_id = $1
		  AND u.id <> $1
		  AND NOT EXISTS (
		      SELECT 1 FROM user_blocks b
		      WHERE (b.blocker_id = $1 AND b.blocked_id = u.id)
		         OR (b.blocker_id = u.id AND b.blocked_id = $1)
		  )
		ORDER BY u.id, active_statuses DESC
		LIMIT 200`, ownerID)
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
		c.Reason = "Synced contact"
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *PostgresSocialStore) GetAudienceLists(ctx context.Context, ownerID string) ([]string, []string, error) {
	exRows, err := s.pool.Query(ctx, `
		SELECT excluded_user_id::text FROM audience_exclusions WHERE owner_user_id = $1`, ownerID)
	if err != nil {
		return nil, nil, err
	}
	defer exRows.Close()
	excluded := make([]string, 0)
	for exRows.Next() {
		var id string
		if err := exRows.Scan(&id); err != nil {
			return nil, nil, err
		}
		excluded = append(excluded, id)
	}
	if err := exRows.Err(); err != nil {
		return nil, nil, err
	}

	cfRows, err := s.pool.Query(ctx, `
		SELECT friend_user_id::text FROM close_friends WHERE owner_user_id = $1`, ownerID)
	if err != nil {
		return nil, nil, err
	}
	defer cfRows.Close()
	friends := make([]string, 0)
	for cfRows.Next() {
		var id string
		if err := cfRows.Scan(&id); err != nil {
			return nil, nil, err
		}
		friends = append(friends, id)
	}
	return excluded, friends, cfRows.Err()
}

func (s *PostgresSocialStore) ReplaceAudienceExclusions(ctx context.Context, ownerID string, excludedIDs []string) error {
	return s.replaceUserAudienceTable(ctx, "audience_exclusions", "excluded_user_id", ownerID, excludedIDs)
}

func (s *PostgresSocialStore) ReplaceCloseFriends(ctx context.Context, ownerID string, friendIDs []string) error {
	return s.replaceUserAudienceTable(ctx, "close_friends", "friend_user_id", ownerID, friendIDs)
}

func (s *PostgresSocialStore) replaceUserAudienceTable(
	ctx context.Context,
	tableName, colName, ownerID string,
	targetIDs []string,
) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `DELETE FROM `+tableName+` WHERE owner_user_id = $1`, ownerID); err != nil {
		return err
	}
	seen := make(map[string]bool, len(targetIDs))
	for _, raw := range targetIDs {
		uid := strings.TrimSpace(raw)
		if uid == "" || uid == ownerID || seen[uid] {
			continue
		}
		seen[uid] = true
		if _, err := tx.Exec(ctx, `
			INSERT INTO `+tableName+` (owner_user_id, `+colName+`)
			VALUES ($1, $2)
			ON CONFLICT DO NOTHING`, ownerID, uid); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
