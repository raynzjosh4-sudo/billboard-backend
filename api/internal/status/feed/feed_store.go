package statusfeed

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"billboard-backent/api/internal/notifications"
	"billboard-backent/api/internal/platform/counters"
	statusmodel "billboard-backent/api/internal/status/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type FeedAuthorGroup struct {
	AuthorID       string           `json:"author_id"`
	Username       string           `json:"username"`
	DisplayName    string           `json:"display_name"`
	Bio            string           `json:"bio"`
	AvatarURL      string           `json:"avatar_url"`
	CountryCode    string           `json:"country_code"`
	LocationLabel  string           `json:"location_label"`
	IsPublic       bool             `json:"is_public"`
	IsAgent        bool             `json:"is_agent,omitempty"`
	IsActive       bool             `json:"is_active"`
	IsFollowing    bool             `json:"is_following"`
	FromContacts   bool             `json:"from_contacts"`
	MutualCount    int              `json:"mutual_count"`
	AllViewed      bool             `json:"all_viewed"`
	ReasonLabel    string           `json:"reason_label"`
	PriorityTier   int              `json:"priority_tier"`
	LatestAt       time.Time        `json:"latest_at"`
	Statuses       []FeedStatusItem `json:"statuses"`
}

type FeedStatusItem struct {
	statusmodel.Status
	Topic             string `json:"topic"`
	LanguageCode      string `json:"language_code"`
	DistributionStage string `json:"distribution_stage"`
	ViewedByMe        bool   `json:"viewed_by_me"`
	ReasonLabel       string `json:"reason_label"`
}

var ErrSaveNotAllowed = errors.New("status save not allowed")

type FeedStore interface {
	ListFeedGroups(ctx context.Context, viewerID, viewerCountry, tab string, interests []string, limit, offset int) ([]FeedAuthorGroup, bool, error)
	RecordSignal(ctx context.Context, viewerID, statusID, action, reason string) error
}

type MemoryFeedStore struct{}

func NewMemoryFeedStore() *MemoryFeedStore { return &MemoryFeedStore{} }

func (s *MemoryFeedStore) ListFeedGroups(_ context.Context, _, _, _ string, _ []string, _, _ int) ([]FeedAuthorGroup, bool, error) {
	return []FeedAuthorGroup{}, false, nil
}

func (s *MemoryFeedStore) RecordSignal(_ context.Context, _, _, _, _ string) error {
	return nil
}

type PostgresFeedStore struct {
	pool    *pgxpool.Pool
	flusher *counters.CounterFlusher
	notifs  notifications.NotificationStore
}

func NewPostgresFeedStore(pool *pgxpool.Pool) *PostgresFeedStore {
	return &PostgresFeedStore{pool: pool}
}

func (s *PostgresFeedStore) SetCounterFlusher(flusher *counters.CounterFlusher) {
	s.flusher = flusher
}

func (s *PostgresFeedStore) SetNotificationsStore(store notifications.NotificationStore) {
	s.notifs = store
}

