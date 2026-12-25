package ai

import (
	"context"
	"errors"
	"github.com/colliedesk/colliedesk/server/internal/autoanswer"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// Reading backtests: the runs, a run's report, its rows and one row side by side. The report holds
// only numbers and names; a row holds ticket text, so the routes ask more of a token for rows.

// backtestRunColumns reads a run r with the counts of its rows b, as BacktestCounts says them.
const backtestRunColumns = `r.id::text,r.state,r.error_code,r.trigger,r.knowledge,r.requested_size,r.sample_size,r.considered,r.eligible,r.kb_edited_after,
	r.draft_source,r.draft_provider_id::text,r.draft_provider_label,r.draft_model,r.draft_effort,
	r.judge_source,r.judge_provider_id::text,r.judge_provider_label,r.judge_model,
	r.grader_version,r.estimate_micro_usd,r.cost_micro_usd,r.requested_by_agent_id::text,COALESCE(NULLIF(a.display_name,''),a.email,''),
	r.cancelled_by_agent_id::text,COALESCE(NULLIF(x.display_name,''),x.email,''),r.created_at,r.started_at,r.finished_at,
	n.drafted,n.scored,n.failed,n.pending,n.rows,n.close,n.partly,n.off,n.draft_ms,n.provider_cost,
	(SELECT sum(u.cost_micro_usd) FROM ai_usage u JOIN ai_tasks t ON t.workspace_id=u.workspace_id AND t.id=u.task_id
		WHERE u.workspace_id=r.workspace_id AND t.backtest_run_id=r.id),
	r.sort_size,(SELECT count(*) FROM ai_backtest_sorted s WHERE s.workspace_id=r.workspace_id AND s.run_id=r.id AND s.state='sorted'),
	(SELECT count(*) FROM ai_backtest_sorted s WHERE s.workspace_id=r.workspace_id AND s.run_id=r.id AND s.state='queued'),
	r.group_id::text,r.group_position,r.sample_of_run_id::text,r.sorting_run_id::text,r.purpose,r.procedures,n.no_procedure,n.pick_failed,r.procedure_sources_left_out
	FROM ai_backtest_runs r LEFT JOIN agents a ON a.workspace_id=r.workspace_id AND a.id=r.requested_by_agent_id
		LEFT JOIN agents x ON x.workspace_id=r.workspace_id AND x.id=r.cancelled_by_agent_id
		CROSS JOIN LATERAL (SELECT count(*) FILTER (WHERE b.state IN ('drafted','scored')) AS drafted, count(*) FILTER (WHERE b.state='scored') AS scored,
			count(*) FILTER (WHERE b.state='failed') AS failed, count(*) FILTER (WHERE b.state='queued') AS pending, count(*) AS rows,
			count(*) FILTER (WHERE b.score='close') AS close, count(*) FILTER (WHERE b.score='partly') AS partly,
			count(*) FILTER (WHERE b.score='off') AS off, avg(b.draft_latency_ms)::float8 AS draft_ms, sum(b.provider_cost)::float8 AS provider_cost,
			count(*) FILTER (WHERE b.state='no_procedure') AS no_procedure,
			count(*) FILTER (WHERE b.state='failed' AND b.error_code='procedure_pick_failed') AS pick_failed
			FROM ai_backtest_rows b WHERE b.workspace_id=r.workspace_id AND b.run_id=r.id) n`

func scanBacktestRun(row pgx.Row) (BacktestRun, error) {
	var run BacktestRun
	var code, agent, stopper, draftProvider, judgeProvider *string
	var agentName, stopperName string
	var cost, running *int64
	var draftMS *float64
	var rows int
	err := row.Scan(&run.ID, &run.State, &code, &run.Trigger, &run.Knowledge, &run.RequestedSize, &run.Counts.Sampled, &run.Replies.Resolved,
		&run.Replies.WithReply, &run.KBLeftOut, &run.Draft.Source, &draftProvider, &run.Draft.ProviderLabel, &run.Draft.Model, &run.draftEffort,
		&run.Judge.Source, &judgeProvider, &run.Judge.ProviderLabel, &run.Judge.Model, &run.GraderVersion, &run.EstimateMicroUSD, &cost, &agent, &agentName,
		&stopper, &stopperName, &run.CreatedAt, &run.StartedAt, &run.FinishedAt,
		&run.Counts.Drafted, &run.Counts.Scored, &run.Counts.Failed, &run.Counts.Pending, &rows, &run.Totals.Close, &run.Totals.Partly, &run.Totals.Off,
		&draftMS, &run.ProviderCost, &running, &run.sortSize, &run.Counts.Sorted, &run.Counts.SortPending,
		&run.GroupID, &run.GroupPosition, &run.SampleOfRunID, &run.sortingRunID, &run.Purpose, &run.Procedures, &run.Counts.NoProcedure,
		&run.Counts.PickFailed, &run.ProcedureSourcesLeftOut)
	if err != nil {
		return run, err
	}
	run.ErrorCode, run.Draft.ProviderID, run.Judge.ProviderID = code, draftProvider, judgeProvider
	run.ByProcedure = []BacktestProcedureTally{}
	// A live run counts what its calls cost so far; an ended one what it summed when it ended (its
	// tasks may be gone since).
	run.CostMicroUSD = cost
	if run.FinishedAt == nil {
		run.CostMicroUSD = running
	}
	if run.Draft.Source != SourceServer && run.Judge.Source != SourceServer {
		// On the workspace's own key nothing is priced in dollars: its provider bills it.
		run.CostMicroUSD = nil
	}
	// A row goes with its conversation: what the sample lost to an import undone.
	run.Counts.Removed = max(run.Counts.Sampled-rows, 0)
	if run.sortSize != nil {
		run.Counts.SortSize = *run.sortSize
	}
	if agent != nil {
		run.RequestedBy = &BacktestPerson{ID: *agent, Name: agentName}
	}
	if stopper != nil {
		run.StoppedBy = &BacktestPerson{ID: *stopper, Name: stopperName}
	}
	run.CreatedAt = run.CreatedAt.UTC()
	run.StartedAt, run.FinishedAt = utcPointer(run.StartedAt), utcPointer(run.FinishedAt)
	// The time of a draft call alone (its usage row's latency), never the run's time over its rows,
	// which holds the grades and the queue's wait.
	if draftMS != nil {
		seconds := math.Round(*draftMS/100) / 10
		run.SecondsPerDraft = &seconds
	}
	run.ByTag, run.ByType, run.ByCause, run.Group = []BacktestTag{}, []BacktestTypeTally{}, []BacktestCause{}, []BacktestGroupEntry{}
	return run, nil
}

// BacktestRuns lists the newest runs (at most 20), each with its counts and totals.
func (s *Service) BacktestRuns(ctx context.Context, workspaceID string) ([]BacktestRun, error) {
	var runs []BacktestRun
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+backtestRunColumns+` WHERE r.workspace_id=$1 ORDER BY r.created_at DESC, r.group_id, r.group_position LIMIT 20`, workspaceID)
		if err != nil {
			return err
		}
		runs, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (BacktestRun, error) { return scanBacktestRun(row) })
		return err
	})
	if runs == nil {
		runs = []BacktestRun{}
	}
	return runs, err
}

