package freshdesk_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// movedPortals is the account an import read before #680 split portals: every category on the Help
// desk (6), the primary portal; the Hardware store (5) shows only Getting started, so its help center is
// made, and is off. twoPortals then moves Hardware to the Hardware store only.
func movedPortals(fixture map[string]any) {
	twoPortals(fixture)
	setPortals(fixture, []any{5.0, 6.0}, []any{6.0}, []any{6.0}, []any{6.0})
}

// turnOn turns help center id ("" the primary) on or off.
func (e *importEnv) turnOn(t *testing.T, id string, on bool) {
	t.Helper()
	query, args := `UPDATE help_centers SET enabled=$2 WHERE workspace_id=$1 AND primary_help_center`, []any{e.workspaceID, on}
	if id != "" {
		query, args = `UPDATE help_centers SET enabled=$2 WHERE workspace_id=$1 AND id=$3`, append(args, id)
	}
	if _, err := e.pool.Exec(context.Background(), query, args...); err != nil {
		t.Fatal(err)
	}
}

// placements lists where collection id is shown: "<help center>:<import|person>", primary first.
func (e *importEnv) placements(t *testing.T, workspaceID, collectionID string) string {
	t.Helper()
	var got string
	if err := e.pool.QueryRow(context.Background(), `SELECT COALESCE(string_agg(CASE WHEN h.primary_help_center THEN 'primary' ELSE h.name END||':'||CASE WHEN p.placed_by_import THEN 'import' ELSE 'person' END,
			', ' ORDER BY h.primary_help_center DESC, h.name), '')
		FROM kb_collection_help_centers p JOIN help_centers h ON h.workspace_id=p.workspace_id AND h.id=p.help_center_id AND h.deleted_at IS NULL
		WHERE p.workspace_id=$1 AND p.collection_id=$2`, workspaceID, collectionID).Scan(&got); err != nil {
		t.Fatal(err)
	}
	return got
}

// offPrimaryMark is the off_primary mark of a category's ledger row.
func (e *importEnv) offPrimaryMark(t *testing.T, categoryID string) string {
	t.Helper()
	var mark string
	if err := e.pool.QueryRow(context.Background(), `SELECT COALESCE(meta->>'off_primary','') FROM import_items WHERE workspace_id=$1 AND entity='kb_category' AND source_id=$2`,
		e.workspaceID, categoryID).Scan(&mark); err != nil {
		t.Fatal(err)
	}
	return mark
}

// showOn saves a collection's "Shown on" as a person does.
func (e *importEnv) showOn(t *testing.T, collectionID string, helpCenterIDs ...string) {
	t.Helper()
	ctx := context.Background()
	var seen time.Time
	if err := e.pool.QueryRow(ctx, `SELECT updated_at FROM kb_collections WHERE workspace_id=$1 AND id=$2`, e.workspaceID, collectionID).Scan(&seen); err != nil {
		t.Fatal(err)
	}
	if _, err := store.New(e.pool).UpdateKBCollection(ctx, e.workspaceID, store.Actor{}, collectionID, seen, store.KBCollectionChange{HelpCenterIDs: &helpCenterIDs}); err != nil {
		t.Fatal(err)
	}
}

