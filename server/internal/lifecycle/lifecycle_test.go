package lifecycle_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/lifecycle"
)

func TestLifecycleNeedsSettings(t *testing.T) {
	e := newEnv(t)
	e.workspace(t, "Settings Desk")
	for _, service := range []*lifecycle.Service{
		lifecycle.New(lifecycle.Config{DB: e.db, Mailer: e.mailer, Now: func() time.Time { return day(1) }}),
		lifecycle.New(lifecycle.Config{DB: e.db, From: "Chinh <chinh@colliedesk.example>", Now: func() time.Time { return day(1) }}),
		lifecycle.New(lifecycle.Config{DB: e.db, Mailer: e.mailer, From: "not an address", Now: func() time.Time { return day(1) }}),
	} {
		if _, err := service.RunOnce(context.Background()); !errors.Is(err, lifecycle.ErrNoMailer) {
			t.Fatalf("RunOnce without a sender or a relay = %v, want ErrNoMailer", err)
		}
	}
	if len(e.mailer.all()) != 0 {
		t.Fatal("a service without its settings sent mail")
	}
}

func TestLifecycleEmailSentAtMostOnce(t *testing.T) {
	e := newEnv(t)
	e.workspace(t, "Once Desk")
	e.now = day(0.1)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func(service *lifecycle.Service) {
			defer wg.Done()
			if _, err := service.RunOnce(context.Background()); err != nil {
				t.Error(err)
			}
		}(e.newService())
	}
	wg.Wait()
	if got := len(e.mailer.all()); got != 1 {
		t.Fatalf("four servers at once sent %d welcome emails, want 1", got)
	}
	if got := e.run(t, day(0.2)); len(got) != 0 {
		t.Fatalf("a later pass sent %v again", got)
	}
}

func TestE0WaitsForAnswersOrThirtyMinutes(t *testing.T) {
	e := newEnv(t)
	waiting := e.workspace(t, "Waiting Desk")
	answered := e.workspace(t, "Answered Desk")
	e.answer(t, answered, `answers_updated_at=$2, current_tool='helpscout'`, signedUp.Add(5*time.Minute))
	if got := e.run(t, signedUp.Add(10*time.Minute)); len(got) != 1 || got[0] != "E0" {
		t.Fatalf("10 minutes in = %v, want E0 for the team that answered only", got)
	}
	if to := e.mailer.all()[0].To; to != answered.Admin {
		t.Fatalf("E0 went to %s, want %s", to, answered.Admin)
	}
	if !strings.Contains(e.last(t).Body, "If you use Help Scout, you can bring your tickets") {
		t.Errorf("E0 of a Help Scout team:\n%s", e.last(t).Body)
	}
	if got := e.run(t, signedUp.Add(29*time.Minute)); len(got) != 0 {
		t.Fatalf("29 minutes in = %v, want nothing", got)
	}
	if got := e.run(t, signedUp.Add(30*time.Minute)); len(got) != 1 || e.mailer.all()[1].To != waiting.Admin {
		t.Fatalf("30 minutes in = %v, want E0 for the team that did not answer", got)
	}
	if strings.Contains(e.last(t).Body, "If you use") {
		t.Errorf("E0 without a tool names one:\n%s", e.last(t).Body)
	}
}

func TestSelfHostOnboardingRowGetsNoLifecycleEmail(t *testing.T) {
	e := newEnv(t)
	w := e.workspace(t, "Self Desk")
	e.answer(t, w, `cloud_signup=false`)
	for _, now := range []time.Time{day(0.1), day(1), day(2), day(7), day(12), day(14), day(21)} {
		if got := e.run(t, now); len(got) != 0 {
			t.Fatalf("a workspace that is no cloud sign-up got %v at %s", got, now)
		}
	}
}

