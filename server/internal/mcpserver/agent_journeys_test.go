package mcpserver_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/results"
)

// Agent journeys (#374, docs/internals/journeys.md "Agent journeys"): the daily work of a support team,
// done by an AI agent through a real MCP client against the real server and PostgreSQL, each in a budget
// of tool calls. An agent here is a fixed script, not a model: it takes only what the person who gives
// the task would say (a tag, a conversation code, a number of days, "today"), takes every id from the
// answer of an earlier call, and follows the shortest path the tool descriptions allow.
//
// The budgets are in agentJourneyBudgets, one file. A journey must make exactly its budget of calls:
// when a new tool or field saves one, the budget is lowered in the same PR. A budget is never raised:
// .github/scripts/agent-journey-budget-check.py fails a pull request that raises or drops one.
const agentJourneyBudgets = "testdata/agent-journeys.json"

// agentJourney is one AI agent at work. It counts every tool call twice: here, and on the server
// from the one "mcp tool call" log line each call leaves, so no call goes uncounted.
type agentJourney struct {
	e         *env
	session   *mcp.ClientSession
	workspace string
	calls     []string
	logs      interface{ String() string }
}

func (e *env) startJourney(token, query, workspaceID string) *agentJourney {
	e.t.Helper()
	session := e.connectTo(token, query)
	return &agentJourney{e: e, session: session, workspace: workspaceID, logs: captureLogs(e.t)}
}

// call makes one tool call that must succeed and returns its structured answer.
func (j *agentJourney) call(tool string, args map[string]any) map[string]any {
	j.e.t.Helper()
	j.calls = append(j.calls, tool)
	return j.e.ok(j.session, tool, args)
}

// serverCalls are the tools the server logged a call of in the workspace, in order.
func (j *agentJourney) serverCalls(workspaceID string) []string {
	j.e.t.Helper()
	tools := []string{}
	for _, raw := range strings.Split(strings.TrimSpace(j.logs.String()), "\n") {
		var line map[string]any
		if json.Unmarshal([]byte(raw), &line) == nil && line["msg"] == "mcp tool call" && line["workspace"] == workspaceID {
			tools = append(tools, line["tool"].(string))
		}
	}
	return tools
}

// requireBudget checks the calls against the journey's budget, on both counts.
func (j *agentJourney) requireBudget(name string, budget int) {
	j.e.t.Helper()
	if server := j.serverCalls(j.workspace); !slices.Equal(server, j.calls) {
		j.e.t.Fatalf("%s: the server logged the calls %v, the journey made %v", name, server, j.calls)
	}
	switch made := len(j.calls); {
	case made > budget:
		j.e.t.Errorf("%s made %d tool calls, over its budget of %d in %s: %s. A budget is never raised: "+
			"make the tools answer in fewer calls instead.", name, made, budget, agentJourneyBudgets, strings.Join(j.calls, ", "))
	case made < budget:
		j.e.t.Errorf("%s made %d tool calls, under its budget of %d in %s: %s. Lower its budget to %d.",
			name, made, budget, agentJourneyBudgets, strings.Join(j.calls, ", "), made)
	}
}

// in is the same environment for a subtest: its server, database and workspaces, its own failures.
func (e *env) in(t *testing.T) *env {
	copied := *e
	copied.t = t
	return &copied
}

func TestAgentJourneys(t *testing.T) {
	data, err := os.ReadFile(agentJourneyBudgets)
	if err != nil {
		t.Fatal(err)
	}
	var budgets map[string]int
	if err := json.Unmarshal(data, &budgets); err != nil {
		t.Fatalf("%s: %v", agentJourneyBudgets, err)
	}
	journeys := map[string]func(t *testing.T, e *env) *agentJourney{
		"triage":    triageJourney,
		"answer":    answerJourney,
		"follow_up": followUpJourney,
		"report":    reportJourney,

		"freshdesk_workflow": freshdeskWorkflowJourney,
		"log_time":           logTimeJourney,
		"sandbox_reply":      sandboxReplyJourney,

		"resolve_with_fields": resolveWithFieldsJourney,
		"invite_team":         inviteTeamJourney,
		"group_queue":         groupQueueJourney,
	}
	if names, listed := slices.Sorted(maps.Keys(journeys)), slices.Sorted(maps.Keys(budgets)); !slices.Equal(names, listed) {
		t.Fatalf("%s lists the journeys %v, the test runs %v: every journey has one budget", agentJourneyBudgets, listed, names)
	}
	e := newEnv(t)
	for _, name := range slices.Sorted(maps.Keys(journeys)) {
		t.Run(name, func(t *testing.T) {
			journeys[name](t, e.in(t)).requireBudget(name, budgets[name])
		})
	}
}

