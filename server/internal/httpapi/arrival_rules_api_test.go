package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/store"
)

type arrivalRule struct {
	ID         string              `json:"id"`
	Name       string              `json:"name"`
	Enabled    bool                `json:"enabled"`
	Position   int                 `json:"position"`
	Match      string              `json:"match"`
	Conditions []map[string]string `json:"conditions"`
	Actions    struct {
		Assignee *struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			Active bool   `json:"active"`
		} `json:"assignee"`
		Tags     []struct{ ID, Name string } `json:"tags"`
		Priority *string                     `json:"priority"`
		Status   *string                     `json:"status"`
	} `json:"actions"`
	MatchedCount  int      `json:"matched_count"`
	LastMatchedAt *string  `json:"last_matched_at"`
	LastError     *string  `json:"last_error"`
	Warnings      []string `json:"warnings"`
	UpdatedAt     string   `json:"updated_at"`
	DeletedAt     *string  `json:"deleted_at"`
	DeletedBy     *struct {
		AgentID *string `json:"agent_id"`
		Name    string  `json:"name"`
	} `json:"deleted_by"`
	PurgesAt *string `json:"purges_at"`
}

type ruledConversation struct {
	Status     string  `json:"status"`
	Priority   string  `json:"priority"`
	AssigneeID *string `json:"assignee_id"`
	Tags       []struct {
		Name string `json:"name"`
	} `json:"tags"`
	LastStatusChange *struct {
		By   string  `json:"by"`
		Name *string `json:"name"`
	} `json:"last_status_change"`
	ArrivalRules []struct {
		RuleID  *string          `json:"rule_id"`
		Name    string           `json:"name"`
		Outcome string           `json:"outcome"`
		Applied []map[string]any `json:"applied"`
		Skipped []map[string]any `json:"skipped"`
	} `json:"arrival_rules"`
}

func addRule(t *testing.T, api http.Handler, token string, body map[string]any) arrivalRule {
	t.Helper()
	response := request(t, api, http.MethodPost, "/api/v1/rules", body, token, nil)
	if response.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/rules = %d %s", response.Code, response.Body.String())
	}
	var rule arrivalRule
	decode(t, response, &rule)
	return rule
}

func listRules(t *testing.T, api http.Handler, token, path string) []arrivalRule {
	t.Helper()
	response := request(t, api, http.MethodGet, path, nil, token, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("GET %s = %d %s", path, response.Code, response.Body.String())
	}
	var list struct {
		Items []arrivalRule `json:"items"`
	}
	decode(t, response, &list)
	return list.Items
}

func ruleByID(t *testing.T, api http.Handler, token, id string) arrivalRule {
	t.Helper()
	for _, rule := range append(listRules(t, api, token, "/api/v1/rules"), listRules(t, api, token, "/api/v1/rules/trash")...) {
		if rule.ID == id {
			return rule
		}
	}
	t.Fatalf("rule %s is not listed", id)
	return arrivalRule{}
}

func changeRule(t *testing.T, api http.Handler, token, id string, body map[string]any) arrivalRule {
	t.Helper()
	body["updated_at"] = ruleByID(t, api, token, id).UpdatedAt
	response := request(t, api, http.MethodPatch, "/api/v1/rules/"+id, body, token, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("PATCH rule = %d %s", response.Code, response.Body.String())
	}
	var rule arrivalRule
	decode(t, response, &rule)
	return rule
}

func ruleOrder(rules []arrivalRule) string {
	parts := make([]string, len(rules))
	for i, rule := range rules {
		parts[i] = fmt.Sprintf("%d:%s", rule.Position, rule.Name)
	}
	return strings.Join(parts, " ")
}

func readRuled(t *testing.T, api http.Handler, token, id string) ruledConversation {
	t.Helper()
	var conversation ruledConversation
	decode(t, request(t, api, http.MethodGet, "/api/v1/conversations/"+id, nil, token, nil), &conversation)
	return conversation
}

func tagNames(conversation ruledConversation) string {
	names := make([]string, len(conversation.Tags))
	for i, tag := range conversation.Tags {
		names[i] = tag.Name
	}
	return strings.Join(names, ",")
}

// mailIn delivers one customer mail and returns the conversation it opened or joined.
func mailIn(t *testing.T, api http.Handler, secret, id string, headers []string, body string) string {
	t.Helper()
	result := inboundOK(t, api, secret, mail(append(headers, "Message-ID: <"+id+"@customer.example>"), body))
	if result.ConversationID == nil {
		t.Fatalf("mail %s opened nothing: %+v", id, result)
	}
	return *result.ConversationID
}

