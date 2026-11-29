package ai

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/autoanswer"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// recordAutoAnswer marks, in the transaction that makes an automatic draft ready, whether AI would have
// sent it (shadow auto-answer, #281, docs/internals/ai.md "Would have sent by itself"): a send candidate
// whose every cited article had earned its gate at this moment. The gate is read now and kept on the
// draft (gate_snapshot); a later label never changes it. A draft a person asked for, and words someone
// left (a written draft), are never measured. Nothing is sent.
func recordAutoAnswer(ctx context.Context, tx pgx.Tx, workspaceID, draftID string, now time.Time) error {
	var (
		automatic, email, public, aligned bool
		source, missing, status           string
		auth, from, contactEmail          string
		replyNeeded                       *bool
		warnings                          int
		articles                          []string
	)
	// Email is mail through a mailbox (the platform's address, the workspace's own domain, or a connected
	// Gmail inbox): a web form or a help center line never proved its address.
	err := tx.QueryRow(ctx, `SELECT d.automatic,d.source,d.reply_needed,COALESCE(d.missing_info,''),
			jsonb_array_length(d.warnings),cv.status,
			COALESCE(m.email_meta->>'via','') IN ('platform','workspace','gmail'),
			COALESCE(m.email_meta->>'authentication','none'),COALESCE((m.email_meta->>'sender_aligned')::boolean,false),
			lower(btrim(COALESCE(m.email_meta->>'from',''))),lower(btrim(COALESCE(ct.email,''))),
			ARRAY(SELECT s.kb_article_id::text FROM ai_draft_sources s
				WHERE s.workspace_id=d.workspace_id AND s.draft_id=d.id ORDER BY 1),
			`+autoanswer.PublicSourcesSQL+`
		FROM ai_drafts d JOIN conversations cv ON cv.workspace_id=d.workspace_id AND cv.id=d.conversation_id
		LEFT JOIN contacts ct ON ct.workspace_id=cv.workspace_id AND ct.id=cv.contact_id
		LEFT JOIN messages m ON m.workspace_id=d.workspace_id AND m.id=d.answers_message_id AND m.kind='incoming'
		WHERE d.workspace_id=$1 AND d.id=$2 AND d.status='ready'`, workspaceID, draftID).
		Scan(&automatic, &source, &replyNeeded, &missing, &warnings, &status, &email, &auth, &aligned, &from, &contactEmail, &articles, &public)
	if err != nil {
		return fmt.Errorf("read the draft for auto-answer: %w", err)
	}
	if !automatic || source != "ai" {
		return nil
	}
	// The sender, as AI sending by itself judges it (store.SendAutoAnswer; owner decision 29/11/2026: the
	// shadow numbers never promise more than AI would send): a check that vouches for the From domain itself
	// (DMARC aligned, #281 Q3), and the mail came from the address a reply goes to.
	excluded := autoanswer.Excluded(autoanswer.Facts{
		ReplyNeeded: replyNeeded != nil && *replyNeeded, Email: email, MissingInfo: strings.TrimSpace(missing) != "",
		Warnings: warnings, Articles: len(articles), Public: public, Open: status == "open",
		SenderOK: aligned && auth != "fail" && from != "" && from == contactEmail,
	})
	candidate := excluded == ""
	var snapshot []byte
	if candidate {
		gates, err := store.AutoAnswerGatesOf(ctx, tx, workspaceID, articles, now)
		if err != nil {
			return err
		}
		switch {
		case gates.Workspace.Gate != store.GateOpen:
			excluded = autoanswer.ExcludedWorkspaceNotReady
		case !gates.Open(articles):
			excluded = autoanswer.ExcludedArticleNotReady
		}
		if snapshot, err = store.EncodeAutoAnswerSnapshot(gates, now); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE ai_drafts SET auto_send_candidate=$3,would_auto_send=$4,auto_send_excluded=$5,gate_snapshot=$6
		WHERE workspace_id=$1 AND id=$2`, workspaceID, draftID, candidate, excluded == "", nullable(excluded), snapshot)
	if err != nil {
		return fmt.Errorf("record auto-answer: %w", err)
	}
	return nil
}