func placementNames(list []freshdesk.KBPrimaryPlacement) string {
	var parts []string
	for _, p := range list {
		var centers []string
		for _, center := range p.HelpCenters {
			centers = append(centers, center.Name)
		}
		part := p.Name + "→" + strings.Join(centers, "+")
		if p.Reason != "" {
			part += "(" + p.Reason + ")"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ", ")
}

// importMoved runs the import of movedPortals, then moves Hardware to the Hardware store in Freshdesk. It
// returns the Hardware store's help center and the Hardware collection.
func (e *importEnv) importMoved(t *testing.T) (hardwareStore, hardware string) {
	t.Helper()
	e.editSolutions(movedPortals)
	e.mustRun(t)
	e.editSolutions(twoPortals)
	return e.helpCenters(t)[1].ID, e.target(t, "kb_category", "3")
}

// A category Freshdesk now shows only on another portal leaves the primary help center once its portal's
// help center serves it; the ledger marks it so undo can put it back, and a run after that changes nothing.
func TestARerunTakesACategoryFreshdeskMovedToAnotherPortalOffThePrimary(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	hardwareStore, hardware := env.importMoved(t)
	if got := env.placements(t, env.workspaceID, hardware); got != "primary:import" {
		t.Fatalf("after the first import Hardware is on %s", got)
	}
	env.turnOn(t, "", true)
	env.turnOn(t, hardwareStore, true)
	report := env.mustRun(t)
	if got := placementNames(report.KnowledgeBase.TakenOffPrimary); got != "Hardware→Hardware store" {
		t.Fatalf("taken off the primary: %s; kept: %s", got, placementNames(report.KnowledgeBase.KeptOnPrimary))
	}
	if got := env.placements(t, env.workspaceID, hardware); got != "Hardware store:import" {
		t.Fatalf("Hardware is on %s", got)
	}
	if got := env.topCollections(t, ""); strings.Contains(got, "Hardware") {
		t.Fatalf("primary shows %s", got)
	}
	if got := env.shownTitles(t, hardwareStore); !strings.Contains(got, "Pair the printer") {
		t.Fatalf("hardware store publishes %s", got)
	}
	if mark := env.offPrimaryMark(t, "3"); mark == "" {
		t.Fatal("the ledger does not mark Hardware as taken off the primary")
	}
	if md := report.Markdown(); !strings.Contains(md, "Hardware (Freshdesk category 3) is no longer on the primary help center") {
		t.Fatalf("report:\n%s", md)
	}
	again := env.mustRun(t)
	if len(again.KnowledgeBase.TakenOffPrimary)+len(again.KnowledgeBase.KeptOnPrimary)+len(again.KnowledgeBase.BackOnPrimary) != 0 {
		t.Fatalf("a run after that: taken %s kept %s back %s", placementNames(again.KnowledgeBase.TakenOffPrimary),
			placementNames(again.KnowledgeBase.KeptOnPrimary), placementNames(again.KnowledgeBase.BackOnPrimary))
	}
	if env.offPrimaryMark(t, "3") == "" {
		t.Fatal("a later run dropped the mark")
	}
}

// While the help center Freshdesk moved a category to cannot serve it, the collection stays on the
// primary and the report names the help center to turn on; once it serves, a run takes it off.
func TestACategoryStaysOnThePrimaryUntilItsPortalsHelpCenterServesIt(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	hardwareStore, hardware := env.importMoved(t)
	env.turnOn(t, "", true)
	report := env.mustRun(t)
	if got := placementNames(report.KnowledgeBase.KeptOnPrimary); got != "Hardware→Hardware store(help_center_off)" {
		t.Fatalf("kept: %s; taken: %s", got, placementNames(report.KnowledgeBase.TakenOffPrimary))
	}
	if md := report.Markdown(); !strings.Contains(md, "Hardware store does not serve its address yet") {
		t.Fatalf("report:\n%s", md)
	}
	// On, but served below the primary's address while the primary is off: still kept.
	env.turnOn(t, "", false)
	env.turnOn(t, hardwareStore, true)
	if got := placementNames(env.mustRun(t).KnowledgeBase.KeptOnPrimary); got != "Hardware→Hardware store(help_center_off)" {
		t.Fatalf("kept with the primary off: %s", got)
	}
	// Its own custom domain serves it with the primary off.
	if _, err := env.pool.Exec(context.Background(), `INSERT INTO help_center_domains(workspace_id,help_center_id,hostname,token,claim,status,verified_at)
		VALUES($1,$2,'hardware.acme.example',md5('hardware'),'aaaaaaaaaaaaaaaaaaaaaaaa','active',now())`, env.workspaceID, hardwareStore); err != nil {
		t.Fatal(err)
	}
	if got := placementNames(env.mustRun(t).KnowledgeBase.TakenOffPrimary); got != "Hardware→Hardware store" {
		t.Fatalf("taken with its own domain: %s", got)
	}
	if got := env.placements(t, env.workspaceID, hardware); got != "Hardware store:import" {
		t.Fatalf("Hardware is on %s", got)
	}
}

// A collection a person showed on the primary stays there, and says so; the person's save makes every
// placement it names theirs.
func TestACategoryAPersonShowedOnThePrimaryStaysThere(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	hardwareStore, hardware := env.importMoved(t)
	primary := env.helpCenters(t)[0].ID
	env.showOn(t, hardware, primary, hardwareStore)
	if got := env.placements(t, env.workspaceID, hardware); got != "primary:person, Hardware store:person" {
		t.Fatalf("after the person's save Hardware is on %s", got)
	}
	env.turnOn(t, "", true)
	env.turnOn(t, hardwareStore, true)
	report := env.mustRun(t)
	if got := placementNames(report.KnowledgeBase.KeptOnPrimary); got != "Hardware→(placed_by_person)" {
		t.Fatalf("kept: %s; taken: %s", got, placementNames(report.KnowledgeBase.TakenOffPrimary))
	}
	if md := report.Markdown(); !strings.Contains(md, "Hardware (Freshdesk category 3) stays on the primary help center though Freshdesk shows it only on another portal: "+
		"it was not placed by an import (a person chose where it is shown, or changed the collection before this version, or it was imported from the command line before this version), so the import leaves it.") {
		t.Fatalf("report:\n%s", md)
	}
	if got := env.placements(t, env.workspaceID, hardware); got != "primary:person, Hardware store:person" {
		t.Fatalf("Hardware is on %s", got)
	}
}

// A dry run says which collections an import would take off the primary and writes nothing.
func TestADryRunSaysWhichCollectionsWouldLeaveThePrimary(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	hardwareStore, hardware := env.importMoved(t)
	env.turnOn(t, "", true)
	env.turnOn(t, hardwareStore, true)
	report, err := env.run(t, context.Background(), func(options *freshdesk.Options) { options.DryRun = true })
	if err != nil {
		t.Fatal(err)
	}
	if got := placementNames(report.KnowledgeBase.TakenOffPrimary); got != "Hardware→Hardware store" {
		t.Fatalf("would take off: %s kept %s back %s", got, placementNames(report.KnowledgeBase.KeptOnPrimary), placementNames(report.KnowledgeBase.BackOnPrimary))
	}
	if md := report.Markdown(); !strings.Contains(md, "an import (not this dry run) would do this: Hardware") {
		t.Fatalf("report:\n%s", md)
	}
	if got := env.placements(t, env.workspaceID, hardware); got != "primary:import" {
		t.Fatalf("a dry run moved Hardware to %s", got)
	}
	if env.offPrimaryMark(t, "3") != "" {
		t.Fatal("a dry run marked the ledger")
	}
}

// Freshdesk showing the category on the primary portal again puts the collection back on the primary,
// when the import took it off; one the team took off stays off.
func TestACategoryFreshdeskShowsOnThePrimaryPortalAgainGoesBackOnThePrimary(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	hardwareStore, hardware := env.importMoved(t)
	env.turnOn(t, "", true)
	env.turnOn(t, hardwareStore, true)
	env.mustRun(t)
	env.editSolutions(func(fixture map[string]any) {
		twoPortals(fixture)
		setPortals(fixture, []any{5.0, 6.0}, []any{6.0}, []any{5.0, 6.0}, []any{6.0})
	})
	report := env.mustRun(t)
	if got := placementNames(report.KnowledgeBase.BackOnPrimary); got != "Hardware→Hardware store" {
		t.Fatalf("back on the primary: %s", got)
	}
	if got := env.placements(t, env.workspaceID, hardware); got != "primary:import, Hardware store:import" {
		t.Fatalf("Hardware is on %s", got)
	}
	if env.offPrimaryMark(t, "3") != "" {
		t.Fatal("the mark stayed")
	}
	// The team takes it off the primary themselves: Freshdesk still shows it there, and it stays off.
	env.showOn(t, hardware, hardwareStore)
	if back := env.mustRun(t).KnowledgeBase.BackOnPrimary; len(back) != 0 {
		t.Fatalf("back on the primary after the team took it off: %s", placementNames(back))
	}
	if got := env.placements(t, env.workspaceID, hardware); got != "Hardware store:person" {
		t.Fatalf("Hardware is on %s", got)
	}
}

// Undo puts a collection it keeps back on the primary help center a run took it off; one a person
// placed since stays where they put it, named in the undo report.
func TestUndoPutsACollectionTheImportTookOffThePrimaryBack(t *testing.T) {
	for _, tc := range []struct {
		name    string
		person  bool
		back    int
		kept    string
		placed  string
		mdWants string
	}{
		{"import placed", false, 1, "", "primary:import, Hardware store:import", "Collections back on the primary help center: 1"},
		{"a person placed it since", true, 0, "Hardware", "Hardware store:person", "Collections kept off the primary help center because a person chose where they are shown: Hardware"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newImportEnv(t).withSolutions()
			hardwareStore, hardware := env.importMoved(t)
			env.turnOn(t, "", true)
			env.turnOn(t, hardwareStore, true)
			env.mustRun(t)
			// A custom domain keeps the Hardware store through undo; an edited article keeps Hardware.
			if _, err := env.pool.Exec(context.Background(), `INSERT INTO help_center_domains(workspace_id,help_center_id,hostname,token,claim,status,verified_at)
				VALUES($1,$2,'hardware.acme.example',md5('hardware'),'aaaaaaaaaaaaaaaaaaaaaaaa','active',now())`, env.workspaceID, hardwareStore); err != nil {
				t.Fatal(err)
			}
			env.saveArticleDraft(t, env.target(t, "kb_article", "301"), "Drafted in Colliedesk.")
			if tc.person {
				env.showOn(t, hardware, hardwareStore)
			}
			result, err := freshdesk.Undo(context.Background(), env.pool, env.storage, freshdesk.UndoOptions{WorkspaceSlug: "acme-support"})
			if err != nil {
				t.Fatal(err)
			}
			if result.KBCollectionsBackOnPrimary != tc.back || strings.Join(result.KeptKBCollectionsOffPrimary, ",") != tc.kept {
				t.Fatalf("back = %d, kept = %v", result.KBCollectionsBackOnPrimary, result.KeptKBCollectionsOffPrimary)
			}
			if got := env.placements(t, env.workspaceID, hardware); got != tc.placed {
				t.Fatalf("Hardware is on %s", got)
			}
			if md := result.Markdown(); !strings.Contains(md, tc.mdWants) {
				t.Fatalf("undo report:\n%s", md)
			}
			if env.offPrimaryMark(t, "3") != "" {
				t.Fatal("undo left the mark")
			}
		})
	}
}

