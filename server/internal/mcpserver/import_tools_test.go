package mcpserver_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// An agent starting an import names the old help center's own domain as a person does in the app.
func TestImportPreviewToolTakesTheOldHelpCenterAddress(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Import Tools Desk", "admin@import-tools.example.com")
	admin := e.connect(w.adminTier, "")
	job := e.ok(admin, "colliedesk_import_preview", map[string]any{"domain": "acme.freshdesk.com", "api_key": "fd-key",
		"old_help_center_domain": "https://Support.Acme.com/"})
	if got := at(t, job, "import", "options", "old_help_center_domain"); got != "support.acme.com" {
		t.Fatalf("import preview options = %v", job)
	}
	_, listed := e.rest(http.MethodGet, "/api/v1/imports", nil, w.admin)
	if !strings.Contains(stringify(listed), `"old_help_center_domain":"support.acme.com"`) {
		t.Fatalf("imports = %v", listed)
	}
}

// An agent written for earlier releases still sends help_center_portal: the preview starts and the
// value is ignored, since every Freshdesk portal now becomes a help center of its own.
func TestImportPreviewToolStillTakesHelpCenterPortal(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Import Old Agent Desk", "admin@import-old-agent.example.com")
	admin := e.connect(w.adminTier, "")
	job := e.ok(admin, "colliedesk_import_preview", map[string]any{"domain": "acme.freshdesk.com", "api_key": "fd-key", "help_center_portal": 5})
	if got := at(t, job, "import", "state"); got != "previewing" {
		t.Fatalf("import preview = %v", job)
	}
}

// An agent reads, without a second call, which help center each Freshdesk portal becomes and became.
func TestImportToolsNameTheHelpCenterOfEachFreshdeskPortal(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Import Portals Desk", "admin@import-portals.example.com")
	admin := e.connect(w.adminTier, "")
	job := e.ok(admin, "colliedesk_import_preview", map[string]any{"domain": "acme.freshdesk.com", "api_key": "fd-key"})
	id, _ := at(t, job, "import", "id").(string)
	// The worker is not running here: the job is written as it leaves a finished import.
	if _, err := e.pool.Exec(context.Background(), `UPDATE import_jobs SET state='finished', phase='full', status='OK', started_at=now(), finished_at=now(),
		preview='{"knowledge_base":"readable","help_centers":[{"portal_id":6,"portal_name":"Help desk","categories":3,"primary":true,"status":"primary"},
			{"portal_id":5,"portal_name":"Hardware store","categories":2,"primary":false,"status":"planned"}]}',
		report='{"status":"OK","knowledge_base":{"help_centers":[{"portal_id":6,"portal_name":"Help desk","help_center_name":"Import Portals Desk","primary":true,"status":"primary"},
			{"portal_id":5,"portal_name":"Hardware store","help_center_name":"Hardware store","handle":"hardware-store","primary":false,"status":"created"}]}}',
		report_markdown='# Freshdesk import: OK' WHERE workspace_id=$1 AND id=$2`, w.id, id); err != nil {
		t.Fatal(err)
	}
	got := stringify(e.ok(admin, "colliedesk_import_get", map[string]any{"import_id": id}))
	if !strings.Contains(got, `"portal_name":"Hardware store"`) || !strings.Contains(got, `"status":"planned"`) {
		t.Fatalf("import get = %s", got)
	}
	report := stringify(e.ok(admin, "colliedesk_import_report", map[string]any{"import_id": id}))
	if !strings.Contains(report, `"handle":"hardware-store"`) || !strings.Contains(report, `"help_center_name":"Hardware store"`) {
		t.Fatalf("import report = %s", report)
	}
}

// Linking a Freshdesk agent and taking the link back are one tool with action link or unlink.
func TestImportPersonLinkLinksAndUnlinksAFreshdeskAgent(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Import People Desk", "admin@import-people.example.com")
	admin := e.connect(w.adminTier, "")
	job := e.ok(admin, "colliedesk_import_preview", map[string]any{"domain": "acme.freshdesk.com", "api_key": "fd-key"})
	id, _ := at(t, job, "import", "id").(string)
	if _, err := e.pool.Exec(context.Background(), `UPDATE import_jobs SET state='finished', phase='full', status='OK', account_source='freshdesk:account:777',
		started_at=now(), finished_at=now() WHERE workspace_id=$1 AND id=$2`, w.id, id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO import_people(workspace_id,source,external_id,name,email,active)
		VALUES($1,'freshdesk:account:777','101','Alice','alice@acme.example',true)`, w.id); err != nil {
		t.Fatal(err)
	}
	_, agents := e.rest(http.MethodGet, "/api/v1/agents", nil, w.admin)
	agentID := at(t, agents["items"].([]any)[0], "id").(string)

	if message := e.fails(admin, "colliedesk_import_person_link", map[string]any{"import_id": id, "freshdesk_agent_id": "101", "action": "link"}); !strings.Contains(message, "agent_id") {
		t.Errorf("link without agent_id: %q", message)
	}
	linked := e.ok(admin, "colliedesk_import_person_link", map[string]any{"import_id": id, "freshdesk_agent_id": "101", "action": "link", "agent_id": agentID})
	if at(t, linked, "person", "linked_agent_id") != agentID {
		t.Fatalf("linked = %v", linked)
	}
	unlinked := e.ok(admin, "colliedesk_import_person_link", map[string]any{"import_id": id, "freshdesk_agent_id": "101", "action": "unlink"})
	if at(t, unlinked, "person", "linked_agent_id") != nil {
		t.Fatalf("unlinked = %v", unlinked)
	}
	refusedWithoutPermission(t, e, w.read, "colliedesk_import_person_link", map[string]any{"import_id": id, "freshdesk_agent_id": "101", "action": "unlink"})
}
