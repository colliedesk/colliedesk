package store

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// kbArticleVisibilityColumns read article a's own visibility and its effective one, from the view every
// help center reader goes through.
const kbArticleVisibilityColumns = `a.visibility,kb_visibility_name((SELECT w.visibility_rank FROM kb_article_visibility w
	WHERE w.workspace_id=a.workspace_id AND w.id=a.id))`

// kbCollectionVisibilityColumns read collection c's own visibility and its effective one; a collection
// in the trash, which the view leaves out, has its own.
const kbCollectionVisibilityColumns = `c.visibility,kb_visibility_name(COALESCE((SELECT v.visibility_rank FROM kb_collection_visibility v
	WHERE v.workspace_id=c.workspace_id AND v.id=c.id),kb_visibility_rank(c.visibility)))`

// readKBVisibilityFrom sets article.VisibilityFrom to the most restrictive live collection the article
// is in, or a live parent of one, that holds a restriction the article itself does not, nearest and then
// by name. When that one alone does not make the article as restricted as it is (a signed_in collection
// and a help_chat one together make it agents only, the article being for everyone), VisibilityFrom is
// the signed_in one and VisibilityFromAlso the nearest help_chat one.
func readKBVisibilityFrom(ctx context.Context, tx pgx.Tx, workspaceID string, article *domain.KBArticle) error {
	article.VisibilityFrom, article.VisibilityFromAlso = nil, nil
	rows, err := tx.Query(ctx, `WITH RECURSIVE listed AS (
			SELECT collection_id AS id FROM kb_articles WHERE workspace_id=$1 AND id=$2
			UNION SELECT collection_id FROM kb_article_collections WHERE workspace_id=$1 AND article_id=$2),
		chain AS (
			SELECT c.id, c.name, c.visibility, c.parent_id, 1 AS depth FROM kb_collections c JOIN listed l ON c.id=l.id
			WHERE c.workspace_id=$1 AND c.deleted_at IS NULL
			UNION ALL SELECT p.id, p.name, p.visibility, p.parent_id, chain.depth+1 FROM kb_collections p JOIN chain ON p.id=chain.parent_id
			WHERE p.workspace_id=$1 AND p.deleted_at IS NULL AND chain.depth < 10)
		SELECT id::text, name, visibility FROM chain WHERE (kb_visibility_rank(visibility) & ~kb_visibility_rank($3)) <> 0
		ORDER BY kb_visibility_rank(visibility) DESC, depth, lower(name)`, workspaceID, article.ID, article.Visibility)
	if err != nil {
		return fmt.Errorf("read knowledge base article visibility: %w", err)
	}
	var found []domain.KBVisibilityCollection
	var from domain.KBVisibilityCollection
	if _, err := pgx.ForEachRow(rows, []any{&from.ID, &from.Name, &from.Visibility}, func() error {
		found = append(found, from)
		return nil
	}); err != nil {
		return fmt.Errorf("read knowledge base article visibility: %w", err)
	}
	if len(found) == 0 {
		return nil
	}
	first := found[0]
	article.VisibilityFrom = &first
	own, missing := domain.KBVisibilityRank(article.Visibility), domain.KBVisibilityRank(article.EffectiveVisibility)
	if (own|domain.KBVisibilityRank(first.Visibility))&missing == missing {
		return nil
	}
	for _, other := range found[1:] {
		if (own|domain.KBVisibilityRank(first.Visibility)|domain.KBVisibilityRank(other.Visibility))&missing == missing {
			also := other
			article.VisibilityFromAlso = &also
			return nil
		}
	}
	return nil
}

// kbVisibilitySnapshot returns the effective visibility rank of each published article outside the
// trash: those of ids, or every one with nil ids. guardKBVisibilityRaise compares it after a write.
func kbVisibilitySnapshot(ctx context.Context, tx pgx.Tx, workspaceID string, ids []string) (map[string]int, error) {
	rows, err := tx.Query(ctx, `SELECT id::text, visibility_rank FROM kb_article_visibility
		WHERE workspace_id=$1 AND status='published' AND deleted_at IS NULL AND ($2::uuid[] IS NULL OR id=ANY($2::uuid[]))`, workspaceID, ids)
	if err != nil {
		return nil, fmt.Errorf("read knowledge base visibility: %w", err)
	}
	ranks := map[string]int{}
	var id string
	var rank int
	if _, err := pgx.ForEachRow(rows, []any{&id, &rank}, func() error {
		ranks[id] = rank
		return nil
	}); err != nil {
		return nil, fmt.Errorf("read knowledge base visibility: %w", err)
	}
	return ranks, nil
}