// A rule routes a customer's mail as it opens a conversation: assigned (the assignee sees it under
// "assigned to you"), tagged and given a priority, with the rule named on it. Mail of another domain,
// a reply on the same conversation and mail after the rule is turned off are left as they are.
func TestAnArrivalRuleAssignsTagsAndPrioritizesMailAsItOpens(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Rule Desk", "admin@rules.example.com")
	ana := joinAsAgent(t, api, admin, "ana@rules.example.com")
	anaID := agentID(t, api, ana)
	billing := create(t, api, admin, "/api/v1/tags", map[string]any{"name": "billing"})
	secret := connectEmail(t, api, admin, "support@rules.example.com")
	before := request(t, api, http.MethodGet, "/api/v1/inbox/activity", nil, ana, nil)
	var cursor struct {
		Now string `json:"now"`
	}
	decode(t, before, &cursor)

	rule := addRule(t, api, admin, map[string]any{"name": "Billing → Ana", "conditions": []map[string]any{{"field": "from_domain", "value": "example.com"}},
		"actions": map[string]any{"assignee_id": anaID, "tag_ids": []string{billing}, "priority": "urgent"}})
	if rule.Position != 1 || !rule.Enabled || rule.Match != "all" || rule.Actions.Assignee == nil || rule.Actions.Assignee.ID != anaID || rule.Actions.Assignee.Name == "" ||
		len(rule.Actions.Tags) != 1 || rule.Actions.Tags[0].Name != "billing" || len(rule.Warnings) != 0 {
		t.Fatalf("created rule = %+v", rule)
	}

	opened := mailIn(t, api, secret, "r-1", []string{"From: Kim <kim@Eu.Example.COM>", "To: support@rules.example.com", "Subject: Invoice"}, "Please help.")
	got := readRuled(t, api, admin, opened)
	if got.AssigneeID == nil || *got.AssigneeID != anaID || got.Priority != "urgent" || tagNames(got) != "billing" || got.Status != "open" {
		t.Fatalf("ruled conversation = %+v", got)
	}
	if len(got.ArrivalRules) != 1 || got.ArrivalRules[0].Name != "Billing → Ana" || got.ArrivalRules[0].Outcome != "applied" || len(got.ArrivalRules[0].Applied) != 3 ||
		got.ArrivalRules[0].RuleID == nil || *got.ArrivalRules[0].RuleID != rule.ID {
		t.Fatalf("arrival_rules = %+v", got.ArrivalRules)
	}
	var activity struct {
		AssignedToMe []struct {
			ID string `json:"id"`
		} `json:"assigned_to_me"`
	}
	decode(t, request(t, api, http.MethodGet, "/api/v1/inbox/activity?since="+cursor.Now, nil, ana, nil), &activity)
	if len(activity.AssignedToMe) != 1 || activity.AssignedToMe[0].ID != opened {
		t.Fatalf("assigned to Ana = %+v", activity.AssignedToMe)
	}

	// Another domain, even one ending the same, is not the rule's.
	other := mailIn(t, api, secret, "r-2", []string{"From: lee@badexample.com", "Subject: Invoice"}, "Hi.")
	if got := readRuled(t, api, admin, other); got.AssigneeID != nil || got.Priority != "normal" || len(got.ArrivalRules) != 0 {
		t.Fatalf("badexample.com was routed: %+v", got)
	}
	// A reply joins the conversation: no rule runs again.
	request(t, api, http.MethodPatch, "/api/v1/conversations/"+opened, map[string]any{"priority": "low"}, admin, nil)
	if joined := mailIn(t, api, secret, "r-3", []string{"From: kim@eu.example.com", "Subject: Re: Invoice", "In-Reply-To: <r-1@customer.example>"}, "More."); joined != opened {
		t.Fatalf("the reply opened %s", joined)
	}
	if got := readRuled(t, api, admin, opened); got.Priority != "low" || len(got.ArrivalRules) != 1 {
		t.Fatalf("a reply ran the rule again: %+v", got)
	}
	if listed := ruleByID(t, api, admin, rule.ID); listed.MatchedCount != 1 || listed.LastMatchedAt == nil || listed.LastError != nil {
		t.Fatalf("listed rule = %+v", listed)
	}

	// Off: the next mail arrives untouched.
	changeRule(t, api, admin, rule.ID, map[string]any{"enabled": false})
	untouched := mailIn(t, api, secret, "r-4", []string{"From: max@example.com", "Subject: Invoice"}, "Hi.")
	if got := readRuled(t, api, admin, untouched); got.AssigneeID != nil || got.Priority != "normal" || len(got.ArrivalRules) != 0 {
		t.Fatalf("a rule turned off ran: %+v", got)
	}
}

