package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// Draft states as people see them. A pending draft shows its task's state.
const (
	DraftQueued    = "queued"
	DraftRunning   = "running"
	DraftReady     = "ready"
	DraftFailed    = "failed"
	DraftCancelled = "cancelled"
)

const (
	maxPromptRunes = 2000
	// draftsPerMinute caps the drafts and suggestions one workspace asks for by hand in a minute: a
	// looping agent token must not burn a workspace's own key, which no allowance bounds.
	draftsPerMinute = 30
	// maxDraftWait bounds a long poll: one request, no connection held while it waits.
	maxDraftWait = 20 * time.Second
	// draftPollEvery is how often a wait without a notification channel reads; defaultDraftWaitRecheck
	// how often one with a channel reads anyway, for an end nobody notified (a database trigger).
	draftPollEvery          = 250 * time.Millisecond
	defaultDraftWaitRecheck = 2 * time.Second
	// draftExpiry is how long a ready draft waits for a decision; draftTextRetention how long a draft's
	// text and prompt are kept after it ended.
	draftExpiry        = 7 * 24 * time.Hour
	draftTextRetention = 90 * 24 * time.Hour
)

var (
	// ErrDraftNotFound means no draft with that id on that conversation of this workspace.
	ErrDraftNotFound = errors.New("no AI draft with that id on this conversation")
	// ErrDraftDecided means the draft was already sent, discarded or replaced.
	ErrDraftDecided = errors.New("this AI draft was already sent, discarded or replaced")
	// ErrDraftNotRestorable means the draft cannot wait again: it was sent, the built-in AI wrote it, or
	// its text was erased.
	ErrDraftNotRestorable = errors.New("only an earlier written draft that was not sent can be brought back")
	// ErrDraftsRateLimited means the workspace asked for draftsPerMinute drafts in the last minute.
	ErrDraftsRateLimited = fmt.Errorf("at most %d AI drafts and suggestions a minute in a workspace", draftsPerMinute)
	// ErrConversationNotFound means no conversation with that id in this workspace.
	ErrConversationNotFound = errors.New("no conversation with that id in this workspace")
)

// DraftSource is what a draft used, named from the database: never from the model's text.
type DraftSource struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Locale string `json:"locale,omitempty"`
	Number int64  `json:"number,omitempty"`
	Title  string `json:"title"`
}

// DraftWarning is something in the draft the conversation does not hold: an address, a number or the
// name of another customer, which a model can copy from a past ticket or be told to add.
type DraftWarning struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// Draft is one AI reply draft.
type Draft struct {
	ID             string `json:"id"`
	ConversationID string `json:"conversation_id"`
	Status         string `json:"status"`
	// Source is ai for a draft the provider wrote, written for words someone (usually an agent token)
	// left for a person to send; CC and WrittenBy only on a written one.
	Source    string          `json:"source"`
	CC        []string        `json:"cc"`
	WrittenBy *DraftWrittenBy `json:"written_by"`
	// Files are the files left with a written draft, which only the team sees until it is sent.
	Files              []domain.AIDraftFile `json:"files"`
	ErrorCode          *string              `json:"error_code"`
	Prompt             string               `json:"prompt"`
	Text               *string              `json:"text"`
	MissingInfo        *string              `json:"missing_info"`
	Sources            []DraftSource        `json:"sources"`
	Warnings           []DraftWarning       `json:"warnings"`
	Model              *string              `json:"model"`
	Outcome            *string              `json:"outcome"`
	Similarity         *float64             `json:"similarity"`
	SentMessageID      *string              `json:"sent_message_id"`
	RequestedByAgentID *string              `json:"requested_by_agent_id"`
	// Automatic: written by itself for a customer's message (AnswersMessageID), for the whole team.
	// ReplyNeeded is the model's view that the message wants a reply; null for a person's draft.
	Automatic        bool       `json:"automatic"`
	AnswersMessageID *string    `json:"answers_message_id"`
	ReplyNeeded      *bool      `json:"reply_needed"`
	CreatedAt        time.Time  `json:"created_at"`
	ReadyAt          *time.Time `json:"ready_at"`
	DecidedAt        *time.Time `json:"decided_at"`
	// DecidedByName names who sent, discarded or replaced it; RestoredAt is when it was last brought back.
	DecidedByName *string    `json:"decided_by_name"`
	RestoredAt    *time.Time `json:"restored_at"`
	// Shadow auto-answer (#281): whether this automatic draft was a send candidate, whether AI would have
	// sent it, why not, and the gate it was measured against. Nil until the draft was decided or ended:
	// showing it earlier would sway the person deciding, and their decision is the label.
	AutoSendCandidate *bool           `json:"auto_send_candidate"`
	WouldAutoSend     *bool           `json:"would_auto_send"`
	AutoSendExcluded  *string         `json:"auto_send_excluded"`
	GateSnapshot      json.RawMessage `json:"gate_snapshot"`
	// AI sends by itself (#281): when the reply AI would send goes out unless someone stops it, and, once
	// it did not, when, why (autoanswer.Stopped*) and who stopped it. A reply AI sent has outcome auto_sent.
	AutoSendAt            *time.Time `json:"auto_send_at"`
	AutoSendStoppedAt     *time.Time `json:"auto_send_stopped_at"`
	AutoSendStoppedReason *string    `json:"auto_send_stopped_reason"`
	AutoSendStoppedByName *string    `json:"auto_send_stopped_by_name"`
	// Lookups are the calls to the workspace's lookup servers the text was written with, and those of
	// that writing that failed.
	Lookups []DraftLookup `json:"lookups"`
	// Procedure is the one the draft was written under. ProcedurePick is what AI's choice came to
	// (picked, none or failed), and none when a person chose to follow none; null when a person named
	// one, or no procedure is live. ProcedureChosenBy (ai or person) is null while nothing was chosen.
	Procedure         *DraftProcedure `json:"procedure"`
	ProcedurePick     *string         `json:"procedure_pick"`
	ProcedureChosenBy *string         `json:"procedure_chosen_by"`
}

