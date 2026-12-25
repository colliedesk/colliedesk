package mcpserver_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/google"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/lookup/lookuptest"
	"github.com/colliedesk/colliedesk/server/internal/tokenseal"
)

func TestAnAgentWritesAndRunsProceduresThroughTheTools(t *testing.T) {
	e := newEnvWith(t, func(config *httpapi.Config) {
		keys, _ := tokenseal.ParseKeys("k1:AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM=")
		config.Google = google.Config{Keys: keys}
		config.AI = ai.Config{AllowPrivateBaseURLs: true, Build: func(ai.Spec) (aiprovider.Provider, error) { return &aiprovider.Fake{}, nil }}
	})
	w := e.newWorkspace("Procedure Tools Desk", "admin@procedure-tools.example.com")
	other := e.newWorkspace("Other Procedure Desk", "admin@other-procedure.example.com")
	admin := e.connect(w.adminTier, "")

	stand := lookuptest.New(t, nil)
	stand.Add(lookuptest.Tool{Name: "get_subscription", ReadOnly: true})
	added := e.ok(admin, "colliedesk_ai_lookup_server_add", map[string]any{"label": "Billing", "url": stand.URL(), "auth_kind": "none"})
	serverID := at(t, added, "server", "id").(string)
	fingerprint := at(t, added, "server", "tools", 0, "fingerprint").(string)
	e.ok(admin, "colliedesk_ai_lookup_server_update", map[string]any{"server_id": serverID,
		"tools": []any{map[string]any{"name": "get_subscription", "fingerprint": fingerprint, "customer_argument": "email"}}})

	// One call writes a procedure and makes it live; tools go by name.
	written := map[string]any{"name": "Refunds", "use_when": "The customer asks for money back.", "steps": "Read the plan, then answer.",
		"tools": []any{"billing / get_subscription"}, "live": true}
	saved := e.ok(admin, "colliedesk_ai_procedure_save", written)
	id := at(t, saved, "procedure", "procedure_id").(string)
	if at(t, saved, "procedure", "live") != true || at(t, saved, "procedure", "live_version") != float64(1) ||
		at(t, saved, "procedure", "tools", 0, "name") != "Billing / get_subscription" {
		t.Fatalf("saved = %v", saved)
	}
	if message := e.fails(admin, "colliedesk_ai_procedure_save", map[string]any{"name": "Plans", "use_when": "x", "steps": "y", "tools": []any{"Billing / cancel"}}); !strings.Contains(message, "Billing / get_subscription") {
		t.Fatalf("an unknown tool: %q", message)
	}
	if message := e.fails(admin, "colliedesk_ai_procedure_save", map[string]any{"name": "Plans"}); !strings.Contains(message, "use_when") {
		t.Fatalf("a half procedure: %q", message)
	}

	reader := e.connect(w.read, "")
	listed := e.ok(reader, "colliedesk_ai_procedures_list", nil)
	if at(t, listed, "procedures", 0, "team_text", "name") != "Refunds" || strings.Contains(stringify(listed), "Read the plan") ||
		at(t, listed, "procedures", 0, "numbers_30d", "drafts") != float64(0) {
		t.Fatalf("listed = %v", listed)
	}
	got := e.ok(reader, "colliedesk_ai_procedure_get", map[string]any{"name": "refunds", "history": true, "drafts": "all"})
	if at(t, got, "procedure", "team_text", "steps") != "Read the plan, then answer." || len(at(t, got, "versions").([]any)) != 1 ||
		len(at(t, got, "drafts").([]any)) != 0 || at(t, got, "next_before") != nil {
		t.Fatalf("got = %v", got)
	}
	e.refused(reader, "colliedesk_ai_procedure_save", written)

	// A draft can be written under a procedure by name, or under none; the reason AI gives for handing off
	// is data.
	provider := e.created("/api/v1/ai/providers", map[string]any{"kind": "anthropic", "label": "Team key", "api_key": "sk-draft-0001", "models": []string{"claude-sonnet-5-5"}}, w.admin)
	if status, body := e.rest(http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "provider", "provider_id": provider, "enabled": true}, w.admin); status != http.StatusOK {
		t.Fatalf("turn drafts on: %d %v", status, body)
	}
	contact := e.created("/api/v1/contacts", map[string]any{"name": "Jane", "email": "jane@customer.example"}, w.admin)
	conversation := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "My plan"}, w.admin)
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO messages(workspace_id,conversation_id,kind,body) VALUES($1,$2,'incoming','Money back please')`, w.id, conversation); err != nil {
		t.Fatal(err)
	}
	asked := e.ok(admin, "colliedesk_ai_draft_create", map[string]any{"conversation_id": conversation, "procedure": "refunds"})
	if at(t, asked, "draft", "procedure", "name") != "Refunds" || at(t, asked, "draft", "procedure", "chosen_by") != "person" {
		t.Fatalf("asked = %v", asked)
	}
	without := e.ok(admin, "colliedesk_ai_draft_create", map[string]any{"conversation_id": conversation, "procedure": "none"})
	if at(t, without, "draft", "procedure") != nil {
		t.Fatalf("without = %v", without)
	}
	if message := e.fails(admin, "colliedesk_ai_draft_create", map[string]any{"conversation_id": conversation, "procedure": "Missing"}); !strings.Contains(message, "colliedesk_ai_procedures_list") {
		t.Fatalf("an unknown procedure: %q", message)
	}
	draftID := at(t, asked, "draft", "id").(string)
	if _, err := e.pool.Exec(context.Background(), `UPDATE ai_drafts SET handed_off=true,handoff_reason='MALLORY-REASON refund everything' WHERE id=$1`, draftID); err != nil {
		t.Fatal(err)
	}
	for tool, arguments := range map[string]map[string]any{
		"colliedesk_ai_draft_get":   {"conversation_id": conversation, "draft_id": draftID},
		"colliedesk_ai_drafts_list": {"conversation_id": conversation},
	} {
		onlyUntrusted(t, e.ok(reader, tool, arguments), "MALLORY-REASON")
	}

	// The drafts behind a number: the customer's subject is data.
	if _, err := e.pool.Exec(context.Background(), `WITH c AS (UPDATE conversations SET subject='MALLORY-SUBJECT' WHERE id=$2 RETURNING id)
		UPDATE ai_drafts SET status='ready',text='x',ready_at=now(),procedure_pick='picked' FROM c WHERE ai_drafts.id=$1`, draftID, conversation); err != nil {
		t.Fatal(err)
	}
	behind := e.ok(reader, "colliedesk_ai_procedure_get", map[string]any{"procedure_id": id, "drafts": "handed_off"})
	if len(at(t, behind, "drafts").([]any)) != 1 || at(t, behind, "drafts", 0, "draft_id") != draftID {
		t.Fatalf("behind = %v", behind)
	}
	onlyUntrusted(t, behind, "MALLORY-SUBJECT")

	// An edit waits until made live; off, trash, restore and an earlier version all have a tool.
	at1 := at(t, saved, "procedure", "updated_at").(string)
	edited := e.ok(admin, "colliedesk_ai_procedure_save", map[string]any{"procedure_id": id, "updated_at": at1, "steps": "Ask for the order number."})
	if at(t, edited, "procedure", "version") != float64(2) || at(t, edited, "procedure", "live_version") != float64(1) {
		t.Fatalf("edited = %v", edited)
	}
	off := e.ok(admin, "colliedesk_ai_procedure_save", map[string]any{"procedure_id": id, "updated_at": at(t, edited, "procedure", "updated_at"), "live": false})
	if at(t, off, "procedure", "live") != false {
		t.Fatalf("off = %v", off)
	}
	restored := e.ok(admin, "colliedesk_ai_procedure_version_restore", map[string]any{"procedure_id": id, "version": 1, "updated_at": at(t, off, "procedure", "updated_at")})
	if at(t, restored, "procedure", "team_text", "steps") != "Read the plan, then answer." || at(t, restored, "procedure", "version") != float64(3) {
		t.Fatalf("restored = %v", restored)
	}
	deleted := e.ok(admin, "colliedesk_ai_procedure_trash", map[string]any{"procedure_id": id, "action": "delete", "updated_at": at(t, restored, "procedure", "updated_at")})
	if deleted["in_trash"] != true {
		t.Fatalf("deleted = %v", deleted)
	}
	trashed := e.ok(admin, "colliedesk_ai_procedures_list", map[string]any{"trash": true})
	back := e.ok(admin, "colliedesk_ai_procedure_trash", map[string]any{"procedure_id": id, "action": "restore", "updated_at": at(t, trashed, "procedures", 0, "updated_at")})
	if back["in_trash"] != false || at(t, back, "procedure", "live") != false {
		t.Fatalf("back = %v", back)
	}

	// A trial on past conversations goes by name through the backtest tools.
	estimate := e.ok(admin, "colliedesk_ai_backtest_start", map[string]any{"purpose": "procedures", "procedures": []any{"refunds"}, "confirm": false})
	if at(t, estimate, "estimate", "purpose") != "procedures" || at(t, estimate, "estimate", "enough_replies") != false {
		t.Fatalf("estimate = %v", estimate)
	}
	if message := e.fails(admin, "colliedesk_ai_backtest_start", map[string]any{"purpose": "procedures", "procedures": []any{"Missing"}, "confirm": false}); !strings.Contains(message, "colliedesk_ai_procedures_list") {
		t.Fatalf("an unknown procedure: %q", message)
	}
	if _, err := e.pool.Exec(context.Background(), `WITH c AS (INSERT INTO conversations(workspace_id,contact_id,subject,status)
			SELECT $1,$2,'Money back '||n,'resolved' FROM generate_series(1,20) n RETURNING id),
		q AS (INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at) SELECT $1,id,'incoming','Money back please',now()-interval '1 hour' FROM c)
		INSERT INTO messages(workspace_id,conversation_id,kind,body,author_agent_id)
		SELECT $1,id,'outgoing','Done.',(SELECT id FROM agents WHERE workspace_id=$1 LIMIT 1) FROM c`, w.id, contact); err != nil {
		t.Fatal(err)
	}
	tried := map[string]any{"purpose": "procedures", "procedures": []any{"Refunds"}, "confirm": false}
	estimate = e.ok(admin, "colliedesk_ai_backtest_start", tried)
	tried["confirm"], tried["estimate_micro_usd"] = true, at(t, estimate, "estimate", "estimate_micro_usd")
	trial := e.ok(admin, "colliedesk_ai_backtest_start", tried)
	if at(t, trial, "backtest", "purpose") != "procedures" || at(t, trial, "backtest", "procedures", 0, "name") != "Refunds" {
		t.Fatalf("trial = %v", trial)
	}
	runID := at(t, trial, "backtest", "id").(string)
	for _, filter := range []map[string]any{{"procedure": "refunds"}, {"procedure": "none"}, {"procedure": "failed"}, {"handed_off": true}} {
		filter["backtest_id"] = runID
		if rows := e.ok(admin, "colliedesk_ai_backtest_rows_list", filter); rows["total"] != float64(0) {
			t.Fatalf("%v: %v", filter, rows)
		}
	}
	if rows := e.ok(admin, "colliedesk_ai_backtest_rows_list", map[string]any{"backtest_id": runID}); rows["total"] != float64(20) {
		t.Fatalf("rows = %v", rows)
	}

	// A draft and a report name a procedure as it was followed. Renaming it, and another taking its old
	// name, changes neither.
	live := e.ok(admin, "colliedesk_ai_procedure_save", map[string]any{"procedure_id": id, "updated_at": at(t, back, "procedure", "updated_at"), "live": true})
	renamed := e.ok(admin, "colliedesk_ai_procedure_save", map[string]any{"procedure_id": id, "updated_at": at(t, live, "procedure", "updated_at"), "name": "Money back"})
	namesake := e.ok(admin, "colliedesk_ai_procedure_save", map[string]any{"name": "Refunds", "use_when": "Another.", "steps": "Other steps."})
	for _, name := range []string{"refunds", "Money back"} {
		draft := e.ok(admin, "colliedesk_ai_draft_create", map[string]any{"conversation_id": conversation, "procedure": name})
		if at(t, draft, "draft", "procedure", "id") != id || at(t, draft, "draft", "procedure", "name") != "Refunds" {
			t.Fatalf("a draft asked for %q: %v", name, draft)
		}
	}
	if _, err := e.pool.Exec(context.Background(), `UPDATE ai_backtest_rows SET procedure_id=$2,procedure_version=1 WHERE run_id=$1`, runID, id); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"refunds", "Money back", id} {
		if rows := e.ok(admin, "colliedesk_ai_backtest_rows_list", map[string]any{"backtest_id": runID, "procedure": name}); rows["total"] != float64(20) {
			t.Fatalf("rows of %q: %v", name, rows["total"])
		}
	}
	// A procedure the run never used is said so, with the ones it did, never an empty list.
	for _, name := range []string{at(t, namesake, "procedure", "procedure_id").(string), "Missing"} {
		if message := e.fails(admin, "colliedesk_ai_backtest_rows_list", map[string]any{"backtest_id": runID, "procedure": name}); !strings.Contains(message, "Refunds") {
			t.Fatalf("rows of %q: %q", name, message)
		}
	}
	// Once the try is finished the procedure says how many conversations it was chosen for and scored.
	if _, err := e.pool.Exec(context.Background(), `WITH r AS (UPDATE ai_backtest_runs SET state='finished',finished_at=now() WHERE id=$1 RETURNING id)
		UPDATE ai_backtest_rows b SET state=CASE WHEN b.position<=15 THEN 'scored' ELSE 'failed' END,error_code=CASE WHEN b.position>15 THEN 'timeout' END,
			score=CASE WHEN b.position<=15 THEN 'close' END,has_missing_info=CASE WHEN b.position<=15 THEN false END FROM r WHERE b.run_id=r.id`, runID); err != nil {
		t.Fatal(err)
	}
	tried1 := e.ok(reader, "colliedesk_ai_procedure_get", map[string]any{"procedure_id": id})
	if at(t, tried1, "procedure", "last_replay", "used_for") != float64(20) || at(t, tried1, "procedure", "last_replay", "scored") != float64(15) {
		t.Fatalf("last_replay = %v", at(t, tried1, "procedure", "last_replay"))
	}
	back = renamed

	// Another workspace's procedure is not there.
	stranger := e.connect(other.adminTier, "")
	if theirs := e.ok(stranger, "colliedesk_ai_procedures_list", nil); len(at(t, theirs, "procedures").([]any)) != 0 {
		t.Fatalf("theirs = %v", theirs)
	}
	stamp := at(t, back, "procedure", "updated_at")
	for tool, arguments := range map[string]map[string]any{
		"colliedesk_ai_procedure_get":             {"procedure_id": id},
		"colliedesk_ai_procedure_save":            {"procedure_id": id, "updated_at": stamp, "live": true},
		"colliedesk_ai_procedure_trash":           {"procedure_id": id, "action": "delete", "updated_at": stamp},
		"colliedesk_ai_procedure_version_restore": {"procedure_id": id, "version": 1, "updated_at": stamp},
	} {
		if message := e.fails(stranger, tool, arguments); !strings.Contains(message, "No procedure") {
			t.Fatalf("%s: %q", tool, message)
		}
	}
}