// Every condition, all against any: from is the whole address, to any address it went to (the
// support address included), subject and body contain their value ignoring case.
func TestArrivalRuleConditionsMatchAsWritten(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Condition Desk", "admin@conditions.example.com")
	secret := connectEmail(t, api, admin, "support@conditions.example.com")
	cases := []struct {
		name       string
		match      string
		conditions []map[string]any
		headers    []string
		body       string
		want       bool
	}{
		{"from equal", "all", []map[string]any{{"field": "from", "value": "Kim@Customer.example"}}, []string{"From: kim@customer.example", "Subject: x"}, "x", true},
		{"from other", "all", []map[string]any{{"field": "from", "value": "kim@customer.example"}}, []string{"From: kimberly@customer.example", "Subject: x"}, "x", false},
		{"to support address", "all", []map[string]any{{"field": "to", "value": "SUPPORT@conditions.example.com"}}, []string{"From: a@customer.example", "To: other@alias.example", "Subject: x"}, "x", true},
		{"to cc", "all", []map[string]any{{"field": "to", "value": "sales@conditions.example.com"}}, []string{"From: a@customer.example", "To: support@conditions.example.com", "Cc: Sales <sales@conditions.example.com>", "Subject: x"}, "x", true},
		{"to none", "all", []map[string]any{{"field": "to", "value": "sales@conditions.example.com"}}, []string{"From: a@customer.example", "Subject: x"}, "x", false},
		{"subject", "all", []map[string]any{{"field": "subject", "value": "refund"}}, []string{"From: a@customer.example", "Subject: My REFUND please"}, "x", true},
		{"body", "all", []map[string]any{{"field": "body", "value": "order #42"}}, []string{"From: a@customer.example", "Subject: x"}, "Hello\nabout ORDER #42 and %_\\", true},
		{"all needs every one", "all", []map[string]any{{"field": "subject", "value": "refund"}, {"field": "body", "value": "nope"}}, []string{"From: a@customer.example", "Subject: refund"}, "x", false},
		{"any needs one", "any", []map[string]any{{"field": "subject", "value": "nope"}, {"field": "body", "value": "kettle"}}, []string{"From: a@customer.example", "Subject: refund"}, "the kettle", true},
	}
	for i, c := range cases {
		rule := addRule(t, api, admin, map[string]any{"name": c.name, "match": c.match, "conditions": c.conditions, "actions": map[string]any{"priority": "high"}})
		opened := mailIn(t, api, secret, fmt.Sprintf("c-%d", i), c.headers, c.body)
		got := readRuled(t, api, admin, opened)
		if matched := got.Priority == "high" && len(got.ArrivalRules) == 1 && got.ArrivalRules[0].Name == c.name; matched != c.want {
			t.Errorf("%s: matched=%v, want %v (%+v)", c.name, matched, c.want, got)
		}
		request(t, api, http.MethodDelete, "/api/v1/rules/"+rule.ID, nil, admin, nil)
	}
}

// The first rule that matches wins; moving another above it lets that one win. A status a rule sets
// is quiet and named after it; a deactivated assignee is skipped while the rest still applies.
func TestTheFirstMatchingArrivalRuleWinsAndSaysWhatItSkipped(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Order Desk", "admin@order.example.com")
	ben := joinAsAgent(t, api, admin, "ben@order.example.com")
	benID := agentID(t, api, ben)
	secret := connectEmail(t, api, admin, "support@order.example.com")
	items, _ := listChannels(t, api, admin)
	email := channelOf(t, items, "email")
	if response := request(t, api, http.MethodPatch, "/api/v1/channels/"+email.ID, map[string]any{"settings": map[string]any{"notices": map[string]any{"received": "We got it: {ref}."}}}, admin, nil); response.Code != http.StatusOK {
		t.Fatalf("set received notice = %d %s", response.Code, response.Body.String())
	}
	first := addRule(t, api, admin, map[string]any{"name": "Pending", "conditions": []map[string]any{{"field": "subject", "value": "order"}}, "actions": map[string]any{"status": "pending"}})
	second := addRule(t, api, admin, map[string]any{"name": "Resolve to Ben", "conditions": []map[string]any{{"field": "subject", "value": "order"}},
		"actions": map[string]any{"status": "resolved", "assignee_id": benID}})

	opened := mailIn(t, api, secret, "o-1", []string{"From: a@customer.example", "Subject: My order"}, "x")
	if got := readRuled(t, api, admin, opened); got.Status != "pending" || len(got.ArrivalRules) != 1 || got.ArrivalRules[0].Name != "Pending" ||
		got.LastStatusChange == nil || got.LastStatusChange.By != "rule" || got.LastStatusChange.Name == nil || *got.LastStatusChange.Name != "Pending" {
		t.Fatalf("first rule = %+v", got)
	}
	moved := changeRule(t, api, admin, second.ID, map[string]any{"position": 1})
	if moved.Position != 1 || ruleOrder(listRules(t, api, admin, "/api/v1/rules")) != "1:Resolve to Ben 2:Pending" {
		t.Fatalf("order = %s", ruleOrder(listRules(t, api, admin, "/api/v1/rules")))
	}
	// Ben leaves: the rule still resolves, and says it could not assign him.
	if response := request(t, api, http.MethodPatch, "/api/v1/agents/"+benID, map[string]any{"active": false}, admin, nil); response.Code != http.StatusOK {
		t.Fatalf("deactivate = %d %s", response.Code, response.Body.String())
	}
	if listed := ruleByID(t, api, admin, second.ID); fmt.Sprint(listed.Warnings) != "[agent_inactive]" || listed.Actions.Assignee == nil || listed.Actions.Assignee.Active {
		t.Fatalf("rule with a deactivated assignee = %+v", listed)
	}
	resolved := mailIn(t, api, secret, "o-2", []string{"From: b@customer.example", "Subject: Order lost"}, "x")
	got := readRuled(t, api, admin, resolved)
	if got.Status != "resolved" || got.AssigneeID != nil || len(got.ArrivalRules) != 1 || len(got.ArrivalRules[0].Skipped) != 1 ||
		got.ArrivalRules[0].Skipped[0]["reason"] != "agent_inactive" || got.ArrivalRules[0].Skipped[0]["action"] != "assign" {
		t.Fatalf("second rule = %+v", got)
	}
	// The status a rule set is quiet, so closing it later tells the customer nothing either.
	var quiet bool
	if err := pool.QueryRow(context.Background(), `SELECT quiet FROM conversation_status_changes WHERE conversation_id=$1 AND to_status='resolved' AND cause='rule'`,
		resolved).Scan(&quiet); err != nil || !quiet {
		t.Fatalf("the rule's status change: quiet=%v %v", quiet, err)
	}
	// Resolved by a rule tells the customer nothing; the pending one got the channel's notice.
	var thread struct {
		Items []struct {
			NoticeKind *string `json:"notice_kind"`
		} `json:"items"`
	}
	decode(t, request(t, api, http.MethodGet, "/api/v1/conversations/"+resolved+"/messages", nil, admin, nil), &thread)
	for _, item := range thread.Items {
		if item.NoticeKind != nil {
			t.Fatalf("a conversation a rule resolved sent a %s notice", *item.NoticeKind)
		}
	}
	decode(t, request(t, api, http.MethodGet, "/api/v1/conversations/"+opened+"/messages", nil, admin, nil), &thread)
	notices := 0
	for _, item := range thread.Items {
		if item.NoticeKind != nil && *item.NoticeKind == "received" {
			notices++
		}
	}
	if len(thread.Items) != 2 || notices != 1 {
		t.Fatalf("the pending conversation's thread = %d items, %d received notices", len(thread.Items), notices)
	}
	_ = first
}

