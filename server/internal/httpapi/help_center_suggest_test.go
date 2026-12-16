package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/jackc/pgx/v5/pgxpool"
)

type suggestSegment struct {
	T string `json:"t"`
	M bool   `json:"m"`
}

type suggestItem struct {
	Title      []suggestSegment `json:"title"`
	URL        string           `json:"url"`
	Collection string           `json:"collection"`
	Excerpt    []suggestSegment `json:"excerpt"`
}

type suggestAnswer struct {
	Query   string        `json:"query"`
	Label   string        `json:"label"`
	Results []suggestItem `json:"results"`
}

func (i suggestItem) title() string {
	var out string
	for _, s := range i.Title {
		out += s.T
	}
	return out
}

func marked(segments []suggestSegment) []string {
	var out []string
	for _, s := range segments {
		if s.M {
			out = append(out, s.T)
		}
	}
	return out
}

// suggestions asks a help center for the list of words, as the search box's script does.
func suggestions(t *testing.T, site http.Handler, base, words, client string, header ...string) suggestAnswer {
	t.Helper()
	response := visit(site, base+"/search/suggest?q="+words, client, header...)
	if response.Code != http.StatusOK || !strings.HasPrefix(response.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("%s/search/suggest?q=%s: %d %q: %s", base, words, response.Code, response.Header().Get("Content-Type"), response.Body.String())
	}
	var answer suggestAnswer
	if err := json.Unmarshal(response.Body.Bytes(), &answer); err != nil {
		t.Fatalf("%v: %s", err, response.Body.String())
	}
	return answer
}

var resultTitle = regexp.MustCompile(`<a class="result-title" href="([^"]+)">(.*?)</a>`)
var anyTag = regexp.MustCompile(`</?mark>`)

// resultsPage is the titles the results page lists, marks removed and entities decoded.
func helpResultsPage(t *testing.T, site http.Handler, base, words, client string) (titles []string, page string) {
	t.Helper()
	response := visit(site, base+"/search?q="+words, client)
	wantPage(t, response, http.StatusOK, nil, nil)
	for _, match := range resultTitle.FindAllStringSubmatch(response.Body.String(), -1) {
		titles = append(titles, html.UnescapeString(anyTag.ReplaceAllString(match[2], "")))
	}
	return titles, response.Body.String()
}

type suggestDesk struct {
	api         http.Handler
	service     *auth.Service
	pool        *pgxpool.Pool
	site        http.Handler
	admin, slug string
	id          string
	base        string
	basics      kbCollectionView
	started     kbArticleView
}

func newSuggestDesk(t *testing.T, name, email string, config func(*httpapi.Config)) suggestDesk {
	t.Helper()
	api, service, pool, _ := testAPIWithConfig(t, config)
	return newSuggestDeskOn(t, api, service, pool, name, email)
}

func newSuggestDeskOn(t *testing.T, api http.Handler, service *auth.Service, pool *pgxpool.Pool, name, email string) suggestDesk {
	t.Helper()
	d := suggestDesk{api: api, service: service, pool: pool, site: helpCenterSite(api)}
	d.admin = createSession(t, api, service, name, email)
	d.slug = workspaceSlug(t, api, d.admin)
	d.base = "/help/" + d.slug
	if err := pool.QueryRow(context.Background(), `SELECT id FROM workspaces WHERE slug=$1`, d.slug).Scan(&d.id); err != nil {
		t.Fatal(err)
	}
	enableHelpCenter(t, api, d.admin, name, true)
	d.basics = kbCollection(t, api, d.admin, map[string]any{"name": "Basics"})
	d.started = kbArticle(t, api, d.admin, map[string]any{"collection_id": d.basics.ID, "title": "Getting started", "status": "published",
		"body_md": "Welcome. Getting started takes a minute."})
	return d
}

