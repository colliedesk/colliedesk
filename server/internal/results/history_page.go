package results

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// history_page.go is what GET /api/v1/results/history answers: the newest stored counts, the live state
// of the work still going, the titles of the questions, and the hours added up from the minutes in
// effect. A part that is being worked out, or that changed since it was counted, shows no number.

// The states of the history as a whole.
const (
	HistoryFailed = "failed"

	HistoryMinutesFromEntries = "time_entries"
	HistoryMinutesTyped       = "typed"
)

// HistoryPage is the history as the API returns it.
type HistoryPage struct {
	State          string              `json:"state"`
	SourceName     *string             `json:"source_name"`
	SnapshotID     *string             `json:"snapshot_id"`
	ComputedAt     *time.Time          `json:"computed_at"`
	Window         *HistoryWindow      `json:"window"`
	Minutes        HistoryMinutes      `json:"minutes"`
	Articles       HistoryArticlesPart `json:"articles"`
	Drafts         HistoryDraftsPart   `json:"drafts"`
	HoursAMonth    *float64            `json:"hours_a_month"`
	Totals         HistoryTotals       `json:"totals"`
	Questions      []HistoryAsked      `json:"questions"`
	QuestionsTotal int                 `json:"questions_total"`
	Measured       *HistoryMeasuredSet `json:"measured"`
	Switch         HistorySwitch       `json:"switch"`
}

// HistoryWindow is the days counted.
type HistoryWindow struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	Days int       `json:"days"`
}

// HistoryCount is a number and the `result` filter that lists exactly its conversations.
type HistoryCount struct {
	Count  int    `json:"count"`
	Result string `json:"result"`
}

// HistoryProgress is how far a part being worked out is.
type HistoryProgress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// HistoryMinutes is the minutes one reply takes the team.
type HistoryMinutes struct {
	Value    *float64      `json:"value"`
	From     *string       `json:"from"`
	Measured *float64      `json:"measured"`
	Sample   *HistoryCount `json:"sample"`
}

// HistoryArticlesPart is the repeat questions an article answers.
type HistoryArticlesPart struct {
	State         string           `json:"state"`
	Progress      *HistoryProgress `json:"progress"`
	Tickets       *HistoryCount    `json:"tickets"`
	TicketsAMonth *int             `json:"tickets_a_month"`
	HoursAMonth   *float64         `json:"hours_a_month"`
	Uncovered     *HistoryCount    `json:"uncovered"`
}

// HistoryDraftsPart is the other tickets, of which AI drafts were close on a share.
type HistoryDraftsPart struct {
	State         string           `json:"state"`
	Stopped       bool             `json:"stopped"`
	Progress      *HistoryProgress `json:"progress"`
	BacktestID    *string          `json:"backtest_id"`
	Scored        *HistoryCount    `json:"scored"`
	Close         *HistoryCount    `json:"close"`
	Partly        *HistoryCount    `json:"partly"`
	Off           *HistoryCount    `json:"off"`
	ClosePercent  *int             `json:"close_percent"`
	Tickets       *HistoryCount    `json:"tickets"`
	TicketsAMonth *int             `json:"tickets_a_month"`
	HoursAMonth   *float64         `json:"hours_a_month"`
}

// HistoryTotals are the counts behind the proofs.
type HistoryTotals struct {
	Tickets            *HistoryCount `json:"tickets"`
	Questions          *int          `json:"questions"`
	RepeatTickets      *HistoryCount `json:"repeat_tickets"`
	DraftsReady        *int          `json:"drafts_ready"`
	ArticlesStillAsked *int          `json:"articles_still_asked"`
	StillAskedTickets  *HistoryCount `json:"still_asked_tickets"`
}

// HistoryAsked is one question of the list.
type HistoryAsked struct {
	ID           string               `json:"id"`
	Title        *string              `json:"title"`
	Tickets      int                  `json:"tickets"`
	SharePercent int                  `json:"share_percent"`
	Replayed     int                  `json:"replayed"`
	Close        int                  `json:"close"`
	State        string               `json:"state"`
	Article      *HistoryAskedArticle `json:"article"`
	Result       string               `json:"result"`
}

// HistoryAskedArticle is the article of a question, as it is now.
type HistoryAskedArticle struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

// HistoryMeasuredSet is what the last 30 days measured.
type HistoryMeasuredSet struct {
	DraftsSentUnchanged HistoryMeasuredLine `json:"drafts_sent_unchanged"`
	AutoAnswered        HistoryMeasuredLine `json:"auto_answered"`
	RequestsAvoided     HistoryAvoided      `json:"requests_avoided"`
	Hours               *float64            `json:"hours"`
}

