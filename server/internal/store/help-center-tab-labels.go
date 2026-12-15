package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// PrimaryHelpCenterLocale is the primary language of the workspace's primary help center, in tx: "en"
// before the help center has a row. It locks that row (FOR UPDATE), so a carry-over that follows in tx
// compares with the language it writes for.
func PrimaryHelpCenterLocale(ctx context.Context, tx pgx.Tx, workspaceID string) (string, error) {
	locale := "en"
	err := tx.QueryRow(ctx, `SELECT locale FROM help_centers WHERE workspace_id=$1 AND primary_help_center FOR UPDATE`, workspaceID).Scan(&locale)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	return locale, nil
}

// CarryOverHelpCenterTabs sets the labels of the header's Home and Solutions on the primary help center
// where it has none yet, in tx, and reports which it set; nil carries nothing. A label already set is
// never replaced. A change bumps content_version once, since every page shows the header; without one
// nothing is written. The labels must pass domain.CleanTheme's rules; the column checks refuse others.
func CarryOverHelpCenterTabs(ctx context.Context, tx pgx.Tx, workspaceID string, home, solutions *string) (setHome, setSolutions bool, err error) {
	var currentHome, currentSolutions *string
	err = tx.QueryRow(ctx, `SELECT home_label, solutions_label FROM help_centers WHERE workspace_id=$1 AND primary_help_center FOR UPDATE`, workspaceID).
		Scan(&currentHome, &currentSolutions)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, false, err
	}
	setHome = home != nil && currentHome == nil
	setSolutions = solutions != nil && currentSolutions == nil
	if !setHome && !setSolutions {
		return false, false, nil
	}
	primary, err := resolveHelpCenter(ctx, tx, workspaceID, "", true)
	if err != nil {
		return false, false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE help_centers SET
			home_label=CASE WHEN $3 THEN $4 ELSE home_label END,
			solutions_label=CASE WHEN $5 THEN $6 ELSE solutions_label END,
			updated_at=clock_timestamp()
		WHERE workspace_id=$1 AND id=$2`, workspaceID, primary, setHome, home, setSolutions, solutions); err != nil {
		return false, false, err
	}
	return setHome, setSolutions, bumpKB(ctx, tx, workspaceID)
}
