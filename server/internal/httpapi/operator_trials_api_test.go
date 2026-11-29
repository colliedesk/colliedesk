package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/lifecycle"
	"github.com/colliedesk/colliedesk/server/internal/tokenseal"
)

type trialsEnv struct {
	*operatorEnv
	mailer     *recordingMailer
	now        time.Time
	workspaces *auth.Service
}

// newTrialsEnv is an operator console whose server sends trial emails through a recording relay.
func newTrialsEnv(t *testing.T) *trialsEnv {
	t.Helper()
	keys, err := tokenseal.ParseKeys(operatorRing)
	if err != nil {
		t.Fatal(err)
	}
	pool := testPool(t)
	env := &trialsEnv{mailer: &recordingMailer{}, now: time.Now().UTC()}
	hot := httpapi.NewHot(httpapi.HotSettings{})
	api, workspaces, _, _ := testAPIOnPool(t, pool, func(config *httpapi.Config) {
		config.Google.Keys = keys
		carry := httpapi.NewCarry(*config)
		carry.Hot = hot
		config.Carry = carry
		config.Lifecycle = lifecycle.New(lifecycle.Config{DB: database.New(pool), Mailer: env.mailer, From: "Chinh <chinh@colliedesk.example>",
			Origin: testOrigin, Now: func() time.Time { return env.now }})
	})
	bearer := createSession(t, api, workspaces, "Operator Realm", "admin@realm.example.com")
	env.workspaces = workspaces
	env.operatorEnv = &operatorEnv{t: t, api: api, pool: pool, hot: hot, workspace: bearer,
		service: auth.NewOperatorService(database.New(pool), keys, testOrigin+"/operator", nil)}
	return env
}

// cloudSignup marks the workspace of an admin's bearer as a cloud sign-up.
func (e *trialsEnv) cloudSignup(t *testing.T, bearer string) string {
	t.Helper()
	slug := workspaceSlug(t, e.api, bearer)
	id := queryString(t, e.pool, `SELECT id::text FROM workspaces WHERE slug=$1`, slug)
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO workspace_onboarding(workspace_id,cloud_signup) VALUES($1,true)
		ON CONFLICT (workspace_id) DO UPDATE SET cloud_signup=true`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(context.Background(), `UPDATE workspaces SET trial_ends_at=now()+interval '10 days' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *trialsEnv) draft(t *testing.T, workspace string) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO lifecycle_emails(workspace_id,email_key,status,agent_id,subject,body,created_at,updated_at)
		SELECT $1,'E3','drafted',id,'"Refunds" links to a page that no longer exists','Hi,\n\nThree things.\n\nChinh\n',now(),now() FROM agents WHERE workspace_id=$1 LIMIT 1`, workspace); err != nil {
		t.Fatal(err)
	}
}

func TestOperatorTrialsListsCloudSignupsWithTheirEmails(t *testing.T) {
	e := newTrialsEnv(t)
	cookie := e.signIn("ops@trials.example.com")
	mine := e.cloudSignup(t, e.workspace)
	// A self-hosted workspace that answered the questions has a row too; it is no cloud sign-up.
	setAnswers(t, e.api, createSession(t, e.api, e.workspaces, "Self Hosted", "admin@self.example.com"), map[string]any{"agent_count": 2})
	e.draft(t, mine)
	req := newRequest(t, http.MethodGet, "/api/v1/operator/trials", nil, "", cookie)
	req.Header.Set("Origin", testOrigin)
	response := serve(e.api, req)
	if response.Code != http.StatusOK {
		t.Fatalf("trials: %d %s", response.Code, response.Body.String())
	}
	validateContractResponse(t, req, response)
	var body struct {
		Items []struct {
			WorkspaceID string `json:"workspace_id"`
			Name        string `json:"name"`
			Emails      []struct{ Key, Status string }
		} `json:"items"`
	}
	decode(t, response, &body)
	if len(body.Items) != 1 || body.Items[0].WorkspaceID != mine || body.Items[0].Name != "Operator Realm" || len(body.Items[0].Emails) != 1 ||
		body.Items[0].Emails[0].Key != "E3" || body.Items[0].Emails[0].Status != "drafted" {
		t.Fatalf("trials = %+v, want the one cloud sign-up with its draft", body.Items)
	}
	list := operatorRequest(t, e.api, http.MethodGet, "/api/v1/operator/lifecycle-emails?status=drafted", nil, cookie)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"to_email":"admin@realm.example.com"`) || !strings.Contains(list.Body.String(), "Three things.") {
		t.Fatalf("drafts: %d %s", list.Code, list.Body.String())
	}
	if bad := operatorRequest(t, e.api, http.MethodGet, "/api/v1/operator/lifecycle-emails?status=queued", nil, cookie); bad.Code != http.StatusBadRequest {
		t.Fatalf("unknown status: %d", bad.Code)
	}
}

