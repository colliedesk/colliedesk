package ai

import (
	"context"
	"errors"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/autoanswer"

	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// AI sends by itself (#281, docs/internals/ai.md "Sends by itself"): raising reply drafts to auto, and
// the worker that sends the replies whose hold ended.

// checkAutoSend refuses, in the transaction that raises drafts to auto, what would make the raise
// pointless or unsafe, in the order the caller can fix it (owner decision 29/11/2026): no confirmation
// (ErrConfirmAutoSend), nothing to prove who sent an email (ErrNoSenderCheck), a workspace that has not
// passed its check (ErrWorkspaceNotReady: its imported history needs a replay), and no article that earned
// its gate (ErrNoArticleReady): AI would send nothing. Readiness auto_send.locked_reason says the same.
func (s *Service) checkAutoSend(ctx context.Context, tx pgx.Tx, workspaceID string, confirmed bool, now time.Time) error {
	if !confirmed {
		return ErrConfirmAutoSend
	}
	checked, err := store.SendersCheckedIn(ctx, tx, workspaceID, s.config.ChecksSenders)
	if err != nil {
		return err
	}
	if !checked {
		return ErrNoSenderCheck
	}
	if !s.config.FeedbackLinks {
		return ErrNoFeedbackLink
	}
	gates, err := store.AutoAnswerGatesOf(ctx, tx, workspaceID, nil, now)
	if err != nil {
		return err
	}
	if gates.Workspace.Gate != store.GateOpen {
		return ErrWorkspaceNotReady
	}
	if !gates.AnyOpen() {
		return ErrNoArticleReady
	}
	return nil
}

var (
	// ErrAlreadySent means AI sent the reply already: Stop is too late; reply again to correct it.
	ErrAlreadySent = errors.New("AI already sent this reply")
	// ErrNotHeld means the draft waits for nothing: AI was never going to send it.
	ErrNotHeld = errors.New("AI is not about to send this draft")
	// ErrNotAutoSent means a check was set on a draft AI did not send: only those are checked.
	ErrNotAutoSent = errors.New("only a reply AI sent by itself is checked")
)

// StopAutoSend stops the reply AI would send from the draft when its hold ends: Stop (reason stopped), or
// a person taking the draft (used_or_discarded). The draft stays for a person; sending it is the way back.
// Again on a draft already stopped it changes nothing and returns it. Too late once sent (ErrAlreadySent),
// nothing to stop for a draft that waits for nothing (ErrNotHeld). The draft row lock is the one the send
// takes: the two end in exactly one outcome.
func (s *Service) StopAutoSend(ctx context.Context, workspaceID string, actor Actor, conversationID, draftID, reason string) (Draft, error) {
	if !isUUID(conversationID) || !isUUID(draftID) {
		return Draft{}, ErrDraftNotFound
	}
	if reason == "" {
		reason = autoanswer.StoppedByPerson
	}
	if reason != autoanswer.StoppedByPerson && reason != autoanswer.StoppedUsed {
		return Draft{}, invalid("reason is stopped or used_or_discarded.")
	}
	now := s.now().UTC()
	var draft Draft
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var outcome *string
		var held, stopped bool
		err := tx.QueryRow(ctx, `SELECT outcome,auto_send_at IS NOT NULL,auto_send_stopped_at IS NOT NULL FROM ai_drafts
			WHERE workspace_id=$1 AND conversation_id=$2 AND id=$3 FOR UPDATE`, workspaceID, conversationID, draftID).Scan(&outcome, &held, &stopped)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrDraftNotFound
		}
		if err != nil {
			return err
		}
		switch {
		case outcome != nil && *outcome == "auto_sent":
			return ErrAlreadySent
		case !held:
			return ErrNotHeld
		case !stopped && outcome == nil:
			if _, err := tx.Exec(ctx, `UPDATE ai_drafts SET auto_send_stopped_at=$3,auto_send_stopped_reason=$4,auto_send_stopped_by_agent_id=$5
				WHERE workspace_id=$1 AND id=$2`, workspaceID, draftID, now, reason, nullable(actor.AgentID)); err != nil {
				return err
			}
		}
		draft, err = readDraft(ctx, tx, workspaceID, `d.workspace_id=$1 AND d.id=$2`, workspaceID, draftID)
		return err
	})
	return draft, err
}