// --- triage: find the oldest open conversation nobody owns, read it with its customer, tag it and take it.

func triageJourney(t *testing.T, e *env) *agentJourney {
	a := e.newWorkspace("Triage Desk", "admin@triage-a.example.com")
	b := e.newWorkspace("Other Triage Desk", "admin@triage-b.example.com")
	adminA := agentID(t, e, a)
	opened := func(w workspace, subject, age string) string {
		contact := e.created("/api/v1/contacts", map[string]any{"name": "Customer " + subject, "email": strings.ToLower(strings.ReplaceAll(subject, " ", ".")) + "@cust.example.com"}, w.admin)
		id := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": subject}, w.admin)
		e.incoming(w, id, "Please help with "+subject)
		backdate(t, e, id, age)
		return id
	}
	oldest := opened(a, "Invoice twice", "3 days")
	newer := opened(a, "Password reset", "1 hour")
	taken := opened(a, "Taken long ago", "9 days")
	e.rest(http.MethodPatch, "/api/v1/conversations/"+taken, map[string]any{"assignee_id": adminA}, a.admin)
	waiting := opened(a, "Waiting long ago", "8 days")
	e.rest(http.MethodPatch, "/api/v1/conversations/"+waiting, map[string]any{"status": "pending"}, a.admin)
	theirs := opened(b, "Older in another workspace", "30 days")

	j := e.startJourney(a.draft, "", a.id)
	triage(j, "billing")

	if got := restConversation(t, e, a, oldest); !slices.Equal(tagNames(t, got), []string{"billing"}) || got["assignee_id"] != adminA {
		t.Errorf("the oldest open unassigned conversation is %v, want tagged billing and assigned to %s", got, adminA)
	}
	for _, id := range []string{newer, taken, waiting} {
		if got := restConversation(t, e, a, id); len(tagNames(t, got)) != 0 {
			t.Errorf("conversation %s was tagged: %v", id, got)
		}
	}
	if got := restConversation(t, e, a, newer); got["assignee_id"] != nil {
		t.Errorf("a newer conversation was assigned: %v", got)
	}
	if got := restConversation(t, e, b, theirs); len(tagNames(t, got)) != 0 || got["assignee_id"] != nil {
		t.Errorf("another workspace's conversation was changed: %v", got)
	}
	return j
}

// triage is the agent: the person says which tag and "take it".
func triage(j *agentJourney, tag string) {
	found := j.call("colliedesk_inbox_search", map[string]any{"status": "open", "assignee": "unassigned", "sort": "created_asc", "limit": 1})
	id := at(j.e.t, found, "conversations", 0, "id").(string)
	j.call("colliedesk_conversation_get", map[string]any{"conversation_id": id})
	j.call("colliedesk_conversation_update", map[string]any{"conversation_id": id, "add_tags": []string{tag}, "assignee": "me"})
}

// --- answer: answer a conversation the person names by its code from the knowledge base, send, resolve.

