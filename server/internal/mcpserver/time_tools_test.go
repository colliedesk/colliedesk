package mcpserver_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestTimeEntrySaveLogsAndChangesTime(t *testing.T) {
	e := newEnv(t)
	f := seedInbox(t, e)
	session := e.connect(f.w.adminTier, "")

	logged := e.ok(session, "colliedesk_time_entry_save", map[string]any{"conversation_id": f.c1, "minutes": 25, "note": "Called"})
	if at(t, logged, "entry", "minutes") != float64(25) || at(t, logged, "entry", "billable") != true || at(t, logged, "total_minutes") != float64(25) {
		t.Fatalf("logged = %v", logged)
	}
	entry := at(t, logged, "entry", "id").(string)
	changed := e.ok(session, "colliedesk_time_entry_save", map[string]any{"conversation_id": f.c1, "entry_id": entry, "minutes": 40, "billable": false})
	if at(t, changed, "total_minutes") != float64(40) || at(t, changed, "entry", "billable") != false ||
		at(t, changed, "entry", "untrusted_customer_content", "note") != "Called" {
		t.Fatalf("changed = %v", changed)
	}
	if message := e.fails(session, "colliedesk_time_entry_save", map[string]any{"conversation_id": f.c1}); !strings.Contains(message, "minutes") {
		t.Errorf("logging without minutes: %q", message)
	}
	if message := e.fails(session, "colliedesk_time_entry_save", map[string]any{"conversation_id": f.otherConvID, "minutes": 5}); !strings.Contains(message, "No conversation") {
		t.Errorf("another workspace's conversation: %q", message)
	}
	if message := e.fails(e.connect(f.w.read, ""), "colliedesk_time_entry_save", map[string]any{"conversation_id": f.c1, "minutes": 5}); !strings.Contains(message, "conversations:update") {
		t.Errorf("a read token: %q", message)
	}
}

func TestTimeEntryDeleteAndRestore(t *testing.T) {
	e := newEnv(t)
	f := seedInbox(t, e)
	session := e.connect(f.w.adminTier, "")
	entry := at(t, e.ok(session, "colliedesk_time_entry_save", map[string]any{"conversation_id": f.c1, "minutes": 25}), "entry", "id").(string)
	other := e.connect(f.other.adminTier, "")
	theirs := at(t, e.ok(other, "colliedesk_time_entry_save", map[string]any{"conversation_id": f.otherConvID, "minutes": 9}), "entry", "id").(string)

	gone := e.ok(session, "colliedesk_time_entry_delete", map[string]any{"conversation_id": f.c1, "entry_id": entry})
	if at(t, gone, "total_minutes") != float64(0) || at(t, gone, "deleted_count") != float64(1) {
		t.Fatalf("deleted = %v", gone)
	}
	listed := e.ok(session, "colliedesk_time_entries_list", map[string]any{"conversation_id": f.c1})
	if at(t, listed, "deleted_count") != float64(1) || len(at(t, listed, "entries").([]any)) != 0 || !strings.Contains(at(t, listed, "next").(string), "restore") {
		t.Fatalf("list after the delete = %v", listed)
	}
	deleted := e.ok(session, "colliedesk_time_entries_list", map[string]any{"conversation_id": f.c1, "deleted": true})
	if at(t, deleted, "entries", 0, "id") != entry {
		t.Fatalf("deleted entries = %v", deleted)
	}
	back := e.ok(session, "colliedesk_time_entry_delete", map[string]any{"conversation_id": f.c1, "entry_id": entry, "restore": true})
	if at(t, back, "total_minutes") != float64(25) || at(t, back, "deleted_count") != float64(0) {
		t.Fatalf("restored = %v", back)
	}
	for _, args := range []map[string]any{{"conversation_id": f.otherConvID, "entry_id": theirs}, {"conversation_id": f.c1, "entry_id": theirs}} {
		e.fails(session, "colliedesk_time_entry_delete", args)
	}
	if status, body := e.rest(http.MethodGet, "/api/v1/conversations/"+f.otherConvID+"/time-entries", nil, f.other.admin); status != http.StatusOK || len(at(t, body, "items").([]any)) != 1 {
		t.Fatalf("the other workspace's entry after our calls: %d %v", status, body)
	}
}

