package results

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// historySource is the import the history counts: the results baseline's.
type historySource struct {
	Source string
	Anchor time.Time
	// Status is the reconcile status of its latest run; empty for an import made before results existed.
	Status string
}

// readHistorySource is the workspace's import the history counts; false without one.
func readHistorySource(ctx context.Context, tx pgx.Tx, workspaceID string) (historySource, bool, error) {
	var source, status *string
	var anchor *time.Time
	err := tx.QueryRow(ctx, `SELECT baseline_source,baseline_anchor_at,baseline_import_status FROM results_state WHERE workspace_id=$1`, workspaceID).
		Scan(&source, &anchor, &status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && source == nil) {
		return historySource{}, false, nil
	}
	if err != nil {
		return historySource{}, false, fmt.Errorf("read the history's import: %w", err)
	}
	found := historySource{Source: *source, Anchor: anchor.UTC()}
	if status != nil {
		found.Status = *status
	}
	return found, true, nil
}

// importRead is what the last read of the source's questions covered, and the read still going.
type importRead struct {
	State    string
	From, To time.Time
	// Waiting is set while a read is going; Done is how many tickets it read so far.
	Waiting bool
	Done    int
}

// readImportRead reads the state of the source's questions: computing while the gaps worker reads them,
// import_again for an import finished before this view kept them.
func readImportRead(ctx context.Context, tx pgx.Tx, workspaceID string, source historySource) (importRead, error) {
	var read importRead
	var finished time.Time
	err := tx.QueryRow(ctx, `SELECT import_finished_at,conversations_read FROM kb_import_drafts WHERE workspace_id=$1 AND source=$2 AND status='waiting'`,
		workspaceID, source.Source).Scan(&finished, &read.Done)
	switch {
	case err == nil:
		read.State, read.Waiting = HistoryComputing, true
		read.From, read.To = finished.UTC().AddDate(0, 0, -domain.KBImportDraftsDays), finished.UTC()
		return read, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return read, fmt.Errorf("read the offer of the import: %w", err)
	}
	var conversations int
	err = tx.QueryRow(ctx, `SELECT window_from,window_to,conversations FROM kb_import_reads WHERE workspace_id=$1 AND source=$2`, workspaceID, source.Source).
		Scan(&read.From, &read.To, &conversations)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		read.State = HistoryImportAgain
		read.From, read.To = source.Anchor.AddDate(0, 0, -domain.KBImportDraftsDays), source.Anchor
	case err != nil:
		return read, fmt.Errorf("read what the import's questions covered: %w", err)
	case conversations < domain.KBImportDraftsMinConversations:
		read.State = HistoryTooFew
	default:
		read.State = HistoryReady
	}
	read.From, read.To = read.From.UTC(), read.To.UTC()
	return read, nil
}

// historyRun is the backtest run the history uses, picked as the backtest card picks the one it tells
// of, with a floor of HistoryMinScored tickets: of the newest comparison, the run that goes now, else
// the first that scored enough, else the first.
type historyRun struct {
	ID, State           string
	Live                bool
	Scored, Done, Total int
}

func readHistoryRun(ctx context.Context, tx pgx.Tx, workspaceID string) (*historyRun, error) {
	rows, err := tx.Query(ctx, `SELECT r.id::text,r.state,r.sample_size,
			(SELECT count(*) FROM ai_backtest_rows b WHERE b.workspace_id=r.workspace_id AND b.run_id=r.id AND b.state='scored'),
			(SELECT count(*) FROM ai_backtest_rows b WHERE b.workspace_id=r.workspace_id AND b.run_id=r.id AND b.state IN ('scored','failed'))
		FROM ai_backtest_runs r WHERE r.workspace_id=$1 AND r.group_id=(SELECT group_id FROM ai_backtest_runs
			WHERE workspace_id=$1 AND purpose='backtest' ORDER BY created_at DESC, id LIMIT 1)
		ORDER BY r.group_position`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("read the newest backtest: %w", err)
	}
	runs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (historyRun, error) {
		var run historyRun
		err := row.Scan(&run.ID, &run.State, &run.Total, &run.Scored, &run.Done)
		run.Live = run.State == "queued" || run.State == "running"
		return run, err
	})
	if err != nil || len(runs) == 0 {
		return nil, err
	}
	for _, run := range runs {
		if run.Live {
			return &run, nil
		}
	}
	for _, run := range runs {
		if run.Scored >= HistoryMinScored {
			return &run, nil
		}
	}
	return &runs[0], nil
}

