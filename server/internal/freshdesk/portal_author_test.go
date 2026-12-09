package freshdesk_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

func articlePageFixture(t *testing.T, name string) string {
	t.Helper()
	page, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(page)
}

func (e *importEnv) showAuthor(t *testing.T) (*bool, int64) {
	t.Helper()
	var on *bool
	var version int64
	if err := e.pool.QueryRow(context.Background(), `SELECT show_author, content_version FROM help_centers WHERE workspace_id=$1 AND primary_help_center`,
		e.workspaceID).Scan(&on, &version); err != nil {
		t.Fatalf("read show_author: %v", err)
	}
	return on, version
}

// The old portal named article 101's author (Alice Agent, matched by email) on its page: show_author
// is turned on once, content_version moves, the article keeps its author, and an article whose
// Freshdesk author has no account here is counted: 106 (agent 999, unknown) and the draft 102 (Bob, a
// former agent who was not invited). The page is read without the key.
func TestImportTurnsOnShowAuthorWhenTheOldArticlePageNamedIt(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	env.fake.articlePages = map[string]string{"101": articlePageFixture(t, "portal-article-author.html")}
	_, before := env.showAuthor(t)
	report := env.linkRun(t)
	author := report.PortalHome.Author
	if author == nil || author.State != freshdesk.PortalSettingTurnedOn || author.Unlinked != 2 || !strings.HasPrefix(author.Detail, "turned on, as on the old article page") {
		t.Fatalf("author = %+v", author)
	}
	on, after := env.showAuthor(t)
	if on == nil || !*on || after <= before {
		t.Fatalf("show_author = %v, content_version %d -> %d", on, before, after)
	}
	articles := env.kbArticles(t, env.workspaceID)
	if articles["101"].Author == nil || articles["106"].Author != nil {
		t.Fatalf("authors: 101=%v 106=%v", articles["101"].Author, articles["106"].Author)
	}
	for _, header := range env.fake.portalAuth {
		if header != "" {
			t.Fatalf("an old portal page was read with Authorization %q", header)
		}
	}
	markdown := report.Markdown()
	for _, line := range []string{"- Article author: turned on, as on the old article page", "- 2 articles have no author here: their Freshdesk authors have no account."} {
		if !strings.Contains(markdown, line) {
			t.Errorf("report misses %q:\n%s", line, markdown)
		}
	}
	// A second run finds it set and leaves it.
	again := env.linkRun(t).PortalHome.Author
	if again == nil || again.State != freshdesk.PortalSettingAlreadySet {
		t.Fatalf("second run author = %+v", again)
	}
}

// A setting someone saved is never replaced (Q-B). Settings saved with show_author false while it was
// never set store nothing, so the import still turns it on; turned on, then off, stays off and is
// reported kept.
func TestImportKeepsAShowAuthorSomeoneSet(t *testing.T) {
	ctx := context.Background()
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	env.fake.articlePages = map[string]string{"101": articlePageFixture(t, "portal-article-author.html")}
	db := store.New(env.pool)
	off, on := false, true
	save := func(value *bool) {
		t.Helper()
		if _, err := db.PutHelpCenter(ctx, env.workspaceID, store.HelpCenterChange{Enabled: true, Locale: "en", ShowAuthor: value}); err != nil {
			t.Fatal(err)
		}
	}
	save(&off)
	if stored, _ := env.showAuthor(t); stored != nil {
		t.Fatalf("saving false while unset stored %v", *stored)
	}
	if author := env.linkRun(t).PortalHome.Author; author == nil || author.State != freshdesk.PortalSettingTurnedOn {
		t.Fatalf("after saving off: author = %+v", author)
	}

	kept := newImportEnv(t).withSolutions()
	kept.setHelpCenter(t, true)
	kept.fake.articlePages = env.fake.articlePages
	db = store.New(kept.pool)
	env = kept
	save(&on)
	save(&off)
	author := kept.linkRun(t).PortalHome.Author
	if author == nil || author.State != freshdesk.PortalSettingAlreadySet || author.Detail != "help center settings already had this set, so it was kept." {
		t.Fatalf("after on then off: author = %+v", author)
	}
	if stored, _ := kept.showAuthor(t); stored == nil || *stored {
		t.Fatalf("show_author = %v", stored)
	}
}

// The page without an author line leaves it off; an unreadable page, or no article to check, says why.
func TestImportLeavesShowAuthorOffWhenTheOldPageShowedNone(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	env.fake.articlePages = map[string]string{"101": articlePageFixture(t, "portal-article.html")}
	author := env.linkRun(t).PortalHome.Author
	if author == nil || author.State != freshdesk.PortalSettingNotShown {
		t.Fatalf("author = %+v", author)
	}
	if on, _ := env.showAuthor(t); on != nil {
		t.Fatalf("show_author = %v", *on)
	}

	unread := newImportEnv(t).withSolutions()
	unread.setHelpCenter(t, true)
	author = unread.linkRun(t).PortalHome.Author
	if author == nil || author.State != freshdesk.PortalSettingUnverified || !strings.HasPrefix(author.Detail, "not checked; the article page could not be read") {
		t.Fatalf("unread author = %+v", author)
	}
}

// The page read is that of an article whose author's line is the only place the name can be: the
// lowest-id article whose title holds its author's name (101) is skipped, since the title shows on the
// page, and so is one in a folder only agents see (103, folder Internal); the next one (104) is read.
// Its page shows no author, so the setting stays unset even though the skipped pages would name them.
func TestImportReadsAnArticleWhoseAuthorNameCanOnlyBeTheAuthorLine(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	env.editSolutions(func(fixture map[string]any) {
		fixtureArticle(fixture, "11", 101)["title"] = "Reset your password, by Alice Agent"
	})
	named := articlePageFixture(t, "portal-article-author.html")
	env.fake.articlePages = map[string]string{"101": named, "103": named, "104": articlePageFixture(t, "portal-article.html")}
	author := env.linkRun(t).PortalHome.Author
	if author == nil || author.State != freshdesk.PortalSettingNotShown || !strings.Contains(author.Detail, "/support/solutions/articles/104") {
		t.Fatalf("author = %+v", author)
	}
	if on, _ := env.showAuthor(t); on != nil {
		t.Fatalf("show_author = %v", *on)
	}
}
