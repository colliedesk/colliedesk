package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const inboxLatencyBudget = 100 * time.Millisecond

func TestInboxListLatencyBudget(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	tokenA := createSession(t, api, service, "Performance Workspace A", "admin-a@performance.example.com")
	_ = createSession(t, api, service, "Performance Workspace B", "admin-b@performance.example.com")
	seedInboxBudget(t, pool, "Performance Workspace A", "budget-needle")
	seedInboxBudget(t, pool, "Performance Workspace B", "other-workspace")
	fields := seedInboxFields(t, pool, "Performance Workspace A")
	seedInboxFields(t, pool, "Performance Workspace B")
	group := seedInboxGroups(t, pool, "Performance Workspace A")
	seedInboxGroups(t, pool, "Performance Workspace B")

	// The chats are there, and the inbox reads them: a page has rows that may tell their customer.
	var page struct {
		Items []struct {
			MayTellCustomer bool `json:"may_tell_customer"`
		} `json:"items"`
	}
	decode(t, request(t, api, http.MethodGet, "/api/v1/conversations?status=open&page_size=100", nil, tokenA, nil), &page)
	telling := 0
	for _, item := range page.Items {
		if item.MayTellCustomer {
			telling++
		}
	}
	if telling == 0 || telling == len(page.Items) {
		t.Fatalf("rows that may tell = %d of %d, want some", telling, len(page.Items))
	}
	// The inbox asks for the status tabs' counts with every page but a search's (counts=true), so the budget covers them.
	statusP95 := inboxP95(t, api, tokenA, "/api/v1/conversations?status=open&page_size=100&counts=true")
	searchP95 := inboxP95(t, api, tokenA, "/api/v1/conversations?search=budget-needle&page_size=100")
	t.Logf("inbox p95: status=%s search=%s", statusP95, searchP95)
	if statusP95 > inboxLatencyBudget || searchP95 > inboxLatencyBudget {
		t.Fatalf("inbox p95 exceeds %s: status=%s search=%s", inboxLatencyBudget, statusP95, searchP95)
	}
	var workspaceA, loadA, loadB, loadC string
	if err := pool.QueryRow(context.Background(), `SELECT w.id::text,
		(SELECT id::text FROM tags WHERE workspace_id=w.id AND name='load-a'),(SELECT id::text FROM tags WHERE workspace_id=w.id AND name='load-b'),
		(SELECT id::text FROM tags WHERE workspace_id=w.id AND name='load-c') FROM workspaces w WHERE w.name='Performance Workspace A'`).Scan(&workspaceA, &loadA, &loadB, &loadC); err != nil {
		t.Fatal(err)
	}
	// The newer filters and orders, each on the same 5,000 conversations. A filter that matches
	// nothing (no draft, no failed delivery, an unknown word) reads every row and is the slow case.
	for _, query := range []string{
		"awaiting=team&sort=waiting_longest",
		"tag=" + loadA + "," + loadB + "," + loadC + "&tag_match=all",
		"search=Load%20Contact",
		"search=nothing-matches-this",
		"sort=priority",
		"sort=created_asc&status=open,pending&priority=normal,high",
		"has_pending_draft=true",
		"delivery_failed=true",
		"channel=email,web_form&source=native&assignee=unassigned",
		"created_after=2020-01-01T00:00:00Z&updated_before=2100-01-01T00:00:00Z&organization=Nobody",
		// Custom fields: a dropdown choice, a range of dates, "no value" of a field every conversation
		// holds (matches nothing, so it reads every row) and of one none holds, and the three together.
		"field=" + fields.plan + "." + fields.option,
		"field=" + fields.due + ".min.2026-03-01," + fields.due + ".max.2026-03-07",
		"field=" + fields.plan + ".none",
		"field=" + fields.unused + ".none&counts=true",
		"status=open&counts=true&field=" + fields.plan + "." + fields.option + "," + fields.due + ".min.2026-03-01," + fields.unused + ".none",
		// Groups: the person's own (20 of 100), none, both, and one.
		"group=mine&counts=true",
		"group=none&counts=true",
		"status=open&counts=true&group=mine,none",
		"group=" + group,
	} {
		p95 := inboxP95(t, api, tokenA, "/api/v1/conversations?page_size=100&"+query)
		t.Logf("inbox p95: %s=%s", query, p95)
		if p95 > inboxLatencyBudget {
			t.Fatalf("inbox p95 for %s exceeds %s: %s", query, inboxLatencyBudget, p95)
		}
	}
}

