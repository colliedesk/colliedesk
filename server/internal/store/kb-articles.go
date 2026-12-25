package store

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// kbArticleChangeColumns read a version row v with its person p.
const kbArticleChangeColumns = `v.version,v.kind,v.restored_from_version,v.changed_by_agent_id::text,COALESCE(NULLIF(p.display_name,''),p.email),
	v.token_id::text,v.token_label,v.agent_request_id::text,v.created_at`

// kbArticleSelect reads articles a with their newest version; extra columns follow the change columns.
func kbArticleSelect(extra, join string) string {
	return `SELECT a.id::text,a.number,a.collection_id::text,a.position,a.title,a.slug,a.status,a.published_at,a.author_agent_id::text,a.created_at,` + kbArticleToken + `,` + kbHasDraft + `,` +
		kbArticleVisibilityColumns + `,` + kbArticleChangeColumns + extra + `
	FROM kb_articles a
	LEFT JOIN LATERAL (SELECT * FROM kb_article_versions x WHERE x.workspace_id=a.workspace_id AND x.article_id=a.id ORDER BY x.version DESC LIMIT 1) v ON true
	LEFT JOIN agents p ON p.workspace_id=v.workspace_id AND p.id=v.changed_by_agent_id` + join
}

// fillKBCollectionIDs sets the CollectionIDs of articles read by scanKBSummary: the home first, then the
// other collections outside the trash each is listed in, by name. One query for the whole page.
func fillKBCollectionIDs(ctx context.Context, tx pgx.Tx, workspaceID string, items ...*domain.KBArticleSummary) error {
	ids := make([]string, 0, len(items))
	byID := make(map[string]*domain.KBArticleSummary, len(items))
	for _, item := range items {
		item.CollectionIDs = []string{item.CollectionID}
		ids = append(ids, item.ID)
		byID[item.ID] = item
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT x.article_id::text, x.collection_id::text FROM kb_article_collections x
		JOIN kb_collections c ON c.workspace_id=x.workspace_id AND c.id=x.collection_id AND c.deleted_at IS NULL
		WHERE x.workspace_id=$1 AND x.article_id=ANY($2::uuid[]) ORDER BY lower(c.name), c.id`, workspaceID, ids)
	if err != nil {
		return fmt.Errorf("read knowledge base article collections: %w", err)
	}
	var articleID, collectionID string
	if _, err := pgx.ForEachRow(rows, []any{&articleID, &collectionID}, func() error {
		if item := byID[articleID]; item != nil && collectionID != item.CollectionID {
			item.CollectionIDs = append(item.CollectionIDs, collectionID)
		}
		return nil
	}); err != nil {
		return fmt.Errorf("read knowledge base article collections: %w", err)
	}
	return nil
}

func scanKBSummary(row pgx.Row, extra ...any) (domain.KBArticleSummary, error) {
	var item domain.KBArticleSummary
	var change changeRow
	targets := append([]any{&item.ID, &item.Number, &item.CollectionID, &item.Position, &item.Title, &item.Slug, &item.Status, &item.PublishedAt, &item.AuthorAgentID,
		&item.CreatedAt, &item.UpdatedAt, &item.HasDraft, &item.Visibility, &item.EffectiveVisibility}, change.targets()...)
	if err := row.Scan(append(targets, extra...)...); err != nil {
		return item, err
	}
	item.CreatedAt, item.UpdatedAt, item.PublishedAt = domain.UTC(item.CreatedAt), domain.UTC(item.UpdatedAt), domain.UTCOptional(item.PublishedAt)
	item.LastChange = change.change()
	return item, nil
}

// readKBArticle reads one article of the workspace, in or out of the trash, with its text and translations.
func readKBArticle(ctx context.Context, tx pgx.Tx, workspaceID, id string) (domain.KBArticle, error) {
	var article domain.KBArticle
	var excludedAt *time.Time
	var excludedBy, excludedByName *string
	var gap, reply, mail []byte
	summary, err := scanKBSummary(tx.QueryRow(ctx, kbArticleSelect(`,a.body_md,a.seo_title,a.seo_description,a.show_contents,a.source_html IS NOT NULL,a.deleted_at,a.ai_excluded_at,a.ai_excluded_by_agent_id::text,COALESCE(NULLIF(x.display_name,''),x.email),a.source_meta->'gap',a.source_meta->'reply',a.source_meta->'email'`,
		` LEFT JOIN agents x ON x.workspace_id=a.workspace_id AND x.id=a.ai_excluded_by_agent_id`)+` WHERE a.workspace_id=$1 AND a.id=$2`, workspaceID, id),
		&article.BodyMD, &article.SEOTitle, &article.SEODescription, &article.ShowContents, &article.HasSourceHTML, &article.DeletedAt, &excludedAt, &excludedBy, &excludedByName, &gap, &reply, &mail)
	if errors.Is(err, pgx.ErrNoRows) {
		return article, domain.ErrKBArticleNotFound
	}
	if err != nil {
		return article, err
	}
	article.KBArticleSummary, article.DeletedAt = summary, domain.UTCOptional(article.DeletedAt)
	if excludedAt != nil {
		article.AIExclusion = &domain.KBAIExclusion{At: domain.UTC(*excludedAt)}
		if excludedBy != nil && excludedByName != nil {
			article.AIExclusion.By = &domain.SavedReplyPerson{AgentID: excludedBy, Name: *excludedByName}
		}
	}
	if err := fillKBSummaries(ctx, tx, workspaceID, &article.KBArticleSummary); err != nil {
		return article, err
	}
	article.VisibilityWarningHelpCenterID = article.WarningHelpCenterID
	if article.GapSource, err = readKBArticleGapSource(ctx, tx, workspaceID, gap); err != nil {
		return article, err
	}
	if article.ReplySource, err = readKBArticleReplySource(ctx, tx, workspaceID, reply); err != nil {
		return article, err
	}
	article.EmailSource = readKBArticleEmailSource(mail)
	if err := readKBVisibilityFrom(ctx, tx, workspaceID, &article); err != nil {
		return article, err
	}
	if article.Draft, err = readKBArticleDraft(ctx, tx, workspaceID, article); err != nil {
		return article, err
	}
	if err := fillKBArticleAttachments(ctx, tx, workspaceID, &article); err != nil {
		return article, err
	}
	if err := fillKBDraftTags(ctx, tx, workspaceID, &article); err != nil {
		return article, err
	}
	article.Translations, err = listKBArticleTranslations(ctx, tx, workspaceID, id)
	return article, err
}

// GetKBArticle returns one article of the workspace, also from the trash.
func (s *Store) GetKBArticle(ctx context.Context, workspaceID, id string) (domain.KBArticle, error) {
	if !savedReplyID.MatchString(id) {
		return domain.KBArticle{}, domain.ErrKBArticleNotFound
	}
	article, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.KBArticle, error) { return readKBArticle(ctx, tx, workspaceID, id) })
	return article, kbError("get knowledge base article", err)
}

// The orders of an article list without a search: most recently updated first, or the help center's.
const (
	KBSortRecent = "recent"
	KBSortManual = "manual"
)

// The review states of an article's unpublished text an article list narrows to.
const (
	KBInReview = "in_review"
	KBApproved = "approved"
)

// likePattern escapes the wildcards of ILIKE so the text matches as typed.
var likePattern = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// kbQuery turns text into a tsquery that matches every word as a prefix. The words come from
// kb_search_vector, the function that made the search column, so an address, a hyphenated word or
// a URL is split the same way on both sides. Text without a word gives NULL, which matches nothing.
// The lexemes are cast, not parsed again, so nothing in them is read as tsquery syntax.
const kbQuery = `(SELECT string_agg('''' || replace(replace(lexeme, '\', '\\'), '''', '''''') || ''':*', ' & ')::tsquery
	FROM unnest(kb_search_vector($2::text)))`

// ListKBArticles returns one page of the workspace's live articles without their text, and the
// cursor of the next page ("" on the last one).
func (s *Store) ListKBArticles(ctx context.Context, workspaceID string, filter KBArticleFilter) ([]domain.KBArticleSummary, string, error) {
	offset := 0
	if filter.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(filter.Cursor)
		value, found := strings.CutPrefix(string(raw), "o:")
		parsed, parseErr := strconv.Atoi(value)
		if err != nil || !found || parseErr != nil || parsed < 0 {
			return nil, "", ErrBadCursor
		}
		offset = parsed
	}
	query := strings.TrimSpace(filter.Query)
	args := []any{workspaceID, query, filter.Limit + 1, offset}
	where, args, ok := filter.where(args)
	if !ok {
		return []domain.KBArticleSummary{}, "", nil
	}
	sort := filter.Sort
	if sort == "" && filter.CollectionID != "" && !filter.IncludeSubcollections {
		sort = KBSortManual
	}
	order := ` ORDER BY a.updated_at DESC, a.id DESC`
	join, with := ``, ``
	switch {
	case query == "" && sort == KBSortManual && filter.CollectionID != "" && !filter.IncludeSubcollections:
		join = kbArticleCollection
		order = ` ORDER BY ` + kbArticlesBy(kbArticleMode, `a.position`, `a.title`)
	case query == "" && sort == KBSortManual:
		// Across collections, as the help center lists them: a collection's articles, then those listed in
		// it from another home, then its collections'. An article listed twice shows once, at its first place.
		inside := `true`
		if filter.CollectionID != "" {
			args = append(args, filter.CollectionID)
			inside = `l.id = ANY(` + fmt.Sprintf(kbLiveSubtreeSQL, len(args)) + `)`
		}
		with, join = kbTreeOrder, kbFirstListing(inside)
		order = ` ORDER BY fl.path NULLS LAST, fl.extra, ` + kbArticlesBy(kbArticleMode, `CASE WHEN fl.extra THEN 0 ELSE a.position END`, `a.title`)
	}
	if query != "" {
		args = append(args, "%"+likePattern.Replace(query)+"%")
		join = ` CROSS JOIN LATERAL (SELECT ` + kbQuery + ` AS q) t`
		where += fmt.Sprintf(` AND (a.search @@ t.q OR a.title ILIKE $%d)`, len(args))
		order = ` ORDER BY COALESCE(ts_rank(a.search, t.q), 0) DESC, a.updated_at DESC, a.id DESC`
	} else {
		where += ` AND $2::text = ''`
	}
	items, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]domain.KBArticleSummary, error) {
		if err := checkKBFilterLocale(ctx, tx, workspaceID, filter.Locale); err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, with+kbArticleSelect(``, join)+where+order+` LIMIT $3 OFFSET $4`, args...)
		if err != nil {
			return nil, err
		}
		items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.KBArticleSummary, error) { return scanKBSummary(row) })
		if err != nil {
			return nil, err
		}
		pointers := make([]*domain.KBArticleSummary, len(items))
		for index := range items {
			pointers[index] = &items[index]
		}
		return items, fillKBSummaries(ctx, tx, workspaceID, pointers...)
	})
	if err != nil {
		return nil, "", fmt.Errorf("list knowledge base articles: %w", err)
	}
	next := ""
	if len(items) > filter.Limit {
		items = items[:filter.Limit]
		next = base64.RawURLEncoding.EncodeToString([]byte("o:" + strconv.Itoa(offset+filter.Limit)))
	}
	return items, next, nil
}

// ListTrashedKBArticles returns one page of the articles in the trash, most recently deleted first.
func (s *Store) ListTrashedKBArticles(ctx context.Context, workspaceID string, limit int, cursor string) ([]domain.TrashedKBArticle, string, error) {
	query := kbArticleSelect(`,a.deleted_at,a.deleted_by_agent_id::text,COALESCE(NULLIF(d.display_name,''),d.email)`,
		` LEFT JOIN agents d ON d.workspace_id=a.workspace_id AND d.id=a.deleted_by_agent_id`) + ` WHERE a.workspace_id=$1 AND a.deleted_at IS NOT NULL`
	args := []any{workspaceID, limit + 1}
	if cursor != "" {
		at, id, err := decodeTrashCursor(cursor)
		if err != nil {
			return nil, "", err
		}
		query += ` AND (a.deleted_at, a.id) < ($3, $4)`
		args = append(args, at, id)
	}
	items, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]domain.TrashedKBArticle, error) {
		rows, err := tx.Query(ctx, query+` ORDER BY a.deleted_at DESC, a.id DESC LIMIT $2`, args...)
		if err != nil {
			return nil, err
		}
		items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.TrashedKBArticle, error) {
			var item domain.TrashedKBArticle
			var deleterID, deleterName *string
			summary, err := scanKBSummary(row, &item.DeletedAt, &deleterID, &deleterName)
			if err != nil {
				return item, err
			}
			item.KBArticleSummary, item.DeletedAt = summary, domain.UTC(item.DeletedAt)
			item.DeletedBy = savedReplyPerson(deleterID, deleterName)
			item.PurgesAt = item.DeletedAt.Add(domain.KBTrashRetention)
			return item, nil
		})
		if err != nil {
			return nil, err
		}
		pointers := make([]*domain.KBArticleSummary, len(items))
		for index := range items {
			pointers[index] = &items[index].KBArticleSummary
		}
		return items, fillKBSummaries(ctx, tx, workspaceID, pointers...)
	})
	if err != nil {
		return nil, "", fmt.Errorf("list knowledge base article trash: %w", err)
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		next = base64.RawURLEncoding.EncodeToString([]byte(last.DeletedAt.Format(time.RFC3339Nano) + " " + last.ID))
	}
	return items, next, nil
}

// addKBArticleVersion records the article as it is now as its next version, links the media its
// text points at, and bumps the knowledge base version. The caller changed the row in tx first, so
// the row lock orders concurrent versions of one article.
func addKBArticleVersion(ctx context.Context, tx pgx.Tx, workspaceID, articleID string, actor Actor, kind string, restoredFrom *int) error {
	return addKBArticleVersionNaming(ctx, tx, workspaceID, articleID, actor, kind, restoredFrom, nil, nil)
}

// addKBArticleVersionNaming is addKBArticleVersion for a version that also names the author before
// and after (kind author_change): versions are never updated once written.
func addKBArticleVersionNaming(ctx context.Context, tx pgx.Tx, workspaceID, articleID string, actor Actor, kind string, restoredFrom *int, authorFrom, authorTo *string) error {
	var status string
	if err := tx.QueryRow(ctx, `INSERT INTO kb_article_versions(workspace_id,article_id,version,kind,restored_from_version,title,slug,body_md,seo_title,seo_description,show_contents,status,collection_id,
			changed_by_agent_id,token_id,token_label,agent_request_id,created_at,author_from_agent_id,author_to_agent_id)
		SELECT a.workspace_id,a.id,COALESCE((SELECT max(version) FROM kb_article_versions WHERE workspace_id=$1 AND article_id=$2),0)+1,
			$3,$4,a.title,a.slug,a.body_md,a.seo_title,a.seo_description,a.show_contents,a.status,a.collection_id,$5,t.id,t.label,$7,clock_timestamp(),$8,$9
		FROM kb_articles a LEFT JOIN sessions t ON t.workspace_id=a.workspace_id AND t.id=$6
		WHERE a.workspace_id=$1 AND a.id=$2 RETURNING status`,
		workspaceID, articleID, kind, restoredFrom, optionalID(actor.AgentID), optionalID(actor.TokenID), optionalID(actor.RequestID), authorFrom, authorTo).Scan(&status); err != nil {
		return fmt.Errorf("record knowledge base article version: %w", err)
	}
	if err := noteKBTextWriter(ctx, tx, workspaceID, articleID, nil, actor, kind, status); err != nil {
		return err
	}
	if _, err := linkKBMedia(ctx, tx, workspaceID, articleID); err != nil {
		return err
	}
	return bumpKB(ctx, tx, workspaceID)
}

// linkKBMedia links to the article the media its text and translations name, as the database holds
// them now, and marks which links are current: named by the current text or a translation. Media in
// the library's trash that a text names comes out of it, so saving, restoring a version, taking the
// article out of the trash or importing it again never leaves it showing an item the purge may
// delete. Each item's row is locked before the link is written, so a trash or purge of it in progress
// is waited for (PurgeKBTrash). Only media of this workspace is linked; it returns the named ids no item has.
func linkKBMedia(ctx context.Context, tx pgx.Tx, workspaceID, articleID string) ([]string, error) {
	var text string
	if err := tx.QueryRow(ctx, `SELECT a.body_md || ' ' || COALESCE((SELECT string_agg(t.body_md, ' ') FROM kb_article_translations t
			WHERE t.workspace_id=a.workspace_id AND t.article_id=a.id), '')
			|| ' ' || COALESCE((SELECT string_agg(d.body_md, ' ') FROM kb_article_drafts d WHERE d.workspace_id=a.workspace_id AND d.article_id=a.id), '')
		FROM kb_articles a WHERE a.workspace_id=$1 AND a.id=$2`, workspaceID, articleID).Scan(&text); err != nil {
		return nil, fmt.Errorf("read knowledge base article texts: %w", err)
	}
	named := domain.KBMediaIDs(text)
	if named == nil {
		named = []string{}
	}
	found, err := lockNamedKBMedia(ctx, tx, workspaceID, named)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO kb_article_media(workspace_id,article_id,media_id,current)
		SELECT $1,$2,id,true FROM unnest($3::uuid[]) id ON CONFLICT (workspace_id,article_id,media_id) DO NOTHING`, workspaceID, articleID, found); err != nil {
		return nil, fmt.Errorf("link knowledge base media: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE kb_article_media SET current = (media_id = ANY($3::uuid[]))
		WHERE workspace_id=$1 AND article_id=$2 AND current <> (media_id = ANY($3::uuid[]))`, workspaceID, articleID, found); err != nil {
		return nil, fmt.Errorf("mark current knowledge base media: %w", err)
	}
	missing := []string{}
	for _, id := range named {
		if !slices.Contains(found, id) {
			missing = append(missing, id)
		}
	}
	return missing, nil
}

// lockNamedKBMedia takes the items of named that are in the library's trash out of it, then locks every
// named item FOR SHARE, both in id order, and returns the ids that exist. Shares let saves and
// replacements that name the same item run side by side; a trash, restore or purge waits. Only items in
// the trash are locked exclusively, and the trash's own writes lock only the rows of their side (a
// trash only live rows, a restore or purge only trashed ones), so no two of them wait on each other in
// a cycle. Taking FOR SHARE first and updating after deadlocked two saves of one trashed item;
// locking every named item exclusively deadlocked a replacement against a save.
func lockNamedKBMedia(ctx context.Context, tx pgx.Tx, workspaceID string, named []string) ([]string, error) {
	if _, err := tx.Exec(ctx, `UPDATE kb_media m SET deleted_at=NULL, deleted_by_agent_id=NULL, updated_at=clock_timestamp(), last_uploaded_at=clock_timestamp()
		FROM (SELECT id FROM kb_media WHERE workspace_id=$1 AND id=ANY($2::uuid[]) AND deleted_at IS NOT NULL ORDER BY id FOR NO KEY UPDATE) t
		WHERE m.workspace_id=$1 AND m.id=t.id AND m.deleted_at IS NOT NULL`, workspaceID, named); err != nil {
		return nil, fmt.Errorf("restore knowledge base media from the trash: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT id::text, deleted_at IS NOT NULL FROM kb_media WHERE workspace_id=$1 AND id=ANY($2::uuid[]) ORDER BY id FOR SHARE`, workspaceID, named)
	if err != nil {
		return nil, fmt.Errorf("lock knowledge base media: %w", err)
	}
	var found, trashedSince []string
	var id string
	var inTrash bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &inTrash}, func() error {
		found = append(found, id)
		if inTrash {
			trashedSince = append(trashedSince, id)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("lock knowledge base media: %w", err)
	}
	// A move to the trash that committed while the share waited for it is undone now, under the share,
	// so nothing can trash the item again before this save commits.
	if len(trashedSince) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE kb_media SET deleted_at=NULL, deleted_by_agent_id=NULL, updated_at=clock_timestamp(), last_uploaded_at=clock_timestamp()
			WHERE workspace_id=$1 AND id=ANY($2::uuid[])`, workspaceID, trashedSince); err != nil {
			return nil, fmt.Errorf("restore knowledge base media from the trash: %w", err)
		}
	}
	return found, nil
}

// admitKBArticle takes the knowledge base lock, refuses a full workspace (the trash counts) and returns
// the next article number.
func admitKBArticle(ctx context.Context, tx pgx.Tx, workspaceID string) (int64, error) {
	if err := lockKB(ctx, tx, workspaceID); err != nil {
		return 0, err
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM kb_articles WHERE workspace_id=$1`, workspaceID).Scan(&count); err != nil {
		return 0, err
	}
	if count >= domain.MaxKBArticles {
		return 0, domain.ErrKBArticleLimit
	}
	var number int64
	if err := tx.QueryRow(ctx, `INSERT INTO help_centers(workspace_id,last_article_number) VALUES($1,1)
		ON CONFLICT (workspace_id) WHERE primary_help_center DO UPDATE SET last_article_number=help_centers.last_article_number+1 RETURNING last_article_number`, workspaceID).Scan(&number); err != nil {
		return 0, fmt.Errorf("number the article: %w", err)
	}
	return number, nil
}

// checkKBCollection refuses a collection that is missing or in the trash. The share lock holds off a
// concurrent delete of the collection until this transaction commits, and makes this read wait for one
// in progress, so a live article never lands in a collection in the trash.
func checkKBCollection(ctx context.Context, tx pgx.Tx, workspaceID, id string) error {
	if !savedReplyID.MatchString(id) {
		return &domain.InvalidKBError{Message: "The collection was not found."}
	}
	var live bool
	err := tx.QueryRow(ctx, `SELECT deleted_at IS NULL FROM kb_collections WHERE workspace_id=$1 AND id=$2 FOR SHARE`, workspaceID, id).Scan(&live)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !live) {
		return &domain.InvalidKBError{Message: "The collection was not found, or it is in the trash."}
	}
	return err
}