func TestOperatorSendsAndDiscardsDrafts(t *testing.T) {
	e := newTrialsEnv(t)
	cookie := e.signIn("ops@drafts.example.com")
	workspace := e.cloudSignup(t, e.workspace)
	e.draft(t, workspace)
	path := "/api/v1/operator/lifecycle-emails/" + workspace + "/E3"
	// An operator token's send becomes a request; nothing is sent.
	token := e.token(cookie)
	if asked := request(t, e.api, http.MethodPost, path+"/send", map[string]any{}, token, nil); asked.Code != http.StatusAccepted {
		t.Fatalf("token send: %d %s", asked.Code, asked.Body.String())
	}
	if len(e.mailer.sent) != 0 {
		t.Fatal("a token's call sent the draft")
	}
	req := newRequest(t, http.MethodPost, path+"/send", map[string]any{"body": "Hi Ada,\n\nEdited.\n\nChinh\n"}, "", cookie)
	req.Header.Set("Origin", testOrigin)
	sent := serve(e.api, req)
	if sent.Code != http.StatusOK || !strings.Contains(sent.Body.String(), `"status":"sent"`) {
		t.Fatalf("send: %d %s", sent.Code, sent.Body.String())
	}
	validateContractResponse(t, req, sent)
	if len(e.mailer.sent) != 1 || e.mailer.sent[0].To[0] != "admin@realm.example.com" || !strings.Contains(e.mailer.sent[0].Message, "Edited.") {
		t.Fatalf("mail = %+v", e.mailer.sent)
	}
	if again := operatorRequest(t, e.api, http.MethodPost, path+"/send", nil, cookie); again.Code != http.StatusConflict || !strings.Contains(again.Body.String(), "not_drafted") {
		t.Fatalf("second send: %d %s", again.Code, again.Body.String())
	}
	if discard := operatorRequest(t, e.api, http.MethodPost, path+"/discard", nil, cookie); discard.Code != http.StatusConflict {
		t.Fatalf("discard a sent email: %d", discard.Code)
	}
	if unknown := operatorRequest(t, e.api, http.MethodPost, "/api/v1/operator/lifecycle-emails/"+workspace+"/E42/send", nil, cookie); unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown key: %d", unknown.Code)
	}
	other := "00000000-0000-4000-8000-000000000000"
	if missing := operatorRequest(t, e.api, http.MethodPost, "/api/v1/operator/lifecycle-emails/"+other+"/E3/discard", nil, cookie); missing.Code != http.StatusNotFound {
		t.Fatalf("a workspace that is no cloud sign-up: %d %s", missing.Code, missing.Body.String())
	}
}

func TestOperatorPausesAndResumesTrialEmails(t *testing.T) {
	e := newTrialsEnv(t)
	cookie := e.signIn("ops@pause.example.com")
	workspace := e.cloudSignup(t, e.workspace)
	path := "/api/v1/operator/trials/" + workspace + "/pause"
	req := newRequest(t, http.MethodPut, path, map[string]any{"hours": 24}, "", cookie)
	req.Header.Set("Origin", testOrigin)
	paused := serve(e.api, req)
	if paused.Code != http.StatusOK {
		t.Fatalf("pause: %d %s", paused.Code, paused.Body.String())
	}
	validateContractResponse(t, req, paused)
	if got := queryString(t, e.pool, `SELECT (paused_until > now() + interval '23 hours')::text FROM lifecycle_pauses WHERE workspace_id=$1`, workspace); got != "true" {
		t.Fatalf("paused for a day: %s", got)
	}
	if bad := operatorRequest(t, e.api, http.MethodPut, path, map[string]any{"hours": 721}, cookie); bad.Code != http.StatusBadRequest {
		t.Fatalf("721 hours: %d", bad.Code)
	}
	if resumed := operatorRequest(t, e.api, http.MethodDelete, path, nil, cookie); resumed.Code != http.StatusOK || !strings.Contains(resumed.Body.String(), `"paused_until":null`) {
		t.Fatalf("resume: %d %s", resumed.Code, resumed.Body.String())
	}
	if got := queryString(t, e.pool, `SELECT count(*)::text FROM lifecycle_pauses WHERE workspace_id=$1`, workspace); got != "0" {
		t.Fatalf("pauses after resume = %s", got)
	}
}

