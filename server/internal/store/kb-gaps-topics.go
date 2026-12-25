package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/textmask"
)

// kbGapTopicsMinConversations is how many conversations a workspace must have resolved in the last
// 30 days before its resolved conversations are read for recurring topics: fewer say nothing yet.
const kbGapTopicsMinConversations = 20

// fixKBGapsByArticle marks fixed, by the article, every open gap whose title scores at least
// KBGapMatchThreshold against the published article's title. False leaves the queued row for later
// while another transaction holds the article.
func fixKBGapsByArticle(ctx context.Context, tx pgx.Tx, workspaceID, articleID string) (bool, error) {
	var title string
	err := tx.QueryRow(ctx, `SELECT a.title FROM kb_articles a WHERE a.workspace_id=$1 AND a.id=$2::uuid
			AND EXISTS (SELECT 1 FROM kb_published_articles p WHERE p.workspace_id=a.workspace_id AND p.id=a.id)
		FOR KEY SHARE OF a SKIP LOCKED`, workspaceID, articleID).Scan(&title)
	if errors.Is(err, pgx.ErrNoRows) {
		var held bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM kb_published_articles WHERE workspace_id=$1 AND id=$2::uuid)`,
			workspaceID, articleID).Scan(&held)
		return !held, err
	}
	if err != nil {
		return false, err
	}
	key := kbGapKey(title)
	gaps, err := kbGapCandidatesFor(ctx, tx, workspaceID, key, "open")
	if err != nil {
		return false, err
	}
	var fixed []string
	for _, g := range gaps {
		if kbGapScore(key, g.key) >= KBGapMatchThreshold {
			fixed = append(fixed, g.id)
		}
	}
	_, err = tx.Exec(ctx, `UPDATE kb_gaps SET status='fixed', fixed_by_article_id=$2, fixed_automatically=true,
			status_changed_at=now(), status_changed_by_agent_id=NULL
		WHERE workspace_id=$1 AND id=ANY($3::uuid[]) AND status='open'`, workspaceID, articleID, fixed)
	return true, err
}

// BuildKBGapTopics files, as recurring topics, the conversations resolved or closed in the last 30
// days (by their newest public message, so an import's history keeps its own dates) whose subject
// no published article title matches, in every workspace that has at least
// kbGapTopicsMinConversations of them; it calls no AI. It returns how many conversations it read.
func (s *Store) BuildKBGapTopics(ctx context.Context) (int, error) {
	var workspaces []string
	err := s.db.Privileged(ctx, database.PrivilegeKBGapTopics, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT c.workspace_id::text FROM conversations c
			WHERE c.status IN `+kbGapSolvedStatuses+` AND `+kbGapConversationAt+` > now() - interval '30 days'
			GROUP BY c.workspace_id HAVING count(*) >= $1 ORDER BY c.workspace_id`, kbGapTopicsMinConversations)
		if err != nil {
			return err
		}
		workspaces, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("list workspaces with resolved conversations: %w", err)
	}
	read := 0
	var failed []error
	for _, workspaceID := range workspaces {
		n, err := s.buildKBGapTopics(ctx, workspaceID)
		read += n
		if err != nil {
			failed = append(failed, fmt.Errorf("recurring topics of workspace %s: %w", workspaceID, err))
		}
		if ctx.Err() != nil {
			break
		}
	}
	return read, errors.Join(append(failed, ctx.Err())...)
}

// kbGapSolvedStatuses are the conversations a recurring topic reads, as AI retrieval reads them.
const kbGapSolvedStatuses = domain.SolvedStatusesSQL

// kbGapConversationAt is when a conversation c was asked or answered last.
const kbGapConversationAt = domain.ConversationAskedAtSQL

type kbGapConversation struct {
	id, subject, contact string
	at                   time.Time
}

func (s *Store) buildKBGapTopics(ctx context.Context, workspaceID string) (read int, err error) {
	err = s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if locked, err := lockKBGaps(ctx, tx, workspaceID); err != nil || !locked {
			return err
		}
		now := time.Now()
		conversations, err := solvedConversations(ctx, tx, workspaceID, now.Add(-30*24*time.Hour), now, "", 0, 0)
		if err != nil || len(conversations) < kbGapTopicsMinConversations {
			return err
		}
		read = len(conversations)
		return fileRecurringTopics(ctx, tx, workspaceID, conversations, nil)
	})
	return read, err
}

