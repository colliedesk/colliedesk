package httpapi_test

import (
	"net/http"
	"testing"
)

// Rules run on every way a customer's message opens a conversation: mail held while the channel was
// off and opened later (its To and Cc read again from the stored original), a web form, and a problem
// report to the support desk.
func TestArrivalRulesRunOnHeldMailWebFormsAndProblemReports(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Path Desk", "admin@paths.example.com")
	secret := connectEmail(t, api, admin, "support@paths.example.com")
	addRule(t, api, admin, map[string]any{"name": "Sales copy", "conditions": []map[string]any{{"field": "to", "value": "sales@paths.example.com"}}, "actions": map[string]any{"priority": "high"}})
	addRule(t, api, admin, map[string]any{"name": "Form visitor", "conditions": []map[string]any{{"field": "from", "value": "visitor@example.com"}}, "actions": map[string]any{"priority": "urgent"}})

	items, _ := listChannels(t, api, admin)
	email := channelOf(t, items, "email")
	request(t, api, http.MethodPatch, "/api/v1/channels/"+email.ID, map[string]any{"enabled": false}, admin, nil)
	held := inboundOK(t, api, secret, mail([]string{"From: lee@customer.example", "To: support@paths.example.com", "Cc: sales@paths.example.com", "Subject: Quote",
		"Message-ID: <held@customer.example>"}, "Price?"))
	if held.Status != "held" {
		t.Fatalf("mail while off: %+v", held)
	}
	opened := request(t, api, http.MethodPost, "/api/v1/channels/"+email.ID+"/held/replay", map[string]any{}, admin, nil)
	var replay struct {
		Results []struct {
			ConversationID *string `json:"conversation_id"`
		} `json:"results"`
	}
	decode(t, opened, &replay)
	if len(replay.Results) != 1 || replay.Results[0].ConversationID == nil {
		t.Fatalf("replay = %d %s", opened.Code, opened.Body.String())
	}
	if got := readRuled(t, api, admin, *replay.Results[0].ConversationID); got.Priority != "high" || len(got.ArrivalRules) != 1 || got.ArrivalRules[0].Name != "Sales copy" {
		t.Fatalf("held mail opened = %+v", got)
	}

	form := addWebForm(t, api, admin, "Contact form", []string{})
	if response := postForm(api, "/api/v1/public/web-forms/"+form.ID, `{"email":"visitor@example.com","message":"Hi"}`, ""); response.Code != http.StatusAccepted {
		t.Fatalf("submit: %d", response.Code)
	}
	var page struct {
		Items []struct {
			ID      string `json:"id"`
			Channel string `json:"channel"`
		} `json:"items"`
	}
	decode(t, request(t, api, http.MethodGet, "/api/v1/conversations?page_size=100", nil, admin, nil), &page)
	found := false
	for _, item := range page.Items {
		if item.Channel == "web_form" {
			found = true
			if got := readRuled(t, api, admin, item.ID); got.Priority != "urgent" || len(got.ArrivalRules) != 1 {
				t.Fatalf("web form conversation = %+v", got)
			}
		}
	}
	if !found {
		t.Fatal("the web form opened no conversation")
	}
}

func TestArrivalRulesOfTheSupportDeskRunOnAProblemReport(t *testing.T) {
	f := newReportFixture(t, nil)
	addRule(t, f.api, f.support, map[string]any{"name": "Acme reports", "conditions": []map[string]any{{"field": "from_domain", "value": "acme.example.com"}},
		"actions": map[string]any{"priority": "urgent"}})
	// The customer's own workspace has a rule too; it never sees the report.
	addRule(t, f.api, f.customer, map[string]any{"name": "Acme's own", "conditions": []map[string]any{{"field": "subject", "value": "a"}}, "actions": map[string]any{"priority": "low"}})
	conversation, _, _ := f.reported(t, goodReport())
	if got := readRuled(t, f.api, f.support, conversation.ID); got.Priority != "urgent" || len(got.ArrivalRules) != 1 || got.ArrivalRules[0].Name != "Acme reports" {
		t.Fatalf("report conversation = %+v", got)
	}
}

// A help chat customer who gave an email is matched by From and From domain as the conversation opens,
// as mail is.
func TestArrivalRulesMatchTheEmailAHelpChatCustomerGave(t *testing.T) {
	d := newLiveDesk(t, "Rules Chat", nil)
	kbCall(t, d.api, http.MethodPut, "/api/v1/ai/slots/chat", map[string]any{"source": "server", "enabled": false}, d.admin, http.StatusOK, nil)
	addRule(t, d.api, d.admin, map[string]any{"name": "Chat visitor", "conditions": []map[string]any{{"field": "from_domain", "value": "chat.example"}},
		"actions": map[string]any{"priority": "high"}})
	addRule(t, d.api, d.admin, map[string]any{"name": "Chat body", "conditions": []map[string]any{{"field": "body", "value": "zebra order"}},
		"actions": map[string]any{"priority": "low"}})
	d.around(t)
	response := d.call(t, http.MethodPost, "/chat/handoff", map[string]any{"note": "My zebra order is late", "email": "bob@chat.example"})
	if response.Code != http.StatusCreated {
		t.Fatalf("hand-off = %d %s", response.Code, response.Body.String())
	}
	conversation := d.conversation(t)
	if got := queryString(t, d.pool, `SELECT c.priority||'/'||r.rule_name FROM conversations c JOIN conversation_rule_runs r ON r.conversation_id=c.id
		WHERE c.id=$1 AND r.outcome<>'failed'`, conversation); got != "high/Chat visitor" {
		t.Fatalf("the chat's rule = %q", got)
	}
}

// A live chat opens before the customer gives an email: the rules run then, on what the chat has, and
// an email given later runs none again, so nothing a person did since is undone.
func TestAnEmailGivenAfterALiveChatOpensRunsNoRuleAgain(t *testing.T) {
	d := newLiveDesk(t, "Rules Late Email", nil)
	kbCall(t, d.api, http.MethodPut, "/api/v1/ai/slots/chat", map[string]any{"source": "server", "enabled": false}, d.admin, http.StatusOK, nil)
	addRule(t, d.api, d.admin, map[string]any{"name": "Chat visitor", "conditions": []map[string]any{{"field": "from_domain", "value": "chat.example"}},
		"actions": map[string]any{"priority": "high"}})
	addRule(t, d.api, d.admin, map[string]any{"name": "Chat body", "conditions": []map[string]any{{"field": "body", "value": "zebra"}},
		"actions": map[string]any{"priority": "low"}})
	d.around(t)
	response := d.call(t, http.MethodPost, "/chat/handoff", map[string]any{"note": "Carol zebra question"})
	if response.Code != http.StatusCreated {
		t.Fatalf("hand-off = %d %s", response.Code, response.Body.String())
	}
	if response := d.call(t, http.MethodPost, "/chat/live/email", map[string]any{"email": "carol@chat.example"}, chatCookie(t, response)); response.Code != http.StatusOK {
		t.Fatalf("email = %d %s", response.Code, response.Body.String())
	}
	conversation := d.conversation(t)
	if got := queryString(t, d.pool, `SELECT c.priority||'/'||string_agg(r.rule_name, ',') FROM conversations c JOIN conversation_rule_runs r ON r.conversation_id=c.id
		WHERE c.id=$1 GROUP BY c.priority`, conversation); got != "low/Chat body" {
		t.Fatalf("the chat's rules = %q", got)
	}
}