// DraftProcedure is the procedure a draft was written under, as it was then.
type DraftProcedure struct {
	// ID is null once the procedure was deleted for good.
	ID            *string `json:"id"`
	Name          string  `json:"name"`
	Version       int     `json:"version"`
	ChosenBy      string  `json:"chosen_by"`
	HandedOff     bool    `json:"handed_off"`
	HandoffReason *string `json:"handoff_reason"`
}

// DraftWrittenBy names who left a written draft: the agent token (nil when a person did) and the person.
type DraftWrittenBy struct {
	TokenLabel *string `json:"token_label"`
	AgentName  string  `json:"agent_name"`
}

// draftColumns read a draft with the state its task gives it: a pending draft is queued, running,
// failed or cancelled as its task is; one whose task is gone (a restored workspace) failed.
const draftColumns = `d.id::text,d.conversation_id::text,
	CASE WHEN d.status<>'pending' THEN d.status
		WHEN t.state IN ('queued','running','cancelled') THEN t.state ELSE 'failed' END,
	CASE WHEN d.status='pending' AND t.id IS NULL THEN 'restored'
		WHEN d.status='pending' AND t.state='done' THEN 'internal'
		WHEN d.status='pending' AND t.state IN ('failed','cancelled') THEN t.error_code END,
	d.prompt,d.text,d.missing_info,d.sources,d.warnings,d.model,d.outcome,d.similarity::float8,d.sent_message_id::text,
	d.requested_by_agent_id::text,d.automatic,d.answers_message_id::text,d.reply_needed,d.created_at,d.ready_at,d.decided_at,
	d.source,d.cc,(SELECT s.label FROM sessions s WHERE s.workspace_id=d.workspace_id AND s.id=d.requested_by_token_id),
	(SELECT COALESCE(NULLIF(btrim(a.display_name),''),a.email) FROM agents a WHERE a.workspace_id=d.workspace_id AND a.id=d.requested_by_agent_id),
	(SELECT COALESCE(NULLIF(btrim(a.display_name),''),a.email) FROM agents a WHERE a.workspace_id=d.workspace_id AND a.id=d.decided_by_agent_id),d.restored_at,
	CASE WHEN d.outcome IS NOT NULL THEN d.auto_send_candidate END,CASE WHEN d.outcome IS NOT NULL THEN d.would_auto_send END,
	CASE WHEN d.outcome IS NOT NULL THEN d.auto_send_excluded END,CASE WHEN d.outcome IS NOT NULL THEN d.gate_snapshot END,
	d.auto_send_at,d.auto_send_stopped_at,d.auto_send_stopped_reason,
	(SELECT COALESCE(NULLIF(btrim(a.display_name),''),a.email) FROM agents a WHERE a.workspace_id=d.workspace_id AND a.id=d.auto_send_stopped_by_agent_id),
	d.procedure_asked,d.procedure_pick,d.procedure_id::text,d.procedure_version,d.procedure_name,d.handed_off,d.handoff_reason
	FROM ai_drafts d LEFT JOIN ai_tasks t ON t.workspace_id=d.workspace_id AND t.id=d.task_id`

