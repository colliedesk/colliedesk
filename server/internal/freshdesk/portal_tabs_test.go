package freshdesk_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
)

// portalHomeFixture is the shared fixture of the old portal's home page (default theme, Acme).
func portalHomeFixture(t *testing.T) string {
	t.Helper()
	page, err := os.ReadFile("testdata/portal-home.html")
	if err != nil {
		t.Fatal(err)
	}
	return string(page)
}

// renamedTabs is the fixture with the tabs a team renamed.
func renamedTabs(t *testing.T) string {
	page := portalHomeFixture(t)
	page = strings.Replace(page, `<a href="/support/home" class="active">Home</a>`, `<a href="/support/home" class="active">Start</a>`, 1)
	return strings.Replace(page, `<a href="/support/solutions" class="">Solutions</a>`, `<a href="/support/solutions" class="">Knowledge base</a>`, 1)
}

func (e *importEnv) tabLabels(t *testing.T) (home, solutions *string, version int64) {
	t.Helper()
	err := e.pool.QueryRow(context.Background(), `SELECT home_label, solutions_label, content_version FROM help_centers WHERE workspace_id=$1 AND primary_help_center`,
		e.workspaceID).Scan(&home, &solutions, &version)
	if err != nil {
		t.Fatalf("read labels: %v", err)
	}
	return home, solutions, version
}

// Freshdesk's own words are the help center's own, in any case: nothing is stored, so every language
// keeps its translation. Tickets is the request form's, listed once while the form is off.
func TestImportLeavesTheDefaultTabLabelsTranslated(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	env.fake.portalPage = strings.Replace(portalHomeFixture(t), `<a href="/support/solutions" class="">Solutions</a>`, `<a href="/support/solutions" class="">SOLUTIONS</a>`, 1)
	report := env.linkRun(t)
	section := report.PortalHome
	if section == nil || section.Status != freshdesk.StatusOK || section.Tabs == nil {
		t.Fatalf("portal home section = %+v", section)
	}
	if section.Tabs.Home != freshdesk.TabSameAsDefault || section.Tabs.Solutions != freshdesk.TabSameAsDefault || section.Tabs.HomeLabel != "" {
		t.Fatalf("tabs = %+v", section.Tabs)
	}
	if home, solutions, _ := env.tabLabels(t); home != nil || solutions != nil {
		t.Fatalf("labels stored: home=%v solutions=%v", home, solutions)
	}
	tickets := 0
	for _, link := range section.NotCopied {
		if strings.HasPrefix(link.URL, "/support/tickets") && link.Label == "Tickets" {
			tickets++
			if !strings.Contains(link.Reason, "request form") {
				t.Errorf("reason = %q", link.Reason)
			}
		}
	}
	if tickets != 1 {
		t.Errorf("Tickets listed %d times in %+v", tickets, section.NotCopied)
	}
	// Every other page of the old portal the header links (sign in, sign up) is listed too; a link out
	// of the portal is not a tab and is not listed here.
	listed := map[string]string{}
	for _, link := range section.NotCopied {
		listed[link.URL] = link.Label + ": " + link.Reason
	}
	for address, want := range map[string]string{"/support/login": "Login: Colliedesk has no such page", "/support/signup": "Sign up: Colliedesk has no such page"} {
		if !strings.HasPrefix(listed[address], want) {
			t.Errorf("%s listed as %q, want %q…", address, listed[address], want)
		}
	}
	for _, address := range []string{"https://acme.example/pricing", "https://acme.example", "/support/home", "/support/solutions"} {
		if reason, ok := listed[address]; ok {
			t.Errorf("%s listed as not copied: %q", address, reason)
		}
	}
	// The Search Console section still reads the same page: one request for both.
	if report.SearchConsole == nil || report.SearchConsole.Google != freshdesk.TokenCarried || env.fake.count("/support/home") != 1 {
		t.Errorf("search console = %+v, home page read %d times", report.SearchConsole, env.fake.count("/support/home"))
	}
	for _, want := range []string{"## Old help center home page: OK", "- Home tab: its label is the help center's own word", "Tickets (/support/tickets): the help center's request form needs this server to send email"} {
		if !strings.Contains(report.Markdown(), want) {
			t.Errorf("markdown lacks %q:\n%s", want, report.Markdown())
		}
	}
}