// BacktestRunByID is one run's report: its counts and totals, its scores per tag, and the causes of
// what was not close.
func (s *Service) BacktestRunByID(ctx context.Context, workspaceID, id string) (BacktestRun, error) {
	var run BacktestRun
	if !isUUID(id) {
		return run, ErrBacktestNotFound
	}
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var err error
		run, err = scanBacktestRun(tx.QueryRow(ctx, `SELECT `+backtestRunColumns+` WHERE r.workspace_id=$1 AND r.id=$2`, workspaceID, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrBacktestNotFound
		}
		if err != nil {
			return err
		}
		if run.ByTag, err = backtestByTag(ctx, tx, workspaceID, id, ""); err != nil {
			return err
		}
		if err := backtestGroup(ctx, tx, workspaceID, &run); err != nil {
			return err
		}
		if err := backtestBefore(ctx, tx, workspaceID, &run); err != nil {
			return err
		}
		if run.ByType, err = backtestByType(ctx, tx, workspaceID, id); err != nil {
			return err
		}
		if err := backtestSorting(ctx, tx, workspaceID, &run); err != nil {
			return err
		}
		if err := backtestByProcedure(ctx, tx, workspaceID, &run); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT cause, count(*) FROM ai_backtest_rows WHERE workspace_id=$1 AND run_id=$2 AND state='scored' AND cause IS NOT NULL
			GROUP BY cause ORDER BY count(*) DESC, cause`, workspaceID, id)
		if err != nil {
			return err
		}
		run.ByCause, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (BacktestCause, error) {
			var cause BacktestCause
			err := row.Scan(&cause.Cause, &cause.Count)
			return cause, err
		})
		if run.ByCause == nil {
			run.ByCause = []BacktestCause{}
		}
		return err
	})
	return run, err
}

// backtestByProcedure counts, per procedure the run uses, the conversations written under it, the one
// most chosen first.
func backtestByProcedure(ctx context.Context, tx pgx.Tx, workspaceID string, run *BacktestRun) error {
	if len(run.Procedures) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT procedure_id::text, count(*), count(*) FILTER (WHERE state='scored'), count(*) FILTER (WHERE score='close'),
			count(*) FILTER (WHERE score='partly'), count(*) FILTER (WHERE score='off'), count(*) FILTER (WHERE cause='needed_lookup'),
			count(*) FILTER (WHERE handed_off)
		FROM ai_backtest_rows WHERE workspace_id=$1 AND run_id=$2 AND procedure_id IS NOT NULL GROUP BY procedure_id`, workspaceID, run.ID)
	if err != nil {
		return err
	}
	tallies := map[string]BacktestProcedureTally{}
	var id string
	var t BacktestProcedureTally
	_, err = pgx.ForEachRow(rows, []any{&id, &t.Chosen, &t.Scored, &t.Close, &t.Partly, &t.Off, &t.NeededLookup, &t.HandedOff}, func() error {
		tallies[id] = t
		return nil
	})
	if err != nil {
		return err
	}
	for _, p := range run.Procedures {
		tally := tallies[p.ID]
		tally.BacktestProcedure = p
		run.ByProcedure = append(run.ByProcedure, tally)
	}
	slices.SortStableFunc(run.ByProcedure, func(a, b BacktestProcedureTally) int { return b.Chosen - a.Chosen })
	return nil
}