// A rule that fails is skipped and recorded: the message is kept, the next matching rule applies, and
// the rule list shows the failure. A sender in Spam runs no rule at all.
func TestAFailingArrivalRuleNeverStopsTheMessage(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Fault Desk", "admin@fault.example.com")
	secret := connectEmail(t, api, admin, "support@fault.example.com")
	broken := addRule(t, api, admin, map[string]any{"name": "Broken", "conditions": []map[string]any{{"field": "subject", "value": "help"}}, "actions": map[string]any{"priority": "urgent"}})
	working := addRule(t, api, admin, map[string]any{"name": "Working", "conditions": []map[string]any{{"field": "subject", "value": "help"}}, "actions": map[string]any{"priority": "high"}})
	store.FailArrivalRuleForTest(broken.ID)

	opened := mailIn(t, api, secret, "f-1", []string{"From: a@customer.example", "Subject: help me"}, "x")
	got := readRuled(t, api, admin, opened)
	if got.Priority != "high" || len(got.ArrivalRules) != 2 || got.ArrivalRules[0].Name != "Broken" || got.ArrivalRules[0].Outcome != "failed" ||
		got.ArrivalRules[1].Name != "Working" || got.ArrivalRules[1].Outcome != "applied" {
		t.Fatalf("after a failing rule = %+v", got)
	}
	var thread struct {
		Items []any `json:"items"`
	}
	decode(t, request(t, api, http.MethodGet, "/api/v1/conversations/"+opened+"/messages", nil, admin, nil), &thread)
	if len(thread.Items) != 1 {
		t.Fatalf("the message was not kept: %d items", len(thread.Items))
	}
	if listed := ruleByID(t, api, admin, broken.ID); listed.LastError == nil || listed.MatchedCount != 0 {
		t.Fatalf("broken rule listed = %+v", listed)
	}
	if listed := ruleByID(t, api, admin, working.ID); listed.MatchedCount != 1 {
		t.Fatalf("working rule listed = %+v", listed)
	}

	// The sender is marked as spam: their next conversation opens in Spam without a rule.
	if response := request(t, api, http.MethodPut, "/api/v1/conversations/spam", map[string]any{"ids": []string{opened}, "spam": true}, admin, nil); response.Code != http.StatusOK {
		t.Fatalf("mark spam = %d %s", response.Code, response.Body.String())
	}
	again := mailIn(t, api, secret, "f-2", []string{"From: a@customer.example", "Subject: help again"}, "x")
	if got := readRuled(t, api, admin, again); got.Status != "spam" || len(got.ArrivalRules) != 0 {
		t.Fatalf("a spam sender's conversation = %+v", got)
	}
}

