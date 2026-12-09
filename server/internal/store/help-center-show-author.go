package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// showAuthorWrite is the new value of help_centers.show_author (column) for a save that sends param
// (a nullable boolean). The column is null until someone sets it, and null shows no author, as false
// does: a Freshdesk import turns it on only while it is null (CarryOverHelpCenterShowAuthor). A save
// writes only a change of what the help center shows, so a settings form or an agent that sends back
// false for a switch nobody touched leaves it not set; left out (null) keeps it.
func showAuthorWrite(column, param string) string {
	return `CASE WHEN ` + param + `::boolean IS NULL OR ` + param + `::boolean IS NOT DISTINCT FROM COALESCE(` + column + `, false)
		THEN ` + column + ` ELSE ` + param + `::boolean END`
}

// bumpKBForAuthor bumps the knowledge base version, as bumpKB does, when agentID is the author of an
// article of the workspace: a help center that shows authors shows the agent's name on it. A workspace
// without a help center has no page to refresh, so nothing is created.
func bumpKBForAuthor(ctx context.Context, tx pgx.Tx, workspaceID, agentID string) error {
	if _, err := tx.Exec(ctx, `UPDATE help_centers SET content_version=content_version+1, updated_at=clock_timestamp()
		WHERE workspace_id=$1 AND primary_help_center
			AND EXISTS (SELECT 1 FROM kb_articles a WHERE a.workspace_id=$1 AND a.author_agent_id=$2)`, workspaceID, agentID); err != nil {
		return fmt.Errorf("bump knowledge base version: %w", err)
	}
	return nil
}

// helpCenterAuthorName is the name a help center shows for agent g: the public name, else the display
// name, never an email address. A public name cannot hold "@" (the table refuses it); a display name
// that holds one, or an empty one, shows no author (""). It is the only name the public site reads:
// kbAuthorName, which falls back to the email address, is for the app.
const helpCenterAuthorName = `COALESCE(g.public_name, CASE WHEN strpos(g.display_name, '@') = 0 THEN btrim(g.display_name) END, '')`

// shownKBAuthor is the author's name of article a on help center $H, "" when it shows no author: the
// help center does not show authors, the article is credited to nobody, or the name is empty. Read as
// the help center reader, it reaches only agents.display_name and agents.public_name.
const shownKBAuthor = `COALESCE((SELECT ` + helpCenterAuthorName + ` FROM agents g
		JOIN help_centers sh ON sh.workspace_id=g.workspace_id AND sh.id=$H AND sh.show_author
		WHERE g.workspace_id=a.workspace_id AND g.id=a.author_agent_id), '')`

// CarryOverHelpCenterShowAuthor turns show_author on on the workspace's primary help center, in tx,
// while it was never set (null), and reports whether it did: a Freshdesk import whose old portal
// showed authors. A value someone set, on or off, is never replaced, so a re-run or a sync never turns
// back on what an admin turned off. A change bumps content_version, since article pages show it.
func CarryOverHelpCenterShowAuthor(ctx context.Context, tx pgx.Tx, workspaceID string) (bool, error) {
	var current *bool
	err := tx.QueryRow(ctx, `SELECT show_author FROM help_centers WHERE workspace_id=$1 AND primary_help_center FOR UPDATE`, workspaceID).Scan(&current)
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
	if _, err := tx.Exec(ctx, `UPDATE help_centers SET show_author=true, updated_at=clock_timestamp() WHERE workspace_id=$1 AND id=$2 AND show_author IS NULL`,
		workspaceID, primary); err != nil {
		return false, err
	}
	return true, bumpKB(ctx, tx, workspaceID)
}
