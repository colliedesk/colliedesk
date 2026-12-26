package store

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// The customer's one-tap answer to a reply AI sent by itself (#281, docs/internals/ai.md "Feedback and
// confirmed resolutions"). The link's token is derived from a server secret and the draft, so the outbox
// writes it into the email without the database ever holding it; only its hash is stored. Replacing the
// secret ends every old link: the token is checked against the secret again when the page opens.

// AutoAnswerFeedbackDays is how long the link works and "This helped" may still change to "It didn't";
// the customer quiet that long after AI's reply, with no reply of the team, confirms the resolution.
const AutoAnswerFeedbackDays = 7

// The customer's two answers.
const (
	FeedbackHelped = "helped"
	FeedbackDidnt  = "didnt"
)

// Causes of the status changes the customer's answer and the quiet week make.
const (
	CauseCustomerFeedback = "customer_feedback"
	CauseAutoAnswerQuiet  = "auto_answer_silent"
)

const feedbackSecretName = "auto_answer_feedback"

// feedbackTokenBytes keeps the link short in a plain-text email: 18 bytes are 24 characters of base64url.
const feedbackTokenBytes = 18

// AutoAnswerFeedbackToken is the link token of the reply AI sent from the draft.
func (s *Store) AutoAnswerFeedbackToken(ctx context.Context, workspaceID, draftID string) (string, error) {
	secret, err := s.ServerSecret(ctx, feedbackSecretName)
	if err != nil {
		return "", err
	}
	return feedbackToken(secret, workspaceID, draftID), nil
}

func feedbackToken(secret []byte, workspaceID, draftID string) string {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(workspaceID + ":" + draftID))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:feedbackTokenBytes])
}

func feedbackTokenHash(token string) []byte {
	sum := sha256.Sum256([]byte("auto-answer-feedback:" + token))
	return sum[:]
}

// insertAutoAnswerFeedback stores the hash of the link of the reply AI is sending, in its transaction.
func insertAutoAnswerFeedback(ctx context.Context, tx pgx.Tx, secret []byte, workspaceID, draftID string, now time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO ai_auto_answer_feedback(workspace_id,draft_id,token_hash,created_at,expires_at) VALUES($1,$2,$3,$4,$5)
		ON CONFLICT DO NOTHING`, workspaceID, draftID, feedbackTokenHash(feedbackToken(secret, workspaceID, draftID)), now,
		now.AddDate(0, 0, AutoAnswerFeedbackDays))
	if err != nil {
		return fmt.Errorf("store the feedback link: %w", err)
	}
	return nil
}

// ErrFeedbackLinkGone means the link no longer works: unknown, expired, or made with a replaced secret.
// The page says the same for all of them and names no workspace.
var ErrFeedbackLinkGone = errors.New("this feedback link no longer works")

// AutoAnswerFeedback is what the customer's page shows: the team, the conversation's subject, the primary
// help center's language, and what the customer said so far.
type AutoAnswerFeedback struct {
	WorkspaceName, Subject, Locale string
	Verdict, ChangedFrom           string
}

// feedbackLink finds the workspace and draft of a link (the one read that crosses workspaces: only the ids
// leave it), then checks the token against the server's secret now.
func (s *Store) feedbackLink(ctx context.Context, token string) (workspaceID, draftID string, err error) {
	if token == "" || len(token) > 64 {
		return "", "", ErrFeedbackLinkGone
	}
	err = s.db.Privileged(ctx, database.PrivilegeAutoAnswerFeedback, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT workspace_id::text,draft_id::text FROM ai_auto_answer_feedback WHERE token_hash=$1`, feedbackTokenHash(token)).
			Scan(&workspaceID, &draftID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrFeedbackLinkGone
	}
	if err != nil {
		return "", "", fmt.Errorf("find the feedback link: %w", err)
	}
	secret, err := s.ServerSecret(ctx, feedbackSecretName)
	if err != nil {
		return "", "", err
	}
	if !hmac.Equal([]byte(feedbackToken(secret, workspaceID, draftID)), []byte(token)) {
		return "", "", ErrFeedbackLinkGone
	}
	return workspaceID, draftID, nil
}

// FeedbackLinkWorkspace is the workspace whose reply a feedback link is about, or ErrFeedbackLinkGone.
func (s *Store) FeedbackLinkWorkspace(ctx context.Context, token string) (string, error) {
	workspaceID, _, err := s.feedbackLink(ctx, token)
	return workspaceID, err
}

