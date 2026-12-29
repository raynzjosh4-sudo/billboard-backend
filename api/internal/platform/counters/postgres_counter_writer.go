package counters

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresCounterWriter struct {
	pool *pgxpool.Pool
}

func NewPostgresCounterWriter(pool *pgxpool.Pool) *PostgresCounterWriter {
	return &PostgresCounterWriter{pool: pool}
}

func (w *PostgresCounterWriter) FlushBatch(
	ctx context.Context,
	users map[string]UserDelta,
	statuses map[string]StatusDelta,
	views []StatusViewPair,
) error {
	if len(users) > 0 {
		if err := w.flushUsers(ctx, users); err != nil {
			return err
		}
	}
	if len(views) > 0 {
		insertedByStatus, err := w.flushUniqueViews(ctx, views)
		if err != nil {
			return err
		}
		if statuses == nil {
			statuses = make(map[string]StatusDelta, len(insertedByStatus))
		}
		for sid, cnt := range insertedByStatus {
			cur := statuses[sid]
			cur.UniqueViewers += cnt
			statuses[sid] = cur
		}
	}
	if len(statuses) > 0 {
		if err := w.flushStatuses(ctx, statuses); err != nil {
			return err
		}
	}
	return nil
}

func (w *PostgresCounterWriter) flushUsers(ctx context.Context, users map[string]UserDelta) error {
	ids := make([]string, 0, len(users))
	followers := make([]int64, 0, len(users))
	following := make([]int64, 0, len(users))
	active := make([]int64, 0, len(users))
	for id, d := range users {
		if d.isZero() {
			continue
		}
		ids = append(ids, id)
		followers = append(followers, d.Followers)
		following = append(following, d.Following)
		active = append(active, d.ActiveStatuses)
	}
	if len(ids) == 0 {
		return nil
	}
	_, err := w.pool.Exec(ctx, `
		INSERT INTO user_counters (user_id, followers_count, following_count, active_statuses_count, updated_at)
		SELECT uid::uuid, GREATEST(0, fl), GREATEST(0, fg), GREATEST(0, act), NOW()
		FROM unnest($1::text[], $2::bigint[], $3::bigint[], $4::bigint[]) AS t(uid, fl, fg, act)
		ON CONFLICT (user_id) DO UPDATE SET
			followers_count       = GREATEST(0, user_counters.followers_count + EXCLUDED.followers_count),
			following_count       = GREATEST(0, user_counters.following_count + EXCLUDED.following_count),
			active_statuses_count = GREATEST(0, user_counters.active_statuses_count + EXCLUDED.active_statuses_count),
			updated_at            = NOW()`,
		ids, followers, following, active)
	return err
}