// Typing "gett" finds "Getting started" with its collection and its first line, the typed letters marked.
func TestSuggestionsFindAnArticleByTheStartOfAWord(t *testing.T) {
	d := newSuggestDesk(t, "Suggest Start", "admin@suggest-start.example.com", nil)
	answer := suggestions(t, d.site, d.base, "gett", "192.0.2.101")
	if len(answer.Results) != 1 || answer.Results[0].title() != "Getting started" || answer.Results[0].Collection != "Basics" {
		t.Fatalf("answer = %+v, want Getting started in Basics", answer)
	}
	if answer.Label != "1 result is available" || answer.Query != "gett" {
		t.Fatalf("label %q query %q", answer.Label, answer.Query)
	}
	if got := marked(answer.Results[0].Title); !slices.Equal(got, []string{"Gett"}) {
		t.Fatalf("marked in the title = %v, want [Gett]", got)
	}
	if got := marked(answer.Results[0].Excerpt); !slices.Equal(got, []string{"Gett"}) {
		t.Fatalf("marked in the excerpt = %v, want [Gett]", got)
	}
	// Inside a title word too, as the results page finds it; no match is an empty list, not an error.
	if got := suggestions(t, d.site, d.base, "ett", "192.0.2.101"); len(got.Results) != 1 || !slices.Equal(marked(got.Results[0].Title), []string{"ett"}) {
		t.Fatalf("ett = %+v", got)
	}
	for _, words := range []string{"g", "", "%20%20", "zzzz"} {
		if got := suggestions(t, d.site, d.base, words, "192.0.2.101"); len(got.Results) != 0 || got.Label != "No suggestions" {
			t.Fatalf("%q = %+v, want none", words, got)
		}
	}
}

// The list is the first eight of the results page for the same words, in the same order, whatever
// the language; twelve articles of one rank prove the order is the page's, not by chance.
func TestSuggestionsAreTheFirstEightOfTheResultsPageInEveryLanguage(t *testing.T) {
	d := newSuggestDesk(t, "Suggest Top", "admin@suggest-top.example.com", nil)
	kbCall(t, d.api, http.MethodPut, "/api/v1/help-center/languages", map[string]any{"languages": []map[string]any{{"locale": "fr", "visible": true}}}, d.admin, http.StatusOK, nil)
	for i := 1; i <= 12; i++ {
		article := kbArticle(t, d.api, d.admin, map[string]any{"collection_id": d.basics.ID, "title": fmt.Sprintf("Zebra guide %02d", i), "status": "published", "body_md": "All about zebra."})
		if i <= 10 {
			kbCall(t, d.api, http.MethodPost, "/api/v1/kb/articles/"+article.ID+"/translations", map[string]any{"locale": "fr", "title": fmt.Sprintf("Guide zèbre %02d", i),
				"status": "published", "body_md": "Tout sur le zèbre."}, d.admin, http.StatusCreated, nil)
		}
	}
	for _, c := range []struct{ base, words string }{{d.base, "zebra"}, {d.base + "/fr", "z%C3%A8bre"}, {d.base, "zebra%20guide"}} {
		list := suggestions(t, d.site, c.base, c.words, "192.0.2.102")
		titles, _ := helpResultsPage(t, d.site, c.base, c.words, "192.0.2.102")
		var got []string
		for _, item := range list.Results {
			got = append(got, item.title())
		}
		if len(titles) < 10 || len(got) != 8 || !slices.Equal(got, titles[:8]) {
			t.Errorf("%s ?q=%s: list %v, results page %v, want the first 8 of the page", c.base, c.words, got, titles)
		}
		if list.Label != "8 results are available" && c.base == d.base {
			t.Errorf("label = %q", list.Label)
		}
		for _, item := range list.Results {
			if !strings.HasPrefix(item.URL, c.base+"/a/") {
				t.Errorf("link %q is not below %s/a/", item.URL, c.base)
			}
		}
	}
	if fr := suggestions(t, d.site, d.base+"/fr", "zebra", "192.0.2.102"); len(fr.Results) != 0 || fr.Label != "Aucune suggestion" {
		t.Errorf("an English word in French = %+v, want none, in French words", fr)
	}
	if fr := suggestions(t, d.site, d.base+"/fr", "z%C3%A8bre", "192.0.2.102"); fr.Label != "8 résultats disponibles" {
		t.Errorf("French label = %q", fr.Label)
	}
}

