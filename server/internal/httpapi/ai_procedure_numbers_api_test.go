package httpapi_test

import (
	"context"
	"net/http"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/ai"
)

// seedProcedureDrafts puts n ready drafts written under p in the workspace, each on a conversation of
// its own.
func (d draftDesk) seedProcedureDrafts(t *testing.T, workspace, contact string, p ai.Procedure, n int, ago string) []string {
	t.Helper()
	rows, err := d.pool.Query(context.Background(), `WITH c AS (
			INSERT INTO conversations(workspace_id,contact_id,subject) SELECT $1,$2,'Seeded '||g FROM generate_series(1,$3) g RETURNING id)
		INSERT INTO ai_drafts(workspace_id,conversation_id,status,text,created_at,ready_at,procedure_pick,procedure_id,procedure_version,procedure_name)
		SELECT $1,id,'ready','Seeded draft',now()-$4::interval,now()-$4::interval,'picked',$5,1,$6 FROM c RETURNING id::text`,
		workspace, contact, n, ago, p.ID, p.Name)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

type procedureDraftRow struct {
	DraftID        string `json:"draft_id"`
	ConversationID string `json:"conversation_id"`
	Number         *int   `json:"number"`
	Subject        string `json:"subject"`
	Version        int    `json:"version"`
	Result         string `json:"result"`
	HandedOff      bool   `json:"handed_off"`
	Resolved       bool   `json:"resolved"`
}

func (d draftDesk) procedureDrafts(t *testing.T, id, query string) ([]procedureDraftRow, *string) {
	t.Helper()
	response := request(t, d.api, http.MethodGet, "/api/v1/ai/procedures/"+id+"/drafts"+query, nil, d.adminA, nil)
	wantResponse(t, response, http.StatusOK, "")
	var page struct {
		Items      []procedureDraftRow `json:"items"`
		NextBefore *string             `json:"next_before"`
	}
	decode(t, response, &page)
	return page.Items, page.NextBefore
}

func TestLiveNumbersOpenTheirConversations(t *testing.T) {
	d := newDraftDesk(t)
	p := d.liveProcedure(t)
	other := d.procedure(t, "Other")
	seed := func(n int) []string { return d.seedProcedureDrafts(t, d.workspaceA, d.contactA, p, n, "1 day") }

	unchanged, edited, own, discarded, closed, waiting := seed(3), seed(2), seed(1), seed(1), seed(1), seed(2)
	d.decide(t, unchanged, "sent_unchanged")
	d.decide(t, edited, "sent_edited")
	d.decide(t, own, "own_words")
	d.decide(t, discarded, "discarded")
	d.decide(t, closed, "resolved")
	d.set(t, closed[0], "handed_off=true")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := d.pool.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// One sent reply's conversation is resolved; a discard by resolving resolves nothing AI did.
	exec(`UPDATE conversations SET status='resolved' WHERE id IN (SELECT conversation_id FROM ai_drafts WHERE id=ANY($1::uuid[]))`,
		[]string{unchanged[0], closed[0]})
	// Older than 30 days, another procedure's and another workspace's count nowhere here.
	d.seedProcedureDrafts(t, d.workspaceA, d.contactA, p, 4, "31 days")
	d.seedProcedureDrafts(t, d.workspaceA, d.contactA, other, 5, "1 day")
	// What a draft cost on the server's provider: two calls of one task, and one on the team's own key.
	exec(`WITH task AS (INSERT INTO ai_tasks(workspace_id,kind,conversation_id,state,finished_at)
			SELECT workspace_id,'draft',conversation_id,'done',now() FROM ai_drafts WHERE id=$1 RETURNING id,workspace_id),
		link AS (UPDATE ai_drafts SET task_id=(SELECT id FROM task) WHERE id=$1)
		INSERT INTO ai_usage(workspace_id,task_id,feature,billed_to,provider_kind,provider_label,model,status,started_at,finished_at,cost_micro_usd)
		SELECT task.workspace_id,task.id,'draft',billed,'anthropic','x','m','ok',now(),now(),cost
		FROM task, (VALUES('server',300),('server',20),('workspace_key',9999)) v(billed,cost)`, unchanged[1])

	var got ai.Procedure
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/procedures/"+p.ID, nil, d.adminA, nil), &got)
	n := got.Numbers
	if n.Drafts != 10 || n.Sent != 3 || n.Corrected != 4 || n.HandedOff != 1 || n.Resolved != 1 || n.CostMicroUSD == nil || *n.CostMicroUSD != 320 {
		t.Fatalf("numbers = %+v (cost %v)", n, n.CostMicroUSD)
	}
	var list ai.ProcedureList
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/procedures", nil, d.adminA, nil), &list)
	for _, item := range list.Items {
		if item.ID == p.ID && (item.Numbers.Drafts != 10 || item.Numbers.Sent != 3) {
			t.Fatalf("the list says %+v", item.Numbers)
		}
		if item.ID == other.ID && (item.Numbers.Drafts != 5 || item.Numbers.CostMicroUSD != nil) {
			t.Fatalf("the other says %+v", item.Numbers)
		}
	}

	ids := func(rows []procedureDraftRow) string {
		out := []string{}
		for _, row := range rows {
			out = append(out, row.DraftID)
		}
		sort.Strings(out)
		return strings.Join(out, " ")
	}
	sorted := func(groups ...[]string) string {
		out := slices.Concat(groups...)
		sort.Strings(out)
		return strings.Join(out, " ")
	}
	for query, want := range map[string]string{
		"":                    sorted(unchanged, edited, own, discarded, closed, waiting),
		"?outcome=sent":       sorted(unchanged),
		"?outcome=corrected":  sorted(edited, own, discarded),
		"?outcome=handed_off": sorted(closed),
		"?outcome=resolved":   sorted(unchanged[:1]),
	} {
		rows, next := d.procedureDrafts(t, p.ID, query)
		if ids(rows) != want || next != nil {
			t.Fatalf("%q opens %d drafts: %+v", query, len(rows), rows)
		}
	}
	rows, _ := d.procedureDrafts(t, p.ID, "")
	for _, row := range rows {
		want := "waiting"
		switch {
		case slices.Contains(unchanged, row.DraftID):
			want = "sent"
		case slices.Contains(slices.Concat(edited, own, discarded), row.DraftID):
			want = "corrected"
		case row.DraftID == closed[0]:
			want = "unused"
		}
		if row.Result != want || row.Version != 1 || row.Number == nil || !strings.HasPrefix(row.Subject, "Seeded ") {
			t.Fatalf("row = %+v, want %s", row, want)
		}
	}

	// Pages follow each other without a gap or a repeat.
	seen := []string{}
	query := "?limit=4"
	for {
		page, next := d.procedureDrafts(t, p.ID, query)
		for _, row := range page {
			seen = append(seen, row.DraftID)
		}
		if next == nil {
			break
		}
		query = "?limit=4&before=" + *next
	}
	sort.Strings(seen)
	if strings.Join(seen, " ") != sorted(unchanged, edited, own, discarded, closed, waiting) {
		t.Fatalf("pages gave %d drafts", len(seen))
	}
	for _, bad := range []string{"?outcome=bad", "?limit=101", "?before=nonsense", "?before=00000000-0000-0000-0000-000000000000"} {
		wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/ai/procedures/"+p.ID+"/drafts"+bad, nil, d.adminA, nil), http.StatusBadRequest, "invalid_request")
	}
	// Workspace B opens nothing of A's.
	wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/ai/procedures/"+p.ID+"/drafts", nil, d.adminB, nil), http.StatusNotFound, "not_found")
	// Drafts are read with the conversations they answer.
	token := customToken(t, d.api, d.adminA, "No conversations", "ai_assist:read")
	refused(t, d.api, http.MethodGet, "/api/v1/ai/procedures/"+p.ID+"/drafts", nil, token, "conversations:read")
}