// readFeedback reads and locks the feedback of the draft; an expired one is gone.
func readFeedback(ctx context.Context, tx pgx.Tx, workspaceID, draftID string, now time.Time) (AutoAnswerFeedback, string, error) {
	var f AutoAnswerFeedback
	var conversationID string
	var expires time.Time
	err := tx.QueryRow(ctx, `SELECT w.name,c.subject,COALESCE((SELECT h.locale FROM help_centers h WHERE h.workspace_id=w.id AND h.primary_help_center),'en'),
			f.expires_at,COALESCE(f.verdict,''),COALESCE(f.changed_from,''),c.id::text
		FROM ai_auto_answer_feedback f JOIN ai_drafts d ON d.workspace_id=f.workspace_id AND d.id=f.draft_id AND d.outcome='auto_sent'
		JOIN conversations c ON c.workspace_id=d.workspace_id AND c.id=d.conversation_id JOIN workspaces w ON w.id=f.workspace_id
		WHERE f.workspace_id=$1 AND f.draft_id=$2 FOR UPDATE OF f`, workspaceID, draftID).
		Scan(&f.WorkspaceName, &f.Subject, &f.Locale, &expires, &f.Verdict, &f.ChangedFrom, &conversationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, "", ErrFeedbackLinkGone
	}
	if err != nil {
		return f, "", fmt.Errorf("read the feedback: %w", err)
	}
	if !now.Before(expires) {
		return AutoAnswerFeedback{}, "", ErrFeedbackLinkGone
	}
	return f, conversationID, nil
}

// AutoAnswerFeedbackOf reads the page of a link. Opening it records nothing (a link checker opens links too).
func (s *Store) AutoAnswerFeedbackOf(ctx context.Context, token string, now time.Time) (AutoAnswerFeedback, error) {
	workspaceID, draftID, err := s.feedbackLink(ctx, token)
	if err != nil {
		return AutoAnswerFeedback{}, err
	}
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (AutoAnswerFeedback, error) {
		f, _, err := readFeedback(ctx, tx, workspaceID, draftID, now)
		return f, err
	})
}