// checkKBExtraCollections refuses extra collections of an article with home collection home that are
// not ids, are named twice (or are the home), or are missing or in the trash in this workspace; it takes
// the same share lock as checkKBCollection, in id order.
func checkKBExtraCollections(ctx context.Context, tx pgx.Tx, workspaceID, home string, extras []string) ([]string, error) {
	if len(extras) >= domain.MaxKBCollections {
		return nil, &domain.InvalidKBError{Message: fmt.Sprintf("An article is listed in at most %d collections.", domain.MaxKBCollections)}
	}
	seen := map[string]bool{strings.ToLower(home): true}
	cleaned := make([]string, 0, len(extras))
	for _, id := range extras {
		if !savedReplyID.MatchString(id) {
			return nil, &domain.InvalidKBError{Message: fmt.Sprintf("%q in collection_ids is not a collection id; list them with GET /api/v1/kb/collections.", id)}
		}
		id = strings.ToLower(id)
		if seen[id] {
			return nil, &domain.InvalidKBError{Message: fmt.Sprintf("Collection %s is in collection_ids twice; name each collection once, the home first.", id)}
		}
		seen[id] = true
		cleaned = append(cleaned, id)
	}
	rows, err := tx.Query(ctx, `SELECT id::text FROM kb_collections WHERE workspace_id=$1 AND id=ANY($2::uuid[]) AND deleted_at IS NULL ORDER BY id FOR SHARE`, workspaceID, cleaned)
	if err != nil {
		return nil, err
	}
	live, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	for _, id := range cleaned {
		if !slices.Contains(live, id) {
			return nil, &domain.InvalidKBError{Message: fmt.Sprintf("Collection %s was not found in this workspace, or it is in the trash; list them with GET /api/v1/kb/collections.", id)}
		}
	}
	return cleaned, nil
}

