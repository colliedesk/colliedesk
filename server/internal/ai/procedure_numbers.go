package ai

import (
	"context"
	"errors"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/autoanswer"
	"github.com/jackc/pgx/v5"
)

// The live numbers of procedures (docs/user/ai-procedures.md): what the drafts written under one in
// the last procedureNumbersKept came to. Every number is a count of the rows ProcedureDrafts lists.

const (
	procedureNumbersKept = 30 * 24 * time.Hour
	// DefaultProcedureDraftPage and MaxProcedureDraftPage bound a page of the drafts behind a number.
	DefaultProcedureDraftPage = 50
	MaxProcedureDraftPage     = 100
)

// The drafts the numbers count, and what a person did with each: sent nearly as written, corrected (sent
// edited, discarded, or answered in their own words), waiting, or unused. A draft is resolved when it was
// sent and its conversation is resolved or closed.
const (
	// procedureDraftWhereSQL keeps the drafts of workspace $1 written under a procedure of $2 and ready
	// since $3.
	procedureDraftWhereSQL  = `d.workspace_id=$1 AND d.procedure_id=ANY($2::uuid[]) AND d.source='ai' AND d.status='ready' AND d.ready_at>=$3`
	procedureDraftSentSQL   = `d.outcome IN ('sent_unchanged','sent_edited')`
	procedureDoneStatusSQL  = `cv.status IN ('resolved','closed')`
	procedureDraftResultSQL = `CASE WHEN d.outcome='sent_unchanged' THEN 'sent'
			WHEN (` + autoanswer.LabelSQL + `)='wrong' THEN 'corrected'
			WHEN d.outcome IS NULL THEN 'waiting'
			ELSE 'unused' END`
)

// procedureDraftsSQL is one row per draft, as the drafts behind a number list it.
const procedureDraftsSQL = `SELECT d.id,d.procedure_version,d.conversation_id,cv.number,cv.subject,d.ready_at,d.handed_off,
		COALESCE(` + procedureDraftSentSQL + ` AND ` + procedureDoneStatusSQL + `,false) AS resolved,
		` + procedureDraftResultSQL + ` AS result
	FROM ai_drafts d JOIN conversations cv ON cv.workspace_id=d.workspace_id AND cv.id=d.conversation_id
	WHERE ` + procedureDraftWhereSQL

// procedureCountedSQL is the same drafts with only what the list's numbers count. It looks a conversation
// up for a sent draft alone: joining every draft to its conversation cost the list its time.
const procedureCountedSQL = `SELECT d.procedure_id,d.task_id,d.handed_off,
		` + procedureDraftSentSQL + ` AND EXISTS (SELECT 1 FROM conversations cv
			WHERE cv.workspace_id=d.workspace_id AND cv.id=d.conversation_id AND ` + procedureDoneStatusSQL + `) AS resolved,
		` + procedureDraftResultSQL + ` AS result
	FROM ai_drafts d WHERE ` + procedureDraftWhereSQL

// fillProcedureNumbers reads the numbers of all the procedures at once. The cost is what the server's
// provider charged for the drafts' calls; a workspace's own key has none to show.
func fillProcedureNumbers(ctx context.Context, tx pgx.Tx, workspaceID string, procedures []Procedure, now time.Time) error {
	ids := make([]string, len(procedures))
	at := map[string]int{}
	for i, p := range procedures {
		ids[i], at[p.ID] = p.ID, i
	}
	rows, err := tx.Query(ctx, `WITH x AS (`+procedureCountedSQL+`),
		cost AS (SELECT x.procedure_id,sum(u.cost_micro_usd)::bigint AS cost FROM x
			JOIN ai_usage u ON u.workspace_id=$1 AND u.task_id=x.task_id AND u.billed_to='server' GROUP BY 1)
		SELECT n.procedure_id::text,n.drafts,n.sent,n.corrected,n.handed_off,n.resolved,cost.cost
		FROM (SELECT procedure_id,count(*) AS drafts,count(*) FILTER (WHERE result='sent') AS sent,
				count(*) FILTER (WHERE result='corrected') AS corrected,count(*) FILTER (WHERE handed_off) AS handed_off,
				count(*) FILTER (WHERE resolved) AS resolved FROM x GROUP BY 1) n
		LEFT JOIN cost USING (procedure_id)`, workspaceID, ids, now.Add(-procedureNumbersKept))
	if err != nil {
		return err
	}
	var id string
	var n ProcedureNumbers
	_, err = pgx.ForEachRow(rows, []any{&id, &n.Drafts, &n.Sent, &n.Corrected, &n.HandedOff, &n.Resolved, &n.CostMicroUSD}, func() error {
		procedures[at[id]].Numbers = n
		return nil
	})
	return err
}

