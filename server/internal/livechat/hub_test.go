package livechat_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/livechat"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

func runHub(t *testing.T) (*livechat.Hub, *pgxpool.Pool) {
	t.Helper()
	pool := databasetest.Pool(t)
	hub := livechat.New(database.New(pool))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { hub.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	select {
	case <-hub.Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("the hub never listened")
	}
	return hub, pool
}

func notify(t *testing.T, pool *pgxpool.Pool, payload string, commit bool) {
	t.Helper()
	tx, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(context.Background(), `SELECT pg_notify($1,$2)`, store.LiveNotifyChannel, payload); err != nil {
		t.Fatal(err)
	}
	if commit {
		err = tx.Commit(context.Background())
	} else {
		err = tx.Rollback(context.Background())
	}
	if err != nil {
		t.Fatal(err)
	}
}

// A waiter wakes when its conversation is notified, once the writer commits; a waiter of another
// conversation does not, and the workspace's agents' waiter hears every conversation of it.
func TestAWaiterWakesOnlyForItsConversationAfterCommit(t *testing.T) {
	hub, pool := runHub(t)
	mine, _ := hub.Subscribe("ws-a", "conv-1")
	other, _ := hub.Subscribe("ws-a", "conv-2")
	agents, _ := hub.Subscribe("ws-a", "")
	stranger, _ := hub.Subscribe("ws-b", "")
	notify(t, pool, "ws-a:conv-1", true)
	if woke, _ := livechat.Hold(context.Background(), mine, 2*time.Second); !woke {
		t.Fatal("the conversation's waiter did not wake")
	}
	if woke, _ := livechat.Hold(context.Background(), agents, 2*time.Second); !woke {
		t.Fatal("the workspace's waiter did not wake")
	}
	for name, ch := range map[string]chan struct{}{"another conversation": other, "another workspace": stranger} {
		if woke, _ := livechat.Hold(context.Background(), ch, 200*time.Millisecond); woke {
			t.Fatalf("the waiter of %s woke", name)
		}
	}
}

// A write that rolls back notifies nobody.
func TestARolledBackWriteWakesNobody(t *testing.T) {
	hub, pool := runHub(t)
	ch, _ := hub.Subscribe("ws-a", "conv-1")
	notify(t, pool, "ws-a:conv-1", false)
	if woke, _ := livechat.Hold(context.Background(), ch, 300*time.Millisecond); woke {
		t.Fatal("a rolled-back write woke the waiter")
	}
}

// flakyListener loses its connection once, then listens.
type flakyListener struct {
	mu    sync.Mutex
	calls int
	lost  chan struct{}
}

func (f *flakyListener) ListenPayload(ctx context.Context, _ string, deliver func(string)) error {
	f.mu.Lock()
	f.calls++
	calls := f.calls
	f.mu.Unlock()
	deliver("")
	if calls == 1 {
		<-f.lost
		return errors.New("connection reset")
	}
	<-ctx.Done()
	return ctx.Err()
}

// A listener that lost its connection may have missed notifications: every waiter wakes, and reads again.
func TestAReconnectedListenerWakesEveryWaiter(t *testing.T) {
	listener := &flakyListener{lost: make(chan struct{})}
	hub := livechat.New(listener)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go hub.Run(ctx)
	<-hub.Ready()
	a, _ := hub.Subscribe("ws-a", "conv-1")
	b, _ := hub.Subscribe("ws-b", "")
	close(listener.lost)
	for _, ch := range []chan struct{}{a, b} {
		if woke, _ := livechat.Hold(context.Background(), ch, 3*time.Second); !woke {
			t.Fatal("a waiter did not wake after the reconnect")
		}
	}
}

// Past the cap a wait is refused at once, and a freed place takes the next one. Waiters hold no
// database connection: 500 of them leave the pool as it was.
func TestWaitersOverTheCapAreRefused(t *testing.T) {
	hub, pool := runHub(t)
	hub.WithMax(500)
	before := pool.Stat().AcquiredConns()
	held := make([]chan struct{}, 0, 500)
	for range 500 {
		ch, err := hub.Subscribe("ws-a", "conv-1")
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, ch)
	}
	if acquired := pool.Stat().AcquiredConns(); acquired != before {
		t.Fatalf("500 waiters hold %d connections, %d before", acquired, before)
	}
	if _, err := hub.Wait(context.Background(), "ws-a", "conv-2", time.Second); !errors.Is(err, livechat.ErrBusy) {
		t.Fatalf("wait over the cap: %v, want ErrBusy", err)
	}
	hub.Unsubscribe("ws-a", "conv-1", held[0])
	if _, err := hub.Subscribe("ws-a", "conv-2"); err != nil {
		t.Fatalf("a freed place: %v", err)
	}
}

// A draft's notification wakes only the request waiting for that draft: not the team's live chat
// list, which would read again for every draft the AI writes.
func TestADraftNotificationWakesOnlyItsWaiter(t *testing.T) {
	hub, pool := runHub(t)
	mine, _ := hub.Subscribe("ws-a", "draft:d1")
	other, _ := hub.Subscribe("ws-a", "draft:d2")
	agents, _ := hub.Subscribe("ws-a", "")
	stranger, _ := hub.Subscribe("ws-b", "draft:d1")
	notify(t, pool, "ws-a:draft:d1", true)
	if woke, _ := livechat.Hold(context.Background(), mine, 2*time.Second); !woke {
		t.Fatal("the draft's waiter did not wake")
	}
	for name, ch := range map[string]chan struct{}{"another draft": other, "the team's live chat list": agents, "another workspace": stranger} {
		if woke, _ := livechat.Hold(context.Background(), ch, 200*time.Millisecond); woke {
			t.Fatalf("the waiter of %s woke", name)
		}
	}
}