// guardKBVisibilityRaise runs after a write that may show published articles to more people (a
// visibility, a collection's parent, a collection in the trash) and refuses it with a
// *domain.KBVisibilityRaiseError when an article that is now seen more widely is in a collection that
// needs approval and no review approved its published text. The caller made sure the person may
// publish; lowering a visibility always passes.
func guardKBVisibilityRaise(ctx context.Context, tx pgx.Tx, workspaceID string, before map[string]int) error {
	ids := make([]string, 0, len(before))
	for id := range before {
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}
	after, err := kbVisibilitySnapshot(ctx, tx, workspaceID, ids)
	if err != nil {
		return err
	}
	var unapproved []string
	for id, rank := range after {
		if before[id]&^rank == 0 {
			continue
		}
		article, err := readKBArticle(ctx, tx, workspaceID, id)
		if err != nil {
			return err
		}
		required, err := kbApprovalRequired(ctx, tx, workspaceID, article.CollectionIDs)
		if err != nil {
			return err
		}
		if !required {
			continue
		}
		if err := checkKBApproval(ctx, tx, workspaceID, id, nil, article.Content().Hash()); errors.Is(err, domain.ErrKBApprovalRequired) {
			unapproved = append(unapproved, id)
		} else if err != nil {
			return err
		}
	}
	if len(unapproved) > 0 {
		slices.Sort(unapproved)
		return &domain.KBVisibilityRaiseError{ArticleIDs: unapproved}
	}
	return nil
}

// setKBArticleVisibility sets an article's own visibility, guarded like any raise.
func setKBArticleVisibility(ctx context.Context, tx pgx.Tx, workspaceID, id, visibility string) error {
	before, err := kbVisibilitySnapshot(ctx, tx, workspaceID, []string{id})
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE kb_articles SET visibility=$3 WHERE workspace_id=$1 AND id=$2 AND visibility<>$3`, workspaceID, id, visibility)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	if err := guardKBVisibilityRaise(ctx, tx, workspaceID, before); err != nil {
		return err
	}
	return bumpKB(ctx, tx, workspaceID)
}

// KBArticleVisibilityRaises tells whether setting article id's own visibility would show it, while
// published, to someone who cannot see it now (between signed_in and help_chat, either way): the change
// that needs kb_articles:publish.
func (s *Store) KBArticleVisibilityRaises(ctx context.Context, workspaceID, id, visibility string) (bool, error) {
	if !savedReplyID.MatchString(id) {
		return false, nil
	}
	raises, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (bool, error) {
		var raises bool
		err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT (w.visibility_rank & ~(kb_visibility_rank($3) | w.collection_rank)) <> 0
			FROM kb_article_visibility w WHERE w.workspace_id=$1 AND w.id=$2 AND w.status='published' AND w.deleted_at IS NULL), false)`,
			workspaceID, id, visibility).Scan(&raises)
		return raises, err
	})
	return raises, kbError("read knowledge base article visibility", err)
}