// LoadHistory reads what the history is counted from, in the workspace's transaction; false without an
// import to count, or when its report says FAILED (nothing is added up from a partial import).
func LoadHistory(ctx context.Context, tx pgx.Tx, workspaceID string) (HistoryInput, bool, error) {
	source, ok, err := readHistorySource(ctx, tx, workspaceID)
	if err != nil || !ok || source.Status == "FAILED" {
		return HistoryInput{}, false, err
	}
	read, err := readImportRead(ctx, tx, workspaceID, source)
	if err != nil {
		return HistoryInput{}, false, err
	}
	in := HistoryInput{Source: source.Source, Read: read.State, From: read.From, To: read.To, Answered: map[string]string{}}
	var oldest *time.Time
	if err := tx.QueryRow(ctx, `SELECT min(c.created_at) FROM import_items i JOIN conversations c ON c.workspace_id=i.workspace_id AND c.id=i.target_id
		WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='ticket' AND c.status<>'spam'`, workspaceID, source.Source).Scan(&oldest); err != nil {
		return in, false, fmt.Errorf("read the oldest imported ticket: %w", err)
	}
	if oldest != nil {
		in.Oldest = oldest.UTC()
	}
	rows, err := tx.Query(ctx, `SELECT c.id::text, c.status IN `+domain.SolvedStatusesSQL+`,
			(SELECT count(*) FROM messages m WHERE m.workspace_id=c.workspace_id AND m.conversation_id=c.id AND m.kind='outgoing'
				AND m.notice_kind IS NULL AND m.detached_at IS NULL
				AND NOT EXISTS (SELECT 1 FROM ai_drafts ad WHERE ad.workspace_id=m.workspace_id AND ad.id=m.ai_draft_id AND ad.outcome='auto_sent')),
			(SELECT COALESCE(sum(t.minutes),0) FROM time_entries t WHERE t.workspace_id=c.workspace_id AND t.conversation_id=c.id
				AND t.deleted_at IS NULL AND EXISTS (SELECT 1 FROM import_items k WHERE k.workspace_id=t.workspace_id AND k.target_id=t.id
					AND k.entity='time_entry' AND k.source=$4)),
			c.created_at
		FROM conversations c WHERE c.workspace_id=$1 AND c.status<>'spam' AND `+domain.ConversationAskedAtSQL+` > $2 AND `+domain.ConversationAskedAtSQL+` <= $3
			AND c.id IN (SELECT i.target_id FROM import_items i WHERE i.workspace_id=$1 AND i.source=$4 AND i.entity='ticket' AND i.target_id IS NOT NULL)
		ORDER BY c.id`, workspaceID, read.From, read.To, source.Source)
	if err != nil {
		return in, false, fmt.Errorf("read the imported tickets: %w", err)
	}
	if in.Tickets, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (HistoryTicket, error) {
		var t HistoryTicket
		return t, row.Scan(&t.ID, &t.Solved, &t.Replies, &t.LoggedMinutes, &t.Created)
	}); err != nil {
		return in, false, fmt.Errorf("read the imported tickets: %w", err)
	}
	if read.State == HistoryReady {
		if err := loadHistoryQuestions(ctx, tx, workspaceID, &in); err != nil {
			return in, false, err
		}
	}
	run, err := readHistoryRun(ctx, tx, workspaceID)
	if err != nil || run == nil {
		return in, err == nil, err
	}
	in.Backtest = &HistoryBacktest{ID: run.ID, Live: run.Live, Stopped: run.State == "cancelled" || run.State == "failed", Scores: map[string]string{}}
	rows, err = tx.Query(ctx, `SELECT b.conversation_id::text, b.score FROM ai_backtest_rows b
		JOIN conversations c ON c.workspace_id=b.workspace_id AND c.id=b.conversation_id AND c.status<>'spam'
		WHERE b.workspace_id=$1 AND b.run_id=$2 AND b.state='scored' AND b.score IS NOT NULL`, workspaceID, run.ID)
	if err != nil {
		return in, false, fmt.Errorf("read the backtest's scores: %w", err)
	}
	var conversation, score string
	if _, err := pgx.ForEachRow(rows, []any{&conversation, &score}, func() error {
		in.Backtest.Scores[conversation] = score
		return nil
	}); err != nil {
		return in, false, fmt.Errorf("read the backtest's scores: %w", err)
	}
	return in, true, nil
}