func TestAtMostOneEmailADay(t *testing.T) {
	e := newEnv(t)
	w := e.workspace(t, "Busy Desk")
	e.answer(t, w, `current_tool='freshdesk'`)
	// E0 is late: on day 1 E0 (still in its window) and E1, P1 are due; only one goes, the lowest.
	if got := e.run(t, day(1)); len(got) != 1 || got[0] != "E0" {
		t.Fatalf("day 1 = %v, want E0 alone", got)
	}
	if got := e.run(t, day(1.5)); len(got) != 0 {
		t.Fatalf("12 hours later = %v, want nothing (one a day)", got)
	}
	if got := e.run(t, day(1.9)); len(got) != 1 || got[0] != "E1" {
		t.Fatalf("20 hours later = %v, want E1", got)
	}
}

func TestPaidWorkspaceGetsNoMore(t *testing.T) {
	e := newEnv(t)
	w := e.workspace(t, "Paid Desk")
	e.answer(t, w, `agent_count=4, renewal_month='2027-02-01'`)
	e.exec(t, `INSERT INTO workspace_events(workspace_id,kind,at,source) VALUES($1,'paid',$2,'app')`, w.ID, day(0.05))
	for _, now := range []time.Time{day(0.5), day(1), day(3), day(5), day(7), day(9), day(12), day(14), day(21)} {
		if got := e.run(t, now); len(got) != 0 {
			t.Fatalf("a paid workspace got %v at %s", got, now)
		}
	}
}

func TestPaidTwoWeeksEmail(t *testing.T) {
	e := newEnv(t)
	w := e.workspace(t, "Two Weeks Desk")
	e.exec(t, `INSERT INTO workspace_events(workspace_id,kind,at,source) VALUES($1,'paid',$2,'app')`, w.ID, day(0.05))
	if got := e.run(t, day(14)); len(got) != 0 {
		t.Fatalf("day 14 before two weeks from paying = %v", got)
	}
	if got := e.run(t, day(14.1)); len(got) != 1 || got[0] != "paid_d14" {
		t.Fatalf("two weeks after paying = %v, want paid_d14", got)
	}
	if body := e.last(t).Body; !strings.Contains(body, "Two weeks in with Two Weeks Desk: what annoys you most?") || !strings.HasPrefix(body, "Hi Ada,") {
		t.Errorf("paid_d14 body:\n%s", body)
	}
}

func TestUnsubscribedGetsOnlyE7(t *testing.T) {
	e := newEnv(t)
	w := e.workspace(t, "Quiet Desk")
	e.exec(t, `UPDATE agents SET trial_emails_off=true WHERE workspace_id=$1 AND email=$2`, w.ID, w.Admin)
	var got []string
	for _, now := range []time.Time{day(0.5), day(1), day(2), day(3), day(5), day(7), day(9), day(12), day(14), day(21)} {
		got = append(got, e.run(t, now)...)
	}
	if strings.Join(got, ",") != "E7" {
		t.Fatalf("a person who turned the trial emails off got %v, want E7 only", got)
	}
}

func TestReplyPausesFor48Hours(t *testing.T) {
	e := newEnv(t)
	inbox := e.workspace(t, "Chinh Inbox")
	e.replies = inbox.Slug
	e.service = e.newService()
	w := e.workspace(t, "Replying Desk")
	other := e.workspace(t, "Other Desk")
	e.answer(t, w, `current_tool='freshdesk'`)
	e.answer(t, other, `current_tool='freshdesk'`)
	if got := e.run(t, day(0.1)); len(got) != 3 {
		t.Fatalf("welcome emails = %v, want three", got)
	}
	// Ada of Replying Desk answers into Chinh's inbox; the other team does not.
	channel := e.value(t, `INSERT INTO channels(workspace_id,type,name) VALUES($1,'email','Email') RETURNING id::text`, inbox.ID)
	contact := e.value(t, `INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Ada',$2) RETURNING id::text`, inbox.ID, w.Admin)
	conversation := e.value(t, `INSERT INTO conversations(workspace_id,contact_id,subject,channel_id) VALUES($1,$2,'Re: ready',$3) RETURNING id::text`, inbox.ID, contact, channel)
	e.exec(t, `INSERT INTO messages(workspace_id,conversation_id,kind,body,channel_id,email_meta,created_at) VALUES($1,$2,'incoming','Hi',$3,$4,$5)`,
		inbox.ID, conversation, channel, `{"from":"`+strings.ToUpper(w.Admin)+`"}`, day(0.5))
	got := e.run(t, day(1))
	if len(got) != 2 {
		t.Fatalf("day 1 = %v, want E1 for the two teams that did not reply only", got)
	}
	for _, sent := range e.mailer.all()[3:] {
		if sent.To == w.Admin {
			t.Fatalf("the team that replied got an email during its pause")
		}
	}
	paused := e.value(t, `SELECT paused_until::text FROM lifecycle_pauses WHERE workspace_id=$1`, w.ID)
	if !strings.HasPrefix(paused, "2026-12-03 21:00:00") {
		t.Fatalf("paused until %s, want 48 hours after the reply", paused)
	}
	// After the pause E1's window has passed: it is skipped, never sent late.
	e.run(t, day(4.1))
	if n := e.value(t, `SELECT count(*)::text FROM lifecycle_emails WHERE workspace_id=$1 AND email_key='E1'`, w.ID); n != "0" {
		t.Fatalf("E1 was sent late after the pause")
	}
}