func answerJourney(t *testing.T, e *env) *agentJourney {
	a := e.newWorkspace("Answer Desk", "admin@answer-a.example.com")
	b := e.newWorkspace("Other Answer Desk", "admin@answer-b.example.com")
	const answerA, answerB = "Open tray two and pull the sheet towards you.", "Call the other desk's secret line."
	seed := func(w workspace, answer string) string {
		collection := e.created("/api/v1/kb/collections", map[string]any{"name": "Help"}, w.admin)
		e.created("/api/v1/kb/articles", map[string]any{"collection_id": collection, "title": "Shipping times", "body_md": "Orders ship in a day.", "status": "published"}, w.admin)
		e.created("/api/v1/kb/articles", map[string]any{"collection_id": collection, "title": "Printer paper jams", "body_md": answer, "status": "published"}, w.admin)
		contact := e.created("/api/v1/contacts", map[string]any{"name": "Grace", "email": "grace@" + w.id[:8] + ".example.com"}, w.admin)
		var id string
		for _, subject := range []string{"Where is my order", "Invoice address", "Printer paper jams"} {
			id = e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": subject}, w.admin)
			e.incoming(w, id, "Hello, "+strings.ToLower(subject)+"?")
		}
		return id
	}
	asked := seed(a, answerA)
	theirs := seed(b, answerB)
	ref := restConversation(t, e, a, asked)["display_ref"].(string)
	if restConversation(t, e, b, theirs)["display_ref"] != ref {
		t.Fatalf("the other workspace's conversation does not have the same code %s", ref)
	}

	j := e.startJourney(a.send, "", a.id)
	answer(j, ref)

	got := restConversation(t, e, a, asked)
	if got["status"] != "resolved" {
		t.Errorf("status = %v, want resolved", got["status"])
	}
	status, listed := e.rest(http.MethodGet, "/api/v1/conversations/"+asked+"/messages", nil, a.admin)
	items, _ := listed["items"].([]any)
	if status != http.StatusOK || len(items) != 2 {
		t.Fatalf("messages status=%d %v, want the question and one reply", status, listed)
	}
	reply := items[1].(map[string]any)
	if reply["kind"] != "outgoing" || !strings.Contains(fmt.Sprint(reply["body"]), answerA) || strings.Contains(fmt.Sprint(reply["body"]), answerB) {
		t.Errorf("reply = %v, want this workspace's article", reply)
	}
	if token, _ := reply["agent_token"].(map[string]any); token == nil || token["label"] != "test send" {
		t.Errorf("reply %v does not say the agent's token wrote it", reply)
	}
	if kinds := messageKinds(t, e, b, theirs); len(kinds) != 1 || statusOf(t, e, b, theirs) != "open" {
		t.Errorf("another workspace's conversation with the same code changed: %v, %s", kinds, statusOf(t, e, b, theirs))
	}
	return j
}

// answer is the agent: the person says "answer #3".
func answer(j *agentJourney, ref string) {
	t := j.e.t
	found := j.call("colliedesk_inbox_search", map[string]any{"ref": ref, "limit": 1})
	row := at(t, found, "conversations", 0)
	id := at(t, row, "id").(string)
	read := j.call("colliedesk_conversation_get", map[string]any{"conversation_id": id})
	subject := at(t, row, "untrusted_customer_content", "subject").(string)
	articles := j.call("colliedesk_kb_articles_search", map[string]any{"query": subject, "status": "published", "limit": 1})
	article := j.call("colliedesk_kb_article_get", map[string]any{"article_id": at(t, articles, "articles", 0, "id")})
	body := at(t, article, "article", "team_text", "body").(string) + "\n\n" + at(t, article, "article", "url").(string)
	j.call("colliedesk_reply_send", map[string]any{"conversation_id": id, "body": body, "seen_reply_number": read["latest_reply_number"], "status": "resolved"})
}

// --- follow up: remind every customer the team has waited on for more than N days.

