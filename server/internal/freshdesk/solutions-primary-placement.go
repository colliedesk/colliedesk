package freshdesk

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// Why a run kept a collection on the primary help center, or off it, in KBPrimaryPlacement.Reason.
const (
	// keptPlacedByPerson: a person chose where the collection is shown since the import.
	keptPlacedByPerson = "placed_by_person"
	// keptHelpCenterOff: no help center Freshdesk shows the category on serves its address yet (it is
	// off, or it has no custom domain while the primary is off), so taking the collection off the
	// primary would take its articles off every public help center.
	keptHelpCenterOff = "help_center_off"
)

// KBPrimaryPlacement is a top-level collection whose place on the primary help center a run changed, or
// would change but kept: Freshdesk shows its category on other portals only (or on the primary portal
// again). HelpCenters are the other help centers it is shown on (taken off, back on) or the ones to turn
// on (kept, help_center_off).
type KBPrimaryPlacement struct {
	CollectionID string              `json:"collection_id"`
	Name         string              `json:"name"`
	FreshdeskID  int64               `json:"freshdesk_id"`
	HelpCenters  []KBHelpCenterNamed `json:"help_centers"`
	Reason       string              `json:"reason,omitempty"`
}

// KBHelpCenterNamed names a help center.
type KBHelpCenterNamed struct {
	HelpCenterID string `json:"help_center_id"`
	Name         string `json:"name"`
}

// kbPlacementRow is one live help center a collection is placed on; in a dry run also one the run
// would make for a portal (planned: no id yet, off).
type kbPlacementRow struct {
	helpCenterID, name         string
	byImport, serving, planned bool
}

// named names the help center for the report; one not made yet has no id.
func (p kbPlacementRow) named() KBHelpCenterNamed {
	if p.planned {
		return KBHelpCenterNamed{Name: p.name}
	}
	return KBHelpCenterNamed{HelpCenterID: p.helpCenterID, Name: p.name}
}