func scanDraft(row pgx.Row) (Draft, error) {
	var d Draft
	var sources, warnings []byte
	var tokenLabel, agentName *string
	var snapshot []byte
	var procedure DraftProcedure
	var asked string
	var procedureVersion *int
	var procedureName *string
	err := row.Scan(&d.ID, &d.ConversationID, &d.Status, &d.ErrorCode, &d.Prompt, &d.Text, &d.MissingInfo, &sources, &warnings, &d.Model,
		&d.Outcome, &d.Similarity, &d.SentMessageID, &d.RequestedByAgentID, &d.Automatic, &d.AnswersMessageID, &d.ReplyNeeded, &d.CreatedAt, &d.ReadyAt, &d.DecidedAt,
		&d.Source, &d.CC, &tokenLabel, &agentName, &d.DecidedByName, &d.RestoredAt,
		&d.AutoSendCandidate, &d.WouldAutoSend, &d.AutoSendExcluded, &snapshot,
		&d.AutoSendAt, &d.AutoSendStoppedAt, &d.AutoSendStoppedReason, &d.AutoSendStoppedByName,
		&asked, &d.ProcedurePick, &procedure.ID, &procedureVersion, &procedureName, &procedure.HandedOff, &procedure.HandoffReason)
	if errors.Is(err, pgx.ErrNoRows) {
		return Draft{}, ErrDraftNotFound
	}
	if err != nil {
		return Draft{}, err
	}
	d.Sources, d.Warnings, d.Files, d.Lookups = []DraftSource{}, []DraftWarning{}, []domain.AIDraftFile{}, []DraftLookup{}
	chosenBy := "ai"
	if asked != procedureAskedAuto {
		chosenBy = "person"
	}
	if d.ProcedurePick != nil || procedureVersion != nil {
		d.ProcedureChosenBy = &chosenBy
	}
	if procedureVersion != nil && procedureName != nil {
		procedure.Version, procedure.Name, procedure.ChosenBy = *procedureVersion, *procedureName, chosenBy
		d.Procedure = &procedure
	}
	if d.Source == DraftWritten {
		d.WrittenBy = &DraftWrittenBy{TokenLabel: tokenLabel}
		if agentName != nil {
			d.WrittenBy.AgentName = *agentName
		}
	}
	_ = json.Unmarshal(sources, &d.Sources)
	_ = json.Unmarshal(warnings, &d.Warnings)
	d.GateSnapshot = json.RawMessage("null")
	if snapshot != nil {
		d.GateSnapshot = snapshot
	}
	d.CreatedAt, d.ReadyAt, d.DecidedAt, d.RestoredAt = d.CreatedAt.UTC(), utcPointer(d.ReadyAt), utcPointer(d.DecidedAt), utcPointer(d.RestoredAt)
	d.AutoSendAt, d.AutoSendStoppedAt = utcPointer(d.AutoSendAt), utcPointer(d.AutoSendStoppedAt)
	return d, nil
}

// readDraft reads one draft with its files.
func readDraft(ctx context.Context, tx pgx.Tx, workspaceID, where string, args ...any) (Draft, error) {
	draft, err := scanDraft(tx.QueryRow(ctx, `SELECT `+draftColumns+` WHERE `+where, args...))
	if err != nil {
		return Draft{}, err
	}
	drafts := []Draft{draft}
	if err := withLookups(ctx, tx, workspaceID, drafts, false); err != nil {
		return Draft{}, err
	}
	err = withFiles(ctx, tx, workspaceID, drafts)
	return drafts[0], err
}

