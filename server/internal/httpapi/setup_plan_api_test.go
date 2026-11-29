package httpapi_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

type planStepView struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	State    string `json:"state"`
	Status   string `json:"status"`
	Progress *struct {
		Done  int `json:"done"`
		Total int `json:"total"`
	} `json:"progress"`
}

type planView struct {
	Steps            []planStepView `json:"steps"`
	Plan             []string       `json:"plan"`
	Summary          *string        `json:"summary"`
	Complete         bool           `json:"complete"`
	Answers          answersView    `json:"answers"`
	MigrationRequest *struct {
		Tool        string  `json:"tool"`
		ToolName    *string `json:"tool_name"`
		RequestedAt string  `json:"requested_at"`
	} `json:"migration_request"`
}

type answersView struct {
	AgentCount      *int    `json:"agent_count"`
	CurrentTool     *string `json:"current_tool"`
	TicketsPerMonth *string `json:"tickets_per_month"`
	RenewalMonth    *string `json:"renewal_month"`
	Pain            *string `json:"pain"`
	AnsweredAt      *string `json:"answered_at"`
}

func readPlan(t *testing.T, api http.Handler, token string) planView {
	t.Helper()
	req := newRequest(t, http.MethodGet, "/api/v1/workspace/setup", nil, token, nil)
	response := serve(api, req)
	if response.Code != http.StatusOK {
		t.Fatalf("GET setup status=%d body=%s", response.Code, response.Body.String())
	}
	validateContractResponse(t, req, response)
	var view planView
	decode(t, response, &view)
	return view
}

func (v planView) step(t *testing.T, key string) planStepView {
	t.Helper()
	for _, step := range v.Steps {
		if step.Key == key {
			return step
		}
	}
	t.Fatalf("no step %q in %+v", key, v.Steps)
	return planStepView{}
}

func setAnswers(t *testing.T, api http.Handler, token string, body map[string]any) answersView {
	t.Helper()
	req := newRequest(t, http.MethodPatch, "/api/v1/workspace/onboarding", body, token, nil)
	response := serve(api, req)
	if response.Code != http.StatusOK {
		t.Fatalf("PATCH onboarding %v: status=%d body=%s", body, response.Code, response.Body.String())
	}
	validateContractResponse(t, req, response)
	var view answersView
	decode(t, response, &view)
	return view
}

func TestOnboardingAnswersSetAndClear(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Answers Desk", "admin@answers.example.com")
	slug := workspaceSlug(t, api, admin)

	fresh := readPlan(t, api, admin)
	if fresh.Answers.AnsweredAt != nil || fresh.Summary != nil {
		t.Fatalf("a workspace that answered nothing: answers=%+v summary=%v", fresh.Answers, fresh.Summary)
	}
	// Skip all records that the team saw the questions; a self-hosted workspace gets a row that is no cloud sign-up.
	skipped := setAnswers(t, api, admin, map[string]any{})
	if skipped.AnsweredAt == nil || skipped.AgentCount != nil {
		t.Fatalf("skip all = %+v, want answered_at and no answer", skipped)
	}
	if got := queryString(t, pool, `SELECT cloud_signup::text FROM workspace_onboarding o JOIN workspaces w ON w.id=o.workspace_id WHERE w.slug=$1`, slug); got != "false" {
		t.Fatalf("cloud_signup of a self-hosted row = %s, want false", got)
	}

	setAnswers(t, api, admin, map[string]any{"agent_count": 5, "current_tool": "freshdesk"})
	got := setAnswers(t, api, admin, map[string]any{"renewal_month": "2026-12", "pain": "cost", "tickets_per_month": "500_2000"})
	if got.AgentCount == nil || *got.AgentCount != 5 || *got.CurrentTool != "freshdesk" || *got.RenewalMonth != "2026-12" || *got.Pain != "cost" {
		t.Fatalf("answers = %+v, want the two patches together", got)
	}
	cleared := setAnswers(t, api, admin, map[string]any{"pain": nil, "tickets_per_month": nil})
	if cleared.Pain != nil || cleared.TicketsPerMonth != nil || cleared.AgentCount == nil {
		t.Fatalf("null must clear only the fields sent: %+v", cleared)
	}
	if view := readPlan(t, api, admin); view.Answers.AgentCount == nil || *view.Answers.AgentCount != 5 {
		t.Fatalf("GET setup answers = %+v", view.Answers)
	}

	for field, bad := range map[string]any{"agent_count": 0, "current_tool": "kayako", "tickets_per_month": "lots", "renewal_month": "2026-13", "pain": "everything"} {
		req := newRequest(t, http.MethodPatch, "/api/v1/workspace/onboarding", map[string]any{field: bad}, admin, nil)
		response := migrationResponse{serve(api, req)}
		response.fieldError(t, field)
		validateContractResponse(t, req, response.ResponseRecorder)
	}
	if response := request(t, api, http.MethodPatch, "/api/v1/workspace/onboarding", map[string]any{"favourite_colour": "blue"}, admin, nil); response.Code != http.StatusBadRequest ||
		!strings.Contains(response.Body.String(), "agent_count") {
		t.Fatalf("unknown field: status=%d body=%s, want 400 naming the fields", response.Code, response.Body.String())
	}
}