// Nothing the results page would not show is ever in the list.
func TestSuggestionsNeverShowAgentOnlyDraftOrUnplacedArticles(t *testing.T) {
	d := newSuggestDesk(t, "Suggest Hidden", "admin@suggest-hidden.example.com", nil)
	kbCall(t, d.api, http.MethodPut, "/api/v1/help-center/languages", map[string]any{"languages": []map[string]any{{"locale": "fr", "visible": true}}}, d.admin, http.StatusOK, nil)
	staff := kbCollection(t, d.api, d.admin, map[string]any{"name": "Staff handbook", "visibility": "agents"})
	kbArticle(t, d.api, d.admin, map[string]any{"collection_id": staff.ID, "title": "Quokka staff rules", "status": "published", "body_md": "quokka"})
	kbArticle(t, d.api, d.admin, map[string]any{"collection_id": d.basics.ID, "title": "Quokka agents only", "status": "published", "visibility": "agents", "body_md": "quokka"})
	kbArticle(t, d.api, d.admin, map[string]any{"collection_id": d.basics.ID, "title": "Quokka draft", "body_md": "quokka"})
	trashed := kbArticle(t, d.api, d.admin, map[string]any{"collection_id": d.basics.ID, "title": "Quokka trashed", "status": "published", "body_md": "quokka"})
	kbCall(t, d.api, http.MethodDelete, "/api/v1/kb/articles/"+trashed.ID+"?updated_at="+trashed.UpdatedAt, nil, d.admin, http.StatusNoContent, nil)
	shown := kbArticle(t, d.api, d.admin, map[string]any{"collection_id": d.basics.ID, "title": "Quokka public", "status": "published", "body_md": "quokka"})
	kbCall(t, d.api, http.MethodPost, "/api/v1/kb/articles/"+shown.ID+"/translations", map[string]any{"locale": "fr", "title": "Quokka brouillon", "body_md": "quokka"}, d.admin, http.StatusCreated, nil)
	spare := createHelpCenter(t, d.api, d.admin, "Spare", "spare").ID
	other := kbCollection(t, d.api, d.admin, map[string]any{"name": "Spare shelf", "help_center_ids": []string{spare}})
	kbArticle(t, d.api, d.admin, map[string]any{"collection_id": other.ID, "title": "Quokka on the spare help center", "status": "published", "body_md": "quokka"})

	for _, c := range []struct {
		base string
		want []string
	}{{d.base, []string{"Quokka public"}}, {d.base + "/fr", nil}, {d.base + "/spare", []string{"Quokka on the spare help center"}}} {
		var got []string
		for _, item := range suggestions(t, d.site, c.base, "quokka", "192.0.2.103").Results {
			got = append(got, item.title())
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.base, got, c.want)
		}
		titles, _ := helpResultsPage(t, d.site, c.base, "quokka", "192.0.2.103")
		if !slices.Equal(titles, c.want) {
			t.Errorf("%s: results page %v differs from the list %v", c.base, titles, c.want)
		}
	}
}

// A hostile title or first line is text in the list and on the results page; only the words typed are marked.
func TestSuggestionsAndResultsShowHostileTextAsTextWithOnlyMatchesMarked(t *testing.T) {
	d := newSuggestDesk(t, "Suggest Hostile", "admin@suggest-hostile.example.com", nil)
	title := `<script>alert("x")</script> "><img src=x onerror=alert(1)> &lt;b&gt; Script tricks`
	kbArticle(t, d.api, d.admin, map[string]any{"collection_id": d.basics.ID, "title": title, "status": "published", "body_md": "<script>alert(2)</script> &amp; more script"})

	answer := suggestions(t, d.site, d.base, "script", "192.0.2.104")
	if len(answer.Results) != 1 || answer.Results[0].title() != title {
		t.Fatalf("answer = %+v, want the title as written", answer)
	}
	for _, mark := range append(marked(answer.Results[0].Title), marked(answer.Results[0].Excerpt)...) {
		if strings.ToLower(mark) != "script" {
			t.Errorf("marked %q, want only the typed word", mark)
		}
	}
	if len(marked(answer.Results[0].Title)) < 2 {
		t.Errorf("marked in the title = %v, want every script word", marked(answer.Results[0].Title))
	}
	titles, page := helpResultsPage(t, d.site, d.base, "script", "192.0.2.104")
	if !slices.Equal(titles, []string{title}) {
		t.Fatalf("results page title %v, want %q", titles, title)
	}
	for _, raw := range []string{"<script>alert", "<img src=x", "onerror=alert(1)>", "<b>"} {
		if strings.Contains(page, raw) {
			t.Errorf("results page holds %q as markup:\n%s", raw, page)
		}
	}
	if !strings.Contains(page, `&lt;<mark>script</mark>&gt;alert(&#34;x&#34;)&lt;/<mark>script</mark>&gt;`) {
		t.Errorf("results page does not mark just the word:\n%s", page)
	}
	if strings.Contains(page, "<script>") || strings.Count(page, "<script") != 2 { // the breadcrumbs' data and the search box's script
		t.Errorf("results page has a script element of the article's text: %d script elements", strings.Count(page, "<script"))
	}
}

