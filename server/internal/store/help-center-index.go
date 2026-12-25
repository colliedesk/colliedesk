package store

import (
	"context"
	"fmt"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// HelpCenterIndex returns every published article outside the trash that help center helpCenterID (""
// the primary one) shows, without its text, in the help center's order (collection, then its article
// order): what sitemap.xml and llms.txt list, each with the files its own page lists. The article cap
// bounds it to domain.MaxKBArticles rows.
func (s *Store) HelpCenterIndex(ctx context.Context, workspaceID, helpCenterID string) ([]domain.PublicKBArticle, error) {
	articles, err := helpCenterScoped(ctx, s, workspaceID, helpCenterID, func(tx pgx.Tx, helpCenterID string) ([]domain.PublicKBArticle, error) {
		query, args := onHelpCenter(helpCenterID, `SELECT `+publicKBArticleColumns+` FROM kb_articles a`+kbArticleCollection+` WHERE `+indexedKBArticle+`
			ORDER BY a.collection_id NULLS LAST, `+kbArticlesBy(kbArticleMode, `a.position`, `a.title`), workspaceID)
		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		articles, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.PublicKBArticle, error) { return scanPublicKBArticle(row) })
		if err != nil {
			return nil, err
		}
		return articles, indexedKBAttachments(ctx, tx, workspaceID, articles)
	})
	if err != nil {
		return nil, fmt.Errorf("list help center index: %w", err)
	}
	return articles, nil
}

// HelpCenterTranslationIndex returns every published translation of an article HelpCenterIndex lists,
// in a language that help center shows, by article number and language: what sitemap.xml adds to it.
func (s *Store) HelpCenterTranslationIndex(ctx context.Context, workspaceID, helpCenterID string) ([]domain.PublicKBTranslation, error) {
	items, err := helpCenterScoped(ctx, s, workspaceID, helpCenterID, func(tx pgx.Tx, helpCenterID string) ([]domain.PublicKBTranslation, error) {
		query, args := onHelpCenter(helpCenterID, `SELECT a.number, t.locale, t.slug, t.updated_at FROM kb_articles a`+shownTranslation(`t.locale`)+`
			WHERE `+indexedKBArticle+` ORDER BY a.number, hl.position, t.locale`, workspaceID)
		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.PublicKBTranslation, error) {
			var item domain.PublicKBTranslation
			err := row.Scan(&item.Number, &item.Locale, &item.Slug, &item.UpdatedAt)
			item.UpdatedAt = domain.UTC(item.UpdatedAt)
			return item, err
		})
	})
	if err != nil {
		return nil, fmt.Errorf("list help center translation index: %w", err)
	}
	return items, nil
}
