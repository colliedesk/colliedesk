package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// kbGapSignal is one thing a customer could not find, before it is masked and filed under a gap.
type kbGapSignal struct {
	kind, sourceID, text string
	// note is a line that goes with the text: the reply a person wrote where AI found information missing,
	// or the article AI's reply cited (#281).
	note  string
	asker [32]byte
	at    time.Time
}

func kbGapAsker(prefix string, who []byte) [32]byte {
	return sha256.Sum256(append([]byte(prefix+":"), who...))
}

// readKBGapSource reads the source of a queued signal. ok is false while another transaction holds
// the source; a nil signal with ok true means there is nothing to file (the source is gone, or no
// longer a signal: the vote became "Yes", the chat has no question).
func readKBGapSource(ctx context.Context, tx pgx.Tx, workspaceID, kind, sourceID string) (signal *kbGapSignal, ok bool, err error) {
	s := kbGapSignal{kind: kind, sourceID: sourceID}
	var query, exists string
	// A chat turn may have no question (a reader who only opened the chat).
	var question *string
	var scan func(pgx.Row) error
	switch kind {
	case "search_no_result":
		// A search is its own asker: searches leave no trace of who made them.
		query = `SELECT query, created_at FROM kb_searches WHERE workspace_id=$1 AND id=$2::bigint`
		scan = func(row pgx.Row) error {
			s.asker = kbGapAsker("search", []byte(sourceID))
			return row.Scan(&s.text, &s.at)
		}
	case "vote_no":
		// What the reader said was missing, or else the article that did not help.
		query = `SELECT COALESCE(v.missing, a.title), v.voter, v.updated_at FROM kb_article_votes v
			JOIN kb_articles a ON a.workspace_id=v.workspace_id AND a.id=v.article_id
			WHERE v.workspace_id=$1 AND v.id=$2::uuid AND NOT v.helpful AND v.reset_id IS NULL`
		scan = func(row pgx.Row) error {
			var voter []byte
			err := row.Scan(&s.text, &voter, &s.at)
			s.asker = kbGapAsker("vote", voter)
			return err
		}
	case "chat_handoff":
		// The session is locked so a chat deleted at the same time takes this signal with it. Its
		// newest question says what the reader came for.
		query = `SELECT (SELECT t.question FROM ai_chat_turns t WHERE t.workspace_id=c.workspace_id AND t.session_id=c.id
				AND t.question IS NOT NULL ORDER BY t.seq DESC LIMIT 1), COALESCE(c.handed_off_at, now())
			FROM ai_chat_sessions c WHERE c.workspace_id=$1 AND c.id=$2::uuid AND c.status='handed_off'
				AND EXISTS (SELECT 1 FROM ai_chat_turns t WHERE t.workspace_id=c.workspace_id AND t.session_id=c.id)
			FOR KEY SHARE OF c SKIP LOCKED`
		// A chat that never asked the AI (a live chat with the AI off) says nothing the articles miss.
		exists = `SELECT EXISTS (SELECT 1 FROM ai_chat_sessions c WHERE c.workspace_id=$1 AND c.id=$2::uuid AND c.status='handed_off'
			AND EXISTS (SELECT 1 FROM ai_chat_turns t WHERE t.workspace_id=c.workspace_id AND t.session_id=c.id))`
		scan = func(row pgx.Row) error {
			s.asker = kbGapAsker("chat", []byte(sourceID))
			return row.Scan(&question, &s.at)
		}
	case "chat_unanswered":
		const unanswered = `FROM ai_chat_turns t WHERE t.workspace_id=$1 AND t.id=$2::uuid
			AND (t.status='no_source' OR EXISTS (SELECT 1 FROM ai_chat_feedback f
				WHERE f.workspace_id=t.workspace_id AND f.turn_id=t.id AND f.rating='not_helpful'))`
		query = `SELECT t.question, t.session_id::text, t.created_at ` + unanswered + ` FOR KEY SHARE OF t SKIP LOCKED`
		exists = `SELECT EXISTS (SELECT 1 ` + unanswered + `)`
		scan = func(row pgx.Row) error {
			var session string
			err := row.Scan(&question, &session, &s.at)
			s.asker = kbGapAsker("chat", []byte(session))
			return err
		}
	case KBGapDraftMissingInfo:
		// What AI found missing, once a person answered in their own words: their reply, by their name, is the
		// note. A person's reply after the draft was ready answers it.
		query = `SELECT d.missing_info, m.created_at, c.contact_id::text,
				COALESCE(NULLIF(btrim(a.display_name),''),a.email)||': '||left(m.body,140)
			FROM ai_drafts d JOIN conversations c ON c.workspace_id=d.workspace_id AND c.id=d.conversation_id
			JOIN LATERAL (SELECT o.body,o.created_at,o.author_agent_id FROM messages o WHERE o.workspace_id=d.workspace_id
				AND o.conversation_id=d.conversation_id AND o.kind='outgoing' AND o.notice_kind IS NULL AND o.author_agent_id IS NOT NULL
				AND o.created_at>=d.ready_at AND o.ai_draft_id IS DISTINCT FROM d.id ORDER BY o.created_at,o.id LIMIT 1) m ON true
			JOIN agents a ON a.workspace_id=d.workspace_id AND a.id=m.author_agent_id
			WHERE d.workspace_id=$1 AND d.conversation_id=$2::uuid AND d.automatic AND btrim(COALESCE(d.missing_info,''))<>''
			ORDER BY d.ready_at DESC LIMIT 1`
		scan = func(row pgx.Row) error {
			var contact string
			err := row.Scan(&s.text, &s.at, &contact, &s.note)
			s.asker = kbGapAsker("contact", []byte(contact))
			return err
		}
	case KBGapAutoAnswerHandoff:
		// The customer said AI's reply did not help: the subject says what they asked, the note the article AI
		// answered from.
		query = `SELECT c.subject, f.voted_at, c.contact_id::text,
				COALESCE((SELECT k.title FROM ai_draft_sources s JOIN kb_articles k ON k.workspace_id=s.workspace_id AND k.id=s.kb_article_id
					WHERE s.workspace_id=d.workspace_id AND s.draft_id=d.id ORDER BY k.number LIMIT 1),'')
			FROM ai_auto_answer_feedback f JOIN ai_drafts d ON d.workspace_id=f.workspace_id AND d.id=f.draft_id
			JOIN conversations c ON c.workspace_id=d.workspace_id AND c.id=d.conversation_id
			WHERE f.workspace_id=$1 AND d.conversation_id=$2::uuid AND f.verdict='didnt' ORDER BY f.voted_at DESC LIMIT 1`
		scan = func(row pgx.Row) error {
			var contact string
			err := row.Scan(&s.text, &s.at, &contact, &s.note)
			s.asker = kbGapAsker("contact", []byte(contact))
			return err
		}
	default:
		return nil, false, fmt.Errorf("unknown knowledge gap signal kind %q", kind)
	}
	err = scan(tx.QueryRow(ctx, query, workspaceID, sourceID))
	if errors.Is(err, pgx.ErrNoRows) {
		// Not found under a lock: held by another transaction when the row is still there.
		held := false
		if exists != "" {
			if err := tx.QueryRow(ctx, exists, workspaceID, sourceID).Scan(&held); err != nil {
				return nil, false, err
			}
		}
		return nil, !held, nil
	}
	if err != nil {
		return nil, false, err
	}
	if kind == "chat_handoff" || kind == "chat_unanswered" {
		if question == nil {
			return nil, true, nil
		}
		s.text = *question
	}
	return &s, true, nil
}