func TestOnboardingAnswersCrossWorkspace(t *testing.T) {
	api, service, _ := testAPIWithPool(t)
	mine := createSession(t, api, service, "Mine Answers", "admin@mine-answers.example.com")
	theirs := createSession(t, api, service, "Theirs Answers", "admin@theirs-answers.example.com")
	setAnswers(t, api, theirs, map[string]any{"agent_count": 9, "current_tool": "zendesk"})
	if response := request(t, api, http.MethodPut, "/api/v1/workspace/setup/steps/tags/dismissal", nil, theirs, nil); response.Code != http.StatusOK {
		t.Fatalf("dismiss: %d", response.Code)
	}
	view := readPlan(t, api, mine)
	if view.Answers.AgentCount != nil || view.Summary != nil || view.step(t, "tags").Status == "dismissed" {
		t.Fatalf("workspace A sees B's answers or dismissal: %+v", view)
	}
	if theirsView := readPlan(t, api, theirs); theirsView.Summary == nil || *theirsView.Summary != "9 agents, moving from Zendesk." {
		t.Fatalf("B's summary = %v", theirsView.Summary)
	}
}

func TestOnboardingAnswersNeedWorkspaceUpdate(t *testing.T) {
	f := newTeamFixture(t)
	for _, call := range []struct{ method, path string }{
		{http.MethodPatch, "/api/v1/workspace/onboarding"},
		{http.MethodPut, "/api/v1/workspace/setup/steps/tags/dismissal"},
		{http.MethodDelete, "/api/v1/workspace/setup/steps/tags/dismissal"},
	} {
		if response := request(t, f.api, call.method, call.path, map[string]any{}, f.ann, nil); response.Code != http.StatusForbidden {
			t.Errorf("%s %s by an agent: status=%d, want 403", call.method, call.path, response.Code)
		}
	}
	if view := readPlan(t, f.api, f.admin); view.Answers.AnsweredAt != nil {
		t.Fatalf("a refused call changed the answers: %+v", view.Answers)
	}
}

func TestSetupPlanFollowsAnswers(t *testing.T) {
	api, service, _ := testAPIWithPool(t)
	for _, c := range []struct {
		name    string
		answers map[string]any
		plan    []string
		names   map[string]string
	}{
		{"no answer", map[string]any{}, []string{"email", "import", "invite", "saved_replies", "tags", "first_reply"},
			map[string]string{"import": "Import your history", "invite": "Invite your team"}},
		{"email only, alone", map[string]any{"agent_count": 1, "current_tool": "email_only"}, []string{"email", "saved_replies", "tags", "first_reply"}, nil},
		{"help scout, two", map[string]any{"agent_count": 2, "current_tool": "helpscout"}, []string{"email", "import", "invite", "saved_replies", "tags", "first_reply"},
			map[string]string{"import": "Import from Help Scout", "invite": "Invite your teammate"}},
		{"zendesk, five", map[string]any{"agent_count": 5, "current_tool": "zendesk"}, nil, map[string]string{"import": "Move your Zendesk data", "invite": "Invite your 4 teammates"}},
		{"other", map[string]any{"current_tool": "other"}, nil, map[string]string{"import": "Move your data"}},
		{"freshdesk", map[string]any{"current_tool": "freshdesk"}, nil, map[string]string{"import": "Import from Freshdesk"}},
	} {
		admin := createSession(t, api, service, "Plan "+c.name, "admin@"+strings.ReplaceAll(strings.ReplaceAll(c.name, " ", "-"), ",", "")+".example.com")
		setAnswers(t, api, admin, c.answers)
		view := readPlan(t, api, admin)
		if c.plan != nil && !slices.Equal(view.Plan, c.plan) {
			t.Errorf("%s: plan = %v, want %v", c.name, view.Plan, c.plan)
		}
		for key, name := range c.names {
			if got := view.step(t, key).Name; got != name {
				t.Errorf("%s: %s is named %q, want %q", c.name, key, got, name)
			}
		}
	}
}