// backtestByTag is a run's scores per tag of its conversations (a conversation with two tags counts in
// both; a nil tag_id is those without a tag), the most replayed first; with within, only on the
// conversations run within scored too.
func backtestByTag(ctx context.Context, tx pgx.Tx, workspaceID, runID, within string) ([]BacktestTag, error) {
	rows, err := tx.Query(ctx, `SELECT t.id::text, COALESCE(t.name,''), count(*), count(*) FILTER (WHERE b.score='close'),
			count(*) FILTER (WHERE b.score='partly'), count(*) FILTER (WHERE b.score='off')
		FROM ai_backtest_rows b LEFT JOIN conversation_tags ct ON ct.workspace_id=b.workspace_id AND ct.conversation_id=b.conversation_id
			LEFT JOIN tags t ON t.workspace_id=ct.workspace_id AND t.id=ct.tag_id
		WHERE b.workspace_id=$1 AND b.run_id=$2 AND b.state='scored'
			AND ($3='' OR EXISTS (SELECT 1 FROM ai_backtest_rows w WHERE w.workspace_id=b.workspace_id AND w.run_id::text=$3
				AND w.conversation_id=b.conversation_id AND w.state='scored'))
		GROUP BY t.id, t.name ORDER BY count(*) DESC, t.id IS NULL, t.name`, workspaceID, runID, within)
	if err != nil {
		return nil, err
	}
	tags, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (BacktestTag, error) {
		var tag BacktestTag
		err := row.Scan(&tag.TagID, &tag.Name, &tag.Replayed, &tag.Close, &tag.Partly, &tag.Off)
		return tag, err
	})
	if tags == nil {
		tags = []BacktestTag{}
	}
	return tags, err
}

// backtestByType is a run's scores per ticket type the team set on its conversations (the type the
// sorting compares with; a nil type is those without one), the most replayed first. A workspace with few
// tags still gets groups.
func backtestByType(ctx context.Context, tx pgx.Tx, workspaceID, runID string) ([]BacktestTypeTally, error) {
	rows, err := tx.Query(ctx, `SELECT NULLIF(btrim(cv.origin->>'type'),''), count(*), count(*) FILTER (WHERE b.score='close'),
			count(*) FILTER (WHERE b.score='partly'), count(*) FILTER (WHERE b.score='off')
		FROM ai_backtest_rows b JOIN conversations cv ON cv.workspace_id=b.workspace_id AND cv.id=b.conversation_id
		WHERE b.workspace_id=$1 AND b.run_id=$2 AND b.state='scored'
		GROUP BY 1 ORDER BY count(*) DESC, 1 IS NULL, 1`, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	types, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (BacktestTypeTally, error) {
		var tally BacktestTypeTally
		err := row.Scan(&tally.Type, &tally.Replayed, &tally.Close, &tally.Partly, &tally.Off)
		return tally, err
	})
	if types == nil {
		types = []BacktestTypeTally{}
	}
	return types, err
}