// AutoAnswerCheck is a person's check of a reply AI sent by itself.
type AutoAnswerCheck struct {
	DraftID       string    `json:"draft_id"`
	Verdict       string    `json:"verdict"`
	CheckedByName *string   `json:"checked_by_name"`
	CheckedAt     time.Time `json:"checked_at"`
}

// SetAutoAnswerCheck records a person's check of a reply AI sent (right or wrong), replacing an earlier
// one. The check is its label: a wrong one closes the gate of every article the reply cited at once, so the
// replies waiting to be sent that cite them stop (gate_closed).
func (s *Service) SetAutoAnswerCheck(ctx context.Context, workspaceID string, actor Actor, conversationID, draftID, verdict string) (AutoAnswerCheck, error) {
	if !isUUID(conversationID) || !isUUID(draftID) {
		return AutoAnswerCheck{}, ErrDraftNotFound
	}
	if verdict != autoanswer.LabelRight && verdict != autoanswer.LabelWrong {
		return AutoAnswerCheck{}, invalid("verdict is right or wrong.")
	}
	now := s.now().UTC()
	var check AutoAnswerCheck
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := s.lockAutoSent(ctx, tx, workspaceID, conversationID, draftID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `INSERT INTO ai_auto_answer_checks(workspace_id,draft_id,verdict,checked_by_agent_id,checked_by_token_id,checked_at)
			VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT (workspace_id,draft_id) DO UPDATE SET verdict=EXCLUDED.verdict,
				checked_by_agent_id=EXCLUDED.checked_by_agent_id,checked_by_token_id=EXCLUDED.checked_by_token_id,checked_at=EXCLUDED.checked_at
			RETURNING draft_id::text,verdict,checked_at,
				(SELECT COALESCE(NULLIF(btrim(a.display_name),''),a.email) FROM agents a WHERE a.workspace_id=$1 AND a.id=$4)`,
			workspaceID, draftID, verdict, nullable(actor.AgentID), nullable(actor.TokenID), now).
			Scan(&check.DraftID, &check.Verdict, &check.CheckedAt, &check.CheckedByName)
		if err != nil {
			return err
		}
		check.CheckedAt = check.CheckedAt.UTC()
		if verdict == autoanswer.LabelWrong {
			return store.StopHeldCitingIn(ctx, tx, workspaceID, draftID, now)
		}
		return nil
	})
	return check, err
}

// RemoveAutoAnswerCheck takes a check back, and with it its label; removing one that is not there
// changes nothing.
func (s *Service) RemoveAutoAnswerCheck(ctx context.Context, workspaceID, conversationID, draftID string) error {
	if !isUUID(conversationID) || !isUUID(draftID) {
		return ErrDraftNotFound
	}
	return s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := s.lockAutoSent(ctx, tx, workspaceID, conversationID, draftID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM ai_auto_answer_checks WHERE workspace_id=$1 AND draft_id=$2`, workspaceID, draftID)
		return err
	})
}

// lockAutoSent finds the conversation's draft and checks AI sent it by itself.
func (s *Service) lockAutoSent(ctx context.Context, tx pgx.Tx, workspaceID, conversationID, draftID string) error {
	var outcome *string
	err := tx.QueryRow(ctx, `SELECT outcome FROM ai_drafts WHERE workspace_id=$1 AND conversation_id=$2 AND id=$3 FOR UPDATE`,
		workspaceID, conversationID, draftID).Scan(&outcome)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrDraftNotFound
	}
	if err != nil {
		return err
	}
	if outcome == nil || *outcome != "auto_sent" {
		return ErrNotAutoSent
	}
	return nil
}
