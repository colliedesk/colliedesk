package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// countsView is what the theme answers about the article counts.
type countsView struct {
	ShowArticleCounts bool  `json:"show_article_counts"`
	ContentVersion    int64 `json:"content_version"`
}

// storedCounts is the primary help center's show_article_counts column: nil while nobody set it.
func storedCounts(t *testing.T, pool *pgxpool.Pool, workspaceSlug string) *bool {
	t.Helper()
	var on *bool
	if err := pool.QueryRow(context.Background(), `SELECT h.show_article_counts FROM help_centers h JOIN workspaces w ON w.id=h.workspace_id
		WHERE w.slug=$1 AND h.primary_help_center`, workspaceSlug).Scan(&on); err != nil {
		t.Fatal(err)
	}
	return on
}

// The counts are off by default, turned on by true, kept by a save that leaves them out and turned off
// by null or false. A save of false while nobody set them (a form sending back a box it did not touch)
// leaves the column unset, so an import can still turn them on; an agent cannot change them.
func TestHelpCenterArticleCountsAreSavedKeptWhenLeftOutAndOffByNull(t *testing.T) {
	api, service, pool, _ := testAPIWithStorage(t)
	admin := createSession(t, api, service, "Counts Desk", "admin@counts.example.com")
	enableHelpCenter(t, api, admin, "Counts help", true)
	slug := workspaceSlug(t, api, admin)
	var got countsView
	kbCall(t, api, http.MethodGet, themePath, nil, admin, http.StatusOK, &got)
	if got.ShowArticleCounts {
		t.Fatalf("default theme = %+v", got)
	}
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "show_article_counts": false}, admin, http.StatusOK, &got)
	if got.ShowArticleCounts || storedCounts(t, pool, slug) != nil {
		t.Fatalf("false on an unset box = %+v, stored %v", got, storedCounts(t, pool, slug))
	}
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "show_article_counts": true}, admin, http.StatusOK, &got)
	if !got.ShowArticleCounts {
		t.Fatalf("true = %+v", got)
	}
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "logo_alt": "Acme"}, admin, http.StatusOK, &got)
	if !got.ShowArticleCounts {
		t.Fatalf("a save without the field turned it off: %+v", got)
	}
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "show_article_counts": nil}, admin, http.StatusOK, &got)
	if on := storedCounts(t, pool, slug); got.ShowArticleCounts || on == nil || *on {
		t.Fatalf("null = %+v, stored %v", got, on)
	}
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "show_article_counts": true}, admin, http.StatusOK, nil)
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "show_article_counts": false}, admin, http.StatusOK, &got)
	if on := storedCounts(t, pool, slug); got.ShowArticleCounts || on == nil || *on {
		t.Fatalf("false = %+v, stored %v", got, on)
	}

	agent := agentSession(t, api, admin, "agent@counts.example.com")
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "show_article_counts": true}, agent, http.StatusForbidden, nil)
	if on := storedCounts(t, pool, slug); on == nil || *on {
		t.Fatalf("an agent changed the counts: %v", on)
	}
}