func followUpJourney(t *testing.T, e *env) *agentJourney {
	a := e.newWorkspace("Follow Desk", "admin@follow-a.example.com")
	b := e.newWorkspace("Other Follow Desk", "admin@follow-b.example.com")
	conversation := func(w workspace, subject, status, lastWriter, age string) string {
		contact := e.created("/api/v1/contacts", map[string]any{"name": "Customer " + subject, "email": strings.ToLower(strings.ReplaceAll(subject, " ", ".")) + "@cust.example.com"}, w.admin)
		id := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": subject}, w.admin)
		e.incoming(w, id, "Question about "+subject)
		if lastWriter == "team" {
			if _, err := e.pool.Exec(context.Background(), `INSERT INTO messages(workspace_id,conversation_id,kind,body) VALUES($1,$2,'outgoing','Could you send a screenshot?')`, w.id, id); err != nil {
				t.Fatal(err)
			}
		}
		if status != "open" {
			e.rest(http.MethodPatch, "/api/v1/conversations/"+id, map[string]any{"status": status}, w.admin)
		}
		backdate(t, e, id, age)
		return id
	}
	due := []string{conversation(a, "Waited five days", "pending", "team", "5 days"), conversation(a, "Waited four days", "pending", "team", "4 days")}
	notDue := []string{
		conversation(a, "Waited one day", "pending", "team", "1 day"),
		conversation(a, "Customer wrote last", "pending", "customer", "6 days"),
		conversation(a, "Still open", "open", "team", "7 days"),
	}
	theirs := conversation(b, "Waited long elsewhere", "pending", "team", "20 days")

	j := e.startJourney(a.send, "", a.id)
	followUp(j, 3)

	for _, id := range due {
		if kinds := messageKinds(t, e, a, id); !slices.Equal(kinds, []string{"incoming", "outgoing", "outgoing"}) || statusOf(t, e, a, id) != "pending" {
			t.Errorf("due conversation %s: %v %s, want one reminder and still pending", id, kinds, statusOf(t, e, a, id))
		}
	}
	for _, id := range notDue {
		if kinds := messageKinds(t, e, a, id); len(kinds) > 2 {
			t.Errorf("conversation %s not due was reminded: %v", id, kinds)
		}
	}
	if kinds := messageKinds(t, e, b, theirs); len(kinds) != 2 {
		t.Errorf("another workspace's conversation was reminded: %v", kinds)
	}
	return j
}

// followUp is the agent: the person says "remind the customers we have waited on for more than 3 days".
func followUp(j *agentJourney, days int) {
	t := j.e.t
	before := time.Now().AddDate(0, 0, -days).UTC().Format(time.RFC3339)
	found := j.call("colliedesk_inbox_search", map[string]any{"status": "pending", "awaiting": "customer", "updated_before": before, "sort": "updated_asc", "limit": 50})
	if found["next_cursor"] != nil {
		t.Fatalf("more than one page of conversations to remind: %v", found)
	}
	// A row has no latest_reply_number, so each reminder reads its conversation first: a field on the
	// row would save one call per conversation.
	for _, row := range found["conversations"].([]any) {
		id := at(t, row, "id").(string)
		read := j.call("colliedesk_conversation_get", map[string]any{"conversation_id": id})
		j.call("colliedesk_reply_send", map[string]any{"conversation_id": id, "seen_reply_number": read["latest_reply_number"], "status": "pending",
			"body": "Hello, we have not heard from you: is there anything else we can do?"})
	}
}

// --- report: how many conversations were opened and resolved today, per tag.

func reportJourney(t *testing.T, e *env) *agentJourney {
	ctx := context.Background()
	a := e.newWorkspace("Report Desk", "admin@report-a.example.com")
	b := e.newWorkspace("Other Report Desk", "admin@report-b.example.com")
	zone := daytimeZone(t, time.Now())
	for _, w := range []workspace{a, b} {
		if _, err := e.pool.Exec(ctx, `UPDATE workspaces SET timezone=$2, status_history_since=now()-interval '400 days' WHERE id=$1`, w.id, zone); err != nil {
			t.Fatal(err)
		}
	}
	tags := map[string]string{}
	seed := func(w workspace, subject, tag, status, age string) {
		contact := e.created("/api/v1/contacts", map[string]any{"name": "Customer", "email": strings.ToLower(strings.ReplaceAll(subject, " ", ".")) + "@" + w.id[:8] + ".example.com"}, w.admin)
		id := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": subject}, w.admin)
		e.incoming(w, id, "Text")
		if tag != "" {
			if tags[w.id+tag] == "" {
				tags[w.id+tag] = e.created("/api/v1/tags", map[string]any{"name": tag}, w.admin)
			}
			e.rest(http.MethodPut, "/api/v1/conversations/"+id+"/tags/"+tags[w.id+tag], nil, w.admin)
		}
		if age != "" {
			backdate(t, e, id, age)
		}
		if status != "open" {
			e.rest(http.MethodPatch, "/api/v1/conversations/"+id, map[string]any{"status": status}, w.admin)
		}
	}
	seed(a, "Card declined", "billing", "open", "")
	seed(a, "Refund", "billing", "resolved", "")
	seed(a, "Old invoice", "billing", "open", "3 days")
	seed(a, "Parcel lost", "shipping", "resolved", "")
	seed(a, "Hello", "", "open", "")
	for _, subject := range []string{"Their card", "Their refund", "Their invoice"} {
		seed(b, subject, "billing", "resolved", "")
	}
	worker := results.NewWorker(database.New(e.pool))
	worker.ReportEvery = time.Nanosecond
	if _, err := worker.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}

	j := e.startJourney(a.read, "?toolsets=workspace", a.id)
	got := report(j)

	want := map[string][2]int{"billing": {2, 1}, "shipping": {1, 1}, "No tag": {1, 0}}
	if !maps.Equal(got, want) {
		t.Errorf("today per tag (created, resolved) = %v, want %v", got, want)
	}
	return j
}

