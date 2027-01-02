package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/lookup/lookuptest"
)

// lookupAllowed connects a lookup server to workspace A of a draft desk and allows its one tool.
func (d draftDesk) lookupAllowed(t *testing.T) *lookuptest.Server {
	t.Helper()
	return allowedLookup(t, d.api, d.adminA)
}

// allowedLookup connects a lookup server to the admin's workspace and allows its one tool.
func allowedLookup(t *testing.T, api http.Handler, admin string) *lookuptest.Server {
	t.Helper()
	stand := lookuptest.New(t, nil)
	stand.Add(lookuptest.Tool{Name: "get_subscription", ReadOnly: true, Schema: lookuptest.Object("email", "order_id")})
	var server lookupServer
	kbCall(t, api, http.MethodPost, "/api/v1/ai/lookup-servers", map[string]any{"label": "Billing", "url": stand.URL(), "auth_kind": "bearer", "credential": lookupCanary},
		admin, http.StatusCreated, &server)
	kbCall(t, api, http.MethodPatch, "/api/v1/ai/lookup-servers/"+server.ID, map[string]any{"tools": []any{map[string]any{"name": "get_subscription",
		"fingerprint": server.tool(t, "get_subscription").Fingerprint, "customer_argument": "email", "any_customer": false}}}, admin, http.StatusOK, nil)
	return stand
}

func allowPrivateLookups(config *httpapi.Config) { config.AI.AllowPrivateBaseURLs = true }

