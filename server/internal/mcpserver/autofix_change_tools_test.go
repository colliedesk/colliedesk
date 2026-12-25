package mcpserver_test

import (
	"context"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/autofix"
)

// A person's changes to a fix are one tool: link and unlink a pull request, mark and unmark a release.
func TestFixUpdateLinksAPullRequestAndMarksARelease(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Fix Update Desk", "admin@fix-update.example.com")
	conversation, fixID := e.seedFix(w, "Checkout button", "It does nothing")
	session := e.connect(w.adminTier, "")
	if _, err := e.pool.Exec(context.Background(), `UPDATE fix_attempts SET state = 'sent' WHERE id = $1`, fixID); err != nil {
		t.Fatal(err)
	}

	if message := e.fails(session, "colliedesk_fix_update", map[string]any{"fix_id": fixID, "action": "link_pr"}); !strings.Contains(message, "url") {
		t.Errorf("link_pr without url: %q", message)
	}
	pr := "https://github.com/acme/shop/pull/7"
	linked := e.ok(session, "colliedesk_fix_update", map[string]any{"fix_id": fixID, "action": "link_pr", "url": pr})
	if at(t, linked, "fix", "pr_url") != pr || at(t, linked, "fix", "state") != "pr_open" {
		t.Fatalf("linked = %v", linked)
	}
	if unlinked := e.ok(session, "colliedesk_fix_update", map[string]any{"fix_id": fixID, "action": "unlink_pr"}); at(t, unlinked, "fix", "pr_url") != nil {
		t.Fatalf("unlinked = %v", unlinked)
	}

	if _, err := e.pool.Exec(context.Background(), `UPDATE fix_attempts SET state = 'merged', merged_at = now() WHERE id = $1`, fixID); err != nil {
		t.Fatal(err)
	}
	if deployed := e.ok(session, "colliedesk_fix_update", map[string]any{"fix_id": fixID, "action": "mark_deployed"}); at(t, deployed, "fix", "state") != "deployed" {
		t.Fatalf("deployed = %v", deployed)
	}
	if back := e.ok(session, "colliedesk_fix_update", map[string]any{"fix_id": fixID, "action": "unmark_deployed"}); at(t, back, "fix", "state") != "merged" {
		t.Fatalf("unmarked = %v", back)
	}
	refusedWithoutPermission(t, e, w.read, "colliedesk_fix_update", map[string]any{"fix_id": fixID, "action": "mark_deployed"})

	// One conversation's fixes come from the same list tool.
	listed := e.ok(e.connect(w.read, ""), "colliedesk_fixes_list", map[string]any{"conversation_id": conversation})
	if fixes := listed["fixes"].([]any); len(fixes) != 1 || at(t, fixes[0], "id") != fixID {
		t.Fatalf("fixes of the conversation = %v", listed)
	}
	if message := e.fails(session, "colliedesk_fixes_list", map[string]any{"conversation_id": conversation, "group": "done"}); !strings.Contains(message, "conversation_id") {
		t.Errorf("conversation_id with a filter: %q", message)
	}
}

// A coding agent is turned on and off by one tool, and a repository's notes switch is part of its update.
func TestCodingAgentSetAndRepoUpdateChangeTheSettings(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Coding Agent Desk", "admin@coding-agent.example.com")
	e.seedFix(w, "Title", "Body")
	session := e.connect(w.adminTier, "")

	if message := e.fails(session, "colliedesk_coding_agent_set", map[string]any{"kind": "claude_issue", "enabled": true}); !strings.Contains(message, "consent_version") {
		t.Errorf("turning on without consent: %q", message)
	}
	on := e.ok(session, "colliedesk_coding_agent_set", map[string]any{"kind": "claude_issue", "enabled": true, "consent_version": autofix.ConsentVersion})
	if at(t, on, "coding_agent", "enabled") != true {
		t.Fatalf("on = %v", on)
	}
	if off := e.ok(session, "colliedesk_coding_agent_set", map[string]any{"kind": "claude_issue", "enabled": false}); at(t, off, "coding_agent", "enabled") != false {
		t.Fatalf("off = %v", off)
	}

	var repoID string
	if err := e.pool.QueryRow(context.Background(), `SELECT id::text FROM autofix_repos WHERE workspace_id = $1`, w.id).Scan(&repoID); err != nil {
		t.Fatal(err)
	}
	if message := e.fails(session, "colliedesk_autofix_repo_update", map[string]any{"repo_id": repoID}); !strings.Contains(message, "include_notes") {
		t.Errorf("nothing to change: %q", message)
	}
	both := e.ok(session, "colliedesk_autofix_repo_update", map[string]any{"repo_id": repoID, "include_notes": true, "default_connector": "cursor_api"})
	if at(t, both, "repo", "include_notes") != true || at(t, both, "repo", "default_connector") != "cursor_api" {
		t.Fatalf("notes and connector = %v", both)
	}
	if off := e.ok(session, "colliedesk_autofix_repo_update", map[string]any{"repo_id": repoID, "include_notes": false}); at(t, off, "repo", "include_notes") != false {
		t.Fatalf("notes off = %v", off)
	}
	refusedWithoutPermission(t, e, w.read, "colliedesk_autofix_repo_update", map[string]any{"repo_id": repoID, "include_notes": true})
}
