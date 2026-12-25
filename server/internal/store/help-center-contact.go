package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// CarryOverHelpCenterContact sets the contact link of the primary help center to address where it has
// none yet, in tx, and reports whether it set it. A link already set is never replaced, and the switch
// that hides the link (contact_off) is left as it is. A change bumps content_version, since every page
// shows the link; without one nothing is written. address must pass domain.CleanTheme's contact_url rule.
func CarryOverHelpCenterContact(ctx context.Context, tx pgx.Tx, workspaceID, address string) (bool, error) {
	var current *string
	err := tx.QueryRow(ctx, `SELECT contact_url FROM help_centers WHERE workspace_id=$1 AND primary_help_center FOR UPDATE`, workspaceID).Scan(&current)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	if current != nil {
		return false, nil
	}
	primary, err := resolveHelpCenter(ctx, tx, workspaceID, "", true)
	if err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, `UPDATE help_centers SET contact_url=$3, updated_at=clock_timestamp()
		WHERE workspace_id=$1 AND id=$2 AND contact_url IS NULL`, workspaceID, primary, address)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	return true, bumpKB(ctx, tx, workspaceID)
}