// Another help center of the workspace has its own setting; another workspace reads and changes none.
func TestHelpCenterArticleCountsBelongToTheirHelpCenterAndWorkspace(t *testing.T) {
	api, service, _, _ := testAPIWithStorage(t)
	alpha := createSession(t, api, service, "Counts Alpha", "admin@counts-alpha.example.com")
	beta := createSession(t, api, service, "Counts Beta", "admin@counts-beta.example.com")
	enableHelpCenter(t, api, alpha, "Alpha help", true)
	second := createHelpCenter(t, api, alpha, "Hardware", "hardware")
	kbCall(t, api, http.MethodPut, themePath+"?help_center_id="+second.ID, map[string]any{"custom_css": "", "show_article_counts": true}, alpha, http.StatusOK, nil)
	var primary, other countsView
	kbCall(t, api, http.MethodGet, themePath, nil, alpha, http.StatusOK, &primary)
	kbCall(t, api, http.MethodGet, themePath+"?help_center_id="+second.ID, nil, alpha, http.StatusOK, &other)
	if primary.ShowArticleCounts || !other.ShowArticleCounts {
		t.Fatalf("primary %+v, second %+v", primary, other)
	}
	kbCall(t, api, http.MethodGet, themePath+"?help_center_id="+second.ID, nil, beta, http.StatusNotFound, nil)
	kbCall(t, api, http.MethodPut, themePath+"?help_center_id="+second.ID, map[string]any{"custom_css": "", "show_article_counts": false}, beta, http.StatusNotFound, nil)
	kbCall(t, api, http.MethodPost, themePath+"/check?help_center_id="+second.ID, map[string]any{"show_article_counts": false}, beta, http.StatusNotFound, nil)
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "show_article_counts": true}, beta, http.StatusOK, nil)
	kbCall(t, api, http.MethodGet, themePath+"?help_center_id="+second.ID, nil, alpha, http.StatusOK, &other)
	kbCall(t, api, http.MethodGet, themePath, nil, alpha, http.StatusOK, &primary)
	if primary.ShowArticleCounts || !other.ShowArticleCounts {
		t.Fatalf("beta changed alpha's counts: primary %+v, second %+v", primary, other)
	}
}

// countsFixture is a help center with a topic and its section, a topic whose one article is also listed
// in the first, a draft, an article only the team sees, a French translation and a second help
// center with a topic of its own.
type countsFixture struct {
	api, site   http.Handler
	pool        *pgxpool.Pool
	admin, base string
	slug        string
}

func newCountsFixture(t *testing.T) countsFixture {
	t.Helper()
	api, service, pool, _ := testAPIWithStorage(t)
	f := countsFixture{api: api, site: helpCenterSite(api), pool: pool}
	f.admin = createSession(t, api, service, "Counts Site", "admin@counts-site.example.com")
	f.slug = workspaceSlug(t, api, f.admin)
	f.base = "/help/" + f.slug
	enableHelpCenter(t, api, f.admin, "Answers", true)
	kbCall(t, api, http.MethodPut, "/api/v1/help-center/languages", map[string]any{"languages": []map[string]any{{"locale": "fr", "visible": true}}}, f.admin, http.StatusOK, nil)
	billing := kbCollection(t, api, f.admin, map[string]any{"name": "Billing"})
	cards := kbCollection(t, api, f.admin, map[string]any{"name": "Cards", "parent_id": billing.ID})
	guides := kbCollection(t, api, f.admin, map[string]any{"name": "Guides"})
	drafts := kbCollection(t, api, f.admin, map[string]any{"name": "Drafts only"})
	// A topic with no article of its own, only a section.
	devices := kbCollection(t, api, f.admin, map[string]any{"name": "Devices"})
	phones := kbCollection(t, api, f.admin, map[string]any{"name": "Phones", "parent_id": devices.ID})
	kbArticle(t, api, f.admin, map[string]any{"collection_id": phones.ID, "title": "Pair a phone", "status": "published", "body_md": "Hold the button."})
	kbCall(t, api, http.MethodPut, "/api/v1/kb/collections/"+billing.ID+"/translations/fr", map[string]any{"name": "Facturation"}, f.admin, http.StatusOK, nil)
	pay := kbArticle(t, api, f.admin, map[string]any{"collection_id": billing.ID, "title": "Pay by card", "status": "published", "body_md": "Any card."})
	kbArticle(t, api, f.admin, map[string]any{"collection_id": billing.ID, "title": "Refunds", "status": "published", "body_md": "Five days."})
	kbArticle(t, api, f.admin, map[string]any{"collection_id": billing.ID, "title": "Unfinished", "body_md": "A draft."})
	team := kbArticle(t, api, f.admin, map[string]any{"collection_id": billing.ID, "title": "Team only", "status": "published", "visibility": "agents", "body_md": "Internal."})
	var teamOnly struct {
		Status              string `json:"status"`
		EffectiveVisibility string `json:"effective_visibility"`
	}
	kbCall(t, api, http.MethodGet, "/api/v1/kb/articles/"+team.ID, nil, f.admin, http.StatusOK, &teamOnly)
	if teamOnly.Status != "published" || teamOnly.EffectiveVisibility != "agents" {
		t.Fatalf("the team-only article is %+v", teamOnly)
	}
	kbArticle(t, api, f.admin, map[string]any{"collection_id": cards.ID, "title": "Visa", "status": "published", "body_md": "Visa works."})
	kbArticle(t, api, f.admin, map[string]any{"collection_id": guides.ID, "collection_ids": []string{guides.ID, billing.ID}, "title": "Start here", "status": "published", "body_md": "Begin."})
	kbArticle(t, api, f.admin, map[string]any{"collection_id": drafts.ID, "title": "Not yet", "body_md": "A draft."})
	kbCall(t, api, http.MethodPost, "/api/v1/kb/articles/"+pay.ID+"/translations", map[string]any{"locale": "fr", "title": "Payer par carte", "status": "published", "body_md": "Toute carte."},
		f.admin, http.StatusCreated, nil)
	hardware := createHelpCenter(t, api, f.admin, "Hardware", "hardware")
	cables := kbCollection(t, api, f.admin, map[string]any{"name": "Cables", "help_center_ids": []string{hardware.ID}})
	kbArticle(t, api, f.admin, map[string]any{"collection_id": cables.ID, "title": "USB", "status": "published", "body_md": "Plug it in."})
	kbCall(t, api, http.MethodPatch, "/api/v1/help-centers/"+hardware.ID, map[string]any{"enabled": true}, f.admin, http.StatusOK, nil)
	return f
}