// placeOnPrimary keeps a category's collection on the primary help center where Freshdesk shows it. An
// earlier run put every category on the primary; once Freshdesk shows one only on other portals, the
// run takes the collection off the primary when the import placed it there (a person's placement stays)
// and a help center Freshdesk shows it on serves its address (else its articles would leave every
// public help center), and marks the ledger row (off_primary) so undo, or Freshdesk showing it on the
// primary portal again, puts it back. A dry run says what it would do and writes nothing.
func (r *run) placeOnPrimary(ctx context.Context, category fdSolutionCategory, collectionID string, helpCenters []string, placedHelpCenters []string) error {
	state := r.kbWriteState()
	primary := state.primaryHelpCenter
	if r.opts.DryRun {
		primary, helpCenters = state.dryPlan.primaryHelpCenter, state.dryPlan.categoryHelpCenters(category)
	}
	// A dry run does not add the collection to its portals' help centers as a run would
	// (addCollectionHelpCenters): those the ledger does not list yet count as placed by the import.
	var wouldAdd []string
	if r.opts.DryRun {
		for _, id := range state.dryPlan.portalOwn(helpCenters) {
			if !slices.Contains(placedHelpCenters, id) {
				wouldAdd = append(wouldAdd, id)
			}
		}
	}
	if primary == "" || category.VisibleInPortals == nil {
		return nil
	}
	onPrimaryPortal := helpCenters == nil || slices.Contains(helpCenters, primary)
	key := strconv.FormatInt(category.ID, 10)
	write := func(tx pgx.Tx) error {
		var name string
		lock := ""
		if !r.opts.DryRun {
			lock = " FOR UPDATE"
		}
		if err := tx.QueryRow(ctx, `SELECT name FROM kb_collections WHERE workspace_id=$1 AND id=$2 AND parent_id IS NULL`+lock,
			r.workspaceID, collectionID).Scan(&name); errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		var marker string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(meta->>'off_primary','') FROM import_items WHERE workspace_id=$1 AND source=$2 AND entity=$3 AND source_id=$4`,
			r.workspaceID, r.ledger.source, entityKBCategory, key).Scan(&marker); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		// On the hosted cloud a trial workspace serves no custom domain, and a locked one no help center.
		customDomains, locked := true, false
		if r.opts.Cloud {
			access, err := store.WorkspaceAccess(ctx, tx, r.workspaceID, r.now())
			if err != nil {
				return err
			}
			customDomains, locked = store.CustomDomainsServe(true, access), access.Locked
		}
		servingSQL := store.ServingHelpCenterSQL("h", customDomains)
		if locked {
			servingSQL = "false"
		}
		rows, err := tx.Query(ctx, `SELECT h.id::text, h.name, p.placed_by_import, `+servingSQL+`
			FROM kb_collection_help_centers p JOIN help_centers h ON h.workspace_id=p.workspace_id AND h.id=p.help_center_id AND h.deleted_at IS NULL
			WHERE p.workspace_id=$1 AND p.collection_id=$2 ORDER BY h.primary_help_center DESC, h.handle`, r.workspaceID, collectionID)
		if err != nil {
			return err
		}
		placed, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (kbPlacementRow, error) {
			var p kbPlacementRow
			return p, row.Scan(&p.helpCenterID, &p.name, &p.byImport, &p.serving)
		})
		if err != nil {
			return err
		}
		for _, id := range wouldAdd {
			if slices.ContainsFunc(placed, func(p kbPlacementRow) bool { return p.helpCenterID == id }) {
				continue
			}
			if name, planned := state.dryPlan.plannedNames[id]; planned {
				placed = append(placed, kbPlacementRow{helpCenterID: id, name: name, byImport: true, planned: true})
				continue
			}
			p := kbPlacementRow{helpCenterID: id, byImport: true}
			if err := tx.QueryRow(ctx, `SELECT h.name, `+servingSQL+` FROM help_centers h WHERE h.workspace_id=$1 AND h.id=$2 AND h.deleted_at IS NULL`,
				r.workspaceID, id).Scan(&p.name, &p.serving); errors.Is(err, pgx.ErrNoRows) {
				continue
			} else if err != nil {
				return err
			}
			placed = append(placed, p)
		}
		entry := KBPrimaryPlacement{CollectionID: collectionID, Name: name, FreshdeskID: category.ID, HelpCenters: []KBHelpCenterNamed{}}
		var onPrimary *kbPlacementRow
		byPerson := false
		for index, p := range placed {
			if p.helpCenterID == primary {
				onPrimary = &placed[index]
			}
			byPerson = byPerson || !p.byImport
		}
		if onPrimaryPortal {
			return r.backOnPrimary(ctx, tx, key, marker, primary, onPrimary != nil, byPerson, placed, entry)
		}
		if onPrimary == nil {
			return nil
		}
		if !onPrimary.byImport {
			entry.Reason = keptPlacedByPerson
			state.keptOnPrimary = append(state.keptOnPrimary, entry)
			return nil
		}
		var serving, off []KBHelpCenterNamed
		for _, p := range placed {
			if p.helpCenterID == primary || !slices.Contains(helpCenters, p.helpCenterID) {
				continue
			}
			named := p.named()
			if p.serving {
				serving = append(serving, named)
			} else {
				off = append(off, named)
			}
		}
		switch {
		case len(serving) > 0:
			entry.HelpCenters = serving
		case len(off) > 0:
			entry.Reason, entry.HelpCenters = keptHelpCenterOff, off
			state.keptOnPrimary = append(state.keptOnPrimary, entry)
			return nil
		default:
			// The team took it off every help center Freshdesk shows it on: the primary is their choice.
			entry.Reason = keptPlacedByPerson
			state.keptOnPrimary = append(state.keptOnPrimary, entry)
			return nil
		}
		if !r.opts.DryRun {
			taken, err := store.TakeImportedKBCollectionOff(ctx, tx, r.workspaceID, collectionID, primary)
			if err != nil || !taken {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE import_items SET meta=meta||jsonb_build_object('off_primary',$5::text), updated_at=now()
				WHERE workspace_id=$1 AND source=$2 AND entity=$3 AND source_id=$4`, r.workspaceID, r.ledger.source, entityKBCategory, key, primary); err != nil {
				return fmt.Errorf("write import ledger: %w", err)
			}
		}
		state.takenOffPrimary = append(state.takenOffPrimary, entry)
		return nil
	}
	if r.opts.DryRun {
		if err := r.db.InWorkspace(ctx, r.workspaceID, write); err != nil {
			return fmt.Errorf("read knowledge base collection placement: %w", err)
		}
		return nil
	}
	tx, err := r.begin(ctx)
	if err != nil {
		return fmt.Errorf("begin collection placement: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := write(tx); err != nil {
		return fmt.Errorf("place collection on the primary help center: %w", err)
	}
	return tx.Commit(ctx)
}

