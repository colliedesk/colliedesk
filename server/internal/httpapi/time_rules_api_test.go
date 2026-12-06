package httpapi_test

import (
	"context"
	"encoding/json"
	"github.com/colliedesk/colliedesk/server/internal/auth"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/arrivalrules"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/colliedesk/colliedesk/server/internal/timerules"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Rules after a wait (#867, docs/user/rules.md): seen through the API, with the worker's round run at a
// chosen time instead of each minute.

type timeRuleRun struct {
	RuleID  *string          `json:"rule_id"`
	Name    string           `json:"name"`
	Outcome string           `json:"outcome"`
	Applied []map[string]any `json:"applied"`
	Wait    *struct {
		State string `json:"state"`
		Hours int    `json:"hours"`
		Since string `json:"since"`
	} `json:"wait"`
}

type waitedConversation struct {
	ruledConversation
	TimeRules []timeRuleRun `json:"time_rules"`
}

type timeRuleView struct {
	arrivalRule
	Trigger string `json:"trigger"`
	Wait    *struct {
		State string `json:"state"`
		Hours int    `json:"hours"`
	} `json:"wait"`
	ActiveSince *string `json:"active_since"`
}

type timeRuleDesk struct {
	api     http.Handler
	pool    *pgxpool.Pool
	worker  timerules.Worker
	service *auth.Service
	admin   string
	secret  string
}

func newTimeRuleDesk(t *testing.T, name string) timeRuleDesk {
	t.Helper()
	api, service, pool := testAPIWithPool(t)
	slug := strings.ToLower(strings.ReplaceAll(name, " ", "-"))
	admin := createSession(t, api, service, name, "admin@"+slug+".example.com")
	secret := connectEmail(t, api, admin, "support@"+slug+".example.com")
	return timeRuleDesk{api: api, pool: pool, worker: timerules.Worker{Store: store.New(pool)}, service: service, admin: admin, secret: secret}
}

// round runs the worker's round as if it were at.
func (d timeRuleDesk) round(t *testing.T, at time.Time) int {
	t.Helper()
	ran, err := d.worker.RunOnce(context.Background(), at)
	if err != nil {
		t.Fatalf("round at %s: %v", at, err)
	}
	return ran
}

func (d timeRuleDesk) addTimeRule(t *testing.T, body map[string]any) timeRuleView {
	t.Helper()
	body["trigger"] = "time"
	response := request(t, d.api, http.MethodPost, "/api/v1/rules", body, d.admin, nil)
	if response.Code != http.StatusCreated {
		t.Fatalf("POST rule after a wait = %d %s", response.Code, response.Body.String())
	}
	validateContractResponse(t, newRequest(t, http.MethodPost, "/api/v1/rules", body, d.admin, nil), response)
	var rule timeRuleView
	decode(t, response, &rule)
	return rule
}

func (d timeRuleDesk) read(t *testing.T, id string) waitedConversation {
	t.Helper()
	var conversation waitedConversation
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/conversations/"+id, nil, d.admin, nil), &conversation)
	return conversation
}

func (d timeRuleDesk) patch(t *testing.T, id string, body map[string]any) {
	t.Helper()
	if response := request(t, d.api, http.MethodPatch, "/api/v1/conversations/"+id, body, d.admin, nil); response.Code != http.StatusOK {
		t.Fatalf("PATCH conversation %v = %d %s", body, response.Code, response.Body.String())
	}
}

func (d timeRuleDesk) mail(t *testing.T, id, subject string, extra ...string) string {
	t.Helper()
	return mailIn(t, d.api, d.secret, id, append([]string{"From: Kim <kim@customer.example>", "Subject: " + subject}, extra...), "Where is my order?")
}

// backdate makes a conversation's wait begin long ago, as one that has waited since then.
func (d timeRuleDesk) backdate(t *testing.T, id string, ago time.Duration) {
	t.Helper()
	if _, err := d.pool.Exec(context.Background(), `UPDATE conversations SET wait_started_at=now()-$2::interval WHERE id=$1`, id, ago); err != nil {
		t.Fatal(err)
	}
}

// Each state, at its hours and not a minute before; once per wait. A team reply ends waiting on the
// team, a new customer message starts a new wait; a reassignment does not; an action that changes
// nothing still counts as the run of that wait.
func TestARuleAfterAWaitActsOnceWhenTheCustomerWaitedOnTheTeam(t *testing.T) {
	d := newTimeRuleDesk(t, "Wait Desk")
	ana := joinAsAgent(t, d.api, d.admin, "ana@wait-desk.example.com")
	anaID := agentID(t, d.api, ana)
	rule := d.addTimeRule(t, map[string]any{"name": "Late → Urgent", "wait": map[string]any{"state": "waiting_on_team", "hours": 4},
		"actions": map[string]any{"priority": "urgent"}})
	if rule.Trigger != "time" || rule.Wait == nil || rule.Wait.State != "waiting_on_team" || rule.Wait.Hours != 4 || rule.ActiveSince == nil ||
		len(rule.Conditions) != 0 || rule.Match != "all" {
		t.Fatalf("created rule = %+v", rule)
	}

	before := time.Now()
	opened := d.mail(t, "w-1", "Order")
	if got := d.read(t, opened); len(got.TimeRules) != 0 || len(got.ArrivalRules) != 0 {
		t.Fatalf("a rule after a wait ran as the conversation opened: %+v", got)
	}
	if ran := d.round(t, before.Add(4*time.Hour-time.Minute)); ran != 0 {
		t.Fatalf("ran %d a minute before its hours", ran)
	}
	after := time.Now()
	if ran := d.round(t, after.Add(4*time.Hour+time.Minute)); ran != 1 {
		t.Fatalf("ran %d at its hours", ran)
	}
	got := d.read(t, opened)
	if got.Priority != "urgent" || len(got.TimeRules) != 1 || got.TimeRules[0].Name != "Late → Urgent" || got.TimeRules[0].Outcome != "applied" ||
		got.TimeRules[0].Wait == nil || got.TimeRules[0].Wait.State != "waiting_on_team" || got.TimeRules[0].Wait.Hours != 4 || got.TimeRules[0].Wait.Since == "" ||
		len(got.TimeRules[0].Applied) != 1 || got.TimeRules[0].RuleID == nil || *got.TimeRules[0].RuleID != rule.ID || len(got.ArrivalRules) != 0 {
		t.Fatalf("after its hours = %+v", got)
	}
	path := "/api/v1/conversations/" + opened
	validateContractResponse(t, newRequest(t, http.MethodGet, path, nil, d.admin, nil), request(t, d.api, http.MethodGet, path, nil, d.admin, nil))
	if ran := d.round(t, after.Add(30*time.Hour)); ran != 0 {
		t.Fatalf("ran %d again in the same wait", ran)
	}
	// Assigning starts no new wait.
	d.patch(t, opened, map[string]any{"assignee_id": anaID})
	if ran := d.round(t, time.Now().Add(30*time.Hour)); ran != 0 {
		t.Fatalf("an assignment started a new wait: ran %d", ran)
	}
	// The team replies: no longer waiting on the team.
	reply(t, d.api, d.admin, opened, "We are on it.")
	if ran := d.round(t, time.Now().Add(30*time.Hour)); ran != 0 {
		t.Fatalf("ran %d while the customer waited on nobody", ran)
	}
	// The customer writes again: a new wait. The priority is already urgent, so it changes nothing.
	mailIn(t, d.api, d.secret, "w-2", []string{"From: kim@customer.example", "Subject: Re: Order", "In-Reply-To: <w-1@customer.example>"}, "Any news?")
	if ran := d.round(t, time.Now().Add(4*time.Hour+time.Minute)); ran != 1 {
		t.Fatalf("ran %d in the new wait", ran)
	}
	got = d.read(t, opened)
	if len(got.TimeRules) != 2 || got.TimeRules[1].Outcome != "applied" || len(got.TimeRules[1].Applied) != 0 || got.TimeRules[1].Wait.Since == got.TimeRules[0].Wait.Since {
		t.Fatalf("second wait = %+v", got.TimeRules)
	}
	// Two waits on one conversation: it acted on one conversation.
	if listed := ruleByID(t, d.api, d.admin, rule.ID); listed.MatchedCount != 1 || listed.LastMatchedAt == nil {
		t.Fatalf("listed = %+v", listed)
	}
}

// Pending counts from the status change, and every status change starts a new wait. Resolved, closed
// and spam conversations are never touched.
func TestARuleAfterAWaitOnPendingStartsAgainOnEachStatusChange(t *testing.T) {
	d := newTimeRuleDesk(t, "Pending Desk")
	chase := create(t, d.api, d.admin, "/api/v1/tags", map[string]any{"name": "chase"})
	d.addTimeRule(t, map[string]any{"name": "Chase", "wait": map[string]any{"state": "pending", "hours": 2}, "actions": map[string]any{"tag_ids": []string{chase}}})
	d.addTimeRule(t, map[string]any{"name": "Late", "wait": map[string]any{"state": "waiting_on_team", "hours": 1}, "actions": map[string]any{"priority": "high"}})
	waiting := d.mail(t, "p-1", "One")
	resolved := d.mail(t, "p-2", "Two")
	closed := d.mail(t, "p-3", "Three")
	d.patch(t, waiting, map[string]any{"status": "pending"})
	d.patch(t, resolved, map[string]any{"status": "resolved"})
	d.patch(t, closed, map[string]any{"status": "closed"})
	if response := request(t, d.api, http.MethodPut, "/api/v1/conversations/spam", map[string]any{"ids": []string{d.mail(t, "p-4", "Four")}, "spam": true}, d.admin, nil); response.Code != http.StatusOK {
		t.Fatalf("spam = %d", response.Code)
	}
	at := time.Now()
	if ran := d.round(t, at.Add(2*time.Hour-time.Minute)); ran != 0 {
		t.Fatalf("ran %d before pending's hours", ran)
	}
	if ran := d.round(t, at.Add(2*time.Hour+time.Minute)); ran != 1 {
		t.Fatalf("ran %d at pending's hours", ran)
	}
	if got := d.read(t, waiting); tagNames(got.ruledConversation) != "chase" || len(got.TimeRules) != 1 || got.TimeRules[0].Name != "Chase" {
		t.Fatalf("pending = %+v", got)
	}
	for _, id := range []string{resolved, closed} {
		if got := d.read(t, id); len(got.TimeRules) != 0 || got.Priority != "normal" {
			t.Fatalf("a %s conversation was touched: %+v", got.Status, got)
		}
	}
	// Open and pending again: a new wait each time.
	d.patch(t, waiting, map[string]any{"status": "open"})
	d.patch(t, waiting, map[string]any{"status": "pending"})
	if ran := d.round(t, time.Now().Add(2*time.Hour+time.Minute)); ran != 1 {
		t.Fatalf("ran %d after a new pending wait", ran)
	}
	if got := d.read(t, waiting); len(got.TimeRules) != 2 || len(got.TimeRules[1].Applied) != 0 {
		t.Fatalf("a new pending wait = %+v", got.TimeRules)
	}
	// Two waits, one conversation: the rule acted on one conversation.
	for _, rule := range listTimeRules(t, d) {
		if rule.Name == "Chase" && rule.MatchedCount != 1 {
			t.Fatalf("Chase acted on %d conversations, want 1", rule.MatchedCount)
		}
	}
}

// Open and unassigned counts from the unassignment: a conversation that waited three days and is then
// unassigned is acted on its hours after that. Assigning and unassigning again in the same wait runs no
// rule twice.
func TestARuleAfterAWaitOnUnassignedCountsFromTheUnassignment(t *testing.T) {
	d := newTimeRuleDesk(t, "Unassigned Desk")
	ana := joinAsAgent(t, d.api, d.admin, "ana@unassigned-desk.example.com")
	ben := joinAsAgent(t, d.api, d.admin, "ben@unassigned-desk.example.com")
	anaID, benID := agentID(t, d.api, ana), agentID(t, d.api, ben)
	d.addTimeRule(t, map[string]any{"name": "Nobody → Ana", "wait": map[string]any{"state": "open_unassigned", "hours": 3}, "actions": map[string]any{"assignee_id": anaID}})
	opened := d.mail(t, "u-1", "Hello")
	d.patch(t, opened, map[string]any{"assignee_id": benID})
	d.backdate(t, opened, 72*time.Hour)
	if ran := d.round(t, time.Now().Add(5*time.Hour)); ran != 0 {
		t.Fatalf("ran %d on an assigned conversation", ran)
	}
	d.patch(t, opened, map[string]any{"assignee_id": nil})
	unassigned := time.Now()
	if ran := d.round(t, unassigned.Add(3*time.Hour-2*time.Minute)); ran != 0 {
		t.Fatalf("ran %d before its hours after the unassignment", ran)
	}
	if ran := d.round(t, time.Now().Add(3*time.Hour+time.Minute)); ran != 1 {
		t.Fatalf("ran %d its hours after the unassignment", ran)
	}
	if got := d.read(t, opened); got.AssigneeID == nil || *got.AssigneeID != anaID {
		t.Fatalf("assignee = %+v", got.AssigneeID)
	}
	d.patch(t, opened, map[string]any{"assignee_id": nil})
	if ran := d.round(t, time.Now().Add(10*time.Hour)); ran != 0 {
		t.Fatalf("ran %d twice in one wait", ran)
	}
	// A conversation never assigned counts from its wait.
	fresh := d.mail(t, "u-2", "New")
	if ran := d.round(t, time.Now().Add(3*time.Hour+time.Minute)); ran != 1 {
		t.Fatalf("ran %d on a conversation never assigned", ran)
	}
	if got := d.read(t, fresh); got.AssigneeID == nil || *got.AssigneeID != anaID {
		t.Fatalf("never assigned = %+v", got.AssigneeID)
	}
}

// A rule off, or in the trash, does nothing. A rule counts from when it is turned on, created or
// restored, so a backlog that waited days is acted on its hours after that, not at once.
func TestARuleAfterAWaitCountsFromWhenItIsOn(t *testing.T) {
	d := newTimeRuleDesk(t, "Backlog Desk")
	old := d.mail(t, "b-1", "Old")
	d.backdate(t, old, 72*time.Hour)
	rule := d.addTimeRule(t, map[string]any{"name": "Day", "wait": map[string]any{"state": "waiting_on_team", "hours": 24}, "actions": map[string]any{"priority": "high"}})
	if ran := d.round(t, time.Now().Add(time.Minute)); ran != 0 {
		t.Fatalf("a new rule acted on the backlog at once: %d", ran)
	}
	changeRule(t, d.api, d.admin, rule.ID, map[string]any{"enabled": false})
	if ran := d.round(t, time.Now().Add(100*time.Hour)); ran != 0 {
		t.Fatalf("a rule turned off ran %d", ran)
	}
	changeRule(t, d.api, d.admin, rule.ID, map[string]any{"enabled": true})
	on := time.Now()
	if ran := d.round(t, on.Add(23*time.Hour)); ran != 0 {
		t.Fatalf("ran %d before 24 h after it was turned on", ran)
	}
	if request(t, d.api, http.MethodDelete, "/api/v1/rules/"+rule.ID, nil, d.admin, nil).Code != http.StatusOK {
		t.Fatal("delete")
	}
	if ran := d.round(t, on.Add(100*time.Hour)); ran != 0 {
		t.Fatalf("a rule in the trash ran %d", ran)
	}
	if response := request(t, d.api, http.MethodPost, "/api/v1/rules/"+rule.ID+"/restore", nil, d.admin, nil); response.Code != http.StatusOK {
		t.Fatalf("restore = %d", response.Code)
	}
	restored := time.Now()
	var view timeRuleView
	for _, listed := range listTimeRules(t, d) {
		if listed.ID == rule.ID {
			view = listed
		}
	}
	if view.ActiveSince == nil || !parseTime(t, *view.ActiveSince).After(parseTime(t, *rule.ActiveSince)) {
		t.Fatalf("restored rule = %+v", view)
	}
	if ran := d.round(t, restored.Add(23*time.Hour)); ran != 0 {
		t.Fatalf("ran %d before 24 h after the restore", ran)
	}
	if ran := d.round(t, time.Now().Add(24*time.Hour+time.Minute)); ran != 1 {
		t.Fatalf("ran %d 24 h after the restore", ran)
	}
}

func parseTime(t *testing.T, value string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func listTimeRules(t *testing.T, d timeRuleDesk) []timeRuleView {
	t.Helper()
	var list struct {
		Items []timeRuleView `json:"items"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/rules", nil, d.admin, nil), &list)
	return list.Items
}

// Two rules on one wait both run, in their order; a rule that sets a status starts a new wait for
// every rule, and does not run again in the wait it opened.
func TestRulesAfterAWaitClimbALadderInOrder(t *testing.T) {
	d := newTimeRuleDesk(t, "Ladder Desk")
	lead := joinAsAgent(t, d.api, d.admin, "lead@ladder-desk.example.com")
	leadID := agentID(t, d.api, lead)
	d.addTimeRule(t, map[string]any{"name": "4 h", "wait": map[string]any{"state": "waiting_on_team", "hours": 4}, "actions": map[string]any{"priority": "high"}})
	d.addTimeRule(t, map[string]any{"name": "24 h", "wait": map[string]any{"state": "waiting_on_team", "hours": 24},
		"actions": map[string]any{"assignee_id": leadID, "priority": "urgent"}})
	opened := d.mail(t, "l-1", "Ladder")
	at := time.Now()
	if ran := d.round(t, at.Add(4*time.Hour+time.Minute)); ran != 1 {
		t.Fatalf("ran %d at 4 h", ran)
	}
	if got := d.read(t, opened); got.Priority != "high" || got.AssigneeID != nil {
		t.Fatalf("at 4 h = %+v", got)
	}
	if ran := d.round(t, at.Add(24*time.Hour+time.Minute)); ran != 1 {
		t.Fatalf("ran %d at 24 h", ran)
	}
	got := d.read(t, opened)
	if got.Priority != "urgent" || got.AssigneeID == nil || *got.AssigneeID != leadID || len(got.TimeRules) != 2 || got.TimeRules[0].Name != "4 h" || got.TimeRules[1].Name != "24 h" {
		t.Fatalf("at 24 h = %+v", got)
	}

	// Both due at once: both run in one round, in order.
	second := d.mail(t, "l-2", "Ladder two")
	if ran := d.round(t, time.Now().Add(48*time.Hour)); ran != 2 {
		t.Fatalf("ran %d with both due", ran)
	}
	if got := d.read(t, second); len(got.TimeRules) != 2 || got.TimeRules[0].Name != "4 h" || got.TimeRules[1].Name != "24 h" || got.Priority != "urgent" {
		t.Fatalf("both due = %+v", got.TimeRules)
	}

	// A rule that sets pending: its wait ends, it does not run again on the pending wait it opened.
	park := d.addTimeRule(t, map[string]any{"name": "Park", "wait": map[string]any{"state": "open_unassigned", "hours": 1}, "actions": map[string]any{"status": "pending"}})
	third := d.mail(t, "l-3", "Park me")
	if ran := d.round(t, time.Now().Add(time.Hour+time.Minute)); ran != 1 {
		t.Fatalf("ran %d for park", ran)
	}
	if got := d.read(t, third); got.Status != "pending" || len(got.TimeRules) != 1 || got.TimeRules[0].Name != "Park" ||
		got.LastStatusChange == nil || got.LastStatusChange.By != "rule" || got.LastStatusChange.Name == nil || *got.LastStatusChange.Name != "Park" {
		t.Fatalf("parked = %+v", got)
	}
	if ran := d.round(t, time.Now().Add(100*time.Hour)); ran != 0 {
		t.Fatalf("ran %d on the wait a rule opened", ran)
	}
	_ = park
}

// Other conditions: read once when due (the contact's address, the subject, the customer's first
// message), all must match, and a miss is not read again in the same wait until the rule is saved.
func TestARuleAfterAWaitReadsItsConditionsOnceWhenDue(t *testing.T) {
	d := newTimeRuleDesk(t, "Condition Desk")
	rule := d.addTimeRule(t, map[string]any{"name": "Refunds", "wait": map[string]any{"state": "waiting_on_team", "hours": 1},
		"conditions": []map[string]any{{"field": "from_domain", "value": "customer.example"}, {"field": "body", "value": "order"}, {"field": "subject", "value": "refund"}},
		"actions":    map[string]any{"priority": "urgent"}})
	if len(rule.Conditions) != 3 {
		t.Fatalf("conditions = %+v", rule.Conditions)
	}
	refund := d.mail(t, "c-1", "Refund please")
	other := d.mail(t, "c-2", "Invoice")
	if ran := d.round(t, time.Now().Add(time.Hour+time.Minute)); ran != 1 {
		t.Fatalf("ran %d", ran)
	}
	if got := d.read(t, refund); got.Priority != "urgent" {
		t.Fatalf("matching = %+v", got)
	}
	if got := d.read(t, other); got.Priority != "normal" || len(got.TimeRules) != 0 {
		t.Fatalf("not matching = %+v", got)
	}
	if n := queryString(t, d.pool, `SELECT count(*)::text FROM time_rule_misses WHERE conversation_id=$1`, other); n != "1" {
		t.Fatalf("misses = %s", n)
	}
	due, err := store.New(d.pool).TimeRulesDue(context.Background(), time.Now().Add(5*time.Hour), 200)
	if err != nil || len(due) != 0 {
		t.Fatalf("a miss is due again in its wait: %v %v", due, err)
	}
	// Saved: read again.
	changeRule(t, d.api, d.admin, rule.ID, map[string]any{"conditions": []map[string]any{{"field": "subject", "value": "invoice"}}})
	if ran := d.round(t, time.Now().Add(time.Hour+time.Minute)); ran != 1 {
		t.Fatalf("ran %d after the rule was saved", ran)
	}
	if got := d.read(t, other); got.Priority != "urgent" {
		t.Fatalf("after save = %+v", got)
	}
}

// What a rule after a wait cannot be is named field by field; an arrival rule still needs a condition.
// What it stores starts with a condition an older image does not know, with match all, so an older
// image never runs it; the API never shows that condition.
func TestARuleAfterAWaitIsCheckedAndAnOlderImageNeverRunsIt(t *testing.T) {
	d := newTimeRuleDesk(t, "Check Desk")
	bad := func(body map[string]any, field string) {
		t.Helper()
		response := request(t, d.api, http.MethodPost, "/api/v1/rules", body, d.admin, nil)
		if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), `"`+field+`"`) {
			t.Fatalf("%v = %d %s; want 422 naming %s", body, response.Code, response.Body.String(), field)
		}
	}
	act := map[string]any{"priority": "high"}
	wait := map[string]any{"state": "pending", "hours": 2}
	bad(map[string]any{"name": "No wait", "trigger": "time", "actions": act}, "wait")
	bad(map[string]any{"name": "Wait on arrival", "wait": wait, "conditions": []map[string]any{{"field": "subject", "value": "x"}}, "actions": act}, "wait")
	bad(map[string]any{"name": "No conditions", "actions": act}, "conditions")
	bad(map[string]any{"name": "Sent to", "trigger": "time", "wait": wait, "conditions": []map[string]any{{"field": "to", "value": "help@check.example"}}, "actions": act}, "conditions.0.field")
	bad(map[string]any{"name": "Any", "trigger": "time", "wait": wait, "match": "any", "actions": act}, "match")
	bad(map[string]any{"name": "Hours", "trigger": "time", "wait": map[string]any{"state": "pending", "hours": 8761}, "actions": act}, "wait.hours")
	bad(map[string]any{"name": "State", "trigger": "time", "wait": map[string]any{"state": "late", "hours": 1}, "actions": act}, "wait.state")
	bad(map[string]any{"name": "Kind", "trigger": "later", "actions": act}, "trigger")
	ten := make([]map[string]any, 10)
	for i := range ten {
		ten[i] = map[string]any{"field": "subject", "value": "x"}
	}
	bad(map[string]any{"name": "Ten", "trigger": "time", "wait": wait, "conditions": ten, "actions": act}, "conditions")

	rule := d.addTimeRule(t, map[string]any{"name": "Nine", "wait": wait, "conditions": ten[:9], "actions": act})
	arrival := addRule(t, d.api, d.admin, map[string]any{"name": "On arrival", "conditions": []map[string]any{{"field": "subject", "value": "x"}}, "actions": act})
	patchBad := func(id string, body map[string]any, field string) {
		t.Helper()
		body["updated_at"] = ruleByID(t, d.api, d.admin, id).UpdatedAt
		response := request(t, d.api, http.MethodPatch, "/api/v1/rules/"+id, body, d.admin, nil)
		if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), `"`+field+`"`) {
			t.Fatalf("PATCH %v = %d %s; want 422 naming %s", body, response.Code, response.Body.String(), field)
		}
	}
	patchBad(rule.ID, map[string]any{"trigger": "arrival"}, "trigger")
	patchBad(rule.ID, map[string]any{"match": "any"}, "match")
	patchBad(rule.ID, map[string]any{"conditions": ten}, "conditions")
	patchBad(rule.ID, map[string]any{"conditions": []map[string]any{{"field": "to", "value": "a@b.example"}}}, "conditions.0.field")
	patchBad(arrival.ID, map[string]any{"wait": wait}, "wait")
	patchBad(arrival.ID, map[string]any{"conditions": []map[string]any{}}, "conditions")

	// The wait changes as a whole; no conditions is fine on a rule after a wait.
	body := map[string]any{"wait": map[string]any{"state": "waiting_on_team", "hours": 48}, "conditions": []map[string]any{}}
	body["updated_at"] = ruleByID(t, d.api, d.admin, rule.ID).UpdatedAt
	response := request(t, d.api, http.MethodPatch, "/api/v1/rules/"+rule.ID, body, d.admin, nil)
	var changed timeRuleView
	decode(t, response, &changed)
	if response.Code != http.StatusOK || changed.Wait == nil || changed.Wait.State != "waiting_on_team" || changed.Wait.Hours != 48 || len(changed.Conditions) != 0 {
		t.Fatalf("PATCH wait = %d %+v", response.Code, changed)
	}

	var stored []byte
	var match string
	if err := d.pool.QueryRow(context.Background(), `SELECT conditions,match FROM arrival_rules WHERE id=$1`, rule.ID).Scan(&stored, &match); err != nil {
		t.Fatal(err)
	}
	var conditions []domain.ArrivalRuleCondition
	if err := json.Unmarshal(stored, &conditions); err != nil {
		t.Fatal(err)
	}
	if match != "all" || len(conditions) != 1 || conditions[0].Field != "waited" || conditions[0].Value != "waiting_on_team:48" {
		t.Fatalf("stored = %s %s", match, stored)
	}
	// An older image matches every enabled rule as an arrival rule: never this one.
	if arrivalrules.Matches(arrivalrules.Rule{Match: match, Conditions: conditions}, arrivalrules.Prepare(arrivalrules.Message{From: "kim@customer.example", Subject: "waiting_on_team:48", Body: "waited"})) {
		t.Fatal("an older image would run a rule after a wait")
	}
}

// A rule that fails is recorded failed once for its wait and logged; the other rules and conversations
// still run, and the next round does not try it again.
func TestAFailingRuleAfterAWaitStopsNothingElse(t *testing.T) {
	d := newTimeRuleDesk(t, "Broken Desk")
	broken := d.addTimeRule(t, map[string]any{"name": "Broken", "wait": map[string]any{"state": "waiting_on_team", "hours": 1}, "actions": map[string]any{"priority": "urgent"}})
	d.addTimeRule(t, map[string]any{"name": "Working", "wait": map[string]any{"state": "waiting_on_team", "hours": 1}, "actions": map[string]any{"priority": "high"}})
	store.FailArrivalRuleForTest(broken.ID)
	one, two := d.mail(t, "f-1", "One"), d.mail(t, "f-2", "Two")
	if ran := d.round(t, time.Now().Add(time.Hour+time.Minute)); ran != 4 {
		t.Fatalf("ran %d", ran)
	}
	for _, id := range []string{one, two} {
		got := d.read(t, id)
		if got.Priority != "high" || len(got.TimeRules) != 2 || got.TimeRules[0].Name != "Broken" || got.TimeRules[0].Outcome != "failed" || got.TimeRules[1].Outcome != "applied" {
			t.Fatalf("after a failing rule = %+v", got)
		}
	}
	if ran := d.round(t, time.Now().Add(5*time.Hour)); ran != 0 {
		t.Fatalf("the failed rule was tried again: %d", ran)
	}
	if listed := ruleByID(t, d.api, d.admin, broken.ID); listed.LastError == nil || listed.MatchedCount != 0 {
		t.Fatalf("broken listed = %+v", listed)
	}
}

// The status line names the rule that set the status, also when an arrival rule and a rule after a
// wait both ran: whichever set it, in either order.
func TestTheStatusLineNamesTheRuleThatSetIt(t *testing.T) {
	d := newTimeRuleDesk(t, "Status Desk")
	tag := create(t, d.api, d.admin, "/api/v1/tags", map[string]any{"name": "late"})
	addRule(t, d.api, d.admin, map[string]any{"name": "Arrive pending", "conditions": []map[string]any{{"field": "subject", "value": "park"}}, "actions": map[string]any{"status": "pending"}})
	d.addTimeRule(t, map[string]any{"name": "Tag late", "wait": map[string]any{"state": "pending", "hours": 1}, "actions": map[string]any{"tag_ids": []string{tag}}})
	parked := d.mail(t, "s-1", "park this")
	if ran := d.round(t, time.Now().Add(time.Hour+time.Minute)); ran != 1 {
		t.Fatalf("ran %d", ran)
	}
	got := d.read(t, parked)
	if got.LastStatusChange == nil || got.LastStatusChange.Name == nil || *got.LastStatusChange.Name != "Arrive pending" || tagNames(got.ruledConversation) != "late" {
		t.Fatalf("a rule after a wait that only tagged = %+v", got)
	}
	d.addTimeRule(t, map[string]any{"name": "Reopen", "wait": map[string]any{"state": "pending", "hours": 2}, "actions": map[string]any{"status": "open"}})
	if ran := d.round(t, time.Now().Add(100*time.Hour)); ran != 1 {
		t.Fatalf("ran %d", ran)
	}
	got = d.read(t, parked)
	if got.Status != "open" || got.LastStatusChange == nil || got.LastStatusChange.Name == nil || *got.LastStatusChange.Name != "Reopen" {
		t.Fatalf("a rule after a wait that set the status = %+v", got.LastStatusChange)
	}
}

// A rule after a wait acts in its own workspace only: a conversation of another workspace in the same
// state is left alone, even when asked for by id, and the rule is not another workspace's to read or
// change.
func TestRulesAfterAWaitStayInTheirWorkspace(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	adminA := createSession(t, api, service, "Wait A", "admin@wait-a.example.com")
	adminB := createSession(t, api, service, "Wait B", "admin@wait-b.example.com")
	secretB := connectEmail(t, api, adminB, "support@wait-b.example.com")
	response := request(t, api, http.MethodPost, "/api/v1/rules", map[string]any{"name": "A late", "trigger": "time",
		"wait": map[string]any{"state": "waiting_on_team", "hours": 1}, "actions": map[string]any{"priority": "urgent"}}, adminA, nil)
	var rule timeRuleView
	decode(t, response, &rule)
	opened := mailIn(t, api, secretB, "x-1", []string{"From: a@customer.example", "Subject: x"}, "x")
	worker := timerules.Worker{Store: store.New(pool)}
	if ran, err := worker.RunOnce(context.Background(), time.Now().Add(10*time.Hour)); err != nil || ran != 0 {
		t.Fatalf("A's rule ran %d on B (%v)", ran, err)
	}
	ran, err := store.New(pool).RunTimeRule(context.Background(), store.TimeRuleCandidate{WorkspaceID: workspaceID(t, api, adminA), RuleID: rule.ID,
		ConversationID: opened, WaitStartedAt: time.Now()}, time.Now().Add(10*time.Hour))
	if err != nil || ran {
		t.Fatalf("A's rule asked for B's conversation: %v %v", ran, err)
	}
	ran, err = store.New(pool).RunTimeRule(context.Background(), store.TimeRuleCandidate{WorkspaceID: workspaceID(t, api, adminB), RuleID: rule.ID,
		ConversationID: opened, WaitStartedAt: time.Now()}, time.Now().Add(10*time.Hour))
	if err != nil || ran {
		t.Fatalf("A's rule ran in B: %v %v", ran, err)
	}
	var got waitedConversation
	decode(t, request(t, api, http.MethodGet, "/api/v1/conversations/"+opened, nil, adminB, nil), &got)
	if got.Priority != "normal" || len(got.TimeRules) != 0 {
		t.Fatalf("B's conversation = %+v", got)
	}
	for _, call := range []struct{ method, path string }{
		{http.MethodPatch, "/api/v1/rules/" + rule.ID}, {http.MethodDelete, "/api/v1/rules/" + rule.ID}, {http.MethodPost, "/api/v1/rules/" + rule.ID + "/restore"},
	} {
		if response := request(t, api, call.method, call.path, map[string]any{"updated_at": rule.UpdatedAt, "wait": map[string]any{"state": "pending", "hours": 1}}, adminB, nil); response.Code != http.StatusNotFound {
			t.Fatalf("%s %s from B = %d", call.method, call.path, response.Code)
		}
	}
}

// Two servers running their rounds at once run each rule once per wait.
func TestRulesAfterAWaitRunOnceWithTwoWorkersAtOnce(t *testing.T) {
	d := newTimeRuleDesk(t, "Race Desk")
	d.addTimeRule(t, map[string]any{"name": "Late", "wait": map[string]any{"state": "waiting_on_team", "hours": 1}, "actions": map[string]any{"priority": "high"}})
	ids := []string{d.mail(t, "r-1", "One"), d.mail(t, "r-2", "Two"), d.mail(t, "r-3", "Three")}
	at := time.Now().Add(2 * time.Hour)
	var wg sync.WaitGroup
	var mu sync.Mutex
	total := 0
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ran, err := d.worker.RunOnce(context.Background(), at)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			total += ran
			mu.Unlock()
		}()
	}
	wg.Wait()
	if total != len(ids) {
		t.Fatalf("ran %d times for %d conversations", total, len(ids))
	}
	for _, id := range ids {
		if got := d.read(t, id); len(got.TimeRules) != 1 {
			t.Fatalf("runs = %+v", got.TimeRules)
		}
	}
}

// A rule saved while a round goes keeps no scan mark from that round: what it is due for is looked
// at again from the start.
func TestARuleSavedDuringARoundIsScannedAgain(t *testing.T) {
	d := newTimeRuleDesk(t, "Mark Desk")
	rule := d.addTimeRule(t, map[string]any{"name": "Late", "wait": map[string]any{"state": "waiting_on_team", "hours": 1}, "actions": map[string]any{"priority": "high"}})
	s := store.New(d.pool)
	scans, began, err := s.TimeRuleScans(context.Background())
	if err != nil || len(scans) != 1 {
		t.Fatalf("scans = %v %v", scans, err)
	}
	changeRule(t, d.api, d.admin, rule.ID, map[string]any{"name": "Later"})
	if err := s.MarkTimeRulesScanned(context.Background(), scans, began); err != nil {
		t.Fatal(err)
	}
	if mark := queryString(t, d.pool, `SELECT COALESCE(due_scanned_until::text,'none') FROM arrival_rules WHERE id=$1`, rule.ID); mark != "none" {
		t.Fatalf("a rule saved during the round was marked scanned until %s", mark)
	}
	d.round(t, time.Now())
	if mark := queryString(t, d.pool, `SELECT COALESCE(due_scanned_until::text,'none') FROM arrival_rules WHERE id=$1`, rule.ID); mark == "none" {
		t.Fatal("a complete round left no mark")
	}
	changeRule(t, d.api, d.admin, rule.ID, map[string]any{"enabled": false})
	if mark := queryString(t, d.pool, `SELECT COALESCE(due_scanned_until::text,'none') FROM arrival_rules WHERE id=$1`, rule.ID); mark != "none" {
		t.Fatalf("a saved rule kept its mark %s", mark)
	}
}

// The export carries a rule after a wait with its trigger, wait and when it began counting (without the
// waited condition), and each run with the wait it ran for.
func TestTheExportCarriesRulesAfterAWaitAndTheirWaits(t *testing.T) {
	d := newTimeRuleDesk(t, "Export Wait")
	rule := d.addTimeRule(t, map[string]any{"name": "Late", "wait": map[string]any{"state": "waiting_on_team", "hours": 2},
		"conditions": []map[string]any{{"field": "subject", "value": "order"}}, "actions": map[string]any{"priority": "high"}})
	opened := d.mail(t, "e-1", "Order")
	if ran := d.round(t, time.Now().Add(3*time.Hour)); ran != 1 {
		t.Fatalf("ran %d", ran)
	}
	response := request(t, d.api, http.MethodGet, "/api/v1/export", nil, d.admin, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("export = %d", response.Code)
	}
	entries := unzip(t, response.Body.Bytes())
	rules := ndjsonLines(t, entries["arrival-rules.ndjson"])
	if len(rules) != 1 || rules[0]["id"] != rule.ID || rules[0]["trigger"] != "time" || rules[0]["wait_state"] != "waiting_on_team" ||
		rules[0]["wait_hours"] != float64(2) || rules[0]["active_since"] == nil {
		t.Fatalf("arrival-rules.ndjson = %v", rules)
	}
	if conditions, _ := json.Marshal(rules[0]["conditions"]); string(conditions) != `[{"field":"subject","value":"order"}]` {
		t.Fatalf("exported conditions = %s", conditions)
	}
	runs := ndjsonLines(t, entries["conversation-rule-runs.ndjson"])
	if len(runs) != 1 || runs[0]["conversation_id"] != opened || runs[0]["wait_state"] != "waiting_on_team" || runs[0]["wait_hours"] != float64(2) ||
		runs[0]["wait_started_at"] == nil {
		t.Fatalf("conversation-rule-runs.ndjson = %v", runs)
	}
}

// What starts a wait: the conversation opening, a public message (the customer's or a reply) and a
// status change. A private note, a priority, a tag and an assignment do not.
func TestWhatStartsANewWait(t *testing.T) {
	d := newTimeRuleDesk(t, "Wait Start")
	tag := create(t, d.api, d.admin, "/api/v1/tags", map[string]any{"name": "vip"})
	opened := d.mail(t, "s-1", "Start")
	wait := func() string {
		return queryString(t, d.pool, `SELECT wait_started_at::text FROM conversations WHERE id=$1`, opened)
	}
	first := wait()
	if response := request(t, d.api, http.MethodPost, "/api/v1/conversations/"+opened+"/messages", map[string]any{"kind": "note", "body": "Checking."}, d.admin, nil); response.Code != http.StatusCreated {
		t.Fatalf("note = %d", response.Code)
	}
	d.patch(t, opened, map[string]any{"priority": "high", "assignee_id": agentID(t, d.api, d.admin), "tag_ids": []string{tag}})
	if got := wait(); got != first {
		t.Fatalf("a note, a priority, a tag or an assignment started a new wait: %s → %s", first, got)
	}
	reply(t, d.api, d.admin, opened, "On it.")
	second := wait()
	if second <= first {
		t.Fatalf("a reply started no new wait: %s → %s", first, second)
	}
	d.patch(t, opened, map[string]any{"status": "pending"})
	if third := wait(); third <= second {
		t.Fatalf("a status change started no new wait: %s → %s", second, third)
	}
}

// A conversation unassigned long after its wait began, when the rule has scanned for days, is due
// its hours after the unassignment: the rule's scan mark does not hide it.
func TestARuleAfterAWaitSeesAnUnassignmentPastItsScanMark(t *testing.T) {
	d := newTimeRuleDesk(t, "Late Unassign")
	ben := joinAsAgent(t, d.api, d.admin, "ben@late-unassign.example.com")
	rule := d.addTimeRule(t, map[string]any{"name": "Nobody → High", "wait": map[string]any{"state": "open_unassigned", "hours": 2}, "actions": map[string]any{"priority": "high"}})
	opened := d.mail(t, "l-1", "Hello")
	d.patch(t, opened, map[string]any{"assignee_id": agentID(t, d.api, ben)})
	// The rule was on for days, the wait began days ago, and the last round went through it all.
	d.backdate(t, opened, 72*time.Hour)
	if _, err := d.pool.Exec(context.Background(), `UPDATE arrival_rules SET active_since=now()-interval '5 days',
		due_scanned_until=now()-interval '1 minute' WHERE id=$1`, rule.ID); err != nil {
		t.Fatal(err)
	}
	d.patch(t, opened, map[string]any{"assignee_id": nil})
	if ran := d.round(t, time.Now().Add(time.Hour)); ran != 0 {
		t.Fatalf("ran %d before its hours after the unassignment", ran)
	}
	if ran := d.round(t, time.Now().Add(2*time.Hour+time.Minute)); ran != 1 {
		t.Fatalf("ran %d its hours after an unassignment past the scan mark", ran)
	}
}

// A body condition reads the conversation's first message from the customer that is still on its
// timeline: one sent back to the queue (detached) is not read.
func TestARuleAfterAWaitDoesNotReadADetachedMessage(t *testing.T) {
	d := newTimeRuleDesk(t, "Detached Body")
	d.addTimeRule(t, map[string]any{"name": "Refund", "wait": map[string]any{"state": "waiting_on_team", "hours": 1},
		"conditions": []map[string]any{{"field": "body", "value": "order"}}, "actions": map[string]any{"priority": "high"}})
	opened := d.mail(t, "d-1", "Hello")
	// The customer wrote again, then the first message went back to the queue: the second stays.
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at)
		SELECT workspace_id,id,'incoming','Any news?',now()+interval '1 second' FROM conversations WHERE id=$1`, opened); err != nil {
		t.Fatal(err)
	}
	if tag, err := d.pool.Exec(context.Background(), `UPDATE messages SET detached_at=now() WHERE conversation_id=$1 AND kind='incoming' AND body<>'Any news?'`, opened); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("detach = %v %v", tag, err)
	}
	if got := queryString(t, d.pool, `SELECT COALESCE(last_public_kind,'') FROM conversations WHERE id=$1`, opened); got != "incoming" {
		t.Fatalf("the conversation no longer waits on the team: %q", got)
	}
	// The same message on the timeline matches.
	kept := mailIn(t, d.api, d.secret, "d-2", []string{"From: Lee <lee@other-customer.example>", "Subject: Parcel"}, "Where is my order?")
	if kept == opened {
		t.Fatal("the second mail joined the first conversation")
	}
	if ran := d.round(t, time.Now().Add(2*time.Hour)); ran != 1 {
		t.Fatalf("ran %d; only the message still on the timeline should match", ran)
	}
	if got := d.read(t, kept); got.Priority != "high" {
		t.Fatalf("the conversation whose message is on its timeline = %q", got.Priority)
	}
}

// The timeline a conversation opened from a list loads carries the rules that ran on it, arrival and
// after a wait, in the one request; another workspace gets neither the timeline nor the runs.
func TestTheTimelineCarriesTheRulesThatRan(t *testing.T) {
	d := newTimeRuleDesk(t, "Timeline Rules")
	other := createSession(t, d.api, d.service, "Timeline Other", "admin@timeline-other.example.com")
	addRule(t, d.api, d.admin, map[string]any{"name": "Orders", "conditions": []map[string]any{{"field": "subject", "value": "order"}}, "actions": map[string]any{"priority": "low"}})
	d.addTimeRule(t, map[string]any{"name": "Late", "wait": map[string]any{"state": "waiting_on_team", "hours": 1}, "actions": map[string]any{"priority": "high"}})
	opened := d.mail(t, "t-1", "Order 7")
	quiet := mailIn(t, d.api, d.secret, "t-2", []string{"From: Lee <lee@other.example>", "Subject: Hi"}, "Hello")
	d.patch(t, quiet, map[string]any{"status": "resolved"})
	if ran := d.round(t, time.Now().Add(2*time.Hour)); ran != 1 {
		t.Fatalf("ran %d", ran)
	}
	path := "/api/v1/conversations/" + opened + "/messages"
	response := request(t, d.api, http.MethodGet, path, nil, d.admin, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("GET messages = %d", response.Code)
	}
	validateContractResponse(t, newRequest(t, http.MethodGet, path, nil, d.admin, nil), response)
	var timeline struct {
		Items        []map[string]any `json:"items"`
		ArrivalRules []timeRuleRun    `json:"arrival_rules"`
		TimeRules    []timeRuleRun    `json:"time_rules"`
	}
	decode(t, response, &timeline)
	if len(timeline.Items) == 0 || len(timeline.ArrivalRules) != 1 || timeline.ArrivalRules[0].Name != "Orders" ||
		len(timeline.TimeRules) != 1 || timeline.TimeRules[0].Name != "Late" {
		t.Fatalf("timeline rules = arrival %+v, time %+v", timeline.ArrivalRules, timeline.TimeRules)
	}
	// None ran: empty, not missing.
	quietPath := "/api/v1/conversations/" + quiet + "/messages"
	response = request(t, d.api, http.MethodGet, quietPath, nil, d.admin, nil)
	if body := response.Body.String(); !strings.Contains(body, `"arrival_rules":[]`) || !strings.Contains(body, `"time_rules":[]`) {
		t.Fatalf("a timeline no rule ran on = %s", body)
	}
	if response := request(t, d.api, http.MethodGet, path, nil, other, nil); response.Code != http.StatusNotFound {
		t.Fatalf("another workspace's GET messages = %d", response.Code)
	}
	// With idempotency_key, only the message a send stored: no rules.
	keyed := request(t, d.api, http.MethodGet, path+"?idempotency_key=none-sent", nil, d.admin, nil)
	if keyed.Code != http.StatusOK || strings.Contains(keyed.Body.String(), "_rules") {
		t.Fatalf("GET messages with idempotency_key = %d %s", keyed.Code, keyed.Body.String())
	}
}