// count is the markup of a number beside a topic or section, as a screen reader reads it.
func count(n int, label string) string {
	return fmt.Sprintf(` <span class="topic-count"><span aria-hidden="true">%d</span><span class="visually-hidden">%s</span></span>`, n, label)
}

// With the setting on, every home card shows its number of published articles (its own and its
// sections'), each section chip its own, and ends with View all N even when it lists them all; the
// Solutions page shows each topic's and section's own. Drafts, articles only the team sees, topics
// with nothing published and another help center's articles are not counted; a translation's page
// counts what is published in its language.
func TestHelpCenterShowsArticleCountsWhenTurnedOn(t *testing.T) {
	f := newCountsFixture(t)
	off := visit(f.site, f.base, "198.51.100.81")
	kbCall(t, f.api, http.MethodPut, themePath, map[string]any{"custom_css": "", "show_article_counts": true}, f.admin, http.StatusOK, nil)
	home := visit(f.site, f.base, "198.51.100.81")
	if home.Header().Get("ETag") == off.Header().Get("ETag") {
		t.Errorf("the ETag did not change with the setting")
	}
	// A browser holding the page without counts gets the page with them.
	if again := visit(f.site, f.base, "198.51.100.81", "If-None-Match", off.Header().Get("ETag")); again.Code != http.StatusOK {
		t.Errorf("If-None-Match of the old page = %d", again.Code)
	}
	wantPage(t, home, http.StatusOK, []string{
		fmt.Sprintf(`<h3 class="card-tab has-count"><a href="%s/c/billing" data-count="4">Billing</a>%s</h3>`, f.base, count(4, "4 articles")),
		fmt.Sprintf(`<li class="has-count"><a href="%s/c/billing/cards">Cards</a>%s</li>`, f.base, count(1, "1 article")),
		fmt.Sprintf(`<h3 class="card-tab has-count"><a href="%s/c/guides" data-count="1">Guides</a>%s</h3>`, f.base, count(1, "1 article")),
		fmt.Sprintf(`<a class="card-more" href="%s/c/guides" data-count="1">View all 1<span aria-hidden="true"> →</span></a>`, f.base),
		fmt.Sprintf(`<a class="card-more" href="%s/c/billing" data-count="4">View all 4<span aria-hidden="true"> →</span></a>`, f.base),
	}, []string{"Drafts only", "Cables", "Open Guides", "All 4 articles", "Team only"})
	solutions := visit(f.site, f.base+"/c/", "198.51.100.81")
	// Billing's own three are Pay by card, Refunds and Start here, listed in Billing as well as in Guides.
	if body := solutions.Body.String(); !strings.Contains(body[strings.Index(body, ">Billing</a>"):strings.Index(body, ">Cards</a>")], ">Start here</a>") {
		t.Errorf("Start here is not listed in Billing:\n%s", body)
	}
	wantPage(t, solutions, http.StatusOK, []string{
		fmt.Sprintf(`<h2 class="solutions-name has-count"><a href="%s/c/billing" data-count="3">Billing</a>%s</h2>`, f.base, count(3, "3 articles")),
		fmt.Sprintf(`<h3 class="solutions-name has-count"><a href="%s/c/billing/cards" data-count="1">Cards</a>%s</h3>`, f.base, count(1, "1 article")),
		fmt.Sprintf(`<h2 class="solutions-name has-count"><a href="%s/c/guides" data-count="1">Guides</a>%s</h2>`, f.base, count(1, "1 article")),
		// Devices holds no article of its own: no 0 beside it; its section shows its own.
		fmt.Sprintf(`<h2 class="solutions-name"><a href="%s/c/devices" data-count="0">Devices</a></h2>`, f.base),
		fmt.Sprintf(`<h3 class="solutions-name has-count"><a href="%s/c/devices/phones" data-count="1">Phones</a>%s</h3>`, f.base, count(1, "1 article")),
	}, []string{"Drafts only", "Cables", "View all", "Team only", "Unfinished"})
	// French: one article of Billing is published in French; the words are French.
	wantPage(t, visit(f.site, f.base+"/fr", "198.51.100.81"), http.StatusOK, []string{
		fmt.Sprintf(`data-count="1">Facturation</a>%s</h3>`, count(1, "1 article")), `>Voir tout (1)<span aria-hidden="true">`,
	}, []string{"Guides", "View all", "Team only"})
	// The second help center counts its own articles, with its own setting (off until set).
	hardware := f.base + "/hardware"
	wantPage(t, visit(f.site, hardware, "198.51.100.81"), http.StatusOK, []string{">Cables</a>"}, []string{"topic-count", "View all"})
	var centers struct {
		HelpCenters []helpCenterView `json:"help_centers"`
	}
	kbCall(t, f.api, http.MethodGet, "/api/v1/help-centers", nil, f.admin, http.StatusOK, &centers)
	for _, center := range centers.HelpCenters {
		if center.Handle == "hardware" {
			kbCall(t, f.api, http.MethodPut, themePath+"?help_center_id="+center.ID, map[string]any{"custom_css": "", "show_article_counts": true}, f.admin, http.StatusOK, nil)
		}
	}
	wantPage(t, visit(f.site, hardware, "198.51.100.81"), http.StatusOK, []string{fmt.Sprintf(`data-count="1">Cables</a>%s</h3>`, count(1, "1 article")), "View all 1"},
		[]string{"Billing", "Guides"})
}