// planPrimaryPlacements is what a dry run does instead of importing the knowledge base: for each
// category an earlier run imported, what placeOnPrimary would do with its collection.
func (r *run) planPrimaryPlacements(ctx context.Context) error {
	if r.kb == nil {
		return nil
	}
	plan, err := r.dryPortalPlan(ctx)
	if err != nil {
		return err
	}
	r.kbWriteState().dryPlan = plan
	for _, category := range r.kb.categories {
		entry, found, err := r.ledger.get(ctx, entityKBCategory, strconv.FormatInt(category.ID, 10))
		if err != nil {
			return err
		}
		if !found || entry.Status != ledgerDone || entry.TargetID == nil {
			continue
		}
		if err := r.placeOnPrimary(ctx, category, *entry.TargetID, nil, entry.Meta.HelpCenters); err != nil {
			return err
		}
	}
	return nil
}

// backOnPrimary puts a collection an earlier run took off the primary help center (marker) back on it,
// now that Freshdesk shows its category on the primary portal again, unless a person chose where it is
// shown since. Without the marker the team took it off the primary, and it stays off.
func (r *run) backOnPrimary(ctx context.Context, tx pgx.Tx, key, marker, primary string, onPrimary, byPerson bool, placed []kbPlacementRow, entry KBPrimaryPlacement) error {
	if marker == "" {
		return nil
	}
	state := r.kbWriteState()
	if !onPrimary {
		for _, p := range placed {
			entry.HelpCenters = append(entry.HelpCenters, p.named())
		}
		if byPerson {
			entry.Reason = keptPlacedByPerson
			state.keptOffPrimary = append(state.keptOffPrimary, entry)
		} else {
			state.backOnPrimary = append(state.backOnPrimary, entry)
		}
	}
	if r.opts.DryRun {
		return nil
	}
	if !onPrimary && !byPerson {
		if _, err := store.AddImportedKBCollectionHelpCenters(ctx, tx, r.workspaceID, entry.CollectionID, []string{primary}); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE import_items SET meta=meta-'off_primary', updated_at=now() WHERE workspace_id=$1 AND source=$2 AND entity=$3 AND source_id=$4`,
		r.workspaceID, r.ledger.source, entityKBCategory, key); err != nil {
		return fmt.Errorf("write import ledger: %w", err)
	}
	return nil
}

// dryPortalPlan is the portal mapping a run would make, read without writing, for a dry run: what
// ensurePortalHelpCenters does once an earlier run mapped the portals. The portal an earlier run put on
// the primary stays there, a portal mapped to a live help center keeps it, one whose help center was
// deleted goes on the primary, and a portal no run mapped gets a new help center, off until the team
// turns it on (plannedNames: a stand-in id, never a help center's, to its name), or the primary past
// domain.MaxHelpCenters. With no mapping yet the portal with the most categories goes on the primary,
// as on a first run; with no portal named, nothing (as ensurePortalHelpCenters). helpCenters is the
// mapping for the report.
func (r *run) dryPortalPlan(ctx context.Context) (*kbState, error) {
	type mapped struct {
		target, name, handle string
		live                 bool
	}
	portals := r.kb.portalPlan()
	if len(portals) == 0 {
		return &kbState{}, nil
	}
	plan := &kbState{portalHelpCenters: map[int64]string{}, plannedNames: map[string]string{}}
	known := map[int64]mapped{}
	var primaryName string
	var live int
	err := r.db.InWorkspace(ctx, r.workspaceID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT id::text FROM help_centers WHERE workspace_id=$1 AND primary_help_center), ''),
				COALESCE((SELECT name FROM help_centers WHERE workspace_id=$1 AND primary_help_center), '')`,
			r.workspaceID).Scan(&plan.primaryHelpCenter, &primaryName); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM help_centers WHERE workspace_id=$1 AND deleted_at IS NULL`, r.workspaceID).Scan(&live); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT i.source_id, i.target_id::text, COALESCE(h.name, ''), COALESCE(h.handle, ''), COALESCE(h.deleted_at IS NULL, false)
			FROM import_items i LEFT JOIN help_centers h ON h.workspace_id=i.workspace_id AND h.id=i.target_id
			WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity=$3 AND i.status=$4 AND i.target_id IS NOT NULL`, r.workspaceID, r.ledger.source, entityKBHelpCenter, ledgerDone)
		if err != nil {
			return err
		}
		var source string
		var m mapped
		_, err = pgx.ForEachRow(rows, []any{&source, &m.target, &m.name, &m.handle, &m.live}, func() error {
			if portal, err := strconv.ParseInt(source, 10, 64); err == nil {
				known[portal] = m
			}
			return nil
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read the help centers of the portals: %w", err)
	}
	if plan.primaryHelpCenter == "" {
		return &kbState{}, nil
	}
	primary := plan.primaryHelpCenter
	primaryIndex, mappedBefore := -1, false
	for index, portal := range portals {
		if m, found := known[portal.id]; found {
			mappedBefore = true
			if m.target == primary {
				primaryIndex = index
			}
		}
	}
	if primaryIndex < 0 && !mappedBefore {
		primaryIndex = 0
	}
	if primaryIndex > 0 {
		portals = slices.Concat(portals[primaryIndex:primaryIndex+1], portals[:primaryIndex], portals[primaryIndex+1:])
		primaryIndex = 0
	}
	plan.helpCenters = make([]KBPortalHelpCenter, 0, len(portals))
	for index, portal := range portals {
		entry := portalEntry(portal)
		m, found := known[portal.id]
		switch {
		case index == primaryIndex:
			entry.Primary, entry.Status, entry.HelpCenterID, entry.HelpCenterName = true, portalPrimary, primary, primaryName
			plan.portalHelpCenters[portal.id] = primary
		case found && m.target != primary && m.live:
			entry.Status, entry.HelpCenterID, entry.HelpCenterName, entry.Handle = portalExisting, m.target, m.name, m.handle
			plan.portalHelpCenters[portal.id] = m.target
		case found && m.target != primary:
			entry.Status, entry.HelpCenterID, entry.HelpCenterName = portalTrashed, primary, primaryName
			plan.portalHelpCenters[portal.id] = primary
		case live >= domain.MaxHelpCenters:
			entry.Status, entry.HelpCenterID, entry.HelpCenterName = portalOverLimit, primary, primaryName
			plan.portalHelpCenters[portal.id] = primary
		default:
			entry.Status = portalPlanned
			id := "planned:" + strconv.FormatInt(portal.id, 10)
			plan.portalHelpCenters[portal.id], plan.plannedNames[id] = id, portal.name
			live++
		}
		plan.helpCenters = append(plan.helpCenters, entry)
	}
	return plan, nil
}