// fillProcedureReplays says, per procedure, which finished trial on past conversations last tried it,
// at what version, and for how many conversations of it the procedure was chosen and scored.
func fillProcedureReplays(ctx context.Context, tx pgx.Tx, workspaceID string, procedures []Procedure) error {
	ids := make([]string, len(procedures))
	at := map[string]int{}
	for i, p := range procedures {
		ids[i], at[p.ID] = p.ID, i
	}
	rows, err := tx.Query(ctx, `WITH last AS (SELECT DISTINCT ON (p->>'id') p->>'id' AS id,r.id AS run_id,(p->>'version')::integer AS version,r.finished_at
			FROM ai_backtest_runs r CROSS JOIN LATERAL jsonb_array_elements(r.procedures) p
			WHERE r.workspace_id=$1 AND r.purpose='procedures' AND r.state='finished' AND p->>'id'=ANY($2)
			ORDER BY p->>'id',r.finished_at DESC),
		-- Counted before the join: fifty trials of a thousand conversations each must not be sorted.
		counted AS (SELECT run_id,procedure_id,count(*) AS used_for,count(*) FILTER (WHERE state='scored') AS scored FROM ai_backtest_rows
			WHERE workspace_id=$1 AND run_id IN (SELECT run_id FROM last) AND procedure_id IS NOT NULL GROUP BY run_id,procedure_id)
		SELECT l.id,l.run_id::text,l.version,l.finished_at,COALESCE(c.used_for,0),COALESCE(c.scored,0)
		FROM last l LEFT JOIN counted c ON c.run_id=l.run_id AND c.procedure_id=l.id::uuid`, workspaceID, ids)
	if err != nil {
		return err
	}
	var id string
	var replay ProcedureReplay
	_, err = pgx.ForEachRow(rows, []any{&id, &replay.RunID, &replay.Version, &replay.At, &replay.UsedFor, &replay.Scored}, func() error {
		last := replay
		last.At = last.At.UTC()
		procedures[at[id]].LastReplay = &last
		return nil
	})
	return err
}

// ProcedureDraft is one draft behind a procedure's numbers.
type ProcedureDraft struct {
	DraftID        string    `json:"draft_id"`
	ConversationID string    `json:"conversation_id"`
	Number         *int      `json:"number"`
	Subject        string    `json:"subject"`
	Version        int       `json:"version"`
	Result         string    `json:"result"`
	HandedOff      bool      `json:"handed_off"`
	Resolved       bool      `json:"resolved"`
	ReadyAt        time.Time `json:"ready_at"`
}

// ProcedureDraftOutcomes are the numbers a list of drafts can open.
var ProcedureDraftOutcomes = []string{"all", "sent", "corrected", "handed_off", "resolved"}

// ProcedureDrafts is one page of the drafts behind a number of the procedure, newest first, after the
// draft before ("" for the newest), and the draft to ask the next page after, nil on the last one.
func (s *Service) ProcedureDrafts(ctx context.Context, workspaceID, id, outcome, before string, limit int) ([]ProcedureDraft, *string, error) {
	if !isUUID(id) {
		return nil, nil, ErrProcedureNotFound
	}
	if before != "" && !isUUID(before) {
		return nil, nil, ErrDraftCursor
	}
	drafts := []ProcedureDraft{}
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ai_procedures WHERE workspace_id=$1 AND id=$2)`, workspaceID, id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrProcedureNotFound
		}
		var after *time.Time
		if before != "" {
			err := tx.QueryRow(ctx, `SELECT ready_at FROM ai_drafts WHERE workspace_id=$1 AND id=$2 AND procedure_id=$3 AND ready_at IS NOT NULL`,
				workspaceID, before, id).Scan(&after)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrDraftCursor
			}
			if err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `SELECT id::text,conversation_id::text,number,subject,procedure_version,result,handed_off,resolved,ready_at
			FROM (`+procedureDraftsSQL+`) x
			WHERE ($4='all' OR result=$4 OR ($4='handed_off' AND handed_off) OR ($4='resolved' AND resolved))
				AND ($5::timestamptz IS NULL OR (ready_at,id)<($5,NULLIF($6,'')::uuid))
			ORDER BY ready_at DESC,id DESC LIMIT $7`,
			workspaceID, []string{id}, s.now().Add(-procedureNumbersKept), outcome, after, before, limit+1)
		if err != nil {
			return err
		}
		drafts, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (ProcedureDraft, error) {
			var d ProcedureDraft
			err := row.Scan(&d.DraftID, &d.ConversationID, &d.Number, &d.Subject, &d.Version, &d.Result, &d.HandedOff, &d.Resolved, &d.ReadyAt)
			d.ReadyAt = d.ReadyAt.UTC()
			return d, err
		})
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	var next *string
	if len(drafts) > limit {
		drafts = drafts[:limit]
		next = &drafts[limit-1].DraftID
	}
	return drafts, next, nil
}