// BacktestRowFilter narrows a run's rows: a score, a cause, a tag (BacktestTagNone: the rows without a tag).
type BacktestRowFilter struct {
	Score, Cause, TagID string
	// AutoAnswer keeps the questions auto-answer reads as sendable, handed or wrong (#281: the four numbers
	// of a check open these lists).
	AutoAnswer string
	// Procedure keeps the rows written under one procedure (its id); in a trial also "none" (no
	// procedure fitted) and "failed" (AI could not choose). HandedOff keeps those the draft said a
	// person takes over.
	Procedure string
	HandedOff bool
	// Before is the position of the last row read; Limit is 25 by default, at most 100.
	Before int
	Limit  int
}

// BacktestTagNone filters the rows of conversations without a tag.
const BacktestTagNone = "none"

// BacktestRowTag is a tag of a row's conversation.
type BacktestRowTag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// BacktestRowItem is one replayed conversation in a run's list: numbers and names, no ticket text.
type BacktestRowItem struct {
	ConversationID string           `json:"conversation_id"`
	Number         *int64           `json:"number"`
	Subject        string           `json:"subject"`
	Tags           []BacktestRowTag `json:"tags"`
	State          string           `json:"state"`
	Score          *string          `json:"score"`
	Cause          *string          `json:"cause"`
	Similarity     *float64         `json:"similarity"`
	ReplayAt       time.Time        `json:"replay_at"`
	ErrorCode      *string          `json:"error_code"`
	// Procedure is the one the row was written under, nil when none; HandedOff says its draft gave the
	// conversation to a person.
	Procedure *BacktestProcedure `json:"procedure"`
	HandedOff bool               `json:"handed_off"`
	position  int
}

// BacktestRowPage is a page of a run's rows; NextBefore reads the next one.
type BacktestRowPage struct {
	Items      []BacktestRowItem `json:"items"`
	Total      int               `json:"total"`
	NextBefore *int              `json:"next_before"`
}

// BacktestCustomerMessage is what the customer wrote before the reply replayed.
type BacktestCustomerMessage struct {
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
}

// BacktestRowPosition is where a row sits among those the filter keeps.
type BacktestRowPosition struct {
	Index  int     `json:"index"`
	Total  int     `json:"total"`
	PrevID *string `json:"prev_id"`
	NextID *string `json:"next_id"`
}

// BacktestRowDetail is one row side by side: the draft, the reply the agent sent, the sources the draft
// cited and the grade, with where the row sits among those the filter keeps.
type BacktestRowDetail struct {
	BacktestRowItem
	Knowledge        string                    `json:"knowledge"`
	DraftText        *string                   `json:"draft_text"`
	RealReplyText    *string                   `json:"real_reply_text"`
	Agent            *BacktestPerson           `json:"agent"`
	Reason           *string                   `json:"reason"`
	MissingInfo      *string                   `json:"missing_info"`
	ReplyNeeded      *bool                     `json:"reply_needed"`
	Warnings         []DraftWarning            `json:"warnings"`
	Sources          []DraftSource             `json:"sources"`
	CostMicroUSD     *int64                    `json:"cost_micro_usd"`
	CustomerMessages []BacktestCustomerMessage `json:"customer_messages"`
	TextCleared      bool                      `json:"text_cleared"`
	Position         BacktestRowPosition       `json:"position"`
}

func (f BacktestRowFilter) check() error {
	if f.Score != "" && !slices.Contains(BacktestScores, f.Score) {
		return invalid("score is close, partly or off.")
	}
	if f.AutoAnswer != "" && f.AutoAnswer != autoanswer.ReplaySendable && f.AutoAnswer != autoanswer.ReplayHanded && f.AutoAnswer != autoanswer.ReplayWrong {
		return invalid("auto_answer is sendable, handed or wrong.")
	}
	if f.Cause != "" && !slices.Contains(BacktestCauses, f.Cause) {
		return invalid("cause is needed_image, needed_lookup, needed_fix_status, missing_knowledge or other.")
	}
	if f.TagID != "" && f.TagID != BacktestTagNone && !isUUID(f.TagID) {
		return invalid("tag is a tag's id (from the report's by_tag), or none for the conversations without a tag.")
	}
	if f.Procedure != "" && f.Procedure != "none" && f.Procedure != "failed" && !isUUID(f.Procedure) {
		return invalid("procedure is a procedure's id (from the report's by_procedure), none for the conversations no procedure fitted, or failed.")
	}
	if f.Limit < 0 || f.Limit > 100 || f.Before < 0 {
		return invalid("limit is 1 to 100; before is the next_before of the page read.")
	}
	return nil
}

