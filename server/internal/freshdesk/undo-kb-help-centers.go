package freshdesk

import (
	"context"
	"fmt"

	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// undoKBHelpCenters moves to the trash the help centers the import made from Freshdesk portals, once
// its collections are gone; a collection that stays goes back to the primary help center. The primary
// and the help centers the team made are never in the ledger as created. A help center the team gave
// a custom domain since, or that a help chat or web form now serves, stays, and is named in
// KeptKBHelpCenters.
func undoKBHelpCenters(ctx context.Context, tx pgx.Tx, workspaceID, source string, result *UndoResult) error {
	rows, err := tx.Query(ctx, `SELECT h.id::text, h.name FROM import_items i
		JOIN help_centers h ON h.workspace_id=i.workspace_id AND h.id=i.target_id AND h.deleted_at IS NULL AND NOT h.primary_help_center
		WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity=$3 AND (i.meta->>'created')::boolean
		ORDER BY h.name, h.id`, workspaceID, source, entityKBHelpCenter)
	if err != nil {
		return fmt.Errorf("find imported help centers: %w", err)
	}
	type helpCenter struct{ id, name string }
	centers, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (helpCenter, error) {
		var center helpCenter
		return center, row.Scan(&center.id, &center.name)
	})
	if err != nil {
		return fmt.Errorf("find imported help centers: %w", err)
	}
	result.KeptKBHelpCenters = []string{}
	for _, center := range centers {
		trashed, err := store.TrashImportedHelpCenter(ctx, tx, workspaceID, center.id)
		if err != nil {
			return fmt.Errorf("undo help center %s: %w", center.name, err)
		}
		if trashed {
			result.KBHelpCenters++
		} else {
			result.KeptKBHelpCenters = append(result.KeptKBHelpCenters, center.name)
		}
	}
	return nil
}

// undoKBOffPrimary puts back on the primary help center each collection that stays after undo and that
// a run took off it (the off_primary mark of its category), after undoKBHelpCenters gave back those
// left on no help center. One a person placed since (a placement not the import's) stays as it is and
// is named in KeptKBCollectionsOffPrimary. The mark goes either way: the import's change is undone.
func undoKBOffPrimary(ctx context.Context, tx pgx.Tx, workspaceID, source string, result *UndoResult) error {
	rows, err := tx.Query(ctx, `SELECT i.source_id, c.id::text, c.name,
			EXISTS(SELECT 1 FROM kb_collection_help_centers p WHERE p.workspace_id=c.workspace_id AND p.collection_id=c.id AND p.help_center_id=primary_help_center_id(c.workspace_id)),
			EXISTS(SELECT 1 FROM kb_collection_help_centers p JOIN help_centers h ON h.workspace_id=p.workspace_id AND h.id=p.help_center_id AND h.deleted_at IS NULL
				WHERE p.workspace_id=c.workspace_id AND p.collection_id=c.id AND NOT p.placed_by_import)
		FROM import_items i JOIN kb_collections c ON c.workspace_id=i.workspace_id AND c.id=i.target_id AND c.parent_id IS NULL
		WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity=$3 AND COALESCE(i.meta->>'off_primary','') <> ''
		ORDER BY c.name, c.id`, workspaceID, source, entityKBCategory)
	if err != nil {
		return fmt.Errorf("find collections taken off the primary help center: %w", err)
	}
	type marked struct {
		ledgerID, id, name  string
		onPrimary, byPerson bool
	}
	collections, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (marked, error) {
		var m marked
		return m, row.Scan(&m.ledgerID, &m.id, &m.name, &m.onPrimary, &m.byPerson)
	})
	if err != nil {
		return fmt.Errorf("find collections taken off the primary help center: %w", err)
	}
	for _, collection := range collections {
		switch {
		case collection.onPrimary:
		case collection.byPerson:
			result.KeptKBCollectionsOffPrimary = append(result.KeptKBCollectionsOffPrimary, collection.name)
		default:
			var primary string
			if err := tx.QueryRow(ctx, `SELECT primary_help_center_id($1)::text`, workspaceID).Scan(&primary); err != nil {
				return fmt.Errorf("read the primary help center: %w", err)
			}
			added, err := store.AddImportedKBCollectionHelpCenters(ctx, tx, workspaceID, collection.id, []string{primary})
			if err != nil {
				return fmt.Errorf("put collection %s back on the primary help center: %w", collection.name, err)
			}
			result.KBCollectionsBackOnPrimary += added
		}
		if _, err := tx.Exec(ctx, `UPDATE import_items SET meta=meta-'off_primary' WHERE workspace_id=$1 AND source=$2 AND entity=$3 AND source_id=$4`,
			workspaceID, source, entityKBCategory, collection.ledgerID); err != nil {
			return fmt.Errorf("clean import ledger: %w", err)
		}
	}
	return nil
}
