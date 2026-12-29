package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
)

// needsAnswer is the model's answer to a ticket that asks for something.
func needsAnswer(needs []string, priority, assignee string) aiprovider.FakeReply {
	reply := triageAnswer(nil, priority, assignee)
	var answer map[string]any
	_ = json.Unmarshal([]byte(reply.Response.JSON), &answer)
	answer["needs"] = needs
	encoded, _ := json.Marshal(answer)
	reply.Response.Text, reply.Response.JSON = string(encoded), string(encoded)
	return reply
}

type needsSuggestion struct {
	ID              string                   `json:"id"`
	Status          string                   `json:"status"`
	Needs           []string                 `json:"needs"`
	AssigneeAgentID *string                  `json:"assignee_agent_id"`
	AssignedByRule  *string                  `json:"assigned_by_rule"`
	Outcome         *string                  `json:"outcome"`
	Skipped         map[string]ai.TriageSkip `json:"skipped"`
}

func (d draftDesk) needsOf(t *testing.T, conversation string) needsSuggestion {
	t.Helper()
	var answer struct {
		Suggestion needsSuggestion `json:"suggestion"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation+"/ai-triage", nil, d.adminA, nil), &answer)
	return answer.Suggestion
}

func (d draftDesk) namedAgent(t *testing.T, email, name string) string {
	t.Helper()
	id := agentID(t, d.api, joinAsAgent(t, d.api, d.adminA, email))
	kbCall(t, d.api, http.MethodPatch, "/api/v1/agents/"+id, map[string]any{"display_name": name}, d.adminA, http.StatusOK, nil)
	return id
}

// salesRuleDesk has a rule that sends every ticket with "invoice" in its subject to Ana, and a customer
// Sam wrote to yesterday: a bug report about the invoice screen lands on the wrong teammate.
func salesRuleDesk(t *testing.T) (d draftDesk, secret, ana, sam string) {
	t.Helper()
	d = newDraftDesk(t)
	d.triageOn(t)
	ana = d.namedAgent(t, "ana@draft-a.example.com", "Ana Sales")
	sam = d.namedAgent(t, "sam@draft-a.example.com", "Sam Rivera")
	secret = connectEmail(t, d.api, d.adminA, "support@draft-a.example.com")
	addRule(t, d.api, d.adminA, map[string]any{"name": "Sales → Ana", "conditions": []map[string]any{{"field": "subject", "value": "invoice"}},
		"actions": map[string]any{"assignee_id": ana}})
	contact := create(t, d.api, d.adminA, "/api/v1/contacts", map[string]any{"name": "Kim", "email": "kim@customer-a.example"})
	earlier := create(t, d.api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Earlier"})
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO messages(workspace_id,conversation_id,kind,body,author_agent_id,created_at) VALUES
		($1,$2,'outgoing','Fixed.',$3,now()-interval '1 day'),($1,$2,'outgoing','Also fixed.',$3,now()-interval '2 days'),
		($1,$2,'outgoing','Long ago.',$4,now()-interval '60 days')`, d.workspaceA, earlier, sam, ana); err != nil {
		t.Fatal(err)
	}
	return d, secret, ana, sam
}