// Writing rules: what is wrong is named field by field, names are unique ignoring case, a stale write
// changes nothing, a deleted rule waits in the trash and comes back to its place, and the order stays
// 1..n under writes at once.
func TestArrivalRulesAreCheckedOrderedAndComeBackFromTheTrash(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Write Desk", "admin@write.example.com")
	agent := joinAsAgent(t, api, admin, "agent@write.example.com")

	bad := request(t, api, http.MethodPost, "/api/v1/rules", map[string]any{"name": " ", "match": "most",
		"conditions": []map[string]any{{"field": "sender", "value": "x"}, {"field": "from", "value": "not-an-address"}},
		"actions":    map[string]any{"priority": "huge", "assignee_id": "00000000-0000-0000-0000-000000000001"}}, admin, nil)
	body := bad.Body.String()
	for _, field := range []string{`"name"`, `"match"`, `"conditions.0.field"`, `"conditions.1.value"`, `"actions.priority"`} {
		if bad.Code != http.StatusUnprocessableEntity || !strings.Contains(body, field) || !strings.Contains(body, "validation_failed") {
			t.Fatalf("bad rule = %d %s, want 422 naming %s", bad.Code, body, field)
		}
	}
	if none := request(t, api, http.MethodPost, "/api/v1/rules", map[string]any{"name": "Nothing", "conditions": []map[string]any{{"field": "subject", "value": "x"}},
		"actions": map[string]any{}}, admin, nil); none.Code != http.StatusUnprocessableEntity || !strings.Contains(none.Body.String(), `"actions"`) {
		t.Fatalf("a rule without actions = %d %s", none.Code, none.Body.String())
	}
	if stranger := request(t, api, http.MethodPost, "/api/v1/rules", map[string]any{"name": "Stranger", "conditions": []map[string]any{{"field": "subject", "value": "x"}},
		"actions": map[string]any{"assignee_id": "00000000-0000-0000-0000-000000000001"}}, admin, nil); stranger.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(stranger.Body.String(), "actions.assignee_id") {
		t.Fatalf("an unknown assignee = %d %s", stranger.Code, stranger.Body.String())
	}

	names := []string{"A", "B", "C", "D"}
	ids := map[string]string{}
	for _, name := range names {
		ids[name] = addRule(t, api, admin, map[string]any{"name": name, "conditions": []map[string]any{{"field": "subject", "value": name}}, "actions": map[string]any{"priority": "low"}}).ID
	}
	if taken := request(t, api, http.MethodPost, "/api/v1/rules", map[string]any{"name": "a", "conditions": []map[string]any{{"field": "subject", "value": "x"}},
		"actions": map[string]any{"priority": "low"}}, admin, nil); taken.Code != http.StatusConflict || !strings.Contains(taken.Body.String(), "rule_name_taken") {
		t.Fatalf("a name taken = %d %s", taken.Code, taken.Body.String())
	}
	placed := addRule(t, api, admin, map[string]any{"name": "Top", "position": 1, "conditions": []map[string]any{{"field": "subject", "value": "x"}}, "actions": map[string]any{"priority": "low"}})
	if got := ruleOrder(listRules(t, api, admin, "/api/v1/rules")); got != "1:Top 2:A 3:B 4:C 5:D" {
		t.Fatalf("order after adding at 1 = %s", got)
	}
	if stale := request(t, api, http.MethodPatch, "/api/v1/rules/"+placed.ID, map[string]any{"updated_at": "2026-01-01T00:00:00Z", "name": "Late"}, admin, nil); stale.Code != http.StatusConflict ||
		!strings.Contains(stale.Body.String(), "changed_elsewhere") {
		t.Fatalf("a stale change = %d %s", stale.Code, stale.Body.String())
	}
	// An agent reads rules but does not change them.
	if len(listRules(t, api, agent, "/api/v1/rules")) != 5 {
		t.Fatal("an agent cannot read the rules")
	}
	if refused := request(t, api, http.MethodDelete, "/api/v1/rules/"+placed.ID, nil, agent, nil); refused.Code != http.StatusForbidden {
		t.Fatalf("an agent deleted a rule: %d", refused.Code)
	}

	// Deleted: out of the order, in the trash with its place, and back there on restore.
	deleted := request(t, api, http.MethodDelete, "/api/v1/rules/"+ids["B"], nil, admin, nil)
	var gone arrivalRule
	decode(t, deleted, &gone)
	if deleted.Code != http.StatusOK || gone.DeletedAt == nil || gone.PurgesAt == nil || gone.Position != 3 || gone.DeletedBy == nil ||
		gone.DeletedBy.AgentID == nil || *gone.DeletedBy.AgentID != agentID(t, api, admin) || gone.DeletedBy.Name == "" {
		t.Fatalf("delete = %d %+v", deleted.Code, gone)
	}
	if again := request(t, api, http.MethodDelete, "/api/v1/rules/"+ids["B"], nil, admin, nil); again.Code != http.StatusOK {
		t.Fatalf("a repeated delete = %d", again.Code)
	}
	if got := ruleOrder(listRules(t, api, admin, "/api/v1/rules")); got != "1:Top 2:A 3:C 4:D" {
		t.Fatalf("order after delete = %s", got)
	}
	if trash := listRules(t, api, admin, "/api/v1/rules/trash"); len(trash) != 1 || trash[0].ID != ids["B"] {
		t.Fatalf("trash = %+v", trash)
	}
	restored := request(t, api, http.MethodPost, "/api/v1/rules/"+ids["B"]+"/restore", nil, admin, nil)
	if restored.Code != http.StatusOK {
		t.Fatalf("restore = %d %s", restored.Code, restored.Body.String())
	}
	if got := ruleOrder(listRules(t, api, admin, "/api/v1/rules")); got != "1:Top 2:A 3:B 4:C 5:D" {
		t.Fatalf("order after restore = %s", got)
	}
	if back := ruleByID(t, api, admin, ids["B"]); back.DeletedAt != nil || back.DeletedBy != nil {
		t.Fatalf("restored rule = %+v", back)
	}
	// A rule restored past the end goes last; one whose name was taken meanwhile stays in the trash.
	request(t, api, http.MethodDelete, "/api/v1/rules/"+ids["D"], nil, admin, nil)
	addRule(t, api, admin, map[string]any{"name": "d", "conditions": []map[string]any{{"field": "subject", "value": "x"}}, "actions": map[string]any{"priority": "low"}})
	if clash := request(t, api, http.MethodPost, "/api/v1/rules/"+ids["D"]+"/restore", nil, admin, nil); clash.Code != http.StatusConflict || !strings.Contains(clash.Body.String(), "rule_name_taken") {
		t.Fatalf("restore over a taken name = %d %s", clash.Code, clash.Body.String())
	}

	// Moves at once keep the order 1..n without a gap or a place twice.
	live := listRules(t, api, admin, "/api/v1/rules")
	var wait sync.WaitGroup
	for i, rule := range live {
		wait.Add(1)
		go func(id, seen string, to int) {
			defer wait.Done()
			serve(api, newRequest(t, http.MethodPatch, "/api/v1/rules/"+id, map[string]any{"updated_at": seen, "position": to}, admin, nil))
		}(rule.ID, rule.UpdatedAt, len(live)-i)
	}
	wait.Wait()
	after := listRules(t, api, admin, "/api/v1/rules")
	for i, rule := range after {
		if rule.Position != i+1 {
			t.Fatalf("order after moves at once = %s", ruleOrder(after))
		}
	}
}

