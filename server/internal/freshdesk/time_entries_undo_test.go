package freshdesk_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/channels/registry"
	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// timeWork is the store and the workspace's agent after an import, to log and change time as a person.
func timeWork(t *testing.T, env *importEnv) (*store.Store, store.TimeViewer) {
	t.Helper()
	data := store.New(env.pool).WithChannels(registry.New(registry.Config{}))
	var alice string
	if err := env.pool.QueryRow(context.Background(), `SELECT id::text FROM agents WHERE workspace_id=$1 ORDER BY created_at LIMIT 1`, env.workspaceID).Scan(&alice); err != nil {
		t.Fatal(err)
	}
	return data, store.TimeViewer{AgentID: alice, CanWrite: true, Manage: true}
}

// entryOf is "conversation|minutes|note|deleted" of an imported time entry.
func entryOf(t *testing.T, env *importEnv, freshdeskID string) string {
	t.Helper()
	var row string
	if err := env.pool.QueryRow(context.Background(), `SELECT conversation_id::text||'|'||minutes||'|'||note||'|'||(deleted_at IS NOT NULL)::text
		FROM time_entries WHERE workspace_id=$1 AND id=$2`, env.workspaceID, env.target(t, "time_entry", freshdeskID)).Scan(&row); err != nil {
		t.Fatal(err)
	}
	return row
}

func undoImport(t *testing.T, env *importEnv) freshdesk.UndoResult {
	t.Helper()
	result, err := freshdesk.Undo(context.Background(), env.pool, env.storage, freshdesk.UndoOptions{WorkspaceSlug: "acme-support"})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestUndoKeepsAConversationWithTimeLoggedHere(t *testing.T) {
	env := newImportEnv(t)
	env.mustRun(t)
	data, alice := timeWork(t, env)
	ctx := context.Background()
	logged := env.target(t, "ticket", "2")
	if _, err := data.LogTime(ctx, env.workspaceID, logged, store.NewTimeEntry{Minutes: 10, Billable: true, ExecutedAt: time.Now()}, alice); err != nil {
		t.Fatal(err)
	}
	// Time logged here and deleted again keeps nothing.
	gone := env.target(t, "ticket", "3")
	entry, err := data.LogTime(ctx, env.workspaceID, gone, store.NewTimeEntry{Minutes: 7, ExecutedAt: time.Now()}, alice)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := data.DeleteTimeEntry(ctx, env.workspaceID, gone, entry.ID, alice); err != nil {
		t.Fatal(err)
	}

	result := undoImport(t, env)

	if strings.Join(result.KeptConversationTickets, ",") != "2" {
		t.Fatalf("kept conversations = %v, want ticket 2 alone", result.KeptConversationTickets)
	}
	var minutes int
	if err := env.pool.QueryRow(ctx, `SELECT COALESCE(sum(minutes),0) FROM time_entries WHERE workspace_id=$1 AND conversation_id=$2 AND deleted_at IS NULL`,
		env.workspaceID, logged).Scan(&minutes); err != nil || minutes != 10 {
		t.Fatalf("time logged here after the undo = %d, %v, want 10", minutes, err)
	}
	if !strings.Contains(result.Markdown(), "Conversations kept because they have messages written or time logged or changed after the import (Freshdesk ticket ids): 2") {
		t.Fatalf("the report does not say why the conversation stayed:\n%s", result.Markdown())
	}
}

func TestUndoKeepsAConversationWhoseImportedTimeWasEdited(t *testing.T) {
	env := newImportEnv(t)
	env.mustRun(t)
	data, alice := timeWork(t, env)
	minutes := 45
	if _, err := data.UpdateTimeEntry(context.Background(), env.workspaceID, env.target(t, "ticket", "6"), env.target(t, "time_entry", "8003"),
		store.TimeEntryChange{Minutes: &minutes}, alice); err != nil {
		t.Fatal(err)
	}

	result := undoImport(t, env)

	// Ticket 1 has imported time nobody changed: it goes with the import.
	if strings.Join(result.KeptConversationTickets, ",") != "6" {
		t.Fatalf("kept conversations = %v, want ticket 6 alone", result.KeptConversationTickets)
	}
	if got := entryOf(t, env, "8003"); !strings.Contains(got, "|45|Vendor follow-up|false") {
		t.Fatalf("the edited entry after the undo = %s", got)
	}
}

func TestRerunNeitherOverwritesNorRestoresTime(t *testing.T) {
	env := newImportEnv(t)
	watermark := importThenWatermark(t, env)
	data, alice := timeWork(t, env)
	ctx := context.Background()
	first := env.target(t, "ticket", "1")
	note, minutes := "Fixed here", 5
	if _, err := data.UpdateTimeEntry(ctx, env.workspaceID, first, env.target(t, "time_entry", "8001"),
		store.TimeEntryChange{Note: &note, Minutes: &minutes}, alice); err != nil {
		t.Fatal(err)
	}
	if _, err := data.DeleteTimeEntry(ctx, env.workspaceID, first, env.target(t, "time_entry", "8002"), alice); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprint(entryOf(t, env, "8001"), " ", entryOf(t, env, "8002"), " ", env.count(t, "time_entries"))

	env.mustRun(t)
	env.fake.change(func(c *fakeChanges) { c.tickets["1"] = map[string]any{"updated_at": syncAfter} })
	env.syncPass(t, watermark, nil)

	if got := fmt.Sprint(entryOf(t, env, "8001"), " ", entryOf(t, env, "8002"), " ", env.count(t, "time_entries")); got != want {
		t.Fatalf("time after a rerun and a sync = %s, want %s", got, want)
	}
}

// A company an agent cleared is stored as empty text, so an import that knows the company does not
// write it back: neither over a contact cleared before the import nor on a later sync.
func TestAClearedCompanyStaysClearedAfterASync(t *testing.T) {
	env := newImportEnv(t)
	ctx := context.Background()
	data := store.New(env.pool).WithChannels(registry.New(registry.Config{}))
	carol, err := data.CreateContact(ctx, env.workspaceID, "Carol (existing)", "carol@globex.example")
	if err != nil {
		t.Fatal(err)
	}
	none := ""
	if _, err := data.UpdateContact(ctx, env.workspaceID, carol.ID, nil, &none); err != nil {
		t.Fatal(err)
	}
	company := func() string {
		t.Helper()
		var organization *string
		if err := env.pool.QueryRow(ctx, `SELECT organization FROM contacts WHERE workspace_id=$1 AND id=$2`, env.workspaceID, carol.ID).Scan(&organization); err != nil {
			t.Fatal(err)
		}
		if organization == nil {
			return "NULL"
		}
		return "'" + *organization + "'"
	}

	watermark := importThenWatermark(t, env)
	if got := company(); got != "''" {
		t.Fatalf("company after the import = %s, want it still cleared", got)
	}
	env.mustRun(t)
	changeTicket6(env)
	env.syncPass(t, watermark, nil)
	if got := company(); got != "''" {
		t.Fatalf("company after a rerun and a sync = %s, want it still cleared", got)
	}
	read, err := data.GetContact(ctx, env.workspaceID, carol.ID)
	if err != nil || read.Organization != nil {
		t.Fatalf("a cleared company reads as %v, %v, want null", read.Organization, err)
	}
}