// withFiles fills in the files of the drafts, in one read.
func withFiles(ctx context.Context, tx pgx.Tx, workspaceID string, drafts []Draft) error {
	ids := make([]string, 0, len(drafts))
	for _, draft := range drafts {
		if draft.Source == DraftWritten {
			ids = append(ids, draft.ID)
		}
	}
	files, err := store.DraftFiles(ctx, tx, workspaceID, ids)
	if err != nil {
		return err
	}
	for index := range drafts {
		if found := files[drafts[index].ID]; found != nil {
			drafts[index].Files = found
		}
	}
	return nil
}

// DraftWritten marks a draft someone wrote for a person to send (ai_drafts.source).
const DraftWritten = "written"

// maxWrittenDraftRunes bounds a written draft, as a reply.
const maxWrittenDraftRunes = 20000

// CreateWrittenDraft leaves text (and copies) as a ready draft above the reply box, for a person to send,
// edit or discard like an AI draft. It calls no provider and works while AI drafts are off. The earlier
// draft of the same person and token, never anyone else's, becomes an earlier one (superseded): it stays,
// with its files, and RestoreDraft brings it back. attach, when set, records the draft's files in the
// transaction that writes it.
func (s *Service) CreateWrittenDraft(ctx context.Context, workspaceID string, actor Actor, conversationID, text string, cc []string,
	attach func(tx pgx.Tx, draftID string) error) (Draft, error) {
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > maxWrittenDraftRunes {
		return Draft{}, invalid("A draft needs text of 1 to %d characters.", maxWrittenDraftRunes)
	}
	if !isUUID(conversationID) {
		return Draft{}, ErrConversationNotFound
	}
	var copies []string
	if len(cc) > 0 {
		copies = cc
	}
	now := s.now().UTC()
	var draft Draft
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := conversationExists(ctx, tx, workspaceID, conversationID); err != nil {
			return err
		}
		if err := lockWrittenSlot(ctx, tx, workspaceID, conversationID, actor.AgentID, actor.TokenID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE ai_drafts SET outcome='superseded',decided_at=$4,decided_by_agent_id=$3
			WHERE workspace_id=$1 AND conversation_id=$2 AND requested_by_agent_id=$3 AND requested_by_token_id IS NOT DISTINCT FROM $5::uuid
			AND source='written' AND status='ready' AND outcome IS NULL`,
			workspaceID, conversationID, actor.AgentID, now, nullable(actor.TokenID)); err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO ai_drafts(workspace_id,conversation_id,requested_by_agent_id,requested_by_token_id,status,source,text,cc,ready_at,created_at)
			VALUES($1,$2,$3,$4,'ready','written',$5,$6,$7,$7) RETURNING id::text`, workspaceID, conversationID, nullable(actor.AgentID), nullable(actor.TokenID),
			text, copies, now).Scan(&id); err != nil {
			return err
		}
		if attach != nil {
			if err := attach(tx, id); err != nil {
				return err
			}
		}
		var err error
		draft, err = readDraft(ctx, tx, workspaceID, `d.workspace_id=$1 AND d.id=$2`, workspaceID, id)
		return err
	})
	return draft, err
}