// Another workspace's article, and another help center's, never reach the list, by slug or by host.
func TestSuggestionsAreNeverSharedAcrossWorkspacesOrHelpCenters(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, nil)
	a := newSuggestDeskOn(t, api, service, pool, "Suggest Alpha", "admin@suggest-alpha.example.com")
	b := newSuggestDeskOn(t, api, service, pool, "Suggest Bravo", "admin@suggest-bravo.example.com")
	kbArticle(t, b.api, b.admin, map[string]any{"collection_id": b.basics.ID, "title": "Getting started elsewhere", "status": "published", "body_md": "bravo only"})
	if got := suggestions(t, a.site, a.base, "gett", "192.0.2.105"); len(got.Results) != 1 || got.Results[0].title() != "Getting started" {
		t.Fatalf("alpha = %+v", got)
	}
	if got := suggestions(t, a.site, a.base, "bravo", "192.0.2.105"); len(got.Results) != 0 {
		t.Fatalf("alpha shows bravo's article: %+v", got)
	}
	if got := suggestions(t, b.site, b.base, "gett", "192.0.2.105"); len(got.Results) != 2 {
		t.Fatalf("bravo = %+v, want its two", got)
	}
	// The second help center of a workspace holds only what is placed on it, and the first only its own.
	spare := createHelpCenter(t, a.api, a.admin, "Spare", "spare").ID
	shelf := kbCollection(t, a.api, a.admin, map[string]any{"name": "Spare shelf", "help_center_ids": []string{spare}})
	kbArticle(t, a.api, a.admin, map[string]any{"collection_id": shelf.ID, "title": "Getting spare", "status": "published", "body_md": "x"})
	if got := suggestions(t, a.site, a.base+"/spare", "gett", "192.0.2.105"); len(got.Results) != 1 || got.Results[0].title() != "Getting spare" ||
		!strings.HasPrefix(got.Results[0].URL, a.base+"/spare/a/") {
		t.Fatalf("spare = %+v", got)
	}
	if got := suggestions(t, a.site, a.base, "spare", "192.0.2.105"); len(got.Results) != 0 {
		t.Fatalf("the first help center shows the spare's article: %+v", got)
	}
	// A help center that is off, and one that does not exist, are the help center's own 404.
	for _, path := range []string{"/help/nobody-here/search/suggest?q=gett", "/help/" + a.slug + "/nothere/search/suggest?q=gett"} {
		if response := visit(a.site, path, "192.0.2.105"); response.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", path, response.Code)
		}
	}
	enableHelpCenter(t, a.api, a.admin, "Suggest Alpha", false)
	if response := visit(a.site, a.base+"/search/suggest?q=gett", "192.0.2.105"); response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), "Getting") {
		t.Errorf("a help center that is off = %d", response.Code)
	}
}

func suggestCount(t *testing.T, pool *pgxpool.Pool, workspace string) int {
	t.Helper()
	count, _ := searchesOf(t, pool, workspace)
	return count
}