func TestE3OnlyDrafts(t *testing.T) {
	testE3OnlyDrafts(t, `INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,state,phase,options,status,started_at,finished_at)
		VALUES($1,'import','freshdesk','help.freshdesk.com','freshdesk:account:1','finished','full','{}'::jsonb,'OK',$2,$2)`)
}

// An import kept in sync with Freshdesk (#98) is done once its full pass ended, though it goes on syncing.
func TestE3OnlyDraftsAfterAnImportKeptInSync(t *testing.T) {
	testE3OnlyDrafts(t, `INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,state,phase,options,status,started_at,full_pass_finished_at,report)
		VALUES($1,'import','freshdesk','help.freshdesk.com','freshdesk:account:1','syncing','sync','{"keep_in_sync":true}'::jsonb,'OK',$2,$2,'{}')`)
}

func testE3OnlyDrafts(t *testing.T, insertImport string) {
	e := newEnv(t)
	w := e.workspace(t, "Help Desk")
	e.exec(t, insertImport, w.ID, day(0.2))
	collection := e.value(t, `INSERT INTO kb_collections(workspace_id,name,slug) VALUES($1,'General','general') RETURNING id::text`, w.ID)
	for i, a := range []struct{ title, slug, body string }{
		{"Refunds", "refunds", "Refunds take five working days. See https://help.freshdesk.com/support/solutions/articles/123-shipping-times for delivery."},
		{"Shipping times", "shipping-times", strings.Repeat("We ship within two days of your order. ", 4)},
		{"Refunds", "refunds-2", strings.Repeat("A second article about refunds that nobody merged. ", 3)},
		{"Contact us", "contact", "Write to us."},
		{"Private notes", "private", "Never published."},
		{"Team only", "team-only", "Kept for the team: readers never see it."},
	} {
		status, published, visibility := "published", any(day(0.3)), "everyone"
		switch i {
		case 4:
			status, published = "draft", nil
		case 5:
			visibility = "agents"
		}
		e.exec(t, `INSERT INTO kb_articles(workspace_id,collection_id,number,title,slug,body_md,status,published_at,visibility) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			w.ID, collection, i+1, a.title, a.slug, a.body, status, published, visibility)
	}
	for _, now := range []time.Time{day(4), day(4.5), day(5), day(6)} {
		for _, key := range e.run(t, now) {
			if key == "E3" {
				t.Fatalf("E3 was sent by itself at %s", now)
			}
		}
	}
	drafts, err := e.service.Emails(context.Background(), "drafted", "", 50)
	if err != nil || len(drafts) != 1 || drafts[0].Key != "E3" {
		t.Fatalf("drafts = %+v (%v), want E3", drafts, err)
	}
	body := *drafts[0].Body
	for _, want := range []string{
		"I ran a check on its 4 articles. Three things your readers can see today:",
		`1. "Refunds" links to https://help.freshdesk.com/support/solutions/articles/123-shipping-times, which no longer exists. The closest live page is "Shipping times".`,
		`2. Two articles are both called "Refunds"`,
		`3. "Contact us" is almost empty`,
		"utm_content=E3", "You approve every change; nothing is published without you.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("E3 draft lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Private notes") || strings.Contains(body, "Team only") {
		t.Error("E3 read an article readers cannot see")
	}
	before := len(e.mailer.all())
	sent, err := e.service.SendDraft(context.Background(), w.ID, "E3", "", "Hi Ada,\n\nEdited by Chinh.\n")
	if err != nil || sent.Status != "sent" || sent.SentAt == nil {
		t.Fatalf("send the draft = %+v, %v", sent, err)
	}
	if got := len(e.mailer.all()) - before; got != 1 || !strings.Contains(e.last(t).Body, "Edited by Chinh.") || e.last(t).Subject != *drafts[0].Subject {
		t.Fatalf("sent %d, last = %+v", got, e.last(t))
	}
	if _, err := e.service.SendDraft(context.Background(), w.ID, "E3", "", ""); !errors.Is(err, lifecycle.ErrNotDrafted) {
		t.Fatalf("second send = %v, want ErrNotDrafted", err)
	}
	if _, err := e.service.Discard(context.Background(), w.ID, "E3"); !errors.Is(err, lifecycle.ErrNotDrafted) {
		t.Fatalf("discard after send = %v, want ErrNotDrafted", err)
	}
}

func TestE3NeedsFindingsAndCanBeDiscarded(t *testing.T) {
	e := newEnv(t)
	w := e.workspace(t, "Clean Desk")
	e.exec(t, `INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,state,phase,options,status,started_at,finished_at)
		VALUES($1,'import','freshdesk','clean.freshdesk.com','freshdesk:account:1','finished','full','{}'::jsonb,'OK',$2,$2)`, w.ID, day(0.2))
	collection := e.value(t, `INSERT INTO kb_collections(workspace_id,name,slug) VALUES($1,'General','general') RETURNING id::text`, w.ID)
	e.exec(t, `INSERT INTO kb_articles(workspace_id,collection_id,number,title,slug,body_md,status,published_at) VALUES($1,$2,1,'Fine','fine',$3,'published',$4)`,
		w.ID, collection, strings.Repeat("A good long answer. ", 10), day(0.3))
	e.run(t, day(4))
	if drafts, _ := e.service.Emails(context.Background(), "drafted", w.ID, 50); len(drafts) != 0 {
		t.Fatalf("a clean help center got a draft: %+v", drafts)
	}
	e.exec(t, `INSERT INTO kb_articles(workspace_id,collection_id,number,title,slug,body_md,status,published_at) VALUES($1,$2,2,'Empty','empty','Soon.','published',$3)`,
		w.ID, collection, day(0.3))
	e.run(t, day(4.2))
	drafts, _ := e.service.Emails(context.Background(), "drafted", w.ID, 50)
	if len(drafts) != 1 || !strings.Contains(*drafts[0].Body, "One thing your readers can see today") {
		t.Fatalf("drafts = %+v", drafts)
	}
	discarded, err := e.service.Discard(context.Background(), w.ID, "E3")
	if err != nil || discarded.Status != "discarded" {
		t.Fatalf("discard = %+v %v", discarded, err)
	}
	e.run(t, day(4.4))
	if drafts, _ := e.service.Emails(context.Background(), "drafted", w.ID, 50); len(drafts) != 0 {
		t.Fatal("a discarded E3 was drafted again")
	}
}

func TestLifecycleHeaders(t *testing.T) {
	e := newEnv(t)
	e.workspace(t, "Header Desk")
	sentAt := map[string]time.Time{"E0": day(0.1), "E4": day(5), "E7": day(12), "E8": day(14), "E9": day(21)}
	for _, key := range []string{"E0", "E4", "E7", "E8", "E9"} {
		got := e.run(t, sentAt[key])
		if len(got) != 1 || got[0] != key {
			t.Fatalf("at %s = %v, want %s", sentAt[key], got, key)
		}
		message := e.last(t)
		if message.From != `"Chinh" <chinh@colliedesk.example>` || !strings.Contains(message.ReplyTo, "<chinh@replies.colliedesk.example>") {
			t.Errorf("%s from %q reply-to %q", key, message.From, message.ReplyTo)
		}
		if !strings.HasPrefix(message.ContentType, "text/plain") {
			t.Errorf("%s content type %q", key, message.ContentType)
		}
		wantUnsubscribe := key == "E4" || key == "E8" || key == "E9"
		if (message.Unsubscribe != "") != wantUnsubscribe {
			t.Errorf("%s List-Unsubscribe = %q, want one: %v", key, message.Unsubscribe, wantUnsubscribe)
		}
		if wantUnsubscribe && message.Unsubscribe != "<https://app.colliedesk.example/settings/account#trial-emails>" {
			t.Errorf("%s List-Unsubscribe = %q", key, message.Unsubscribe)
		}
	}
}

func TestLinksCarryUTMContent(t *testing.T) {
	e := newEnv(t)
	w := e.workspace(t, "Link Desk")
	e.answer(t, w, `current_tool='freshdesk'`)
	e.run(t, day(0.1))
	body := e.last(t).Body
	for _, want := range []string{"https://app.colliedesk.example/setup/email?utm_source=lifecycle&utm_content=E0", "https://app.colliedesk.example/setup/import?utm_source=lifecycle&utm_content=E0"} {
		if !strings.Contains(body, want) {
			t.Errorf("E0 lacks %q:\n%s", want, body)
		}
	}
	e.run(t, day(12))
	if body := e.last(t).Body; !strings.Contains(body, "https://colliedesk.com/docs/export?utm_source=lifecycle&utm_content=E7") {
		t.Errorf("E7 export link:\n%s", body)
	}
}

// Only sign-ups from the upgrade that added the sequence on get its emails and step events, so a deploy never
// writes in the middle of an older trial; lifecycle.since moves that moment either way.
func TestSequenceStartsAtItsCutoff(t *testing.T) {
	e := newEnv(t)
	before := e.workspace(t, "Before Desk")
	after := e.workspace(t, "After Desk")
	e.exec(t, `UPDATE workspaces SET created_at=$2 WHERE id=$1`, before.ID, signedUp.Add(-time.Minute))
	e.exec(t, `UPDATE lifecycle_start SET since=$1`, signedUp)
	e.now = day(0.1)
	if got := e.run(t, day(0.1)); len(got) != 1 || e.mailer.all()[0].To != after.Admin {
		t.Fatalf("sent %v, want E0 for the sign-up at the cutoff only", got)
	}
	if _, err := e.service.TrackSteps(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.exec(t, `INSERT INTO tags(workspace_id,name) VALUES($1,'billing')`, before.ID)
	if _, err := e.service.TrackSteps(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, event := range e.funnel.events {
		if event.Workspace == before.ID {
			t.Fatalf("a step event for a sign-up before the cutoff: %+v", event)
		}
	}
	// An operator who sets lifecycle.since earlier takes the older sign-up in.
	earlier := signedUp.Add(-time.Hour)
	moved := lifecycle.New(lifecycle.Config{DB: e.db, Mailer: e.mailer, From: "Chinh <chinh@colliedesk.example>", Origin: "https://app.colliedesk.example",
		Since: &earlier, Now: func() time.Time { return day(0.2) }})
	if _, err := moved.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if all := e.mailer.all(); len(all) != 2 || all[1].To != before.Admin {
		t.Fatalf("with lifecycle.since earlier: %d emails, want E0 for the older sign-up too", len(all))
	}
}

// Dates in the emails are the workspace's own: a trial that ends at 20:00 UTC ends the next day in Ho Chi
// Minh City.
func TestLifecycleDatesAreInTheWorkspaceTimezone(t *testing.T) {
	e := newEnv(t)
	w := e.workspace(t, "Saigon Desk")
	e.exec(t, `UPDATE workspaces SET timezone='Asia/Ho_Chi_Minh', trial_ends_at=$2 WHERE id=$1`, w.ID, at("2026-12-14T20:00:00Z"))
	e.run(t, day(0.1))
	if body := e.last(t).Body; !strings.Contains(body, "the trial runs until December 15.") {
		t.Fatalf("E0 trial end:\n%s", body)
	}
	e.run(t, at("2026-12-12T20:00:00Z"))
	if subject := e.last(t).Subject; subject != "Your trial ends on December 15" {
		t.Fatalf("E7 subject = %q", subject)
	}
}

// E3 is never drafted for a workspace that paid or a recipient who turned the emails off, and a draft made
// before cannot be sent then: it stays a draft to discard.
func TestE3FollowsThePaidAndUnsubscribedRules(t *testing.T) {
	for _, c := range []struct {
		name string
		set  string
	}{{"paid", `INSERT INTO workspace_events(workspace_id,kind,at,source) SELECT $1,'paid',$2,'app'`}, {"unsubscribed", `UPDATE agents SET trial_emails_off=true WHERE workspace_id=$1 AND $2::timestamptz IS NOT NULL`}} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			w := e.workspace(t, "Rule Desk")
			e.exec(t, `INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,state,phase,options,status,started_at,finished_at)
				VALUES($1,'import','freshdesk','r.freshdesk.com','freshdesk:account:1','finished','full','{}'::jsonb,'OK',$2,$2)`, w.ID, day(0.2))
			collection := e.value(t, `INSERT INTO kb_collections(workspace_id,name,slug) VALUES($1,'General','general') RETURNING id::text`, w.ID)
			e.exec(t, `INSERT INTO kb_articles(workspace_id,collection_id,number,title,slug,body_md,status,published_at) VALUES($1,$2,1,'Empty','empty','Soon.','published',$3)`,
				w.ID, collection, day(0.3))
			e.exec(t, c.set, w.ID, day(0.5))
			e.run(t, day(4))
			if drafts, _ := e.service.Emails(context.Background(), "drafted", w.ID, 50); len(drafts) != 0 {
				t.Fatalf("drafted for a %s workspace: %+v", c.name, drafts)
			}
			e.exec(t, `INSERT INTO lifecycle_emails(workspace_id,email_key,status,agent_id,subject,body,created_at,updated_at)
				SELECT $1,'E3','drafted',id,'s','b',now(),now() FROM agents WHERE workspace_id=$1 AND email=$2`, w.ID, w.Admin)
			if _, err := e.service.SendDraft(context.Background(), w.ID, "E3", "", ""); !errors.Is(err, lifecycle.ErrNotSendable) {
				t.Fatalf("send a %s workspace's draft = %v, want ErrNotSendable", c.name, err)
			}
			if got := e.value(t, `SELECT status FROM lifecycle_emails WHERE workspace_id=$1 AND email_key='E3'`, w.ID); got != "drafted" {
				t.Fatalf("status after the refusal = %s, want drafted", got)
			}
		})
	}
}

