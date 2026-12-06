package httpapi_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/channels/channeltest"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

// What Colliedesk sends by itself (AI auto-send, rating requests, chat status notices, received notices)
// skips a conversation kept in sync with Freshdesk (#98): the team still answers there. Nothing goes to
// the customer, nothing is tried again forever, what the customer wrote is kept, and once the team
// switches or stops the sync, the next one goes out as usual.

// keepInSync starts an import of workspace kept in sync with Freshdesk, syncing, and returns its id.
func keepInSync(t *testing.T, pool *pgxpool.Pool, workspace string) string {
	t.Helper()
	var job string
	if err := pool.QueryRow(context.Background(), `INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,state,phase,options,status,report,
			started_at,full_pass_finished_at,sync_watermark,last_synced_at,next_run_at)
		VALUES($1,'import','freshdesk','synced.freshdesk.com','freshdesk:account:4242','syncing','sync','{"keep_in_sync":true}','OK','{"status":"OK"}',
			now(),now(),now(),now(),now()+interval '5 minutes') RETURNING id::text`, workspace).Scan(&job); err != nil {
		t.Fatal(err)
	}
	return job
}

// syncedTicket makes conversation one the sync brought in, as Freshdesk ticket number.
func syncedTicket(t *testing.T, pool *pgxpool.Pool, workspace, conversation, number string) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE conversations SET origin=jsonb_build_object('system','freshdesk','external_id',$2::text) WHERE id=$1`, conversation, number); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status) VALUES($1,'freshdesk:account:4242','ticket',$2,$3,'done')`,
		workspace, number, conversation); err != nil {
		t.Fatal(err)
	}
}