// The list writes nothing, however much is typed, and the same words give the same answer to a reader
// and a bot; a reader who opens an article from it counts one search, once; a bot, a prefetch, a HEAD,
// a signed-in team member, an expired token and a token of another workspace count none.
func TestSuggestionsWriteNothingAndTheOpenedLinkCountsOneSearch(t *testing.T) {
	var mu sync.Mutex
	now := time.Now()
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	api, service, pool, _ := testAPIWithConfig(t, func(config *httpapi.Config) { config.Now = clock })
	d := newSuggestDeskOn(t, api, service, pool, "Suggest Count", "admin@suggest-count.example.com")
	other := newSuggestDeskOn(t, api, service, pool, "Suggest Count B", "admin@suggest-count-b.example.com")

	reader := suggestions(t, d.site, d.base, "gett", "192.0.2.110", "User-Agent", browserAgent)
	bot := suggestions(t, d.site, d.base, "gett", "192.0.2.111", "User-Agent", "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)")
	for _, words := range []string{"g", "ge", "get", "gett", "getti"} {
		suggestions(t, d.site, d.base, words, "192.0.2.110", "User-Agent", browserAgent)
	}
	if got, want := fmt.Sprint(reader), fmt.Sprint(bot); got != want {
		t.Fatalf("the answer differs for a bot:\n%s\n%s", got, want)
	}
	if n := suggestCount(t, pool, d.id); n != 0 {
		t.Fatalf("%d searches kept after typing, want 0", n)
	}
	link := reader.Results[0].URL
	if !strings.Contains(link, d.base+"/a/") || !strings.Contains(link, "?sq=") {
		t.Fatalf("link %q carries no token", link)
	}
	page := d.base + "/a/" + fmt.Sprint(d.started.Number) + "-" + d.started.Slug

	for _, header := range [][]string{
		{"User-Agent", "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"},
		{"User-Agent", browserAgent, "Sec-Purpose", "prefetch"},
		{"User-Agent", browserAgent, "Cookie", "colliedesk_session=" + d.admin},
	} {
		if moved := visit(d.site, link, "192.0.2.112", header...); moved.Code != http.StatusFound || moved.Header().Get("Location") != page {
			t.Fatalf("open %v = %d to %q", header, moved.Code, moved.Header().Get("Location"))
		}
	}
	head := httptest.NewRequest(http.MethodHead, link, nil)
	head.RemoteAddr, head.Host = "192.0.2.112:1", testOriginHost
	head.Header.Set("User-Agent", browserAgent)
	serve(d.site, head)
	if n := suggestCount(t, pool, d.id); n != 0 {
		t.Fatalf("%d searches kept by a bot, a prefetch, the team or a HEAD, want 0", n)
	}

	// A forged token, the result link's own signature, and a token of another workspace count nothing.
	forged := strings.Replace(link, "?sq=", "?sq=x", 1)
	otherLink := suggestions(t, other.site, other.base, "gett", "192.0.2.113").Results[0].URL
	swapped := d.base + "/a/" + fmt.Sprint(d.started.Number) + "?sq=" + otherLink[strings.Index(otherLink, "?sq=")+4:]
	fromSearch := d.base + "/a/" + fmt.Sprint(d.started.Number) + "?sq=" + strings.TrimPrefix(d.searchLinkQuery(t), "s=")
	for _, bad := range []string{forged, swapped, fromSearch} {
		if moved := visit(d.site, bad, "192.0.2.114", "User-Agent", browserAgent); moved.Code != http.StatusFound {
			t.Fatalf("%s = %d", bad, moved.Code)
		}
	}
	if n := suggestCount(t, pool, d.id); n != 1 { // fromSearch's own search of its page is the one row
		t.Fatalf("%d searches after forged tokens, want only the results page's own", n)
	}
	before := suggestCount(t, pool, d.id)

	moved := visit(d.site, link, "192.0.2.114", "User-Agent", browserAgent)
	if moved.Code != http.StatusFound || moved.Header().Get("Location") != page || moved.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("open = %d to %q (%q), want 302 to %s with no-store", moved.Code, moved.Header().Get("Location"), moved.Header().Get("Cache-Control"), page)
	}
	count, opened := searchesOf(t, pool, d.id)
	if count != before+1 || len(opened) != 1 || opened[0] != d.started.ID {
		t.Fatalf("after the open: %d searches (%d before), opened %v, want one more, opened the article", count, before, opened)
	}
	var query string
	var results int
	if err := pool.QueryRow(context.Background(), `SELECT query, results FROM kb_searches WHERE opened_article_id IS NOT NULL AND workspace_id=$1`, d.id).Scan(&query, &results); err != nil ||
		query != "gett" || results != 1 {
		t.Fatalf("kept search = %q %d %v", query, results, err)
	}
	// The canonical address, reloaded, carries no token and counts nothing.
	wantPage(t, visit(d.site, page, "192.0.2.114", "User-Agent", browserAgent), http.StatusOK, []string{`rel="canonical"`}, []string{"?sq=", "?s="})
	if n := suggestCount(t, pool, d.id); n != count {
		t.Fatalf("a reload kept a search: %d, want %d", n, count)
	}

	// A token is good for an hour and the next; later it moves to the article and counts nothing.
	mu.Lock()
	now = now.Add(3 * time.Hour)
	mu.Unlock()
	if moved := visit(d.site, link, "192.0.2.115", "User-Agent", browserAgent); moved.Code != http.StatusFound {
		t.Fatalf("expired open = %d", moved.Code)
	}
	if n := suggestCount(t, pool, d.id); n != count {
		t.Fatalf("an expired token kept a search: %d, want %d", n, count)
	}
	if fresh := suggestions(t, d.site, d.base, "gett", "192.0.2.115"); fresh.Results[0].URL == link {
		t.Fatalf("a new hour gives the same token")
	}
}

