package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
)

// syncDesk is two workspaces on a pool of one connection (a check that borrowed a second connection
// while the reply's transaction holds the first would hang). Workspace A has an import kept in sync with
// Freshdesk, a conversation it brought (ticket 42) and one made in Colliedesk; B has one of its own.
type syncDesk struct {
	api                         http.Handler
	pool                        *pgxpool.Pool
	adminA, adminB              string
	job, synced, local, otherWS string
}

func newSyncDesk(t *testing.T) syncDesk {
	t.Helper()
	pool := databasetest.PoolWith(t, func(config *pgxpool.Config) { config.MaxConns = 1 })
	api, service, _, _ := testAPIOnPool(t, pool, nil)
	d := syncDesk{api: api, pool: pool}
	d.adminA = createSession(t, api, service, "Sync Alpha", "admin@sync-alpha.example.com")
	d.adminB = createSession(t, api, service, "Sync Bravo", "admin@sync-bravo.example.com")
	contact := create(t, api, d.adminA, "/api/v1/contacts", map[string]any{"name": "Ada", "email": "ada@sync.example.com"})
	d.synced = create(t, api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "From Freshdesk"})
	d.local = create(t, api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Made here"})
	contactB := create(t, api, d.adminB, "/api/v1/contacts", map[string]any{"name": "Bo", "email": "bo@sync.example.com"})
	d.otherWS = create(t, api, d.adminB, "/api/v1/conversations", map[string]any{"contact_id": contactB, "subject": "Bravo's"})
	ctx := context.Background()
	workspace := workspaceID(t, api, d.adminA)
	if _, err := pool.Exec(ctx, `UPDATE conversations SET origin='{"system":"freshdesk","external_id":"42"}', channel='imported' WHERE id=$1`, d.synced); err != nil {
		t.Fatal(err)
	}
	// B's conversation carries the same Freshdesk ticket number: only A's import holds A's.
	if _, err := pool.Exec(ctx, `UPDATE conversations SET origin='{"system":"freshdesk","external_id":"42"}', channel='imported' WHERE id=$1`, d.otherWS); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status) VALUES($1,'freshdesk:account:777','ticket','42',$2,'done')`,
		workspace, d.synced); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,state,phase,options,status,report,started_at,sync_watermark,last_synced_at,next_run_at)
		VALUES($1,'import','freshdesk','acme.freshdesk.com','freshdesk:account:777','syncing','sync','{"keep_in_sync":true}','OK','{"status":"OK"}',now(),now(),now(),now()+interval '5 minutes')
		RETURNING id::text`, workspace).Scan(&d.job); err != nil {
		t.Fatal(err)
	}
	return d
}

func (d syncDesk) reply(t *testing.T, conversation, kind, token string) *http.Response {
	t.Helper()
	response := request(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/messages", map[string]any{"kind": kind, "body": "Hello"}, token, nil)
	return response.Result()
}

func (d syncDesk) syncedFrom(t *testing.T, conversation, token string) string {
	t.Helper()
	response := request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation, nil, token, nil)
	validateContractResponse(t, newRequest(t, http.MethodGet, "/api/v1/conversations/"+conversation, nil, token, nil), response)
	var body struct {
		SyncedFrom *string `json:"synced_from"`
	}
	decode(t, response, &body)
	if body.SyncedFrom == nil {
		return ""
	}
	return *body.SyncedFrom
}

