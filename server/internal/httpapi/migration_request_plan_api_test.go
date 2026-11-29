package httpapi_test

import (
	"net/http"
	netmail "net/mail"
	"strings"
	"testing"
)

// Move my data for me from the setup plan (#242): any tool, the About your team answers in the mail, the
// request's status in the plan; Freshdesk keeps its address check; another workspace sees nothing.
func TestMigrationRequestFromPlanCarriesAnswers(t *testing.T) {
	f, mailer := newMigrationFixture(t)
	setAnswers(t, f.api, f.adminA, map[string]any{"agent_count": 6, "current_tool": "helpscout", "tickets_per_month": "100_500", "renewal_month": "2027-02", "pain": "slow_replies"})

	if view := readPlan(t, f.api, f.adminA); view.MigrationRequest != nil || view.step(t, "import").Status != "not_started" {
		t.Fatalf("before any request: %+v %+v", view.MigrationRequest, view.step(t, "import"))
	}
	body := map[string]any{"tool": "helpscout", "times": "Mornings UTC"}
	req := newRequest(t, http.MethodPost, migrationRequestPath, body, f.adminA, nil)
	response := serve(f.api, req)
	if response.Code != http.StatusOK {
		t.Fatalf("Help Scout request without an address: status=%d body=%s", response.Code, response.Body.String())
	}
	validateContractResponse(t, newRequest(t, http.MethodPost, migrationRequestPath, body, f.adminA, nil), response)
	if !strings.Contains(response.Body.String(), `"tool":"helpscout"`) || !strings.Contains(response.Body.String(), `"freshdesk_address":null`) {
		t.Fatalf("answer = %s", response.Body.String())
	}
	sent := mailer.all()
	if len(sent) != 1 {
		t.Fatalf("sent %d mails, want 1", len(sent))
	}
	message, err := netmail.ReadMessage(strings.NewReader(sent[0].Message))
	if err != nil {
		t.Fatal(err)
	}
	if got := message.Header.Get("Subject"); got != "Migration request (Help Scout): Billing Alpha" {
		t.Errorf("subject = %q", got)
	}
	for _, want := range []string{"Help desk: Help Scout", "- Agents: 6", "- Help desk now: Help Scout", "- Tickets a month: 100 to 500", "- Plan renews: February 2027", "- What hurts most: Slow replies", "Mornings UTC"} {
		if !strings.Contains(sent[0].Message, want) {
			t.Errorf("mail lacks %q:\n%s", want, sent[0].Message)
		}
	}
	if strings.Contains(sent[0].Message, "Freshdesk address") {
		t.Errorf("a Help Scout request names a Freshdesk address:\n%s", sent[0].Message)
	}
	view := readPlan(t, f.api, f.adminA)
	if view.MigrationRequest == nil || view.MigrationRequest.Tool != "helpscout" || view.step(t, "import").Status != "running" {
		t.Fatalf("plan after the request: %+v import=%+v", view.MigrationRequest, view.step(t, "import"))
	}
	if other := readPlan(t, f.api, f.adminB); other.MigrationRequest != nil {
		t.Fatalf("workspace B sees A's request: %+v", other.MigrationRequest)
	}

	// Two requests in the same second: the later one is the latest.
	// Another help desk needs its name; Freshdesk still needs its address, and is the default.
	askForMigration(t, f, f.adminA, map[string]any{"tool": "other"}, nil).fieldError(t, "tool_name")
	askForMigration(t, f, f.adminA, map[string]any{"tool": "other", "tool_name": strings.Repeat("k", 61)}, nil).fieldError(t, "tool_name")
	askForMigration(t, f, f.adminA, map[string]any{"times": "any"}, nil).fieldError(t, "freshdesk_address")
	askForMigration(t, f, f.adminA, map[string]any{"tool": "freshdesk", "freshdesk_address": "acme.zendesk.com"}, nil).fieldError(t, "freshdesk_address")
	if response := askForMigration(t, f, f.adminA, map[string]any{"tool": "kayako"}, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("unknown tool: status=%d", response.Code)
	}
	other := askForMigration(t, f, f.adminA, map[string]any{"tool": "other", "tool_name": "Kayako"}, nil)
	if other.Code != http.StatusOK || !strings.Contains(other.Body.String(), `"tool_name":"Kayako"`) {
		t.Fatalf("other: status=%d body=%s", other.Code, other.Body.String())
	}
	if view := readPlan(t, f.api, f.adminA); view.MigrationRequest == nil || view.MigrationRequest.ToolName == nil || *view.MigrationRequest.ToolName != "Kayako" {
		t.Fatalf("latest request in the plan = %+v", view.MigrationRequest)
	}
}

