package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// CarryOverHelpCenterArticleCounts turns on the article counts of the primary help center where nobody
// set them yet (show_article_counts NULL), in tx, and reports whether it did. A value an admin, an
// agent or an earlier import saved, true or false, is never replaced. A change bumps content_version,
// since the home and Solutions pages show the counts; without one nothing is written.
func CarryOverHelpCenterArticleCounts(ctx context.Context, tx pgx.Tx, workspaceID string) (bool, error) {
	primary, err := resolveHelpCenter(ctx, tx, workspaceID, "", true)
	if err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, `UPDATE help_centers SET show_article_counts=true, updated_at=clock_timestamp()
		WHERE workspace_id=$1 AND id=$2 AND show_article_counts IS NULL`, workspaceID, primary)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	return true, bumpKB(ctx, tx, workspaceID)
}