// where filters rows b of run $2 by $3 score, $4 cause, $5 tag, $6 procedure, $7 handed off, and by how auto-answer reads them (a
// checked value, so it is written into the query).
func (f BacktestRowFilter) where() string {
	if f.AutoAnswer == "" {
		return backtestRowWhere
	}
	return backtestRowWhere + ` AND (` + autoanswer.ReplayRowSQL + `)='` + f.AutoAnswer + `'`
}

// backtestRowWhere filters rows b of run $2 by $3 score, $4 cause, $5 tag, $6 procedure, $7 handed off.
const backtestRowWhere = `b.workspace_id=$1 AND b.run_id=$2 AND ($3='' OR b.score=$3) AND ($4='' OR b.cause=$4)
	AND ($5='' OR ($5='none' AND NOT EXISTS (SELECT 1 FROM conversation_tags x WHERE x.workspace_id=b.workspace_id AND x.conversation_id=b.conversation_id))
		OR ($5<>'none' AND EXISTS (SELECT 1 FROM conversation_tags x WHERE x.workspace_id=b.workspace_id AND x.conversation_id=b.conversation_id
			AND x.tag_id::text=$5)))
	AND ($6='' OR ($6='none' AND b.state='no_procedure') OR ($6='failed' AND b.state='failed' AND b.error_code='procedure_pick_failed')
		OR b.procedure_id::text=lower($6)) AND (NOT $7::boolean OR b.handed_off)`

// args are the parameters backtestRowWhere reads.
func (f BacktestRowFilter) args(workspaceID, runID string) []any {
	return []any{workspaceID, runID, f.Score, f.Cause, f.TagID, f.Procedure, f.HandedOff}
}

const backtestRowItemColumns = `b.conversation_id::text,cv.number,cv.subject,b.state,b.score,b.cause,b.similarity::float8,b.replay_at,b.error_code,b.position,
	COALESCE((SELECT jsonb_agg(jsonb_build_object('id',t.id,'name',t.name) ORDER BY t.name) FROM conversation_tags x
		JOIN tags t ON t.workspace_id=x.workspace_id AND t.id=x.tag_id WHERE x.workspace_id=b.workspace_id AND x.conversation_id=b.conversation_id),'[]'),
	b.handed_off,(SELECT p FROM ai_backtest_runs pr CROSS JOIN LATERAL jsonb_array_elements(pr.procedures) p
		WHERE pr.workspace_id=b.workspace_id AND pr.id=b.run_id AND p->>'id'=b.procedure_id::text)`

const backtestRowFrom = ` FROM ai_backtest_rows b JOIN conversations cv ON cv.workspace_id=b.workspace_id AND cv.id=b.conversation_id`

func scanBacktestRowItem(row pgx.Row, extra ...any) (BacktestRowItem, error) {
	var item BacktestRowItem
	var tags []BacktestRowTag
	err := row.Scan(append([]any{&item.ConversationID, &item.Number, &item.Subject, &item.State, &item.Score, &item.Cause, &item.Similarity, &item.ReplayAt,
		&item.ErrorCode, &item.position, &tags, &item.HandedOff, &item.Procedure}, extra...)...)
	item.ReplayAt = item.ReplayAt.UTC()
	if tags == nil {
		tags = []BacktestRowTag{}
	}
	item.Tags = tags
	return item, err
}

func backtestRunExists(ctx context.Context, tx pgx.Tx, workspaceID, id string) error {
	var found bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ai_backtest_runs WHERE workspace_id=$1 AND id=$2)`, workspaceID, id).Scan(&found); err != nil {
		return err
	}
	if !found {
		return ErrBacktestNotFound
	}
	return nil
}

// BacktestRows is a page of a run's rows in the order they were replayed (newest reply first).
func (s *Service) BacktestRows(ctx context.Context, workspaceID, runID string, filter BacktestRowFilter) (BacktestRowPage, error) {
	page := BacktestRowPage{Items: []BacktestRowItem{}}
	if !isUUID(runID) {
		return page, ErrBacktestNotFound
	}
	if err := filter.check(); err != nil {
		return page, err
	}
	if filter.Limit == 0 {
		filter.Limit = 25
	}
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := backtestRunExists(ctx, tx, workspaceID, runID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM ai_backtest_rows b WHERE `+filter.where(), filter.args(workspaceID, runID)...).Scan(&page.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+backtestRowItemColumns+backtestRowFrom+` WHERE `+filter.where()+` AND b.position>$8 ORDER BY b.position LIMIT $9`,
			append(filter.args(workspaceID, runID), filter.Before, filter.Limit+1)...)
		if err != nil {
			return err
		}
		page.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (BacktestRowItem, error) { return scanBacktestRowItem(row) })
		if err != nil {
			return err
		}
		if len(page.Items) > filter.Limit {
			page.Items = page.Items[:filter.Limit]
			next := page.Items[len(page.Items)-1].position
			page.NextBefore = &next
		}
		return nil
	})
	if page.Items == nil {
		page.Items = []BacktestRowItem{}
	}
	return page, err
}

