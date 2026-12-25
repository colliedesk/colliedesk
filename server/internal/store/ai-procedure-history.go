package store

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/colliedesk/colliedesk/server/internal/autoanswer"
	"github.com/colliedesk/colliedesk/server/internal/textmask"
)

// What AI reads to suggest procedures from a workspace's history (#825, docs/internals/ai.md
// "Suggested from history"): solved conversations with a reply from the team, their text masked before
// it is cut, so no cut leaves half a name behind.

// aiHistoryAskedRunes is how much of what the customer first wrote each conversation shows.
const aiHistoryAskedRunes = 300

// AIHistoryConversation is one solved conversation: its subject and the start of what the customer
// asked, with names, addresses and long numbers hidden.
type AIHistoryConversation struct {
	ID, Subject, Asked string
}

// AIHistoryCount is how many conversations of the workspace are resolved or closed with a reply from
// the team to a customer message: what suggestions are written from.
func AIHistoryCount(ctx context.Context, tx pgx.Tx, workspaceID string) (int, error) {
	var count int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM (`+autoanswer.ReplayCandidatesSQL+`) x`, workspaceID).Scan(&count)
	return count, err
}

// AIHistory are the newest limit of them, the newest reply first.
func AIHistory(ctx context.Context, tx pgx.Tx, workspaceID string, limit int) ([]AIHistoryConversation, error) {
	rows, err := tx.Query(ctx, `SELECT c.id::text, c.subject, `+aiContactNamesSQL+`,
			COALESCE((SELECT m.body FROM messages m WHERE m.workspace_id=c.workspace_id AND m.conversation_id=c.id AND m.kind='incoming'
				AND m.detached_at IS NULL ORDER BY m.created_at, m.id LIMIT 1), '')
		FROM (`+autoanswer.ReplayCandidatesSQL+`) x JOIN conversations c ON c.workspace_id=$1 AND c.id=x.id
		ORDER BY x.replay_at DESC, c.id LIMIT $2`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (AIHistoryConversation, error) {
		var c AIHistoryConversation
		var subject, asked string
		var contact aiContact
		if err := row.Scan(&c.ID, &subject, &contact.names, &contact.organizations, &asked); err != nil {
			return c, err
		}
		c.Subject = textmask.Mask(maskAIText(subject, contact))
		c.Asked = cutRunes(textmask.Mask(maskAIText(strings.TrimSpace(asked), contact)), aiHistoryAskedRunes)
		return c, nil
	})
}

// AIHistoryDocs are the retrieval texts of the conversations (the customer's question and the team's
// reply, masked already), in the order of ids. waiting says one of them is still being indexed.
func AIHistoryDocs(ctx context.Context, tx pgx.Tx, workspaceID string, ids []string) (docs []AIRetrievedDoc, waiting bool, err error) {
	if err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ai_retrieval_pending WHERE workspace_id=$1 AND conversation_id=ANY($2::uuid[]))`,
		workspaceID, ids).Scan(&waiting); err != nil || waiting {
		return nil, waiting, err
	}
	rows, err := tx.Query(ctx, `SELECT d.conversation_id::text, d.title, d.body FROM unnest($2::uuid[]) WITH ORDINALITY w(id, n)
		JOIN ai_retrieval_docs d ON d.workspace_id=$1 AND d.conversation_id=w.id ORDER BY w.n`, workspaceID, ids)
	if err != nil {
		return nil, false, err
	}
	docs, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (AIRetrievedDoc, error) {
		doc := AIRetrievedDoc{Kind: AIRetrievedConversation}
		var title, body string
		if err := row.Scan(&doc.ConversationID, &title, &body); err != nil {
			return doc, err
		}
		doc.Title, doc.Text = textmask.Mask(title), textmask.Mask(body)
		return doc, nil
	})
	return docs, false, err
}
