package lifecycle_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Each row's email goes when its condition holds and not when it does not (the table in
// docs/internals/lifecycle-emails.md). Every case starts from a workspace that had its earlier emails, so
// only the email under test is due.
func TestLifecycleSequence(t *testing.T) {
	type setup func(e *env, w workspace)
	none := func(*env, workspace) {}
	tool := func(name string) setup {
		return func(e *env, w workspace) { e.answer(e.t, w, `current_tool=$2`, name) }
	}
	importStarted := func(e *env, w workspace) {
		e.exec(e.t, `INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,state,phase,options) VALUES($1,'import','freshdesk','a.freshdesk.com','freshdesk:account:1','running','full','{}'::jsonb)`, w.ID)
	}
	signedInLater := func(e *env, w workspace) {
		e.exec(e.t, `INSERT INTO sessions(workspace_id,agent_id,token_hash,role_ceiling,label,expires_at,last_seen_at)
			SELECT workspace_id,id,'\x01','admin','Laptop',$2::timestamptz + interval '30 days',$2 FROM agents WHERE workspace_id=$1 AND email LIKE 'ada@%'`, w.ID, day(3))
	}
	activated := func(e *env, w workspace) {
		e.exec(e.t, `INSERT INTO workspace_events(workspace_id,kind,at,source) VALUES($1,'activated',$2,'app')`, w.ID, day(2))
	}
	alone := func(e *env, w workspace) {
		e.answer(e.t, w, `agent_count=3`)
		e.exec(e.t, `UPDATE agents SET deactivated_at=$2 WHERE workspace_id=$1 AND role='agent'`, w.ID, day(0))
	}
	renewal := func(e *env, w workspace) { e.answer(e.t, w, `agent_count=4, renewal_month='2027-02-01'`) }
	paid := func(e *env, w workspace) {
		e.exec(e.t, `INSERT INTO workspace_events(workspace_id,kind,at,source) VALUES($1,'paid',$2,'app')`, w.ID, day(0.05))
	}
	both := func(a, b setup) setup { return func(e *env, w workspace) { a(e, w); b(e, w) } }
	tested := func(e *env, w workspace) { e.mailArrives(e.t, w, true) }
	customerMail := func(e *env, w workspace) { e.mailArrives(e.t, w, false) }
	for _, c := range []struct {
		name string
		key  string
		at   time.Time
		set  setup
		sent bool
	}{
		{"E1/sent", "E1", day(1), tool("freshdesk"), true},
		{"E1/sent_helpscout", "E1", day(1), tool("helpscout"), true},
		{"E1/not_sent_import_started", "E1", day(1), both(tool("freshdesk"), importStarted), false},
		{"E1/not_sent_zendesk", "E1", day(1), tool("zendesk"), false},
		{"E2/sent", "E2", day(2), none, true},
		{"E2/sent_only_a_test_message", "E2", day(2), tested, true},
		{"E2/not_sent_customer_mail_arrived", "E2", day(2), customerMail, false},
		{"E4/sent", "E4", day(5), none, true},
		{"E4/not_sent_signed_in", "E4", day(5), signedInLater, false},
		{"E5/sent", "E5", day(7), both(activated, alone), true},
		{"E5/not_sent_not_activated", "E5", day(7), alone, false},
		{"E5/not_sent_no_next_feature", "E5", day(7), activated, false},
		{"E6/sent", "E6", day(9), renewal, true},
		{"E6/not_sent_no_renewal", "E6", day(9), tool("freshdesk"), false},
		{"E6/not_sent_paid", "E6", day(9), both(renewal, paid), false},
		{"E7/sent", "E7", day(12), none, true},
		{"E7/not_sent_paid", "E7", day(12), paid, false},
		{"E8/sent", "E8", day(14), none, true},
		{"E8/not_sent_paid", "E8", day(14), paid, false},
		{"E9/sent", "E9", day(21), none, true},
		{"E9/not_sent_paid", "E9", day(21), paid, false},
		{"P3/sent", "P3", day(3), none, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.t = t
			w := e.workspace(t, "Sequence Desk")
			e.markSentBefore(t, w, c.key)
			c.set(e, w)
			got := e.run(t, c.at)
			sent := len(got) == 1 && got[0] == c.key
			if sent != c.sent || (!c.sent && len(got) > 0 && got[0] == c.key) {
				t.Fatalf("at %s: sent %v, want %s sent: %v", c.at, got, c.key, c.sent)
			}
		})
	}
}