// BacktestRow is one row side by side. The customer's messages are those written before the reply
// replayed, read from the conversation; the reply is the agent's message itself.
func (s *Service) BacktestRow(ctx context.Context, workspaceID, runID, conversationID string, filter BacktestRowFilter) (BacktestRowDetail, error) {
	var detail BacktestRowDetail
	if !isUUID(runID) || !isUUID(conversationID) {
		return detail, ErrBacktestNotFound
	}
	if err := filter.check(); err != nil {
		return detail, err
	}
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var agentID, agentName *string
		var reply *string
		var warnings []DraftWarning
		var cleared *time.Time
		item, err := scanBacktestRowItem(tx.QueryRow(ctx, `SELECT `+backtestRowItemColumns+`,
				r.knowledge,b.draft_text,m.body,a.id::text,COALESCE(NULLIF(a.display_name,''),a.email),b.reason,b.missing_info,b.reply_needed,b.warnings,
				b.cost_micro_usd,b.text_cleared_at`+backtestRowFrom+`
				JOIN ai_backtest_runs r ON r.workspace_id=b.workspace_id AND r.id=b.run_id
				LEFT JOIN messages m ON m.workspace_id=b.workspace_id AND m.id=b.reply_message_id
				LEFT JOIN agents a ON a.workspace_id=m.workspace_id AND a.id=m.author_agent_id
			WHERE b.workspace_id=$1 AND b.run_id=$2 AND b.conversation_id=$3`, workspaceID, runID, conversationID),
			&detail.Knowledge, &detail.DraftText, &reply, &agentID, &agentName, &detail.Reason, &detail.MissingInfo, &detail.ReplyNeeded, &warnings,
			&detail.CostMicroUSD, &cleared)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrBacktestNotFound
		}
		if err != nil {
			return err
		}
		detail.BacktestRowItem, detail.RealReplyText, detail.TextCleared = item, reply, cleared != nil
		if agentID != nil {
			detail.Agent = &BacktestPerson{ID: *agentID, Name: deref(agentName)}
		}
		if warnings == nil {
			warnings = []DraftWarning{}
		}
		detail.Warnings = warnings
		sources, err := tx.Query(ctx, `SELECT CASE WHEN s.kb_article_id IS NOT NULL THEN 'kb_article' ELSE 'conversation' END,
				COALESCE(s.kb_article_id, s.source_conversation_id)::text, COALESCE(s.kb_locale,''), COALESCE(ka.number,sc.number,0),
				COALESCE(kt.title, ka.title, sc.subject, '')
			FROM ai_backtest_sources s LEFT JOIN kb_articles ka ON ka.workspace_id=s.workspace_id AND ka.id=s.kb_article_id
				LEFT JOIN kb_article_translations kt ON kt.workspace_id=s.workspace_id AND kt.article_id=s.kb_article_id AND kt.locale=s.kb_locale
				LEFT JOIN conversations sc ON sc.workspace_id=s.workspace_id AND sc.id=s.source_conversation_id
			WHERE s.workspace_id=$1 AND s.run_id=$2 AND s.conversation_id=$3 ORDER BY s.position`, workspaceID, runID, conversationID)
		if err != nil {
			return err
		}
		detail.Sources, err = pgx.CollectRows(sources, func(row pgx.CollectableRow) (DraftSource, error) {
			var source DraftSource
			err := row.Scan(&source.Kind, &source.ID, &source.Locale, &source.Number, &source.Title)
			return source, err
		})
		if err != nil {
			return err
		}
		messages, err := tx.Query(ctx, `SELECT body, created_at FROM messages WHERE workspace_id=$1 AND conversation_id=$2 AND kind='incoming'
			AND detached_at IS NULL AND created_at<$3 ORDER BY created_at, id LIMIT 50`, workspaceID, conversationID, item.ReplayAt)
		if err != nil {
			return err
		}
		detail.CustomerMessages, err = pgx.CollectRows(messages, func(row pgx.CollectableRow) (BacktestCustomerMessage, error) {
			var message BacktestCustomerMessage
			err := row.Scan(&message.Text, &message.CreatedAt)
			message.CreatedAt = message.CreatedAt.UTC()
			return message, err
		})
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM ai_backtest_rows b WHERE `+filter.where()+` AND b.position<$8),
				(SELECT count(*) FROM ai_backtest_rows b WHERE `+filter.where()+`),
				(SELECT b.conversation_id::text FROM ai_backtest_rows b WHERE `+filter.where()+` AND b.position<$8 ORDER BY b.position DESC LIMIT 1),
				(SELECT b.conversation_id::text FROM ai_backtest_rows b WHERE `+filter.where()+` AND b.position>$8 ORDER BY b.position LIMIT 1)`,
			append(filter.args(workspaceID, runID), item.position)...).
			Scan(&detail.Position.Index, &detail.Position.Total, &detail.Position.PrevID, &detail.Position.NextID); err != nil {
			return err
		}
		detail.Position.Index++
		return nil
	})
	if detail.Sources == nil {
		detail.Sources = []DraftSource{}
	}
	if detail.CustomerMessages == nil {
		detail.CustomerMessages = []BacktestCustomerMessage{}
	}
	return detail, err
}

// CancelBacktest stops a live run as the person in actor: its waiting call is not made and a call
// running ends unrecorded (its usage row stays). A stopped run answers unchanged; a run that ended
// otherwise is refused, so its state is never rewritten.
func (s *Service) CancelBacktest(ctx context.Context, workspaceID, id string, actor Actor) (BacktestRun, error) {
	if !isUUID(id) {
		return BacktestRun{}, ErrBacktestNotFound
	}
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var state string
		err := tx.QueryRow(ctx, `SELECT state FROM ai_backtest_runs WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, workspaceID, id).Scan(&state)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrBacktestNotFound
		}
		if err != nil {
			return err
		}
		switch state {
		case TaskCancelled:
			return nil
		case BacktestWaiting:
			// A model still waiting: it and those after it are cancelled; the one running goes on.
			_, err := tx.Exec(ctx, `UPDATE ai_backtest_runs w SET state='cancelled',error_code=$3,finished_at=$4,cancelled_by_agent_id=$5 FROM ai_backtest_runs r
				WHERE r.workspace_id=$1 AND r.id=$2 AND w.workspace_id=r.workspace_id AND w.group_id=r.group_id AND w.state='waiting'
					AND w.group_position>=r.group_position`, workspaceID, id, CodeCancelledByPerson, s.now().UTC(), nullableAgent(actor))
			return err
		case TaskQueued, TaskRunning:
			var by *string
			if actor.AgentID != "" {
				by = &actor.AgentID
			}
			return s.endBacktest(ctx, tx, workspaceID, id, TaskCancelled, CodeCancelledByPerson, by)
		}
		return ErrBacktestEnded
	})
	if err != nil {
		return BacktestRun{}, err
	}
	return s.BacktestRunByID(ctx, workspaceID, id)
}