// HistoryMeasuredLine is one measured count and the hours it saved.
type HistoryMeasuredLine struct {
	Count  int      `json:"count"`
	Result string   `json:"result"`
	Hours  *float64 `json:"hours"`
}

// HistoryAvoided is the customers a suggested article answered.
type HistoryAvoided struct {
	Count int       `json:"count"`
	From  time.Time `json:"from"`
	To    time.Time `json:"to"`
	Hours *float64  `json:"hours"`
}

// HistorySwitch is the steps of leaving the old help desk.
type HistorySwitch struct {
	Steps       []HistoryStep `json:"steps"`
	RenewsOn    *string       `json:"renews_on"`
	CancelledAt *time.Time    `json:"cancelled_at"`
}

// HistoryStep is one of them.
type HistoryStep struct {
	Key    string  `json:"key"`
	Status string  `json:"status"`
	Detail *string `json:"detail"`
	Count  *int    `json:"count"`
	URL    *string `json:"url"`
}

// HistorySettings is what the team typed into the history.
type HistorySettings struct {
	MinutesPerReply    *float64
	OldDeskRenewsOn    *time.Time
	OldDeskCancelledAt *time.Time
	SkippedSteps       []string
}

// HistoryViewer is who reads the history: Titles is whether they may read the knowledge base, whose
// words the questions carry.
type HistoryViewer struct {
	Now    time.Time
	Titles bool
}

// ReadHistorySettings reads what the team typed; nothing typed is the zero value.
func ReadHistorySettings(ctx context.Context, tx pgx.Tx, workspaceID string) (HistorySettings, error) {
	var settings HistorySettings
	err := tx.QueryRow(ctx, `SELECT minutes_per_reply::float8,old_desk_renews_on,old_desk_cancelled_at,skipped_steps
		FROM results_history_settings WHERE workspace_id=$1`, workspaceID).
		Scan(&settings.MinutesPerReply, &settings.OldDeskRenewsOn, &settings.OldDeskCancelledAt, &settings.SkippedSteps)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return settings, fmt.Errorf("read the history's settings: %w", err)
	}
	return settings, nil
}

// HistorySourceName is the help desk a ledger source names.
func HistorySourceName(source string) string {
	if strings.HasPrefix(source, "helpscout:") {
		return "Help Scout"
	}
	return "Freshdesk"
}