func seedInboxBudget(t *testing.T, pool *pgxpool.Pool, workspaceName, messageBody string) {
	t.Helper()
	ctx := context.Background()
	var workspaceID, contactID, firstTagID, secondTagID, thirdTagID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM workspaces WHERE name=$1`, workspaceName).Scan(&workspaceID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Load Contact',$2) RETURNING id::text`,
		workspaceID, fmt.Sprintf("load-%s@example.com", workspaceID)).Scan(&contactID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tags(workspace_id,name) VALUES($1,'load-a') RETURNING id::text`, workspaceID).Scan(&firstTagID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tags(workspace_id,name) VALUES($1,'load-b') RETURNING id::text`, workspaceID).Scan(&secondTagID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tags(workspace_id,name) VALUES($1,'load-c') RETURNING id::text`, workspaceID).Scan(&thirdTagID); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(ctx, `WITH seeded AS (
		INSERT INTO conversations(workspace_id,contact_id,subject,status,updated_at)
		SELECT $1,$2,'Budget conversation '||n,'open',now()-(n||' seconds')::interval
		FROM generate_series(1,5000) AS n RETURNING id
	), seeded_messages AS (
		INSERT INTO messages(workspace_id,conversation_id,kind,body)
		SELECT $1,id,'incoming',$6||' '||message_number FROM seeded
		CROSS JOIN generate_series(1,3) AS message_number RETURNING conversation_id
	)
	INSERT INTO conversation_tags(workspace_id,conversation_id,tag_id)
	SELECT $1,id,tag_id FROM seeded CROSS JOIN (VALUES ($3::uuid),($4::uuid),($5::uuid)) AS tags(tag_id)`,
		workspaceID, contactID, firstTagID, secondTagID, thirdTagID, messageBody)
	if err != nil {
		t.Fatal(err)
	}
	// A workspace that came from a chat desk: three conversations in ten are in a chat, with 5 to 20 of its
	// items each, one to one or in one of 50 groups, on a live Zalo channel or on one removed since. Each row
	// of the inbox reads its chat's channel (may_tell_customer).
	if _, err := pool.Exec(ctx, `WITH chans AS (
			INSERT INTO channels(workspace_id,type,name,settings,external_account,enabled,disabled_at,deleted_at)
			VALUES ($1::uuid,'zalo','Load Zalo','{"notices":{"status_resolved":"{ref}: fixed."}}','load-live-'||$1::uuid::text,true,NULL,NULL),
				($1::uuid,'zalo','Load Zalo old','{}','load-gone-'||$1::uuid::text,false,now(),now()) RETURNING id,deleted_at IS NOT NULL AS gone),
		placed AS (SELECT c.id AS conversation_id,n,(SELECT id FROM chans WHERE gone=(n%3=0)) AS channel_id,
				CASE WHEN n%4=0 THEN 'group:g'||(n%50) ELSE 'user:'||n END AS place
			FROM conversations c CROSS JOIN LATERAL (SELECT substr(c.subject,21)::int AS n) number
			WHERE c.workspace_id=$1::uuid AND c.subject LIKE 'Budget conversation %' AND n%10<3),
		threads AS (INSERT INTO channel_threads(workspace_id,channel_id,kind,external_id)
			SELECT DISTINCT $1::uuid,channel_id,CASE WHEN place LIKE 'group:%' THEN 'group' ELSE 'direct' END,place FROM placed RETURNING id,channel_id,external_id),
		items AS (INSERT INTO channel_thread_items(workspace_id,channel_id,thread_id,direction,role,sender_kind,sender_value,body,disposition,occurred_at)
			SELECT $1::uuid,p.channel_id,t.id,'in','customer','zalo_user','u'||p.n,'chat '||p.n||' '||k,'conversation',now()-(p.n||' seconds')::interval+(k||' milliseconds')::interval
			FROM placed p JOIN threads t ON t.channel_id=p.channel_id AND t.external_id=p.place CROSS JOIN LATERAL generate_series(1,5+p.n%16) AS k RETURNING id,body)
		INSERT INTO conversation_thread_items(workspace_id,conversation_id,item_id,reason)
		SELECT $1::uuid,p.conversation_id,i.id,'opened' FROM items i JOIN placed p ON p.n=split_part(i.body,' ',2)::int`, workspaceID); err != nil {
		t.Fatal(err)
	}
}

// seedInboxGroups gives a workspace 100 groups, the first 20 with its admin, and spreads its
// conversations over them and over no group. It returns one of the admin's groups.
func seedInboxGroups(t *testing.T, pool *pgxpool.Pool, workspaceName string) string {
	t.Helper()
	ctx := context.Background()
	var workspaceID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM workspaces WHERE name=$1`, workspaceName).Scan(&workspaceID); err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{
		`INSERT INTO agent_groups(workspace_id,name,created_at) SELECT $1,'Load group '||n,now()+(n||' milliseconds')::interval FROM generate_series(1,100) n`,
		`INSERT INTO agent_group_members(workspace_id,group_id,agent_id,source)
			SELECT $1,g.id,a.id,'person' FROM (SELECT id FROM agent_groups WHERE workspace_id=$1 ORDER BY created_at LIMIT 20) g
			CROSS JOIN agents a WHERE a.workspace_id=$1`,
		`WITH placed AS (SELECT id,row_number() OVER (ORDER BY id) AS n FROM conversations WHERE workspace_id=$1),
			held AS (SELECT id,row_number() OVER (ORDER BY created_at)-1 AS n FROM agent_groups WHERE workspace_id=$1)
			UPDATE conversations c SET group_id=held.id,group_source='person' FROM placed JOIN held ON held.n=placed.n%101
			WHERE c.workspace_id=$1 AND c.id=placed.id`,
	} {
		if _, err := pool.Exec(ctx, step, workspaceID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `ANALYZE conversations, agent_groups, agent_group_members`); err != nil {
		t.Fatal(err)
	}
	var group string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM agent_groups WHERE workspace_id=$1 ORDER BY created_at LIMIT 1`, workspaceID).Scan(&group); err != nil {
		t.Fatal(err)
	}
	return group
}

type inboxFields struct{ plan, option, due, unused string }

// seedInboxFields gives a workspace 20 fields and every conversation five values: a dropdown, a date
// and three of the 17 texts; the twentieth field has none.
func seedInboxFields(t *testing.T, pool *pgxpool.Pool, workspaceName string) inboxFields {
	t.Helper()
	ctx := context.Background()
	var workspaceID string
	var fields inboxFields
	if err := pool.QueryRow(ctx, `SELECT id::text FROM workspaces WHERE name=$1`, workspaceName).Scan(&workspaceID); err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{
		`INSERT INTO conversation_fields(workspace_id,name,type,position)
			SELECT $1,'Load field '||n,CASE n WHEN 1 THEN 'dropdown' WHEN 2 THEN 'date' ELSE 'text' END,n-1 FROM generate_series(1,20) n`,
		`INSERT INTO conversation_field_options(workspace_id,field_id,label,position)
			SELECT $1,f.id,'Choice '||n,n-1 FROM conversation_fields f CROSS JOIN generate_series(1,8) n WHERE f.workspace_id=$1 AND f.type='dropdown'`,
		`WITH placed AS (SELECT id,row_number() OVER (ORDER BY id) AS n FROM conversations WHERE workspace_id=$1),
			field AS (SELECT id,type,position FROM conversation_fields WHERE workspace_id=$1),
			choice AS (SELECT id,position FROM conversation_field_options WHERE workspace_id=$1)
			INSERT INTO conversation_field_values(workspace_id,conversation_id,field_id,type,value_text,value_date,option_id,source)
			SELECT $1,p.id,f.id,f.type,CASE WHEN f.type='text' THEN 'value '||p.n END,
				CASE WHEN f.type='date' THEN DATE '2026-01-01'+(p.n%365)::int END,c.id,'person'
			FROM placed p JOIN field f ON f.position<2 OR (f.position BETWEEN 2 AND 18 AND (f.position-2+p.n)%17<3)
			LEFT JOIN choice c ON f.type='dropdown' AND c.position=p.n%8`,
	} {
		if _, err := pool.Exec(ctx, step, workspaceID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `ANALYZE conversations, conversation_fields, conversation_field_options, conversation_field_values`); err != nil {
		t.Fatal(err)
	}
	var values, conversations int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM conversation_field_values WHERE workspace_id=$1),
		(SELECT count(*) FROM conversations WHERE workspace_id=$1)`, workspaceID).Scan(&values, &conversations); err != nil || values != 5*conversations {
		t.Fatalf("seeded %d values on %d conversations: %v", values, conversations, err)
	}
	if err := pool.QueryRow(ctx, `SELECT
		(SELECT id::text FROM conversation_fields WHERE workspace_id=$1 AND position=0),
		(SELECT id::text FROM conversation_field_options WHERE workspace_id=$1 AND position=3),
		(SELECT id::text FROM conversation_fields WHERE workspace_id=$1 AND position=1),
		(SELECT id::text FROM conversation_fields WHERE workspace_id=$1 AND position=19)`, workspaceID).
		Scan(&fields.plan, &fields.option, &fields.due, &fields.unused); err != nil {
		t.Fatal(err)
	}
	return fields
}

func inboxP95(t *testing.T, api http.Handler, token, path string) time.Duration {
	t.Helper()
	return apiPercentile(t, api, token, path, 50)
}

// apiPercentile calls the authenticated GET path calls times and returns the 95th percentile (the
// 48th of 50, the 19th of 20).
func apiPercentile(t *testing.T, api http.Handler, token, path string, calls int) time.Duration {
	t.Helper()
	durations := make([]time.Duration, calls)
	for index := range durations {
		started := time.Now()
		response := request(t, api, http.MethodGet, path, nil, token, nil)
		durations[index] = time.Since(started)
		if response.Code != http.StatusOK {
			t.Fatalf("GET %s status=%d body=%s", path, response.Code, response.Body.String())
		}
	}
	sort.Slice(durations, func(left, right int) bool { return durations[left] < durations[right] })
	return durations[(calls*95+99)/100-1]
}