// solvedConversations are the conversations of domain.SolvedConversationsSQL, oldest first, their subjects
// masked: limit of them from offset, or all with limit 0.
func solvedConversations(ctx context.Context, tx pgx.Tx, workspaceID string, from, to time.Time, source string, offset, limit int) ([]kbGapConversation, error) {
	rows, err := tx.Query(ctx, `SELECT c.id::text, c.subject, c.contact_id::text, `+kbGapConversationAt+` AS at, `+aiContactNamesSQL+`
		FROM conversations c WHERE `+domain.SolvedConversationsSQL+`
		ORDER BY at, c.id OFFSET $5 LIMIT NULLIF($6, 0)`, workspaceID, from, to, source, offset, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (kbGapConversation, error) {
		var c kbGapConversation
		var contact aiContact
		err := row.Scan(&c.id, &c.subject, &c.contact, &c.at, &contact.names, &contact.organizations)
		// Emails and long numbers first (as every gap's signal), then the customer's names and
		// companies, as AI retrieval hides them.
		c.subject = maskContactNames(textmask.Mask(c.subject), contact)
		return c, err
	})
}

// kbTitleKey is a published article by its folded title.
type kbTitleKey struct{ id, key string }

// publishedKBTitleKeys are the folded titles of the workspace's published articles.
func publishedKBTitleKeys(ctx context.Context, tx pgx.Tx, workspaceID string) ([]kbTitleKey, error) {
	rows, err := tx.Query(ctx, `SELECT a.id::text, a.title FROM kb_articles a
		JOIN kb_published_articles p ON p.workspace_id=a.workspace_id AND p.id=a.id WHERE a.workspace_id=$1 ORDER BY a.id`, workspaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (kbTitleKey, error) {
		var id, title string
		err := row.Scan(&id, &title)
		return kbTitleKey{id: id, key: kbGapKey(title)}, err
	})
}

// fileRecurringTopics files each conversation whose subject no published article title matches as
// a recurring topic signal, by its subject without the reply and forward prefixes mail adds. answered,
// when not nil, is told the article that answers each of the others.
func fileRecurringTopics(ctx context.Context, tx pgx.Tx, workspaceID string, conversations []kbGapConversation,
	answered func(conversationID, articleID string) error) error {
	keys, err := publishedKBTitleKeys(ctx, tx, workspaceID)
	if err != nil {
		return err
	}
	for _, c := range conversations {
		subject := withoutReplyPrefixes(c.subject)
		if article, ok := answeringArticle(kbGapKey(subject), keys); ok {
			if answered != nil {
				if err := answered(c.id, article); err != nil {
					return err
				}
			}
			continue
		}
		signal := kbGapSignal{kind: "recurring_topic", sourceID: c.id, text: subject, at: c.at,
			asker: kbGapAsker("contact", []byte(c.contact))}
		if err := placeKBGapSignal(ctx, tx, workspaceID, signal); err != nil {
			return err
		}
	}
	return nil
}

// replyPrefixes are what mail clients put before a subject they answer or forward, in the languages
// they come in most: English, German, French, Nordic, Dutch, Italian, Spanish, Portuguese, Polish,
// Vietnamese.
var replyPrefixes = []string{"re", "fwd", "fw", "aw", "wg", "tr", "sv", "vs", "antw", "rif", "r", "rv", "enc", "odp", "pd", "tl", "rép", "réf"}

// withoutReplyPrefixes cuts every "Re:", "Fwd:", "AW:" or "Re[2]:" at the start of a subject, so a
// reply and its first message are one topic. A subject that is nothing else stays as it is.
func withoutReplyPrefixes(subject string) string {
	rest := strings.TrimSpace(subject)
	for {
		colon := strings.IndexAny(rest, ":：")
		if colon <= 0 {
			break
		}
		word := strings.ToLower(strings.TrimSpace(rest[:colon]))
		if open := strings.IndexByte(word, '['); open > 0 && strings.HasSuffix(word, "]") {
			word = word[:open]
		}
		if !slices.Contains(replyPrefixes, word) {
			break
		}
		_, size := utf8.DecodeRuneInString(rest[colon:])
		next := strings.TrimSpace(rest[colon+size:])
		if next == "" {
			break
		}
		rest = next
	}
	return rest
}

// answeringArticle is the published article whose title matches the key best, the oldest id first
// among equals; false when none scores KBGapMatchThreshold.
func answeringArticle(key string, articles []kbTitleKey) (string, bool) {
	best, id := 0.0, ""
	for _, article := range articles {
		if score := kbGapScore(key, article.key); score >= KBGapMatchThreshold && score > best {
			best, id = score, article.id
		}
	}
	return id, id != ""
}

func answeredByAny(key string, articles []kbTitleKey) bool {
	_, answered := answeringArticle(key, articles)
	return answered
}