// Renamed tabs are carried over, once; a rerun finds them set and changes nothing. A logo linking home,
// first in the header, is not the Home tab.
func TestImportCarriesTheOldPortalsTabLabels(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	env.fake.portalPage = strings.Replace(renamedTabs(t), `<a href="https://acme.example" class="logo">`, `<a href="/support/home" class="logo">`, 1)
	report := env.linkRun(t)
	section := report.PortalHome
	if section == nil || section.Tabs == nil || section.Tabs.Home != freshdesk.TabCarried || section.Tabs.Solutions != freshdesk.TabCarried ||
		section.Tabs.HomeLabel != "Start" || section.Tabs.SolutionsLabel != "Knowledge base" {
		t.Fatalf("section = %+v tabs = %+v", section, section.Tabs)
	}
	home, solutions, version := env.tabLabels(t)
	if home == nil || *home != "Start" || solutions == nil || *solutions != "Knowledge base" {
		t.Fatalf("labels: home=%v solutions=%v", home, solutions)
	}
	if markdown := report.Markdown(); !strings.Contains(markdown, `- Home tab: "Start" carried over to Brand (Knowledge base -> Settings -> Brand)`) {
		t.Errorf("markdown:\n%s", markdown)
	}
	again := env.linkRun(t).PortalHome
	if again == nil || again.Tabs.Home != freshdesk.TabAlreadySet || again.Tabs.Solutions != freshdesk.TabAlreadySet || again.Tabs.HomeLabel != "" {
		t.Fatalf("rerun tabs = %+v", again.Tabs)
	}
	if _, _, after := env.tabLabels(t); after != version {
		t.Errorf("rerun content_version %d, before %d", after, version)
	}
}

// A label the admin set is never replaced; a label the help center cannot hold is listed, not cut.
func TestImportKeepsATabLabelAlreadySetAndRefusesALongOne(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	if _, err := env.pool.Exec(context.Background(), `UPDATE help_centers SET home_label='Welcome' WHERE workspace_id=$1`, env.workspaceID); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("Knowledge ", 5)
	page := strings.Replace(renamedTabs(t), `>Knowledge base</a>`, `>`+long+`</a>`, 1)
	env.fake.portalPage = page
	section := env.linkRun(t).PortalHome
	if section == nil || section.Tabs.Home != freshdesk.TabAlreadySet || section.Tabs.Solutions != freshdesk.TabNotCopied {
		t.Fatalf("tabs = %+v", section.Tabs)
	}
	home, solutions, _ := env.tabLabels(t)
	if home == nil || *home != "Welcome" || solutions != nil {
		t.Fatalf("labels: home=%v solutions=%v", home, solutions)
	}
	found := false
	for _, link := range section.NotCopied {
		found = found || link.Reason == "label longer than 40 characters" && link.URL == "/support/solutions"
	}
	if !found {
		t.Errorf("not copied = %+v", section.NotCopied)
	}
}

// A portal that cannot be read leaves the import OK and the section UNVERIFIED; a dry run reads nothing.
func TestImportSaysWhenTheOldPortalsTabsCannotBeRead(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	report := env.linkRun(t)
	section := report.PortalHome
	if report.Status != freshdesk.StatusOK || section == nil || section.Status != freshdesk.StatusUnverified || section.Tabs != nil ||
		len(section.Detail) == 0 || !strings.Contains(section.Detail[0], "404") {
		t.Fatalf("status %s, section = %+v", report.Status, section)
	}
	if !strings.Contains(report.Markdown(), "## Old help center home page: UNVERIFIED") {
		t.Errorf("markdown:\n%s", report.Markdown())
	}

	dry := newImportEnv(t).withSolutions()
	dry.fake.portalPage = renamedTabs(t)
	got, err := dry.run(t, context.Background(), func(options *freshdesk.Options) { options.DryRun = true })
	if err != nil {
		t.Fatal(err)
	}
	if got.PortalHome != nil || dry.fake.count("/support/home") != 0 {
		t.Fatalf("dry run read the portal: %+v", got.PortalHome)
	}
}