func TestASuggestionNamesAnotherTeammateThanTheRuleThatAssignedTheTicket(t *testing.T) {
	d, secret, ana, sam := salesRuleDesk(t)
	needs := []string{"The invoice screen shows no photos", " ", "Split the shipping fee on the invoice", "The invoice screen shows no photos"}
	d.fake.Script(needsAnswer(needs, "high", "Sam Rivera"))
	conversation := mailIn(t, d.api, secret, "n-1", []string{"From: Kim <kim@customer-a.example>", "To: support@draft-a.example.com", "Subject: Invoice screen"},
		"The invoice screen shows no photos. Please also split the shipping fee.")
	d.run(t)

	got := d.needsOf(t, conversation)
	if want := []string{"The invoice screen shows no photos", "Split the shipping fee on the invoice"}; got.Status != "ready" || !slices.Equal(got.Needs, want) {
		t.Fatalf("needs = %+v, want %v", got, want)
	}
	if got.AssigneeAgentID == nil || *got.AssigneeAgentID != sam || got.AssignedByRule == nil || *got.AssignedByRule != "Sales → Ana" || got.Outcome != nil {
		t.Fatalf("suggestion over a rule = %+v, want Sam open beside the rule's name", got)
	}
	if _, assignee, _ := d.conversationState(t, conversation); assignee != ana {
		t.Fatalf("assignee before anyone accepted = %s, want the rule's", assignee)
	}
	prompt := d.triageRequests()[0].Messages[0].Text
	for _, want := range []string{"<assigned_by_rule>\nRule: Sales → Ana\nAssigned to: Ana Sales\n</assigned_by_rule>",
		"<answered_here>\nSam Rivera: 2 messages in the last 30 days\n</answered_here>"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, prompt)
		}
	}
	kbCall(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/ai-triage/"+got.ID+"/accept", map[string]any{"assignee_agent_id": sam}, d.adminA, http.StatusOK, nil)
	if _, assignee, _ := d.conversationState(t, conversation); assignee != sam {
		t.Fatalf("assignee after accept = %s, want Sam", assignee)
	}
	if after := d.needsOf(t, conversation); after.AssignedByRule != nil || len(after.Needs) != 2 {
		t.Fatalf("after a person reassigned it = %+v", after)
	}
}

// Automatic apply never moves a ticket a rule assigned: the other teammate waits to be accepted.
func TestAutomaticTriageLeavesARulesAssigneeAndKeepsTheSuggestionOpen(t *testing.T) {
	d, secret, ana, sam := salesRuleDesk(t)
	d.autoTriageOn(t, []string{"tags", "priority", "assignee"})
	d.fake.Script(needsAnswer([]string{"The invoice screen shows no photos"}, "high", "Sam Rivera"))
	conversation := mailIn(t, d.api, secret, "n-2", []string{"From: Kim <kim@customer-a.example>", "To: support@draft-a.example.com", "Subject: Invoice screen"}, "No photos.")
	d.run(t)
	got := d.needsOf(t, conversation)
	priority, assignee, _ := d.conversationState(t, conversation)
	if priority != "high" || assignee != ana {
		t.Fatalf("after automatic apply: priority %s, assignee %s, want high and the rule's", priority, assignee)
	}
	if _, skipped := got.Skipped["assignee"]; skipped || got.AssigneeAgentID == nil || *got.AssigneeAgentID != sam || got.Outcome != nil {
		t.Fatalf("suggestion = %+v, want Sam still open", got)
	}
}

// A teammate a person picked while the model answered stays, also on a ticket a rule had assigned.
func TestAPersonsAssigneeWinsOverTheSuggestionOnARulesTicket(t *testing.T) {
	d, secret, _, _ := salesRuleDesk(t)
	lee := d.namedAgent(t, "lee@draft-a.example.com", "Lee Park")
	d.fake.Script(needsAnswer([]string{"The invoice screen shows no photos"}, "normal", "Sam Rivera"))
	conversation := mailIn(t, d.api, secret, "n-3", []string{"From: Kim <kim@customer-a.example>", "To: support@draft-a.example.com", "Subject: Invoice screen"}, "No photos.")
	kbCall(t, d.api, http.MethodPatch, "/api/v1/conversations/"+conversation, map[string]any{"assignee_id": lee}, d.adminA, http.StatusOK, nil)
	d.run(t)
	if got := d.needsOf(t, conversation); got.AssigneeAgentID != nil || got.AssignedByRule != nil || len(got.Needs) != 1 {
		t.Fatalf("suggestion after a person assigned it = %+v", got)
	}
}