// ReadHistory is the history without its measured lines and switch steps.
func ReadHistory(ctx context.Context, tx pgx.Tx, workspaceID string, viewer HistoryViewer) (HistoryPage, error) {
	page := HistoryPage{State: HistoryNone, Questions: []HistoryAsked{},
		Articles: HistoryArticlesPart{State: HistoryImportAgain}, Drafts: HistoryDraftsPart{State: HistoryNone}}
	settings, err := ReadHistorySettings(ctx, tx, workspaceID)
	if err != nil {
		return page, err
	}
	if settings.MinutesPerReply != nil {
		typed := HistoryMinutesTyped
		page.Minutes.Value, page.Minutes.From = settings.MinutesPerReply, &typed
	}
	source, ok, err := readHistorySource(ctx, tx, workspaceID)
	if err != nil || !ok {
		return page, err
	}
	name := HistorySourceName(source.Source)
	page.SourceName = &name
	if source.Status == "FAILED" {
		page.State = HistoryFailed
		return page, nil
	}
	read, err := readImportRead(ctx, tx, workspaceID, source)
	if err != nil {
		return page, err
	}
	run, err := readHistoryRun(ctx, tx, workspaceID)
	if err != nil {
		return page, err
	}

	var id string
	var computedAt time.Time
	var data []byte
	var counted History
	err = tx.QueryRow(ctx, `SELECT id::text,computed_at,data FROM results_snapshots WHERE workspace_id=$1 AND kind='history'
		ORDER BY computed_at DESC, id LIMIT 1`, workspaceID).Scan(&id, &computedAt, &data)
	stored := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return page, fmt.Errorf("read the history: %w", err)
	}
	if stored {
		if err := json.Unmarshal(data, &counted); err != nil {
			return page, fmt.Errorf("decode the history: %w", err)
		}
		stored = counted.Source == source.Source
	}
	count := func(n int, metric string) *HistoryCount {
		return &HistoryCount{Count: n, Result: id + ":history." + metric}
	}

	// A part is being worked out while its work goes on, and until the worker counted it again.
	page.Articles.State = read.State
	if !read.Waiting && (!stored || counted.Articles != read.State || !counted.To.Equal(read.To)) {
		page.Articles.State = HistoryComputing
	}
	if read.Waiting {
		var total int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM conversations c WHERE `+domain.SolvedConversationsSQL, workspaceID, read.From, read.To, source.Source).Scan(&total); err != nil {
			return page, fmt.Errorf("count the tickets to read: %w", err)
		}
		page.Articles.Progress = &HistoryProgress{Done: read.Done, Total: total}
	}
	switch {
	case run == nil:
		page.Drafts.State = HistoryNone
	case run.Live:
		page.Drafts.State, page.Drafts.BacktestID = HistoryComputing, &run.ID
		page.Drafts.Progress = &HistoryProgress{Done: run.Done, Total: run.Total}
	case !stored || counted.Drafts.BacktestID != run.ID || counted.Drafts.State == HistoryComputing || counted.Drafts.State == HistoryNone:
		page.Drafts.State, page.Drafts.BacktestID = HistoryComputing, &run.ID
	default:
		page.Drafts.State, page.Drafts.BacktestID = counted.Drafts.State, &run.ID
	}
	computing := page.Articles.State == HistoryComputing || page.Drafts.State == HistoryComputing
	page.State = HistoryReady
	if computing || !stored {
		page.State = HistoryComputing
	}
	if !stored {
		return page, nil
	}

	page.SnapshotID = &id
	utc := computedAt.UTC()
	page.ComputedAt = &utc
	page.Window = &HistoryWindow{From: counted.From, To: counted.To, Days: counted.Days}
	page.Minutes.Measured = counted.MinutesMeasured
	if counted.MinutesMeasured != nil {
		page.Minutes.Sample = count(counted.Timed, "timed")
		if page.Minutes.Value == nil {
			entries := HistoryMinutesFromEntries
			page.Minutes.Value, page.Minutes.From = counted.MinutesMeasured, &entries
		}
	}

	articlesReady := page.Articles.State == HistoryReady
	if page.Articles.State != HistoryComputing {
		page.Totals.Tickets = count(counted.Tickets, "tickets")
	}
	if articlesReady {
		page.Articles.Tickets, page.Articles.Uncovered = count(counted.Article, "article"), count(counted.Uncovered, "uncovered")
		page.Articles.TicketsAMonth = PerMonth(counted.Article, counted.Days)
		questions, ready, still := counted.QuestionsTotal, counted.DraftsReady, counted.ArticlesStillAsked
		page.Totals.Questions, page.Totals.DraftsReady, page.Totals.ArticlesStillAsked = &questions, &ready, &still
		page.Totals.RepeatTickets, page.Totals.StillAskedTickets = count(counted.Repeat, "repeat"), count(counted.StillAsked, "still_asked")
		page.QuestionsTotal = counted.QuestionsTotal
		if page.Questions, err = readHistoryAsked(ctx, tx, workspaceID, id, counted.Questions, viewer.Titles); err != nil {
			return page, err
		}
	}
	if page.Drafts.State == HistoryReady {
		drafts := counted.Drafts
		page.Drafts.Stopped = drafts.Stopped
		page.Drafts.Scored, page.Drafts.Close = count(drafts.Scored, "scored"), count(drafts.Close, "close")
		page.Drafts.Partly, page.Drafts.Off = count(drafts.Partly, "partly"), count(drafts.Off, "off")
		page.Drafts.ClosePercent = ClosePercent(drafts.Close, drafts.Scored)
		// The other tickets are what part 1 leaves, so they wait for it.
		if page.Articles.State != HistoryComputing {
			page.Drafts.Tickets = count(drafts.Other, "other")
			page.Drafts.TicketsAMonth = DraftTicketsAMonth(drafts.Other, drafts.Close, drafts.Scored, counted.Days)
		}
	}
	page.Articles.HoursAMonth, page.Drafts.HoursAMonth, page.HoursAMonth = HistoryHours(page.Articles.TicketsAMonth, page.Drafts.TicketsAMonth,
		page.Minutes.Value, computing)
	return page, nil
}

// readHistoryAsked names the questions as they are now. Their words come from customers and the
// knowledge base, so only someone who reads that sees them.
func readHistoryAsked(ctx context.Context, tx pgx.Tx, workspaceID, snapshot string, questions []HistoryQuestion, titles bool) ([]HistoryAsked, error) {
	asked := make([]HistoryAsked, 0, len(questions))
	gapIDs, articleIDs := []string{}, []string{}
	for _, q := range questions {
		if q.GapID != "" {
			gapIDs = append(gapIDs, q.GapID)
		}
		if q.ArticleID != "" {
			articleIDs = append(articleIDs, q.ArticleID)
		}
	}
	gaps, articles := map[string]string{}, map[string]HistoryAskedArticle{}
	if titles {
		rows, err := tx.Query(ctx, `SELECT id::text,title FROM kb_gaps WHERE workspace_id=$1 AND id=ANY($2::uuid[])`, workspaceID, gapIDs)
		if err != nil {
			return nil, fmt.Errorf("read the questions' titles: %w", err)
		}
		var id, title string
		if _, err := pgx.ForEachRow(rows, []any{&id, &title}, func() error { gaps[id] = title; return nil }); err != nil {
			return nil, fmt.Errorf("read the questions' titles: %w", err)
		}
		rows, err = tx.Query(ctx, `SELECT id::text,title,status FROM kb_articles WHERE workspace_id=$1 AND id=ANY($2::uuid[]) AND deleted_at IS NULL`, workspaceID, articleIDs)
		if err != nil {
			return nil, fmt.Errorf("read the questions' articles: %w", err)
		}
		var article HistoryAskedArticle
		if _, err := pgx.ForEachRow(rows, []any{&article.ID, &article.Title, &article.Status}, func() error {
			articles[article.ID] = article
			return nil
		}); err != nil {
			return nil, fmt.Errorf("read the questions' articles: %w", err)
		}
	}
	for _, q := range questions {
		line := HistoryAsked{ID: q.ID, Tickets: q.Tickets, SharePercent: q.SharePercent, Replayed: q.Replayed, Close: q.Close, State: q.State,
			Result: snapshot + ":history.question." + q.ID}
		if article, ok := articles[q.ArticleID]; ok {
			line.Article, line.Title = &article, &article.Title
		}
		if title, ok := gaps[q.GapID]; ok {
			line.Title = &title
		}
		asked = append(asked, line)
	}
	return asked, nil
}

// historyMeasuredDays is the days the measured lines cover.
const historyMeasuredDays = 30

// ReadHistoryMeasured counts the last 30 days: the drafts sent nearly unchanged and the replies AI sent
// from the current results, and the requests a help center article avoided, live. A draft still takes
// half a reply, a person reads it; the other two take none.
func ReadHistoryMeasured(ctx context.Context, tx pgx.Tx, workspaceID string, now time.Time, minutes *float64) (*HistoryMeasuredSet, error) {
	var timezone string
	if err := tx.QueryRow(ctx, `SELECT timezone FROM workspaces WHERE id=$1`, workspaceID).Scan(&timezone); err != nil {
		return nil, fmt.Errorf("read the workspace timezone: %w", err)
	}
	from, to := Period(now, Location(timezone), historyMeasuredDays)
	var snapshot string
	err := tx.QueryRow(ctx, `SELECT id::text FROM results_snapshots WHERE workspace_id=$1 AND kind='current' ORDER BY computed_at DESC, id LIMIT 1`,
		workspaceID).Scan(&snapshot)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("read the current results: %w", err)
	}
	set := &HistoryMeasuredSet{RequestsAvoided: HistoryAvoided{From: from.UTC(), To: to.UTC()}}
	line := func(metric string, out *HistoryMeasuredLine) error {
		if snapshot == "" {
			return nil
		}
		out.Result = snapshot + ":30d." + metric
		return tx.QueryRow(ctx, `SELECT count(*) FROM results_members WHERE workspace_id=$1 AND snapshot_id=$2 AND metric=$3`,
			workspaceID, snapshot, "30d."+metric).Scan(&out.Count)
	}
	if err := line(MetricAISentUnchanged, &set.DraftsSentUnchanged); err != nil {
		return nil, fmt.Errorf("count the drafts sent: %w", err)
	}
	if err := line(MetricAIAutoSent, &set.AutoAnswered); err != nil {
		return nil, fmt.Errorf("count the replies AI sent: %w", err)
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM kb_requests_avoided WHERE workspace_id=$1 AND created_at>=$2 AND created_at<$3`,
		workspaceID, from, to).Scan(&set.RequestsAvoided.Count); err != nil {
		return nil, fmt.Errorf("count the requests avoided: %w", err)
	}
	if minutes == nil {
		return set, nil
	}
	sum := 0.0
	hours := func(count int, share float64) *float64 {
		value := roundTenth(float64(count) * *minutes * share / 60)
		sum += value
		return &value
	}
	set.DraftsSentUnchanged.Hours = hours(set.DraftsSentUnchanged.Count, 0.5)
	set.AutoAnswered.Hours = hours(set.AutoAnswered.Count, 1)
	set.RequestsAvoided.Hours = hours(set.RequestsAvoided.Count, 1)
	sum = roundTenth(sum)
	set.Hours = &sum
	return set, nil
}