// RecordAutoAnswerFeedback records the customer's answer and returns the feedback as it stands.
// "This helped" confirms the resolution; it is no label (the customer cannot judge the team's policy).
// "It didn't" hands the conversation back to a person: open, unassigned, the reply labelled wrong
// (autoanswer.LabelSQL, which closes the gate of the articles it cited and stops the holds citing them),
// the resolution taken back. It is final; "This helped" again changes nothing.
func (s *Store) RecordAutoAnswerFeedback(ctx context.Context, token, verdict string, now time.Time) (AutoAnswerFeedback, error) {
	if verdict != FeedbackHelped && verdict != FeedbackDidnt {
		return AutoAnswerFeedback{}, fmt.Errorf("record the feedback: verdict %q", verdict)
	}
	workspaceID, draftID, err := s.feedbackLink(ctx, token)
	if err != nil {
		return AutoAnswerFeedback{}, err
	}
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (AutoAnswerFeedback, error) {
		f, conversationID, err := readFeedback(ctx, tx, workspaceID, draftID, now)
		if err != nil || f.Verdict == FeedbackDidnt || f.Verdict == verdict {
			return f, err
		}
		var changed any
		if f.Verdict == FeedbackHelped {
			changed = FeedbackHelped
		}
		if verdict == FeedbackHelped {
			if _, err := tx.Exec(ctx, `UPDATE ai_auto_answer_feedback SET verdict=$3,voted_at=$4 WHERE workspace_id=$1 AND draft_id=$2`,
				workspaceID, draftID, verdict, now); err != nil {
				return f, fmt.Errorf("record the feedback: %w", err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO ai_auto_answer_resolutions(workspace_id,draft_id,kind,confirmed_at) VALUES($1,$2,'helped',$3)
				ON CONFLICT DO NOTHING`, workspaceID, draftID, now); err != nil {
				return f, fmt.Errorf("confirm the resolution: %w", err)
			}
			f.Verdict = verdict
			return f, nil
		}
		var unassigned bool
		if err := tx.QueryRow(ctx, `SELECT assignee_id IS NOT NULL FROM conversations WHERE workspace_id=$1 AND id=$2 FOR UPDATE`,
			workspaceID, conversationID).Scan(&unassigned); err != nil {
			return f, fmt.Errorf("read the conversation: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE ai_auto_answer_feedback SET verdict=$3,voted_at=$4,changed_from=$5,unassigned=$6 WHERE workspace_id=$1 AND draft_id=$2`,
			workspaceID, draftID, verdict, now, changed, unassigned); err != nil {
			return f, fmt.Errorf("record the feedback: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM ai_auto_answer_resolutions WHERE workspace_id=$1 AND draft_id=$2`, workspaceID, draftID); err != nil {
			return f, fmt.Errorf("take the resolution back: %w", err)
		}
		if err := setStatusCause(ctx, tx, statusChange{Cause: CauseCustomerFeedback, Quiet: true}); err != nil {
			return f, err
		}
		if _, err := tx.Exec(ctx, `UPDATE conversations SET status='open',assignee_id=NULL,assigned_at=NULL,assigned_by_agent_id=NULL,updated_at=now()
			WHERE workspace_id=$1 AND id=$2 AND status<>'spam'`, workspaceID, conversationID); err != nil {
			return f, fmt.Errorf("hand the conversation back: %w", err)
		}
		if err := setStatusCause(ctx, tx, statusChange{}); err != nil {
			return f, err
		}
		if err := StopHeldCitingIn(ctx, tx, workspaceID, draftID, now); err != nil {
			return f, err
		}
		// What AI answered and the customer said did not help is a knowledge gap (#281 gap loop).
		if _, err := tx.Exec(ctx, `INSERT INTO kb_gap_pending(workspace_id, kind, source_id) VALUES($1, '`+KBGapAutoAnswerHandoff+`', $2)`,
			workspaceID, conversationID); err != nil {
			return f, fmt.Errorf("queue the knowledge gap: %w", err)
		}
		f.Verdict, f.ChangedFrom = verdict, ""
		if changed != nil {
			f.ChangedFrom = FeedbackHelped
		}
		return f, nil
	})
}

// quietSince is true for the reply AI sent from draft d on conversation c when nothing came after it (no
// message of the customer, no reply of the team) and the customer did not say it did not help.
const quietSince = `NOT EXISTS (SELECT 1 FROM messages m WHERE m.workspace_id=d.workspace_id AND m.conversation_id=c.id
		AND m.kind IN ('incoming','outgoing') AND m.detached_at IS NULL AND m.notice_kind IS NULL AND m.created_at>d.decided_at
		AND m.id IS DISTINCT FROM d.sent_message_id)
	AND NOT EXISTS (SELECT 1 FROM ai_auto_answer_feedback f WHERE f.workspace_id=d.workspace_id AND f.draft_id=d.id AND f.verdict='didnt')`

// ResolveQuietAutoAnswers resolves the conversations a reply AI sent left pending, with no new message and
// no reply of the team for AutoAnswerFeedbackDays, and no "It didn't": the resolution is confirmed (silent,
// unless the customer said it helped). Reopen is the way back. It returns how many it resolved.
func (s *Store) ResolveQuietAutoAnswers(ctx context.Context, now time.Time) (int, error) {
	type due struct{ workspaceID, draftID, conversationID string }
	var list []due
	err := s.db.Privileged(ctx, database.PrivilegeAutoAnswerQuietClaim, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT d.workspace_id::text,d.id::text,d.conversation_id::text FROM ai_drafts d
			JOIN conversations c ON c.workspace_id=d.workspace_id AND c.id=d.conversation_id AND c.status='pending'
			WHERE d.outcome='auto_sent' AND d.decided_at<=$1 AND d.decided_at>$1-interval '90 days'
				AND NOT EXISTS (SELECT 1 FROM ai_auto_answer_resolutions r WHERE r.workspace_id=d.workspace_id AND r.draft_id=d.id AND r.kind='silent')
				AND `+quietSince+`
			ORDER BY d.decided_at LIMIT 200`, now.AddDate(0, 0, -AutoAnswerFeedbackDays))
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (due, error) {
			var item due
			return item, row.Scan(&item.workspaceID, &item.draftID, &item.conversationID)
		})
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("list the quiet replies AI sent: %w", err)
	}
	resolved := 0
	for _, item := range list {
		err := s.db.InWorkspace(ctx, item.workspaceID, func(tx pgx.Tx) error {
			var quiet bool
			if err := tx.QueryRow(ctx, `SELECT c.status='pending' AND d.decided_at<=$4 AND `+quietSince+`
				FROM conversations c JOIN ai_drafts d ON d.workspace_id=c.workspace_id AND d.id=$2 WHERE c.workspace_id=$1 AND c.id=$3 FOR UPDATE OF c`,
				item.workspaceID, item.draftID, item.conversationID, now.AddDate(0, 0, -AutoAnswerFeedbackDays)).Scan(&quiet); err != nil {
				return err
			}
			if !quiet {
				return nil
			}
			// A helped resolution stays helped; otherwise the quiet week confirms it.
			if _, err := tx.Exec(ctx, `INSERT INTO ai_auto_answer_resolutions(workspace_id,draft_id,kind,confirmed_at) VALUES($1,$2,'silent',$3)
				ON CONFLICT DO NOTHING`, item.workspaceID, item.draftID, now); err != nil {
				return err
			}
			if err := setStatusCause(ctx, tx, statusChange{Cause: CauseAutoAnswerQuiet, Quiet: true}); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE conversations SET status='resolved',updated_at=now() WHERE workspace_id=$1 AND id=$2`,
				item.workspaceID, item.conversationID); err != nil {
				return err
			}
			resolved++
			return setStatusCause(ctx, tx, statusChange{})
		})
		if err != nil {
			return resolved, fmt.Errorf("resolve a quiet reply AI sent: %w", err)
		}
	}
	return resolved, nil
}

