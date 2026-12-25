package freshdesk_test

import (
	"context"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
)

// requestForm reads the primary help center's request form channel of workspace: how many there are and
// whether one is on.
func (e *importEnv) requestForm(t *testing.T, workspace string) (channels int, on bool) {
	t.Helper()
	err := e.pool.QueryRow(context.Background(), `SELECT count(*), COALESCE(bool_or(c.enabled), false) FROM channels c
		JOIN help_centers h ON h.workspace_id=c.workspace_id AND h.id=c.help_center_id AND h.primary_help_center
		WHERE c.workspace_id=$1 AND c.type='help_center_request'`, workspace).Scan(&channels, &on)
	if err != nil {
		t.Fatalf("read request form: %v", err)
	}
	return channels, on
}

func (e *importEnv) setRequestForm(t *testing.T, on bool) {
	t.Helper()
	tag, err := e.pool.Exec(context.Background(), `UPDATE channels SET enabled=$2, disabled_at=CASE WHEN $2 THEN NULL ELSE now() END
		WHERE workspace_id=$1 AND type='help_center_request' AND deleted_at IS NULL`, e.workspaceID, on)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("set request form: %v (%d rows)", err, tag.RowsAffected())
	}
}

// requestFormRun imports with links pointed at the help center and the server able (or not) to send
// email.
func (e *importEnv) requestFormRun(t *testing.T, mail bool) *freshdesk.Report {
	t.Helper()
	report, err := e.run(t, context.Background(), func(options *freshdesk.Options) {
		e.linkOptions(options)
		options.SystemMail = mail
	})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	return report
}

// withTicketLinks makes article 101 link the old ticket form and the old ticket list.
func (e *importEnv) withTicketLinks() *importEnv {
	api := e.fake.api.URL
	e.withSolutions()
	e.editSolutions(func(fixture map[string]any) {
		fixtureArticle(fixture, "11", 101)["description"] = `<p>Still stuck? <a href="` + api + `/support/tickets/new">Submit a ticket</a>
or <a href="/en/support/tickets/42">see your ticket</a>.</p>`
	})
	return e
}

func ticketLinksListed(section *freshdesk.PortalHomeReport) map[string]string {
	listed := map[string]string{}
	for _, link := range section.NotCopied {
		if strings.Contains(link.URL, "/support/tickets") {
			listed[link.Label+" "+link.URL] = link.Reason
		}
	}
	return listed
}

// An old portal whose tab bar and footer link its ticket pages turns on the help center's request form,
// once: the old links are not listed (the help center's header links Submit a request and My requests),
// and an article's links to the old ticket form and ticket list point at the new pages. A re-run finds
// the form set and changes nothing; another workspace gets no form.
func TestImportTurnsOnTheRequestFormTheOldPortalHad(t *testing.T) {
	env := newImportEnv(t).withTicketLinks()
	env.setHelpCenter(t, true)
	other, _, err := env.auth.CreateWorkspace(context.Background(), "Other Team", "bob@old.example")
	if err != nil {
		t.Fatal(err)
	}
	env.fake.portalPage = portalHomeFixture(t)
	report := env.requestFormRun(t, true)
	section := report.PortalHome
	if section == nil || section.RequestForm == nil || section.RequestForm.State != freshdesk.PortalSettingTurnedOn {
		t.Fatalf("request form = %+v", section.RequestForm)
	}
	if !strings.Contains(section.RequestForm.Detail, `"Tickets", "Submit a ticket"`) {
		t.Errorf("detail = %q", section.RequestForm.Detail)
	}
	if channels, on := env.requestForm(t, env.workspaceID); channels != 1 || !on {
		t.Fatalf("request form channels=%d on=%v", channels, on)
	}
	if channels, _ := env.requestForm(t, other.ID); channels != 0 {
		t.Fatalf("another workspace got %d request form channels", channels)
	}
	if listed := ticketLinksListed(section); len(listed) != 0 {
		t.Errorf("ticket links listed as not copied: %v", listed)
	}
	markdown := report.Markdown()
	if !strings.Contains(markdown, "- Request form: turned on, as the old help center had a ticket form") || strings.Contains(markdown, "#290") {
		t.Errorf("markdown:\n%s", markdown)
	}
	body := env.kbArticles(t, env.workspaceID)["101"].Body
	for _, want := range []string{"[Submit a ticket](" + helpCenterAddress + "/requests/new)", "[see your ticket](" + helpCenterAddress + "/requests)"} {
		if !strings.Contains(body, want) {
			t.Errorf("article lacks %q:\n%s", want, body)
		}
	}
	for _, link := range report.Links.Left {
		if strings.Contains(link.URL, "/support/tickets") {
			t.Errorf("ticket link left: %+v", link)
		}
	}

	again := env.requestFormRun(t, true).PortalHome
	if again.RequestForm.State != freshdesk.PortalSettingAlreadySet || !strings.HasPrefix(again.RequestForm.Detail, "already on") {
		t.Fatalf("rerun request form = %+v", again.RequestForm)
	}
	if channels, on := env.requestForm(t, env.workspaceID); channels != 1 || !on {
		t.Fatalf("rerun request form channels=%d on=%v", channels, on)
	}
}

