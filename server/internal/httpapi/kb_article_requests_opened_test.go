package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/kbviews"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// requestOpened is one conversation an article's stats list as opened from it.
type requestOpened struct {
	ConversationID string `json:"conversation_id"`
	DisplayRef     string `json:"display_ref"`
	Subject        string `json:"subject"`
	Via            string `json:"via"`
	At             string `json:"at"`
}

// articleRequests is every reading of the conversations opened from an article: its stats (total, per
// day, listed), its Results row and requests_30d, each read through the API against the contract.
type articleRequests struct {
	Total, Days, Row, Article int64
	RowListed                 bool
	List                      []requestOpened
}

func readArticleRequests(t *testing.T, api http.Handler, token, articleID string) articleRequests {
	t.Helper()
	var stats struct {
		Days []struct {
			Requests int64 `json:"requests"`
		} `json:"days"`
		Requests      []requestOpened `json:"requests"`
		RequestsTotal int64           `json:"requests_total"`
	}
	kbCall(t, api, http.MethodGet, "/api/v1/kb/articles/"+articleID+"/stats", nil, token, http.StatusOK, &stats)
	got := articleRequests{Total: stats.RequestsTotal, List: stats.Requests}
	for _, day := range stats.Days {
		got.Days += day.Requests
	}
	var results struct {
		HelpCenter struct {
			Windows map[string]struct {
				Articles []struct {
					ID             string `json:"id"`
					RequestsOpened int64  `json:"requests_opened"`
				} `json:"articles"`
			} `json:"windows"`
		} `json:"help_center"`
	}
	kbCall(t, api, http.MethodGet, "/api/v1/results", nil, token, http.StatusOK, &results)
	for _, row := range results.HelpCenter.Windows["30d"].Articles {
		if row.ID == articleID {
			got.Row, got.RowListed = row.RequestsOpened, true
		}
	}
	var article struct {
		Requests30d *int64 `json:"requests_30d"`
	}
	kbCall(t, api, http.MethodGet, "/api/v1/kb/articles/"+articleID, nil, token, http.StatusOK, &article)
	if article.Requests30d == nil {
		t.Fatalf("article %s has no requests_30d", articleID)
	}
	got.Article = *article.Requests30d
	return got
}

// wantRequests checks that every reading of an article's requests is n.
func wantRequests(t *testing.T, got articleRequests, n int64, what string) {
	t.Helper()
	if got.Total != n || got.Days != n || int64(len(got.List)) != n || got.Row != n || got.Article != n || n > 0 && !got.RowListed {
		t.Fatalf("%s: total %d, days %d, listed %d, Results row %d (listed %t), requests_30d %d; want %d",
			what, got.Total, got.Days, len(got.List), got.Row, got.RowListed, got.Article, n)
	}
}

func requestRows(t *testing.T, d chatDesk) string {
	t.Helper()
	return queryString(t, d.pool, `SELECT count(*)::text FROM kb_article_requests_opened WHERE workspace_id=$1`, d.ws)
}