func (s *PostgresFeedStore) ListFeedGroups(
	ctx context.Context,
	viewerID, viewerCountry, tab string,
	interests []string,
	limit, offset int,
) ([]FeedAuthorGroup, bool, error) {
	if limit <= 0 || limit > 40 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	interestSet := make(map[string]bool, len(interests))
	for _, it := range interests {
		if t := strings.ToLower(strings.TrimSpace(it)); t != "" {
			interestSet[t] = true
		}
	}

	rows, err := s.pool.Query(ctx, `
		SELECT st.id, st.user_id, st.kind, st.caption, st.media_url, st.thumb_url, st.hls_url,
		       st.processing_state, st.dominant_color, st.media_width, st.media_height, st.duration_ms,
		       st.audience, st.poll_scope, st.location_label, st.meta_json, st.media_items_json,
		       st.status_state,
		       COALESCE(
		           NULLIF(sc.unique_viewers_count, 0),
		           (SELECT COUNT(DISTINCT sa.actor_id)::int FROM status_activity sa
		            WHERE sa.status_id = st.id AND sa.action_type = 'view' AND sa.actor_id <> st.user_id),
		           0
		       ),
		       COALESCE(sc.reactions_count, st.reactions_count, 0),
		       (SELECT COUNT(*)::int FROM status_comments cm
		        WHERE cm.status_id = st.id
		          AND NOT EXISTS (SELECT 1 FROM status_comment_reports r WHERE r.comment_id = cm.id AND r.reporter_id = $1)
		          AND NOT EXISTS (
		              SELECT 1 FROM user_blocks b
		              WHERE (b.blocker_id = $1 AND b.blocked_id = cm.author_id)
		                 OR (b.blocker_id = cm.author_id AND b.blocked_id = $1)
		          )),
		       COALESCE(sc.shares_count, 0),
		       COALESCE(
		           NULLIF(sc.replies_count, 0),
		           (SELECT COUNT(*)::int FROM status_comments cm
		            WHERE cm.status_id = st.id AND cm.parent_comment_id IS NOT NULL),
		           0
		       ),
		       st.created_at, st.expires_at,
		       COALESCE(st.topic, ''), COALESCE(st.language_code, 'en'),
		       COALESCE(sc.distribution_stage, st.distribution_stage, 'initial_test'),
		       u.username, u.display_name, COALESCE(u.bio, ''), u.avatar_url, u.country_code, u.location_label, u.is_public,
		       COALESCE(u.is_agent, FALSE),
		       COALESCE(u.save_audience, 'everyone'),
		       COALESCE(u.allow_sharing, TRUE),
		       COALESCE(u.last_active_at > NOW() - INTERVAL '5 minutes', FALSE) AS is_active,
		       EXISTS(SELECT 1 FROM follows f WHERE f.follower_id = $1 AND f.followee_id = u.id) AS is_following,
		       EXISTS(SELECT 1 FROM close_friends cf WHERE cf.owner_user_id = u.id AND cf.friend_user_id = $1) AS is_close_friend,
		       EXISTS(SELECT 1 FROM audience_exclusions ae WHERE ae.owner_user_id = u.id AND ae.excluded_user_id = $1) AS is_excluded,
		       EXISTS(SELECT 1 FROM user_contact_hashes ch
		               WHERE ch.owner_user_id = $1
		                 AND (ch.contact_hash = u.phone_hash OR ch.contact_hash = u.email_hash)) AS from_contacts,
		       (SELECT COUNT(*) FROM follows mf
		         WHERE mf.followee_id = u.id
		           AND mf.follower_id IN (SELECT followee_id FROM follows WHERE follower_id = $1))::int AS mutual_count,
		       EXISTS(SELECT 1 FROM status_views sv
		               WHERE sv.viewer_id = $1 AND sv.status_id = st.id) AS viewed_by_me
		FROM statuses st
		LEFT JOIN status_counters sc ON sc.status_id = st.id
		JOIN users u ON u.id = st.user_id
		WHERE st.user_id <> $1
		  AND st.status_state = 'active'
		  AND st.processing_state = 'ready'
		  AND COALESCE(st.moderation_state, 'allowed') = 'allowed'
		  AND st.expires_at > NOW()
		  AND NOT EXISTS (
		      SELECT 1 FROM user_blocks b
		      WHERE (b.blocker_id = $1 AND b.blocked_id = u.id)
		         OR (b.blocker_id = u.id AND b.blocked_id = $1)
		  )
		  AND NOT EXISTS (
		      SELECT 1 FROM user_mutes m WHERE m.muter_id = $1 AND m.muted_id = u.id
		  )
		  AND NOT EXISTS (
		      SELECT 1 FROM status_feedback fb
		      WHERE fb.user_id = $1 AND fb.status_id = st.id AND fb.action = 'not_interested'
		  )
		  AND (
		      (st.audience = 'public' AND (u.is_public = TRUE OR EXISTS(SELECT 1 FROM follows f WHERE f.follower_id = $1 AND f.followee_id = u.id)))
		      OR (st.audience = 'followers_except'
		          AND EXISTS(SELECT 1 FROM follows f WHERE f.follower_id = $1 AND f.followee_id = u.id)
		          AND NOT EXISTS(SELECT 1 FROM audience_exclusions ae WHERE ae.owner_user_id = u.id AND ae.excluded_user_id = $1))
		      OR (st.audience = 'close_friends'
		          AND EXISTS(SELECT 1 FROM close_friends cf WHERE cf.owner_user_id = u.id AND cf.friend_user_id = $1))
		  )
		ORDER BY st.created_at DESC
		LIMIT 300`, viewerID)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()

	groupMap := map[string]*FeedAuthorGroup{}
	order := make([]string, 0)
	for rows.Next() {
		var item FeedStatusItem
		var authorUsername, authorDisplay, authorBio, authorAvatar, authorCountry, authorLoc, saveAudience string
		var authorPublic, authorAgent, allowSharing, authorActive, isFollowing, isCloseFriend, isExcluded, fromContacts bool
		var mutualCount int
		if err := rows.Scan(
			&item.ID, &item.UserID, &item.Kind, &item.Caption, &item.MediaURL, &item.ThumbURL, &item.HLSURL,
			&item.ProcessingState, &item.DominantColor, &item.MediaWidth, &item.MediaHeight, &item.DurationMs,
			&item.Audience, &item.PollScope, &item.LocationLabel, &item.MetaJSON, &item.MediaItemsJSON,
			&item.StatusState, &item.ViewsCount, &item.ReactionsCount, &item.CommentsCount,
			&item.SharesCount, &item.RepliesCount,
			&item.CreatedAt, &item.ExpiresAt,
			&item.Topic, &item.LanguageCode, &item.DistributionStage,
			&authorUsername, &authorDisplay, &authorBio, &authorAvatar, &authorCountry, &authorLoc, &authorPublic, &authorAgent, &saveAudience, &allowSharing, &authorActive,
			&isFollowing, &isCloseFriend, &isExcluded, &fromContacts, &mutualCount, &item.ViewedByMe,
		); err != nil {
			return nil, false, err
		}
		item.SaveAudience = saveAudience
		item.CanSave = statusmodel.ComputeCanSave(item.UserID, viewerID, saveAudience, isFollowing, isCloseFriend, isExcluded)
		item.AllowSharing = allowSharing
		if s.flusher != nil {
			d := s.flusher.PendingStatusDelta(item.ID)
			item.ViewsCount = max(0, item.ViewsCount+int(d.UniqueViewers))
			item.ReactionsCount = max(0, item.ReactionsCount+int(d.Reactions))
			item.CommentsCount = max(0, item.CommentsCount+int(d.Comments))
			item.SharesCount = max(0, item.SharesCount+int(d.Shares))
			item.RepliesCount = max(0, item.RepliesCount+int(d.Replies))
		}
		if len(item.MetaJSON) == 0 {
			item.MetaJSON = json.RawMessage(`{}`)
		}
		if len(item.MediaItemsJSON) == 0 {
			item.MediaItemsJSON = json.RawMessage(`[]`)
		}

		// Tab filtering
		if tab == "following" && !isFollowing && !fromContacts {
			continue
		}
		if tab == "nearby" && viewerCountry != "" && authorCountry != viewerCountry {
			continue
		}

		item.ReasonLabel = computeReasonLabel(item, viewerCountry, authorCountry, authorLoc, isFollowing, fromContacts, mutualCount, interestSet)
		grp, exists := groupMap[item.UserID]
		if !exists {
			grp = &FeedAuthorGroup{
				AuthorID:      item.UserID,
				Username:      authorUsername,
				DisplayName:   authorDisplay,
				Bio:           authorBio,
				AvatarURL:     authorAvatar,
				CountryCode:   authorCountry,
				LocationLabel: authorLoc,
				IsPublic:      authorPublic,
				IsAgent:       authorAgent,
				IsActive:      authorActive,
				IsFollowing:   isFollowing,
				FromContacts:  fromContacts,
				MutualCount:   mutualCount,
				AllViewed:     true,
				ReasonLabel:   item.ReasonLabel,
				LatestAt:      item.CreatedAt,
				Statuses:      []FeedStatusItem{},
			}
			groupMap[item.UserID] = grp
			order = append(order, item.UserID)
		}
		if !item.ViewedByMe {
			grp.AllViewed = false
		}
		if item.CreatedAt.After(grp.LatestAt) {
			grp.LatestAt = item.CreatedAt
		}
		grp.Statuses = append(grp.Statuses, item)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}

	groups := make([]FeedAuthorGroup, 0, len(order))
	for _, id := range order {
		g := groupMap[id]
		g.PriorityTier = computePriorityTier(*g, viewerCountry, interestSet)
		groups = append(groups, *g)
	}
	sortFeedGroups(groups, tab)
	if offset >= len(groups) {
		return []FeedAuthorGroup{}, false, nil
	}
	end := min(offset+limit, len(groups))
	hasMore := end < len(groups)
	return groups[offset:end], hasMore, nil
}