// A claim left by a server that stopped between claiming and settling does not hold the workspace back: a
// pass after it is stale sends what is due, and a draft left claimed can be sent again (adr #242).
func TestAStaleClaimDoesNotBlockTheWorkspace(t *testing.T) {
	e := newEnv(t)
	w := e.workspace(t, "Stale Desk")
	e.exec(t, `INSERT INTO lifecycle_emails(workspace_id,email_key,status,created_at,updated_at) VALUES($1,'E1','claimed',$2,$2)`, w.ID, day(0.05))
	e.exec(t, `INSERT INTO lifecycle_emails(workspace_id,email_key,status,agent_id,subject,body,created_at,updated_at)
		SELECT $1,'E3','claimed',id,'s','Hi,\n\nDraft.\n',$2,$2 FROM agents WHERE workspace_id=$1 AND email=$3`, w.ID, day(0.05), w.Admin)
	if got := e.run(t, day(0.1)); len(got) != 1 || got[0] != "E0" {
		t.Fatalf("after a claim an hour old = %v, want E0", got)
	}
	if got := e.value(t, `SELECT status FROM lifecycle_emails WHERE workspace_id=$1 AND email_key='E3'`, w.ID); got != "drafted" {
		t.Fatalf("a draft left claimed = %s, want drafted again", got)
	}
	if got := e.value(t, `SELECT count(*)::text FROM lifecycle_emails WHERE workspace_id=$1 AND email_key='E1'`, w.ID); got != "0" {
		t.Fatalf("the stale claim of E1 is kept: %s rows", got)
	}
}
