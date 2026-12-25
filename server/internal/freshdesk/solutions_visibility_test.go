package freshdesk_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
)

// kbCollectionVisibilities lists each collection as "name=visibility", sorted by name.
func (e *importEnv) kbCollectionVisibilities(t *testing.T) string {
	t.Helper()
	var got string
	if err := e.pool.QueryRow(context.Background(), `SELECT string_agg(name||'='||visibility, ' | ' ORDER BY name) FROM kb_collections WHERE workspace_id=$1`,
		e.workspaceID).Scan(&got); err != nil {
		t.Fatal(err)
	}
	return got
}

// kbShownTo lists, sorted, the Freshdesk ids of the articles a view of readers shows.
func (e *importEnv) kbShownTo(t *testing.T, view string) string {
	t.Helper()
	var got string
	if err := e.pool.QueryRow(context.Background(), `SELECT COALESCE(string_agg(a.source_meta->>'freshdesk_id', ',' ORDER BY a.source_meta->>'freshdesk_id'),'')
		FROM `+view+` v JOIN kb_articles a ON a.workspace_id=v.workspace_id AND a.id=v.id WHERE v.workspace_id=$1`, e.workspaceID).Scan(&got); err != nil {
		t.Fatal(err)
	}
	return got
}

func setFolderVisibility(fixture map[string]any, category string, index int, visibility float64) {
	fixture["category_folders"].(map[string]any)[category].([]any)[index].(map[string]any)["visibility"] = visibility
}

// A Freshdesk folder's visibility becomes its collection's: all users everyone, agents agents, bots help
// chat, and any limit to some customers agents, reported per folder. Published articles stay published
// and are shown only where their folders were; a folder flattened beside its parents keeps the most
// restrictive of them.
func TestSolutionsFolderVisibilityBecomesCollectionVisibility(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.editSolutions(func(fixture map[string]any) {
		setFolderVisibility(fixture, "1", 2, 5) // Advanced (111), parent of the flattened Deep (1111): bots
		setFolderVisibility(fixture, "2", 0, 4) // Invoices (21): selected companies
		fixture["subfolders"].(map[string]any)["11"].([]any)[0].(map[string]any)["visibility"] = 5.0
	})
	report := env.mustRun(t)
	if report.Status != freshdesk.StatusOK {
		t.Fatalf("status=%s failures=%+v verification=%+v", report.Status, report.Failures, report.Verification.KnowledgeBase)
	}
	if got := env.kbCollectionVisibilities(t); got != "Advanced=help_chat | Advanced / Deep=help_chat | Basics=everyone | Billing=everyone | "+
		"Getting started=everyone | Internal=agents | Invoices=agents" {
		t.Fatalf("collections = %s", got)
	}
	if got := warningIDs(report, "kb_folder_limited_to_some_customers"); got != "21" {
		t.Fatalf("limited folders = %q, warnings=%+v", got, report.Warnings)
	}
	if markdown := report.Markdown(); !strings.Contains(markdown, "limited to some customers in Freshdesk; kept for agents only until that limit exists here") {
		t.Fatalf("report lacks the limited folder:\n%s", markdown)
	}
	articles := env.kbArticles(t, env.workspaceID)
	for _, id := range []string{"101", "103", "104", "105", "106"} {
		if articles[id].Status != "published" {
			t.Fatalf("article %s = %s, want published", id, articles[id].Status)
		}
	}
	if got := fmt.Sprint(report.KnowledgeBase.Drafts); got != "map[draft_in_freshdesk:[102]]" {
		t.Fatalf("drafts = %s", got)
	}
	if got := env.kbShownTo(t, "kb_public_articles"); got != "101" {
		t.Fatalf("help center articles = %s, want only 101", got)
	}
	if got := env.kbShownTo(t, "kb_help_chat_articles"); got != "101,104,105" {
		t.Fatalf("help chat articles = %s", got)
	}
}