// setKBArticleCollections lists the article in extras besides its home and nowhere else outside the
// trash: a link to a collection in the trash stays, so restoring that collection lists the article again.
func setKBArticleCollections(ctx context.Context, tx pgx.Tx, workspaceID, articleID string, extras []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM kb_article_collections x USING kb_collections c
		WHERE x.workspace_id=$1 AND x.article_id=$2 AND c.workspace_id=x.workspace_id AND c.id=x.collection_id
			AND (c.deleted_at IS NULL OR c.id=(SELECT collection_id FROM kb_articles WHERE workspace_id=$1 AND id=$2)) AND x.collection_id <> ALL($3::uuid[])`,
		workspaceID, articleID, extras); err != nil {
		return fmt.Errorf("unlist knowledge base article: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO kb_article_collections(workspace_id,article_id,collection_id)
		SELECT $1,$2,id FROM unnest($3::uuid[]) id ON CONFLICT DO NOTHING`, workspaceID, articleID, extras); err != nil {
		return fmt.Errorf("list knowledge base article: %w", err)
	}
	return nil
}

// KBArticleInput is a new article; an empty Slug is made from the title, an empty Status is a draft.
// ExtraCollectionIDs list it in more collections besides its home, CollectionID.
type KBArticleInput struct {
	CollectionID, Title, Slug, BodyMD, Status string
	ExtraCollectionIDs                        []string
	// Visibility is who may see the article (domain.KBVisibilities); empty is everyone.
	Visibility string
	// SEOTitle and SEODescription are the search fields; empty uses the defaults.
	SEOTitle, SEODescription string
	// ShowContents turns the article's list of headings on its page on or off; nil leaves it on.
	ShowContents *bool
	// TemplateID copies that template's body as BodyMD, which is then empty. The article keeps the
	// copy: editing the template later never changes it.
	TemplateID string
	// BodyFromCollection starts the article from its home collection's default template, if it has
	// one; BodyMD is then empty.
	BodyFromCollection bool
	// Tags are the article's tags; domain.CleanKBTags cleans them.
	Tags []string
	// GapID and GapConversationIDs record, in source_meta, the knowledge gap a draft was written
	// for and the conversations it was written from; GapRequested that a person started it from the
	// conversations that asked for it.
	GapID              string
	GapConversationIDs []string
	GapRequested       bool
	// Reply records, in source_meta, the sent reply the article was made from, already masked.
	Reply *domain.KBArticleReplySource
	// Email records, in source_meta, the sender and date of the mail a forward to the knowledge base
	// address carried.
	Email *domain.KBArticleEmailSource
}

