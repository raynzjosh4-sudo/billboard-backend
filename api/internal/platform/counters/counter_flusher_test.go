package counters

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeBatchWriter struct {
	mu       sync.Mutex
	failNext bool
	users    map[string]UserDelta
	statuses map[string]StatusDelta
	views    int
	flushes  int
}

func (f *fakeBatchWriter) FlushBatch(_ context.Context, users map[string]UserDelta, statuses map[string]StatusDelta, views []StatusViewPair) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failNext {
		f.failNext = false
		return errors.New("transient error")
	}
	f.flushes++
	f.users = users
	f.statuses = statuses
	f.views += len(views)
	return nil
}

func TestCounterFlusherBatchesAndRequeuesOnError(t *testing.T) {
	w := &fakeBatchWriter{}
	flusher := NewCounterFlusher(w, nil, 10*time.Second)
	defer flusher.Close()

	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			flusher.AddUserFollowers("u1", 1)
			flusher.RecordStatusView("s1", "viewer-1")
			flusher.AddStatusDelta("s1", StatusDelta{Shares: 1, Reactions: 1})
		}()
	}
	wg.Wait()

	if got := flusher.PendingUserDelta("u1").Followers; got != 100 {
		t.Fatalf("expected 100 pending followers, got %d", got)
	}

	w.failNext = true
	if err := flusher.FlushNow(context.Background()); err == nil {
		t.Fatal("expected error when writer fails")
	}
	if got := flusher.PendingStatusDelta("s1").Views; got != 100 {
		t.Fatalf("expected requeued 100 views, got %d", got)
	}

	if err := flusher.FlushNow(context.Background()); err != nil {
		t.Fatalf("unexpected flush error: %v", err)
	}
	if w.users["u1"].Followers != 100 || w.statuses["s1"].Views != 100 || w.statuses["s1"].Shares != 100 {
		t.Fatalf("unexpected flushed batch: users=%+v statuses=%+v", w.users, w.statuses)
	}
	if w.views != 1 {
		t.Fatalf("expected 1 deduplicated view pair, got %d", w.views)
	}
}