// A workspace keeps at most 100 rules.
func TestAWorkspaceKeepsAtMostAHundredArrivalRules(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Full Desk", "admin@full.example.com")
	workspace := workspaceID(t, api, admin)
	if _, err := pool.Exec(context.Background(), `INSERT INTO arrival_rules(workspace_id,name,position,conditions,priority)
		SELECT $1,'Rule '||n,n,'[{"field":"subject","value":"x"}]','low' FROM generate_series(1,99) n`, workspace); err != nil {
		t.Fatal(err)
	}
	last := addRule(t, api, admin, map[string]any{"name": "Hundredth", "conditions": []map[string]any{{"field": "subject", "value": "x"}}, "actions": map[string]any{"priority": "low"}})
	if last.Position != 100 {
		t.Fatalf("100th rule at %d", last.Position)
	}
	if full := request(t, api, http.MethodPost, "/api/v1/rules", map[string]any{"name": "One more", "conditions": []map[string]any{{"field": "subject", "value": "x"}},
		"actions": map[string]any{"priority": "low"}}, admin, nil); full.Code != http.StatusConflict || !strings.Contains(full.Body.String(), "rule_limit") {
		t.Fatalf("101st rule = %d %s", full.Code, full.Body.String())
	}
}

// One workspace's rules never cross into another: not listed, not changed, not run on its mail, and a
// rule cannot name another workspace's team member or tag.
func TestArrivalRulesStayInTheirWorkspace(t *testing.T) {
	api, service := testAPI(t)
	adminA := createSession(t, api, service, "Desk A", "admin@a-rules.example.com")
	adminB := createSession(t, api, service, "Desk B", "admin@b-rules.example.com")
	tagB := create(t, api, adminB, "/api/v1/tags", map[string]any{"name": "b-only"})
	agentB := agentID(t, api, adminB)
	secretB := connectEmail(t, api, adminB, "support@b-rules.example.com")
	rule := addRule(t, api, adminA, map[string]any{"name": "A rule", "conditions": []map[string]any{{"field": "subject", "value": "x"}}, "actions": map[string]any{"priority": "urgent"}})

	if len(listRules(t, api, adminB, "/api/v1/rules")) != 0 {
		t.Fatal("B lists A's rule")
	}
	for _, call := range []struct{ method, path string }{
		{http.MethodPatch, "/api/v1/rules/" + rule.ID}, {http.MethodDelete, "/api/v1/rules/" + rule.ID}, {http.MethodPost, "/api/v1/rules/" + rule.ID + "/restore"},
	} {
		if response := request(t, api, call.method, call.path, map[string]any{"updated_at": rule.UpdatedAt, "name": "Taken"}, adminB, nil); response.Code != http.StatusNotFound {
			t.Fatalf("%s %s from B = %d", call.method, call.path, response.Code)
		}
	}
	if ruleByID(t, api, adminA, rule.ID).Name != "A rule" {
		t.Fatal("B changed A's rule")
	}
	opened := mailIn(t, api, secretB, "x-1", []string{"From: a@customer.example", "Subject: x"}, "x")
	if got := readRuled(t, api, adminB, opened); got.Priority != "normal" || len(got.ArrivalRules) != 0 {
		t.Fatalf("A's rule ran on B's mail: %+v", got)
	}
	foreign := request(t, api, http.MethodPost, "/api/v1/rules", map[string]any{"name": "Foreign", "conditions": []map[string]any{{"field": "subject", "value": "x"}},
		"actions": map[string]any{"assignee_id": agentB, "tag_ids": []string{tagB}}}, adminA, nil)
	if foreign.Code != http.StatusUnprocessableEntity || !strings.Contains(foreign.Body.String(), "actions.assignee_id") || !strings.Contains(foreign.Body.String(), "actions.tag_ids") {
		t.Fatalf("a rule naming B's member and tag = %d %s", foreign.Code, foreign.Body.String())
	}
}