// articleReadableSince is the SQL for since when customers could read the article aliased a: since it was
// published, except one that was already published when an import first brought it in, which was
// readable in the old help desk since it was written (its published_at is only the source's last update).
func articleReadableSince(a string) string {
	return `(CASE WHEN (SELECT v.status FROM kb_article_versions v WHERE v.workspace_id=` + a + `.workspace_id AND v.article_id=` + a + `.id
			AND v.kind='import' ORDER BY v.version LIMIT 1)='published'
		THEN ` + a + `.created_at ELSE COALESCE(` + a + `.published_at, ` + a + `.created_at) END)`
}

// loadHistoryQuestions reads which tickets a published article answers, and the gaps their other
// questions were filed under, with each gap's article: published first, else a draft.
func loadHistoryQuestions(ctx context.Context, tx pgx.Tx, workspaceID string, in *HistoryInput) error {
	rows, err := tx.Query(ctx, `SELECT a.conversation_id::text, a.kb_article_id::text, `+articleReadableSince("k")+` FROM kb_import_answered a
		JOIN kb_published_articles p ON p.workspace_id=a.workspace_id AND p.id=a.kb_article_id
		JOIN kb_articles k ON k.workspace_id=a.workspace_id AND k.id=a.kb_article_id
		WHERE a.workspace_id=$1 AND a.source=$2`, workspaceID, in.Source)
	if err != nil {
		return fmt.Errorf("read the answered tickets: %w", err)
	}
	var conversation, article string
	var since time.Time
	in.ReadableSince = map[string]time.Time{}
	if _, err := pgx.ForEachRow(rows, []any{&conversation, &article, &since}, func() error {
		in.Answered[conversation], in.ReadableSince[article] = article, since.UTC()
		return nil
	}); err != nil {
		return fmt.Errorf("read the answered tickets: %w", err)
	}

	tickets := make([]string, len(in.Tickets))
	for i, ticket := range in.Tickets {
		tickets[i] = ticket.ID
	}
	rows, err = tx.Query(ctx, `SELECT g.id::text, array_agg(DISTINCT k.source_id) FROM kb_gap_signals k
		JOIN kb_gaps g ON g.workspace_id=k.workspace_id AND g.id=k.gap_id AND g.status<>'dismissed'
		WHERE k.workspace_id=$1 AND k.kind='recurring_topic' AND k.source_id=ANY($2::text[])
		GROUP BY g.id ORDER BY g.id`, workspaceID, tickets)
	if err != nil {
		return fmt.Errorf("read the questions: %w", err)
	}
	if in.Gaps, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (HistoryGap, error) {
		var gap HistoryGap
		return gap, row.Scan(&gap.ID, &gap.Tickets)
	}); err != nil {
		return fmt.Errorf("read the questions: %w", err)
	}

	rows, err = tx.Query(ctx, `SELECT DISTINCT ON (x.gap) x.gap, a.id::text,
			EXISTS (SELECT 1 FROM kb_published_articles p WHERE p.workspace_id=a.workspace_id AND p.id=a.id) AS published, `+articleReadableSince("a")+`
		FROM (SELECT g.id::text AS gap, g.fixed_by_article_id AS article FROM kb_gaps g WHERE g.workspace_id=$1 AND g.fixed_by_article_id IS NOT NULL
			UNION SELECT t.gap_id::text, t.kb_article_id FROM kb_import_draft_topics t WHERE t.workspace_id=$1 AND t.kb_article_id IS NOT NULL
			UNION SELECT s.source_meta->'gap'->>'id', s.id FROM kb_articles s WHERE s.workspace_id=$1 AND s.source_meta ? 'gap') x
		JOIN kb_articles a ON a.workspace_id=$1 AND a.id=x.article AND a.deleted_at IS NULL
		ORDER BY x.gap, published DESC, a.created_at DESC, a.id`, workspaceID)
	if err != nil {
		return fmt.Errorf("read the questions' articles: %w", err)
	}
	articles := map[string]*HistoryArticle{}
	var gap, id string
	var published bool
	if _, err := pgx.ForEachRow(rows, []any{&gap, &id, &published, &since}, func() error {
		articles[gap], in.ReadableSince[id] = &HistoryArticle{ID: id, Published: published}, since.UTC()
		return nil
	}); err != nil {
		return fmt.Errorf("read the questions' articles: %w", err)
	}
	for i := range in.Gaps {
		in.Gaps[i].Article = articles[in.Gaps[i].ID]
	}
	return nil
}