// report is the agent: the person says "how many conversations opened and resolved today, per tag".
// It answers (created, resolved) per tag name.
func report(j *agentJourney) map[string][2]int {
	t := j.e.t
	me := j.call("colliedesk_whoami", nil)
	zone, err := time.LoadLocation(at(t, me, "workspace", "timezone").(string))
	if err != nil {
		t.Fatal(err)
	}
	today := time.Now().In(zone).Format(time.DateOnly)
	out := j.call("colliedesk_results_report", map[string]any{"from": today, "to": today})
	if at(t, out, "report", "ready") != true {
		t.Fatalf("report not ready: %v", out)
	}
	counts := map[string][2]int{}
	for _, row := range at(t, out, "report", "by_tag").([]any) {
		name := "No tag"
		if tag, _ := at(t, row, "tag").(map[string]any); tag != nil {
			name = tag["name"].(string)
		}
		created, _ := at(t, row, "created").(float64)
		resolved, _ := at(t, row, "resolved").(float64)
		if created > 0 || resolved > 0 {
			counts[name] = [2]int{int(created), int(resolved)}
		}
	}
	return counts
}

// --- freshdesk workflow: what a team did with an agent over a Freshdesk MCP (#375), on the open ticket
// of a tag: check the policy, note it, take it, answer. docs/user/freshdesk-mcp-map.md shows these calls.

func freshdeskWorkflowJourney(t *testing.T, e *env) *agentJourney {
	a := e.newWorkspace("Refund Desk", "admin@refund-a.example.com")
	b := e.newWorkspace("Other Refund Desk", "admin@refund-b.example.com")
	adminA := agentID(t, e, a)
	const policyA, policyB = "A duplicate charge is refunded within five working days.", "The other desk never refunds anything."
	tags := map[string]string{}
	ticket := func(w workspace, subject, status, tag string) string {
		contact := e.created("/api/v1/contacts", map[string]any{"name": "Grace Hopper", "email": strings.ToLower(strings.ReplaceAll(subject, " ", ".")) + "@" + w.id[:8] + ".example.com"}, w.admin)
		id := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": subject}, w.admin)
		e.incoming(w, id, "Please help: "+subject)
		if tag != "" {
			if tags[w.id+tag] == "" {
				tags[w.id+tag] = e.created("/api/v1/tags", map[string]any{"name": tag}, w.admin)
			}
			e.rest(http.MethodPut, "/api/v1/conversations/"+id+"/tags/"+tags[w.id+tag], nil, w.admin)
		}
		if status != "open" {
			e.rest(http.MethodPatch, "/api/v1/conversations/"+id, map[string]any{"status": status}, w.admin)
		}
		return id
	}
	policy := func(w workspace, body string) {
		collection := e.created("/api/v1/kb/collections", map[string]any{"name": "Billing"}, w.admin)
		e.created("/api/v1/kb/articles", map[string]any{"collection_id": collection, "title": "Refund policy", "body_md": body, "status": "published"}, w.admin)
	}
	policy(a, policyA)
	policy(b, policyB)
	asked := ticket(a, "Charged twice", "open", "refund")
	done := ticket(a, "Refunded last week", "resolved", "refund")
	untagged := ticket(a, "Invoice address", "open", "")
	theirs := ticket(b, "Their double charge", "open", "refund")

	j := e.startJourney(a.send, "", a.id)
	freshdeskWorkflow(j, "refund")
	if shown := freshdeskWorkflowOnTheMap(t); !slices.Equal(shown, j.calls) {
		t.Errorf("%s shows the workflow as %v, the journey calls %v", freshdeskMapPage, shown, j.calls)
	}

	got := restConversation(t, e, a, asked)
	if got["status"] != "pending" || got["priority"] != "urgent" || got["assignee_id"] != adminA || !slices.Equal(tagNames(t, got), []string{"policy-checked", "refund"}) {
		t.Errorf("the refund ticket = %v, want pending, urgent, assigned to %s and tagged policy-checked", got, adminA)
	}
	_, listed := e.rest(http.MethodGet, "/api/v1/conversations/"+asked+"/messages", nil, a.admin)
	items, _ := listed["items"].([]any)
	if kinds := messageKinds(t, e, a, asked); !slices.Equal(kinds, []string{"incoming", "note", "outgoing"}) {
		t.Fatalf("timeline = %v, want the question, the note and one reply", kinds)
	}
	reply := items[2].(map[string]any)
	if body := fmt.Sprint(reply["body"]); !strings.Contains(body, "Grace Hopper") || !strings.Contains(body, policyA) || strings.Contains(body, policyB) {
		t.Errorf("reply = %v, want the customer's name and this workspace's policy", reply)
	}
	for _, id := range []string{done, untagged} {
		if other := restConversation(t, e, a, id); other["priority"] != "normal" || other["assignee_id"] != nil || len(messageKinds(t, e, a, id)) != 1 {
			t.Errorf("another conversation was changed: %v", other)
		}
	}
	if other := restConversation(t, e, b, theirs); other["status"] != "open" || other["priority"] != "normal" || other["assignee_id"] != nil ||
		!slices.Equal(tagNames(t, other), []string{"refund"}) || len(messageKinds(t, e, b, theirs)) != 1 {
		t.Errorf("another workspace's refund ticket was changed: %v", other)
	}
	return j
}

