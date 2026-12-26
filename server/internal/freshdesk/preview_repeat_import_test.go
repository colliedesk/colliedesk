package freshdesk_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
	"github.com/colliedesk/colliedesk/server/internal/importjobs"
	"github.com/colliedesk/colliedesk/server/internal/tokenseal"
)

// portals writes where each portal's categories are: "5 Hardware store (4): existing Hardware store".
func portals(list []freshdesk.KBPortalHelpCenter) string {
	var parts []string
	for _, portal := range list {
		parts = append(parts, strings.TrimSpace(fmt.Sprintf("%d %s (%d): %s %s", portal.PortalID, portal.PortalName, portal.Categories, portal.Status, portal.HelpCenterName)))
	}
	return strings.Join(parts, "; ")
}

// inAppPreview runs the preview of Settings → Import for a workspace, through its worker, and returns the
// help centers it lists.
func (e *importEnv) inAppPreview(t *testing.T, workspaceID string) string {
	t.Helper()
	ctx := context.Background()
	db, keys := database.New(e.pool), importjobs.NewKeys(tokenseal.Keys{})
	var agentID, slug string
	if err := e.pool.QueryRow(ctx, `SELECT a.id::text, w.slug FROM agents a JOIN workspaces w ON w.id=a.workspace_id WHERE w.id=$1 LIMIT 1`, workspaceID).Scan(&agentID, &slug); err != nil {
		t.Fatal(err)
	}
	job, err := importjobs.NewService(db, keys).Preview(ctx, workspaceID, agentID, "acme.freshdesk.com", e.options().APIKey, importjobs.Options{})
	if err != nil {
		t.Fatal(err)
	}
	worker := importjobs.NewWorker(importjobs.WorkerOptions{DB: db, Pool: e.pool, Keys: keys, Interval: time.Hour, Lease: time.Minute,
		Configure: func(options *freshdesk.Options) {
			network := e.options()
			network.WorkspaceSlug, network.OnProgress = options.WorkspaceSlug, options.OnProgress
			*options = network
		}})
	if err := worker.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	worker.Wait()
	var state, reason, raw string
	if err := e.pool.QueryRow(ctx, `SELECT state, COALESCE(error_message, ''), COALESCE(preview::text, '{}') FROM import_jobs WHERE id=$1`, job.ID).Scan(&state, &reason, &raw); err != nil {
		t.Fatal(err)
	}
	if state != importjobs.StatePreviewed {
		t.Fatalf("preview ended %s: %s", state, reason)
	}
	var preview freshdesk.PreviewResult
	if err := json.Unmarshal([]byte(raw), &preview); err != nil {
		t.Fatal(err)
	}
	return portals(preview.HelpCenters)
}

// The preview of an account imported before says what the import then does: each portal keeps the help
// center an earlier run gave it, whichever has the most categories now, and only a new portal gets one.
func TestThePreviewOfARepeatImportListsWhatTheRunDoes(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.editSolutions(twoPortals)
	if got := env.inAppPreview(t, env.workspaceID); got != "6 Help desk (3): primary; 5 Hardware store (2): planned" {
		t.Fatalf("first preview = %s", got)
	}
	env.mustRun(t)
	if _, err := env.pool.Exec(context.Background(), `UPDATE help_centers SET name='Acme help' WHERE workspace_id=$1 AND primary_help_center`, env.workspaceID); err != nil {
		t.Fatal(err)
	}
	other, _, err := env.auth.CreateWorkspace(context.Background(), "Other Team", "bob@other.example")
	if err != nil {
		t.Fatal(err)
	}
	// Freshdesk now shows the most categories on the Hardware store, and has a portal more.
	env.editSolutions(func(fixture map[string]any) {
		twoPortals(fixture)
		addCategory(fixture, 5, "Scanners", 51, "Scanners", 0, "")
		addCategory(fixture, 6, "Cables", 61, "Cables", 0, "")
		addCategory(fixture, 7, "Partners", 71, "Partners", 0, "")
		setPortals(fixture, []any{5.0, 6.0}, []any{6.0}, []any{5.0}, []any{6.0}, []any{5.0}, []any{5.0}, []any{7.0})
		fixture["ticket_forms"] = portalForms(map[float64]string{5: "Hardware store", 6: "Help desk", 7: "Partner portal"})
	})
	want := "6 Help desk (3): primary Acme help; 5 Hardware store (4): existing Hardware store; 7 Partner portal (1): planned"
	if got := env.inAppPreview(t, env.workspaceID); got != want {
		t.Errorf("repeat preview = %s\nwant %s", got, want)
	}
	if n := len(env.helpCenters(t)); n != 2 {
		t.Errorf("the preview changed the help centers: %d, want 2", n)
	}
	// A workspace that never imported the account gets the mapping of a first run.
	if got := env.inAppPreview(t, other.ID); got != "5 Hardware store (4): primary; 6 Help desk (3): planned; 7 Partner portal (1): planned" {
		t.Errorf("another workspace's preview = %s", got)
	}
	report := env.mustRun(t)
	if got := reportedPortals(report); got != "6:primary, 5:existing, 7:created" {
		t.Fatalf("the run did %s", got)
	}
	// A help center the team deleted is not made again: its portal goes on the primary, in the run too.
	for _, center := range env.helpCenters(t) {
		if center.Name == "Hardware store" {
			if _, err := env.pool.Exec(context.Background(), `UPDATE help_centers SET deleted_at=now() WHERE id=$1`, center.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := env.inAppPreview(t, env.workspaceID); !strings.Contains(got, "5 Hardware store (4): trashed") || !strings.Contains(got, "7 Partner portal (1): existing Partner portal") {
		t.Errorf("preview after the team deleted a help center = %s", got)
	}
	if got := reportedPortals(env.mustRun(t)); got != "6:primary, 5:trashed, 7:existing" {
		t.Errorf("the run after it did %s", got)
	}
}