// What another system answered about a customer is read by a person before it reaches them.
func TestADraftThatLookedSomethingUpIsNeverSentByItself(t *testing.T) {
	d := newDraftDesk(t, allowPrivateLookups)
	stand := d.lookupAllowed(t)
	d.openGate(t)
	d.autoSendOn(t)

	conversation := create(t, d.api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": d.contactA, "subject": "Printer jam"})
	yes := true
	d.alignedEmail(t, d.workspaceA, conversation, "My printer jams on tray two.", &yes)
	d.fake.Script(aiprovider.FakeReply{Response: aiprovider.Response{Stop: aiprovider.StopToolUse,
		ToolCalls: []aiprovider.ToolCall{{ID: "call-1", Name: "Billing_get_subscription", Input: json.RawMessage(`{}`)}}}})
	draft := d.writeAutomaticDraft(t, conversation, good)
	if len(stand.Calls()) != 1 {
		t.Fatalf("lookups = %+v", stand.Calls())
	}
	if row, shadow := d.autoSendOf(t, draft.ID), d.shadowOf(t, draft.ID); row.At != nil || shadow.Excluded == nil || *shadow.Excluded != "looked_up" || *shadow.Candidate {
		t.Fatalf("held %+v, shadow %+v", row, shadow)
	}

	// Sending checks again: a held reply whose draft looked something up stays for a person.
	conversation, held := d.heldDraft(t)
	if row := d.autoSendOf(t, held.ID); row.At == nil {
		t.Fatalf("a draft that looked nothing up is not held: %+v", d.shadowOf(t, held.ID))
	}
	if _, err := d.pool.Exec(context.Background(), `UPDATE ai_drafts SET looked_up=true WHERE id=$1`, held.ID); err != nil {
		t.Fatal(err)
	}
	d.dueNow(t, held.ID)
	d.sendDue(t)
	if row := d.autoSendOf(t, held.ID); row.Reason == nil || *row.Reason != "looked_up" || outgoing(t, d, conversation) != "0" {
		t.Fatalf("held draft after its hold = %+v", row)
	}
}

// A draft that was right because of what a lookup answered proves nothing about the article it cites,
// and stays so after the log of the calls is gone.
func TestDraftsWithLookupsNeverOpenAnArticlesGate(t *testing.T) {
	d := newDraftDesk(t)
	d.autoDraftsOn(t)
	ids := d.seedCandidates(t, d.workspaceA, d.contactA, []string{d.articleA}, 10, "3 days")
	if _, err := d.pool.Exec(context.Background(), `UPDATE ai_drafts SET looked_up=true WHERE id=ANY($1::uuid[])`, ids); err != nil {
		t.Fatal(err)
	}
	d.decide(t, ids, "sent_unchanged")
	if jam := articleGate(d.readiness(t, d.adminA), d.articleA); jam != nil && (jam.SentAsWritten != 0 || jam.Gate != "closed") {
		t.Fatalf("10 drafts with lookups = %+v", jam)
	}
}

// The draft says which arguments Colliedesk filled and which the model chose, and the export holds
// the servers, their tools and every call, never the credential.
func TestTheAnswerSaysWhichFieldsAIChose(t *testing.T) {
	d := newDraftDesk(t, allowPrivateLookups)
	d.lookupAllowed(t)
	d.fake.Script(aiprovider.FakeReply{Response: aiprovider.Response{Stop: aiprovider.StopToolUse,
		ToolCalls: []aiprovider.ToolCall{{ID: "call-1", Name: "Billing_get_subscription", Input: json.RawMessage(`{"order_id":"A-1"}`)}}}}, good)
	asked := d.ask(t, d.adminA, d.conversationA, "")
	d.run(t)
	response := request(t, d.api, http.MethodGet, "/api/v1/conversations/"+d.conversationA+"/ai-drafts/"+asked.ID, nil, d.adminA, nil)
	var draft struct {
		Lookups []struct {
			Server string         `json:"server_label"`
			Tool   string         `json:"tool"`
			Filled *string        `json:"filled_by_colliedesk"`
			Chosen []string       `json:"chosen_by_ai"`
			Input  map[string]any `json:"input"`
			Status string         `json:"status"`
			Result *string        `json:"result"`
		} `json:"lookups"`
	}
	decode(t, response, &draft)
	if len(draft.Lookups) != 1 {
		t.Fatalf("draft = %s", response.Body.String())
	}
	call := draft.Lookups[0]
	if call.Server != "Billing" || call.Tool != "get_subscription" || call.Filled == nil || *call.Filled != "email" || !reflect.DeepEqual(call.Chosen, []string{"order_id"}) ||
		call.Input["email"] != ada || call.Input["order_id"] != "A-1" || call.Status != "ok" || call.Result == nil {
		t.Fatalf("lookup = %+v", call)
	}

	exported := request(t, d.api, http.MethodGet, "/api/v1/export", nil, d.adminA, nil)
	if exported.Code != http.StatusOK {
		t.Fatalf("export: %d %s", exported.Code, exported.Body.String())
	}
	files := unzip(t, exported.Body.Bytes())
	servers, calls := string(files["ai-lookup-servers.ndjson"]), string(files["ai-lookup-calls.ndjson"])
	if !strings.Contains(servers, `"label":"Billing"`) || !strings.Contains(servers, `"name":"get_subscription"`) || !strings.Contains(servers, `"customer_argument":"email"`) ||
		!strings.Contains(calls, `"tool":"get_subscription"`) || !strings.Contains(calls, `"order_id":"A-1"`) || !strings.Contains(string(files["ai-drafts.ndjson"]), `"looked_up":true`) {
		t.Fatalf("export = %s / %s", servers, calls)
	}
	if strings.Contains(string(unzipAll(t, exported.Body.Bytes()))+response.Body.String(), lookupCanary) {
		t.Fatal("the credential left the server")
	}
}

// A backtest replays old tickets: what a system says today is not what it said then, and a replay
// must not send it a customer's address.
func TestABacktestLooksNothingUp(t *testing.T) {
	d := newBacktestDesk(t, allowPrivateLookups)
	stand := allowedLookup(t, d.api, d.adminA)
	stand.WaitClosed(t)
	connected, _ := stand.Requests()
	d.answer()
	run := d.start(t, d.adminA, map[string]any{"sample_size": 3})
	d.finish(t, d.workspaceA, run.ID)
	replays := d.requests(draftSystemPrefix)
	if len(replays) == 0 {
		t.Fatal("the backtest wrote no draft")
	}
	for _, request := range replays {
		if len(request.Tools) != 0 {
			t.Fatalf("a replay was offered tools: %+v", request.Tools)
		}
	}
	if after, _ := stand.Requests(); len(after) != len(connected) {
		t.Fatalf("the lookup server got %d requests during the backtest", len(after)-len(connected))
	}
	// The same desk's own draft is offered the tool, so the backtest was not simply without one.
	conversation := create(t, d.api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": d.contactA, "subject": "Plan"})
	d.message(t, d.workspaceA, conversation, "incoming", "Which plan am I on?", time.Now().UTC())
	if response := request(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/ai-drafts", map[string]any{}, d.adminA, nil); response.Code >= 300 {
		t.Fatalf("ask for a draft: %d %s", response.Code, response.Body.String())
	}
	d.tick(t)
	if all := d.requests(draftSystemPrefix); len(all) <= len(replays) || len(all[len(all)-1].Tools) != 1 {
		t.Fatalf("a draft of the same desk was not offered the tool: %d requests", len(all))
	}
}