// Undo after the import's own help center went to the trash: the collection goes back to the primary as
// the trash gives it back, once.
func TestUndoGivesBackACollectionTakenOffThePrimaryWhenItsHelpCenterGoes(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	hardwareStore, hardware := env.importMoved(t)
	env.turnOn(t, "", true)
	env.turnOn(t, hardwareStore, true)
	env.mustRun(t)
	env.saveArticleDraft(t, env.target(t, "kb_article", "301"), "Drafted in Colliedesk.")
	result, err := freshdesk.Undo(context.Background(), env.pool, env.storage, freshdesk.UndoOptions{WorkspaceSlug: "acme-support"})
	if err != nil {
		t.Fatal(err)
	}
	if result.KBHelpCenters != 1 || result.KBCollectionsBackOnPrimary != 0 || len(result.KeptKBCollectionsOffPrimary) != 0 {
		t.Fatalf("undo: %+v", result)
	}
	if got := env.placements(t, env.workspaceID, hardware); got != "primary:import" {
		t.Fatalf("Hardware is on %s", got)
	}
}

// Another workspace importing the same account keeps its own placements: one workspace's run never
// takes another's collection off its primary.
func TestTakingACollectionOffThePrimaryStaysInItsWorkspace(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	other, _, err := env.auth.CreateWorkspace(context.Background(), "Beta Support", "bob@beta.example")
	if err != nil {
		t.Fatal(err)
	}
	env.editSolutions(movedPortals)
	env.mustRun(t)
	if _, err := env.run(t, context.Background(), func(options *freshdesk.Options) { options.WorkspaceSlug = other.Slug }); err != nil {
		t.Fatal(err)
	}
	var otherHardware string
	if err := env.pool.QueryRow(context.Background(), `SELECT target_id::text FROM import_items WHERE workspace_id=$1 AND entity='kb_category' AND source_id='3'`,
		other.ID).Scan(&otherHardware); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(context.Background(), `UPDATE help_centers SET enabled=true WHERE workspace_id=ANY($1::uuid[])`, []string{env.workspaceID, other.ID}); err != nil {
		t.Fatal(err)
	}
	env.editSolutions(twoPortals)
	if got := placementNames(env.mustRun(t).KnowledgeBase.TakenOffPrimary); got != "Hardware→Hardware store" {
		t.Fatalf("taken off: %s", got)
	}
	if got := env.placements(t, other.ID, otherHardware); got != "primary:import" {
		t.Fatalf("the other workspace's Hardware is on %s", got)
	}
	var marks int
	if err := env.pool.QueryRow(context.Background(), `SELECT count(*) FROM import_items WHERE workspace_id=$1 AND meta ? 'off_primary'`, other.ID).Scan(&marks); err != nil || marks != 0 {
		t.Fatalf("the other workspace's ledger has %d marks (%v)", marks, err)
	}
}