// lockWrittenSlot serializes the changes to one author's (person and token) written drafts on a
// conversation, for the rest of the transaction: one of them waits at a time.
func lockWrittenSlot(ctx context.Context, tx pgx.Tx, workspaceID, conversationID, agentID, tokenID string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "written-draft:"+workspaceID+":"+conversationID+":"+agentID+":"+tokenID)
	return err
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// RestoreDraft brings an earlier written draft back above the reply box: replaced, expired or discarded,
// it waits again with its text, copies and files, and the draft of the same person and token that
// waited in its place becomes the earlier one. A draft that already waits is answered as it is. A sent
// draft, one the built-in AI wrote (its outcome feeds the team's numbers) or one whose text was erased
// is ErrDraftNotRestorable.
func (s *Service) RestoreDraft(ctx context.Context, workspaceID string, actor Actor, conversationID, id string) (Draft, error) {
	if !isUUID(conversationID) || !isUUID(id) {
		return Draft{}, ErrDraftNotFound
	}
	now := s.now().UTC()
	var draft Draft
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var source, status string
		var outcome, agent, token *string
		var cleared *time.Time
		// The author's slot is locked before the draft is read, so restores and new drafts of one author
		// take turns and each sees the one the other left waiting.
		err := tx.QueryRow(ctx, `SELECT requested_by_agent_id::text,requested_by_token_id::text FROM ai_drafts
			WHERE workspace_id=$1 AND conversation_id=$2 AND id=$3`, workspaceID, conversationID, id).Scan(&agent, &token)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrDraftNotFound
		}
		if err != nil {
			return err
		}
		if err := lockWrittenSlot(ctx, tx, workspaceID, conversationID, stringValue(agent), stringValue(token)); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT source,status,outcome,text_cleared_at FROM ai_drafts
			WHERE workspace_id=$1 AND conversation_id=$2 AND id=$3 FOR UPDATE`, workspaceID, conversationID, id).Scan(&source, &status, &outcome, &cleared)
		if err != nil {
			return err
		}
		switch {
		case source != DraftWritten || status != DraftReady || cleared != nil:
			return ErrDraftNotRestorable
		case outcome == nil:
			// Waiting already: nothing to bring back.
		case *outcome == "superseded" || *outcome == "expired" || *outcome == "discarded":
			if _, err := tx.Exec(ctx, `UPDATE ai_drafts SET outcome='superseded',decided_at=$4,decided_by_agent_id=$5
				WHERE workspace_id=$1 AND conversation_id=$2 AND id<>$3 AND requested_by_agent_id IS NOT DISTINCT FROM $6::uuid
				AND requested_by_token_id IS NOT DISTINCT FROM $7::uuid AND source='written' AND status='ready' AND outcome IS NULL`,
				workspaceID, conversationID, id, now, nullable(actor.AgentID), agent, token); err != nil {
				return err
			}
			// It waits a full week again before it expires.
			if _, err := tx.Exec(ctx, `UPDATE ai_drafts SET outcome=NULL,decided_at=NULL,decided_by_agent_id=NULL,ready_at=$3,restored_at=$3,restored_by_agent_id=$4
				WHERE workspace_id=$1 AND id=$2`, workspaceID, id, now, nullable(actor.AgentID)); err != nil {
				return err
			}
		default:
			return ErrDraftNotRestorable
		}
		draft, err = readDraft(ctx, tx, workspaceID, `d.workspace_id=$1 AND d.id=$2`, workspaceID, id)
		return err
	})
	return draft, err
}

// CreateDraft queues a draft of a reply to the conversation, with the person's optional prompt. It
// refuses at once what could never run: the feature off, the server's allowance spent, too many drafts
// this minute. The person's earlier drafts on the conversation are replaced: a pending one is
// cancelled, a ready one nobody decided on is superseded.
// procedure is "" to let AI choose the procedure, "none" for no procedure, or the id of a live one.
func (s *Service) CreateDraft(ctx context.Context, workspaceID string, actor Actor, conversationID, prompt, procedure string) (Draft, error) {
	prompt = strings.TrimSpace(prompt)
	if utf8.RuneCountInString(prompt) > maxPromptRunes {
		return Draft{}, invalid("A prompt has at most %d characters.", maxPromptRunes)
	}
	if !isUUID(conversationID) {
		return Draft{}, ErrConversationNotFound
	}
	now := s.now().UTC()
	var draft Draft
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := conversationExists(ctx, tx, workspaceID, conversationID); err != nil {
			return err
		}
		choice, err := chosenProcedure(ctx, tx, workspaceID, procedure)
		if err != nil {
			return err
		}
		// After the ids: a wrong one is not found whether the feature is on or off.
		binding, err := s.resolveIn(ctx, tx, workspaceID, SlotDraft)
		if err != nil {
			return err
		}
		if binding.call.BilledTo == BilledToServer {
			// The same rule as the call itself, for a typical draft: refused only when it could not fit
			// even once the calls still running give back what they hold.
			input, output := int64(typicalDraftInput), int64(draftMaxOutput)
			if choice.asked == procedureAskedAuto {
				read, written, err := typicalDraftTokens(ctx, tx, workspaceID)
				if err != nil {
					return err
				}
				input, output = read, output+written-typicalDraftOutput
			}
			if err := s.typicalCallFits(ctx, tx, workspaceID, binding.Model, input, output); err != nil {
				return err
			}
		}
		if err := s.underMinuteCap(ctx, tx, workspaceID, now); err != nil {
			return err
		}
		if actor.AgentID != "" {
			// Only the asker's own: an agent token acting for a person never replaces the person's draft.
			rows, err := tx.Query(ctx, `UPDATE ai_drafts SET status='cancelled' WHERE workspace_id=$1 AND conversation_id=$2 AND requested_by_agent_id=$3
				AND requested_by_token_id IS NOT DISTINCT FROM $4::uuid AND status='pending' RETURNING task_id::text`, workspaceID, conversationID, actor.AgentID, nullable(actor.TokenID))
			if err != nil {
				return err
			}
			tasks, err := pgx.CollectRows(rows, pgx.RowTo[*string])
			if err != nil {
				return err
			}
			for _, task := range tasks {
				if task != nil {
					if _, err := s.CancelTask(ctx, tx, workspaceID, *task); err != nil {
						return err
					}
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE ai_drafts SET outcome='superseded',decided_at=$4,decided_by_agent_id=$3
				WHERE workspace_id=$1 AND conversation_id=$2 AND requested_by_agent_id=$3 AND requested_by_token_id IS NOT DISTINCT FROM $5::uuid AND status='ready' AND outcome IS NULL`,
				workspaceID, conversationID, actor.AgentID, now, nullable(actor.TokenID)); err != nil {
				return err
			}
		}
		// A person's draft wins over the automatic one: the one still waiting to be written is stopped
		// (no call is spent on it) and a ready one nobody used is replaced.
		rows, err := tx.Query(ctx, `UPDATE ai_drafts SET status='cancelled' WHERE workspace_id=$1 AND conversation_id=$2 AND automatic AND status='pending'
			RETURNING task_id::text`, workspaceID, conversationID)
		if err != nil {
			return err
		}
		automatic, err := pgx.CollectRows(rows, pgx.RowTo[*string])
		if err != nil {
			return err
		}
		for _, task := range automatic {
			if task != nil {
				if _, err := s.CancelTask(ctx, tx, workspaceID, *task); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE ai_drafts SET outcome='superseded',decided_at=$3,decided_by_agent_id=$4
			WHERE workspace_id=$1 AND conversation_id=$2 AND automatic AND status='ready' AND outcome IS NULL`, workspaceID, conversationID, now, nullable(actor.AgentID)); err != nil {
			return err
		}
		// A person choosing to follow none is only a choice where there is one to follow.
		var pick *string
		if choice.asked == procedureAskedNone {
			live, err := liveProcedures(ctx, tx, workspaceID)
			if err != nil {
				return err
			}
			if len(live) > 0 {
				none := procedureNone
				pick = &none
			}
		}
		taskID, err := s.Enqueue(ctx, tx, workspaceID, NewTask{Kind: SlotDraft, ConversationID: conversationID, Actor: actor})
		if err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO ai_drafts(workspace_id,conversation_id,task_id,requested_by_agent_id,requested_by_token_id,prompt,status,created_at,
				procedure_asked,procedure_id,procedure_version,procedure_name,procedure_pick)
			VALUES($1,$2,$3,$4,$5,$6,'pending',$7,$8,$9,$10,$11,$12) RETURNING id::text`, workspaceID, conversationID, taskID, nullable(actor.AgentID), nullable(actor.TokenID),
			prompt, now, choice.asked, choice.id, choice.version, choice.name, pick).Scan(&id); err != nil {
			return err
		}
		draft, err = readDraft(ctx, tx, workspaceID, `d.workspace_id=$1 AND d.id=$2`, workspaceID, id)
		return err
	})
	return draft, err
}

