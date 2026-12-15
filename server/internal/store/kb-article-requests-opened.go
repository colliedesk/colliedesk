package store

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/kblinks"
)

// Requests opened from an article (docs/internals/knowledge-base.md › Views and uses): a help chat
// handed off about it, or a new conversation whose first email carries the "About this article" line
// of its Still need help? link. Only an article the help center shows counts, and each conversation
// counts once per article. The customer sent the article, so the count is what they said, as votes are.

// WithArticleAboutLines returns a store that reads a new conversation's first email for a line starting
// with one of lines (helpcenter.AboutLines) followed by an article's address on the workspace's help
// center hosts (WithHelpCenterHosts). Without it no email counts as opened from an article.
func (s *Store) WithArticleAboutLines(lines []string) *Store {
	copy := *s
	copy.aboutLines = slices.Clone(lines)
	return &copy
}

// RecordHelpChatRequest records that conversation conversationID was opened from the article help
// center helpCenterID ("" the primary) shows under number: the help chat about it was handed off. An
// article that help center does not show (a draft, one kept for the team or for help chat, a number of
// none) records nothing; a second hand-off into the same conversation is the same request.
func (s *Store) RecordHelpChatRequest(ctx context.Context, workspaceID, helpCenterID string, number int64, conversationID string) error {
	if number <= 0 {
		return nil
	}
	return s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		query, args := onHelpCenter(helpCenterID, `INSERT INTO kb_article_requests_opened(workspace_id,kb_article_id,conversation_id,via)
			SELECT $1,a.id,$2,$3 FROM kb_articles a WHERE a.number=$4 AND `+shownKBArticle+`
			ON CONFLICT DO NOTHING`, workspaceID, conversationID, domain.KBRequestViaHelpChat, number)
		if _, err := tx.Exec(ctx, query, args...); err != nil {
			return fmt.Errorf("record the request opened from article %d: %w", number, err)
		}
		return nil
	})
}

// recordEmailArticleRequest records, inside the transaction that opened conversation conversationID
// with an email whose text is text, the articles its "About this article" lines name on the workspace's
// help center hosts. Text without such a line costs no query.
func (s *Store) recordEmailArticleRequest(ctx context.Context, tx pgx.Tx, workspaceID, conversationID, text string) error {
	about := s.aboutAddresses(text)
	if about == "" {
		return nil
	}
	site, err := s.helpCenterSite(ctx, tx, workspaceID)
	if err != nil {
		return err
	}
	numbers := kblinks.Find(about, site).Numbers
	if len(numbers) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO kb_article_requests_opened(workspace_id,kb_article_id,conversation_id,via)
		SELECT $1,a.id,$2,$3 FROM kb_articles a WHERE a.number=ANY($4::bigint[]) AND `+publicKBArticle+`
		ON CONFLICT DO NOTHING`, workspaceID, conversationID, domain.KBRequestViaEmail, numbers); err != nil {
		return fmt.Errorf("record the request opened from an article: %w", err)
	}
	return nil
}

// aboutAddresses is what follows an about line's start on each line of text that begins with one, one
// per line, or "". A quoted line (">") is not the customer's own.
func (s *Store) aboutAddresses(text string) string {
	if len(s.aboutLines) == 0 {
		return ""
	}
	var found []string
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		for _, start := range s.aboutLines {
			if rest, ok := strings.CutPrefix(line, start); ok {
				found = append(found, strings.TrimSpace(rest))
				break
			}
		}
	}
	return strings.Join(found, "\n")
}