// searchLinkQuery is the "s=..." a result link of this desk carries.
func (d suggestDesk) searchLinkQuery(t *testing.T) string {
	t.Helper()
	response := visit(d.site, d.base+"/search?q=gett", "192.0.2.116", "User-Agent", browserAgent)
	match := regexp.MustCompile(`href="[^"]+\?(s=[^"]+)"`).FindStringSubmatch(response.Body.String())
	if match == nil {
		t.Fatalf("no result link with a search in %s", response.Body.String())
	}
	return match[1]
}

// The list is cached like the pages (ETag, 304 before any search runs) and has a limit of its own, per
// address, besides the pages'; a 429 tells how long to wait, and the pages and the results still work.
func TestSuggestionsAnswer304AndCountAgainstTheirLimiter(t *testing.T) {
	d := newSuggestDesk(t, "Suggest Limit", "admin@suggest-limit.example.com", nil)
	first := visit(d.site, d.base+"/search/suggest?q=gett", "192.0.2.120")
	etag := first.Header().Get("ETag")
	if first.Code != http.StatusOK || etag == "" || first.Header().Get("Cache-Control") != "public, max-age=0, must-revalidate" {
		t.Fatalf("first = %d ETag %q Cache-Control %q", first.Code, etag, first.Header().Get("Cache-Control"))
	}
	again := visit(d.site, d.base+"/search/suggest?q=gett", "192.0.2.120", "If-None-Match", etag)
	if again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Fatalf("revalidation = %d with %d bytes, want 304 without a body", again.Code, again.Body.Len())
	}
	if other := visit(d.site, d.base+"/search/suggest?q=gettx", "192.0.2.120", "If-None-Match", etag); other.Code != http.StatusOK {
		t.Fatalf("other words with the same ETag = %d, want 200", other.Code)
	}
	// An edit changes the list at once.
	kbArticle(t, d.api, d.admin, map[string]any{"collection_id": d.basics.ID, "title": "Getting more", "status": "published", "body_md": "x"})
	if edited := visit(d.site, d.base+"/search/suggest?q=gett", "192.0.2.120", "If-None-Match", etag); edited.Code != http.StatusOK {
		t.Fatalf("after an edit = %d, want a new list", edited.Code)
	}

	var limited *httptest.ResponseRecorder
	for i := 0; i < 130 && limited == nil; i++ {
		if response := visit(d.site, fmt.Sprintf("%s/search/suggest?q=gett%d", d.base, i), "192.0.2.121"); response.Code == http.StatusTooManyRequests {
			limited = response
		} else if response.Code != http.StatusOK {
			t.Fatalf("request %d = %d", i, response.Code)
		}
	}
	if limited == nil {
		t.Fatal("130 lists in a minute from one address were never limited")
	}
	if limited.Header().Get("Retry-After") == "" || limited.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("429 headers = %v", limited.Header())
	}
	// The results page has its own limit, still open, and so has another address.
	wantPage(t, visit(d.site, d.base+"/search?q=gett", "192.0.2.121"), http.StatusOK, []string{"ing started"}, nil)
	if got := suggestions(t, d.site, d.base, "gett", "192.0.2.122"); len(got.Results) == 0 {
		t.Fatal("another address is limited too")
	}
}

var scriptTag = regexp.MustCompile(`<script src="([^"]+)"`)