// "Talk to a person" from a chat about an article opens a conversation the article led to, counted by
// the article's id: once per conversation however often the chat hands off, never for a chat about no
// article, and never for an article the help center does not show (a draft, one kept for the team).
func TestAHelpChatHandedOffFromAnArticleCountsOneRequestForIt(t *testing.T) {
	d := newChatDesk(t, "Requests Chat", nil)
	wantRequests(t, readArticleRequests(t, d.api, d.admin, d.article.ID), 0, "before any hand-off")
	if got := readArticleRequests(t, d.api, d.admin, d.article.ID); got.RowListed {
		t.Fatalf("an article nobody viewed, used or asked about is a Results row")
	}

	first := d.call(t, http.MethodPost, "/chat/handoff", map[string]any{"email": "reader@example.com", "article_number": d.article.Number})
	if first.Code != http.StatusCreated {
		t.Fatalf("handoff status=%d body=%s", first.Code, first.Body.String())
	}
	cookie := chatCookie(t, first)
	got := readArticleRequests(t, d.api, d.admin, d.article.ID)
	wantRequests(t, got, 1, "after a hand-off about the article")
	conversation := queryString(t, d.pool, `SELECT id::text FROM conversations WHERE workspace_id=$1`, d.ws)
	if listed := got.List[0]; listed.ConversationID != conversation || listed.Via != "help_chat" || listed.Subject == "" || listed.At == "" {
		t.Fatalf("listed request = %+v, want conversation %s via help_chat", listed, conversation)
	}

	// The same chat handing off again joins its conversation: still one request.
	again := d.call(t, http.MethodPost, "/chat/handoff", map[string]any{"email": "reader@example.com", "article_number": d.article.Number}, cookie)
	if again.Code != http.StatusCreated {
		t.Fatalf("second handoff status=%d body=%s", again.Code, again.Body.String())
	}
	wantRequests(t, readArticleRequests(t, d.api, d.admin, d.article.ID), 1, "after the same chat handed off again")

	// A chat about no article, about a draft, and about an article kept for the team: no request.
	collection := kbCollection(t, d.api, d.admin, map[string]any{"name": "Team notes"})
	draft := kbArticle(t, d.api, d.admin, map[string]any{"collection_id": collection.ID, "title": "Coming soon", "status": "draft", "body_md": "Soon."})
	agents := kbArticle(t, d.api, d.admin, map[string]any{"collection_id": collection.ID, "title": "Refund overrides", "status": "published", "visibility": "agents", "body_md": "Ask the lead."})
	for index, number := range []int64{0, draft.Number, agents.Number} {
		response := d.call(t, http.MethodPost, "/chat/handoff", map[string]any{"email": fmt.Sprintf("other%d@example.com", index), "article_number": number})
		if response.Code != http.StatusCreated {
			t.Fatalf("handoff about %d status=%d body=%s", number, response.Code, response.Body.String())
		}
	}
	if rows := requestRows(t, d); rows != "1" {
		t.Fatalf("requests recorded = %s, want 1: none for no article, a draft or an article for the team", rows)
	}
	for _, hidden := range []string{draft.ID, agents.ID} {
		if got := readArticleRequests(t, d.api, d.admin, hidden); got.Total != 0 || got.RowListed {
			t.Fatalf("hidden article %s: %+v", hidden, got)
		}
	}

	// A request that turns out to be spam is left out of every number.
	seedSQL(t, d.pool, `UPDATE conversations SET status='spam' WHERE workspace_id=$1 AND id=$2`, d.ws, conversation)
	wantRequests(t, readArticleRequests(t, d.api, d.admin, d.article.ID), 0, "once the conversation is spam")
}

// requestsMailDesk is a workspace with a help center, one article and an email channel, for mail the
// customers write from the article's Still need help? link.
type requestsMailDesk struct {
	api            http.Handler
	admin, secret  string
	ws, slug, link string
	article        kbArticleView
}

func newRequestsMailDesk(t *testing.T, api http.Handler, admin, name string) requestsMailDesk {
	t.Helper()
	d := requestsMailDesk{api: api, admin: admin, ws: workspaceID(t, api, admin), slug: workspaceSlug(t, api, admin)}
	enableHelpCenter(t, api, admin, name+" help", true)
	collection := kbCollection(t, api, admin, map[string]any{"name": "Guides"})
	d.article = kbArticle(t, api, admin, map[string]any{"collection_id": collection.ID, "title": "Reset a password", "status": "published", "body_md": "Open Settings."})
	d.link = fmt.Sprintf("https://%s/help/%s/a/%d-%s", testOriginHost, d.slug, d.article.Number, d.article.Slug)
	d.secret = connectEmail(t, api, admin, "support@"+strings.ToLower(strings.ReplaceAll(name, " ", "-"))+".example.com")
	return d
}

// mail delivers a customer's mail with body and returns its conversation.
func (d requestsMailDesk) mail(t *testing.T, id, from, body string, headers ...string) string {
	t.Helper()
	return mailIn(t, d.api, d.secret, id, append([]string{"From: " + from, "To: support@example.com", "Subject: Question about: Reset a password"}, headers...), body)
}

