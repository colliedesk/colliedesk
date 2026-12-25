package httpapi_test

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestHelpCenterPagesLatencyBudget holds every public help center page to the inbox budget, HTML
// rendering included, at the article cap: the shared fixture of TestKnowledgeBaseSearchLatencyBudget,
// two workspaces of domain.MaxKBArticles articles each (half published, 20 of them 100,000 characters
// long), all in one collection, help centers on, workspace A's with a full theme and close to the
// largest custom CSS (read and hashed into the brand sheet's name on every page). It times the home
// page, the first and last page of that collection, a short and a 100,000-character article,
// searches, the brand style sheet and the logo, and the files for crawlers and AI assistants: the
// sitemap and llms.txt (every published article) and the 100,000-character article's Markdown.
func TestHelpCenterPagesLatencyBudget(t *testing.T) {
	_, pool, _, slug := sharedKBBudget(t)
	storage, err := attachments.NewLocalDisk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	api, _, _, _ := testAPIOnPool(t, pool, func(config *httpapi.Config) { config.Attachments = storage })
	site := helpCenterSite(api)
	word := queryString(t, pool, `SELECT substr(md5('1234'),1,6)`)
	other := queryString(t, pool, `SELECT substr(md5('777'),1,5)`)
	base := "/help/" + slug
	logo := brandKBBudget(t, pool, storage, slug)
	brand := brandSheet(t, visit(site, base, "198.51.100.1"))
	if brand == "" {
		t.Fatal("the themed help center links no brand style sheet")
	}
	if home := visit(site, base, "198.51.100.2").Body.String(); !strings.Contains(home, "https://budget.example/header/5") ||
		!strings.Contains(home, "https://budget.example/footer/10") || !strings.Contains(home, `aria-label="Instagram"`) {
		t.Fatal("the themed help center shows not all 5 header links, 10 footer links and 6 social icons")
	}
	if home := visit(site, base, "198.51.100.3").Body.String(); !strings.Contains(home, `class="topic-count"`) || !strings.Contains(home, "View all ") {
		t.Fatal("the themed help center shows no article counts")
	}
	if article := visit(site, base+"/a/1000-article-1000", "198.51.100.3").Body.String(); !strings.Contains(article, "By Budget Author") {
		t.Fatal("the article page of the budget fixture shows no author")
	}
	paths := map[string]string{
		"brand style sheet":  brand,
		"logo":               base + "/_/logo/" + logo,
		"home":               base,
		"solutions":          base + "/c/",
		"collection":         base + "/c/budget",
		"collection last":    base + fmt.Sprintf("/c/budget?page=%d", domain.MaxKBArticles/2/50),
		"article":            base + "/a/1000-article-1000",
		"article 100k chars": base + "/a/2-article-2",
		"search two words":   base + "/search?q=" + word + "+" + other,
		"search prefix":      base + "/search?q=" + word[:3],
		"search no match":    base + "/search?q=zzzzqqqq",
		"search title":       base + "/search?q=Article+1998",
		"suggest two words":  base + "/search/suggest?q=" + word + "+" + other,
		"suggest prefix":     base + "/search/suggest?q=" + word[:3],
		"suggest no match":   base + "/search/suggest?q=zzzzqqqq",
		"suggest title":      base + "/search/suggest?q=Article+1998",
		"sitemap":            base + "/sitemap.xml",
		"llms.txt":           base + "/llms.txt",
		"article markdown":   base + "/a/2-article-2.md",
		// The French pages of every article translated.
		"fr home":            base + "/fr",
		"fr collection":      base + "/fr/c/budget",
		"fr collection last": base + fmt.Sprintf("/fr/c/budget?page=%d", domain.MaxKBArticles/2/50),
		"fr article":         base + "/fr/a/1000-article-fr-1000",
		"fr article 100k":    base + "/fr/a/2-article-fr-2",
		"fr search":          base + "/fr/search?q=" + word + "+" + other,
		"fr search title":    base + "/fr/search?q=Article+fr+1998",
		"fr suggest":         base + "/fr/search/suggest?q=" + word + "+" + other,
	}
	for name, path := range paths {
		p95 := helpCenterP95(t, site, path)
		t.Logf("help center %s p95=%s", name, p95)
		if p95 > inboxLatencyBudget {
			t.Errorf("help center %s p95 %s exceeds %s", name, p95, inboxLatencyBudget)
		}
	}
	// A reader's click on the contact link under a search that found nothing: counted once, then a 303
	// to the contact link.
	empty := visit(site, base+"/search?q=zzzzqqqq", "198.51.100.250", "User-Agent", browserAgent)
	match := contactSearchLink.FindStringSubmatch(empty.Body.String())
	if match == nil {
		t.Fatalf("the empty search of the budget fixture offers no counted contact link: %.300s", searchContactLink(empty.Body.String()))
	}
	click := html.UnescapeString(match[1])
	durations := make([]time.Duration, 50)
	for index := range durations {
		started := time.Now()
		response := visit(site, click, fmt.Sprintf("198.51.100.%d", index+1), "User-Agent", browserAgent)
		durations[index] = time.Since(started)
		if response.Code != http.StatusSeeOther {
			t.Fatalf("GET %s status=%d", click, response.Code)
		}
	}
	sort.Slice(durations, func(left, right int) bool { return durations[left] < durations[right] })
	p95 := durations[(len(durations)*95+99)/100-1]
	t.Logf("help center contact click p95=%s", p95)
	if p95 > inboxLatencyBudget {
		t.Errorf("help center contact click p95 %s exceeds %s", p95, inboxLatencyBudget)
	}
}