// Knowledge gap signals of auto-answer (#281 gap loop): what AI found missing, and what a customer said did
// not help. The source of both is the conversation, so the gap lists it and an article starts from it.
const (
	KBGapDraftMissingInfo  = "draft_missing_info"
	KBGapAutoAnswerHandoff = "auto_answer_handoff"
)

// queueMissingInfoGaps queues, when a person replies in their own words, the automatic drafts of the
// conversation that found information missing: what AI could not answer becomes a knowledge gap, with the
// person's reply. A reply AI sent, an agent token's reply, a channel's notice and a reply sent from the
// draft itself queue nothing.
func queueMissingInfoGaps(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string, actor Actor) error {
	if actor.AgentID == "" || actor.TokenID != "" || actor.AutoSent || actor.NoticeKind != "" || actor.Via != nil {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO kb_gap_pending(workspace_id, kind, source_id)
		SELECT DISTINCT d.workspace_id, '`+KBGapDraftMissingInfo+`', d.conversation_id::text FROM ai_drafts d
		WHERE d.workspace_id=$1 AND d.conversation_id=$2 AND d.automatic AND d.source='ai' AND d.status='ready'
			AND btrim(COALESCE(d.missing_info,''))<>'' AND d.id::text IS DISTINCT FROM NULLIF($3,'')
			AND NOT EXISTS (SELECT 1 FROM kb_gap_pending p WHERE p.workspace_id=d.workspace_id AND p.kind='`+KBGapDraftMissingInfo+`' AND p.source_id=d.conversation_id::text)
			AND NOT EXISTS (SELECT 1 FROM kb_gap_signals g WHERE g.workspace_id=d.workspace_id AND g.kind='`+KBGapDraftMissingInfo+`' AND g.source_id=d.conversation_id::text)`,
		workspaceID, conversationID, actor.AIDraftID)
	if err != nil {
		return fmt.Errorf("queue what AI found missing: %w", err)
	}
	return nil
}