// DeleteBacktest removes a run for good, with its rows, their texts and its tasks; a live run is
// stopped first. Conversations and articles stay; the usage rows of its calls stay, as every call's do.
func (s *Service) DeleteBacktest(ctx context.Context, workspaceID, id string, actor Actor) error {
	if !isUUID(id) {
		return ErrBacktestNotFound
	}
	return s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var state string
		err := tx.QueryRow(ctx, `SELECT state FROM ai_backtest_runs WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, workspaceID, id).Scan(&state)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrBacktestNotFound
		}
		if err != nil {
			return err
		}
		// Deleting one model's run keeps the others: the model running deleted starts the next one waiting
		// (each has its own copy of the sample); a model waiting deleted is only taken out of the line.
		if state == TaskQueued || state == TaskRunning {
			if err := s.endBacktestRun(ctx, tx, workspaceID, id, TaskCancelled, CodeCancelledByPerson, nullableAgent(actor), true); err != nil {
				return err
			}
		}
		// Its tasks go with it; the usage rows of their calls stay (ai_usage.task_id is set null).
		if _, err := tx.Exec(ctx, `DELETE FROM ai_backtest_runs WHERE workspace_id=$1 AND id=$2`, workspaceID, id); err != nil {
			return err
		}
		return nil
	})
}

func nullableAgent(actor Actor) *string {
	if actor.AgentID == "" {
		return nil
	}
	return &actor.AgentID
}

// BacktestPositionCursor reads a page cursor sent as text.
func BacktestPositionCursor(value string) (int, error) {
	if value == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		return 0, invalid("before is the next_before of the page read.")
	}
	return n, nil
}

// backtestGroup lists the runs of run's comparison, in the order they run (a run alone lists itself):
// each model's numbers, its cost and time a draft (the draft call alone, never its grade); on a key the
// workspace pays for, what its provider said a draft cost, in the provider's own unit.
func backtestGroup(ctx context.Context, tx pgx.Tx, workspaceID string, run *BacktestRun) error {
	rows, err := tx.Query(ctx, `SELECT r.id::text, r.draft_source, r.draft_provider_id::text, r.draft_provider_label, r.draft_model, r.state, r.error_code,
			r.sample_size, r.knowledge, r.started_at, r.finished_at,
			count(b.position) FILTER (WHERE b.state='scored'), count(b.position) FILTER (WHERE b.score='close'),
			count(b.position) FILTER (WHERE b.score='partly'), count(b.position) FILTER (WHERE b.score='off'),
			ceil(avg(b.draft_cost_micro_usd))::bigint, avg(b.draft_provider_cost)::float8, avg(b.draft_latency_ms)::float8
		FROM ai_backtest_runs r LEFT JOIN ai_backtest_rows b ON b.workspace_id=r.workspace_id AND b.run_id=r.id
		WHERE r.workspace_id=$1 AND r.group_id=$2 GROUP BY r.id ORDER BY r.group_position`, workspaceID, run.GroupID)
	if err != nil {
		return err
	}
	group, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (BacktestGroupEntry, error) {
		var entry BacktestGroupEntry
		var latency *float64
		err := row.Scan(&entry.RunID, &entry.Draft.Source, &entry.Draft.ProviderID, &entry.Draft.ProviderLabel, &entry.Draft.Model, &entry.State,
			&entry.ErrorCode, &entry.SampleSize, &entry.Knowledge, &entry.StartedAt, &entry.FinishedAt, &entry.Scored, &entry.Totals.Close,
			&entry.Totals.Partly, &entry.Totals.Off, &entry.CostPerDraftMicroUSD, &entry.ProviderCostPerDraft, &latency)
		if latency != nil {
			seconds := math.Round(*latency/100) / 10
			entry.SecondsPerDraft = &seconds
		}
		entry.StartedAt, entry.FinishedAt = utcPointer(entry.StartedAt), utcPointer(entry.FinishedAt)
		return entry, err
	})
	if err != nil {
		return err
	}
	for i := range group {
		if group[i].ByTag, err = backtestByTag(ctx, tx, workspaceID, group[i].RunID, ""); err != nil {
			return err
		}
	}
	run.Group = group
	return nil
}

// backtestBefore is the earlier run a run again replayed, both runs counted on the conversations scored
// in both (an import undone takes a conversation from both; while the run replays, only those it scored so
// far); nil when there is none or it was deleted.
func backtestBefore(ctx context.Context, tx pgx.Tx, workspaceID string, run *BacktestRun) error {
	if run.SampleOfRunID == nil {
		return nil
	}
	before := BacktestBefore{RunID: *run.SampleOfRunID}
	err := tx.QueryRow(ctx, `SELECT r.created_at, r.knowledge, r.kb_edited_after, count(b.position),
			count(b.position) FILTER (WHERE b.score='close'), count(b.position) FILTER (WHERE b.score='partly'), count(b.position) FILTER (WHERE b.score='off'),
			count(b.position) FILTER (WHERE w.score='close'), count(b.position) FILTER (WHERE w.score='partly'), count(b.position) FILTER (WHERE w.score='off')
		FROM ai_backtest_runs r LEFT JOIN (ai_backtest_rows b JOIN ai_backtest_rows w ON w.workspace_id=b.workspace_id AND w.run_id=$3
				AND w.conversation_id=b.conversation_id AND w.state='scored')
			ON b.workspace_id=r.workspace_id AND b.run_id=r.id AND b.state='scored'
		WHERE r.workspace_id=$1 AND r.id=$2 GROUP BY r.id`, workspaceID, before.RunID, run.ID).
		Scan(&before.CreatedAt, &before.Knowledge, &before.KBLeftOut, &before.Compared, &before.Totals.Close, &before.Totals.Partly, &before.Totals.Off,
			&before.AfterTotals.Close, &before.AfterTotals.Partly, &before.AfterTotals.Off)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	before.CreatedAt = before.CreatedAt.UTC()
	if before.ByTag, err = backtestByTag(ctx, tx, workspaceID, before.RunID, run.ID); err != nil {
		return err
	}
	if before.AfterByTag, err = backtestByTag(ctx, tx, workspaceID, run.ID, before.RunID); err != nil {
		return err
	}
	run.Before = &before
	return nil
}