func TestActivationReportLeavesOutInternalSignups(t *testing.T) {
	e := newTrialsEnv(t)
	cookie := e.signIn("ops@activation.example.com")
	ctx := context.Background()
	week := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC) // a Monday
	for i, w := range []struct {
		internal bool
		hours    int
	}{{false, 5}, {false, 200}, {false, -1}, {true, 2}} {
		var id string
		if err := e.pool.QueryRow(ctx, `INSERT INTO workspaces(slug,name,created_at) VALUES($1,$1,$2) RETURNING id::text`, "activation-"+string(rune('a'+i)), week.Add(time.Duration(i)*time.Hour)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(ctx, `INSERT INTO workspace_onboarding(workspace_id,cloud_signup) VALUES($1,true)`, id); err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(ctx, `INSERT INTO workspace_events(workspace_id,kind,at,source,detail) VALUES($1,'signed_up',$2,'app',jsonb_build_object('internal',$3::boolean))`, id, week, w.internal); err != nil {
			t.Fatal(err)
		}
		if w.hours >= 0 {
			if _, err := e.pool.Exec(ctx, `INSERT INTO workspace_events(workspace_id,kind,at,source) VALUES($1,'activated',$2,'app')`, id, week.Add(time.Duration(i+w.hours)*time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
	}
	req := newRequest(t, http.MethodGet, "/api/v1/operator/trials/activation?from=2026-11-16&to=2026-11-22", nil, "", cookie)
	req.Header.Set("Origin", testOrigin)
	response := serve(e.api, req)
	if response.Code != http.StatusOK {
		t.Fatalf("activation: %d %s", response.Code, response.Body.String())
	}
	validateContractResponse(t, req, response)
	var report struct {
		Weeks []struct {
			WeekStart   string   `json:"week_start"`
			Signups     int      `json:"signups"`
			Activated   int      `json:"activated_within_7_days"`
			Share       *float64 `json:"share_within_7_days"`
			MedianHours *float64 `json:"median_hours_to_activation"`
		} `json:"weeks"`
	}
	decode(t, response, &report)
	if len(report.Weeks) != 1 {
		t.Fatalf("weeks = %+v", report.Weeks)
	}
	got := report.Weeks[0]
	if got.WeekStart != "2026-11-16" || got.Signups != 3 || got.Activated != 1 || got.Share == nil || *got.Share < 0.33 || *got.Share > 0.34 ||
		got.MedianHours == nil || *got.MedianHours != 102.5 {
		t.Fatalf("week = %+v (share %v, median %v), want 3 sign-ups, 1 activated in 7 days, median 102.5 hours", got, numberOr(got.Share), numberOr(got.MedianHours))
	}
	if bad := operatorRequest(t, e.api, http.MethodGet, "/api/v1/operator/trials/activation?from=2026-11-22&to=2026-11-16", nil, cookie); bad.Code != http.StatusBadRequest {
		t.Fatalf("from after to: %d", bad.Code)
	}
}

func numberOr(value *float64) float64 {
	if value == nil {
		return -1
	}
	return *value
}

// The web app offers the trial emails' switch only where they run: GET /api/v1/config says so (smoke #242 S1).
func TestConfigSaysWhetherTrialEmailsRun(t *testing.T) {
	featureOn := func(api http.Handler) bool {
		var config struct {
			Features map[string]struct {
				Enabled bool `json:"enabled"`
			} `json:"features"`
		}
		decode(t, request(t, api, http.MethodGet, "/api/v1/config", nil, "", nil), &config)
		return config.Features["trial_emails"].Enabled
	}
	if e := newTrialsEnv(t); !featureOn(e.api) {
		t.Fatal("a server that sends trial emails says trial_emails is off")
	}
	idle, _, _, _ := testAPIWithConfig(t, func(config *httpapi.Config) {
		config.Lifecycle = lifecycle.New(lifecycle.Config{})
	})
	if featureOn(idle) {
		t.Fatal("a server that cannot send trial emails says trial_emails is on")
	}
}

// A send repeated with its Idempotency-Key (a double click, a retry) answers the first answer and mails once;
// the same key for another email is refused (CI gate TestEveryPostRouteTakesAnIdempotencyKey).
func TestOperatorDraftSendIsIdempotent(t *testing.T) {
	e := newTrialsEnv(t)
	cookie := e.signIn("ops@once.example.com")
	workspace := e.cloudSignup(t, e.workspace)
	e.draft(t, workspace)
	send := func(key, path string) *httptest.ResponseRecorder {
		req := newRequest(t, http.MethodPost, path, map[string]any{}, "", cookie)
		req.Header.Set("Origin", testOrigin)
		req.Header.Set("Idempotency-Key", key)
		return serve(e.api, req)
	}
	path := "/api/v1/operator/lifecycle-emails/" + workspace + "/E3/send"
	first := send("send-e3-1", path)
	if first.Code != http.StatusOK {
		t.Fatalf("send: %d %s", first.Code, first.Body.String())
	}
	again := send("send-e3-1", path)
	var repeated struct{ Status string }
	decode(t, again, &repeated)
	if again.Code != http.StatusOK || len(e.mailer.sent) != 1 || repeated.Status != "sent" {
		t.Fatalf("repeat: %d %s, %d mails", again.Code, again.Body.String(), len(e.mailer.sent))
	}
	// The same key with another body names another email: refused, nothing sent.
	req := newRequest(t, http.MethodPost, path, map[string]any{"body": "Another text."}, "", cookie)
	req.Header.Set("Origin", testOrigin)
	req.Header.Set("Idempotency-Key", "send-e3-1")
	if reused := serve(e.api, req); reused.Code != http.StatusUnprocessableEntity || len(e.mailer.sent) != 1 {
		t.Fatalf("the key reused for another body: %d %s", reused.Code, reused.Body.String())
	}
}