func conversationExists(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string) error {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM conversations WHERE workspace_id=$1 AND id=$2)`, workspaceID, conversationID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrConversationNotFound
	}
	return nil
}

// notifyDraftOfTask tells the request waiting for the draft a task writes, when tx ends that task
// without the draft being written. A task with no draft (triage, intake) says nothing.
func notifyDraftOfTask(ctx context.Context, tx pgx.Tx, workspaceID, taskID string) error {
	var draftID string
	err := tx.QueryRow(ctx, `SELECT id::text FROM ai_drafts WHERE workspace_id=$1 AND task_id=$2`, workspaceID, taskID).Scan(&draftID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return store.NotifyDraftIn(ctx, tx, workspaceID, draftID)
}

// GetDraft reads one draft of the conversation.
func (s *Service) GetDraft(ctx context.Context, workspaceID, conversationID, id string) (Draft, error) {
	if !isUUID(conversationID) || !isUUID(id) {
		return Draft{}, ErrDraftNotFound
	}
	var draft Draft
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var err error
		draft, err = readDraft(ctx, tx, workspaceID, `d.workspace_id=$1 AND d.conversation_id=$2 AND d.id=$3`, workspaceID, conversationID, id)
		return err
	})
	return draft, err
}

// WaitDraft reads a draft, waiting up to wait (at most 20 s) while it is queued or running. It reads
// in short transactions; no connection is held between reads. woken, when not nil, is signalled as the
// draft ends (the hub's waiter for it); without one the wait reads every 250 ms. A signal answers the
// wait even when the draft is still being written: the hub also wakes everyone when it stops, and a
// closing server must not hold the request.
func (s *Service) WaitDraft(ctx context.Context, workspaceID, conversationID, id string, wait time.Duration, woken <-chan struct{}) (Draft, error) {
	deadline := time.Now().Add(min(wait, maxDraftWait))
	every := draftPollEvery
	if woken != nil {
		every = s.draftWaitRecheck
	}
	for {
		draft, err := s.GetDraft(ctx, workspaceID, conversationID, id)
		if err != nil || (draft.Status != DraftQueued && draft.Status != DraftRunning) || !time.Now().Before(deadline) {
			return draft, err
		}
		select {
		case <-ctx.Done():
			return draft, nil
		case <-woken:
			return s.GetDraft(ctx, workspaceID, conversationID, id)
		case <-time.After(min(every, time.Until(deadline))):
		}
	}
}

// Draft pages: DefaultDraftPage drafts unless the caller asks for up to MaxDraftPage.
const (
	DefaultDraftPage = 20
	MaxDraftPage     = 50
)

// ErrDraftCursor means before does not name a draft of this conversation.
var ErrDraftCursor = errors.New("before must be the id of a draft of this conversation")

// ListDrafts lists a page of the conversation's drafts, newest first: limit of them (1 to MaxDraftPage),
// older than the draft before names when it is set. next names the last one listed when older ones
// remain (the before of the next page), and is empty on the last page.
func (s *Service) ListDrafts(ctx context.Context, workspaceID, conversationID, before string, limit int) (drafts []Draft, next string, err error) {
	drafts = []Draft{}
	if !isUUID(conversationID) {
		return drafts, "", ErrConversationNotFound
	}
	if before != "" && !isUUID(before) {
		return drafts, "", ErrDraftCursor
	}
	if limit < 1 || limit > MaxDraftPage {
		return drafts, "", invalid("limit is 1 to %d drafts.", MaxDraftPage)
	}
	err = s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := conversationExists(ctx, tx, workspaceID, conversationID); err != nil {
			return err
		}
		where := `d.workspace_id=$1 AND d.conversation_id=$2`
		args := []any{workspaceID, conversationID, limit + 1}
		if before != "" {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ai_drafts WHERE workspace_id=$1 AND conversation_id=$2 AND id=$3)`,
				workspaceID, conversationID, before).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return ErrDraftCursor
			}
			where += ` AND (d.created_at,d.id) < (SELECT c.created_at,c.id FROM ai_drafts c WHERE c.workspace_id=$1 AND c.id=$4)`
			args = append(args, before)
		}
		rows, err := tx.Query(ctx, `SELECT `+draftColumns+` WHERE `+where+` ORDER BY d.created_at DESC, d.id DESC LIMIT $3`, args...)
		if err != nil {
			return err
		}
		drafts, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Draft, error) { return scanDraft(row) })
		if err != nil {
			return err
		}
		if len(drafts) > limit {
			drafts = drafts[:limit]
			next = drafts[limit-1].ID
		}
		if err := withLookups(ctx, tx, workspaceID, drafts, true); err != nil {
			return err
		}
		return withFiles(ctx, tx, workspaceID, drafts)
	})
	if drafts == nil {
		drafts = []Draft{}
	}
	return drafts, next, err
}