// A request form an admin turned off stays off on a re-run: the old ticket links are listed with how
// to turn it on.
func TestImportKeepsARequestFormTurnedOff(t *testing.T) {
	env := newImportEnv(t).withTicketLinks()
	env.setHelpCenter(t, true)
	env.fake.portalPage = portalHomeFixture(t)
	env.requestFormRun(t, true)
	env.setRequestForm(t, false)
	report := env.requestFormRun(t, true)
	section := report.PortalHome
	if section.RequestForm.State != freshdesk.PortalSettingAlreadySet || !strings.HasPrefix(section.RequestForm.Detail, "kept off") {
		t.Fatalf("request form = %+v", section.RequestForm)
	}
	if channels, on := env.requestForm(t, env.workspaceID); channels != 1 || on {
		t.Fatalf("request form channels=%d on=%v", channels, on)
	}
	listed := ticketLinksListed(section)
	for _, key := range []string{"Tickets /support/tickets", "Submit a ticket /support/tickets/new"} {
		if !strings.Contains(listed[key], "request form is off: turn on Customer requests") {
			t.Errorf("%s listed as %q (all: %v)", key, listed[key], listed)
		}
	}
	if len(listed) != 2 {
		t.Errorf("ticket links listed %d times: %v", len(listed), listed)
	}
}

// A server that cannot send email cannot confirm a request: the form is not turned on, the report says
// what to set, and the old links are listed with that reason.
func TestImportLeavesTheRequestFormOffWithoutEmail(t *testing.T) {
	env := newImportEnv(t).withTicketLinks()
	env.setHelpCenter(t, true)
	env.fake.portalPage = portalHomeFixture(t)
	report := env.requestFormRun(t, false)
	section := report.PortalHome
	if section.RequestForm.State != freshdesk.PortalSettingNeedsEmail || !strings.Contains(section.RequestForm.Detail, "MAIL_FROM_DOMAIN") {
		t.Fatalf("request form = %+v", section.RequestForm)
	}
	if channels, _ := env.requestForm(t, env.workspaceID); channels != 0 {
		t.Fatalf("request form channels=%d without email", channels)
	}
	for key, reason := range ticketLinksListed(section) {
		if !strings.Contains(reason, "needs this server to send email") {
			t.Errorf("%s listed as %q", key, reason)
		}
	}
	left := map[string]string{}
	for _, link := range report.Links.Left {
		left[link.URL] = link.Reason
	}
	if reason := left[env.fake.api.URL+"/support/tickets/new"]; reason != freshdesk.LinkRequestFormOff {
		t.Errorf("article's ticket form link left with %q (all: %v)", reason, left)
	}
	if !strings.Contains(report.Markdown(), "- Request form: not turned on") {
		t.Errorf("markdown:\n%s", report.Markdown())
	}
}

// An old portal that links no ticket page leaves the form off; one whose home page cannot be read says
// the form was not checked.
func TestImportLeavesTheRequestFormOffWhenTheOldPortalHadNone(t *testing.T) {
	none := newImportEnv(t).withSolutions()
	none.setHelpCenter(t, true)
	page := portalHomeFixture(t)
	page = strings.Replace(page, `<a href="/support/tickets" class="">Tickets</a>`, ``, 1)
	page = strings.Replace(page, `<a href="/support/tickets/new">Submit a ticket</a>`, ``, 1)
	none.fake.portalPage = page
	section := none.requestFormRun(t, true).PortalHome
	if section.RequestForm.State != freshdesk.PortalSettingNotShown {
		t.Fatalf("request form = %+v", section.RequestForm)
	}
	if channels, _ := none.requestForm(t, none.workspaceID); channels != 0 {
		t.Fatalf("request form channels=%d", channels)
	}

	unread := newImportEnv(t).withSolutions()
	unread.setHelpCenter(t, true)
	section = unread.requestFormRun(t, true).PortalHome
	if section.Status != freshdesk.StatusUnverified || section.RequestForm.State != freshdesk.PortalSettingUnverified {
		t.Fatalf("unread page: status %s request form = %+v", section.Status, section.RequestForm)
	}
	if channels, _ := unread.requestForm(t, unread.workspaceID); channels != 0 {
		t.Fatalf("request form channels=%d", channels)
	}
}