// Only the pages that have a search box run a script, the search box's own, allowed by its full address:
// the other pages keep script-src 'none'. Every page that names a script has exactly that script in its policy.
func TestOnlyPagesWithASearchBoxAllowTheSearchScript(t *testing.T) {
	d := newSuggestDesk(t, "Suggest Policy", "admin@suggest-policy.example.com", nil)
	article := d.base + "/a/" + fmt.Sprint(d.started.Number) + "-" + d.started.Slug
	withBox := map[string]string{"home": d.base, "search": d.base + "/search?q=gett", "solutions": d.base + "/c/", "collection": d.base + "/c/basics", "article": article}
	none := map[string]string{"print": article + "/print", "missing page": d.base + "/nothing-here", "unknown help center": "/help/nobody-here"}
	var script string
	for name, path := range withBox {
		response := visit(d.site, path, "192.0.2.130")
		wantPage(t, response, http.StatusOK, []string{`data-suggest="` + d.base + `/search/suggest"`}, nil)
		match := scriptTag.FindStringSubmatch(response.Body.String())
		if match == nil {
			t.Fatalf("%s has no script", name)
		}
		if script != "" && script != match[1] {
			t.Fatalf("%s names %q, another page %q", name, match[1], script)
		}
		script = match[1]
		policy := response.Header().Get("Content-Security-Policy")
		want := helpcenter.SearchPolicy("https://" + testOriginHost + script)
		if policy != want {
			t.Errorf("%s policy =\n%s\nwant\n%s", name, policy, want)
		}
		for _, banned := range []string{"'unsafe-inline'", "'unsafe-eval'", "script-src 'self'", "script-src 'none'", "data:"} {
			if strings.Contains(policy, banned) {
				t.Errorf("%s policy holds %s: %s", name, banned, policy)
			}
		}
	}
	for name, path := range none {
		response := visit(d.site, path, "192.0.2.131")
		if strings.Contains(response.Body.String(), "<script src=") || !strings.Contains(response.Header().Get("Content-Security-Policy"), "script-src 'none'") ||
			strings.Contains(response.Header().Get("Content-Security-Policy"), "connect-src") {
			t.Errorf("%s (%d): script or policy %q", name, response.Code, response.Header().Get("Content-Security-Policy"))
		}
	}
	// The sheet, the suggestions and the script of the search box have their own policies and caches.
	served := visit(d.site, script, "192.0.2.132")
	if served.Code != http.StatusOK || served.Header().Get("Content-Type") != "text/javascript; charset=utf-8" || served.Header().Get("X-Content-Type-Options") != "nosniff" ||
		served.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" || served.Body.Len() == 0 || served.Body.Len() > 4096 {
		t.Fatalf("script = %d %q %q %q %d bytes", served.Code, served.Header().Get("Content-Type"), served.Header().Get("X-Content-Type-Options"), served.Header().Get("Cache-Control"), served.Body.Len())
	}
	if other := visit(d.site, d.base+"/_/suggest.000000000000.js", "192.0.2.132"); other.Code != http.StatusNotFound {
		t.Fatalf("another hash = %d, want 404", other.Code)
	}
	// The same script, below another help center of the workspace and below a language.
	spare := createHelpCenter(t, d.api, d.admin, "Spare", "spare").ID
	_ = spare
	response := visit(d.site, d.base+"/spare", "192.0.2.133")
	if match := scriptTag.FindStringSubmatch(response.Body.String()); match == nil || !strings.HasPrefix(match[1], d.base+"/spare/_/suggest.") ||
		!strings.Contains(response.Header().Get("Content-Security-Policy"), "script-src https://"+testOriginHost+match[1]+";") {
		t.Fatalf("spare help center script = %v, policy %s", match, response.Header().Get("Content-Security-Policy"))
	}
	if again := visit(d.site, d.base+"/spare/_/suggest."+strings.TrimSuffix(strings.TrimPrefix(script, d.base+"/_/suggest."), ".js")+".js", "192.0.2.133"); again.Code != http.StatusOK {
		t.Fatalf("the script below the spare help center = %d", again.Code)
	}
}

