package counters

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

const DefaultFlushInterval = 3 * time.Second

// UserDelta holds pending atomic counter adjustments for one user.
type UserDelta struct {
	Followers      int64
	Following      int64
	ActiveStatuses int64
}

func (d UserDelta) isZero() bool {
	return d.Followers == 0 && d.Following == 0 && d.ActiveStatuses == 0
}

// StatusDelta holds pending atomic counter adjustments for one status.
type StatusDelta struct {
	Views         int64
	UniqueViewers int64
	Reactions     int64
	Comments      int64
	Replies       int64
	Shares        int64
	Rewatches     int64
	ProfileVisits int64
	FastSkips     int64
	Reports       int64
}

func (d StatusDelta) isZero() bool {
	return d.Views == 0 && d.UniqueViewers == 0 && d.Reactions == 0 &&
		d.Comments == 0 && d.Replies == 0 && d.Shares == 0 &&
		d.Rewatches == 0 && d.ProfileVisits == 0 && d.FastSkips == 0 && d.Reports == 0
}

type StatusViewPair struct {
	StatusID string
	ViewerID string
}

// CounterBatchWriter persists a drained batch of counter deltas in bulk SQL queries.
// Stage 1 implements this directly against PostgreSQL; Stage 2+ swaps in Redis/Kafka.
type CounterBatchWriter interface {
	FlushBatch(
		ctx context.Context,
		users map[string]UserDelta,
		statuses map[string]StatusDelta,
		views []StatusViewPair,
	) error
}

// CounterFlusher aggregates hot counter increments in memory and flushes them in
// bulk batches every few seconds (and on graceful shutdown) — turning 1,000+ viral
// writes/sec into a single lock-free SQL batch per table.
type CounterFlusher struct {
	writer   CounterBatchWriter
	logger   *slog.Logger
	interval time.Duration

	mu       sync.Mutex
	users    map[string]UserDelta
	statuses map[string]StatusDelta
	views    map[StatusViewPair]struct{}

	stopCh chan struct{}
	doneCh chan struct{}
	closed bool
}

func NewCounterFlusher(writer CounterBatchWriter, logger *slog.Logger, interval time.Duration) *CounterFlusher {
	if interval <= 0 {
		interval = DefaultFlushInterval
	}
	f := &CounterFlusher{
		writer:   writer,
		logger:   logger,
		interval: interval,
		users:    make(map[string]UserDelta),
		statuses: make(map[string]StatusDelta),
		views:    make(map[StatusViewPair]struct{}),
		stopCh:   make(chan struct{}),
		doneCh:   make(chan struct{}),
	}
	go f.runLoop()
	return f
}

func (f *CounterFlusher) AddUserFollowers(userID string, delta int64) {
	if f == nil || userID == "" || delta == 0 {
		return
	}
	f.mu.Lock()
	d := f.users[userID]
	d.Followers += delta
	f.users[userID] = d
	f.mu.Unlock()
}

func (f *CounterFlusher) AddUserFollowing(userID string, delta int64) {
	if f == nil || userID == "" || delta == 0 {
		return
	}
	f.mu.Lock()
	d := f.users[userID]
	d.Following += delta
	f.users[userID] = d
	f.mu.Unlock()
}

func (f *CounterFlusher) AddUserActiveStatuses(userID string, delta int64) {
	if f == nil || userID == "" || delta == 0 {
		return
	}
	f.mu.Lock()
	d := f.users[userID]
	d.ActiveStatuses += delta
	f.users[userID] = d
	f.mu.Unlock()
}

func (f *CounterFlusher) RecordStatusView(statusID, viewerID string) {
	if f == nil || statusID == "" {
		return
	}
	f.mu.Lock()
	d := f.statuses[statusID]
	d.Views++
	f.statuses[statusID] = d
	if viewerID != "" {
		f.views[StatusViewPair{StatusID: statusID, ViewerID: viewerID}] = struct{}{}
	}
	f.mu.Unlock()
}

func (f *CounterFlusher) AddStatusDelta(statusID string, delta StatusDelta) {
	if f == nil || statusID == "" || delta.isZero() {
		return
	}
	f.mu.Lock()
	cur := f.statuses[statusID]
	cur.Views += delta.Views
	cur.UniqueViewers += delta.UniqueViewers
	cur.Reactions += delta.Reactions
	cur.Comments += delta.Comments
	cur.Replies += delta.Replies
	cur.Shares += delta.Shares
	cur.Rewatches += delta.Rewatches
	cur.ProfileVisits += delta.ProfileVisits
	cur.FastSkips += delta.FastSkips
	cur.Reports += delta.Reports
	f.statuses[statusID] = cur
	f.mu.Unlock()
}

func (f *CounterFlusher) PendingUserDelta(userID string) UserDelta {
	if f == nil || userID == "" {
		return UserDelta{}
	}
	f.mu.Lock()
	d := f.users[userID]
	f.mu.Unlock()
	return d
}

func (f *CounterFlusher) PendingStatusDelta(statusID string) StatusDelta {
	if f == nil || statusID == "" {
		return StatusDelta{}
	}
	f.mu.Lock()
	d := f.statuses[statusID]
	f.mu.Unlock()
	return d
}

func (f *CounterFlusher) FlushNow(ctx context.Context) error {
	if f == nil || f.writer == nil {
		return nil
	}
	f.mu.Lock()
	if len(f.users) == 0 && len(f.statuses) == 0 && len(f.views) == 0 {
		f.mu.Unlock()
		return nil
	}
	users := f.users
	statuses := f.statuses
	viewsSet := f.views
	f.users = make(map[string]UserDelta)
	f.statuses = make(map[string]StatusDelta)
	f.views = make(map[StatusViewPair]struct{})
	f.mu.Unlock()

	views := make([]StatusViewPair, 0, len(viewsSet))
	for pair := range viewsSet {
		views = append(views, pair)
	}

	if err := f.writer.FlushBatch(ctx, users, statuses, views); err != nil {
		// Re-queue deltas so transient DB hiccups never drop counts.
		f.requeue(users, statuses, views)
		if f.logger != nil {
			f.logger.Error("counter_flush_failed", "error", err.Error(), "users", len(users), "statuses", len(statuses))
		}
		return err
	}
	return nil
}

func (f *CounterFlusher) requeue(users map[string]UserDelta, statuses map[string]StatusDelta, views []StatusViewPair) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for uid, d := range users {
		cur := f.users[uid]
		cur.Followers += d.Followers
		cur.Following += d.Following
		cur.ActiveStatuses += d.ActiveStatuses
		f.users[uid] = cur
	}
	for sid, d := range statuses {
		cur := f.statuses[sid]
		cur.Views += d.Views
		cur.UniqueViewers += d.UniqueViewers
		cur.Reactions += d.Reactions
		cur.Comments += d.Comments
		cur.Replies += d.Replies
		cur.Shares += d.Shares
		cur.Rewatches += d.Rewatches
		cur.ProfileVisits += d.ProfileVisits
		cur.FastSkips += d.FastSkips
		cur.Reports += d.Reports
		f.statuses[sid] = cur
	}
	for _, pair := range views {
		f.views[pair] = struct{}{}
	}
}

func (f *CounterFlusher) runLoop() {
	defer close(f.doneCh)
	ticker := time.NewTicker(f.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = f.FlushNow(ctx)
			cancel()
		case <-f.stopCh:
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = f.FlushNow(ctx)
			cancel()
			return
		}
	}
}

func (f *CounterFlusher) Close() {
	if f == nil {
		return
	}
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return
	}
	f.closed = true
	close(f.stopCh)
	f.mu.Unlock()
	<-f.doneCh
}