// On the hosted cloud a trial workspace serves no custom domain: a help center served only there does
// not count, so the collection stays on the primary until the workspace is paid.
func TestOnTheCloudATrialWorkspacesCustomDomainDoesNotServeACollectionTakenOffThePrimary(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	hardwareStore, hardware := env.importMoved(t)
	env.turnOn(t, hardwareStore, true)
	if _, err := env.pool.Exec(context.Background(), `INSERT INTO help_center_domains(workspace_id,help_center_id,hostname,token,claim,status,verified_at)
		VALUES($1,$2,'hardware.acme.example',md5('hardware'),'aaaaaaaaaaaaaaaaaaaaaaaa','active',now())`, env.workspaceID, hardwareStore); err != nil {
		t.Fatal(err)
	}
	cloud := func(options *freshdesk.Options) { options.Cloud = true }
	report, err := env.run(t, context.Background(), cloud)
	if err != nil {
		t.Fatal(err)
	}
	if got := placementNames(report.KnowledgeBase.KeptOnPrimary); got != "Hardware→Hardware store(help_center_off)" {
		t.Fatalf("kept on a trial: %s; taken: %s", got, placementNames(report.KnowledgeBase.TakenOffPrimary))
	}
	env.setPlan(t, env.workspaceID, "team")
	if report, err = env.run(t, context.Background(), cloud); err != nil {
		t.Fatal(err)
	}
	if got := placementNames(report.KnowledgeBase.TakenOffPrimary); got != "Hardware→Hardware store" {
		t.Fatalf("taken once paid: %s", got)
	}
	if got := env.placements(t, env.workspaceID, hardware); got != "Hardware store:import" {
		t.Fatalf("Hardware is on %s", got)
	}
}

// The off_primary mark outlives a later run that marks the category's ledger row again (Freshdesk adds
// the category to a third portal), so undo still puts the collection back on the primary.
func TestTheOffPrimaryMarkOutlivesARunThatAddsAnotherHelpCenter(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	hardwareStore, hardware := env.importMoved(t)
	env.turnOn(t, "", true)
	env.turnOn(t, hardwareStore, true)
	env.mustRun(t)
	env.editSolutions(func(fixture map[string]any) {
		twoPortals(fixture)
		setPortals(fixture, []any{5.0, 6.0}, []any{6.0}, []any{5.0, 7.0}, []any{6.0})
		fixture["ticket_forms"] = portalForms(map[float64]string{5: "Hardware store", 6: "Help desk", 7: "Partners"})
	})
	env.mustRun(t)
	if got := env.placements(t, env.workspaceID, hardware); got != "Hardware store:import, Partners:import" {
		t.Fatalf("Hardware is on %s", got)
	}
	if env.offPrimaryMark(t, "3") == "" {
		t.Fatal("the run that added Partners dropped the mark")
	}
	if _, err := env.pool.Exec(context.Background(), `INSERT INTO help_center_domains(workspace_id,help_center_id,hostname,token,claim,status,verified_at)
		VALUES($1,$2,'hardware.acme.example',md5('hardware'),'aaaaaaaaaaaaaaaaaaaaaaaa','active',now())`, env.workspaceID, hardwareStore); err != nil {
		t.Fatal(err)
	}
	env.saveArticleDraft(t, env.target(t, "kb_article", "301"), "Drafted in Colliedesk.")
	result, err := freshdesk.Undo(context.Background(), env.pool, env.storage, freshdesk.UndoOptions{WorkspaceSlug: "acme-support"})
	if err != nil {
		t.Fatal(err)
	}
	if result.KBCollectionsBackOnPrimary != 1 {
		t.Fatalf("back on the primary = %d, kept = %v", result.KBCollectionsBackOnPrimary, result.KeptKBCollectionsOffPrimary)
	}
	if got := env.placements(t, env.workspaceID, hardware); got != "primary:import, Hardware store:import" {
		t.Fatalf("after undo Hardware is on %s", got)
	}
}