// KBCollectionVisibilityRaises tells whether setting collection id's own visibility to visibility
// would let more people see it, or is not a visibility at all: the change that needs
// kb_articles:publish.
func (s *Store) KBCollectionVisibilityRaises(ctx context.Context, workspaceID, id, visibility string) (bool, error) {
	if !savedReplyID.MatchString(id) || domain.CheckKBVisibility(visibility) != nil {
		return true, nil
	}
	raises, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (bool, error) {
		var raises bool
		err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT (kb_visibility_rank(visibility) & ~kb_visibility_rank($3)) <> 0
			FROM kb_collections WHERE workspace_id=$1 AND id=$2), true)`, workspaceID, id, visibility).Scan(&raises)
		return raises, err
	})
	return raises, kbError("read knowledge base collection visibility", err)
}

// kbRequestHelpCenters lists, for workspace $1, the live help centers that take customer requests now:
// those a visitor can sign in to, so the only ones that show what is kept for signed-in customers.
const kbRequestHelpCenters = `(SELECT COALESCE(array_agg(h.id::text), '{}') FROM help_centers h
	WHERE h.workspace_id=$1 AND h.deleted_at IS NULL AND EXISTS (SELECT 1 FROM channels r WHERE r.workspace_id=h.workspace_id
		AND r.type='help_center_request' AND r.help_center_id=h.id AND r.deleted_at IS NULL AND r.enabled))`

// kbHelpCenterName is the name of help center h as the team tells them apart: its name, else its title.
const kbHelpCenterName = `COALESCE(NULLIF(h.name,''), NULLIF(h.title,''), 'the help center')`

// kbHelpCenterNames maps each live help center of workspace $1 to kbHelpCenterName.
const kbHelpCenterNames = `(SELECT COALESCE(jsonb_object_agg(h.id::text, ` + kbHelpCenterName + `), '{}') FROM help_centers h
	WHERE h.workspace_id=$1 AND h.deleted_at IS NULL)`

// fillKBVisibilityWarnings sets the VisibilityWarning of articles kept for signed-in customers that no
// help center they are on takes requests on, so nobody can sign in to read them. One query, and only
// when the page has such an article.
func fillKBVisibilityWarnings(ctx context.Context, tx pgx.Tx, workspaceID string, items ...*domain.KBArticleSummary) error {
	var ids []string
	for _, item := range items {
		item.VisibilityWarning, item.WarningHelpCenterID = nil, nil
		if item.EffectiveVisibility == domain.KBVisibleSignedIn {
			ids = append(ids, item.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT a.id::text, COALESCE(bool_or(h.id::text = ANY(`+kbRequestHelpCenters+`::text[])), false),
			COALESCE(array_agg(DISTINCT h.id::text) FILTER (WHERE h.id IS NOT NULL), '{}'),
			COALESCE(array_agg(DISTINCT `+kbHelpCenterName+`) FILTER (WHERE h.id IS NOT NULL), '{}')
		FROM kb_articles a
		LEFT JOIN kb_collections c ON c.workspace_id=a.workspace_id AND c.deleted_at IS NULL
			AND (c.id=a.collection_id OR c.id IN (SELECT x.collection_id FROM kb_article_collections x WHERE x.workspace_id=a.workspace_id AND x.article_id=a.id))
		LEFT JOIN kb_collection_help_centers p ON p.workspace_id=c.workspace_id AND p.collection_id=c.top_collection_id
		LEFT JOIN help_centers h ON h.workspace_id=p.workspace_id AND h.id=p.help_center_id AND h.deleted_at IS NULL
		WHERE a.workspace_id=$1 AND a.id=ANY($2::uuid[]) GROUP BY a.id`, workspaceID, ids)
	if err != nil {
		return fmt.Errorf("read who can sign in to knowledge base articles: %w", err)
	}
	byID := make(map[string]*domain.KBArticleSummary, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	var id string
	var readable bool
	var centers, names []string
	if _, err := pgx.ForEachRow(rows, []any{&id, &readable, &centers, &names}, func() error {
		if item := byID[id]; item != nil && !readable {
			warning := domain.KBNobodySignsIn(names)
			item.VisibilityWarning = &warning
			if len(centers) == 1 {
				center := centers[0]
				item.WarningHelpCenterID = &center
			}
		}
		return nil
	}); err != nil {
		return fmt.Errorf("read who can sign in to knowledge base articles: %w", err)
	}
	return nil
}

// kbCollectionWarning sets the VisibilityWarning of a collection kept for signed-in customers when none
// of the help centers it is shown on is one of requestHelpCenters (kbRequestHelpCenters); names are the
// workspace's help centers by id (kbHelpCenterNames).
func kbCollectionWarning(collection *domain.KBCollection, requestHelpCenters []string, names map[string]string) {
	collection.VisibilityWarning, collection.VisibilityWarningHelpCenterID = nil, nil
	if collection.EffectiveVisibility != domain.KBVisibleSignedIn {
		return
	}
	var shown []string
	for _, id := range collection.HelpCenterIDs {
		if slices.Contains(requestHelpCenters, id) {
			return
		}
		shown = append(shown, names[id])
	}
	warning := domain.KBNobodySignsIn(shown)
	collection.VisibilityWarning = &warning
	if len(collection.HelpCenterIDs) == 1 {
		center := collection.HelpCenterIDs[0]
		collection.VisibilityWarningHelpCenterID = &center
	}
}