// CreateKBArticle adds an article with the next number of the workspace and its first version.
func (s *Store) CreateKBArticle(ctx context.Context, workspaceID string, actor Actor, input KBArticleInput) (domain.KBArticle, error) {
	title, err := prepareKBArticle(&input)
	if err != nil {
		return domain.KBArticle{}, err
	}
	article, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.KBArticle, error) {
		return insertKBArticle(ctx, tx, workspaceID, actor, title, input)
	})
	return article, kbError("create knowledge base article", err)
}

// InsertKBArticle is CreateKBArticle in the caller's transaction of the workspace: the AI queue writes
// an article and what it was written for together.
func InsertKBArticle(ctx context.Context, tx pgx.Tx, workspaceID string, actor Actor, input KBArticleInput) (domain.KBArticle, error) {
	title, err := prepareKBArticle(&input)
	if err != nil {
		return domain.KBArticle{}, err
	}
	return insertKBArticle(ctx, tx, workspaceID, actor, title, input)
}

// prepareKBArticle checks and cleans a new article before anything is written, filling in the slug,
// status and visibility it defaults to, and returns its clean title.
func prepareKBArticle(input *KBArticleInput) (string, error) {
	title, err := domain.CleanKBText("title", input.Title, domain.MaxKBArticleTitle)
	if err != nil {
		return "", err
	}
	if input.Slug == "" {
		input.Slug = domain.Slugify(title, "article")
	} else if err := domain.CheckKBSlug(input.Slug); err != nil {
		return "", err
	}
	if err := cleanKBBody(&input.BodyMD); err != nil {
		return "", err
	}
	if input.SEOTitle, err = domain.CleanKBSEO("search title", input.SEOTitle, domain.MaxKBSEOTitle); err != nil {
		return "", err
	}
	if input.SEODescription, err = domain.CleanKBSEO("meta description", input.SEODescription, domain.MaxKBSEODescription); err != nil {
		return "", err
	}
	if input.Status == "" {
		input.Status = domain.KBDraft
	}
	if err := domain.CheckKBStatus(input.Status); err != nil {
		return "", err
	}
	if input.Visibility == "" {
		input.Visibility = domain.KBVisibleEveryone
	}
	if err := domain.CheckKBVisibility(input.Visibility); err != nil {
		return "", err
	}
	if input.Tags, err = domain.CleanKBTags(input.Tags); err != nil {
		return "", err
	}
	return title, nil
}

