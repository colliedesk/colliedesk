package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/textmask"
	"github.com/jackc/pgx/v5"
)

// KBSearchesPerMinute is how many help center searches one workspace keeps in a minute. The search
// limiter bounds each client address; this bounds the rows many addresses can add to one workspace.
// A search past it is still answered, only not kept.
const KBSearchesPerMinute = 120

// kbSearchOpenWindow is how long after a search a reader's open from its results still counts.
const kbSearchOpenWindow = "24 hours"

// LogKBSearch keeps a reader's search of help center helpCenterID ("" is the primary): the words
// masked, their folded key, and how many articles the page listed. It returns the new row's id, or 0
// when the workspace already kept KBSearchesPerMinute searches in the last minute, on any of its help
// centers, when the words are empty once masked, or when the workspace has no help center (a public
// search never makes one). It runs as that help center's reader, so the row can name no other help
// center or workspace, and the reader never reads back the stored words.
func (s *Store) LogKBSearch(ctx context.Context, workspaceID, helpCenterID, query string, results int) (int64, error) {
	query = strings.Join(strings.Fields(textmask.Mask(query)), " ")
	if query == "" {
		return 0, nil
	}
	key := strings.Join(strings.Fields(FoldForAIRetrieval(query)), " ")
	return helpCenterScoped(ctx, s, workspaceID, helpCenterID, func(tx pgx.Tx, helpCenterID string) (int64, error) {
		if helpCenterID == noHelpCenter {
			return 0, nil
		}
		// One statement: the count and the insert read the same snapshot, so the cap holds per
		// statement; searches arriving at the same instant can pass it by as many as run at once. The
		// count is the whole workspace's, which the reader cannot see: kb_searches_in_last_minute()
		// counts it as the app role, for this transaction's workspace only.
		var id int64
		err := tx.QueryRow(ctx, `INSERT INTO kb_searches (workspace_id, help_center_id, query, query_key, results)
			SELECT $1, $2, $3, $4, $5 WHERE kb_searches_in_last_minute() < $6
			RETURNING id`, workspaceID, helpCenterID, query, key, results, KBSearchesPerMinute).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil
		}
		if err != nil {
			return 0, fmt.Errorf("log help center search: %w", err)
		}
		return id, nil
	})
}

// OpenKBSearch records that the reader of search searchID, on help center helpCenterID ("" is the
// primary), opened articleID from its results. It runs as that help center's reader, so a search of
// another help center or workspace, or an article that help center does not show, changes nothing;
// only the first open of a search made in the last 24 hours counts, and any other call changes
// nothing.
func (s *Store) OpenKBSearch(ctx context.Context, workspaceID, helpCenterID string, searchID int64, articleID string) error {
	_, err := helpCenterScoped(ctx, s, workspaceID, helpCenterID, func(tx pgx.Tx, helpCenterID string) (struct{}, error) {
		if helpCenterID == noHelpCenter {
			return struct{}{}, nil
		}
		_, err := tx.Exec(ctx, `UPDATE kb_searches SET opened_article_id=$4
			WHERE workspace_id=$1 AND help_center_id=$2 AND id=$3 AND opened_article_id IS NULL
			AND created_at > now() - $5::interval
			AND EXISTS (SELECT 1 FROM kb_articles a WHERE a.workspace_id=$1 AND a.id=$4)`,
			workspaceID, helpCenterID, searchID, articleID, kbSearchOpenWindow)
		if err != nil {
			return struct{}{}, fmt.Errorf("record article opened from a search: %w", err)
		}
		return struct{}{}, nil
	})
	return err
}

// ContactKBSearch records that the reader of search searchID, which found nothing, clicked the contact
// link under it on help center helpCenterID. It runs as that help center's reader, so a search of
// another help center or workspace changes nothing; only the first click of a search made in the last
// 24 hours counts, and any other call changes nothing.
func (s *Store) ContactKBSearch(ctx context.Context, workspaceID, helpCenterID string, searchID int64) error {
	_, err := helpCenterScoped(ctx, s, workspaceID, helpCenterID, func(tx pgx.Tx, helpCenterID string) (struct{}, error) {
		_, err := tx.Exec(ctx, `UPDATE kb_searches SET contacted_at=now()
			WHERE workspace_id=$1 AND help_center_id=$2 AND id=$3 AND contacted_at IS NULL AND results=0 AND created_at > now() - $4::interval`,
			workspaceID, helpCenterID, searchID, kbSearchOpenWindow)
		if err != nil {
			return struct{}{}, fmt.Errorf("record a contact click from a search: %w", err)
		}
		return struct{}{}, nil
	})
	return err
}

// DeleteOldKBSearches deletes, in every workspace, the help center searches older than retention.
// serve runs it at start and daily, with kb_searches.retention_days.
func (s *Store) DeleteOldKBSearches(ctx context.Context, retention time.Duration) (int64, error) {
	var deleted int64
	err := s.db.Privileged(ctx, database.PrivilegeKBSearchRetention, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM kb_searches WHERE created_at < $1`, s.now().Add(-retention))
		if err != nil {
			return fmt.Errorf("delete old help center searches: %w", err)
		}
		deleted = tag.RowsAffected()
		return nil
	})
	return deleted, err
}
