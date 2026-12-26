package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// PrimaryHelpCenterKey names the workspace's primary help center where an id is asked for.
const PrimaryHelpCenterKey = "primary"

// KBLinkCenter is the help center a reply links articles on: Open says whether its address serves pages
// now, Shown the articles asked about that it shows.
type KBLinkCenter struct {
	Site  domain.HelpCenterSite
	Open  bool
	Shown map[string]bool
}

// KBLinkCenter reads help center helpCenterID (an id, or PrimaryHelpCenterKey) as the place to link the
// articles from. One deleted since, whose id a conversation keeps, is read as the primary; an id that is
// no help center of the workspace is domain.ErrHelpCenterNotFound.
func (s *Store) KBLinkCenter(ctx context.Context, workspaceID, helpCenterID string, articleIDs []string) (KBLinkCenter, error) {
	var center KBLinkCenter
	id, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (string, error) {
		if helpCenterID == PrimaryHelpCenterKey {
			return resolveHelpCenter(ctx, tx, workspaceID, "", false)
		}
		if !savedReplyID.MatchString(helpCenterID) {
			return "", domain.ErrHelpCenterNotFound
		}
		var id *string
		err := tx.QueryRow(ctx, `SELECT CASE WHEN deleted_at IS NULL THEN id ELSE primary_help_center_id($1) END::text FROM help_centers
			WHERE workspace_id=$1 AND id=$2`, workspaceID, helpCenterID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", domain.ErrHelpCenterNotFound
		}
		if err != nil || id == nil {
			return "", err
		}
		return *id, nil
	})
	if err != nil || id == "" {
		return center, err
	}
	if center.Site, center.Open, err = s.OpenHelpCenterAt(ctx, workspaceID, id); err != nil {
		return center, err
	}
	// Without a domain of its own it is served below the primary's address, which is closed with the primary.
	if center.Open && !center.Site.Primary && center.Site.CustomHost == "" {
		if _, center.Open, err = s.OpenHelpCenterAt(ctx, workspaceID, ""); err != nil {
			return center, err
		}
	}
	shown, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]string, error) {
		rows, err := tx.Query(ctx, `SELECT DISTINCT a.id::text FROM kb_articles a
			JOIN kb_collections c ON c.workspace_id=a.workspace_id AND c.deleted_at IS NULL
				AND (c.id=a.collection_id OR c.id IN (SELECT x.collection_id FROM kb_article_collections x WHERE x.workspace_id=a.workspace_id AND x.article_id=a.id))
			JOIN kb_collection_help_centers p ON p.workspace_id=c.workspace_id AND p.collection_id=c.top_collection_id AND p.help_center_id=$2
			WHERE a.workspace_id=$1 AND a.id=ANY($3::uuid[])`, workspaceID, id, articleIDs)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowTo[string])
	})
	if err != nil {
		return center, fmt.Errorf("read the articles a help center shows: %w", err)
	}
	center.Shown = make(map[string]bool, len(shown))
	for _, article := range shown {
		center.Shown[article] = true
	}
	return center, nil
}