// A new conversation whose first email carries the "About this article" line the Still need help?
// link wrote (in any language the pages are written in) counts one request for the article; a reply
// in its thread, a mail that only pastes the address, a line naming a host that is not the help
// center's, and an address broken across lines count none. A mail with only an HTML part counts.
func TestAnEmailFromTheStillNeedHelpLinkCountsOneRequestForItsArticle(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, nil)
	admin := createSession(t, api, service, "Requests Mail", "admin@requests-mail.example.com")
	d := newRequestsMailDesk(t, api, admin, "Requests Mail")

	first := d.mail(t, "about-en", "ann@customer.example", "About this article: "+d.link+"\n\nI still cannot sign in.")
	got := readArticleRequests(t, api, admin, d.article.ID)
	wantRequests(t, got, 1, "after the English mail")
	if listed := got.List[0]; listed.ConversationID != first || listed.Via != "email" || listed.Subject != "Question about: Reset a password" {
		t.Fatalf("listed request = %+v, want %s via email", listed, first)
	}
	// Ann writes again in the same thread, with the line quoted: the same conversation, no new request.
	if again := d.mail(t, "about-en-2", "ann@customer.example", "Any news?\n\n> About this article: "+d.link, "In-Reply-To: <about-en@customer.example>"); again != first {
		t.Fatalf("the reply opened %s, want it in %s", again, first)
	}
	wantRequests(t, readArticleRequests(t, api, admin, d.article.ID), 1, "after a reply in the thread")

	d.mail(t, "about-vi", "binh@customer.example", "Về bài viết này: "+d.link+"\n\nTôi vẫn không đăng nhập được.")
	wantRequests(t, readArticleRequests(t, api, admin, d.article.ID), 2, "after the Vietnamese mail")

	html := mail([]string{"From: chi@customer.example", "To: support@example.com", "Subject: Help", "Message-ID: <about-html@customer.example>",
		"MIME-Version: 1.0", "Content-Type: text/html; charset=utf-8"}, `<p>About this article: <a href="`+d.link+`">`+d.link+`</a></p><p>Still stuck.</p>`)
	if result := inboundOK(t, api, d.secret, html); result.ConversationID == nil {
		t.Fatalf("html mail not stored: %+v", result)
	}
	wantRequests(t, readArticleRequests(t, api, admin, d.article.ID), 3, "after a mail with only an HTML part")

	// Ann's new mail joins her open conversation: its About line, about another article, is no new request.
	other := kbArticle(t, api, admin, map[string]any{"collection_id": d.article.CollectionID, "title": "Change an email", "status": "published", "body_md": "Open Profile."})
	otherLink := fmt.Sprintf("https://%s/help/%s/a/%d-%s", testOriginHost, d.slug, other.Number, other.Slug)
	if joined := d.mail(t, "about-other", "ann@customer.example", "About this article: "+otherLink+"\n\nAnd this.", "In-Reply-To: <about-en@customer.example>"); joined != first {
		t.Fatalf("the reply opened %s, want it in %s", joined, first)
	}
	if got := readArticleRequests(t, api, admin, other.ID); got.Total != 0 {
		t.Fatalf("a reply in an open conversation counted %d requests for another article, want 0", got.Total)
	}
	// An About line naming an article the help center does not show: no request.
	draft := kbArticle(t, api, admin, map[string]any{"collection_id": d.article.CollectionID, "title": "Coming soon", "status": "draft", "body_md": "Soon."})
	agents := kbArticle(t, api, admin, map[string]any{"collection_id": d.article.CollectionID, "title": "Refund overrides", "status": "published", "visibility": "agents", "body_md": "Ask."})
	for index, hidden := range []kbArticleView{draft, agents} {
		d.mail(t, fmt.Sprintf("hidden-%d", index), fmt.Sprintf("hidden%d@customer.example", index),
			fmt.Sprintf("About this article: https://%s/help/%s/a/%d-%s", testOriginHost, d.slug, hidden.Number, hidden.Slug))
	}
	d.mail(t, "pasted", "dan@customer.example", "I read "+d.link+" and it did not help.")
	d.mail(t, "spoofed", "eve@customer.example", "About this article: https://"+d.slug+".evil.example/help/"+d.slug+fmt.Sprintf("/a/%d-%s", d.article.Number, d.article.Slug))
	d.mail(t, "broken", "fay@customer.example", "About this article: https://"+testOriginHost+"/help/"+d.slug+"/a/\n"+fmt.Sprintf("%d-%s", d.article.Number, d.article.Slug))
	if rows := queryString(t, pool, `SELECT count(*)::text FROM kb_article_requests_opened WHERE workspace_id=$1`, d.ws); rows != "3" {
		t.Fatalf("requests recorded = %s, want 3: none for a reply, a hidden article, a pasted address, another host or a broken address", rows)
	}
}