// historyInputs is what the history depends on: a change in any of them, or a new day, counts it again.
type historyInputs struct {
	Day     string    `json:"day"`
	Source  string    `json:"source"`
	Anchor  time.Time `json:"anchor"`
	Status  string    `json:"status"`
	Read    *string   `json:"read"`
	Runs    *string   `json:"runs"`
	Gaps    *string   `json:"gaps"`
	Topics  *string   `json:"topics"`
	Changes *string   `json:"articles"`
	// Kept is which of the source's tickets the lists show: spam and deletion take one off them.
	Kept *string `json:"kept"`
}

func readHistoryInputs(ctx context.Context, tx pgx.Tx, workspaceID string, source historySource, now time.Time) (historyInputs, error) {
	inputs := historyInputs{Day: now.Format(time.DateOnly), Source: source.Source, Anchor: source.Anchor, Status: source.Status}
	err := tx.QueryRow(ctx, `SELECT
		concat_ws(' ', (SELECT read_at FROM kb_import_reads WHERE workspace_id=$1 AND source=$2),
			(SELECT import_finished_at FROM kb_import_drafts WHERE workspace_id=$1 AND source=$2 AND status='waiting')),
		(SELECT string_agg(r.id::text||':'||r.state, ',' ORDER BY r.group_position) FROM ai_backtest_runs r WHERE r.workspace_id=$1
			AND r.group_id=(SELECT group_id FROM ai_backtest_runs WHERE workspace_id=$1 AND purpose='backtest' ORDER BY created_at DESC, id LIMIT 1)),
		(SELECT max(status_changed_at)::text FROM kb_gaps WHERE workspace_id=$1),
		(SELECT string_agg(status||':'||n, ',' ORDER BY status) FROM (SELECT status, count(*) AS n FROM kb_import_draft_topics WHERE workspace_id=$1 GROUP BY status) t),
		concat_ws(' ', (SELECT max(updated_at) FROM kb_articles WHERE workspace_id=$1), (SELECT count(*) FROM kb_published_articles WHERE workspace_id=$1),
			(SELECT count(*) FROM kb_articles WHERE workspace_id=$1 AND deleted_at IS NULL)),
		(SELECT count(*)::text||' '||COALESCE(md5(string_agg(c.id::text, ',' ORDER BY c.id) FILTER (WHERE c.status='spam')), '')
			FROM import_items i JOIN conversations c ON c.workspace_id=i.workspace_id AND c.id=i.target_id
			WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='ticket')`, workspaceID, source.Source).
		Scan(&inputs.Read, &inputs.Runs, &inputs.Gaps, &inputs.Topics, &inputs.Changes, &inputs.Kept)
	if err != nil {
		return inputs, fmt.Errorf("read what the history depends on: %w", err)
	}
	return inputs, nil
}