func TestTimeEntriesExportTotalsAndFile(t *testing.T) {
	e := newEnv(t)
	f := seedInbox(t, e)
	session := e.connect(f.w.adminTier, "")
	e.ok(session, "colliedesk_time_entry_save", map[string]any{"conversation_id": f.c1, "minutes": 25, "note": "ours"})
	e.ok(session, "colliedesk_time_entry_save", map[string]any{"conversation_id": f.c1, "minutes": 5, "billable": false})
	e.ok(e.connect(f.other.adminTier, ""), "colliedesk_time_entry_save", map[string]any{"conversation_id": f.otherConvID, "minutes": 99, "note": "Bravo secret work"})

	out := e.ok(e.connect(f.w.read, ""), "colliedesk_time_entries_export", map[string]any{})
	csv := at(t, out, "untrusted_customer_content", "csv").(string)
	if at(t, out, "total", "minutes") != float64(30) || at(t, out, "total", "billable_minutes") != float64(25) || at(t, out, "rows") != float64(2) ||
		!strings.Contains(csv, "ours") || strings.Contains(csv, "Bravo secret") || at(t, out, "truncated") != false {
		t.Fatalf("export = %v", out)
	}
	if !strings.HasPrefix(at(t, out, "download_path").(string), "/api/v1/time-entries/export.csv") {
		t.Errorf("download_path = %v", at(t, out, "download_path"))
	}
	one := e.ok(session, "colliedesk_time_entries_export", map[string]any{"billable": false, "limit": 1})
	if at(t, one, "total", "minutes") != float64(5) || at(t, one, "rows") != float64(1) {
		t.Fatalf("not billable = %v", one)
	}
	if message := e.fails(session, "colliedesk_time_entries_export", map[string]any{"from": "2026-13-01", "to": "2026-01-01"}); !strings.Contains(message, "from") {
		t.Errorf("a period that is none: %q", message)
	}
}

// companies stops at 500 named ones while total counts every entry: the answer says so, or an agent
// bills from a list that is short.
func TestTimeEntriesExportSaysWhenCompaniesAreNotAll(t *testing.T) {
	e := newEnv(t)
	f := seedInbox(t, e)
	session := e.connect(f.w.adminTier, "")
	few := e.ok(session, "colliedesk_time_entries_export", map[string]any{})
	if strings.Contains(at(t, few, "next").(string), "companies lists") {
		t.Errorf("every company is listed: next = %q", at(t, few, "next"))
	}
	if _, err := e.pool.Exec(context.Background(), `WITH contact AS (
			INSERT INTO contacts(workspace_id,name,email,organization)
			SELECT $1,'c','many'||g||'@example.com','Company '||g FROM generate_series(1,501) g RETURNING id),
		conversation AS (
			INSERT INTO conversations(workspace_id,contact_id,subject) SELECT $1,id,'s' FROM contact RETURNING id)
		INSERT INTO time_entries(workspace_id,conversation_id,minutes,billable,executed_at) SELECT $1,id,2,true,now() FROM conversation`, f.w.id); err != nil {
		t.Fatal(err)
	}
	out := e.ok(session, "colliedesk_time_entries_export", map[string]any{"limit": 1})
	if at(t, out, "total", "minutes") != float64(1002) || at(t, out, "companies_total") != float64(501) || len(at(t, out, "companies").([]any)) != 500 {
		t.Fatalf("export total=%v companies_total=%v", at(t, out, "total"), at(t, out, "companies_total"))
	}
	if next := at(t, out, "next").(string); !strings.Contains(next, "companies lists 500 of 501") || !strings.Contains(next, "total") {
		t.Errorf("next = %q, want it to say companies is not all and total is", next)
	}
}
