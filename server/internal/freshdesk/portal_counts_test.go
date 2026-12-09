package freshdesk_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// portalHomeCounts is the default theme's home page with its knowledge base, each folder showing its
// number of articles.
func portalHomeCounts(t *testing.T) string {
	t.Helper()
	page, err := os.ReadFile("testdata/portal-home-counts.html")
	if err != nil {
		t.Fatal(err)
	}
	return string(page)
}

// articleCounts is the primary help center's show_article_counts (nil: never set) and content version.
func (e *importEnv) articleCounts(t *testing.T) (*bool, int64) {
	t.Helper()
	var on *bool
	var version int64
	err := e.pool.QueryRow(context.Background(), `SELECT show_article_counts, content_version FROM help_centers WHERE workspace_id=$1 AND primary_help_center`,
		e.workspaceID).Scan(&on, &version)
	if err != nil {
		t.Fatalf("read article counts: %v", err)
	}
	return on, version
}

// A portal that showed its folders' counts turns the help center's counts on, even after an admin
// saved the brand without touching the box (the form sends false back, which leaves it unset). Once
// the admin turns them off, a rerun keeps them off and says so.
func TestImportTurnsOnArticleCountsWhenTheOldPortalShowedThem(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	env.fake.portalPage = portalHomeCounts(t)
	ctx := context.Background()
	// The brand form saves false for a box it did not change: the column stays NULL.
	if _, err := store.New(env.pool).PutHelpCenterTheme(ctx, env.workspaceID, domain.HelpCenterTheme{ShowArticleCounts: false}); err != nil {
		t.Fatal(err)
	}
	if on, _ := env.articleCounts(t); on != nil {
		t.Fatalf("a save of false for an unset box stored %v", *on)
	}
	_, before := env.articleCounts(t)
	report := env.linkRun(t)
	section := report.PortalHome
	if section == nil || section.ArticleCounts == nil {
		t.Fatalf("section = %+v", section)
	}
	// Folders 11 and 21 are known and show a number; the category headings never count. Folder 99 is
	// not the account's, and folder 12 is written in a script.
	if got := *section.ArticleCounts; got.State != freshdesk.PortalSettingTurnedOn || got.FoldersSeen != 2 || got.FoldersWithCount != 2 {
		t.Fatalf("article counts = %+v", got)
	}
	on, version := env.articleCounts(t)
	if on == nil || !*on || version <= before {
		t.Fatalf("show_article_counts = %v, content_version %d → %d", on, before, version)
	}
	if !strings.Contains(report.Markdown(), "- Article counts: turned on, as on the old home page (2 of 2 folders).") {
		t.Errorf("markdown:\n%s", report.Markdown())
	}
	encoded, err := json.Marshal(section)
	if err != nil || !strings.Contains(string(encoded), `"article_counts":{"state":"turned_on","detail":"turned on, as on the old home page (2 of 2 folders).","folders_seen":2,"folders_with_count":2}`) {
		t.Errorf("json = %s (%v)", encoded, err)
	}

	if _, err := env.pool.Exec(ctx, `UPDATE help_centers SET show_article_counts=false WHERE workspace_id=$1 AND primary_help_center`, env.workspaceID); err != nil {
		t.Fatal(err)
	}
	_, before = env.articleCounts(t)
	again := env.linkRun(t).PortalHome
	if again == nil || again.ArticleCounts == nil || again.ArticleCounts.State != freshdesk.PortalSettingAlreadySet ||
		!strings.Contains(again.ArticleCounts.Detail, "Brand already had this set, so it was kept.") {
		t.Fatalf("rerun article counts = %+v", again)
	}
	if on, after := env.articleCounts(t); on == nil || *on || after != before {
		t.Fatalf("rerun turned the counts back on: %v, content_version %d → %d", on, before, after)
	}
}

// A home page without a folder list, or whose folders show no number, leaves the setting unset and
// says where to turn it on; a page that cannot be read says it was not checked.
func TestImportLeavesArticleCountsOffWhenTheOldPortalShowedNone(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	env.fake.portalPage = portalHomeFixture(t)
	report := env.linkRun(t)
	got := report.PortalHome.ArticleCounts
	if got == nil || got.State != freshdesk.PortalSettingNotShown || got.FoldersSeen != 0 || !strings.Contains(got.Detail, "lists no folder") ||
		!strings.Contains(got.Detail, "Knowledge base -> Settings -> Brand -> Topics") {
		t.Fatalf("article counts = %+v", got)
	}
	if on, _ := env.articleCounts(t); on != nil {
		t.Fatalf("show_article_counts = %v", *on)
	}

	plain := newImportEnv(t).withSolutions()
	plain.setHelpCenter(t, true)
	page := portalHomeCounts(t)
	page = strings.ReplaceAll(page, ` <span class="item-count">3</span>`, "")
	page = strings.ReplaceAll(page, ` <span class="item-count">1</span>`, "")
	plain.fake.portalPage = page
	report = plain.linkRun(t)
	got = report.PortalHome.ArticleCounts
	// The view-all links still show a number, but never decide alone.
	if got == nil || got.State != freshdesk.PortalSettingNotShown || got.FoldersSeen != 2 || got.FoldersWithCount != 0 {
		t.Fatalf("article counts = %+v", got)
	}
	if !strings.Contains(report.Markdown(), "- Article counts: left off; the old home page showed a number beside 0 of 2 folders. Turn them on in Knowledge base -> Settings -> Brand -> Topics if you want them.") {
		t.Errorf("markdown:\n%s", report.Markdown())
	}
	if on, _ := plain.articleCounts(t); on != nil {
		t.Fatalf("show_article_counts = %v", *on)
	}

	unread := newImportEnv(t).withSolutions()
	unread.setHelpCenter(t, true)
	got = unread.linkRun(t).PortalHome.ArticleCounts
	if got == nil || got.State != freshdesk.PortalSettingUnverified {
		t.Fatalf("article counts = %+v", got)
	}
}