// insertKBArticle writes an article prepareKBArticle checked, with its collections, tags and first
// version, inside tx.
func insertKBArticle(ctx context.Context, tx pgx.Tx, workspaceID string, actor Actor, title string, input KBArticleInput) (domain.KBArticle, error) {
	number, err := admitKBArticle(ctx, tx, workspaceID)
	if err != nil {
		return domain.KBArticle{}, err
	}
	if err := checkKBCollection(ctx, tx, workspaceID, input.CollectionID); err != nil {
		return domain.KBArticle{}, err
	}
	extras, err := checkKBExtraCollections(ctx, tx, workspaceID, input.CollectionID, input.ExtraCollectionIDs)
	if err != nil {
		return domain.KBArticle{}, err
	}
	if input.BodyMD, err = kbArticleStartingBody(ctx, tx, workspaceID, input); err != nil {
		return domain.KBArticle{}, err
	}
	var id string
	if err := tx.QueryRow(ctx, `INSERT INTO kb_articles(workspace_id,collection_id,number,title,slug,body_md,status,published_at,author_agent_id,position,seo_title,seo_description,show_contents,visibility)
		VALUES($1,$2,$3,$4,$5,$6,$7,CASE WHEN $7='published' THEN clock_timestamp() END,$8,`+kbArticleEnd(`$2::uuid`)+`,$9,$10,COALESCE($11,true),$12) RETURNING id::text`,
		workspaceID, input.CollectionID, number, title, input.Slug, input.BodyMD, input.Status, optionalID(actor.AgentID), input.SEOTitle, input.SEODescription, input.ShowContents,
		input.Visibility).Scan(&id); err != nil {
		return domain.KBArticle{}, err
	}
	if err := setKBArticleCollections(ctx, tx, workspaceID, id, extras); err != nil {
		return domain.KBArticle{}, err
	}
	if err := replaceKBArticleTags(ctx, tx, workspaceID, id, input.Tags); err != nil {
		return domain.KBArticle{}, err
	}
	if err := writeKBArticleSource(ctx, tx, workspaceID, id, input); err != nil {
		return domain.KBArticle{}, err
	}
	if err := addKBArticleVersion(ctx, tx, workspaceID, id, actor, domain.KBArticleCreated, nil); err != nil {
		return domain.KBArticle{}, err
	}
	article, err := readKBArticle(ctx, tx, workspaceID, id)
	if err != nil {
		return domain.KBArticle{}, err
	}
	return article, guardKBPublish(ctx, tx, workspaceID, id, nil, kbPublishState{}, articlePublishState(article))
}