// markSentBefore records every email before key as sent long ago, so it is the only one due.
func (e *env) markSentBefore(t *testing.T, w workspace, key string) {
	t.Helper()
	for _, earlier := range []string{"E0", "E1", "E2", "E3", "E4", "E5", "E6", "E7", "E8", "P1", "P3", "P7"} {
		if earlier == key {
			continue
		}
		if key == "P3" && strings.HasPrefix(earlier, "P") && earlier != "P1" {
			continue
		}
		e.exec(t, `INSERT INTO lifecycle_emails(workspace_id,email_key,status,created_at,sent_at,updated_at) VALUES($1,$2,'sent',$3,$3,$3)`, w.ID, earlier, signedUp.Add(-48*time.Hour))
	}
}

// The plan reminders name the first open step, link to it, and stop once the plan is complete; an E email due
// the same day goes instead.
func TestPlanNudgeNamesOpenStep(t *testing.T) {
	e := newEnv(t)
	w := e.workspace(t, "Nudge Desk")
	e.markSentBefore(t, w, "P3")
	if got := e.run(t, day(3)); len(got) != 1 || got[0] != "P3" {
		t.Fatalf("day 3 = %v, want P3", got)
	}
	message := e.last(t)
	if message.Subject != "Next in your setup: Receive customer email" || !strings.Contains(message.Body, "/setup/email?utm_source=lifecycle&utm_content=P3") ||
		!strings.Contains(message.Body, "Your setup plan for Nudge Desk has 5 steps left. Next: Receive customer email.") {
		t.Fatalf("P3 = %q\n%s", message.Subject, message.Body)
	}
}

// Once customer mail arrives, the reminder goes on to the next open step instead of asking for email again.
func TestPlanNudgePassesOverEmailOnceCustomerMailArrived(t *testing.T) {
	e := newEnv(t)
	w := e.workspace(t, "Mail Desk")
	e.mailArrives(t, w, false)
	e.markSentBefore(t, w, "P3")
	if got := e.run(t, day(3)); len(got) != 1 || got[0] != "P3" {
		t.Fatalf("day 3 = %v, want P3", got)
	}
	if subject := e.last(t).Subject; subject != "Next in your setup: Import your history" {
		t.Fatalf("P3 subject = %q, want the import, the first step still open", subject)
	}
}

func TestPlanNudgeStopsWhenComplete(t *testing.T) {
	e := newEnv(t)
	w := e.workspace(t, "Complete Desk")
	e.answer(t, w, `agent_count=1, current_tool='email_only'`)
	for _, step := range []string{"email", "saved_replies", "tags", "first_reply"} {
		e.exec(t, `INSERT INTO workspace_setup_dismissals(workspace_id,step,dismissed_at) VALUES($1,$2,$3)`, w.ID, step, day(1))
	}
	e.markSentBefore(t, w, "P3")
	if got := e.run(t, day(3)); len(got) != 0 {
		t.Fatalf("a complete plan got %v", got)
	}
}

func TestPlanNudgeYieldsToSequenceEmail(t *testing.T) {
	e := newEnv(t)
	w := e.workspace(t, "Yield Desk")
	e.markSentBefore(t, w, "P7")
	e.exec(t, `DELETE FROM lifecycle_emails WHERE workspace_id=$1 AND email_key='E5'`, w.ID)
	e.exec(t, `INSERT INTO workspace_events(workspace_id,kind,at,source) VALUES($1,'activated',$2,'app')`, w.ID, day(2))
	e.answer(t, w, `agent_count=3`)
	e.exec(t, `UPDATE agents SET deactivated_at=$2 WHERE workspace_id=$1 AND role='agent'`, w.ID, day(0))
	if got := e.run(t, day(7)); len(got) != 1 || got[0] != "E5" {
		t.Fatalf("day 7 with E5 and P7 due = %v, want E5", got)
	}
	if got := e.run(t, day(7.5)); len(got) != 0 {
		t.Fatalf("the same day = %v, want nothing more", got)
	}
}