// A person waits at most 200 ms for the list: on a help center of 5,000 articles (more than the
// 2,000 an admin can have; seeded by SQL, short texts of about 1.5 KB) the p95 of the list for two words,
// a prefix, a title and no match stays under 200 ms, measured without parallel query and, as in CI, on a
// small pool. CI runs no Benchmark*, so this latency test is Done-when's "Go benchmark".
func TestHelpCenterSuggestionsAt5000ArticlesLatencyBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds 5,000 articles")
	}
	pool := databasetest.PoolWith(t, func(config *pgxpool.Config) {
		config.ConnConfig.RuntimeParams["max_parallel_workers_per_gather"] = "0"
	})
	api, service, _, _ := testAPIOnPool(t, pool, nil)
	admin := createSession(t, api, service, "Suggest 5000", "admin@suggest-5000.example.com")
	slug := workspaceSlug(t, api, admin)
	enableHelpCenter(t, api, admin, "Suggest 5000", true)
	started := time.Now()
	_, err := pool.Exec(context.Background(), `WITH w AS (SELECT id FROM workspaces WHERE slug=$1),
		c AS (INSERT INTO kb_collections(workspace_id,name,slug) SELECT id,'Budget','budget' FROM w RETURNING id,workspace_id)
		INSERT INTO kb_articles(workspace_id,collection_id,number,title,slug,body_md,status,published_at)
		SELECT c.workspace_id,c.id,g,'Article '||g||' '||substr(md5(g::text),1,6),'article-'||g,
			'own'||g||' '||(SELECT string_agg(substr(md5((g*31+k)::text),1,4+(k%5)),' ') FROM generate_series(1,250) k),
			'published',now()
		FROM c, generate_series(1,5000) g`, slug)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE help_centers SET content_version=content_version+1, last_article_number=5000
		WHERE workspace_id=(SELECT id FROM workspaces WHERE slug=$1) AND primary_help_center`, slug); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `ANALYZE kb_articles`); err != nil {
		t.Fatal(err)
	}
	t.Logf("seeded 5,000 articles in %s", time.Since(started))
	site := helpCenterSite(api)
	base := "/help/" + slug
	word := queryString(t, pool, `SELECT substr(md5('1234'),1,6)`)
	other := queryString(t, pool, `SELECT substr(md5('777'),1,5)`)
	for name, words := range map[string]string{"two words": word + "+" + other, "prefix": word[:3], "title": "Article+4998", "no match": "zzzzqqqq", "common prefix": "a"} {
		if name == "common prefix" {
			words = "ar"
		}
		p95 := helpCenterPercentile(t, site, base+"/search/suggest?q="+words, 50)
		t.Logf("suggestions for %s p95=%s", name, p95)
		if p95 > 200*time.Millisecond {
			t.Errorf("suggestions for %s: p95 %s exceeds 200ms on 5,000 articles", name, p95)
		}
	}
}

// A token signed for one help center opens nothing on another help center of the same workspace.
func TestASuggestionTokenOfAnotherHelpCenterCountsNoSearch(t *testing.T) {
	d := newSuggestDesk(t, "Suggest Token", "admin@suggest-token.example.com", nil)
	spare := createHelpCenter(t, d.api, d.admin, "Spare", "spare").ID
	shelf := kbCollection(t, d.api, d.admin, map[string]any{"name": "Spare shelf", "help_center_ids": []string{spare}})
	kbArticle(t, d.api, d.admin, map[string]any{"collection_id": shelf.ID, "title": "Getting spare", "status": "published", "body_md": "x"})
	link := suggestions(t, d.site, d.base+"/spare", "gett", "192.0.2.140").Results[0].URL
	token := link[strings.Index(link, "?sq="):]
	primary := d.base + "/a/" + fmt.Sprint(d.started.Number) + "-" + d.started.Slug + token
	if moved := visit(d.site, primary, "192.0.2.141", "User-Agent", browserAgent); moved.Code != http.StatusFound {
		t.Fatalf("open = %d", moved.Code)
	}
	if n := suggestCount(t, d.pool, d.id); n != 0 {
		t.Fatalf("a token of the spare help center kept %d searches on the primary, want 0", n)
	}
	// Its own help center does count it.
	if moved := visit(d.site, link, "192.0.2.141", "User-Agent", browserAgent); moved.Code != http.StatusFound {
		t.Fatalf("own open = %d", moved.Code)
	}
	if n := suggestCount(t, d.pool, d.id); n != 1 {
		t.Fatalf("own token kept %d searches, want 1", n)
	}
}