// KBArticleChange is a partial update of an article; a nil field stays as it is. ExtraCollectionIDs
// replaces the collections it is listed in besides its home; without it, a new home leaves the others
// as they are, except the new home itself.
type KBArticleChange struct {
	Title, Slug, BodyMD, CollectionID, Status *string
	SEOTitle, SEODescription                  *string
	ShowContents                              *bool
	ExtraCollectionIDs                        *[]string
	// Autosave records no version: an editor saving while the person types changes only the title
	// and the text, and the next save records them.
	Autosave bool
	// Visibility applies at once, also to a published article, and is not a version of its text.
	Visibility *string
	// Tags replaces the article's tags; a published article's go to its draft, as its text does.
	Tags *[]string
	// AuthorAgentID credits the article to another active team member at once, also on a published
	// article, as a version of kind author_change.
	AuthorAgentID *string
	// Position puts the article back at this place in its collection, as undo of a bulk move does;
	// without it a move goes to the end of the new collection.
	Position *int
}

// immediate tells whether the change sets something that applies at once, and whether that is all
// it sets.
func (change KBArticleChange) immediate() (some, only bool) {
	rest := change
	rest.Visibility, rest.AuthorAgentID = nil, nil
	some = change.Visibility != nil || change.AuthorAgentID != nil
	return some, some && rest == (KBArticleChange{})
}

// UpdateKBArticle changes a live article and records the version. seen is the updated_at the client read.
func (s *Store) UpdateKBArticle(ctx context.Context, workspaceID string, actor Actor, id string, seen time.Time, change KBArticleChange) (domain.KBArticle, error) {
	if !savedReplyID.MatchString(id) {
		return domain.KBArticle{}, domain.ErrKBArticleNotFound
	}
	if change.Title != nil {
		title, err := domain.CleanKBText("title", *change.Title, domain.MaxKBArticleTitle)
		if err != nil {
			return domain.KBArticle{}, err
		}
		change.Title = &title
	}
	if change.Slug != nil {
		if err := domain.CheckKBSlug(*change.Slug); err != nil {
			return domain.KBArticle{}, err
		}
	}
	if change.BodyMD != nil {
		if err := cleanKBBody(change.BodyMD); err != nil {
			return domain.KBArticle{}, err
		}
	}
	if change.Status != nil {
		if err := domain.CheckKBStatus(*change.Status); err != nil {
			return domain.KBArticle{}, err
		}
	}
	if change.Visibility != nil {
		if err := domain.CheckKBVisibility(*change.Visibility); err != nil {
			return domain.KBArticle{}, err
		}
	}
	if change.Tags != nil {
		tags, err := domain.CleanKBTags(*change.Tags)
		if err != nil {
			return domain.KBArticle{}, err
		}
		change.Tags = &tags
	}
	for _, field := range []struct {
		value **string
		what  string
		limit int
	}{{&change.SEOTitle, "search title", domain.MaxKBSEOTitle}, {&change.SEODescription, "meta description", domain.MaxKBSEODescription}} {
		if *field.value == nil {
			continue
		}
		cleaned, err := domain.CleanKBSEO(field.what, **field.value, field.limit)
		if err != nil {
			return domain.KBArticle{}, err
		}
		*field.value = &cleaned
	}
	// Unpublishing folds the draft into the article, which may move it.
	places := change.CollectionID != nil || change.Visibility != nil || (change.Status != nil && *change.Status == domain.KBDraft)
	article, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.KBArticle, error) {
		if places {
			if err := lockKB(ctx, tx, workspaceID); err != nil {
				return domain.KBArticle{}, err
			}
		}
		status, _, err := lockKBArticle(ctx, tx, workspaceID, id, seen)
		if err != nil {
			return domain.KBArticle{}, err
		}
		if some, only := change.immediate(); some {
			if change.Visibility != nil {
				if err := setKBArticleVisibility(ctx, tx, workspaceID, id, *change.Visibility); err != nil {
					return domain.KBArticle{}, err
				}
			}
			if change.AuthorAgentID != nil {
				if err := setKBArticleAuthor(ctx, tx, workspaceID, actor, id, *change.AuthorAgentID); err != nil {
					return domain.KBArticle{}, err
				}
			}
			if only {
				return readKBArticle(ctx, tx, workspaceID, id)
			}
			change.Visibility, change.AuthorAgentID = nil, nil
		}
		// A published article keeps its live text until someone publishes the change.
		if status == domain.KBPublished && (change.Status == nil || *change.Status == domain.KBPublished) {
			return saveKBArticleDraft(ctx, tx, workspaceID, actor, id, change)
		}
		kind := domain.KBArticleEdited
		if change.Autosave {
			kind = ""
		}
		return changeKBArticleLocked(ctx, tx, workspaceID, actor, id, kind, nil, func(tx pgx.Tx) error {
			return publishKBArticleChange(ctx, tx, workspaceID, id, change)
		})
	})
	return article, kbError("change knowledge base article", err)
}

// writeKBArticleChange writes change to the article's row and the collections it is listed in.
func writeKBArticleChange(ctx context.Context, tx pgx.Tx, workspaceID, id string, change KBArticleChange) error {
	if change.CollectionID != nil {
		if err := checkKBCollection(ctx, tx, workspaceID, *change.CollectionID); err != nil {
			return err
		}
	}
	var extras []string
	if change.ExtraCollectionIDs != nil {
		home := ""
		if change.CollectionID != nil {
			home = *change.CollectionID
		} else if err := tx.QueryRow(ctx, `SELECT collection_id::text FROM kb_articles WHERE workspace_id=$1 AND id=$2`, workspaceID, id).Scan(&home); err != nil {
			return err
		}
		var err error
		if extras, err = checkKBExtraCollections(ctx, tx, workspaceID, home, *change.ExtraCollectionIDs); err != nil {
			return err
		}
	}
	if err := updateKBArticleRow(ctx, tx, workspaceID, id, change); err != nil {
		return err
	}
	if change.Tags != nil {
		if err := replaceKBArticleTags(ctx, tx, workspaceID, id, *change.Tags); err != nil {
			return err
		}
	}
	if change.ExtraCollectionIDs != nil {
		return setKBArticleCollections(ctx, tx, workspaceID, id, extras)
	}
	// A new home is no longer one of the other collections.
	_, err := tx.Exec(ctx, `DELETE FROM kb_article_collections x USING kb_articles a WHERE x.workspace_id=$1 AND x.article_id=$2
		AND a.workspace_id=x.workspace_id AND a.id=x.article_id AND x.collection_id=a.collection_id`, workspaceID, id)
	return err
}

