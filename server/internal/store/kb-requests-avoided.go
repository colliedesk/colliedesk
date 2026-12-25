package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// Where a request was avoided (kb_requests_avoided.via).
const (
	// AvoidedOnRequestForm: the help center's Submit a request.
	AvoidedOnRequestForm = "request_form"
	// AvoidedOnWebForm: a web form on the team's site, with the primary help center's articles.
	AvoidedOnWebForm = "web_form"
)

// requestWords is a vector of the words a customer typed (text), without the stop words of English and
// of the language $2[3] names (a Postgres stemming dictionary): a request is full of "and", "the",
// "can you", which a small knowledge base's rarity filter would still count, so every request would
// match something. Short words stay: a Korean noun is often two syllables, and "QR" may be all a
// request names (English's short function words are stop words already).
func requestWords(text string) string {
	return `array_to_tsvector(ARRAY(SELECT w FROM unnest(tsvector_to_array(kb_search_vector(` + text + `))) w
		WHERE ts_lexize('english_stem', w) IS DISTINCT FROM '{}'
			AND ts_lexize((($2::text[])[3])::regdictionary, w) IS DISTINCT FROM '{}'))`
}

// requestStopWords is the Postgres stemming dictionary whose stop words are dropped from a request in
// language locale (its first part); English for a language Postgres has none for.
func requestStopWords(locale string) string {
	language, _, _ := strings.Cut(strings.ToLower(locale), "-")
	switch language {
	case "da":
		return "danish_stem"
	case "nl":
		return "dutch_stem"
	case "fi":
		return "finnish_stem"
	case "fr":
		return "french_stem"
	case "de":
		return "german_stem"
	case "hu":
		return "hungarian_stem"
	case "it":
		return "italian_stem"
	case "nb", "nn", "no":
		return "norwegian_stem"
	case "pt":
		return "portuguese_stem"
	case "ro":
		return "romanian_stem"
	case "ru":
		return "russian_stem"
	case "es":
		return "spanish_stem"
	case "sv":
		return "swedish_stem"
	case "tr":
		return "turkish_stem"
	}
	return "english_stem"
}

// requestSuggestionSQL ranks, for the words a customer typed ($2: the subject, then the message), the
// articles a reader of the help center may open the way related articles are ranked (wordMatchSQL):
// the subject is the title, so its words count twice; only articles that share a counted word are
// listed, at most $3. Each row ends with the start of its text, for the excerpt.
func requestSuggestionSQL(translation, page string) string {
	extra := `left(x.body_md, $4)`
	if page == "t" {
		extra = `left(xt.body_md, $5)`
	}
	return wordMatchSQL(translation, page, `SELECT '00000000-0000-0000-0000-000000000000'::uuid AS id, NULL::uuid AS collection_id,
		`+requestWords(`($2::text[])[1] || ' ' || ($2::text[])[2]`)+` AS search, `+requestWords(`($2::text[])[1]`)+` AS title`, false, extra)
}

var (
	requestSuggestionPrimarySQL    = requestSuggestionSQL("", "a")
	requestSuggestionTranslatedSQL = requestSuggestionSQL(shownTranslation(`$4`), "t")
)

// HelpCenterRequestSuggestions returns, for what a customer is writing (subject and message), at most
// limit published articles of help center helpCenterID ("" the primary one) that may answer it, in
// language locale ("" the primary one), closest first, as a reader of that help center may open them;
// Excerpt holds the start of each text. Nothing is written: the words are not kept.
//
// language is the language the customer writes in (a BCP 47 tag): its stop words and English's never
// count.
func (s *Store) HelpCenterRequestSuggestions(ctx context.Context, workspaceID, helpCenterID, locale, language, subject, message string, limit int) ([]domain.PublicKBArticle, error) {
	articles, err := helpCenterScoped(ctx, s, workspaceID, helpCenterID, func(tx pgx.Tx, helpCenterID string) ([]domain.PublicKBArticle, error) {
		words := []string{subject, message, requestStopWords(language)}
		query, args := requestSuggestionPrimarySQL, []any{workspaceID, words, limit, helpCenterExcerptChars}
		if locale != "" {
			query, args = onHelpCenter(helpCenterID, requestSuggestionTranslatedSQL, workspaceID, words, limit, locale, helpCenterExcerptChars)
		}
		if err := genericPlan(ctx, tx); err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.PublicKBArticle, error) {
			var excerpt string
			article, err := scanPublicKBArticle(row, &excerpt)
			article.Excerpt, article.Locale = excerpt, locale
			return article, err
		})
	})
	if err != nil {
		return nil, fmt.Errorf("suggest articles for a request: %w", err)
	}
	return articles, nil
}

// RecordKBRequestAvoided counts a request avoided with article number of help center helpCenterID (""
// the primary one): a customer shown it while writing a request (via, AvoidedOnRequestForm or
// AvoidedOnWebForm) said it answered them. nonceHash names the suggestion shown: it counts once, so a
// second press, with this article or another, changes nothing. It runs as the reader of that help
// center, so only an article a reader there may open is counted; counted is false otherwise and for a
// suggestion counted already.
func (s *Store) RecordKBRequestAvoided(ctx context.Context, workspaceID, helpCenterID string, nonceHash []byte, number int64, via string) (bool, error) {
	counted, err := helpCenterScoped(ctx, s, workspaceID, helpCenterID, func(tx pgx.Tx, helpCenterID string) (bool, error) {
		tag, err := tx.Exec(ctx, `INSERT INTO kb_requests_avoided(workspace_id, nonce_hash, kb_article_id, help_center_id, via)
			SELECT $1, $2, a.id, $4::uuid, $5 FROM kb_articles a WHERE `+visibleKBArticle+` AND a.number=$3
			ON CONFLICT (workspace_id, nonce_hash) DO NOTHING`, workspaceID, nonceHash, number, helpCenterID, via)
		return tag.RowsAffected() == 1, err
	})
	if err != nil {
		return false, fmt.Errorf("count a request avoided: %w", err)
	}
	return counted, nil
}

// TakeBackKBRequestAvoided deletes the request avoided that the suggestion nonceHash counted on help
// center helpCenterID ("" the primary one), if any: the customer sent the request after all.
func (s *Store) TakeBackKBRequestAvoided(ctx context.Context, workspaceID, helpCenterID string, nonceHash []byte) error {
	_, err := helpCenterScoped(ctx, s, workspaceID, helpCenterID, func(tx pgx.Tx, helpCenterID string) (struct{}, error) {
		_, err := tx.Exec(ctx, `DELETE FROM kb_requests_avoided WHERE workspace_id=$1 AND nonce_hash=$2 AND help_center_id=$3::uuid`,
			workspaceID, nonceHash, helpCenterID)
		return struct{}{}, err
	})
	if err != nil {
		return fmt.Errorf("take back a request avoided: %w", err)
	}
	return nil
}