// freshdeskWorkflow is the agent: the person says "take the open ticket tagged refund: check the refund
// policy, leave a note, tag it policy-checked, make it urgent and mine, answer and wait for them".
func freshdeskWorkflow(j *agentJourney, tag string) {
	t := j.e.t
	found := j.call("colliedesk_inbox_search", map[string]any{"status": "open", "tag": tag, "limit": 1})
	id := at(t, found, "conversations", 0, "id").(string)
	read := j.call("colliedesk_conversation_get", map[string]any{"conversation_id": id})
	name := at(t, read, "conversation", "untrusted_customer_content", "contact", "name").(string)
	articles := j.call("colliedesk_kb_articles_search", map[string]any{"query": tag, "status": "published", "limit": 1})
	article := j.call("colliedesk_kb_article_get", map[string]any{"article_id": at(t, articles, "articles", 0, "id")})
	body := at(t, article, "article", "team_text", "body").(string)
	j.call("colliedesk_note_add", map[string]any{"conversation_id": id, "body": "Checked the refund policy: " + at(t, article, "article", "url").(string)})
	j.call("colliedesk_conversation_update", map[string]any{"conversation_id": id, "priority": "urgent", "assignee": "me", "add_tags": []string{"policy-checked"}})
	j.call("colliedesk_reply_send", map[string]any{"conversation_id": id, "seen_reply_number": read["latest_reply_number"], "status": "pending",
		"body": "Hello " + name + ", " + body})
}

// daytimeZone is a timezone where it is at least two hours from midnight now, so "today" of the seed,
// of the report and of the agent is the same day however long the test runs.
func daytimeZone(t *testing.T, now time.Time) string {
	t.Helper()
	for _, name := range []string{"UTC", "Asia/Tokyo"} {
		zone, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		if hour := now.In(zone).Hour(); hour >= 2 && hour < 22 {
			return name
		}
	}
	t.Fatalf("no timezone is two hours from midnight at %s", now)
	return ""
}