// With the setting off (never set, saved false, or turned off again), the home and Solutions pages are
// the pages as they were before it existed: no number, no View all, the same bytes.
func TestHelpCenterPagesUnchangedWithArticleCountsOff(t *testing.T) {
	f := newCountsFixture(t)
	pages := []string{f.base, f.base + "/c/", f.base + "/fr"}
	render := func() []string {
		var bodies []string
		for _, path := range pages {
			response := visit(f.site, path, "198.51.100.82")
			if response.Code != http.StatusOK {
				t.Fatalf("GET %s = %d", path, response.Code)
			}
			bodies = append(bodies, response.Body.String())
		}
		return bodies
	}
	before := render()
	for index, body := range before {
		for _, unwanted := range []string{"topic-count", "has-count", "View all", "Voir tout (1)"} {
			if strings.Contains(body, unwanted) {
				t.Errorf("%s shows %q while the setting was never set", pages[index], unwanted)
			}
		}
	}
	// The cards end as before: Open X when every article is listed, All N articles when some are not.
	wantPage(t, visit(f.site, f.base, "198.51.100.82"), http.StatusOK, []string{">Open Guides<", ">All 4 articles<"}, nil)
	compare := func(when string) {
		t.Helper()
		for index, body := range render() {
			if body != before[index] {
				t.Errorf("%s %s differs from the page before the setting:\n%s\n---\n%s", pages[index], when, body, before[index])
			}
		}
	}
	kbCall(t, f.api, http.MethodPut, themePath, map[string]any{"custom_css": "", "show_article_counts": false}, f.admin, http.StatusOK, nil)
	compare("saved false")
	kbCall(t, f.api, http.MethodPut, themePath, map[string]any{"custom_css": "", "show_article_counts": true}, f.admin, http.StatusOK, nil)
	kbCall(t, f.api, http.MethodPut, themePath, map[string]any{"custom_css": "", "show_article_counts": false}, f.admin, http.StatusOK, nil)
	compare("turned off again")
}