// updateKBArticleRow writes the fields of change that are set to the article's row.
func updateKBArticleRow(ctx context.Context, tx pgx.Tx, workspaceID, id string, change KBArticleChange) error {
	_, err := tx.Exec(ctx, `UPDATE kb_articles SET title=COALESCE($3,title), slug=COALESCE($4,slug), body_md=COALESCE($5,body_md),
		position=COALESCE($11::int, CASE WHEN $6::uuid IS DISTINCT FROM collection_id AND $6::uuid IS NOT NULL THEN `+kbArticleEnd(`$6::uuid`)+` ELSE position END),
		collection_id=COALESCE($6::uuid,collection_id), status=COALESCE($7,status),
		published_at=CASE WHEN COALESCE($7,status)='published' THEN COALESCE(published_at, clock_timestamp()) END,
		seo_title=COALESCE($8,seo_title), seo_description=COALESCE($9,seo_description), show_contents=COALESCE($10,show_contents), updated_at=clock_timestamp()
		WHERE workspace_id=$1 AND id=$2`, workspaceID, id, change.Title, change.Slug, change.BodyMD, change.CollectionID, change.Status, change.SEOTitle, change.SEODescription, change.ShowContents, change.Position)
	return err
}

// RestoreKBArticleVersion makes the title, slug, text and search fields of version current as a new version; the
// status, collection and contents switch stay. On a published article it makes them the draft instead.
func (s *Store) RestoreKBArticleVersion(ctx context.Context, workspaceID string, actor Actor, id string, version int, seen time.Time) (domain.KBArticle, error) {
	if !savedReplyID.MatchString(id) {
		return domain.KBArticle{}, domain.ErrKBArticleNotFound
	}
	article, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.KBArticle, error) {
		status, _, err := lockKBArticle(ctx, tx, workspaceID, id, seen)
		if err != nil {
			return domain.KBArticle{}, err
		}
		if status == domain.KBPublished {
			return restoreKBArticleDraft(ctx, tx, workspaceID, actor, id, version)
		}
		return changeKBArticleLocked(ctx, tx, workspaceID, actor, id, domain.KBArticleRestored, &version, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE kb_articles a SET title=v.title, slug=v.slug, body_md=v.body_md, seo_title=v.seo_title, seo_description=v.seo_description, updated_at=clock_timestamp() FROM kb_article_versions v
				WHERE a.workspace_id=$1 AND a.id=$2 AND v.workspace_id=a.workspace_id AND v.article_id=a.id AND v.version=$3`, workspaceID, id, version)
			if err == nil && tag.RowsAffected() == 0 {
				return domain.ErrKBArticleVersionNotFound
			}
			return err
		})
	})
	return article, kbError("change knowledge base article", err)
}

// changeKBArticle locks a live, unchanged article, runs write and records the version of kind. A write
// that places the article (places) takes the knowledge base lock first, before the article's row: the
// place it computes then sees every order committed before it, and SetKBOrder, which takes the same lock
// first, never holds a row this write waits for.
func (s *Store) changeKBArticle(ctx context.Context, workspaceID string, actor Actor, id string, seen time.Time, kind string, restoredFrom *int, places bool, write func(pgx.Tx) error) (domain.KBArticle, error) {
	article, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.KBArticle, error) {
		if places {
			if err := lockKB(ctx, tx, workspaceID); err != nil {
				return domain.KBArticle{}, err
			}
		}
		if _, _, err := lockKBArticle(ctx, tx, workspaceID, id, seen); err != nil {
			return domain.KBArticle{}, err
		}
		return changeKBArticleLocked(ctx, tx, workspaceID, actor, id, kind, restoredFrom, write)
	})
	return article, kbError("change knowledge base article", err)
}

// changeKBArticleLocked runs write on an article locked by lockKBArticle and records the version of
// kind. An autosave (kind "") of an article not on the help center records no version and leaves the
// help center version as it is; it still links the media the text names.
func changeKBArticleLocked(ctx context.Context, tx pgx.Tx, workspaceID string, actor Actor, id, kind string, restoredFrom *int, write func(pgx.Tx) error) (domain.KBArticle, error) {
	was, err := readKBArticle(ctx, tx, workspaceID, id)
	if err != nil {
		return domain.KBArticle{}, err
	}
	if err := write(tx); err != nil {
		return domain.KBArticle{}, err
	}
	// An edit or a restore of the article's own words leaves its translations behind.
	if err := markKBTranslationsOutdated(ctx, tx, workspaceID, id, was.Title, was.BodyMD); err != nil {
		return domain.KBArticle{}, err
	}
	if kind == "" {
		// An autosave records no version, so it puts nothing on the help center.
		if err := noteKBTextWriter(ctx, tx, workspaceID, id, nil, actor, domain.KBArticleEdited, ""); err != nil {
			return domain.KBArticle{}, err
		}
		if _, err := linkKBMedia(ctx, tx, workspaceID, id); err != nil {
			return domain.KBArticle{}, err
		}
	} else if err := addKBArticleVersion(ctx, tx, workspaceID, id, actor, kind, restoredFrom); err != nil {
		return domain.KBArticle{}, err
	}
	if err := settleKBReviewAfterEdit(ctx, tx, workspaceID, actor, id, nil); err != nil {
		return domain.KBArticle{}, err
	}
	article, err := readKBArticle(ctx, tx, workspaceID, id)
	if err != nil {
		return domain.KBArticle{}, err
	}
	return article, guardKBPublish(ctx, tx, workspaceID, id, nil, articlePublishState(was), articlePublishState(article))
}

// DeleteKBArticle moves an article to the trash and records the version.
func (s *Store) DeleteKBArticle(ctx context.Context, workspaceID string, actor Actor, id string, seen time.Time) error {
	if !savedReplyID.MatchString(id) {
		return domain.ErrKBArticleNotFound
	}
	_, err := s.changeKBArticle(ctx, workspaceID, actor, id, seen, domain.KBArticleDeleted, nil, false, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE kb_articles SET deleted_at=$3, deleted_by_agent_id=$4, updated_at=clock_timestamp() WHERE workspace_id=$1 AND id=$2`,
			workspaceID, id, s.now(), optionalID(actor.AgentID))
		return err
	})
	return err
}