func (w *PostgresCounterWriter) flushUniqueViews(ctx context.Context, views []StatusViewPair) (map[string]int64, error) {
	statusIDs := make([]string, len(views))
	viewerIDs := make([]string, len(views))
	for i, p := range views {
		statusIDs[i] = p.StatusID
		viewerIDs[i] = p.ViewerID
	}
	rows, err := w.pool.Query(ctx, `
		INSERT INTO status_views (status_id, viewer_id, created_at)
		SELECT sid::uuid, vid::uuid, NOW()
		FROM unnest($1::text[], $2::text[]) AS t(sid, vid)
		ON CONFLICT (status_id, viewer_id) DO NOTHING
		RETURNING status_id::text`,
		statusIDs, viewerIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := make(map[string]int64)
	for rows.Next() {
		var sid string
		if err := rows.Scan(&sid); err != nil {
			return nil, err
		}
		counts[sid]++
	}
	return counts, rows.Err()
}

func (w *PostgresCounterWriter) flushStatuses(ctx context.Context, statuses map[string]StatusDelta) error {
	ids := make([]string, 0, len(statuses))
	views := make([]int64, 0, len(statuses))
	unique := make([]int64, 0, len(statuses))
	reacts := make([]int64, 0, len(statuses))
	comments := make([]int64, 0, len(statuses))
	replies := make([]int64, 0, len(statuses))
	shares := make([]int64, 0, len(statuses))
	rewatches := make([]int64, 0, len(statuses))
	visits := make([]int64, 0, len(statuses))
	skips := make([]int64, 0, len(statuses))
	reports := make([]int64, 0, len(statuses))
	for id, d := range statuses {
		if d.isZero() {
			continue
		}
		ids = append(ids, id)
		views = append(views, d.Views)
		unique = append(unique, d.UniqueViewers)
		reacts = append(reacts, d.Reactions)
		comments = append(comments, d.Comments)
		replies = append(replies, d.Replies)
		shares = append(shares, d.Shares)
		rewatches = append(rewatches, d.Rewatches)
		visits = append(visits, d.ProfileVisits)
		skips = append(skips, d.FastSkips)
		reports = append(reports, d.Reports)
	}
	if len(ids) == 0 {
		return nil
	}
	_, err := w.pool.Exec(ctx, `
		INSERT INTO status_counters (
			status_id, views_count, unique_viewers_count, reactions_count, comments_count,
			replies_count, shares_count, rewatches_count, profile_visits_count,
			fast_skips_count, reports_count, updated_at
		)
		SELECT sid::uuid,
		       GREATEST(0, vw), GREATEST(0, uq), GREATEST(0, rx), GREATEST(0, cm),
		       GREATEST(0, rp), GREATEST(0, sh), GREATEST(0, rw), GREATEST(0, pv),
		       GREATEST(0, fs), GREATEST(0, rpt), NOW()
		FROM unnest(
			$1::text[], $2::bigint[], $3::bigint[], $4::bigint[], $5::bigint[],
			$6::bigint[], $7::bigint[], $8::bigint[], $9::bigint[], $10::bigint[], $11::bigint[]
		) AS t(sid, vw, uq, rx, cm, rp, sh, rw, pv, fs, rpt)
		ON CONFLICT (status_id) DO UPDATE SET
			views_count          = GREATEST(0, status_counters.views_count + EXCLUDED.views_count),
			unique_viewers_count = GREATEST(0, status_counters.unique_viewers_count + EXCLUDED.unique_viewers_count),
			reactions_count      = GREATEST(0, status_counters.reactions_count + EXCLUDED.reactions_count),
			comments_count       = GREATEST(0, status_counters.comments_count + EXCLUDED.comments_count),
			replies_count        = GREATEST(0, status_counters.replies_count + EXCLUDED.replies_count),
			shares_count         = GREATEST(0, status_counters.shares_count + EXCLUDED.shares_count),
			rewatches_count      = GREATEST(0, status_counters.rewatches_count + EXCLUDED.rewatches_count),
			profile_visits_count = GREATEST(0, status_counters.profile_visits_count + EXCLUDED.profile_visits_count),
			fast_skips_count     = GREATEST(0, status_counters.fast_skips_count + EXCLUDED.fast_skips_count),
			reports_count        = GREATEST(0, status_counters.reports_count + EXCLUDED.reports_count),
			quality_score = (
				(status_counters.views_count + EXCLUDED.views_count) * 1.0 +
				(status_counters.rewatches_count + EXCLUDED.rewatches_count) * 3.0 +
				(status_counters.reactions_count + EXCLUDED.reactions_count) * 2.5 +
				(status_counters.comments_count + EXCLUDED.comments_count) * 4.0 +
				(status_counters.replies_count + EXCLUDED.replies_count) * 3.5 +
				(status_counters.shares_count + EXCLUDED.shares_count) * 5.0 +
				(status_counters.profile_visits_count + EXCLUDED.profile_visits_count) * 2.0 -
				(status_counters.fast_skips_count + EXCLUDED.fast_skips_count) * 1.2 -
				(status_counters.reports_count + EXCLUDED.reports_count) * 8.0
			),
			distribution_stage = CASE
				WHEN (status_counters.reports_count + EXCLUDED.reports_count) >= 5 THEN 'cooling'
				WHEN (status_counters.views_count + EXCLUDED.views_count) >= 50
				     AND (status_counters.reactions_count + EXCLUDED.reactions_count +
				          status_counters.comments_count + EXCLUDED.comments_count +
				          status_counters.shares_count + EXCLUDED.shares_count) >= 10 THEN 'cross_region'
				WHEN (status_counters.views_count + EXCLUDED.views_count) >= 12
				     AND (status_counters.reactions_count + EXCLUDED.reactions_count +
				          status_counters.comments_count + EXCLUDED.comments_count +
				          status_counters.rewatches_count + EXCLUDED.rewatches_count) >= 3 THEN 'region_topic'
				ELSE 'initial_test'
			END,
			updated_at = NOW()`,
		ids, views, unique, reacts, comments, replies, shares, rewatches, visits, skips, reports)
	return err
}
