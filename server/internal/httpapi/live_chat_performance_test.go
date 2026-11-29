package httpapi_test

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/livechat"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	liveReadBudget = 20 * time.Millisecond
	liveWakeBudget = 50 * time.Millisecond
)

// seedLiveFixture gives a workspace of the activity fixture (5,000 conversations) a help chat channel
// with 200 live chats, 20 of them going, of 50 messages each (visitor lines and team replies). It
// returns the conversations of the going chats and one of their sessions.
func seedLiveFixture(t *testing.T, pool *pgxpool.Pool, workspaceName string) (workspace string, active []string, session string) {
	t.Helper()
	ctx := context.Background()
	seedActivityFixture(t, pool, workspaceName, "", "")
	if err := pool.QueryRow(ctx, `SELECT id::text FROM workspaces WHERE name=$1`, workspaceName).Scan(&workspace); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(ctx, `WITH ch AS (INSERT INTO channels(workspace_id,type,name) VALUES($1,'help_chat','Fixture chat') RETURNING id),
			h AS (INSERT INTO help_chat_channels(workspace_id,channel_id,live) SELECT $1,id,true FROM ch),
			c AS (SELECT id,row_number() OVER (ORDER BY created_at DESC) AS n FROM conversations WHERE workspace_id=$1 ORDER BY created_at DESC LIMIT 200),
			s AS (INSERT INTO ai_chat_sessions(workspace_id,channel_id,token_hash,surface,status,conversation_id)
				SELECT $1,ch.id,sha256(($1::text||c.n)::bytea),'widget','handed_off',c.id FROM c,ch RETURNING id,conversation_id,channel_id)
		INSERT INTO live_chats(workspace_id,session_id,channel_id,conversation_id,requested_at,started_as,answered_at,ended_at,ended_by)
			SELECT $1,s.id,s.channel_id,s.conversation_id,now()-interval '1 hour',
				'waiting',now()-interval '59 minutes',CASE WHEN c.n>20 THEN now()-interval '50 minutes' END,CASE WHEN c.n>20 THEN 'visitor' END
			FROM s JOIN c ON c.id=s.conversation_id`, workspace)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO messages(workspace_id,conversation_id,kind,body,channel_meta,created_at)
		SELECT $1,l.conversation_id,CASE WHEN k%2=0 THEN 'incoming' ELSE 'outgoing' END,'Live line '||k,
			CASE WHEN k%2=0 THEN '{"live":true}'::jsonb END,now()-((60-k)||' seconds')::interval
		FROM live_chats l, generate_series(1,50) k WHERE l.workspace_id=$1`, workspace); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO live_chat_visitors(workspace_id,session_id,seen_at) SELECT workspace_id,session_id,now() FROM live_chats WHERE workspace_id=$1 AND ended_at IS NULL`, workspace); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT conversation_id::text,session_id::text FROM live_chats WHERE workspace_id=$1 AND ended_at IS NULL ORDER BY requested_at`, workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var conversation string
		if err := rows.Scan(&conversation, &session); err != nil {
			t.Fatal(err)
		}
		active = append(active, conversation)
	}
	return workspace, active, session
}

func p95(durations []time.Duration) time.Duration {
	sort.Slice(durations, func(left, right int) bool { return durations[left] < durations[right] })
	return durations[len(durations)*95/100-1]
}

// TestLiveChatReadLatencyBudget times the store reads behind a visitor's GET /chat/live (its chat and
// timeline) and the team's GET /api/v1/live-chats, each at most 20 ms p95: 2 workspaces of 5,000
// conversations, 200 live chats each (20 going), 50 lines a chat; 10 warm-up calls, then 200 timed.
func TestLiveChatReadLatencyBudget(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	createSession(t, api, service, "Live Budget A", "admin-a@live-budget.example.com")
	createSession(t, api, service, "Live Budget B", "admin-b@live-budget.example.com")
	workspace, active, session := seedLiveFixture(t, pool, "Live Budget A")
	seedLiveFixture(t, pool, "Live Budget B")
	ctx := context.Background()
	for _, table := range []string{"conversations", "messages", "live_chats", "live_chat_visitors"} {
		if _, err := pool.Exec(ctx, `ANALYZE `+table); err != nil {
			t.Fatal(err)
		}
	}
	data := store.New(pool)
	since := time.Now().UTC().Add(-20 * time.Second)
	visitor := func() time.Duration {
		started := time.Now()
		chat, found, err := data.LiveChatOf(ctx, workspace, session)
		if err != nil || !found {
			t.Fatalf("live chat: %v found=%v", err, found)
		}
		lines, err := data.LiveTimeline(ctx, workspace, chat.ConversationID, chat.HandoffAt(), &since, chat.HandoffID)
		if err != nil || len(lines) == 0 {
			t.Fatalf("timeline: %v (%d lines)", err, len(lines))
		}
		return time.Since(started)
	}
	team := func() time.Duration {
		started := time.Now()
		chats, err := data.ActiveLiveChats(ctx, workspace, &since)
		if err != nil || len(chats) != len(active) {
			t.Fatalf("live chats: %v (%d, want %d)", err, len(chats), len(active))
		}
		return time.Since(started)
	}
	for name, read := range map[string]func() time.Duration{"visitor": visitor, "team": team} {
		for range 10 {
			read()
		}
		durations := make([]time.Duration, 200)
		for i := range durations {
			durations[i] = read()
		}
		got := p95(durations)
		t.Logf("live chat %s read p95=%s", name, got)
		if got > liveReadBudget {
			t.Errorf("live chat %s read p95 %s exceeds %s", name, got, liveReadBudget)
		}
	}
}

// TestLiveChatWakeLatencyBudget holds commit to waiter-return at most 50 ms p95: 50 waiters on 50
// conversations of 2 workspaces, 100 commits that notify one of them. A waiter of the other workspace
// never wakes for it.
func TestLiveChatWakeLatencyBudget(t *testing.T) {
	pool := testPool(t)
	if err := database.Migrate(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	hub := livechat.New(database.New(pool))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { hub.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	<-hub.Ready()
	keys := make([][2]string, 50)
	for i := range keys {
		keys[i] = [2]string{[]string{"ws-a", "ws-b"}[i%2], "conv-" + string(rune('a'+i%26)) + string(rune('a'+i/26))}
	}
	durations := make([]time.Duration, 0, 100)
	for round := range 100 {
		target := keys[round%len(keys)]
		woken := make([]chan struct{}, len(keys))
		for i, key := range keys {
			ch, err := hub.Subscribe(key[0], key[1])
			if err != nil {
				t.Fatal(err)
			}
			woken[i] = ch
		}
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `SELECT pg_notify($1,$2)`, store.LiveNotifyChannel, target[0]+":"+target[1]); err != nil {
			t.Fatal(err)
		}
		committed := time.Now()
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if woke, _ := livechat.Hold(ctx, woken[round%len(keys)], time.Second); !woke {
			t.Fatalf("round %d: the waiter did not wake", round)
		}
		durations = append(durations, time.Since(committed))
		for i, key := range keys {
			if key[0] != target[0] {
				select {
				case <-woken[i]:
					t.Fatalf("round %d: a waiter of %s woke for %s", round, key[0], target[0])
				default:
				}
			}
			hub.Unsubscribe(key[0], key[1], woken[i])
		}
	}
	got := p95(durations)
	t.Logf("live chat wake p95=%s", got)
	if got > liveWakeBudget {
		t.Fatalf("commit to waiter-return p95 %s exceeds %s", got, liveWakeBudget)
	}
}