// Requests stay in their workspace: B's token never reads A's article stats, a hand-off on A's help
// center naming a number only B has records nothing, and mail to A naming B's article address records
// nothing in either workspace.
func TestArticleRequestsStayInTheirWorkspace(t *testing.T) {
	fake := &aiprovider.Fake{FakeKind: aiprovider.KindAnthropic}
	api, service, pool, _ := testAPIWithConfig(t, func(config *httpapi.Config) {
		config.AI = fakeAIConfig(fake)
		config.AI.Server = chatServerProvider()
	})
	d := newChatDeskOn(t, api, service, pool, fake, "Requests Alpha")
	other := createSession(t, d.api, service, "Requests Bravo", "admin@requests-bravo.example.com")
	b := newRequestsMailDesk(t, d.api, other, "Requests Bravo")
	extra := kbArticle(t, d.api, other, map[string]any{"collection_id": b.article.CollectionID, "title": "Only in Bravo", "status": "published", "body_md": "B."})
	if extra.Number <= d.article.Number {
		t.Fatalf("Bravo's second article is number %d; the test needs a number Alpha has none of", extra.Number)
	}

	if response := d.call(t, http.MethodPost, "/chat/handoff", map[string]any{"email": "reader@example.com", "article_number": extra.Number}); response.Code != http.StatusCreated {
		t.Fatalf("handoff status=%d body=%s", response.Code, response.Body.String())
	}
	if rows := queryString(t, d.pool, `SELECT count(*)::text FROM kb_article_requests_opened`); rows != "0" {
		t.Fatalf("requests recorded = %s, want 0 for a number only Bravo has", rows)
	}

	// Alpha's mailbox gets a mail naming Bravo's article address.
	alphaSecret := connectEmail(t, d.api, d.admin, "support@requests-alpha.example.com")
	mailIn(t, d.api, alphaSecret, "cross", []string{"From: x@customer.example", "To: support@requests-alpha.example.com", "Subject: Hi"}, "About this article: "+b.link)
	if rows := queryString(t, d.pool, `SELECT count(*)::text FROM kb_article_requests_opened`); rows != "0" {
		t.Fatalf("requests recorded = %s, want 0 for mail to Alpha naming Bravo's article", rows)
	}

	d.call(t, http.MethodPost, "/chat/handoff", map[string]any{"email": "reader@example.com", "article_number": d.article.Number})
	kbCall(t, d.api, http.MethodGet, "/api/v1/kb/articles/"+d.article.ID+"/stats", nil, other, http.StatusNotFound, nil)
	if got := readArticleRequests(t, d.api, other, b.article.ID); got.Total != 0 || got.Row != 0 {
		t.Fatalf("Bravo's article reads Alpha's request: %+v", got)
	}
}

// A conversation opened from an article keeps its request when its messages are moved to another
// conversation and it is closed as no new request: the conversation stays, pointing where they went.
func TestARequestStaysWithItsConversationWhenItsMessagesMove(t *testing.T) {
	api, service, _, _ := testAPIWithConfig(t, nil)
	admin := createSession(t, api, service, "Requests Move", "admin@requests-move.example.com")
	d := newRequestsMailDesk(t, api, admin, "Requests Move")
	target := d.mail(t, "older", "gus@customer.example", "My account is locked.")
	opened := d.mail(t, "about", "gus@customer.example", "About this article: "+d.link+"\n\nStill locked.")
	message := ""
	var timeline struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	kbCall(t, api, http.MethodGet, "/api/v1/conversations/"+opened+"/messages", nil, admin, http.StatusOK, &timeline)
	message = timeline.Items[0].ID
	if response := request(t, api, http.MethodPost, "/api/v1/conversations/"+opened+"/messages/move",
		map[string]any{"message_ids": []string{message}, "to": map[string]any{"conversation_id": target}, "close_source": true}, admin, nil); response.Code != http.StatusOK {
		t.Fatalf("move: %d %s", response.Code, response.Body.String())
	}
	got := readArticleRequests(t, api, admin, d.article.ID)
	wantRequests(t, got, 1, "after the messages moved")
	if got.List[0].ConversationID != opened {
		t.Fatalf("listed %s, want the conversation it was opened as (%s)", got.List[0].ConversationID, opened)
	}
	kbCall(t, api, http.MethodGet, "/api/v1/conversations/"+opened, nil, admin, http.StatusOK, nil)
}