// The needs come from what a customer wrote, so they go with the reason 90 days after the suggestion ended.
func TestTheNeedsOfASuggestionAreErasedWithItsReason(t *testing.T) {
	d := newDraftDesk(t)
	d.triageOn(t)
	conversation := d.customerTicket(t, "printer", "normal")
	d.fake.Script(needsAnswer([]string{"1", "2", "3", "4", "5", "6"}, "high", ""))
	d.customerWrites(t, d.workspaceA, conversation, "Six things.", nil)
	d.run(t)
	if got := d.needsOf(t, conversation); !slices.Equal(got.Needs, []string{"1", "2", "3", "4", "5"}) {
		t.Fatalf("needs = %v, want the first five", got.Needs)
	}
	if _, err := d.pool.Exec(context.Background(), `UPDATE ai_triage_suggestions SET created_at=now()-interval '100 days',ready_at=now()-interval '100 days',
		decided_at=now()-interval '91 days',outcome='dismissed' WHERE conversation_id=$1`, conversation); err != nil {
		t.Fatal(err)
	}
	d.run(t)
	if got := d.needsOf(t, conversation); got.Needs == nil || len(got.Needs) != 0 {
		t.Fatalf("needs after 91 days = %v, want an empty list", got.Needs)
	}
}

// In a chat the team may answer from the chat's own app, where Colliedesk knows a teammate only by the
// name shown there: those messages count too, a customer's and another place's do not.
func TestTheSuggestionReadsWhoAnsweredInTheChatTheTicketCameFrom(t *testing.T) {
	d := newDraftDesk(t)
	d.triageOn(t)
	conversation := d.customerTicket(t, "printer", "normal")
	ctx := context.Background()
	channel := queryString(t, d.pool, `INSERT INTO channels(workspace_id,type,name) VALUES($1,'zalo','Chat') RETURNING id::text`, d.workspaceA)
	place := func(external string) string {
		return queryString(t, d.pool, `INSERT INTO channel_threads(workspace_id,channel_id,kind,external_id) VALUES($1,$2,'group',$3) RETURNING id::text`, d.workspaceA, channel, external)
	}
	here, elsewhere := place("group:1"), place("group:2")
	say := func(thread, role, name, age string) string {
		return queryString(t, d.pool, `INSERT INTO channel_thread_items(workspace_id,channel_id,thread_id,direction,role,sender_name,body,disposition,occurred_at)
			VALUES($1,$2,$3,CASE WHEN $4='staff' THEN 'out' ELSE 'in' END,$4,$5,'x',CASE WHEN $4='staff' THEN 'staff' ELSE 'conversation' END,now()-$6::interval) RETURNING id::text`,
			d.workspaceA, channel, thread, role, name, age)
	}
	asked := say(here, "customer", "Kim", "1 hour")
	say(here, "staff", "Sam <R>", "2 days")
	say(here, "staff", "Sam <R>", "3 days")
	say(here, "staff", "Ana", "4 days")
	say(here, "staff", "Long gone", "40 days")
	say(elsewhere, "staff", "Someone else", "1 day")
	if _, err := d.pool.Exec(ctx, `INSERT INTO conversation_thread_items(workspace_id,conversation_id,item_id,reason) VALUES($1,$2,$3,'opened')`, d.workspaceA, conversation, asked); err != nil {
		t.Fatal(err)
	}
	d.fake.Script(needsAnswer([]string{"Fix the printer"}, "normal", ""))
	d.customerWrites(t, d.workspaceA, conversation, "The printer is down.", nil)
	d.run(t)
	prompt := d.triageRequests()[0].Messages[0].Text
	section, _, _ := strings.Cut(prompt, "</answered_here>")
	if !strings.Contains(section, "<answered_here>\nSam") || !strings.Contains(section, ": 2 messages in the last 30 days\nAna: 1 message in") {
		t.Fatalf("prompt = %s", prompt)
	}
	for _, never := range []string{"Long gone", "Someone else", "Kim: ", "Sam <R>"} {
		if strings.Contains(section, never) {
			t.Fatalf("who answered holds %q:\n%s", never, section)
		}
	}
}