// switchSync is I have switched, as the switch route leaves the job.
func switchSync(t *testing.T, pool *pgxpool.Pool, job string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `UPDATE import_jobs SET phase='switch', state='queued', switched_at=now() WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
}

func TestAIAutoSendSkipsAConversationKeptInSyncUntilTheTeamSwitches(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	job := keepInSync(t, d.pool, d.workspaceA)
	conversation, draft := d.heldDraft(t)
	syncedTicket(t, d.pool, d.workspaceA, conversation, "501")
	d.dueNow(t, draft.ID)
	d.sendDue(t)
	row := d.autoSendOf(t, draft.ID)
	if row.Reason == nil || *row.Reason != "synced_from_freshdesk" || row.StoppedAt == nil || outgoing(t, d, conversation) != "0" {
		t.Fatalf("held reply on a synced conversation = %+v, %s sent", row, outgoing(t, d, conversation))
	}
	// Not tried again: the draft stays for a person, and the next tick sends nothing.
	d.sendDue(t)
	if again := d.autoSendOf(t, draft.ID); outgoing(t, d, conversation) != "0" || *again.StoppedAt != *row.StoppedAt || again.Outcome != nil {
		t.Fatalf("the skipped reply was tried again: %+v", again)
	}
	if n := queryString(t, d.pool, `SELECT count(*)::text FROM messages WHERE conversation_id=$1 AND kind='incoming'`, conversation); n != "1" {
		t.Fatalf("the customer's mail: %s messages", n)
	}
	// Once the team switched, the next held reply goes out.
	switchSync(t, d.pool, job)
	after, next := d.heldDraft(t)
	syncedTicket(t, d.pool, d.workspaceA, after, "502")
	d.dueNow(t, next.ID)
	d.sendDue(t)
	if row := d.autoSendOf(t, next.ID); row.Outcome == nil || *row.Outcome != "auto_sent" || outgoing(t, d, after) != "1" {
		t.Fatalf("held reply after the switch = %+v", row)
	}
}

func TestARatingRequestSkipsAConversationKeptInSyncUntilTheTeamSwitches(t *testing.T) {
	d := newRatingDesk(t)
	job := keepInSync(t, d.pool, d.workspaceA)
	conversation := d.answered(t, d.adminA, d.secretA, "Order 4521 never arrived")
	syncedTicket(t, d.pool, d.workspaceA, conversation, "601")
	d.resolve(t, conversation)
	before := queryString(t, d.pool, `SELECT count(*)::text FROM messages WHERE conversation_id=$1 AND kind='outgoing'`, conversation)
	d.wait(61 * time.Minute)
	d.sendDue(t)
	rows := d.surveys(t, conversation)
	if len(rows) != 1 || rows[0].State != "cancelled" || rows[0].CancelReason == nil || *rows[0].CancelReason != "not_asked" || rows[0].MessageID != nil {
		t.Fatalf("rating request on a synced conversation = %+v", rows)
	}
	if after := queryString(t, d.pool, `SELECT count(*)::text FROM messages WHERE conversation_id=$1 AND kind='outgoing'`, conversation); after != before {
		t.Fatalf("outgoing messages went from %s to %s", before, after)
	}
	if sent := d.sendDue(t); sent != 0 {
		t.Fatalf("the skipped request was tried again: %d", sent)
	}
	// Once the team switched, the next resolve asks for a rating.
	switchSync(t, d.pool, job)
	next := d.answered(t, d.adminA, d.secretA, "Order 4522 never arrived")
	syncedTicket(t, d.pool, d.workspaceA, next, "602")
	d.resolve(t, next)
	d.wait(61 * time.Minute)
	d.sendDue(t)
	if rows := d.surveys(t, next); len(rows) != 1 || rows[0].State != "sent" {
		t.Fatalf("rating request after the switch = %+v", rows)
	}
}

func TestAChatStatusNoticeSkipsAConversationKeptInSyncUntilTheTeamSwitches(t *testing.T) {
	loop := channeltest.NewLoopback(statusChat, channels.Async)
	pool := testPool(t)
	if _, err := pool.Exec(context.Background(), `INSERT INTO channel_types(type,connectable) VALUES($1,true)`, string(statusChat)); err != nil {
		t.Fatal(err)
	}
	api, service, _, _ := testAPIOnPool(t, pool, func(config *httpapi.Config) { config.ExtraChannelTypes = []channels.Adapter{loop} })
	admin := createSession(t, api, service, "Synced Status Desk", "admin@synced-status.example.com")
	workspace := workspaceID(t, api, admin)
	response := request(t, api, http.MethodPost, "/api/v1/channels", map[string]any{"type": string(statusChat), "config": map[string]any{"account": "synced-status"},
		"settings": map[string]any{"notices": map[string]any{"status_resolved": "{ref}: fixed."}}}, admin, nil)
	if response.Code != http.StatusCreated {
		t.Fatalf("channel: %d %s", response.Code, response.Body.String())
	}
	var channel struct {
		ID string `json:"id"`
	}
	decode(t, response, &channel)
	contact := create(t, api, admin, "/api/v1/contacts", map[string]any{"name": "Ada", "email": "ada@synced-status.example.com"})
	conversation := create(t, api, admin, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Printer"})
	if _, err := pool.Exec(context.Background(), `WITH thread AS (
			INSERT INTO channel_threads(workspace_id,channel_id,kind,external_id) SELECT workspace_id,$2::uuid,'direct','user:ada' FROM conversations WHERE id=$1 RETURNING workspace_id,id),
		item AS (INSERT INTO channel_thread_items(workspace_id,channel_id,thread_id,direction,role,body,disposition,occurred_at)
			SELECT workspace_id,$2::uuid,id,'in','customer','it jams','conversation',now() FROM thread RETURNING workspace_id,id)
		INSERT INTO conversation_thread_items(workspace_id,conversation_id,item_id,reason) SELECT workspace_id,$1::uuid,id,'opened' FROM item`, conversation, channel.ID); err != nil {
		t.Fatal(err)
	}
	job := keepInSync(t, pool, workspace)
	syncedTicket(t, pool, workspace, conversation, "701")
	notices := func() string {
		t.Helper()
		return queryString(t, pool, `SELECT count(*)::text FROM messages WHERE conversation_id=$1 AND notice_kind='status_resolved'`, conversation)
	}
	setStatus := func(status string) {
		t.Helper()
		if response := request(t, api, http.MethodPatch, "/api/v1/conversations/"+conversation, map[string]any{"status": status}, admin, nil); response.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", status, response.Code, response.Body.String())
		}
	}
	// The status changes; the customer is not told (Freshdesk tells them until the team switches).
	setStatus("resolved")
	if got := queryString(t, pool, `SELECT status FROM conversations WHERE id=$1`, conversation); got != "resolved" || notices() != "0" {
		t.Fatalf("resolve on a synced chat: status %s, %s notices", got, notices())
	}
	if n := queryString(t, pool, `SELECT count(*)::text FROM channel_outbox o JOIN messages m ON m.id=o.message_id WHERE m.conversation_id=$1`, conversation); n != "0" {
		t.Fatalf("%s deliveries queued for a synced chat", n)
	}
	// Once the team switched, the next resolve tells the customer.
	setStatus("open")
	switchSync(t, pool, job)
	setStatus("resolved")
	if notices() != "1" {
		t.Fatalf("notices after the switch = %s", notices())
	}
}