// teamDesk is a help center served on a custom domain and on its workspace's own host, with a view counter.
type teamDesk struct {
	viewsDesk
	slugHost, custom string
}

func newTeamDesk(t *testing.T) teamDesk {
	t.Helper()
	pool := testPool(t)
	d := teamDesk{viewsDesk: viewsDesk{pool: pool, counter: kbviews.New(store.New(pool), kbviews.Options{})}}
	api, service, _, _ := testAPIOnPool(t, pool, func(config *httpapi.Config) {
		config.PageViews, config.HelpCenterDomain = d.counter, "help.example.net"
	})
	d.api, d.site = api, helpCenterSite(api)
	d.admin = createSession(t, api, service, "Team Marks", "admin@team-marks.example.com")
	d.slug = workspaceSlug(t, api, d.admin)
	enableHelpCenter(t, api, d.admin, "Team marks help", true)
	collection := kbCollection(t, api, d.admin, map[string]any{"name": "Guides"})
	d.article = kbArticle(t, api, d.admin, map[string]any{"collection_id": collection.ID, "title": "Reset a password", "status": "published", "body_md": "Open Settings."})
	d.slugHost = d.slug + ".help.example.net"
	return d
}

// A team member opening the help center from the app on one of its own hosts (the workspace's host,
// a custom domain) carries colliedesk_team=1 and the app's Referer: the help center moves to the same
// address without it, setting a host-only cookie, and that browser's views are not counted. The mark
// without the app's Referer (a link copied and shared) is ignored, so a reader is still counted. The
// move is always to a path on the same host.
func TestATeamMemberOpeningTheHelpCenterFromTheAppIsNotCounted(t *testing.T) {
	d := newTeamDesk(t)
	page := fmt.Sprintf("/help/a/%d-%s", d.article.Number, d.article.Slug)

	marked := visit(d.site, page+"?colliedesk_team=1", "192.0.2.50", "Host", d.slugHost, "User-Agent", browserAgent, "Referer", testOrigin+"/")
	if marked.Code != http.StatusSeeOther || marked.Header().Get("Location") != page || marked.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("marked visit: %d Location=%q Cache-Control=%q, want 303 to %s", marked.Code, marked.Header().Get("Location"), marked.Header().Get("Cache-Control"), page)
	}
	cookies := marked.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "cd_team" || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].Domain != "" || cookies[0].Path != "/" ||
		cookies[0].SameSite != http.SameSiteLaxMode || cookies[0].MaxAge != 30*24*60*60 {
		t.Fatalf("cookie = %v, want one host-only cd_team cookie", marked.Header().Values("Set-Cookie"))
	}
	if strings.Contains(strings.ToLower(marked.Header().Get("Set-Cookie")), "domain=") {
		t.Fatalf("Set-Cookie names a domain: %s", marked.Header().Get("Set-Cookie"))
	}
	wantPage(t, visit(d.site, page, "192.0.2.50", "Host", d.slugHost, "User-Agent", browserAgent, "Cookie", "cd_team=1"), http.StatusOK, nil, nil)
	d.flush(t)
	if got := d.views(t, d.article.ID); got != 0 {
		t.Fatalf("views = %d after the team's own visit, want 0", got)
	}

	// Copied and shared, or typed: no app Referer, so the page is served and the reader counted.
	for index, referer := range []string{"", "https://mail.example.org/", "https://desk.example.com.evil.example/"} {
		header := []string{"Host", d.slugHost, "User-Agent", browserAgent}
		if referer != "" {
			header = append(header, "Referer", referer)
		}
		client := fmt.Sprintf("192.0.2.%d", 60+index)
		response := visit(d.site, page+"?colliedesk_team=1", client, header...)
		if response.Code == http.StatusSeeOther || strings.Contains(response.Header().Get("Set-Cookie"), "cd_team") {
			t.Fatalf("mark with Referer %q: %d %v, want the page as anyone gets it", referer, response.Code, response.Header().Values("Set-Cookie"))
		}
		// The article's one address drops a query it does not use; the reader lands there.
		if response.Code == http.StatusMovedPermanently {
			response = visit(d.site, response.Header().Get("Location"), client, header...)
		}
		if response.Code != http.StatusOK {
			t.Fatalf("mark with Referer %q: reader got %d", referer, response.Code)
		}
	}
	d.flush(t)
	if got := d.views(t, d.article.ID); got != 3 {
		t.Fatalf("views = %d, want 3 readers who followed a shared link", got)
	}

	// Never anywhere else: the rest of the query stays, a path or a parameter naming another host
	// still moves to a path on this host.
	for _, move := range []struct{ path, want string }{
		{page + "?colliedesk_team=1&x=//evil.example", page + "?x=%2F%2Fevil.example"},
		{"/help/search?q=reset&colliedesk_team=1", "/help/search?q=reset"},
	} {
		response := visit(d.site, move.path, "192.0.2.70", "Host", d.slugHost, "User-Agent", browserAgent, "Referer", testOrigin+"/")
		location := response.Header().Get("Location")
		if response.Code == http.StatusSeeOther && location != move.want || strings.HasPrefix(location, "//") || strings.Contains(location, "://") {
			t.Fatalf("%s moved %d to %q, want a path on this host (%s)", move.path, response.Code, location, move.want)
		}
	}

	// A custom domain gets its own host-only cookie the same way.
	const custom = "help.team-marks.example"
	seedSQL(t, d.pool, `INSERT INTO help_center_domains (workspace_id, hostname, claim, token, status, verified_at)
		SELECT id, $2, left(md5('team-claim'), 24), md5('team-domain'), 'active', now() FROM workspaces WHERE slug=$1`, d.slug, custom)
	onCustom := fmt.Sprintf("/a/%d-%s", d.article.Number, d.article.Slug)
	response := visit(d.site, onCustom+"?colliedesk_team=1", "192.0.2.80", "Host", custom, "User-Agent", browserAgent, "Referer", testOrigin+"/")
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != onCustom || !strings.Contains(response.Header().Get("Set-Cookie"), "cd_team=1") ||
		strings.Contains(strings.ToLower(response.Header().Get("Set-Cookie")), "domain=") {
		t.Fatalf("custom domain mark: %d Location=%q Set-Cookie=%q", response.Code, response.Header().Get("Location"), response.Header().Get("Set-Cookie"))
	}
	// With a help center domain the app runs on the workspace's own host: a link from there marks too,
	// a link from another workspace's host does not.
	fromDesk := visit(d.site, onCustom+"?colliedesk_team=1", "192.0.2.82", "Host", custom, "User-Agent", browserAgent, "Referer", "https://"+d.slugHost+"/conversations")
	if fromDesk.Code != http.StatusSeeOther || !strings.Contains(fromDesk.Header().Get("Set-Cookie"), "cd_team=1") {
		t.Fatalf("mark from the workspace's desk: %d Set-Cookie=%q, want 303 with the cookie", fromDesk.Code, fromDesk.Header().Get("Set-Cookie"))
	}
	fromOther := visit(d.site, onCustom+"?colliedesk_team=1", "192.0.2.83", "Host", custom, "User-Agent", browserAgent, "Referer", "https://other-desk.help.example.net/")
	if fromOther.Code == http.StatusSeeOther || strings.Contains(fromOther.Header().Get("Set-Cookie"), "cd_team") {
		t.Fatalf("mark from another workspace's host: %d Set-Cookie=%q, want it ignored", fromOther.Code, fromOther.Header().Get("Set-Cookie"))
	}
	// A path that starts like another host's address still moves to a path here.
	for _, path := range []string{"//evil.example" + onCustom, "/%2Fevil.example" + onCustom, "/\\evil.example" + onCustom} {
		response := visit(d.site, path+"?colliedesk_team=1", "192.0.2.81", "Host", custom, "User-Agent", browserAgent, "Referer", testOrigin+"/")
		if location := response.Header().Get("Location"); strings.HasPrefix(location, "//") || strings.HasPrefix(location, "/\\") || strings.Contains(location, "://") {
			t.Fatalf("%s moved %d to %q, want a path on this host", path, response.Code, location)
		}
	}

	// On the app's own host the session decides: the mark is not turned into a cookie there.
	onApp := visit(d.site, "/help/"+d.slug+fmt.Sprintf("/a/%d-%s", d.article.Number, d.article.Slug)+"?colliedesk_team=1", "192.0.2.90", "User-Agent", browserAgent, "Referer", testOrigin+"/")
	if strings.Contains(onApp.Header().Get("Set-Cookie"), "cd_team") {
		t.Fatalf("the app's host set the team cookie: %v", onApp.Header().Values("Set-Cookie"))
	}
}