func (s *PostgresFeedStore) RecordSignal(ctx context.Context, viewerID, statusID, action, reason string) error {
	if _, err := uuid.Parse(statusID); err != nil {
		return nil
	}
	var ownerID string
	if action != "not_interested" && action != "show_fewer" && action != "report" {
		if err := s.pool.QueryRow(ctx, `SELECT user_id::text FROM statuses WHERE id = $1`, statusID).Scan(&ownerID); err != nil {
			return nil
		}
		// Never record owner's own views, reactions, shares, rewatches, or visits.
		if ownerID == viewerID {
			return nil
		}
	}
	switch action {
	case "view", "complete":
		if s.flusher != nil {
			s.flusher.RecordStatusView(statusID, viewerID)
		}
		_, _ = s.pool.Exec(ctx, `
			INSERT INTO status_activity (status_id, actor_id, action_type, detail_text)
			SELECT $1, $2, 'view', ''
			WHERE NOT EXISTS (
				SELECT 1 FROM status_activity
				WHERE status_id = $1 AND actor_id = $2 AND action_type = 'view'
			)`, statusID, viewerID)
		return nil
	case "rewatch":
		if s.flusher != nil {
			s.flusher.AddStatusDelta(statusID, counters.StatusDelta{Rewatches: 1})
		}
		return nil
	case "reaction":
		emoji := strings.TrimSpace(reason)
		if r := []rune(emoji); len(r) > 16 {
			emoji = string(r[:16])
		}
		if emoji == "" {
			emoji = "❤️"
		}
		var existingEmojis string
		selErr := s.pool.QueryRow(ctx, `
			SELECT COALESCE(detail_text, '')
			FROM status_activity
			WHERE status_id = $1 AND actor_id = $2 AND action_type = 'reaction'
			LIMIT 1`, statusID, viewerID).Scan(&existingEmojis)
		if selErr == nil {
			tokens := strings.Fields(existingEmojis)
			tokens = append(tokens, emoji)
			if len(tokens) > 32 {
				tokens = tokens[len(tokens)-32:]
			}
			combined := strings.Join(tokens, " ")
			_, _ = s.pool.Exec(ctx, `
				UPDATE status_activity
				SET detail_text = $3, created_at = NOW()
				WHERE status_id = $1 AND actor_id = $2 AND action_type = 'reaction'`,
				statusID, viewerID, combined)
		} else {
			_, err := s.pool.Exec(ctx, `
				INSERT INTO status_activity (status_id, actor_id, action_type, detail_text)
				VALUES ($1, $2, 'reaction', $3)`, statusID, viewerID, emoji)
			if err == nil && s.flusher != nil {
				s.flusher.AddStatusDelta(statusID, counters.StatusDelta{Reactions: 1})
			}
		}
		if s.notifs != nil && ownerID != "" && ownerID != viewerID {
			_ = s.notifs.EmitNotification(ctx, notifications.EmitInput{
				RecipientID: ownerID,
				ActorID:     viewerID,
				Type:        "status_reaction",
				StatusID:    statusID,
				Body:        "reacted " + emoji + " to your status",
				Emoji:       emoji,
			})
		}
		return nil
	case "unreaction":
		tag, err := s.pool.Exec(ctx, `
			DELETE FROM status_activity
			WHERE status_id = $1 AND actor_id = $2 AND action_type = 'reaction'`, statusID, viewerID)
		if err == nil && tag.RowsAffected() > 0 && s.flusher != nil {
			s.flusher.AddStatusDelta(statusID, counters.StatusDelta{Reactions: -1})
		}
		return nil
	case "share":
		_, _ = s.pool.Exec(ctx, `
			INSERT INTO status_activity (status_id, actor_id, action_type, detail_text)
			VALUES ($1, $2, 'share', '')`, statusID, viewerID)
		if s.flusher != nil {
			s.flusher.AddStatusDelta(statusID, counters.StatusDelta{Shares: 1})
		}
		return nil
	case "save":
		var saveAud string
		var isFollowing, isCloseFriend, isExcluded bool
		permErr := s.pool.QueryRow(ctx, `
			SELECT COALESCE(u.save_audience, 'everyone'),
			       EXISTS(SELECT 1 FROM follows f WHERE f.follower_id = $2 AND f.followee_id = u.id),
			       EXISTS(SELECT 1 FROM close_friends cf WHERE cf.owner_user_id = u.id AND cf.friend_user_id = $2),
			       EXISTS(SELECT 1 FROM audience_exclusions ae WHERE ae.owner_user_id = u.id AND ae.excluded_user_id = $2)
			FROM users u WHERE u.id = $1`, ownerID, viewerID).Scan(&saveAud, &isFollowing, &isCloseFriend, &isExcluded)
		if permErr == nil && !statusmodel.ComputeCanSave(ownerID, viewerID, saveAud, isFollowing, isCloseFriend, isExcluded) {
			return ErrSaveNotAllowed
		}
		_, _ = s.pool.Exec(ctx, `
			INSERT INTO status_activity (status_id, actor_id, action_type, detail_text)
			SELECT $1, $2, 'save', ''
			WHERE NOT EXISTS (
				SELECT 1 FROM status_activity
				WHERE status_id = $1 AND actor_id = $2 AND action_type = 'save'
			)`, statusID, viewerID)
		if s.notifs != nil && ownerID != "" && ownerID != viewerID {
			_ = s.notifs.EmitNotification(ctx, notifications.EmitInput{
				RecipientID: ownerID,
				ActorID:     viewerID,
				Type:        "status_save",
				StatusID:    statusID,
				Body:        "saved your status to gallery",
			})
		}
		return nil
	case "profile_visit":
		if s.flusher != nil {
			s.flusher.AddStatusDelta(statusID, counters.StatusDelta{ProfileVisits: 1})
		}
		return nil
	case "fast_skip":
		if s.flusher != nil {
			s.flusher.AddStatusDelta(statusID, counters.StatusDelta{FastSkips: 1})
		}
		return nil
	case "not_interested", "show_fewer", "report":
		if _, err := s.pool.Exec(ctx, `
			INSERT INTO status_feedback (user_id, status_id, action, reason)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (user_id, status_id, action) DO NOTHING`, viewerID, statusID, action, reason); err != nil {
			return err
		}
		if action == "report" && s.flusher != nil {
			s.flusher.AddStatusDelta(statusID, counters.StatusDelta{Reports: 1})
		}
	}
	return nil
}