func TestAReplyToASyncedConversationIsRefusedUntilTheTeamSwitches(t *testing.T) {
	d := newSyncDesk(t)
	refused := request(t, d.api, http.MethodPost, "/api/v1/conversations/"+d.synced+"/messages", map[string]any{"kind": "outgoing", "body": "Hello"}, d.adminA, nil)
	if refused.Code != http.StatusConflict || !strings.Contains(refused.Body.String(), `"code":"synced_from_freshdesk"`) ||
		!strings.Contains(refused.Body.String(), "Reply in Freshdesk") || !strings.Contains(refused.Body.String(), `"import_id":"`+d.job+`"`) ||
		!strings.Contains(refused.Body.String(), "/api/v1/imports/"+d.job+"/switch") {
		t.Fatalf("reply on a synced conversation: %d %s", refused.Code, refused.Body.String())
	}
	validateContractResponse(t, newRequest(t, http.MethodPost, "/api/v1/conversations/"+d.synced+"/messages", map[string]any{"kind": "outgoing", "body": "Hello"}, d.adminA, nil), refused)
	var stored int
	if err := d.pool.QueryRow(context.Background(), `SELECT count(*) FROM messages WHERE conversation_id=$1`, d.synced).Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("the refused reply stored %d messages (%v)", stored, err)
	}
	// A reply with files is refused the same way, and stores none of them.
	multipart := serve(d.api, multipartMessage(t, d.synced, d.adminA, "outgoing", "Hello", []upload{{"log.txt", "text/plain", []byte("trace")}}))
	if multipart.Code != http.StatusConflict || !strings.Contains(multipart.Body.String(), `"code":"synced_from_freshdesk"`) {
		t.Fatalf("reply with files on a synced conversation: %d %s", multipart.Code, multipart.Body.String())
	}
	var files int
	if err := d.pool.QueryRow(context.Background(), `SELECT count(*) FROM attachments WHERE workspace_id=(SELECT workspace_id FROM conversations WHERE id=$1)`, d.synced).Scan(&files); err != nil || files != 0 {
		t.Fatalf("the refused reply stored %d files (%v)", files, err)
	}
	if got := d.syncedFrom(t, d.synced, d.adminA); got != "freshdesk" {
		t.Fatalf("synced_from = %q", got)
	}
	// A note works; a conversation made here, and another workspace's with the same ticket number, are answered.
	for _, c := range []struct{ conversation, kind, token string }{
		{d.synced, "note", d.adminA}, {d.local, "outgoing", d.adminA}, {d.otherWS, "outgoing", d.adminB},
	} {
		if got := d.reply(t, c.conversation, c.kind, c.token); got.StatusCode != http.StatusCreated {
			t.Fatalf("%s on %s: %d", c.kind, c.conversation, got.StatusCode)
		}
	}
	if d.syncedFrom(t, d.local, d.adminA) != "" || d.syncedFrom(t, d.otherWS, d.adminB) != "" {
		t.Fatal("a conversation no sync holds says synced_from")
	}
	// Paused, or waiting for its key: still refused.
	for _, state := range []string{"sync_paused", "waiting_key"} {
		if _, err := d.pool.Exec(context.Background(), `UPDATE import_jobs SET state=$2 WHERE id=$1`, d.job, state); err != nil {
			t.Fatal(err)
		}
		if got := d.reply(t, d.synced, "outgoing", d.adminA); got.StatusCode != http.StatusConflict {
			t.Fatalf("reply while %s: %d", state, got.StatusCode)
		}
	}
	if _, err := d.pool.Exec(context.Background(), `UPDATE import_jobs SET state='syncing' WHERE id=$1`, d.job); err != nil {
		t.Fatal(err)
	}
	// A switch whose last check found something missing (switch_incomplete) lets replies through: the team switched.
	if _, err := d.pool.Exec(context.Background(), `UPDATE import_jobs SET phase='switch', state='sync_paused', switched_at=now(), error_code='switch_incomplete' WHERE id=$1`, d.job); err != nil {
		t.Fatal(err)
	}
	if got := d.reply(t, d.synced, "outgoing", d.adminA); got.StatusCode != http.StatusCreated {
		t.Fatalf("reply at switch_incomplete: %d", got.StatusCode)
	}
	if _, err := d.pool.Exec(context.Background(), `UPDATE import_jobs SET phase='sync', state='syncing', switched_at=NULL, error_code=NULL WHERE id=$1`, d.job); err != nil {
		t.Fatal(err)
	}
	// I have switched: replies open at once, while the last pass still waits to run.
	switched := request(t, d.api, http.MethodPost, "/api/v1/imports/"+d.job+"/switch", nil, d.adminA, nil)
	if switched.Code != http.StatusOK || !strings.Contains(switched.Body.String(), `"state":"switching"`) {
		t.Fatalf("switch: %d %s", switched.Code, switched.Body.String())
	}
	if got := d.reply(t, d.synced, "outgoing", d.adminA); got.StatusCode != http.StatusCreated {
		t.Fatalf("reply while switching: %d", got.StatusCode)
	}
	if d.syncedFrom(t, d.synced, d.adminA) != "" {
		t.Fatal("a switched conversation still says synced_from")
	}
}

func TestStoppingTheSyncOpensReplies(t *testing.T) {
	d := newSyncDesk(t)
	if response := request(t, d.api, http.MethodPost, "/api/v1/imports/"+d.job+"/cancel", nil, d.adminA, nil); response.Code != http.StatusOK ||
		!strings.Contains(response.Body.String(), `"state":"stopped"`) {
		t.Fatalf("stop: %d %s", response.Code, response.Body.String())
	}
	if got := d.reply(t, d.synced, "outgoing", d.adminA); got.StatusCode != http.StatusCreated {
		t.Fatalf("reply after the sync stopped: %d", got.StatusCode)
	}
}