// The import step shows a requested move as running until an import finishes, then done.
func TestSetupImportStepShowsMigrationRequest(t *testing.T) {
	f, _ := newMigrationFixture(t)
	if response := askForMigration(t, f, f.adminA, map[string]any{"tool": "zendesk"}, nil); response.Code != http.StatusOK {
		t.Fatalf("request: %d %s", response.Code, response.Body.String())
	}
	if got := readPlan(t, f.api, f.adminA).step(t, "import"); got.Status != "running" || got.State != "none" || got.Name != "Move your Zendesk data" {
		t.Fatalf("import with a request = %+v, want running (state none), named after the requested help desk", got)
	}
	insertImport(t, f.pool, queryString(t, f.pool, `SELECT slug FROM workspaces WHERE id=$1`, f.workspaceA), "finished")
	if got := readPlan(t, f.api, f.adminA).step(t, "import"); got.Status != "done" {
		t.Fatalf("import finished = %+v, want done", got)
	}
}

// Two workspaces (CLAUDE.md rule 2, adr #242): A's dismissal, Move my data request and answers never show in
// B, B bringing a step back leaves A's dismissal, and B's mail carries B's answers only.
func TestSetupPlanDismissalAndMoveRequestStayInTheirWorkspace(t *testing.T) {
	f, mailer := newMigrationFixture(t)
	setAnswers(t, f.api, f.adminA, map[string]any{"agent_count": 7, "current_tool": "zendesk", "pain": "cost"})
	setAnswers(t, f.api, f.adminB, map[string]any{"agent_count": 2, "current_tool": "helpscout", "pain": "slow_replies"})
	if response := request(t, f.api, http.MethodPut, "/api/v1/workspace/setup/steps/tags/dismissal", nil, f.adminA, nil); response.Code != http.StatusOK {
		t.Fatalf("A dismisses tags: %d", response.Code)
	}
	if response := askForMigration(t, f, f.adminA, map[string]any{"tool": "zendesk"}, nil); response.Code != http.StatusOK {
		t.Fatalf("A asks: %d %s", response.Code, response.Body.String())
	}
	b := readPlan(t, f.api, f.adminB)
	if b.step(t, "tags").Status != "not_started" || b.MigrationRequest != nil || *b.Answers.AgentCount != 2 || b.step(t, "import").Status != "not_started" {
		t.Fatalf("B sees A's dismissal, request or answers: tags=%+v request=%+v answers=%+v", b.step(t, "tags"), b.MigrationRequest, b.Answers)
	}
	// B bringing tags back (it never dismissed them) leaves A's dismissal.
	if response := request(t, f.api, http.MethodDelete, "/api/v1/workspace/setup/steps/tags/dismissal", nil, f.adminB, nil); response.Code != http.StatusOK {
		t.Fatalf("B restores tags: %d", response.Code)
	}
	if got := readPlan(t, f.api, f.adminA).step(t, "tags").Status; got != "dismissed" {
		t.Fatalf("A's tags after B's restore = %s, want dismissed", got)
	}
	if response := askForMigration(t, f, f.adminB, map[string]any{"tool": "helpscout"}, nil); response.Code != http.StatusOK {
		t.Fatalf("B asks: %d %s", response.Code, response.Body.String())
	}
	sent := mailer.all()
	if len(sent) != 2 {
		t.Fatalf("mails = %d, want 2", len(sent))
	}
	forB := sent[1].Message
	for _, want := range []string{"- Agents: 2", "- Help desk now: Help Scout", "- What hurts most: Slow replies"} {
		if !strings.Contains(forB, want) {
			t.Errorf("B's mail lacks %q", want)
		}
	}
	for _, leak := range []string{"- Agents: 7", "Zendesk", "- What hurts most: Cost", f.workspaceA} {
		if strings.Contains(forB, leak) {
			t.Errorf("B's mail carries A's %q:\n%s", leak, forB)
		}
	}
	if a := readPlan(t, f.api, f.adminA); a.MigrationRequest == nil || a.MigrationRequest.Tool != "zendesk" {
		t.Fatalf("A's request after B's = %+v, want A's zendesk request", a.MigrationRequest)
	}
}