// DiscardDraft stops a draft being written (cancelled, which does not count as discarded: nobody saw
// it) or discards a ready one nobody decided on.
func (s *Service) DiscardDraft(ctx context.Context, workspaceID string, actor Actor, conversationID, id string) (Draft, error) {
	if !isUUID(conversationID) || !isUUID(id) {
		return Draft{}, ErrDraftNotFound
	}
	now := s.now().UTC()
	var draft Draft
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var status string
		var outcome, task *string
		err := tx.QueryRow(ctx, `SELECT status,outcome,task_id::text FROM ai_drafts WHERE workspace_id=$1 AND conversation_id=$2 AND id=$3 FOR UPDATE`,
			workspaceID, conversationID, id).Scan(&status, &outcome, &task)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrDraftNotFound
		}
		if err != nil {
			return err
		}
		switch {
		case status == "pending":
			if _, err := tx.Exec(ctx, `UPDATE ai_drafts SET status='cancelled' WHERE workspace_id=$1 AND id=$2`, workspaceID, id); err != nil {
				return err
			}
			if err := store.NotifyDraftIn(ctx, tx, workspaceID, id); err != nil {
				return err
			}
			if task != nil {
				if _, err := s.CancelTask(ctx, tx, workspaceID, *task); err != nil {
					return err
				}
			}
		case status == "ready" && outcome == nil:
			// Discarding a reply AI was about to send stops it (used_or_discarded).
			if _, err := tx.Exec(ctx, `UPDATE ai_drafts SET outcome='discarded',decided_at=$3,decided_by_agent_id=$4,
					auto_send_stopped_at=CASE WHEN auto_send_at IS NOT NULL AND auto_send_stopped_at IS NULL THEN $3 ELSE auto_send_stopped_at END,
					auto_send_stopped_by_agent_id=CASE WHEN auto_send_at IS NOT NULL AND auto_send_stopped_at IS NULL THEN $4::uuid ELSE auto_send_stopped_by_agent_id END,
					auto_send_stopped_reason=CASE WHEN auto_send_at IS NOT NULL AND auto_send_stopped_at IS NULL THEN 'used_or_discarded' ELSE auto_send_stopped_reason END
				WHERE workspace_id=$1 AND id=$2`,
				workspaceID, id, now, nullable(actor.AgentID)); err != nil {
				return err
			}
		case status == "cancelled" || (outcome != nil && *outcome == "discarded"):
			// Already stopped or discarded: discarding again changes nothing.
		default:
			return ErrDraftDecided
		}
		draft, err = readDraft(ctx, tx, workspaceID, `d.workspace_id=$1 AND d.id=$2`, workspaceID, id)
		return err
	})
	return draft, err
}