func TestPauseResumeAndSyncNowRoutes(t *testing.T) {
	d := newSyncDesk(t)
	for _, step := range []struct {
		method string
		path   string
		body   any
		status int
		want   string
	}{
		{http.MethodPut, "/sync", map[string]any{"paused": true}, http.StatusOK, `"state":"paused"`},
		{http.MethodPut, "/sync", map[string]any{}, http.StatusBadRequest, "paused"},
		{http.MethodPut, "/sync", map[string]any{"paused": false}, http.StatusOK, `"state":"on"`},
		{http.MethodPost, "/sync", nil, http.StatusOK, `"state":"on"`},
		{http.MethodPost, "/switch", map[string]any{"accept_incomplete": true}, http.StatusConflict, "import_state"},
	} {
		path := "/api/v1/imports/" + d.job + step.path
		response := request(t, d.api, step.method, path, step.body, d.adminA, nil)
		if response.Code != step.status || !strings.Contains(response.Body.String(), step.want) {
			t.Fatalf("%s %s %v: %d %s", step.method, step.path, step.body, response.Code, response.Body.String())
		}
		if response.Code == http.StatusOK {
			validateContractResponse(t, newRequest(t, step.method, path, step.body, d.adminA, nil), response)
		}
	}
}

func TestAnotherWorkspaceCannotReachASync(t *testing.T) {
	d := newSyncDesk(t)
	for _, call := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPut, "/sync", map[string]any{"paused": true}},
		{http.MethodPost, "/sync", nil},
		{http.MethodPost, "/switch", nil},
		{http.MethodPost, "/cancel", nil},
	} {
		response := request(t, d.api, call.method, "/api/v1/imports/"+d.job+call.path, call.body, d.adminB, nil)
		if response.Code != http.StatusNotFound {
			t.Errorf("%s %s from another workspace: %d %s, want 404", call.method, call.path, response.Code, response.Body.String())
		}
	}
	if got := d.reply(t, d.synced, "outgoing", d.adminA); got.StatusCode != http.StatusConflict {
		t.Fatalf("another workspace's calls changed the sync: reply %d", got.StatusCode)
	}
}

// A double click on I have switched switches once: the repeat with the same key answers the first answer.
func TestARepeatedSwitchSwitchesOnce(t *testing.T) {
	d := newSyncDesk(t)
	key := http.Header{"Idempotency-Key": []string{"switch-press-1"}}
	var answers []string
	for range 2 {
		r := newRequest(t, http.MethodPost, "/api/v1/imports/"+d.job+"/switch", nil, d.adminA, nil)
		r.Header = r.Header.Clone()
		for k, v := range key {
			r.Header[k] = v
		}
		response := serve(d.api, r)
		if response.Code != http.StatusOK {
			t.Fatalf("switch: %d %s", response.Code, response.Body.String())
		}
		answers = append(answers, response.Body.String())
	}
	var first, repeat map[string]any
	if err := json.Unmarshal([]byte(answers[0]), &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(answers[1]), &repeat); err != nil {
		t.Fatal(err)
	}
	if first["updated_at"] != repeat["updated_at"] || repeat["sync"].(map[string]any)["state"] != "switching" {
		t.Fatalf("the repeat answered another switch:\n%s\n%s", answers[0], answers[1])
	}
	if again := request(t, d.api, http.MethodPost, "/api/v1/imports/"+d.job+"/switch", nil, d.adminA, nil); again.Code != http.StatusConflict {
		t.Fatalf("a new switch while switching: %d", again.Code)
	}
}

// The setup plan counts an import kept in sync as done once its full pass ended (#98): while it waits for
// its next pass, runs one, is paused or waits for its key. Its full pass still running is running.
func TestTheSetupPlanCountsAnImportKeptInSyncAsDone(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, nil)
	admin := createSession(t, api, service, "Sync Setup", "admin@sync-setup.example.com")
	workspace := workspaceID(t, api, admin)
	var job string
	if err := pool.QueryRow(context.Background(), `INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,state,phase,options,started_at)
		VALUES($1,'import','freshdesk','acme.freshdesk.com','freshdesk:account:1','running','full','{"keep_in_sync":true}',now()) RETURNING id::text`, workspace).Scan(&job); err != nil {
		t.Fatal(err)
	}
	if got := readSetup(t, api, admin).state(t, "import"); got != "running" {
		t.Fatalf("import step during the full pass = %s", got)
	}
	for _, state := range []string{"syncing", "running", "sync_paused", "waiting_key"} {
		if _, err := pool.Exec(context.Background(), `UPDATE import_jobs SET state=$2, phase='sync', status='OK', report='{}', full_pass_finished_at=now() WHERE id=$1`, job, state); err != nil {
			t.Fatal(err)
		}
		if got := readSetup(t, api, admin).state(t, "import"); got != "done" {
			t.Fatalf("import step while the sync is %s = %s, want done", state, got)
		}
	}
}