// A preview shows the saved setting when the candidate leaves it out, and the candidate's when sent.
func TestHelpCenterThemePreviewShowsTheArticleCountsASaveWouldKeep(t *testing.T) {
	f := newCountsFixture(t)
	kbCall(t, f.api, http.MethodPut, themePath, map[string]any{"custom_css": "", "show_article_counts": true}, f.admin, http.StatusOK, nil)
	var preview struct {
		HTML string `json:"html"`
	}
	kbCall(t, f.api, http.MethodPost, themePath+"/preview", map[string]any{"page": "home", "theme": map[string]any{"logo_alt": "x"}}, f.admin, http.StatusOK, &preview)
	if !strings.Contains(preview.HTML, `class="topic-count"`) || !strings.Contains(preview.HTML, "View all 4") {
		t.Fatalf("preview without the field does not show the saved counts:\n%s", preview.HTML)
	}
	kbCall(t, f.api, http.MethodPost, themePath+"/preview", map[string]any{"page": "home", "theme": map[string]any{"show_article_counts": false}}, f.admin, http.StatusOK, &preview)
	if strings.Contains(preview.HTML, "topic-count") || strings.Contains(preview.HTML, "View all") {
		t.Fatalf("preview with false:\n%s", preview.HTML)
	}
	var checked struct {
		OK bool `json:"ok"`
	}
	kbCall(t, f.api, http.MethodPost, themePath+"/check", map[string]any{"show_article_counts": nil}, f.admin, http.StatusOK, &checked)
	if !checked.OK {
		t.Fatalf("check = %+v", checked)
	}
}

// The export carries the setting as stored: null while never set, then the saved value.
func TestExportCarriesTheArticleCounts(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Counts Export", "admin@counts-export.example.com")
	enableHelpCenter(t, api, admin, "Export help", true)
	export := func() map[string]any {
		response := request(t, api, http.MethodGet, "/api/v1/export", nil, admin, nil)
		if response.Code != http.StatusOK {
			t.Fatalf("export status=%d body=%s", response.Code, response.Body.String())
		}
		lines := ndjsonLines(t, unzip(t, response.Body.Bytes())["help-center.ndjson"])
		if len(lines) != 1 {
			t.Fatalf("help-center.ndjson = %v", lines)
		}
		return lines[0]
	}
	if value, ok := export()["show_article_counts"]; !ok || value != nil {
		t.Fatalf("a new help center exports show_article_counts=%v (present %v)", value, ok)
	}
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "show_article_counts": true}, admin, http.StatusOK, nil)
	if line := export(); line["show_article_counts"] != true {
		t.Fatalf("export = %v", line["show_article_counts"])
	}
}