// DraftOutcomes counts the drafts asked for in [from, to) by how they ended, for the team's numbers
// (#100): sent nearly as written, sent edited, discarded, superseded, expired, cancelled, failed, open.
func (s *Service) DraftOutcomes(ctx context.Context, workspaceID string, from, to time.Time) (map[string]int, error) {
	counts := map[string]int{}
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT CASE WHEN d.outcome IS NOT NULL THEN d.outcome
				WHEN d.status='cancelled' OR t.state='cancelled' THEN 'cancelled'
				WHEN d.status='ready' THEN 'open'
				WHEN t.state IN ('queued','running') THEN 'open' ELSE 'failed' END, count(*)
			FROM ai_drafts d LEFT JOIN ai_tasks t ON t.workspace_id=d.workspace_id AND t.id=d.task_id
			WHERE d.workspace_id=$1 AND d.source='ai' AND d.created_at>=$2 AND d.created_at<$3 GROUP BY 1`, workspaceID, from, to)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var outcome string
			var n int
			if err := rows.Scan(&outcome, &n); err != nil {
				return err
			}
			counts[outcome] = n
		}
		return rows.Err()
	})
	return counts, err
}

// ArticleDraftsThisMonth counts the drafts asked for this UTC month that used the article as a source.
func (s *Service) ArticleDraftsThisMonth(ctx context.Context, workspaceID, articleID string) (int, error) {
	var n int
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM ai_draft_sources WHERE workspace_id=$1 AND kb_article_id=$2 AND created_at>=$3`,
			workspaceID, articleID, monthStart(s.now())).Scan(&n)
	})
	return n, err
}