func TestSetupPlanSummaryRepeatsAnswers(t *testing.T) {
	api, service, _ := testAPIWithPool(t)
	admin := createSession(t, api, service, "Summary Desk", "admin@summary.example.com")
	thisYear := time.Now().UTC().Year()
	setAnswers(t, api, admin, map[string]any{"agent_count": 5, "current_tool": "freshdesk", "renewal_month": time.Date(thisYear, 12, 1, 0, 0, 0, 0, time.UTC).Format("2006-01"), "pain": "cost"})
	if got := readPlan(t, api, admin).Summary; got == nil || *got != "5 agents, moving from Freshdesk, renewal in December." {
		t.Fatalf("summary = %v", got)
	}
	setAnswers(t, api, admin, map[string]any{"agent_count": 1, "current_tool": "email_only", "tickets_per_month": "500_2000",
		"renewal_month": time.Date(thisYear+1, 1, 1, 0, 0, 0, 0, time.UTC).Format("2006-01")})
	want := "1 agent, answering from an email inbox, 500–2,000 tickets a month, renewal in January " + time.Date(thisYear+1, 1, 1, 0, 0, 0, 0, time.UTC).Format("2006") + "."
	if got := readPlan(t, api, admin).Summary; got == nil || *got != want {
		t.Fatalf("summary = %v, want %q", got, want)
	}
	setAnswers(t, api, admin, map[string]any{"agent_count": nil, "current_tool": nil, "tickets_per_month": nil, "renewal_month": nil})
	if got := readPlan(t, api, admin).Summary; got != nil {
		t.Fatalf("summary with only what hurts = %q, want null (pain is never said back)", *got)
	}
}

func TestSetupStepDismissAndRestore(t *testing.T) {
	api, service, _ := testAPIWithPool(t)
	admin := createSession(t, api, service, "Dismiss Desk", "admin@dismiss.example.com")
	setAnswers(t, api, admin, map[string]any{"agent_count": 1, "current_tool": "email_only"})
	for _, key := range []string{"email", "saved_replies", "tags", "first_reply"} {
		req := newRequest(t, http.MethodPut, "/api/v1/workspace/setup/steps/"+key+"/dismissal", nil, admin, nil)
		response := serve(api, req)
		if response.Code != http.StatusOK {
			t.Fatalf("dismiss %s: status=%d body=%s", key, response.Code, response.Body.String())
		}
		validateContractResponse(t, req, response)
	}
	view := readPlan(t, api, admin)
	if !view.Complete || view.step(t, "tags").Status != "dismissed" {
		t.Fatalf("every plan step dismissed: complete=%v tags=%+v", view.Complete, view.step(t, "tags"))
	}
	// Dismissed twice stays dismissed; brought back, it has its real status.
	if response := request(t, api, http.MethodPut, "/api/v1/workspace/setup/steps/tags/dismissal", nil, admin, nil); response.Code != http.StatusOK {
		t.Fatalf("dismiss again: %d", response.Code)
	}
	req := newRequest(t, http.MethodDelete, "/api/v1/workspace/setup/steps/tags/dismissal", nil, admin, nil)
	response := serve(api, req)
	if response.Code != http.StatusOK {
		t.Fatalf("restore: status=%d body=%s", response.Code, response.Body.String())
	}
	validateContractResponse(t, req, response)
	var restored planView
	decode(t, response, &restored)
	if restored.Complete || restored.step(t, "tags").Status != "not_started" {
		t.Fatalf("restored: complete=%v tags=%+v", restored.Complete, restored.step(t, "tags"))
	}
	if response := request(t, api, http.MethodDelete, "/api/v1/workspace/setup/steps/tags/dismissal", nil, admin, nil); response.Code != http.StatusOK {
		t.Fatalf("restore again: %d", response.Code)
	}
	if response := request(t, api, http.MethodPut, "/api/v1/workspace/setup/steps/tours/dismissal", nil, admin, nil); response.Code != http.StatusNotFound ||
		!strings.Contains(response.Body.String(), "saved_replies") {
		t.Fatalf("unknown step: status=%d body=%s, want 404 naming the steps", response.Code, response.Body.String())
	}
	// A done step is done, dismissed or not.
	create(t, api, admin, "/api/v1/saved-replies", map[string]any{"title": "Refunds", "body": "Five days."})
	if got := readPlan(t, api, admin).step(t, "saved_replies").Status; got != "done" {
		t.Fatalf("a dismissed step that is done = %s, want done", got)
	}
}