// A collection the import never put on the primary (its category was only on another portal) stays off
// it when Freshdesk shows the category on the primary portal too: only a collection a run took off the
// primary goes back, as the import never adds the primary to an existing collection.
func TestACollectionNeverOnThePrimaryStaysOffWhenFreshdeskAddsThePrimaryPortal(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.editSolutions(twoPortals)
	env.mustRun(t)
	hardware := env.target(t, "kb_category", "3")
	env.editSolutions(func(fixture map[string]any) {
		twoPortals(fixture)
		setPortals(fixture, []any{5.0, 6.0}, []any{6.0}, []any{5.0, 6.0}, []any{6.0})
	})
	report := env.mustRun(t)
	kb := report.KnowledgeBase
	if len(kb.BackOnPrimary)+len(kb.KeptOffPrimary)+len(kb.TakenOffPrimary)+len(kb.KeptOnPrimary) != 0 {
		t.Fatalf("back %s kept off %s taken %s kept on %s", placementNames(kb.BackOnPrimary), placementNames(kb.KeptOffPrimary),
			placementNames(kb.TakenOffPrimary), placementNames(kb.KeptOnPrimary))
	}
	if got := env.placements(t, env.workspaceID, hardware); got != "Hardware store:import" {
		t.Fatalf("Hardware is on %s", got)
	}
}