// ComputeHistorySnapshot counts the history and stores it, with the conversations each count holds, in
// the workspace's transaction; it removes it when there is nothing to count.
func ComputeHistorySnapshot(ctx context.Context, tx pgx.Tx, workspaceID string, now time.Time) error {
	in, ok, err := LoadHistory(ctx, tx, workspaceID)
	if err != nil {
		return err
	}
	if !ok {
		_, err := tx.Exec(ctx, `DELETE FROM results_snapshots WHERE workspace_id=$1 AND kind='history'`, workspaceID)
		if err != nil {
			return fmt.Errorf("remove the history: %w", err)
		}
		return nil
	}
	history, members := ComputeHistory(in)
	id, err := writeSnapshot(ctx, tx, workspaceID, "history", now, history, members)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM results_snapshots WHERE workspace_id=$1 AND kind='history' AND id<>$2 AND computed_at<$3`,
		workspaceID, id, now.Add(-keepCurrent)); err != nil {
		return fmt.Errorf("remove old histories: %w", err)
	}
	return nil
}

// refreshHistories counts again the history of every workspace with an import whose inputs changed, a
// batch at a time. Its lease is its own and doubles as the next check, ReportEvery later.
func (w *Worker) refreshHistories(ctx context.Context) error {
	now := w.now().UTC()
	for {
		var due []string
		err := w.db.Privileged(ctx, database.PrivilegeResultsClaim, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `UPDATE results_state SET history_claimed_until=$1::timestamptz + $3::interval WHERE workspace_id IN (
					SELECT workspace_id FROM results_state
					WHERE baseline_source IS NOT NULL AND (history_claimed_until IS NULL OR history_claimed_until<$1)
					ORDER BY history_claimed_until NULLS FIRST LIMIT $2 FOR UPDATE SKIP LOCKED)
				RETURNING workspace_id::text`, now, w.Batch, lease.String())
			if err != nil {
				return fmt.Errorf("claim histories: %w", err)
			}
			due, err = pgx.CollectRows(rows, pgx.RowTo[string])
			return err
		})
		if err != nil {
			return err
		}
		for _, workspaceID := range due {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := w.refreshHistory(ctx, workspaceID, now); err != nil {
				// The lease makes the next try wait; the other workspaces go on.
				slog.Error("count the history", "workspace_id", workspaceID, "error", err)
			}
		}
		if len(due) < w.Batch {
			return nil
		}
	}
}

func (w *Worker) refreshHistory(ctx context.Context, workspaceID string, now time.Time) error {
	return w.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL statement_timeout='30s'`); err != nil {
			return err
		}
		source, ok, err := readHistorySource(ctx, tx, workspaceID)
		if err != nil {
			return err
		}
		var encoded = []byte("{}")
		if ok {
			current, err := readHistoryInputs(ctx, tx, workspaceID, source, now)
			if err != nil {
				return err
			}
			if encoded, err = json.Marshal(current); err != nil {
				return err
			}
		}
		var changed bool
		// jsonb equality: the stored text is normalized.
		if err := tx.QueryRow(ctx, `SELECT history_inputs IS DISTINCT FROM $2::jsonb FROM results_state WHERE workspace_id=$1`, workspaceID, encoded).Scan(&changed); err != nil {
			return fmt.Errorf("read results state: %w", err)
		}
		if changed {
			if err := ComputeHistorySnapshot(ctx, tx, workspaceID, now); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE results_state SET history_inputs=$2, history_claimed_until=$3::timestamptz + $4 * interval '1 second' WHERE workspace_id=$1`,
			workspaceID, encoded, now, w.reportEvery().Seconds())
		return err
	})
}