func TestSetupSavedRepliesAndTagsSteps(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Tags Desk", "admin@tags.example.com")
	setAnswers(t, api, admin, map[string]any{"agent_count": 4})
	view := readPlan(t, api, admin)
	if s := view.step(t, "saved_replies"); s.State != "none" || s.Status != "not_started" {
		t.Fatalf("saved_replies = %+v", s)
	}
	if s := view.step(t, "tags"); s.Status != "not_started" || s.Progress == nil || s.Progress.Done != 0 || s.Progress.Total != 3 {
		t.Fatalf("tags = %+v", s)
	}
	if s := view.step(t, "invite"); s.Name != "Invite your 3 teammates" || s.Progress == nil || s.Progress.Total != 3 || s.Status != "not_started" {
		t.Fatalf("invite = %+v", s)
	}
	reply := create(t, api, admin, "/api/v1/saved-replies", map[string]any{"title": "Refunds", "body": "Five days."})
	create(t, api, admin, "/api/v1/tags", map[string]any{"name": "billing"})
	view = readPlan(t, api, admin)
	if s := view.step(t, "saved_replies"); s.State != "added" || s.Status != "done" {
		t.Fatalf("saved_replies after one = %+v", s)
	}
	if s := view.step(t, "tags"); s.Status != "running" || s.Progress.Done != 1 {
		t.Fatalf("tags after one = %+v", s)
	}
	create(t, api, admin, "/api/v1/tags", map[string]any{"name": "bug"})
	create(t, api, admin, "/api/v1/tags", map[string]any{"name": "how-to"})
	if s := readPlan(t, api, admin).step(t, "tags"); s.Status != "done" || s.Progress.Done != 3 {
		t.Fatalf("tags after three = %+v", s)
	}
	// A saved reply in the trash does not count.
	if _, err := pool.Exec(t.Context(), `UPDATE saved_replies SET deleted_at=now() WHERE id=$1`, reply); err != nil {
		t.Fatal(err)
	}
	if s := readPlan(t, api, admin).step(t, "saved_replies"); s.Status != "not_started" {
		t.Fatalf("saved_replies with the only one trashed = %+v", s)
	}
	// One of three teammates joined.
	_, url := createContractInvite(t, api, admin, "ann@tags.example.com", "agent")
	redeemLabelled(t, api, url, "Ann laptop")
	if s := readPlan(t, api, admin).step(t, "invite"); s.Status != "running" || s.Progress.Done != 1 || s.Progress.Total != 3 {
		t.Fatalf("invite with one of three joined = %+v", s)
	}
}

func TestTrialEmailsRoundTripPerAgent(t *testing.T) {
	f := newTeamFixture(t)
	trialEmails := func(token string) bool {
		var me struct {
			TrialEmails *bool `json:"trial_emails"`
		}
		decode(t, request(t, f.api, http.MethodGet, "/api/v1/auth/me", nil, token, nil), &me)
		if me.TrialEmails == nil {
			t.Fatal("GET /auth/me has no trial_emails")
		}
		return *me.TrialEmails
	}
	if !trialEmails(f.admin) {
		t.Fatal("trial emails must start on")
	}
	req := newRequest(t, http.MethodPut, "/api/v1/agents/me/trial-emails", map[string]any{"subscribed": false}, f.admin, nil)
	response := serve(f.api, req)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"subscribed":false`) {
		t.Fatalf("turn off: status=%d body=%s", response.Code, response.Body.String())
	}
	validateContractResponse(t, req, response)
	if trialEmails(f.admin) || !trialEmails(f.ann) || !trialEmails(f.otherAdmin) {
		t.Fatal("turning trial emails off must change the caller only")
	}
	if response := request(t, f.api, http.MethodPut, "/api/v1/agents/me/trial-emails", map[string]any{}, f.admin, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("no subscribed: status=%d, want 400", response.Code)
	}
	request(t, f.api, http.MethodPut, "/api/v1/agents/me/trial-emails", map[string]any{"subscribed": true}, f.admin, nil)
	if !trialEmails(f.admin) {
		t.Fatal("turned back on")
	}
}

func TestLockedWorkspaceCanStopTrialEmails(t *testing.T) {
	f := newLimitsFixture(t, true)
	f.clock.set(trialEnd)
	if response := request(t, f.api, http.MethodGet, "/api/v1/workspace/setup", nil, f.adminA, nil); response.Code != http.StatusPaymentRequired {
		t.Fatalf("the workspace must be locked: %d", response.Code)
	}
	if response := request(t, f.api, http.MethodPut, "/api/v1/agents/me/trial-emails", map[string]any{"subscribed": false}, f.adminA, nil); response.Code != http.StatusOK {
		t.Fatalf("locked workspace turning trial emails off: status=%d body=%s", response.Code, response.Body.String())
	}
	if got := queryString(t, f.pool, `SELECT bool_or(trial_emails_off)::text FROM agents WHERE workspace_id=$1`, f.workspaceA); got != "true" {
		t.Fatalf("trial_emails_off = %s", got)
	}
}