// backdate moves a conversation and its messages back by age (a PostgreSQL interval).
func backdate(t *testing.T, e *env, conversationID, age string) {
	t.Helper()
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, `UPDATE messages SET created_at=created_at - $2::interval WHERE conversation_id=$1`, conversationID, age); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE conversations SET created_at=created_at - $2::interval, updated_at=updated_at - $2::interval WHERE id=$1`, conversationID, age); err != nil {
		t.Fatal(err)
	}
}

func agentID(t *testing.T, e *env, w workspace) string {
	t.Helper()
	_, me := e.rest(http.MethodGet, "/api/v1/auth/me", nil, w.admin)
	return at(t, me, "agent", "id").(string)
}

// --- log time: log what was just done on a ticket named by its code, and give the time per company.

func logTimeJourney(t *testing.T, e *env) *agentJourney {
	a := e.newWorkspace("Hours Desk", "admin@hours-a.example.com")
	b := e.newWorkspace("Other Hours Desk", "admin@hours-b.example.com")
	ticket := func(w workspace, subject string) string {
		contact := e.created("/api/v1/contacts", map[string]any{"name": "Customer " + subject, "email": strings.ToLower(strings.ReplaceAll(subject, " ", ".")) + "@" + w.id[:8] + ".example.com"}, w.admin)
		if status, body := e.rest(http.MethodPatch, "/api/v1/contacts/"+contact, map[string]any{"organization": "Globex"}, w.admin); status != http.StatusOK {
			t.Fatalf("set the company: %d %v", status, body)
		}
		return e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": subject}, w.admin)
	}
	named := ticket(a, "Printer setup")
	untouched := ticket(a, "Password reset")
	theirs := ticket(b, "Their printer setup")
	if status, body := e.rest(http.MethodPost, "/api/v1/conversations/"+theirs+"/time-entries", map[string]any{"minutes": 500}, b.admin); status != http.StatusCreated {
		t.Fatalf("their time: %d %v", status, body)
	}
	ref := restConversation(t, e, a, named)["display_ref"].(string)

	j := e.startJourney(a.draft, "", a.id)
	found := j.call("colliedesk_inbox_search", map[string]any{"ref": ref, "limit": 1})
	id := at(t, found, "conversations", 0, "id")
	j.call("colliedesk_time_entry_save", map[string]any{"conversation_id": id, "minutes": 30, "note": "Set up the printer"})
	out := j.call("colliedesk_time_entries_export", map[string]any{})

	if at(t, out, "total", "minutes") != float64(30) || at(t, out, "companies", 0, "untrusted_customer_content", "company") != "Globex" || at(t, out, "rows") != float64(1) {
		t.Errorf("time per company = %v", out)
	}
	for conversation, want := range map[string]int{named: 1, untouched: 0} {
		if _, body := e.rest(http.MethodGet, "/api/v1/conversations/"+conversation+"/time-entries", nil, a.admin); len(at(t, body, "items").([]any)) != want {
			t.Errorf("conversation %s has time %v, want %d entries", conversation, body, want)
		}
	}
	return j
}

// --- sandbox_reply: in a sandbox, learn that it is one, answer the most urgent customer and see that
// the reply reached nobody.

func sandboxReplyJourney(t *testing.T, e *env) *agentJourney {
	w := e.newWorkspace("Journey Sandbox Desk", "admin@sandbox-journey.example.com")
	sandboxID, token := e.sandboxOf(w.admin)

	j := e.startJourney(token, "", sandboxID)
	if who := j.call("colliedesk_whoami", nil); who["sandbox"] != true {
		t.Fatalf("whoami does not say this is a sandbox: %v", who["sandbox_meaning"])
	}
	found := j.call("colliedesk_inbox_search", map[string]any{"status": "open", "priority": "urgent"})
	first := found["conversations"].([]any)[0].(map[string]any)
	read := j.call("colliedesk_conversation_get", map[string]any{"conversation_id": first["id"]})
	sent := j.call("colliedesk_reply_send", map[string]any{"conversation_id": first["id"], "body": "We are on it now.",
		"seen_reply_number": read["latest_reply_number"]})
	if message := sent["message"].(map[string]any); message["simulated"] != true {
		t.Errorf("the reply does not say it was simulated: %v", message)
	}
	return j
}

// --- resolve_with_fields: resolve a conversation, told by the refusal which required fields are empty,
// and fill them in with the resolve.

func resolveWithFieldsJourney(t *testing.T, e *env) *agentJourney {
	a := e.newWorkspace("Required Desk", "admin@required-a.example.com")
	b := e.newWorkspace("Other Required Desk", "admin@required-b.example.com")
	field := func(w workspace, name string) {
		e.created("/api/v1/conversation-fields", map[string]any{"name": name, "type": "dropdown", "required_on_close": true, "options": []string{"Desk", "Chair"}}, w.admin)
	}
	field(a, "Product")
	field(b, "Their product")
	contact := e.created("/api/v1/contacts", map[string]any{"name": "Kim", "email": "kim@required.example.com"}, a.admin)
	id := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "My chair wobbles"}, a.admin)

	j := e.startJourney(a.draft, "", a.id)
	refusal := e.fails(j.session, "colliedesk_conversation_update", map[string]any{"conversation_id": id, "status": "resolved", "notify": false})
	j.calls = append(j.calls, "colliedesk_conversation_update")
	// The refusal alone says what to send.
	for _, word := range []string{"Product (dropdown: Desk, Chair)", "fields"} {
		if !strings.Contains(refusal, word) {
			t.Fatalf("refusal = %q, want %q", refusal, word)
		}
	}
	if strings.Contains(refusal, "Their product") {
		t.Errorf("refusal names another workspace's field: %q", refusal)
	}
	j.call("colliedesk_conversation_update", map[string]any{"conversation_id": id, "status": "resolved", "notify": false, "fields": map[string]any{"Product": "Chair"}})
	if got := restConversation(t, e, a, id); got["status"] != "resolved" {
		t.Errorf("conversation = %v", got)
	}
	return j
}

// --- invite_team: invite the five people who start on Monday.

func inviteTeamJourney(t *testing.T, e *env) *agentJourney {
	w := e.newWorkspace("Monday Team Desk", "admin@monday-team.example.com")
	emails := []any{"ana@monday.example.com", "ben@monday.example.com", "cai@monday.example.com", "dee@monday.example.com", "eli@monday.example.com"}

	j := e.startJourney(w.adminTier, "", w.id)
	invited := j.call("colliedesk_invite_create", map[string]any{"emails": emails})

	for index := range emails {
		if at(t, invited, "people", index, "outcome") != "invited" {
			t.Errorf("person %d = %v", index, at(t, invited, "people", index))
		}
	}
	if _, body := e.rest(http.MethodGet, "/api/v1/auth/invites", nil, w.admin); len(at(t, body, "items").([]any)) != len(emails) {
		t.Errorf("invites = %v", body)
	}
	return j
}

// --- group_queue: take the oldest work nobody owns of one group (#442).

func groupQueueJourney(t *testing.T, e *env) *agentJourney {
	a := e.newWorkspace("Queue Desk", "admin@queue-a.example.com")
	b := e.newWorkspace("Other Queue Desk", "admin@queue-b.example.com")
	seed := func(w workspace) (billing, technical string) {
		contact := e.created("/api/v1/contacts", map[string]any{"name": "Kim", "email": "kim@" + w.id[:8] + ".example.com"}, w.admin)
		opened := func(subject, group string) string {
			id := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": subject}, w.admin)
			if status, body := e.rest(http.MethodPatch, "/api/v1/conversations/"+id, map[string]any{"group_id": group}, w.admin); status != http.StatusOK {
				t.Fatalf("put in group = %d %v", status, body)
			}
			return id
		}
		billingGroup := e.created("/api/v1/groups", map[string]any{"name": "Billing", "agent_ids": []string{agentID(t, e, w)}}, w.admin)
		technicalGroup := e.created("/api/v1/groups", map[string]any{"name": "Technical"}, w.admin)
		return opened("Refund please", billingGroup), opened("App crashes", technicalGroup)
	}
	billing, technical := seed(a)
	theirs, _ := seed(b)

	j := e.startJourney(a.draft, "", a.id)
	found := j.call("colliedesk_inbox_search", map[string]any{"group": "Billing", "status": "open", "assignee": "unassigned", "sort": "created_asc"})
	id := at(t, found, "conversations", 0, "id").(string)
	j.call("colliedesk_conversation_update", map[string]any{"conversation_id": id, "assignee": "me"})

	if id != billing || restConversation(t, e, a, billing)["assignee_id"] != agentID(t, e, a) {
		t.Errorf("took %s, want the Billing conversation %s", id, billing)
	}
	for w, other := range map[*workspace]string{&a: technical, &b: theirs} {
		if got := restConversation(t, e, *w, other); got["assignee_id"] != nil {
			t.Errorf("another conversation was assigned: %v", got)
		}
	}
	return j
}