// TestHelpCenterCustomHostLatencyBudget holds the help center on an active custom domain to the same
// budget on the shared fixture: the first request, which looks the host name up (cold cache), and
// then home, a long collection page and an article (warm), each from its own address.
func TestHelpCenterCustomHostLatencyBudget(t *testing.T) {
	_, pool, _, slug := sharedKBBudget(t)
	api, _, _, _ := testAPIOnPool(t, pool, nil)
	site := helpCenterSite(api)
	const host = "help.budget.example"
	workspaceID := queryString(t, pool, `SELECT id::text FROM workspaces WHERE slug=$1`, slug)
	if _, err := pool.Exec(context.Background(), `INSERT INTO help_center_domains (workspace_id, hostname, claim, token, status, verified_at)
		VALUES ($1, $2, left(md5('budget-claim'), 24), md5('budget-domain'), 'active', now())`, workspaceID, host); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `DELETE FROM help_center_domains WHERE workspace_id=$1`, workspaceID); err != nil {
			t.Errorf("remove the budget domain: %v", err)
		}
	})
	started := time.Now()
	first := visit(site, "/", "198.51.100.240", "Host", host)
	cold := time.Since(started)
	t.Logf("help center custom host cold=%s", cold)
	if first.Code != http.StatusOK || cold > inboxLatencyBudget {
		t.Fatalf("first request on the custom host: status=%d in %s (budget %s)", first.Code, cold, inboxLatencyBudget)
	}
	for name, path := range map[string]string{"home": "/", "collection": "/c/budget", "article": "/a/1000-article-1000"} {
		durations := make([]time.Duration, 20)
		for index := range durations {
			started := time.Now()
			response := visit(site, path, fmt.Sprintf("198.51.100.%d", index+1), "Host", host)
			durations[index] = time.Since(started)
			if response.Code != http.StatusOK {
				t.Fatalf("GET %s on the custom host status=%d", path, response.Code)
			}
		}
		sort.Slice(durations, func(left, right int) bool { return durations[left] < durations[right] })
		p95 := durations[len(durations)*95/100-1]
		t.Logf("help center custom host %s p95=%s", name, p95)
		if p95 > inboxLatencyBudget {
			t.Errorf("help center custom host %s p95 %s exceeds %s", name, p95, inboxLatencyBudget)
		}
	}
}

