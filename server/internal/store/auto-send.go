package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/autoanswer"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// AI sends by itself (#281, docs/internals/ai.md "Sends by itself"): an automatic draft AI would send,
// where drafts are at auto, waits autoanswer.HoldWindow for anyone to stop it. Then the worker sends it
// as a reply with no author (SendAutoAnswer), or records why it did not, and the draft stays for a person.

// CauseAutoAnswer is the status change of AI sending its answer: the conversation waits on the customer.
const CauseAutoAnswer = "auto_answer"

// AutoSendItem is one reply AI is due to send.
type AutoSendItem struct{ WorkspaceID, DraftID string }

// AutoSendDue lists up to limit replies whose hold ended by now, oldest first, across workspaces (the AI
// worker's claim). Only ids leave the transaction; SendAutoAnswer then works in the draft's workspace.
func AutoSendDue(ctx context.Context, db *database.DB, now time.Time, limit int) ([]AutoSendItem, error) {
	var items []AutoSendItem
	err := db.Privileged(ctx, database.PrivilegeAutoSendClaim, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT workspace_id::text,id::text FROM ai_drafts
			WHERE auto_send_at IS NOT NULL AND outcome IS NULL AND auto_send_stopped_at IS NULL AND auto_send_at<=$1
			ORDER BY auto_send_at,id LIMIT $2`, now, limit)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (AutoSendItem, error) {
			var item AutoSendItem
			return item, row.Scan(&item.WorkspaceID, &item.DraftID)
		})
		return err
	})
	return items, err
}

// SendersCheckedIn says, in the workspace's transaction, whether anything proves who sent an email: the
// server trusts a receiving server's Authentication-Results (serverChecksSenders), or the workspace reads a
// connected Gmail inbox. Readiness and the raise to auto read this one rule.
func SendersCheckedIn(ctx context.Context, tx pgx.Tx, workspaceID string, serverChecksSenders bool) (bool, error) {
	if serverChecksSenders {
		return true, nil
	}
	var gmail bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM mailbox_connections WHERE workspace_id=$1 AND provider='google' AND status='connected')`,
		workspaceID).Scan(&gmail); err != nil {
		return false, fmt.Errorf("read the Gmail inboxes: %w", err)
	}
	return gmail, nil
}

// AnyOpen says whether AI could send anything now: the workspace's gate and at least one article's are open.
func (g AutoAnswerGates) AnyOpen() bool {
	if g.Workspace.Gate != GateOpen {
		return false
	}
	for _, a := range g.Articles {
		if a.Gate == GateOpen {
			return true
		}
	}
	return false
}

// errNotDue means the draft is no longer waiting to be sent: a person, a trigger or another server got
// to it first. Nothing is recorded.
var errNotDue = errors.New("the reply is no longer due")

// SendAutoAnswer sends the reply of the draft if it is still due and every rule still holds now, in the
// transaction that stores the reply: drafts are at auto there, the gate of every article it cites is open,
// every source is public, the conversation is open, nobody replied and the customer did not write since,
// the mail it answers passed an aligned DMARC check from the contact's own address, and the trial allows
// the reply. The reply-number lock every reply takes is held first, then the draft's row: a person's reply,
// Stop or the customer's message either commits first (and this sees it) or waits for this to commit. It
// returns the message sent, or the reason it stopped (recorded on the draft); neither when it was no
// longer due. Sending makes no model call: the reply is the draft AI already wrote.
func (s *Store) SendAutoAnswer(ctx context.Context, workspaceID, draftID string, now time.Time) (*domain.Message, string, error) {
	message, reason, err := s.sendAutoAnswer(ctx, workspaceID, draftID, now)
	var trial *domain.TrialOutboundError
	switch {
	case errors.Is(err, errNotDue):
		return nil, "", nil
	case errors.As(err, &trial):
		reason, err = autoanswer.StoppedTrialLimit, nil
	case errors.Is(err, domain.ErrSyncedFromFreshdesk):
		// Kept in sync with Freshdesk, where the team answers until it switches: not sent, and not tried again.
		reason, err = autoanswer.StoppedSyncedFromFreshdesk, nil
	case err != nil:
		reason = autoanswer.StoppedSendFailed
	}
	if reason != "" {
		if stopErr := s.stopAutoSend(ctx, workspaceID, draftID, reason, now); stopErr != nil {
			return nil, "", errors.Join(err, stopErr)
		}
	}
	return message, reason, err
}

