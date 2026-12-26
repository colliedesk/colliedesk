package webhooks_test

import (
	"context"
	"slices"
	"testing"
	"time"
)

// TestWebhookClaimLatencyBudget: with 100,000 rows in the log, half of them waiting, over 100
// workspaces, finding what to send next takes at most 50 ms (docs/internals/performance.md).
func TestWebhookClaimLatencyBudget(t *testing.T) {
	e := newEnv(t)
	e.exec(t, `INSERT INTO workspaces(slug,name) SELECT 'bulk-'||g,'Bulk '||g FROM generate_series(1,100) g`)
	e.exec(t, `INSERT INTO webhooks(workspace_id,name,url,events,sealed_secret,sealed_key_id)
		SELECT w.id,'CRM','https://hooks.example.com/x',ARRAY['conversation.created'],'\x00','k1' FROM workspaces w, generate_series(1,2) WHERE w.slug LIKE 'bulk-%'`)
	e.exec(t, `INSERT INTO webhook_deliveries(workspace_id,webhook_id,event_id,type,occurred_at,status,next_attempt_at,created_at)
		SELECT h.workspace_id,h.id,gen_random_uuid(),'conversation.created',now(),CASE WHEN g%2=0 THEN 'queued' ELSE 'sent' END,now()-g*interval '1 second',now()-g*interval '1 second'
		FROM webhooks h, generate_series(1,500) g`)
	e.exec(t, `ANALYZE webhook_deliveries`)
	e.exec(t, `ANALYZE webhooks`)
	e.at(time.Now().UTC().Add(time.Minute))
	var times []time.Duration
	for range 30 {
		started := time.Now()
		claims, err := e.store.ClaimDueWebhooks(context.Background(), e.clock(), 8, time.Minute)
		times = append(times, time.Since(started))
		if err != nil || len(claims) != 8 {
			t.Fatalf("claimed %d: %v", len(claims), err)
		}
		e.exec(t, `UPDATE webhook_deliveries SET locked_until=NULL,claim_token=NULL WHERE status='queued' AND locked_until IS NOT NULL`)
	}
	slices.Sort(times)
	p50, p95 := times[len(times)/2], times[len(times)*95/100]
	t.Logf("claim with 100,000 rows: p50 %s, p95 %s", p50, p95)
	if p95 > 50*time.Millisecond {
		t.Errorf("claim p95 = %s, budget 50ms", p95)
	}
}

// TestDeletingConversationsStaysFastWithALongWebhookLog: undoing an import deletes many conversations
// at once, and each takes its own rows out of the log.
func TestDeletingConversationsStaysFastWithALongWebhookLog(t *testing.T) {
	e := newEnv(t)
	e.exec(t, `WITH k AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Cleo','cleo@customer.example') RETURNING id)
		INSERT INTO conversations(workspace_id,contact_id,subject) SELECT $1,k.id,'Bulk '||g FROM k, generate_series(1,5000) g`, e.ws)
	hook, _ := e.hook(t, "https://hooks.example.com/x")
	e.exec(t, `INSERT INTO webhook_deliveries(workspace_id,webhook_id,event_id,type,conversation_id,occurred_at,status)
		SELECT c.workspace_id,$2,gen_random_uuid(),'conversation.created',c.id,now(),'sent' FROM conversations c, generate_series(1,20) WHERE c.workspace_id=$1`, e.ws, hook.ID)
	e.exec(t, `ANALYZE webhook_deliveries`)
	e.exec(t, `ANALYZE conversations`)
	started := time.Now()
	e.exec(t, `DELETE FROM conversations WHERE workspace_id=$1`, e.ws)
	took := time.Since(started)
	t.Logf("deleting 5,000 conversations with 100,000 log rows: %s", took)
	// Without the index on the log's conversation this takes minutes.
	if took > 10*time.Second {
		t.Errorf("took %s", took)
	}
	if left := e.text(t, `SELECT count(*)::text FROM webhook_deliveries`); left != "0" {
		t.Errorf("%s log rows left", left)
	}
}
