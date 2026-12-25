package freshdesk_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// hardwareAddress is the Hardware store's help center: /<handle> below the primary's address.
const hardwareAddress = helpCenterAddress + "/hardware-store"

// withPortalLinks is the two-portal account (twoPortals) whose articles and one canned response link
// items of both portals: article 101 (Getting started, on both portals) links Pair the printer (301,
// Hardware store only), Use the API (104, both) and the Hardware category; article 301 links Use the
// API and Read your invoice (106, Help desk only); the canned response links Use the API and Pair the
// printer.
func (e *importEnv) withPortalLinks() *importEnv {
	api := e.fake.api.URL
	e.withSolutions().withCanned()
	e.editSolutions(func(fixture map[string]any) {
		twoPortals(fixture)
		fixtureArticle(fixture, "11", 101)["description"] = `<p>See <a href="` + api + `/support/solutions/articles/301-pair-the-printer">pairing</a>,
<a href="` + api + `/support/solutions/articles/104">the API</a> and <a href="` + api + `/support/solutions/3">hardware</a>.</p>`
		fixtureArticle(fixture, "31", 301)["description"] = `<p>Then <a href="` + api + `/support/solutions/articles/104#tokens">the API</a>
and <a href="` + api + `/support/solutions/articles/106">your invoice</a>.</p>`
	})
	e.fake.cannedExtra = []map[string]any{{"id": 9170, "title": "Docs", "folder_id": 801, "attachments": []any{},
		"content": "See " + api + "/support/solutions/articles/104 and " + api + "/support/solutions/articles/301 please", "content_html": ""}}
	return e
}

// setHandleHelpCenter turns the help center of handle on or off.
func (e *importEnv) setHandleHelpCenter(t *testing.T, handle string, enabled bool) {
	t.Helper()
	tag, err := e.pool.Exec(context.Background(), `UPDATE help_centers SET enabled=$3 WHERE workspace_id=$1 AND handle=$2`, e.workspaceID, handle, enabled)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("set help center %s: %v (%d rows)", handle, err, tag.RowsAffected())
	}
}