func (s *Store) sendAutoAnswer(ctx context.Context, workspaceID, draftID string, now time.Time) (*domain.Message, string, error) {
	// The customer's feedback link is derived from this secret; read first, in its own transaction.
	secret, err := s.ServerSecret(ctx, feedbackSecretName)
	if err != nil {
		return nil, "", err
	}
	tx, err := s.db.BeginWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, "", fmt.Errorf("begin auto-send: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var conversationID string
	err = tx.QueryRow(ctx, `SELECT conversation_id::text FROM ai_drafts WHERE workspace_id=$1 AND id=$2`, workspaceID, draftID).Scan(&conversationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", errNotDue
	}
	if err != nil {
		return nil, "", fmt.Errorf("find the draft to send: %w", err)
	}
	if err := checkReplySeen(ctx, tx, workspaceID, conversationID, nil, true); err != nil {
		return nil, "", err
	}
	var (
		text, level, status, auth, from, contactEmail string
		aligned, replied, wrote, public, live, looked bool
		procedure, pickFailed                         bool
		articles                                      []string
	)
	err = tx.QueryRow(ctx, `SELECT d.text,COALESCE(ai_level(d.workspace_id,c.channel_id,c.channel_scope,'draft'),'off'),c.status,
			COALESCE(m.email_meta->>'authentication','none'),lower(btrim(COALESCE(m.email_meta->>'from',''))),lower(btrim(COALESCE(ct.email,''))),
			COALESCE((m.email_meta->>'sender_aligned')::boolean,false),
			EXISTS (SELECT 1 FROM messages o WHERE o.workspace_id=d.workspace_id AND o.conversation_id=d.conversation_id AND o.kind='outgoing'
				AND o.notice_kind IS NULL AND o.detached_at IS NULL AND o.created_at>=COALESCE(m.created_at,d.created_at)),
			EXISTS (SELECT 1 FROM messages o WHERE o.workspace_id=d.workspace_id AND o.conversation_id=d.conversation_id AND o.kind='incoming'
				AND o.detached_at IS NULL AND o.id IS DISTINCT FROM d.answers_message_id AND o.created_at>=COALESCE(m.created_at,d.created_at)),
			ARRAY(SELECT s.kb_article_id::text FROM ai_draft_sources s WHERE s.workspace_id=d.workspace_id AND s.draft_id=d.id ORDER BY 1),
			`+autoanswer.PublicSourcesSQL+`,
			`+LiveChatGoingSQL("d.workspace_id", "d.conversation_id")+`,d.looked_up,
			d.procedure_version IS NOT NULL,COALESCE(d.procedure_pick='failed',false)
		FROM ai_drafts d JOIN conversations c ON c.workspace_id=d.workspace_id AND c.id=d.conversation_id
		LEFT JOIN contacts ct ON ct.workspace_id=c.workspace_id AND ct.id=c.contact_id
		LEFT JOIN messages m ON m.workspace_id=d.workspace_id AND m.id=d.answers_message_id
		WHERE d.workspace_id=$1 AND d.id=$2 AND d.status='ready' AND d.outcome IS NULL AND d.text IS NOT NULL
			AND d.auto_send_at IS NOT NULL AND d.auto_send_at<=$3 AND d.auto_send_stopped_at IS NULL
		FOR UPDATE OF d`, workspaceID, draftID, now).
		Scan(&text, &level, &status, &auth, &from, &contactEmail, &aligned, &replied, &wrote, &articles, &public, &live, &looked, &procedure, &pickFailed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", errNotDue
	}
	if err != nil {
		return nil, "", fmt.Errorf("read the draft to send: %w", err)
	}
	switch {
	case level != "auto":
		return nil, autoanswer.StoppedSwitchedOff, nil
	case looked:
		return nil, autoanswer.StoppedLookedUp, nil
	case procedure:
		return nil, autoanswer.StoppedProcedure, nil
	case pickFailed:
		return nil, autoanswer.StoppedPickFailed, nil
	case replied, live:
		// A person of the team answers the customer live in the chat: the AI never talks over them.
		return nil, autoanswer.StoppedAgentReplied, nil
	case wrote:
		return nil, autoanswer.StoppedCustomer, nil
	case status != "open":
		return nil, autoanswer.StoppedNotOpen, nil
	case !aligned || auth == "fail" || from == "" || from != contactEmail:
		return nil, autoanswer.StoppedUnaligned, nil
	case !public:
		return nil, autoanswer.StoppedNotPublic, nil
	}
	gates, err := AutoAnswerGatesOf(ctx, tx, workspaceID, articles, now)
	if err != nil {
		return nil, "", err
	}
	switch {
	case gates.Workspace.Gate != GateOpen:
		// The workspace's check closed (another model, or a newer replay with a wrong answer): not the articles.
		return nil, autoanswer.StoppedWorkspaceNotReady, nil
	case !gates.Open(articles):
		return nil, autoanswer.StoppedGateClosed, nil
	}
	checked, fewest, err := autoSendChecks(ctx, tx, workspaceID, articles, now)
	if err != nil {
		return nil, "", err
	}
	sent, err := s.createMessage(ctx, tx, workspaceID, conversationID, Actor{AIDraftID: draftID, AutoSent: true}, "outgoing", text, nil, nil)
	if err != nil {
		return nil, "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE ai_drafts SET outcome='auto_sent',sent_message_id=$3,decided_at=$4,auto_check_wanted=$5 WHERE workspace_id=$1 AND id=$2`,
		workspaceID, draftID, sent.ID, now, autoanswer.CheckWanted(draftID, checked, fewest)); err != nil {
		return nil, "", fmt.Errorf("record the reply AI sent: %w", err)
	}
	if err := insertAutoAnswerFeedback(ctx, tx, secret, workspaceID, draftID, now); err != nil {
		return nil, "", err
	}
	// The answer went out: the conversation waits on the customer, whose next message opens it again.
	if err := setStatusCause(ctx, tx, statusChange{Cause: CauseAutoAnswer, Quiet: true}); err != nil {
		return nil, "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE conversations SET status='pending',updated_at=now() WHERE workspace_id=$1 AND id=$2 AND status='open'`,
		workspaceID, conversationID); err != nil {
		return nil, "", fmt.Errorf("set the conversation pending: %w", err)
	}
	if err := setStatusCause(ctx, tx, statusChange{}); err != nil {
		return nil, "", err
	}
	if sent, err = getMessage(ctx, tx, workspaceID, sent.ID); err != nil {
		return nil, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, "", fmt.Errorf("commit auto-send: %w", err)
	}
	return &sent, "", nil
}

// stopAutoSend records why a reply waiting to be sent by AI did not go; one already stopped, decided or
// sent keeps what it has.
func (s *Store) stopAutoSend(ctx context.Context, workspaceID, draftID, reason string, now time.Time) error {
	return s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE ai_drafts SET auto_send_stopped_at=$3,auto_send_stopped_reason=$4
			WHERE workspace_id=$1 AND id=$2 AND auto_send_at IS NOT NULL AND outcome IS NULL AND auto_send_stopped_at IS NULL`,
			workspaceID, draftID, now, reason)
		return err
	})
}

// StopAutoSendIn stops, in the caller's transaction, every reply waiting to be sent by AI in the workspace
// whose conversation's drafts are no longer at auto (an admin lowered the level, or moved the provider).
func StopAutoSendIn(ctx context.Context, tx pgx.Tx, workspaceID string, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE ai_drafts d SET auto_send_stopped_at=$2,auto_send_stopped_reason='`+autoanswer.StoppedSwitchedOff+`'
		FROM conversations c WHERE d.workspace_id=$1 AND c.workspace_id=d.workspace_id AND c.id=d.conversation_id
			AND d.auto_send_at IS NOT NULL AND d.outcome IS NULL AND d.auto_send_stopped_at IS NULL
			AND COALESCE(ai_level(d.workspace_id,c.channel_id,c.channel_scope,'draft'),'off')<>'auto'`, workspaceID, now)
	if err != nil {
		return fmt.Errorf("stop the replies AI was to send: %w", err)
	}
	return nil
}