// A tag deleted from the workspace leaves the rules that added it; one with nothing left says so.
func TestARuleWhoseTagsAreDeletedSaysItDoesNothing(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Tag Desk", "admin@tag-rules.example.com")
	tag := create(t, api, admin, "/api/v1/tags", map[string]any{"name": "temporary"})
	rule := addRule(t, api, admin, map[string]any{"name": "Tag only", "conditions": []map[string]any{{"field": "subject", "value": "x"}}, "actions": map[string]any{"tag_ids": []string{tag}}})
	if response := request(t, api, http.MethodDelete, "/api/v1/tags/"+tag, nil, admin, nil); response.Code != http.StatusNoContent {
		t.Fatalf("delete tag = %d", response.Code)
	}
	if listed := ruleByID(t, api, admin, rule.ID); fmt.Sprint(listed.Warnings) != "[no_actions]" || len(listed.Actions.Tags) != 0 {
		t.Fatalf("rule after its tag went = %+v", listed)
	}
}

// The export carries every rule, the trash included, with its tags, and every run of a rule on a
// conversation; another workspace's rules stay out.
func TestTheExportCarriesArrivalRulesAndTheirRuns(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Export Rules", "admin@export-rules.example.com")
	other := createSession(t, api, service, "Other Rules", "admin@other-export-rules.example.com")
	addRule(t, api, other, map[string]any{"name": "Not exported", "conditions": []map[string]any{{"field": "subject", "value": "x"}}, "actions": map[string]any{"priority": "low"}})
	tag := create(t, api, admin, "/api/v1/tags", map[string]any{"name": "billing"})
	secret := connectEmail(t, api, admin, "support@export-rules.example.com")
	live := addRule(t, api, admin, map[string]any{"name": "Live", "conditions": []map[string]any{{"field": "subject", "value": "invoice"}},
		"actions": map[string]any{"tag_ids": []string{tag}, "status": "pending"}})
	gone := addRule(t, api, admin, map[string]any{"name": "Gone", "conditions": []map[string]any{{"field": "subject", "value": "x"}}, "actions": map[string]any{"priority": "low"}})
	request(t, api, http.MethodDelete, "/api/v1/rules/"+gone.ID, nil, admin, nil)
	opened := mailIn(t, api, secret, "e-1", []string{"From: a@customer.example", "Subject: invoice"}, "x")

	response := request(t, api, http.MethodGet, "/api/v1/export", nil, admin, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("export = %d", response.Code)
	}
	entries := unzip(t, response.Body.Bytes())
	rules := ndjsonLines(t, entries["arrival-rules.ndjson"])
	if len(rules) != 2 {
		t.Fatalf("arrival-rules.ndjson = %v", rules)
	}
	for _, rule := range rules {
		switch rule["id"] {
		case live.ID:
			if fmt.Sprint(rule["tag_ids"]) != "["+tag+"]" || rule["status"] != "pending" || rule["deleted_at"] != nil || rule["position"] != float64(1) {
				t.Errorf("live rule = %v", rule)
			}
		case gone.ID:
			if rule["deleted_at"] == nil || rule["deleted_by_agent_id"] == nil || rule["position"] != float64(2) {
				t.Errorf("trashed rule = %v", rule)
			}
		default:
			t.Errorf("another rule exported: %v", rule)
		}
	}
	runs := ndjsonLines(t, entries["conversation-rule-runs.ndjson"])
	if len(runs) != 1 || runs[0]["conversation_id"] != opened || runs[0]["rule_id"] != live.ID || runs[0]["rule_name"] != "Live" || runs[0]["outcome"] != "applied" {
		t.Fatalf("conversation-rule-runs.ndjson = %v", runs)
	}
	var manifest struct {
		Counts map[string]int `json:"counts"`
	}
	if err := json.Unmarshal(entries["manifest.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Counts["arrival_rules"] != 2 || manifest.Counts["conversation_rule_runs"] != 1 {
		t.Fatalf("counts = %v", manifest.Counts)
	}
}

// A press repeated with the same Idempotency-Key adds one rule and restores once, answering what the
// first did; the same key with another rule is refused.
func TestARepeatedKeyAddsOneArrivalRuleAndRestoresItOnce(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Key Rules", "admin@key-rules.example.com")
	body := map[string]any{"name": "Keyed", "conditions": []map[string]any{{"field": "subject", "value": "x"}}, "actions": map[string]any{"priority": "low"}}
	keyed := func(method, path, key string, body any) (int, arrivalRule) {
		req := newRequest(t, method, path, body, admin, nil)
		req.Header.Set("Idempotency-Key", key)
		response := serve(api, req)
		var rule arrivalRule
		if response.Code < 300 {
			decode(t, response, &rule)
		}
		return response.Code, rule
	}
	first, made := keyed(http.MethodPost, "/api/v1/rules", "add-1", body)
	again, repeat := keyed(http.MethodPost, "/api/v1/rules", "add-1", body)
	if first != http.StatusCreated || again != http.StatusOK || repeat.ID != made.ID || len(listRules(t, api, admin, "/api/v1/rules")) != 1 {
		t.Fatalf("add twice = %d %d %s %s", first, again, made.ID, repeat.ID)
	}
	body["name"] = "Other"
	if code, _ := keyed(http.MethodPost, "/api/v1/rules", "add-1", body); code != http.StatusUnprocessableEntity {
		t.Fatalf("the same key with another rule = %d", code)
	}
	request(t, api, http.MethodDelete, "/api/v1/rules/"+made.ID, nil, admin, nil)
	first, restored := keyed(http.MethodPost, "/api/v1/rules/"+made.ID+"/restore", "restore-1", nil)
	again, repeat = keyed(http.MethodPost, "/api/v1/rules/"+made.ID+"/restore", "restore-1", nil)
	if first != http.StatusOK || again != http.StatusOK || restored.DeletedAt != nil || repeat.ID != made.ID || len(listRules(t, api, admin, "/api/v1/rules")) != 1 {
		t.Fatalf("restore twice = %d %d %+v", first, again, repeat)
	}
}

// A change of a rule's actions changes only the actions it names: a new priority keeps the assignee and
// the tags, null or an empty list clears one, and a rule left with none is refused. A deactivated
// assignee the change does not name does not block it.
func TestChangingOneArrivalRuleActionKeepsTheOthers(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Merge Rules", "admin@merge-rules.example.com")
	ben := joinAsAgent(t, api, admin, "ben@merge-rules.example.com")
	benID := agentID(t, api, ben)
	tag := create(t, api, admin, "/api/v1/tags", map[string]any{"name": "billing"})
	rule := addRule(t, api, admin, map[string]any{"name": "All of them", "conditions": []map[string]any{{"field": "subject", "value": "x"}},
		"actions": map[string]any{"assignee_id": benID, "tag_ids": []string{tag}, "priority": "low", "status": "pending"}})

	changed := changeRule(t, api, admin, rule.ID, map[string]any{"actions": map[string]any{"priority": "high"}})
	if changed.Actions.Assignee == nil || changed.Actions.Assignee.ID != benID || len(changed.Actions.Tags) != 1 || *changed.Actions.Priority != "high" ||
		changed.Actions.Status == nil || *changed.Actions.Status != "pending" {
		t.Fatalf("after changing the priority = %+v", changed.Actions)
	}
	request(t, api, http.MethodPatch, "/api/v1/agents/"+benID, map[string]any{"active": false}, admin, nil)
	changed = changeRule(t, api, admin, rule.ID, map[string]any{"actions": map[string]any{"status": nil, "tag_ids": []string{}}})
	if changed.Actions.Assignee == nil || len(changed.Actions.Tags) != 0 || changed.Actions.Status != nil || *changed.Actions.Priority != "high" {
		t.Fatalf("after clearing status and tags = %+v", changed.Actions)
	}
	changed = changeRule(t, api, admin, rule.ID, map[string]any{"actions": map[string]any{"assignee_id": nil}})
	if changed.Actions.Assignee != nil || *changed.Actions.Priority != "high" {
		t.Fatalf("after clearing the assignee = %+v", changed.Actions)
	}
	empty := request(t, api, http.MethodPatch, "/api/v1/rules/"+rule.ID, map[string]any{"updated_at": changed.UpdatedAt, "actions": map[string]any{"priority": nil}}, admin, nil)
	if empty.Code != http.StatusUnprocessableEntity || !strings.Contains(empty.Body.String(), `"actions"`) {
		t.Fatalf("a rule left with no action = %d %s", empty.Code, empty.Body.String())
	}
}

// Moves at once, round after round to places that rotate, never leave two rules at one place or a gap:
// the workspace's rule writes take turns.
func TestArrivalRuleMovesAtOnceKeepTheOrderWhole(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Moves Rules", "admin@moves-rules.example.com")
	const n = 8
	for i := range n {
		addRule(t, api, admin, map[string]any{"name": fmt.Sprintf("r%d", i), "conditions": []map[string]any{{"field": "subject", "value": "x"}}, "actions": map[string]any{"priority": "low"}})
	}
	for round := range 30 {
		live := listRules(t, api, admin, "/api/v1/rules")
		var wait sync.WaitGroup
		for i, rule := range live {
			wait.Add(1)
			go func(id, seen string, to int) {
				defer wait.Done()
				serve(api, newRequest(t, http.MethodPatch, "/api/v1/rules/"+id, map[string]any{"updated_at": seen, "position": to}, admin, nil))
			}(rule.ID, rule.UpdatedAt, (i*3+round)%n+1)
		}
		wait.Wait()
		after := listRules(t, api, admin, "/api/v1/rules")
		for i, rule := range after {
			if rule.Position != i+1 {
				t.Fatalf("round %d: order = %s", round, ruleOrder(after))
			}
		}
	}
}