// UndeleteKBArticle takes an article out of the trash as it was, except for its place: in a collection
// ordered by hand it goes last, else it falls in by title. domain.ErrKBCollectionInTrash while its
// collection is in the trash.
func (s *Store) UndeleteKBArticle(ctx context.Context, workspaceID string, actor Actor, id string, seen time.Time) (domain.KBArticle, error) {
	if !savedReplyID.MatchString(id) {
		return domain.KBArticle{}, domain.ErrKBArticleNotFound
	}
	article, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.KBArticle, error) {
		// Placed like a moved article: the lock first, then the rows.
		if err := lockKB(ctx, tx, workspaceID); err != nil {
			return domain.KBArticle{}, err
		}
		var token time.Time
		err := tx.QueryRow(ctx, `SELECT `+kbArticleToken+` FROM kb_articles a WHERE a.workspace_id=$1 AND a.id=$2 AND a.deleted_at IS NOT NULL FOR UPDATE OF a`, workspaceID, id).Scan(&token)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.KBArticle{}, domain.ErrKBArticleNotFound
		}
		if err != nil {
			return domain.KBArticle{}, err
		}
		if !token.Equal(seen) {
			return domain.KBArticle{}, domain.ErrKBChanged
		}
		var collectionLive bool
		// Share lock as in checkKBCollection.
		if err := tx.QueryRow(ctx, `SELECT c.deleted_at IS NULL FROM kb_articles a JOIN kb_collections c ON c.workspace_id=a.workspace_id AND c.id=a.collection_id
			WHERE a.workspace_id=$1 AND a.id=$2 FOR SHARE OF c`, workspaceID, id).Scan(&collectionLive); err != nil {
			return domain.KBArticle{}, err
		}
		if !collectionLive {
			return domain.KBArticle{}, domain.ErrKBCollectionInTrash
		}
		if _, err := tx.Exec(ctx, `UPDATE kb_articles a SET deleted_at=NULL, deleted_by_agent_id=NULL, position=`+kbArticleEnd(`a.collection_id`)+`,
			updated_at=clock_timestamp() WHERE a.workspace_id=$1 AND a.id=$2`, workspaceID, id); err != nil {
			return domain.KBArticle{}, err
		}
		if err := addKBArticleVersion(ctx, tx, workspaceID, id, actor, domain.KBArticleUndeleted, nil); err != nil {
			return domain.KBArticle{}, err
		}
		return readKBArticle(ctx, tx, workspaceID, id)
	})
	return article, kbError("restore knowledge base article", err)
}

// SetKBArticleAIExcluded keeps a live article away from AI in every language, or lets AI read it
// again, and records the change as a version. The text and updated_at stay, so an edit open
// elsewhere still saves; an article already in that state is returned unchanged.
func (s *Store) SetKBArticleAIExcluded(ctx context.Context, workspaceID string, actor Actor, id string, excluded bool) (domain.KBArticle, error) {
	if !savedReplyID.MatchString(id) {
		return domain.KBArticle{}, domain.ErrKBArticleNotFound
	}
	article, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.KBArticle, error) {
		var current bool
		err := tx.QueryRow(ctx, `SELECT ai_excluded FROM kb_articles WHERE workspace_id=$1 AND id=$2 AND deleted_at IS NULL FOR UPDATE`, workspaceID, id).Scan(&current)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.KBArticle{}, domain.ErrKBArticleNotFound
		}
		if err != nil {
			return domain.KBArticle{}, err
		}
		if current != excluded {
			// The trigger on ai_excluded drops the article's retrieval rows in this transaction.
			if _, err := tx.Exec(ctx, `UPDATE kb_articles SET ai_excluded=$3, ai_excluded_at=CASE WHEN $3 THEN $4::timestamptz END,
				ai_excluded_by_agent_id=CASE WHEN $3 THEN $5::uuid END WHERE workspace_id=$1 AND id=$2`,
				workspaceID, id, excluded, s.now(), optionalID(actor.AgentID)); err != nil {
				return domain.KBArticle{}, err
			}
			kind := domain.KBArticleAIIncluded
			if excluded {
				kind = domain.KBArticleAIExcluded
			}
			if err := addKBArticleVersion(ctx, tx, workspaceID, id, actor, kind, nil); err != nil {
				return domain.KBArticle{}, err
			}
		}
		return readKBArticle(ctx, tx, workspaceID, id)
	})
	return article, kbError("change whether AI reads a knowledge base article", err)
}

// KBArticleVersions returns one page of the versions of an article, newest first, as
// SavedReplyVersions does for a saved reply.
func (s *Store) KBArticleVersions(ctx context.Context, workspaceID, id string, limit, before int) ([]domain.KBArticleVersion, int, error) {
	if !savedReplyID.MatchString(id) {
		return nil, 0, domain.ErrKBArticleNotFound
	}
	if before <= 0 {
		before = math.MaxInt32
	}
	versions, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]domain.KBArticleVersion, error) {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM kb_articles WHERE workspace_id=$1 AND id=$2)`, workspaceID, id).Scan(&exists); err != nil {
			return nil, err
		}
		if !exists {
			return nil, domain.ErrKBArticleNotFound
		}
		rows, err := tx.Query(ctx, `SELECT `+kbArticleChangeColumns+`,v.title,v.slug,v.body_md,v.seo_title,v.seo_description,v.show_contents,v.status,v.collection_id::text FROM kb_article_versions v
			LEFT JOIN agents p ON p.workspace_id=v.workspace_id AND p.id=v.changed_by_agent_id
			WHERE v.workspace_id=$1 AND v.article_id=$2 AND v.version<$3 ORDER BY v.version DESC LIMIT $4`, workspaceID, id, before, limit+1)
		if err != nil {
			return nil, err
		}
		versions, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.KBArticleVersion, error) {
			var change changeRow
			var version domain.KBArticleVersion
			if err := row.Scan(append(change.targets(), &version.Title, &version.Slug, &version.BodyMD, &version.SEOTitle, &version.SEODescription, &version.ShowContents, &version.Status, &version.CollectionID)...); err != nil {
				return version, err
			}
			version.KBArticleChange = *change.change()
			return version, nil
		})
		if err != nil {
			return nil, err
		}
		return versions, fillKBAuthorChanges(ctx, tx, workspaceID, id, versions)
	})
	if err != nil {
		return nil, 0, kbError("list knowledge base article versions", err)
	}
	next := 0
	if len(versions) > limit {
		versions = versions[:limit]
		next = versions[limit-1].Version
	}
	return versions, next, nil
}