// budgetLinks are n links with 40-character labels, the most a theme holds.
func budgetLinks(name string, n int) []map[string]any {
	links := make([]map[string]any, n)
	for i := range links {
		label := fmt.Sprintf("%s link %d", name, i+1)
		links[i] = map[string]any{"label": label + strings.Repeat(".", 40-len(label)), "url": fmt.Sprintf("https://budget.example/%s/%d", strings.ToLower(name), i+1)}
	}
	return links
}

// brandColumns are the columns of help_centers brandKBBudget changes and puts back.
const brandColumns = `logo_media_id, favicon_media_id, logo_alt, linkback_url, contact_url, contact_phone, color_primary, color_header,
	color_header_text, color_background, color_text, color_link, color_footer, body_font, heading_font, custom_css, header_links, footer_links, social_links, content_version, show_article_counts, show_author`

// brandKBBudget gives workspace A of the shared fixture a full theme whose logo and favicon are an
// image of its own, with about 31 KiB of custom CSS, and returns that image's id. The cleanup removes the image and puts A's help
// center back as it was, so the other gates on the fixture see it as seeded whatever order they run in.
func brandKBBudget(t *testing.T, pool *pgxpool.Pool, storage attachments.Storage, slug string) string {
	t.Helper()
	ctx := context.Background()
	workspaceID := queryString(t, pool, `SELECT id::text FROM workspaces WHERE slug=$1`, slug)
	saved := queryString(t, pool, `SELECT to_jsonb(h)::text FROM help_centers h WHERE workspace_id=$1`, workspaceID)
	object, err := storage.Put(ctx, workspaceID, bytes.NewReader(kbPNG), int64(len(kbPNG)))
	if err != nil {
		t.Fatal(err)
	}
	logo := queryString(t, pool, `INSERT INTO kb_media(workspace_id,storage_key,sha256,size,content_type,name,width,height,inspected_at)
		VALUES ($1,$2,$3,$4,'image/png','Budget logo',2,2,now()) RETURNING id::text`, workspaceID, object.Key, object.SHA256, object.Size)
	t.Cleanup(func() {
		if _, err := pool.Exec(ctx, `UPDATE help_centers SET (`+brandColumns+`) = (SELECT `+brandColumns+` FROM jsonb_populate_record(NULL::help_centers, $2::jsonb))
			WHERE workspace_id=$1`, workspaceID, saved); err != nil {
			t.Errorf("put the help center back: %v", err)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM kb_media WHERE id=$1`, logo); err != nil {
			t.Errorf("remove the logo: %v", err)
		}
	})
	if _, err := pool.Exec(ctx, `UPDATE help_centers SET logo_media_id=$2, favicon_media_id=$2, logo_alt='KB Budget', linkback_url='https://budget.example/',
		contact_url='mailto:help@budget.example', contact_phone='+1 (555) 010-2030', color_primary='#0b5cad', color_header='#0b5cad',
		color_header_text='#ffffff', color_background='#ffffff', color_text='#1f2328', color_link='#0b5cad', color_footer='#f6f8fa',
		body_font='humanist-sans', heading_font='transitional-serif', custom_css=repeat(E'.budget-rule a:hover{border-bottom:2px solid #0b5cad}\n', 600),
		header_links=(SELECT jsonb_agg(jsonb_build_object('label', rpad('Header link '||n, 40, '.'), 'url', 'https://budget.example/header/'||n)) FROM generate_series(1,5) n),
		footer_links=(SELECT jsonb_agg(jsonb_build_object('label', rpad('Footer link '||n, 40, '.'), 'url', 'https://budget.example/footer/'||n)) FROM generate_series(1,10) n),
		social_links='{"x":"https://x.com/budget","linkedin":"https://www.linkedin.com/company/budget","facebook":"https://www.facebook.com/budget",
			"youtube":"https://www.youtube.com/@budget","github":"https://github.com/budget","instagram":"https://www.instagram.com/budget"}',
		show_article_counts=true, show_author=true, content_version=content_version+1 WHERE workspace_id=$1`, workspaceID, logo); err != nil {
		t.Fatal(err)
	}
	// Every article has an author with a public name, so each article page reads it (show_author).
	author := queryString(t, pool, `SELECT id::text FROM agents WHERE workspace_id=$1 ORDER BY created_at LIMIT 1`, workspaceID)
	savedName := queryString(t, pool, `SELECT coalesce(public_name,'') FROM agents WHERE id=$1`, author)
	t.Cleanup(func() {
		if _, err := pool.Exec(ctx, `UPDATE kb_articles SET author_agent_id=NULL WHERE workspace_id=$1`, workspaceID); err != nil {
			t.Errorf("remove the authors: %v", err)
		}
		if _, err := pool.Exec(ctx, `UPDATE agents SET public_name=NULLIF($2,'') WHERE id=$1`, author, savedName); err != nil {
			t.Errorf("put the public name back: %v", err)
		}
	})
	if _, err := pool.Exec(ctx, `UPDATE agents SET public_name='Budget Author' WHERE id=$1`, author); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE kb_articles SET author_agent_id=$2 WHERE workspace_id=$1`, workspaceID, author); err != nil {
		t.Fatal(err)
	}
	return logo
}

// TestHelpCenterHostileArticlesLatencyBudget holds an article page to the same budget, its first
// (cold) render included, when its text is built to be slow to parse (docs/internals/help-center.md,
// Traps): deep nesting, open links, same-named headings and Linkify's e-mail search are tamed.
func TestHelpCenterHostileArticlesLatencyBudget(t *testing.T) {
	api, service, _, _ := testAPIWithStorage(t)
	site := helpCenterSite(api)
	admin := createSession(t, api, service, "Help Hostile", "admin@help-hostile.example.com")
	slug := workspaceSlug(t, api, admin)
	enableHelpCenter(t, api, admin, "", true)
	collection := kbCollection(t, api, admin, map[string]any{"name": "Hostile"})
	bodies := map[string]string{
		"quotes":         strings.Repeat(">", 100000),
		"spaced quotes":  strings.Repeat("> ", 50000),
		"ordered lists":  strings.Repeat("1. ", 33333),
		"bullet lists":   strings.Repeat("+ ", 50000),
		"mixed":          strings.Repeat("> 1. - ", 14285),
		"quoted players": strings.Repeat("> <iframe src=\"https://player.vimeo.com/video/1\"></iframe>\n", 1500),
		"same headings":  strings.Repeat("# a\n", 25000),
		"setext":         strings.Repeat("a\n---\n", 16666),
		"open links":     strings.Repeat("[a](", 25000),
		"open images":    strings.Repeat("![](", 20000),
		"emphasis":       strings.Repeat("*a", 50000),
		"strong":         strings.Repeat("**a", 33333),
		// Code blocks: a language name chroma does not know made it scan every lexer (3 to 15 ms a
		// block), and some lexers take seconds on a few kilobytes of crafted code.
		"unknown languages":      strings.Repeat("```x\n```\n", 11000),
		"long unknown languages": strings.Repeat("```"+strings.Repeat("q", 32)+"\n```\n", 2400),
		"many short blocks":      strings.Repeat("```go\na\n```\n", 8000),
		"long known blocks":      strings.Repeat("```yaml\n"+strings.Repeat("key: value # note\n", 444)+"```\n", 12),
		"c newlines":             strings.Repeat("```c\n"+strings.Repeat("\n", 7999)+"```\n", 12),
		"java newlines":          strings.Repeat("```java\n"+strings.Repeat("\n", 7999)+"```\n", 12),
		"yaml colons":            strings.Repeat("```yaml\n"+strings.Repeat(":", 8000)+"\n```\n", 12),
		"json slashes":           strings.Repeat("```json\n"+strings.Repeat("/", 8000)+"\n```\n", 12),
		"many answers":           "## a?\n\n" + strings.Repeat("b\n\n", 33000) + "## c?\n\nd",
		"empty headings":         strings.Repeat("##\n", 33000),
		"escaped answers":        "## a?\n\n" + strings.Repeat("\\*&amp;\n\n", 11000) + "## c?\n\nd",
	}
	for name, body := range bodies {
		// The first visit renders the text cold: it is held to the budget too, and must be the
		// rendered page, not the text shown while a render runs late. One visit is one sample, and a busy
		// runner can only make it slower, so a visit over the budget is measured again on a new article of
		// the same shape: text that is slow to render is over it every time (#795).
		var path, first string
		for attempt := 1; ; attempt++ {
			text := body
			if attempt > 1 { // other last characters, or the page kept from the first visit would answer
				text = body[:len(body)-4] + fmt.Sprintf("%4d", attempt)
			}
			article := kbArticle(t, api, admin, map[string]any{"collection_id": collection.ID, "title": fmt.Sprintf("%s %d", name, attempt),
				"body_md": text, "status": "published"})
			path = fmt.Sprintf("/help/%s/a/%d-%s", slug, article.Number, article.Slug)
			started := time.Now()
			first = visit(site, path, "198.51.100.250").Body.String()
			cold := time.Since(started)
			t.Logf("help center hostile %s cold=%s", name, cold)
			if cold <= inboxLatencyBudget && !strings.Contains(first, `class="plain-note"`) {
				break
			}
			if attempt == 3 {
				t.Errorf("help center hostile %s rendered cold in %s (budget %s), over it %d times", name, cold, inboxLatencyBudget, attempt)
				break
			}
		}
		// Colouring multiplies a block's HTML by up to 18; the article's limit on coloured code keeps
		// this page of 96,000 characters of YAML under 400,000 bytes (all of it coloured is 1.7 MB).
		if name == "long known blocks" && len(first) > 400_000 {
			t.Errorf("help center hostile %s page is %d bytes, over 400,000", name, len(first))
		}
		// 20 visits each, not 50, since this gate shares its CI runner with every other latency gate.
		p95 := helpCenterPercentile(t, site, path, 20)
		t.Logf("help center hostile %s p95=%s", name, p95)
		if p95 > inboxLatencyBudget {
			t.Errorf("help center hostile %s p95 %s exceeds %s", name, p95, inboxLatencyBudget)
		}
	}
}

// The rendered pages kept in memory are per workspace: two help centers with the same article text
// each show their own image addresses.
func TestHelpCenterRenderedPagesAreNeverSharedAcrossWorkspaces(t *testing.T) {
	api, service, _, _ := testAPIWithStorage(t)
	site := helpCenterSite(api)
	body := "![Screen](/api/v1/kb/images/0b6f8a8e-3c4d-4e5f-8a9b-0c1d2e3f4a5b)"
	slugs := map[string]string{}
	for _, name := range []string{"Render One", "Render Two"} {
		admin := createSession(t, api, service, name, "admin@"+strings.ReplaceAll(strings.ToLower(name), " ", "-")+".example.com")
		slugs[name] = workspaceSlug(t, api, admin)
		enableHelpCenter(t, api, admin, "", true)
		collection := kbCollection(t, api, admin, map[string]any{"name": "Guides"})
		kbArticle(t, api, admin, map[string]any{"collection_id": collection.ID, "title": "Same", "body_md": body, "status": "published"})
	}
	for round := range 2 {
		for name, slug := range slugs {
			page := visit(site, "/help/"+slug+"/a/1-same", fmt.Sprintf("198.51.100.%d", 200+round)).Body.String()
			for other, otherSlug := range slugs {
				if holds := strings.Contains(page, "/help/"+otherSlug+"/images/"); holds != (other == name) {
					t.Errorf("round %d: %s's page holding %s's image address = %v", round, name, other, holds)
				}
			}
		}
	}
}

// helpCenterP95 loads path 50 times, each from its own address so the per-address limits stay out of
// the measurement, and returns the 95th percentile.
func helpCenterP95(t *testing.T, site http.Handler, path string) time.Duration {
	t.Helper()
	return helpCenterPercentile(t, site, path, 50)
}

// helpCenterPercentile loads path visits times and returns the 95th percentile.
func helpCenterPercentile(t *testing.T, site http.Handler, path string, visits int) time.Duration {
	t.Helper()
	durations := make([]time.Duration, visits)
	for index := range durations {
		started := time.Now()
		response := visit(site, path, fmt.Sprintf("198.51.100.%d", index+1))
		durations[index] = time.Since(started)
		if response.Code != http.StatusOK {
			t.Fatalf("GET %s status=%d body=%.300s", path, response.Code, response.Body.String())
		}
	}
	sort.Slice(durations, func(left, right int) bool { return durations[left] < durations[right] })
	return durations[(visits*95+99)/100-1]
}

// TestHelpCenterThemePreviewLatencyBudget holds the preview a person waits for after each pause in
// typing to the inbox budget on the shared fixture: workspace A's home page, and its first published
// article (100,000 characters), with a full candidate brand. The article is timed cold (its first
// render: the fixture's server is new and has rendered nothing) and warm.
func TestHelpCenterThemePreviewLatencyBudget(t *testing.T) {
	api, pool, token, slug := sharedKBBudget(t)
	storage, err := attachments.NewLocalDisk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	logo := brandKBBudget(t, pool, storage, slug)
	theme := map[string]any{"logo_media_id": logo, "favicon_media_id": logo, "logo_alt": "KB Budget", "linkback_url": "https://budget.example/",
		"contact_url": "mailto:help@budget.example", "contact_phone": "+1 (555) 010-2030",
		"colors":    map[string]any{"primary": "#0b5cad", "header": "#0b5cad", "header_text": "#ffffff", "background": "#ffffff", "text": "#1f2328", "link": "#0b5cad", "footer": "#f6f8fa"},
		"body_font": "humanist-sans", "heading_font": "transitional-serif",
		"header_links": budgetLinks("Header", 5), "footer_links": budgetLinks("Footer", 10),
		"social_links": map[string]any{"x": "https://x.com/budget", "linkedin": "https://www.linkedin.com/company/budget", "facebook": "https://www.facebook.com/budget",
			"youtube": "https://www.youtube.com/@budget", "github": "https://github.com/budget", "instagram": "https://www.instagram.com/budget"},
		"show_article_counts": true}
	call := func(page string) (time.Duration, string) {
		t.Helper()
		started := time.Now()
		response := request(t, api, http.MethodPost, previewPath, map[string]any{"page": page, "theme": theme}, token, nil)
		elapsed := time.Since(started)
		if response.Code != http.StatusOK {
			t.Fatalf("preview %s status=%d body=%.300s", page, response.Code, response.Body.String())
		}
		return elapsed, response.Body.String()
	}
	// The first article preview renders the text cold: it is held to the budget, as the hostile
	// articles' first visits are, and must be the rendered page, not the text shown while a render
	// runs late.
	cold, first := call("article")
	t.Logf("help center preview article cold=%s (%d bytes)", cold, len(first))
	if cold > inboxLatencyBudget || strings.Contains(first, `class="plain-note"`) {
		t.Errorf("help center preview article rendered cold in %s (budget %s)", cold, inboxLatencyBudget)
	}
	for _, page := range []string{"home", "article"} {
		call(page)
		durations := make([]time.Duration, 50)
		size := 0
		for index := range durations {
			var body string
			durations[index], body = call(page)
			size = len(body)
		}
		sort.Slice(durations, func(left, right int) bool { return durations[left] < durations[right] })
		p95 := durations[(len(durations)*95+99)/100-1]
		t.Logf("help center preview %s p95=%s (%d bytes)", page, p95, size)
		if p95 > inboxLatencyBudget {
			t.Errorf("help center preview %s p95 %s exceeds %s", page, p95, inboxLatencyBudget)
		}
	}
}

// TestHelpCenterOldFreshdeskAddressesLatencyBudget holds the old Freshdesk addresses to the same
// budget on the shared fixture, with an import ledger of the size a real migration leaves: in both
// workspaces a kb_article row per article and 25,000 ticket rows under the same Freshdesk ids, so the
// lookup must stay an index probe of (workspace, entity, Freshdesk id). It times a mapped article
// (301), a draft (302 to search), an id nobody imported (302) and a folder (301, which reads the
// collection tree).
func TestHelpCenterOldFreshdeskAddressesLatencyBudget(t *testing.T) {
	_, pool, _, slug := sharedKBBudget(t)
	api, _, _, _ := testAPIOnPool(t, pool, nil)
	site := helpCenterSite(api)
	ctx := context.Background()
	// Registered before anything can stop the test, so the shared fixture never keeps these rows.
	t.Cleanup(func() {
		if _, err := pool.Exec(ctx, `DELETE FROM import_items WHERE source='freshdesk:account:77'`); err != nil {
			t.Errorf("remove the budget ledger: %v", err)
		}
	})
	seeded := time.Now()
	if _, err := pool.Exec(ctx, `INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status)
		SELECT w.id,'freshdesk:account:77','ticket',g::text,NULL,'done' FROM workspaces w, generate_series(1,25000) g WHERE w.name LIKE 'KB Budget %';
		INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status)
		SELECT a.workspace_id,'freshdesk:account:77','kb_article',(900000+a.number)::text,a.id,'done'
		FROM kb_articles a JOIN workspaces w ON w.id=a.workspace_id WHERE w.name LIKE 'KB Budget %';
		INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status)
		SELECT c.workspace_id,'freshdesk:account:77','kb_folder','800001',c.id,'done'
		FROM kb_collections c JOIN workspaces w ON w.id=c.workspace_id WHERE w.name LIKE 'KB Budget %' AND c.slug='budget'`); err != nil {
		t.Fatal(err)
	}
	t.Logf("seeded the import ledger in %s", time.Since(seeded))
	// The index holds the knowledge base rows only, so ticket imports never maintain it.
	var index string
	if err := pool.QueryRow(ctx, `SELECT indexdef FROM pg_indexes WHERE indexname='import_items_source_id_idx' AND schemaname=current_schema()`).Scan(&index); err != nil ||
		!strings.Contains(index, "WHERE") || !strings.Contains(index, "kb_article") {
		t.Errorf("import_items_source_id_idx is not limited to the knowledge base rows (%v): %s", err, index)
	}
	// The store's own lookup is a probe of that index for every entity, even as the generic plan a
	// prepared statement settles on after a few runs.
	// GENERIC_PLAN takes the statement with its $n placeholders unbound, which only the raw protocol sends.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	for _, entity := range []string{"kb_category", "kb_folder", "kb_article"} {
		results, err := conn.Conn().PgConn().Exec(ctx, "EXPLAIN (GENERIC_PLAN) "+store.HelpCenterLegacyTargetSQL(entity)).ReadAll()
		var plan strings.Builder
		for _, result := range results {
			for _, row := range result.Rows {
				plan.Write(row[0])
				plan.WriteByte('\n')
			}
		}
		if err != nil || !strings.Contains(plan.String(), "import_items_source_id_idx") {
			t.Errorf("the %s lookup does not use import_items_source_id_idx (%v):\n%s", entity, err, plan.String())
		}
	}
	base := "/help/" + slug
	paths := []struct {
		name, path string
		status     int
	}{
		{"mapped article", "/support/solutions/articles/901000-article-1000", http.StatusMovedPermanently},
		{"draft article", "/de/support/solutions/articles/901001-article-1001", http.StatusFound},
		{"unknown id", "/support/solutions/articles/42-never-imported", http.StatusFound},
		{"folder", "/support/solutions/folders/800001", http.StatusMovedPermanently},
	}
	// 20 visits each, not 50, since this gate shares its CI runner with every other latency gate.
	for _, old := range paths {
		durations := make([]time.Duration, 20)
		for index := range durations {
			started := time.Now()
			response := visit(site, base+old.path, fmt.Sprintf("198.51.100.%d", index+1))
			durations[index] = time.Since(started)
			if response.Code != old.status {
				t.Fatalf("GET %s status=%d, want %d", old.path, response.Code, old.status)
			}
		}
		sort.Slice(durations, func(left, right int) bool { return durations[left] < durations[right] })
		p95 := durations[(len(durations)*95+99)/100-1]
		t.Logf("help center old address %s p95=%s", old.name, p95)
		if p95 > inboxLatencyBudget {
			t.Errorf("help center old address %s p95 %s exceeds %s", old.name, p95, inboxLatencyBudget)
		}
	}
}
