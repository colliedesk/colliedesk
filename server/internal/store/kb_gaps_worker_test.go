package store_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// waitForAnEmptyGapQueue waits until the gaps job has taken every queued signal, or fails after five
// seconds.
func waitForAnEmptyGapQueue(t *testing.T, pool *pgxpool.Pool, what string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var queued int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM kb_gap_pending`).Scan(&queued); err != nil {
			t.Fatal(err)
		}
		if queued == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d signals still queued 5 s after %s: the gaps job did not run again", queued, what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A signal shows within a minute (docs/user/knowledge-base.md): `serve` runs the gaps job every
// KBGapsEvery, which is at most a minute, and the job keeps running every interval, not once. The
// first signal is grouped by the pass the job makes as it starts; the second is queued only after
// that, so only a later tick can group it. Ending the context ends the job.
func TestTheGapsJobRunsAtLeastOnceAMinute(t *testing.T) {
	if store.KBGapsEvery <= 0 || store.KBGapsEvery > time.Minute {
		t.Fatalf("KBGapsEvery = %v, want at most a minute", store.KBGapsEvery)
	}
	pool := databasetest.Pool(t)
	s := store.New(pool)
	workspace := testWorkspace(t, pool, "kb-gaps-ticks")

	var mu sync.Mutex
	var failed []error
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	searchFindingNothing(t, s, workspace, "refund policy")
	go func() {
		defer close(done)
		s.RunKBGaps(ctx, 50*time.Millisecond, func(err error) {
			mu.Lock()
			defer mu.Unlock()
			failed = append(failed, err)
		})
	}()
	waitForAnEmptyGapQueue(t, pool, "the job started")
	searchFindingNothing(t, s, workspace, "shipping to canada")
	waitForAnEmptyGapQueue(t, pool, "the second signal was queued")

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the gaps job still runs 5 s after its context ended")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(failed) > 0 {
		t.Fatalf("the gaps job logged errors: %v", failed)
	}
	wantGaps(t, storedGaps(t, pool, workspace),
		gapRow{title: "refund policy", status: "open", askers: 1, signals: 1},
		gapRow{title: "shipping to canada", status: "open", askers: 1, signals: 1})
}