// A dry run reports the portal mapping earlier runs made, not the one it would make from scratch: once
// the Hardware store shows more categories than the Help desk, the Help desk stays on the primary, in
// the same report that says which collections would leave the primary for the Hardware store.
func TestADryRunKeepsThePortalAnEarlierRunPutOnThePrimary(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	hardwareStore, _ := env.importMoved(t)
	env.turnOn(t, "", true)
	env.turnOn(t, hardwareStore, true)
	env.editSolutions(func(fixture map[string]any) {
		twoPortals(fixture)
		setPortals(fixture, []any{5.0, 6.0}, []any{5.0}, []any{5.0}, []any{6.0})
	})
	report, err := env.run(t, context.Background(), func(options *freshdesk.Options) { options.DryRun = true })
	if err != nil {
		t.Fatal(err)
	}
	primary := env.helpCenters(t)[0]
	var got []string
	for _, portal := range report.KnowledgeBase.HelpCenters {
		got = append(got, fmt.Sprintf("%s:%s:%s:%s:%s:%t", portal.PortalName, portal.Status, portal.HelpCenterID, portal.HelpCenterName, portal.Handle, portal.Primary))
	}
	want := []string{
		"Help desk:primary:" + primary.ID + ":" + primary.Name + "::true",
		"Hardware store:existing:" + hardwareStore + ":Hardware store:hardware-store:false",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("help centers:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got := placementNames(report.KnowledgeBase.TakenOffPrimary); got != "Billing→Hardware store, Hardware→Hardware store" {
		t.Fatalf("would take off: %s; kept %s", got, placementNames(report.KnowledgeBase.KeptOnPrimary))
	}
	md := report.Markdown()
	for _, line := range []string{"Help desk (Freshdesk portal 6, 2 categories): on the primary help center, " + primary.Name,
		"Hardware store (Freshdesk portal 5, 3 categories): on the help center Hardware store at /hardware-store, made by an earlier run"} {
		if !strings.Contains(md, line) {
			t.Fatalf("report lacks %q:\n%s", line, md)
		}
	}
	// The real run maps the portals the same way.
	real := env.mustRun(t)
	var after []string
	for _, portal := range real.KnowledgeBase.HelpCenters {
		after = append(after, fmt.Sprintf("%s:%s:%s:%s:%s:%t", portal.PortalName, portal.Status, portal.HelpCenterID, portal.HelpCenterName, portal.Handle, portal.Primary))
	}
	if strings.Join(after, "\n") != strings.Join(want, "\n") {
		t.Fatalf("the run mapped:\n%s\nthe dry run said:\n%s", strings.Join(after, "\n"), strings.Join(want, "\n"))
	}
	if got := placementNames(real.KnowledgeBase.TakenOffPrimary); got != "Billing→Hardware store, Hardware→Hardware store" {
		t.Fatalf("took off: %s", got)
	}
}

// A link an earlier run wrote to an article on the primary help center leads nowhere once a run takes
// the article's collection off the primary; the same run writes it again to the portal's help center
// (the link step runs after the knowledge base), in articles and saved replies alike.
func TestALinkToACollectionTakenOffThePrimaryLeadsToItsPortalsHelpCenterInTheSameRun(t *testing.T) {
	env := newImportEnv(t).withPortalLinks()
	links := env.fake.solutionsEdit
	env.editSolutions(func(fixture map[string]any) {
		links(fixture)
		setPortals(fixture, []any{5.0, 6.0}, []any{6.0}, []any{6.0}, []any{6.0})
	})
	env.setHelpCenter(t, true)
	env.linkRun(t)
	printer := env.articleNumber(t, "301")
	onPrimary := fmt.Sprintf("%s/a/%d-pair-the-printer", helpCenterAddress, printer)
	if body := env.kbArticles(t, env.workspaceID)["101"].Body; !strings.Contains(body, "[pairing]("+onPrimary+")") {
		t.Fatalf("before: article 101 =\n%s", body)
	}
	if body := env.savedReplyBody(t, "General / Docs").Body; !strings.Contains(body, onPrimary) {
		t.Fatalf("before: saved reply =\n%s", body)
	}

	env.editSolutions(links)
	env.setHandleHelpCenter(t, "hardware-store", true)
	report := env.linkRun(t)
	if got := placementNames(report.KnowledgeBase.TakenOffPrimary); got != "Hardware→Hardware store" {
		t.Fatalf("taken off the primary: %s; kept %s", got, placementNames(report.KnowledgeBase.KeptOnPrimary))
	}
	onHardware := fmt.Sprintf("%s/a/%d-pair-the-printer", hardwareAddress, printer)
	if body := env.kbArticles(t, env.workspaceID)["101"].Body; !strings.Contains(body, "[pairing]("+onHardware+")") || strings.Contains(body, onPrimary) {
		t.Errorf("article 101 =\n%s", body)
	}
	if body := env.savedReplyBody(t, "General / Docs").Body; !strings.Contains(body, onHardware) || strings.Contains(body, onPrimary) {
		t.Errorf("saved reply =\n%s", body)
	}
	// The Hardware category's link went to the collection on the primary: it leads to the Hardware store too.
	if body := env.kbArticles(t, env.workspaceID)["101"].Body; !strings.Contains(body, "[hardware]("+hardwareAddress+"/c/hardware)") {
		t.Errorf("article 101 =\n%s", body)
	}
	for key := range leftReasons(report.Links) {
		if strings.Contains(key, fmt.Sprintf("/a/%d", printer)) || strings.Contains(key, "/c/hardware") {
			t.Errorf("listed as left: %s (%v)", key, report.Links.Left)
		}
	}
	before := env.versions(t)
	if again := env.linkRun(t); again.Links.Rewritten != (freshdesk.LinkRewrites{}) || env.versions(t) != before {
		t.Errorf("a run after that rewrote %+v", again.Links.Rewritten)
	}
}

// takenOffWithLinks imports the portal links account with Hardware on the Help desk, then moves it to
// the Hardware store, turned on, and runs again: Hardware leaves the primary.
func (e *importEnv) takenOffWithLinks(t *testing.T) {
	t.Helper()
	links := e.withPortalLinks().fake.solutionsEdit
	e.editSolutions(func(fixture map[string]any) {
		links(fixture)
		setPortals(fixture, []any{5.0, 6.0}, []any{6.0}, []any{6.0}, []any{6.0})
	})
	e.setHelpCenter(t, true)
	e.linkRun(t)
	e.editSolutions(links)
	e.setHandleHelpCenter(t, "hardware-store", true)
	if got := placementNames(e.linkRun(t).KnowledgeBase.TakenOffPrimary); got != "Hardware→Hardware store" {
		t.Fatalf("taken off the primary: %s", got)
	}
}

// A collection address an earlier run wrote on the primary moves only when its path is exactly an
// imported collection's that the primary no longer shows: query and fragment kept; with the help
// center that shows it off it is listed; an item someone changed keeps it, listed; a collection the
// primary still shows and a path no imported collection has stay as written.
func TestACollectionLinkOnThePrimaryMovesOnlyWhenThePrimaryNoLongerShowsIt(t *testing.T) {
	env := newImportEnv(t)
	env.takenOffWithLinks(t)
	hardware := helpCenterAddress + "/c/hardware"
	body := "See [hardware](" + hardware + "?page=2#printers), [billing](" + helpCenterAddress + "/c/billing), [unknown](" +
		helpCenterAddress + "/c/hardware-x) and [deeper](" + helpCenterAddress + "/c/hardware/printers)."
	env.setBody(t, "101", body)
	// Article 301 is on the Hardware store only; Getting started is on both: its link stays on the primary.
	gettingStarted := "Back to [getting started](" + helpCenterAddress + "/c/getting-started)."
	env.setBody(t, "301", gettingStarted)
	edited := "Edited: [hardware](" + hardware + ")."
	env.editArticle(t, env.kbArticles(t, env.workspaceID)["105"].ID, edited)
	report := env.linkRun(t)
	want := "See [hardware](" + hardwareAddress + "/c/hardware?page=2#printers), [billing](" + helpCenterAddress + "/c/billing), [unknown](" +
		helpCenterAddress + "/c/hardware-x) and [deeper](" + hardwareAddress + "/c/hardware/printers)."
	if got := env.kbArticles(t, env.workspaceID)["101"].Body; got != want {
		t.Errorf("article 101 =\n%s\nwant\n%s", got, want)
	}
	if got := env.kbArticles(t, env.workspaceID)["301"].Body; got != gettingStarted {
		t.Errorf("article 301 =\n%s", got)
	}
	if report.Links.Rewritten != (freshdesk.LinkRewrites{Articles: 1, Links: 2}) {
		t.Errorf("rewritten = %+v", report.Links.Rewritten)
	}
	for key := range leftReasons(report.Links) {
		if strings.Contains(key, "/c/hardware-x") || strings.Contains(key, "/c/billing") || strings.Contains(key, "/c/getting-started") {
			t.Errorf("a link that is not the run's to move is listed: %s", key)
		}
	}
	if got := env.kbArticles(t, env.workspaceID)["105"].Body; got != edited {
		t.Errorf("edited article 105 =\n%s", got)
	}
	if reason := leftReasons(report.Links)["kb_article 105 "+hardware]; reason != freshdesk.LinkChangedInColliedesk {
		t.Errorf("left = %v", report.Links.Left)
	}

	// The Hardware store is off: a link to Hardware on the primary leads nowhere, and is listed.
	env.setBody(t, "101", "See [hardware]("+hardware+").")
	env.setHandleHelpCenter(t, "hardware-store", false)
	report = env.linkRun(t)
	if got := env.kbArticles(t, env.workspaceID)["101"].Body; got != "See [hardware]("+hardware+")." {
		t.Errorf("article 101 with the Hardware store off =\n%s", got)
	}
	if reason := leftReasons(report.Links)["kb_article 101 "+hardware]; reason != freshdesk.LinkHelpCenterOff {
		t.Errorf("left = %v", report.Links.Left)
	}
}

// Another workspace that imported the same account keeps its Hardware collection on its primary: a
// link to it, in our article, is not ours, and its own articles are never read nor written.
func TestACollectionLinkTakenOffThePrimaryNeverCrossesToAnotherWorkspace(t *testing.T) {
	env := newImportEnv(t)
	ctx := context.Background()
	beta, _, err := env.auth.CreateWorkspace(ctx, "Beta Support", "admin@beta.example")
	if err != nil {
		t.Fatal(err)
	}
	links := env.withPortalLinks().fake.solutionsEdit
	env.editSolutions(func(fixture map[string]any) {
		links(fixture)
		setPortals(fixture, []any{5.0, 6.0}, []any{6.0}, []any{6.0}, []any{6.0})
	})
	betaRun := func(o *freshdesk.Options) { o.WorkspaceSlug, o.Origin = "beta-support", testOrigin }
	if _, err := env.run(t, ctx, betaRun); err != nil {
		t.Fatal(err)
	}
	if _, err := env.pool.Exec(ctx, `UPDATE help_centers SET enabled=true WHERE workspace_id=$1`, beta.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.run(t, ctx, betaRun); err != nil {
		t.Fatal(err)
	}
	betaBefore := env.kbArticles(t, beta.ID)
	if !strings.Contains(betaBefore["101"].Body, testOrigin+"/help/beta-support/c/hardware") {
		t.Fatalf("beta's article 101 =\n%s", betaBefore["101"].Body)
	}

	env.setHelpCenter(t, true)
	env.linkRun(t)
	env.editSolutions(links)
	env.setHandleHelpCenter(t, "hardware-store", true)
	betaHardware := testOrigin + "/help/beta-support/c/hardware"
	env.setBody(t, "106", "See [beta]("+betaHardware+").")
	if got := placementNames(env.linkRun(t).KnowledgeBase.TakenOffPrimary); got != "Hardware→Hardware store" {
		t.Fatalf("taken off the primary: %s", got)
	}
	if got := env.kbArticles(t, env.workspaceID)["106"].Body; got != "See [beta]("+betaHardware+")." {
		t.Errorf("a link to another workspace's collection changed: %s", got)
	}
	for id, article := range env.kbArticles(t, beta.ID) {
		if article.Body != betaBefore[id].Body {
			t.Errorf("beta article %s changed:\n%s", id, article.Body)
		}
	}
}

// dryAndReal runs a dry run, then the import, and describes each the same way: the portal mapping
// (a help center a dry run would make is "planned" and has no name yet, the one the run made "created")
// and the
// collections placed on or kept off the primary.
func (e *importEnv) dryAndReal(t *testing.T) (dry, real string) {
	t.Helper()
	describe := func(report *freshdesk.Report) string {
		var parts []string
		for _, portal := range report.KnowledgeBase.HelpCenters {
			status, name := portal.Status, portal.HelpCenterName
			if status == "created" {
				status, name = "planned", ""
			}
			parts = append(parts, fmt.Sprintf("%s:%s:%s:%t", portal.PortalName, status, name, portal.Primary))
		}
		kb := report.KnowledgeBase
		return strings.Join(parts, " | ") + "\ntaken " + placementNames(kb.TakenOffPrimary) + "\nkept " + placementNames(kb.KeptOnPrimary) +
			"\nback " + placementNames(kb.BackOnPrimary) + "\nkept off " + placementNames(kb.KeptOffPrimary)
	}
	report, err := e.run(t, context.Background(), func(options *freshdesk.Options) { options.DryRun = true })
	if err != nil {
		t.Fatal(err)
	}
	return describe(report), describe(e.mustRun(t))
}

// threePortals is twoPortals with a third portal, the Outlet (7), named in the ticket forms.
func threePortals(portals ...any) func(map[string]any) {
	return func(fixture map[string]any) {
		twoPortals(fixture)
		setPortals(fixture, portals...)
		fixture["ticket_forms"] = portalForms(map[float64]string{5: "Hardware store", 6: "Help desk", 7: "Outlet"})
	}
}

// A dry run says what the run then does, also where the run makes, maps back or leaves the portal
// mapping: a portal no run mapped gets a new help center (off), a portal whose help center was deleted
// goes on the primary, and once portals are mapped one the primary portal no longer shows is not put
// on the primary for having the most categories.
func TestADryRunSaysWhatTheRunDoesWithThePortals(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, env *importEnv, hardwareStore string)
		dry   string
	}{
		{"taken off, then shown only on a new portal", func(t *testing.T, env *importEnv, hardwareStore string) {
			env.turnOn(t, "", true)
			env.turnOn(t, hardwareStore, true)
			env.mustRun(t)
			env.editSolutions(threePortals([]any{5.0, 6.0}, []any{6.0}, []any{7.0}, []any{6.0}))
		}, "Help desk:primary::true | Hardware store:existing:Hardware store:false | Outlet:planned::false\ntaken \nkept \nback \nkept off "},
		{"moved to a new portal", func(t *testing.T, env *importEnv, hardwareStore string) {
			env.turnOn(t, "", true)
			env.editSolutions(threePortals([]any{5.0, 6.0}, []any{6.0}, []any{7.0}, []any{6.0}))
		}, "Help desk:primary::true | Hardware store:existing:Hardware store:false | Outlet:planned::false\ntaken \nkept Hardware→Outlet(help_center_off)\nback \nkept off "},
		{"the primary portal is gone", func(t *testing.T, env *importEnv, hardwareStore string) {
			env.editSolutions(threePortals([]any{5.0}, []any{7.0}, []any{5.0}, []any{7.0}))
		}, "Hardware store:existing:Hardware store:false | Outlet:planned::false\ntaken \nkept Getting started→Hardware store(help_center_off), " +
			"Billing→Outlet(help_center_off), Hardware→Hardware store(help_center_off), Account→Outlet(help_center_off)\nback \nkept off "},
		{"two new portals, room for one help center", func(t *testing.T, env *importEnv, hardwareStore string) {
			// With the primary and the Hardware store, 19 help centers: the Outlet's is the 20th, the Pier's is past it.
			if _, err := env.pool.Exec(context.Background(), `INSERT INTO help_centers(workspace_id, primary_help_center, name, handle, title, locale, enabled, show_tags, updated_at)
				SELECT $1, false, 'Extra '||n, 'extra-'||n, '', (SELECT locale FROM help_centers WHERE workspace_id=$1 AND primary_help_center), false, false, now()
				FROM generate_series(1, 17) n`, env.workspaceID); err != nil {
				t.Fatal(err)
			}
			env.editSolutions(func(fixture map[string]any) {
				twoPortals(fixture)
				setPortals(fixture, []any{5.0, 6.0}, []any{6.0, 7.0}, []any{5.0}, []any{6.0, 8.0})
				fixture["ticket_forms"] = portalForms(map[float64]string{5: "Hardware store", 6: "Help desk", 7: "Outlet", 8: "Pier"})
			})
		}, "Help desk:primary::true | Hardware store:existing:Hardware store:false | Outlet:planned::false | Pier:over_limit::false\ntaken \nkept Hardware→Hardware store(help_center_off)\nback \nkept off "},
		{"the portal's help center was deleted", func(t *testing.T, env *importEnv, hardwareStore string) {
			if _, err := env.pool.Exec(context.Background(), `UPDATE help_centers SET deleted_at=now() WHERE workspace_id=$1 AND id=$2`, env.workspaceID, hardwareStore); err != nil {
				t.Fatal(err)
			}
		}, "Help desk:primary::true | Hardware store:trashed::false\ntaken \nkept \nback \nkept off "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newImportEnv(t).withSolutions()
			hardwareStore, _ := env.importMoved(t)
			tc.setup(t, env, hardwareStore)
			dry, real := env.dryAndReal(t)
			if dry != tc.dry {
				t.Errorf("dry run:\n%s\nwant:\n%s", dry, tc.dry)
			}
			if dry != real {
				t.Errorf("dry run:\n%s\nthe run:\n%s", dry, real)
			}
		})
	}
}