// claimDomain claims hostname for the help center of handle, active or not yet verified.
func (e *importEnv) claimDomain(t *testing.T, handle, hostname string, active bool) {
	t.Helper()
	status := "pending"
	if active {
		status = "active"
	}
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO help_center_domains(workspace_id,help_center_id,hostname,token,claim,status,verified_at)
		SELECT $1, id, $3, md5($3), substr(md5('claim'||$3), 1, 24), $4, CASE WHEN $4='active' THEN now() END
		FROM help_centers WHERE workspace_id=$1 AND handle=$2`, e.workspaceID, handle, hostname, status); err != nil {
		t.Fatal(err)
	}
}

func (e *importEnv) setBody(t *testing.T, freshdeskID, body string) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), `UPDATE kb_articles SET body_md=$3 WHERE workspace_id=$1 AND source_meta->>'freshdesk_id'=$2`,
		e.workspaceID, freshdeskID, body); err != nil {
		t.Fatal(err)
	}
}

func leftReasons(links *freshdesk.LinksReport) map[string]string {
	left := map[string]string{}
	for _, link := range links.Left {
		left[link.Entity+" "+link.FreshdeskID+" "+link.URL] = link.Reason
	}
	return left
}

func reportedCenters(links *freshdesk.LinksReport) string {
	var parts []string
	for _, center := range links.HelpCenters {
		parts = append(parts, fmt.Sprintf("%s open=%t redirected=%d %s", center.Name, center.Open, center.Redirected, center.Address))
	}
	return strings.Join(parts, "; ")
}

// An item shown only on a portal's help center leads there, a link inside an article stays on the
// help center showing that article, and a portal help center still off leads nowhere until it is
// turned on and the import runs again.
func TestOldLinksLeadToTheHelpCenterOfTheItemsPortal(t *testing.T) {
	env := newImportEnv(t).withPortalLinks()
	env.setHelpCenter(t, true)
	api := env.fake.api.URL

	// The import makes the Hardware store's help center off: what only it shows leads nowhere yet,
	// and the report names it to turn on. Links to what the primary shows go there for now.
	first := env.linkRun(t)
	printer := env.articleNumber(t, "301")
	theAPI := env.articleNumber(t, "104")
	articles := env.kbArticles(t, env.workspaceID)
	if body := articles["101"].Body; !strings.Contains(body, "[pairing]("+api+"/support/solutions/articles/301-pair-the-printer)") {
		t.Fatalf("article 101 with the Hardware store off:\n%s", body)
	}
	left := leftReasons(first.Links)
	for _, url := range []string{api + "/support/solutions/articles/301-pair-the-printer", api + "/support/solutions/3"} {
		if left["kb_article 101 "+url] != freshdesk.LinkHelpCenterOff {
			t.Errorf("left %s = %q, want help_center_off (%v)", url, left["kb_article 101 "+url], left)
		}
	}
	if detail := strings.Join(first.Links.Detail, " "); !strings.Contains(detail, "turn on Hardware store, then run the import again") {
		t.Errorf("detail = %q", detail)
	}
	unmapped := map[string]string{}
	for _, address := range first.Links.OldAddresses.Unmapped {
		unmapped[address.Path] = address.Reason
	}
	for _, path := range []string{"/support/solutions/3", "/support/solutions/folders/31", "/support/solutions/articles/301"} {
		if unmapped[path] != freshdesk.LinkHelpCenterOff {
			t.Errorf("old address %s = %q, want help_center_off (%v)", path, unmapped[path], unmapped)
		}
	}
	if got := reportedCenters(first.Links); !strings.Contains(got, "Hardware store open=false redirected=0") {
		t.Errorf("help centers = %s", got)
	}

	if want := fmt.Sprintf("[the API](%s/a/%d-use-the-api#tokens)", helpCenterAddress, theAPI); !strings.Contains(articles["301"].Body, want) {
		t.Errorf("article 301 lacks %q while the Hardware store is off:\n%s", want, articles["301"].Body)
	}

	// Turned on, the next run writes them: each to the help center that shows the item, and a link
	// the first run wrote to the primary moves to the Hardware store, which shows the article holding it.
	env.setHandleHelpCenter(t, "hardware-store", true)
	second := env.linkRun(t)
	articles = env.kbArticles(t, env.workspaceID)
	for _, want := range []string{
		fmt.Sprintf("[pairing](%s/a/%d-pair-the-printer)", hardwareAddress, printer),
		// Use the API is on both: the link stays on the help center showing article 101, the primary first.
		fmt.Sprintf("[the API](%s/a/%d-use-the-api)", helpCenterAddress, theAPI),
		"[hardware](" + hardwareAddress + "/c/hardware)",
	} {
		if !strings.Contains(articles["101"].Body, want) {
			t.Errorf("article 101 lacks %q:\n%s", want, articles["101"].Body)
		}
	}
	// Article 301 is only on the Hardware store: Use the API stays there; Read your invoice is only on the primary.
	for _, want := range []string{
		fmt.Sprintf("[the API](%s/a/%d-use-the-api#tokens)", hardwareAddress, theAPI),
		fmt.Sprintf("[your invoice](%s/a/%d-read-your-invoice)", helpCenterAddress, env.articleNumber(t, "106")),
	} {
		if !strings.Contains(articles["301"].Body, want) {
			t.Errorf("article 301 lacks %q:\n%s", want, articles["301"].Body)
		}
	}
	// A saved reply has no help center of its own: the primary first.
	if reply := env.savedReplyBody(t, "General / Docs"); reply.Body != fmt.Sprintf("See %s/a/%d-use-the-api and %s/a/%d-pair-the-printer please",
		helpCenterAddress, theAPI, hardwareAddress, printer) {
		t.Errorf("saved reply = %q", reply.Body)
	}
	if len(second.Links.Left) != 0 || strings.Contains(strings.Join(second.Links.Detail, " "), "turn on") {
		t.Errorf("second run links: left %v detail %v", second.Links.Left, second.Links.Detail)
	}
	if second.Links.HelpCenter != helpCenterAddress {
		t.Errorf("help_center = %s", second.Links.HelpCenter)
	}
	// Category 3, folder 31 and article 301 lead to the Hardware store; with their /en/ and /es/ copies.
	if got, want := reportedCenters(second.Links), fmt.Sprintf("Acme Support open=true redirected=%d %s; Hardware store open=true redirected=9 %s",
		second.Links.OldAddresses.Redirected-9, helpCenterAddress, hardwareAddress); got != want {
		t.Errorf("help centers = %s, want %s", got, want)
	}
	// Only the empty Account category (4) and its folder lead nowhere, as on one help center.
	if got := fmt.Sprint(second.Links.OldAddresses.Unmapped); got != "[{/support/solutions/4 not_public} {/support/solutions/folders/41 not_public}]" {
		t.Errorf("unmapped = %s", got)
	}
	if markdown := second.Markdown(); !strings.Contains(markdown, "Hardware store (on): "+hardwareAddress+", 9 old address(es) redirect there") {
		t.Errorf("markdown:\n%s", markdown)
	}

	// The old address of a Hardware store article, below the Hardware store's address, redirects to the
	// address the link was written with.
	site := helpcenter.New(helpcenter.Config{Store: store.New(env.pool), Origin: testOrigin})
	request := httptest.NewRequest(http.MethodGet, hardwareAddress+"/support/solutions/articles/301-pair-the-printer", nil)
	response := httptest.NewRecorder()
	site.Wrap(http.NotFoundHandler()).ServeHTTP(response, request)
	if location := response.Header().Get("Location"); response.Code != http.StatusMovedPermanently || location != fmt.Sprintf("%s/a/%d-pair-the-printer", hardwareAddress, printer) {
		t.Errorf("old address: %d %s", response.Code, location)
	}

	// A rerun finds every link where it belongs and writes nothing.
	before := env.versions(t)
	again := env.linkRun(t)
	if env.versions(t) != before || again.Links.Rewritten != (freshdesk.LinkRewrites{}) || len(again.Links.Left) != 0 {
		t.Errorf("rerun: versions %s (before %s), links %+v", env.versions(t), before, again.Links)
	}

	// Turned off again, nothing moves back: a link stays on the help center of the article holding it.
	env.setHandleHelpCenter(t, "hardware-store", false)
	before = env.versions(t)
	if off := env.linkRun(t); off.Links.Rewritten != (freshdesk.LinkRewrites{}) || env.versions(t) != before {
		t.Errorf("rerun with the Hardware store off: %+v", off.Links.Rewritten)
	}
	articles = env.kbArticles(t, env.workspaceID)
	if want := fmt.Sprintf("[the API](%s/a/%d-use-the-api#tokens)", hardwareAddress, theAPI); !strings.Contains(articles["301"].Body, want) {
		t.Errorf("article 301 lacks %q with the Hardware store off again:\n%s", want, articles["301"].Body)
	}
	if want := fmt.Sprintf("[pairing](%s/a/%d-pair-the-printer)", hardwareAddress, printer); !strings.Contains(articles["101"].Body, want) {
		t.Errorf("article 101 lacks %q:\n%s", want, articles["101"].Body)
	}
}

// With the primary off, a portal help center with its own active custom domain still serves, so links
// to its items are written to that domain; one below the primary's address does not serve.
func TestWithThePrimaryOffAPortalHelpCenterServesOnlyOnItsOwnDomain(t *testing.T) {
	env := newImportEnv(t).withPortalLinks()
	env.setHelpCenter(t, false)
	env.linkRun(t)
	env.setHandleHelpCenter(t, "hardware-store", true)
	api := env.fake.api.URL

	report := env.linkRun(t)
	if body := env.kbArticles(t, env.workspaceID)["101"].Body; !strings.Contains(body, "[pairing]("+api+"/support/solutions/articles/301-pair-the-printer)") {
		t.Fatalf("written below an off primary:\n%s", body)
	}
	if reason := leftReasons(report.Links)["kb_article 101 "+api+"/support/solutions/articles/301-pair-the-printer"]; reason != freshdesk.LinkHelpCenterOff {
		t.Errorf("reason = %q", reason)
	}
	// The Hardware store is on: what it needs is the primary on, which the report says, not itself.
	if detail := strings.Join(report.Links.Detail, " "); strings.Contains(detail, "turn on Hardware store") || !strings.Contains(detail, "The primary help center is off") {
		t.Errorf("detail = %q", detail)
	}

	// A domain claimed but not verified yet does not serve either.
	env.claimDomain(t, "hardware-store", "printers.acme.example", false)
	report = env.linkRun(t)
	if reason := leftReasons(report.Links)["kb_article 101 "+api+"/support/solutions/articles/301-pair-the-printer"]; reason != freshdesk.LinkHelpCenterOff {
		t.Errorf("with a pending domain: reason = %q", reason)
	}
	if _, err := env.pool.Exec(context.Background(), `UPDATE help_center_domains SET status='active', verified_at=now() WHERE workspace_id=$1`, env.workspaceID); err != nil {
		t.Fatal(err)
	}
	report = env.linkRun(t)
	printer, theAPI := env.articleNumber(t, "301"), env.articleNumber(t, "104")
	articles := env.kbArticles(t, env.workspaceID)
	if want := fmt.Sprintf("[pairing](https://printers.acme.example/a/%d-pair-the-printer)", printer); !strings.Contains(articles["101"].Body, want) {
		t.Errorf("article 101 lacks %q:\n%s", want, articles["101"].Body)
	}
	// Use the API is on both; only the Hardware store serves.
	if want := fmt.Sprintf("[the API](https://printers.acme.example/a/%d-use-the-api)", theAPI); !strings.Contains(articles["101"].Body, want) {
		t.Errorf("article 101 lacks %q:\n%s", want, articles["101"].Body)
	}
	// Read your invoice is only on the off primary.
	if reason := leftReasons(report.Links)["kb_article 301 "+api+"/support/solutions/articles/106"]; reason != freshdesk.LinkHelpCenterOff {
		t.Errorf("invoice reason = %q (%v)", reason, report.Links.Left)
	}
	if detail := strings.Join(report.Links.Detail, " "); !strings.Contains(detail, "The primary help center is off") {
		t.Errorf("detail = %q", detail)
	}
}

// A link an earlier run wrote to a help center that does not show the article (before #769 every link
// went to the primary) is written again to the one that does, while the item is as the import left it.
// A link that still leads to its article, or names an article this import did not bring, is left alone.
func TestALinkAnEarlierRunWroteToTheWrongHelpCenterIsWrittenAgain(t *testing.T) {
	env := newImportEnv(t).withPortalLinks()
	env.setHelpCenter(t, true)
	env.linkRun(t)
	env.setHandleHelpCenter(t, "hardware-store", true)
	env.linkRun(t)
	printer, theAPI := env.articleNumber(t, "301"), env.articleNumber(t, "104")

	wrong := fmt.Sprintf("%s/a/%d-pair-the-printer", helpCenterAddress, printer)
	fine := fmt.Sprintf("%s/a/%d-use-the-api", helpCenterAddress, theAPI)
	unknown := helpCenterAddress + "/a/99999-someone-elses"
	env.setBody(t, "101", fmt.Sprintf("See [pairing](%s#step-2), [the API](%s), [elsewhere](%s) and `%s`.", wrong, fine, unknown, wrong))
	articles := env.kbArticles(t, env.workspaceID)
	edited := fmt.Sprintf("Edited: [pairing](%s).", wrong)
	env.editArticle(t, articles["105"].ID, edited)

	report := env.linkRun(t)
	if body, want := env.kbArticles(t, env.workspaceID)["101"].Body, fmt.Sprintf("See [pairing](%s/a/%d-pair-the-printer#step-2), [the API](%s), [elsewhere](%s) and `%s`.",
		hardwareAddress, printer, fine, unknown, wrong); body != want {
		t.Errorf("article 101 =\n%s\nwant\n%s", body, want)
	}
	if body := env.kbArticles(t, env.workspaceID)["105"].Body; body != edited {
		t.Errorf("edited article 105 changed:\n%s", body)
	}
	if reason := leftReasons(report.Links)["kb_article 105 "+wrong]; reason != freshdesk.LinkChangedInColliedesk {
		t.Errorf("article 105 left = %v", report.Links.Left)
	}
	for key := range leftReasons(report.Links) {
		if strings.Contains(key, "99999") {
			t.Errorf("a link to an article this import did not bring is listed: %s", key)
		}
	}
	if report.Links.Rewritten != (freshdesk.LinkRewrites{Articles: 1, Links: 1}) {
		t.Errorf("rewritten = %+v", report.Links.Rewritten)
	}

	// A rerun with nothing changed writes nothing.
	before := env.versions(t)
	if again := env.linkRun(t); again.Links.Rewritten != (freshdesk.LinkRewrites{}) || env.versions(t) != before {
		t.Errorf("rerun: %+v", again.Links)
	}

	// The Hardware store goes off: the written links to it stay (they are the addresses the articles have).
	env.setHandleHelpCenter(t, "hardware-store", false)
	before = env.versions(t)
	if again := env.linkRun(t); again.Links.Rewritten != (freshdesk.LinkRewrites{}) || env.versions(t) != before {
		t.Errorf("rerun with the Hardware store off: %+v", again.Links.Rewritten)
	}
}

// A link on a host claimed for a portal's help center (the old portal's custom domain, often) is this
// account's link too.
func TestALinkOnAHostClaimedForAPortalHelpCenterIsRewritten(t *testing.T) {
	env := newImportEnv(t).withPortalLinks()
	env.setHelpCenter(t, true)
	env.linkRun(t)
	env.setHandleHelpCenter(t, "hardware-store", true)
	env.claimDomain(t, "hardware-store", "help.printers.example", false)
	env.setBody(t, "101", "See [pairing](https://help.printers.example/support/solutions/articles/301).")
	env.linkRun(t)
	if body, want := env.kbArticles(t, env.workspaceID)["101"].Body, fmt.Sprintf("See [pairing](%s/a/%d-pair-the-printer).", hardwareAddress, env.articleNumber(t, "301")); body != want {
		t.Errorf("article 101 = %s, want %s", body, want)
	}
}

// Another workspace that imported the same account, with a help center of the same handle and articles
// of the same numbers, is never read nor written: its links stay in its articles and ours never lead there.
func TestPortalLinksNeverCrossToAnotherWorkspace(t *testing.T) {
	env := newImportEnv(t).withPortalLinks()
	ctx := context.Background()
	beta, _, err := env.auth.CreateWorkspace(ctx, "Beta Support", "admin@beta.example")
	if err != nil {
		t.Fatal(err)
	}
	betaRun := func(o *freshdesk.Options) { o.WorkspaceSlug, o.Origin = "beta-support", testOrigin }
	if _, err := env.run(t, ctx, betaRun); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `UPDATE help_centers SET enabled=true WHERE workspace_id=$1`, beta.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.run(t, ctx, betaRun); err != nil {
		t.Fatal(err)
	}
	betaBefore := env.kbArticles(t, beta.ID)

	env.setHelpCenter(t, true)
	env.linkRun(t)
	env.setHandleHelpCenter(t, "hardware-store", true)
	printer := env.articleNumber(t, "301")
	betaLink := fmt.Sprintf("%s/help/beta-support/a/%d-pair-the-printer", testOrigin, printer)
	env.setBody(t, "101", "See [beta]("+betaLink+").")
	report := env.linkRun(t)
	if body := env.kbArticles(t, env.workspaceID)["101"].Body; body != "See [beta]("+betaLink+")." {
		t.Errorf("a link to another workspace's help center changed: %s", body)
	}
	for _, center := range report.Links.HelpCenters {
		if !strings.HasPrefix(center.Address, helpCenterAddress) {
			t.Errorf("a help center of another workspace: %+v", center)
		}
	}
	for id, article := range env.kbArticles(t, beta.ID) {
		if article.Body != betaBefore[id].Body {
			t.Errorf("beta article %s changed:\n%s", id, article.Body)
		}
	}
	if body := env.kbArticles(t, beta.ID)["101"].Body; !strings.Contains(body, testOrigin+"/help/beta-support/hardware-store/a/") {
		t.Errorf("beta's own links lead elsewhere:\n%s", body)
	}
}

// On the hosted cloud a workspace on its trial serves on no custom domain until it is paid: links go to
// the address that serves now, /<handle> below the primary's, and with the primary off nothing serves.
func TestATrialWorkspaceOnTheCloudGetsNoLinkToACustomDomain(t *testing.T) {
	env := newImportEnv(t).withPortalLinks()
	cloud := func(o *freshdesk.Options) { env.linkOptions(o); o.Cloud = true }
	run := func() *freshdesk.Report {
		t.Helper()
		report, err := env.run(t, context.Background(), cloud)
		if err != nil {
			t.Fatal(err)
		}
		return report
	}
	env.setHelpCenter(t, false)
	run()
	env.setHandleHelpCenter(t, "hardware-store", true)
	env.claimDomain(t, "hardware-store", "printers.acme.example", true)
	api := env.fake.api.URL

	// The primary is off: on its trial the Hardware store's domain does not serve, so neither does it.
	report := run()
	if body := env.kbArticles(t, env.workspaceID)["101"].Body; !strings.Contains(body, "[pairing]("+api+"/support/solutions/articles/301-pair-the-printer)") {
		t.Fatalf("written to an address that does not serve:\n%s", body)
	}
	if reason := leftReasons(report.Links)["kb_article 101 "+api+"/support/solutions/articles/301-pair-the-printer"]; reason != freshdesk.LinkHelpCenterOff {
		t.Errorf("reason = %q", reason)
	}

	env.setHelpCenter(t, true)
	report = run()
	if want := fmt.Sprintf("[pairing](%s/a/%d-pair-the-printer)", hardwareAddress, env.articleNumber(t, "301")); !strings.Contains(env.kbArticles(t, env.workspaceID)["101"].Body, want) {
		t.Errorf("article 101 lacks %q:\n%s", want, env.kbArticles(t, env.workspaceID)["101"].Body)
	}
	if got := reportedCenters(report.Links); !strings.Contains(got, "Hardware store open=true redirected=9 "+hardwareAddress) {
		t.Errorf("help centers = %s", got)
	}
}

// A help center in the trash serves nothing and is no address of the workspace: an item only it shows
// leads nowhere, and it is not listed among the help centers links lead to.
func TestAHelpCenterInTheTrashIsNoPlaceLinksLeadTo(t *testing.T) {
	env := newImportEnv(t).withPortalLinks()
	env.setHelpCenter(t, true)
	env.linkRun(t)
	env.setHandleHelpCenter(t, "hardware-store", true)
	if _, err := env.pool.Exec(context.Background(), `UPDATE help_centers SET deleted_at=now() WHERE workspace_id=$1 AND handle='hardware-store'`, env.workspaceID); err != nil {
		t.Fatal(err)
	}
	report := env.linkRun(t)
	for _, center := range report.Links.HelpCenters {
		if strings.Contains(center.Address, "hardware-store") {
			t.Errorf("a help center in the trash is listed: %+v", center)
		}
	}
	unmapped := map[string]string{}
	for _, address := range report.Links.OldAddresses.Unmapped {
		unmapped[address.Path] = address.Reason
	}
	if reason := unmapped["/support/solutions/articles/301"]; reason != freshdesk.LinkNotPublic {
		t.Errorf("old address of an article only a help center in the trash shows: %q", reason)
	}
}

// A link that still works, in an article someone changed, is neither moved to the article's own help
// center nor listed: only an article as the import left it is the import's to change.
func TestAWorkingLinkInAChangedArticleIsNotListed(t *testing.T) {
	env := newImportEnv(t).withPortalLinks()
	env.setHelpCenter(t, true)
	env.linkRun(t)
	theAPI := env.articleNumber(t, "104")
	articles := env.kbArticles(t, env.workspaceID)
	// The first run wrote Use the API to the primary, the Hardware store being off; someone edits article 301.
	edited := articles["301"].Body + "\n\nEdited here."
	if !strings.Contains(edited, fmt.Sprintf("%s/a/%d-use-the-api#tokens", helpCenterAddress, theAPI)) {
		t.Fatalf("article 301 before the edit:\n%s", edited)
	}
	env.editArticle(t, articles["301"].ID, edited)
	env.setHandleHelpCenter(t, "hardware-store", true)
	report := env.linkRun(t)
	if body := env.kbArticles(t, env.workspaceID)["301"].Body; body != edited {
		t.Errorf("edited article 301 changed:\n%s", body)
	}
	for key, reason := range leftReasons(report.Links) {
		if strings.HasPrefix(key, "kb_article 301 ") {
			t.Errorf("listed %s: %s", key, reason)
		}
	}
}