// A folder for logged-in users becomes a collection for signed-in customers (#343), with no warning; under
// a folder for bots it holds both restrictions, agents only. A workspace that imported it as agents only
// before keeps that: an import never shows a collection to more people.
func TestSolutionsLoggedInFolderBecomesSignedInCustomers(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.editSolutions(func(fixture map[string]any) {
		setFolderVisibility(fixture, "1", 2, 5) // Advanced (111), parent of the flattened Deep (1111): bots
		setFolderVisibility(fixture, "2", 0, 2) // Invoices (21): logged-in users
		fixture["subfolders"].(map[string]any)["11"].([]any)[0].(map[string]any)["visibility"] = 5.0
		fixture["subfolders"].(map[string]any)["111"].([]any)[0].(map[string]any)["visibility"] = 2.0 // Deep (1111): logged-in users
	})
	report := env.mustRun(t)
	if report.Status != freshdesk.StatusOK {
		t.Fatalf("status=%s failures=%+v", report.Status, report.Failures)
	}
	if got := env.kbCollectionVisibilities(t); got != "Advanced=help_chat | Advanced / Deep=agents | Basics=everyone | Billing=everyone | "+
		"Getting started=everyone | Internal=agents | Invoices=signed_in" {
		t.Fatalf("collections = %s", got)
	}
	if got := warningIDs(report, "kb_folder_limited_to_some_customers"); got != "" {
		t.Fatalf("a logged-in folder is reported as limited to some customers: %q", got)
	}
	// The help center takes no requests, so nobody can sign in to read them yet: the report says so.
	if got := warningIDs(report, "kb_folder_for_signed_in_customers"); got != "21,1111" {
		t.Fatalf("folders for signed-in customers with Customer requests off = %q, warnings=%+v", got, report.Warnings)
	}
	if _, err := env.pool.Exec(context.Background(), `UPDATE kb_collections SET visibility='agents' WHERE workspace_id=$1 AND name='Invoices'`,
		env.workspaceID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(context.Background(), `INSERT INTO channels(workspace_id,type,name,enabled,help_center_id)
		VALUES($1,'help_center_request','Requests',true,primary_help_center_id($1))`, env.workspaceID); err != nil {
		t.Fatal(err)
	}
	again := env.mustRun(t)
	if got := warningIDs(again, "kb_folder_for_signed_in_customers"); got != "" {
		t.Fatalf("with Customer requests on the report still warns about folders %q", got)
	}
	if got := env.kbCollectionVisibilities(t); !strings.Contains(got, "Invoices=agents") {
		t.Fatalf("an import opened an agents only collection to signed-in customers: %s", got)
	}
}

// A folder restricted in Freshdesk after the import restricts its collection on the next run, with a
// warning; a folder opened up in Freshdesk never opens its collection by itself.
func TestSolutionsAFolderNoLongerPublicRestrictsItsCollection(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.mustRun(t)
	env.editSolutions(func(fixture map[string]any) { setFolderVisibility(fixture, "1", 0, 3) }) // Basics (11): agents
	report := env.mustRun(t)
	if report.Status != freshdesk.StatusOK || warningIDs(report, "kb_collection_restricted") != "11" {
		t.Fatalf("status=%s warnings=%+v", report.Status, report.Warnings)
	}
	if got := env.kbShownTo(t, "kb_public_articles"); got != "106" {
		t.Fatalf("help center articles = %s, want only 106", got)
	}
	if after := env.kbArticles(t, env.workspaceID); after["101"].Status != "published" || len(report.KnowledgeBase.Unpublished) != 0 {
		t.Fatalf("101=%s unpublished=%v", after["101"].Status, report.KnowledgeBase.Unpublished)
	}
	env.editSolutions(nil)
	env.mustRun(t)
	if got := env.kbShownTo(t, "kb_public_articles"); got != "106" {
		t.Fatalf("an import opened Basics again: help center articles = %s", got)
	}
}

// A link to an article kept from the help center has no public page to point at: the import leaves
// it as it was and reports it as not public, whether Freshdesk kept the folder for agents or the team
// restricted its collection here. The old address of such an article is not counted as redirected.
func TestImportLeavesLinksToARestrictedArticleAlone(t *testing.T) {
	env := newImportEnv(t).withLinks()
	env.setHelpCenter(t, true)
	links := env.fake.solutionsEdit
	env.editSolutions(func(fixture map[string]any) {
		links(fixture)
		setFolderVisibility(fixture, "1", 0, 3) // Basics (11), the home of 101: agents
	})
	report := env.linkRun(t)
	reset := env.fake.api.URL + "/support/solutions/articles/101-reset-your-password"
	if body := env.kbArticles(t, env.workspaceID)["106"].Body; !strings.Contains(body, "[reset]("+reset+")") {
		t.Errorf("article 106 links an agents only article:\n%s", body)
	}
	if got := leftReason(report, "kb_article", "106", reset); got != freshdesk.LinkNotPublic {
		t.Errorf("link from 106 to 101 left as %q, want %q; links=%+v", got, freshdesk.LinkNotPublic, report.Links)
	}

	env = newImportEnv(t).withLinks()
	env.setHelpCenter(t, true)
	env.linkRun(t)
	if _, err := env.pool.Exec(context.Background(), `UPDATE kb_collections SET visibility='agents' WHERE workspace_id=$1 AND name='Basics'`,
		env.workspaceID); err != nil {
		t.Fatal(err)
	}
	again := env.linkRun(t)
	unmapped := map[string]string{}
	for _, address := range again.Links.OldAddresses.Unmapped {
		unmapped[address.Path] = address.Reason
	}
	if unmapped["/support/solutions/articles/101"] != freshdesk.LinkNotPublic || unmapped["/support/solutions/folders/11"] != freshdesk.LinkNotPublic {
		t.Errorf("old addresses = %+v, want articles/101 and folders/11 not public", again.Links.OldAddresses)
	}
}

// leftReason is why the import left a link of an item as it was, or "" when it did not.
func leftReason(report *freshdesk.Report, entity, freshdeskID, url string) string {
	if report.Links == nil {
		return ""
	}
	for _, link := range report.Links.Left {
		if link.Entity == entity && link.FreshdeskID == freshdeskID && link.URL == url {
			return link.Reason
		}
	}
	return ""
}