func TestStepFunnelEventsOncePerStep(t *testing.T) {
	e := newEnv(t)
	w := e.workspace(t, "Funnel Desk")
	other := e.workspace(t, "Other Funnel")
	e.answer(t, other, `cloud_signup=false`)
	e.answer(t, w, `goal='leave_helpdesk', agent_count=5, current_tool='freshdesk', pain='cost'`)
	e.now = day(1)
	e.exec(t, `INSERT INTO tags(workspace_id,name) VALUES($1,'billing')`, w.ID)
	e.exec(t, `INSERT INTO tags(workspace_id,name) VALUES($1,'billing')`, other.ID)
	if _, err := e.service.TrackSteps(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bug", "how-to"} {
		e.exec(t, `INSERT INTO tags(workspace_id,name) VALUES($1,$2)`, w.ID, name)
	}
	for range 2 {
		if _, err := e.service.TrackSteps(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, event := range e.funnel.events {
		if event.Workspace != w.ID {
			t.Fatalf("an event of another workspace: %+v", event)
		}
		got = append(got, event.Event+":"+event.Properties["step"].(string))
		if event.Properties["goal"] != "leave_helpdesk" || event.Properties["agent_count"] != 5 || event.Properties["current_tool"] != "freshdesk" || event.Properties["pain"] != "cost" {
			t.Errorf("properties = %+v", event.Properties)
		}
	}
	// One teammate of the four joined: the invite step started too.
	if strings.Join(got, ",") != "onboarding_step_started:invite,onboarding_step_started:tags,onboarding_step_completed:tags" {
		t.Fatalf("events = %v, want invite started, tags started then completed, once", got)
	}
}

// TestLifecycleCopy holds each email's text (testdata/copy/<name>.txt; UPDATE_GOLDEN=1 go test -run
// TestLifecycleCopy writes them); name is the key, and the help desk when the text depends on it. The copy is
// the maintainer's, word for word, with the changes the docs list.
func TestLifecycleCopy(t *testing.T) {
	update := os.Getenv("UPDATE_GOLDEN") != ""
	cases := []struct {
		name string
		key  string
		at   time.Time
		set  func(e *env, w workspace)
	}{
		{"E0", "E0", day(0.1), func(e *env, w workspace) { e.answer(e.t, w, `current_tool='freshdesk'`) }},
		{"E1", "E1", day(1), func(e *env, w workspace) { e.answer(e.t, w, `current_tool='freshdesk'`) }},
		// The app has no page that takes a Help Scout key, so this email never says to paste one there.
		{"E1-helpscout", "E1", day(1), func(e *env, w workspace) { e.answer(e.t, w, `current_tool='helpscout'`) }},
		{"E2", "E2", day(2), nil},
		{"E4", "E4", day(5), nil},
		{"E5", "E5", day(7), func(e *env, w workspace) {
			e.exec(e.t, `INSERT INTO workspace_events(workspace_id,kind,at,source) VALUES($1,'activated',$2,'app')`, w.ID, day(2))
			e.exec(e.t, `INSERT INTO ai_providers(workspace_id,kind,label,base_url,auth_kind,models,check_status,checked_at) VALUES($1,'openai_compatible','Ours','https://llm.example/v1','none','{claude-sonnet-5-5}','ok',now())`, w.ID)
		}},
		{"E6", "E6", day(9), func(e *env, w workspace) { e.answer(e.t, w, `agent_count=4, renewal_month='2027-02-01'`) }},
		{"E7", "E7", day(12), nil},
		{"E8", "E8", day(14), nil},
		{"E9", "E9", day(21), nil},
		{"P1", "P1", day(1), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.t = t
			w := e.workspace(t, "Copy Desk")
			e.markSentBefore(t, w, c.key)
			if c.set != nil {
				c.set(e, w)
			}
			if got := e.run(t, c.at); len(got) != 1 || got[0] != c.key {
				t.Fatalf("sent %v, want %s", got, c.key)
			}
			message := e.last(t)
			text := "Subject: " + message.Subject + "\n\n" + strings.ReplaceAll(message.Body, "\r\n", "\n")
			text = strings.ReplaceAll(text, "copy-desk", "<slug>")
			path := filepath.Join("testdata", "copy", c.name+".txt")
			if update {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (UPDATE_GOLDEN=1 writes it)", err)
			}
			if text != string(want) {
				t.Fatalf("%s copy:\n%s\nwant:\n%s", c.name, text, want)
			}
		})
	}
}