// StopHeldCitingIn stops, in the caller's transaction, every reply waiting to be sent by AI that cites an
// article the reply AI sent from draftID cited: a wrong label on that reply closes those articles' gates at
// once, so the hold says so now, not when it ends.
func StopHeldCitingIn(ctx context.Context, tx pgx.Tx, workspaceID, draftID string, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE ai_drafts d SET auto_send_stopped_at=$3,auto_send_stopped_reason='`+autoanswer.StoppedGateClosed+`'
		WHERE d.workspace_id=$1 AND d.auto_send_at IS NOT NULL AND d.outcome IS NULL AND d.auto_send_stopped_at IS NULL AND d.id<>$2
			AND EXISTS (SELECT 1 FROM ai_draft_sources s JOIN ai_draft_sources w ON w.workspace_id=s.workspace_id AND w.kb_article_id=s.kb_article_id
				WHERE s.workspace_id=d.workspace_id AND s.draft_id=d.id AND w.draft_id=$2)`, workspaceID, draftID, now)
	if err != nil {
		return fmt.Errorf("stop the replies that cite a closed article: %w", err)
	}
	return nil
}

// autoSendChecks reads, for the sampled checks (#281 Q25), how many replies AI sent the workspace has
// checked, and the fewest replies AI sent since its last reset of any of articles, a reply a person marked
// wrong (or, once there is feedback, one the customer said did not help) not counted.
func autoSendChecks(ctx context.Context, tx pgx.Tx, workspaceID string, articles []string, now time.Time) (checked, fewest int, err error) {
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM ai_drafts d WHERE d.workspace_id=$1 AND d.outcome='auto_sent'
		AND EXISTS (SELECT 1 FROM ai_auto_answer_checks k WHERE k.workspace_id=d.workspace_id AND k.draft_id=d.id)`, workspaceID).Scan(&checked); err != nil {
		return 0, 0, fmt.Errorf("count the checked replies AI sent: %w", err)
	}
	err = tx.QueryRow(ctx, `WITH g AS (`+autoanswer.ArticleGateSQL(`SELECT unnest($3::uuid[]) AS article_id`)+`)
		SELECT COALESCE(min((SELECT count(DISTINCT d.id) FROM ai_draft_sources s JOIN ai_drafts d ON d.workspace_id=s.workspace_id AND d.id=s.draft_id
			WHERE s.workspace_id=$1 AND s.kb_article_id=g.article_id AND d.outcome='auto_sent' AND (g.at IS NULL OR d.decided_at>g.at)
				AND NOT EXISTS (SELECT 1 FROM ai_auto_answer_checks k WHERE k.workspace_id=d.workspace_id AND k.draft_id=d.id AND k.verdict='wrong'))),0)
		FROM g`, workspaceID, now, articles).Scan(&fewest)
	if err != nil {
		return 0, 0, fmt.Errorf("count the replies AI sent from the articles: %w", err)
	}
	return checked, fewest, nil
}