// AutoAnswerFeedbackItem is one customer's answer to a reply AI sent, with what an agent needs to act on it.
type AutoAnswerFeedbackItem struct {
	ConversationID string                            `json:"conversation_id"`
	Subject        string                            `json:"subject"`
	ContactName    string                            `json:"contact_name"`
	DraftID        string                            `json:"draft_id"`
	Verdict        string                            `json:"verdict"`
	ChangedFrom    *string                           `json:"changed_from"`
	VotedAt        time.Time                         `json:"voted_at"`
	SentAt         time.Time                         `json:"sent_at"`
	Articles       []domain.MessageAutoAnswerArticle `json:"articles"`
}

// MaxAutoAnswerFeedback is the most answers one list returns; DefaultAutoAnswerFeedback when not asked.
const (
	MaxAutoAnswerFeedback     = 100
	DefaultAutoAnswerFeedback = 50
)

// AutoAnswerFeedbackList lists the customers' answers to replies AI sent, newest first; verdict narrows it
// (helped or didnt), empty lists both.
func (s *Store) AutoAnswerFeedbackList(ctx context.Context, workspaceID, verdict string, limit int) ([]AutoAnswerFeedbackItem, error) {
	if limit <= 0 {
		limit = DefaultAutoAnswerFeedback
	}
	limit = min(limit, MaxAutoAnswerFeedback)
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]AutoAnswerFeedbackItem, error) {
		rows, err := tx.Query(ctx, `SELECT c.id::text,c.subject,ct.name,d.id::text,f.verdict,f.changed_from,f.voted_at,d.decided_at,
				COALESCE((SELECT jsonb_agg(jsonb_build_object('id',ka.id,'number',ka.number,'title',ka.title) ORDER BY ka.number) FROM ai_draft_sources ds
					JOIN kb_articles ka ON ka.workspace_id=ds.workspace_id AND ka.id=ds.kb_article_id WHERE ds.workspace_id=d.workspace_id AND ds.draft_id=d.id),'[]'::jsonb)
			FROM ai_auto_answer_feedback f JOIN ai_drafts d ON d.workspace_id=f.workspace_id AND d.id=f.draft_id
			JOIN conversations c ON c.workspace_id=d.workspace_id AND c.id=d.conversation_id
			JOIN contacts ct ON ct.workspace_id=c.workspace_id AND ct.id=c.contact_id
			WHERE f.workspace_id=$1 AND f.verdict IS NOT NULL AND ($2='' OR f.verdict=$2)
			ORDER BY f.voted_at DESC,d.id LIMIT $3`, workspaceID, verdict, limit)
		if err != nil {
			return nil, fmt.Errorf("list the feedback: %w", err)
		}
		defer rows.Close()
		items := []AutoAnswerFeedbackItem{}
		for rows.Next() {
			var item AutoAnswerFeedbackItem
			var articles []byte
			if err := rows.Scan(&item.ConversationID, &item.Subject, &item.ContactName, &item.DraftID, &item.Verdict, &item.ChangedFrom,
				&item.VotedAt, &item.SentAt, &articles); err != nil {
				return nil, fmt.Errorf("list the feedback: %w", err)
			}
			if err := json.Unmarshal(articles, &item.Articles); err != nil {
				return nil, err
			}
			item.VotedAt, item.SentAt = item.VotedAt.UTC(), item.SentAt.UTC()
			items = append(items, item)
		}
		return items, rows.Err()
	})
}