// The export keeps each conversation opened from an article, so the Led to requests numbers on Reports
// can be worked out again from the archive.
func TestExportCarriesRequestsOpenedFromArticles(t *testing.T) {
	d := newChatDesk(t, "Requests Export", nil)
	if response := d.call(t, http.MethodPost, "/chat/handoff", map[string]any{"email": "reader@example.com", "article_number": d.article.Number}); response.Code != http.StatusCreated {
		t.Fatalf("handoff status=%d body=%s", response.Code, response.Body.String())
	}
	conversation := queryString(t, d.pool, `SELECT id::text FROM conversations WHERE workspace_id=$1`, d.ws)
	exported := request(t, d.api, http.MethodGet, "/api/v1/export", nil, d.admin, nil)
	if exported.Code != http.StatusOK {
		t.Fatalf("export status=%d body=%s", exported.Code, exported.Body.String())
	}
	entries := unzip(t, exported.Body.Bytes())
	lines := ndjsonLines(t, entries["kb-article-requests-opened.ndjson"])
	if len(lines) != 1 || lines[0]["article_id"] != d.article.ID || lines[0]["conversation_id"] != conversation || lines[0]["via"] != "help_chat" || len(lines[0]) != 4 {
		t.Fatalf("requests opened = %+v, want the hand-off's conversation with article_id, conversation_id, via and created_at", lines)
	}
	if at, err := time.Parse(time.RFC3339Nano, fmt.Sprint(lines[0]["created_at"])); err != nil || at.Location() != time.UTC {
		t.Fatalf("created_at = %v, want a UTC timestamp", lines[0]["created_at"])
	}
	var manifest struct {
		Counts map[string]int `json:"counts"`
	}
	if err := json.Unmarshal(entries["manifest.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Counts["kb_article_requests_opened"] != 1 {
		t.Fatalf("manifest counts = %+v, want 1 request opened", manifest.Counts)
	}
}

// Another help center of the workspace, served below /<handle> of the primary's address, writes its
// articles' addresses there: an email from one of its Still need help? links counts too.
func TestAnEmailFromAnotherHelpCentersArticleCountsOneRequest(t *testing.T) {
	api, service, _, _ := testAPIWithConfig(t, nil)
	admin := createSession(t, api, service, "Requests Shelves", "admin@requests-shelves.example.com")
	d := newRequestsMailDesk(t, api, admin, "Requests Shelves")
	hardware := createHelpCenter(t, api, admin, "Hardware", "hardware")
	cables := kbCollection(t, api, admin, map[string]any{"name": "Cables", "help_center_ids": []string{hardware.ID}})
	swap := kbArticle(t, api, admin, map[string]any{"collection_id": cables.ID, "title": "Swap a cable", "status": "published", "body_md": "Unplug it."})
	d.mail(t, "hardware", "hal@customer.example", fmt.Sprintf("About this article: https://%s/help/%s/hardware/a/%d-%s\n\nStill broken.", testOriginHost, d.slug, swap.Number, swap.Slug))
	wantRequests(t, readArticleRequests(t, api, admin, swap.ID), 1, "after a mail from the Hardware help center's article")
}
