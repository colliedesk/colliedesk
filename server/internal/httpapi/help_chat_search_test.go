package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// chatSearch asks the chat's frame to search, as chat.js does from a person's browser.
func chatSearch(t *testing.T, d chatDesk, query string, keep bool) (struct {
	Query   string `json:"query"`
	All     string `json:"all"`
	Results []struct {
		Number int64  `json:"number"`
		Title  string `json:"title"`
		Folder string `json:"folder"`
		Frame  string `json:"frame"`
		Page   string `json:"page"`
	} `json:"results"`
}, *httptest.ResponseRecorder) {
	t.Helper()
	path := d.base + "/chat/search?q=" + url.QueryEscape(query)
	if keep {
		path += "&log=1"
	}
	response := chatGet(d, path)
	var answer struct {
		Query   string `json:"query"`
		All     string `json:"all"`
		Results []struct {
			Number int64  `json:"number"`
			Title  string `json:"title"`
			Folder string `json:"folder"`
			Frame  string `json:"frame"`
			Page   string `json:"page"`
		} `json:"results"`
	}
	if response.Code != http.StatusOK {
		t.Fatalf("search %q: %d %s", query, response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &answer); err != nil {
		t.Fatal(err)
	}
	return answer, response
}

func chatGet(d chatDesk, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host, req.RemoteAddr = d.host, "192.0.2.91:4000"
	req.Header.Set("User-Agent", browserAgent)
	return serve(d.site, req)
}

// A search in the chat's frame returns the help center search's first three articles for the same
// words, in the same order, and only articles anyone may read there: never one kept for help chat or
// for the team, never another workspace's. Typing keeps no search; Enter keeps one, and an article
// opened from its list counts on it; an article opened from a list that was not kept keeps that search
// then, once.
func TestWidgetSearchReturnsTheHelpCenterSearchTop3(t *testing.T) {
	fake := &aiprovider.Fake{FakeKind: aiprovider.KindAnthropic}
	api, service, pool, _ := testAPIWithConfig(t, func(config *httpapi.Config) {
		config.AI = fakeAIConfig(fake)
		config.AI.Server = chatServerProvider()
	})
	d := newChatDeskOn(t, api, service, pool, fake, "Chat Search")
	other := newChatDeskOn(t, api, service, pool, fake, "Chat Elsewhere")
	otherShelf := kbCollection(t, api, other.admin, map[string]any{"name": "Zebra"})
	kbArticle(t, api, other.admin, map[string]any{"collection_id": otherShelf.ID, "title": "Zebra crossing shipping", "status": "published", "body_md": "Zebra crossing."})
	shipping := kbCollection(t, d.api, d.admin, map[string]any{"name": "Shipping"})
	for _, title := range []string{"Shipping to Europe", "Shipping costs", "Express shipping", "Shipping insurance"} {
		kbArticle(t, d.api, d.admin, map[string]any{"collection_id": shipping.ID, "title": title, "status": "published", "body_md": "How shipping works: " + title + "."})
	}
	chatOnly := kbArticle(t, d.api, d.admin, map[string]any{"collection_id": shipping.ID, "title": "Shipping shipping shipping notes", "status": "published",
		"visibility": "help_chat", "body_md": "Shipping shipping shipping."})
	staff := kbCollection(t, d.api, d.admin, map[string]any{"name": "Staff", "visibility": "agents"})
	kbArticle(t, d.api, d.admin, map[string]any{"collection_id": staff.ID, "title": "Shipping shipping staff", "status": "published", "body_md": "Shipping shipping shipping."})

	answer, response := chatSearch(t, d, "shipping", false)
	want, err := store.New(d.pool).SearchHelpCenterIn(context.Background(), d.ws, "", "", "shipping", 3)
	if err != nil {
		t.Fatal(err)
	}
	var got, wanted []string
	for _, article := range answer.Results {
		got = append(got, article.Title)
	}
	for _, article := range want {
		wanted = append(wanted, article.Title)
	}
	if len(got) != 3 || !slices.Equal(got, wanted) {
		t.Fatalf("the chat's search = %v, want the help center search's first three %v", got, wanted)
	}
	for _, title := range got {
		if strings.Contains(title, "notes") || strings.Contains(title, "staff") {
			t.Fatalf("the chat's search shows %q, an article nobody may read on the help center", title)
		}
	}
	if response.Header().Get("Cache-Control") != "no-store" || !strings.Contains(answer.All, "/search?q=shipping") {
		t.Fatalf("Cache-Control %q, all %q", response.Header().Get("Cache-Control"), answer.All)
	}
	if !strings.HasPrefix(answer.Results[0].Frame, d.base+"/chat/articles/") || !strings.Contains(answer.Results[0].Frame, "embed=1") {
		t.Fatalf("frame link %q", answer.Results[0].Frame)
	}
	searches := func() string {
		return queryString(t, d.pool, `SELECT count(*)::text FROM kb_searches WHERE workspace_id=$1`, d.ws)
	}
	if got := searches(); got != "0" {
		t.Fatalf("typing kept %s searches", got)
	}
	// Opening an article from a list that was not kept keeps that search once, then moves to the
	// article's address without it.
	opened := chatGet(d, answer.Results[0].Frame)
	if location := opened.Header().Get("Location"); opened.Code != http.StatusFound || strings.Contains(location, "sq=") ||
		!strings.HasPrefix(location, d.base+"/chat/articles/") {
		t.Fatalf("open from a typed list: %d %q", opened.Code, opened.Header().Get("Location"))
	}
	if got := searches(); got != "1" {
		t.Fatalf("opening an article from the list kept %s searches, want 1", got)
	}
	// Enter keeps a search that found nothing too, as the help center's results page does.
	if none, _ := chatSearch(t, d, "quokkaxylophone", true); len(none.Results) != 0 {
		t.Fatalf("a search for nothing found %+v", none.Results)
	}
	if got := searches(); got != "2" {
		t.Fatalf("Enter on a search that found nothing kept %s searches in all, want 2", got)
	}
	// Enter keeps the search; an article opened from that list counts on it and keeps no second one.
	kept, _ := chatSearch(t, d, "shipping costs", true)
	if got := searches(); got != "3" {
		t.Fatalf("Enter kept %s searches in all, want 3", got)
	}
	chatGet(d, kept.Results[0].Frame)
	if got := searches(); got != "3" {
		t.Fatalf("opening from a kept search kept another: %s", got)
	}
	if got := queryString(t, d.pool, `SELECT count(*)::text FROM kb_searches WHERE workspace_id=$1 AND opened_article_id IS NOT NULL`, d.ws); got != "2" {
		t.Fatalf("searches with an article opened = %s, want 2", got)
	}

	// Another workspace's words find nothing here, and its searches are its own.
	if none, _ := chatSearch(t, d, "zebra crossing", false); len(none.Results) != 0 {
		t.Fatalf("a search found another workspace's article: %+v", none.Results)
	}
	if theirs, _ := chatSearch(t, other, "zebra crossing", false); len(theirs.Results) != 1 {
		t.Fatalf("the other workspace's own search: %+v", theirs.Results)
	}

	// The article itself, in the frame: framed only by the channel's sites, no script, the help
	// center's page of it in a new tab. One kept for help chat is the help center's 404.
	kbCall(t, d.api, http.MethodPatch, "/api/v1/channels/"+d.channel, map[string]any{"config": map[string]any{"widget_origins": []string{"https://shop.search.example"}}}, d.admin, http.StatusOK, nil)
	page := chatGet(d, d.base+"/chat/articles/"+num(d.article.Number)+"?embed=1")
	wantPage(t, page, http.StatusOK, []string{"<h1>Shipping times</h1>", "Back to chat", "Open in help center", `target="_blank" rel="noopener"`, "Orders ship in 2 days."}, []string{"<script"})
	policy := page.Header().Get("Content-Security-Policy")
	if !strings.Contains(policy, "script-src 'none'") || !strings.Contains(policy, "frame-ancestors https://shop.search.example") {
		t.Fatalf("the frame's article policy = %q", policy)
	}
	if got := chatGet(d, d.base+"/chat/articles/"+num(chatOnly.Number)+"?embed=1"); got.Code != http.StatusNotFound {
		t.Fatalf("an article kept for help chat in the frame: %d, want 404", got.Code)
	}
	if got := chatGet(d, d.base+"/chat/articles/99999?embed=1"); got.Code != http.StatusNotFound {
		t.Fatalf("a missing article in the frame: %d, want 404", got.Code)
	}
}