// A collection link on the primary that a take-off moves goes to the help center showing the article
// that holds it, when two serve the collection, as an article link does (#769).
func TestACollectionLinkTakenOffThePrimaryStaysOnTheHelpCenterOfItsArticle(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.editSolutions(threePortals([]any{5.0, 6.0}, []any{6.0, 7.0}, []any{6.0}, []any{6.0}))
	env.setHelpCenter(t, true)
	env.linkRun(t)
	env.setHandleHelpCenter(t, "hardware-store", true)
	env.setHandleHelpCenter(t, "outlet", true)
	env.editSolutions(threePortals([]any{5.0, 6.0}, []any{6.0, 7.0}, []any{5.0, 7.0}, []any{6.0}))
	// Read your invoice (106) is in Billing: on the primary and the Outlet, not the Hardware store.
	env.setBody(t, "106", "See [hardware]("+helpCenterAddress+"/c/hardware).")
	report := env.linkRun(t)
	if got := placementNames(report.KnowledgeBase.TakenOffPrimary); got != "Hardware→Hardware store+Outlet" {
		t.Fatalf("taken off the primary: %s", got)
	}
	if got, want := env.kbArticles(t, env.workspaceID)["106"].Body, "See [hardware]("+helpCenterAddress+"/outlet/c/hardware)."; got != want {
		t.Errorf("article 106 =\n%s\nwant\n%s", got, want)
	}
}
