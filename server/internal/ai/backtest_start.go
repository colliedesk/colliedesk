package ai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Starting a backtest: what it would cost (the estimate) and the confirmed start. A run drafts with the
// reply drafts feature's provider and model and is graded by the same model unless the person picks a
// judge.

// BacktestRecipient is one provider a run sends data to, and what it would cost there (nil when the
// provider bills the workspace and no price is known).
type BacktestRecipient struct {
	Role          string `json:"role"`
	Source        string `json:"source"`
	ProviderLabel string `json:"provider_label"`
	Model         string `json:"model"`
	Calls         int    `json:"calls"`
	MicroUSD      *int64 `json:"micro_usd"`
	providerID    string
}

// BacktestAllowance is what is left of the month's included AI when the server's provider pays.
type BacktestAllowance struct {
	LeftMicroUSD  int64 `json:"left_micro_usd"`
	LimitMicroUSD int64 `json:"limit_micro_usd"`
}

// BacktestAllowanceShort says the month's allowance left cannot pay for the Replays a score needs: a
// run is refused (402 ai_allowance_reached).
type BacktestAllowanceShort struct {
	NeededMicroUSD int64 `json:"needed_micro_usd"`
	LeftMicroUSD   int64 `json:"left_micro_usd"`
	Replays        int   `json:"replays"`
}

func (e *BacktestAllowanceShort) Error() string {
	if e.Replays == 0 {
		return fmt.Sprintf("this month's included AI left (%s) cannot pay for sorting your inbox (about %s for one conversation), and there are too few "+
			"agent replies to replay; add your own provider in Settings → Built-in AI, or wait for next month", usdText(e.LeftMicroUSD), usdText(e.NeededMicroUSD))
	}
	return fmt.Sprintf("this month's included AI left (%s) pays for fewer than the %d replays a backtest needs (about %s); "+
		"add your own provider in Settings → Built-in AI, or wait for next month", usdText(e.LeftMicroUSD), e.Replays, usdText(e.NeededMicroUSD))
}

// Unwrap makes a short allowance an ErrAllowanceReached.
func (e *BacktestAllowanceShort) Unwrap() error { return ErrAllowanceReached }

// usdText is a cost in dollars as the report writes it (usd in backtest-entry-messages.ts): a cent's
// fraction to the tenth of a cent, and below that "<$0.001", so a cost above nothing never reads zero.
func usdText(micro int64) string {
	if micro > 0 && micro < 500 {
		return "<$0.001"
	}
	if micro > 0 && micro < 10_000 {
		return fmt.Sprintf("$%.3f", float64(micro)/1e6)
	}
	return fmt.Sprintf("$%.2f", float64(micro)/1e6)
}

// BacktestEstimateModel is a model of an estimate with its calls and their cost (nil: not priced).
type BacktestEstimateModel struct {
	BacktestModel
	Calls    int    `json:"calls"`
	MicroUSD *int64 `json:"micro_usd"`
}

// BacktestSortEstimate is the sorting pass of a run: SortSize conversations of the latest Considered,
// one call each on the draft model; CappedTo when the allowance left pays for fewer.
type BacktestSortEstimate struct {
	SortSize   int    `json:"sort_size"`
	Considered int    `json:"considered"`
	CappedTo   *int   `json:"capped_to"`
	Calls      int    `json:"calls"`
	MicroUSD   *int64 `json:"micro_usd"`
}

// BacktestEstimate is what a run would do and cost, shown before it is confirmed.
type BacktestEstimate struct {
	Knowledge string `json:"knowledge"`
	// RequestedSize is what was asked; SampleSize what would run: at most Available, and CappedTo when
	// the allowance left pays for fewer.
	RequestedSize int  `json:"requested_size"`
	SampleSize    int  `json:"sample_size"`
	Available     int  `json:"available"`
	Resolved      int  `json:"resolved"`
	CappedTo      *int `json:"capped_to"`
	// EnoughReplies is false when fewer than MinReplies conversations can be replayed: a run replays
	// none (SampleSize 0), sorts the inbox and ends not_enough_replies.
	EnoughReplies bool `json:"enough_replies"`
	MinReplies    int  `json:"min_replies"`
	// Sorting is the run's sorting pass (what came in), before its replays.
	Sorting *BacktestSortEstimate `json:"sorting"`
	// AllowanceShort is set when the allowance left cannot pay for a sample worth scoring: nothing runs.
	AllowanceShort   *BacktestAllowanceShort `json:"allowance_short"`
	Calls            int                     `json:"calls"`
	EstimateMicroUSD *int64                  `json:"estimate_micro_usd"`
	Recipients       []BacktestRecipient     `json:"recipients"`
	Allowance        *BacktestAllowance      `json:"allowance"`
	Minutes          int                     `json:"minutes"`
	Draft            BacktestEstimateModel   `json:"draft"`
	Judge            BacktestEstimateModel   `json:"judge"`
	effort           string
}

// backtestModels finds the draft model (the reply drafts feature's; the feature need not be on:
// confirming a run is its own consent) and the judge (the same model unless judge names another).
func (s *Service) backtestModels(ctx context.Context, tx pgx.Tx, workspaceID string, judge *BacktestModelInput) (draft, grader BacktestModel, effort string, err error) {
	slots, err := s.readSlots(ctx, tx, workspaceID, false)
	if err != nil {
		return draft, grader, "", err
	}
	row, found := slots[SlotDraft]
	if !found || row.source() == SourceNone || row.model == nil {
		var providers int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM ai_providers WHERE workspace_id=$1`, workspaceID).Scan(&providers); err != nil {
			return draft, grader, "", err
		}
		if providers == 0 && (s.config.Server == nil || s.config.ServerOff) {
			return draft, grader, "", ErrBacktestNoProvider
		}
		return draft, grader, "", ErrFeatureOff
	}
	if row.usesServer && (s.config.Server == nil || s.config.ServerOff) {
		return draft, grader, "", ErrFeatureOff
	}
	if draft, err = s.backtestModel(ctx, tx, workspaceID, row.source(), row.providerID, *row.model, ""); err != nil {
		if errors.Is(err, ErrNoServerProvider) {
			err = ErrFeatureOff
		}
		return draft, grader, "", err
	}
	grader = draft
	if judge != nil {
		var id *string
		if judge.ProviderID != "" {
			id = &judge.ProviderID
		}
		if grader, err = s.backtestModel(ctx, tx, workspaceID, judge.Source, id, strings.TrimSpace(judge.Model), "judge"); err != nil {
			return draft, grader, "", err
		}
	}
	return draft, grader, row.effort, nil
}

func (s *Service) estimateBacktest(ctx context.Context, tx pgx.Tx, workspaceID string, input BacktestInput) (BacktestEstimate, error) {
	estimate := BacktestEstimate{Knowledge: input.Knowledge, RequestedSize: input.SampleSize, MinReplies: BacktestMinReplies, Recipients: []BacktestRecipient{}}
	if estimate.Knowledge == "" {
		estimate.Knowledge = BacktestAsOfReply
	}
	if estimate.Knowledge != BacktestAsOfReply && estimate.Knowledge != BacktestCurrent {
		return estimate, invalid("knowledge is as_of_reply (the articles as they stood when each reply was sent) or current.")
	}
	if estimate.RequestedSize == 0 {
		estimate.RequestedSize = BacktestDefaultSize
	}
	if estimate.RequestedSize < 1 || estimate.RequestedSize > BacktestMaxSize {
		return estimate, invalid("sample_size is 1 to %d conversations.", BacktestMaxSize)
	}
	draft, grader, effort, err := s.backtestModels(ctx, tx, workspaceID, input.Judge)
	if err != nil {
		return estimate, err
	}
	estimate.Draft.BacktestModel, estimate.Judge.BacktestModel, estimate.effort = draft, grader, effort
	estimate.Sorting = &BacktestSortEstimate{}
	if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM conversations WHERE workspace_id=$1 AND status IN ('resolved','closed')),
			(SELECT count(*) FROM (`+backtestCandidates+`) x), (SELECT count(*) FROM (`+backtestSortable+`) y)`, workspaceID).
		Scan(&estimate.Resolved, &estimate.Available, &estimate.Sorting.Considered); err != nil {
		return estimate, err
	}
	// The sorting reads as many of the latest conversations as the run replays (200 by default).
	estimate.Sorting.SortSize = min(estimate.RequestedSize, estimate.Sorting.Considered)
	estimate.EnoughReplies = estimate.Available >= BacktestMinReplies
	estimate.SampleSize = min(estimate.RequestedSize, estimate.Available)
	if !estimate.EnoughReplies {
		estimate.SampleSize = 0
	}
	var prices map[string]Price
	if s.config.Server != nil {
		prices = s.config.Server.Prices
	}
	price := func(model BacktestModel, input, output int64) *int64 {
		if model.Source != SourceServer || len(prices) == 0 {
			return nil
		}
		cost := estimateMicroUSD(prices, model.Model, input, output)
		return &cost
	}
	draftEach, judgeEach := price(draft, typicalDraftInput, typicalDraftOutput), price(grader, typicalJudgeInput, typicalJudgeOutput)
	sortEach := price(draft, typicalSortInput, typicalSortOutput)
	priced := draftEach != nil || judgeEach != nil || sortEach != nil
	perRow := deref64(draftEach) + deref64(judgeEach)
	if priced {
		left, limit, limited, err := s.allowanceLeft(ctx, tx, workspaceID)
		if err != nil {
			return estimate, err
		}
		if limited {
			left = max(left, 0)
			estimate.Allowance = &BacktestAllowance{LeftMicroUSD: left, LimitMicroUSD: limit}
			// What the allowance pays for, in order (#99 decision Q4): the replays a score needs (at least
			// BacktestMinReplies, or all of a smaller sample), the sorting cut to leave room for them; then
			// more replays; then the rest of the sorting. Short of the first, nothing runs. With too few
			// replies to replay, the floor is one sort.
			sorts, sortCost := estimate.Sorting.SortSize, deref64(sortEach)
			floor := 0
			if estimate.EnoughReplies {
				floor = min(BacktestMinReplies, estimate.SampleSize)
			}
			need := perRow * int64(floor)
			switch {
			case estimate.EnoughReplies && need > left:
				estimate.AllowanceShort = &BacktestAllowanceShort{NeededMicroUSD: need, LeftMicroUSD: left, Replays: floor}
			case !estimate.EnoughReplies && sorts > 0 && sortCost > left:
				estimate.AllowanceShort = &BacktestAllowanceShort{NeededMicroUSD: sortCost, LeftMicroUSD: left}
			default:
				rest := left - need
				if perRow > 0 {
					replays := floor + int(min(int64(estimate.SampleSize-floor), rest/perRow))
					if replays < estimate.SampleSize {
						estimate.SampleSize = replays
						estimate.CappedTo = &replays
					}
					rest -= perRow * int64(replays-floor)
				}
				if sortCost > 0 && int64(sorts) > rest/sortCost {
					capped := int(rest / sortCost)
					estimate.Sorting.SortSize, estimate.Sorting.CappedTo = capped, &capped
				}
			}
		}
	}
	times := func(cost *int64, n int) *int64 {
		if cost == nil {
			return nil
		}
		total := *cost * int64(n)
		return &total
	}
	n, sorts := estimate.SampleSize, estimate.Sorting.SortSize
	estimate.Draft.Calls, estimate.Draft.MicroUSD = n, times(draftEach, n)
	estimate.Judge.Calls, estimate.Judge.MicroUSD = n, times(judgeEach, n)
	estimate.Sorting.Calls, estimate.Sorting.MicroUSD = sorts, times(sortEach, sorts)
	estimate.Calls = 2*n + sorts
	estimate.Minutes = int(math.Ceil(float64(n*backtestSecondsPerRow+sorts*backtestSecondsPerSort) / 60))
	if priced {
		total := deref64(estimate.Draft.MicroUSD) + deref64(estimate.Judge.MicroUSD) + deref64(estimate.Sorting.MicroUSD)
		estimate.EstimateMicroUSD = &total
	}
	// Every provider the sample goes to, once: the judge also reads the agents' real replies.
	add := func(model BacktestModel, role string, calls int, cost *int64) {
		if calls == 0 {
			return
		}
		for i := range estimate.Recipients {
			r := &estimate.Recipients[i]
			if r.Source == model.Source && r.Model == model.Model && r.providerID == deref(model.ProviderID) {
				if r.Role != role {
					r.Role = "draft_and_judge"
				}
				r.Calls += calls
				if cost != nil {
					sum := deref64(r.MicroUSD) + *cost
					r.MicroUSD = &sum
				}
				return
			}
		}
		estimate.Recipients = append(estimate.Recipients, BacktestRecipient{Role: role, Source: model.Source, ProviderLabel: model.ProviderLabel,
			Model: model.Model, Calls: calls, MicroUSD: cost, providerID: deref(model.ProviderID)})
	}
	// The draft model also sorts.
	draftCost := estimate.Draft.MicroUSD
	if estimate.Sorting.MicroUSD != nil {
		sum := deref64(draftCost) + *estimate.Sorting.MicroUSD
		draftCost = &sum
	}
	add(draft, "draft", estimate.Draft.Calls+sorts, draftCost)
	add(grader, "judge", estimate.Judge.Calls, estimate.Judge.MicroUSD)
	return estimate, nil
}

// EstimateBacktest says what a run asked for would replay, send where, and cost. It calls no provider.
func (s *Service) EstimateBacktest(ctx context.Context, workspaceID string, input BacktestInput) (BacktestEstimate, error) {
	var estimate BacktestEstimate
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var err error
		estimate, err = s.estimateBacktest(ctx, tx, workspaceID, input)
		return err
	})
	return estimate, err
}

// liveBacktest is the workspace's queued or running run, nil when there is none.
func liveBacktest(ctx context.Context, tx pgx.Tx, workspaceID string) (*BacktestRunningError, error) {
	var live BacktestRunningError
	err := tx.QueryRow(ctx, `SELECT id::text, draft_model FROM ai_backtest_runs WHERE workspace_id=$1 AND state IN ('queued','running') LIMIT 1`, workspaceID).
		Scan(&live.RunID, &live.Model)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &live, err
}

// StartBacktest starts a run when confirm is the estimate the person saw (nil when it had no price):
// the confirmation is the consent to send the sample to the providers it names, kept in the AI settings
// history. trigger is manual or import. With fewer replayable conversations than BacktestMinReplies it
// replays none and ends not_enough_replies at once.
func (s *Service) StartBacktest(ctx context.Context, workspaceID string, actor Actor, input BacktestInput, trigger string, confirm *int64) (BacktestRun, error) {
	var id string
	now := s.now().UTC()
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		// One start at a time per workspace, so two cannot both find no live run.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "ai-backtest:"+workspaceID); err != nil {
			return err
		}
		if live, err := liveBacktest(ctx, tx, workspaceID); err != nil || live != nil {
			if live != nil {
				return live
			}
			return err
		}
		estimate, err := s.estimateBacktest(ctx, tx, workspaceID, input)
		if err != nil {
			return err
		}
		if (confirm == nil) != (estimate.EstimateMicroUSD == nil) || (confirm != nil && *confirm != *estimate.EstimateMicroUSD) {
			return &BacktestEstimateChanged{Estimate: estimate}
		}
		if estimate.AllowanceShort != nil {
			return estimate.AllowanceShort
		}
		types, err := backtestTypes(ctx, tx, workspaceID)
		if err != nil {
			return err
		}
		// A run with too few replies still sorts the inbox; it ends not_enough_replies once it did (at once
		// when there is nothing to sort).
		state, code, finished := TaskQueued, "", (*time.Time)(nil)
		if !estimate.EnoughReplies && estimate.Sorting.SortSize == 0 {
			state, code, finished = BacktestNotEnoughReplies, BacktestNotEnoughReplies, &now
		}
		draft, judge := estimate.Draft.BacktestModel, estimate.Judge.BacktestModel
		if err := tx.QueryRow(ctx, `INSERT INTO ai_backtest_runs(workspace_id,state,error_code,trigger,knowledge,requested_size,sample_size,considered,eligible,
				draft_source,draft_provider_id,draft_provider_label,draft_model,draft_effort,judge_source,judge_provider_id,judge_provider_label,judge_model,
				grader_version,estimate_micro_usd,requested_by_agent_id,requested_by_token_id,created_at,finished_at,sort_size,sort_considered,sort_marked_spam,
				sort_types)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,0,$27) RETURNING id::text`,
			workspaceID, state, nullable(code), trigger, estimate.Knowledge, estimate.RequestedSize, estimate.SampleSize, estimate.Resolved, estimate.Available,
			draft.Source, draft.ProviderID, draft.ProviderLabel, draft.Model, estimate.effort, judge.Source, judge.ProviderID, judge.ProviderLabel, judge.Model,
			BacktestGraderVersion, estimate.EstimateMicroUSD, nullable(actor.AgentID), nullable(actor.TokenID), now, finished,
			estimate.Sorting.SortSize, estimate.Sorting.Considered, types).Scan(&id); err != nil {
			return err
		}
		if err := startBacktestSorting(ctx, tx, workspaceID, id, estimate.Sorting.SortSize); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at)
			SELECT $1,$2,x.id,row_number() OVER (ORDER BY x.replay_at DESC, x.id),x.reply_id,x.replay_at
			FROM (`+backtestCandidates+` ORDER BY r.created_at DESC, c.id LIMIT $3) x`, workspaceID, id, estimate.SampleSize); err != nil {
			return err
		}
		if estimate.Knowledge == BacktestAsOfReply && estimate.SampleSize > 0 {
			// The published articles edited after the earliest reply replayed: as_of_reply leaves them out of the
			// replays before their edit, and the report says how many.
			if _, err := tx.Exec(ctx, `UPDATE ai_backtest_runs r SET kb_edited_after=(SELECT count(*) FROM kb_articles a
					WHERE a.workspace_id=r.workspace_id AND NOT a.ai_excluded
						AND a.updated_at>(SELECT min(replay_at) FROM ai_backtest_rows b WHERE b.workspace_id=r.workspace_id AND b.run_id=r.id)
						AND EXISTS (SELECT 1 FROM kb_published_articles kv WHERE kv.workspace_id=a.workspace_id AND kv.id=a.id))
				WHERE r.workspace_id=$1 AND r.id=$2`, workspaceID, id); err != nil {
				return err
			}
		}
		recipients := []string{}
		for _, recipient := range estimate.Recipients {
			recipients = append(recipients, recipient.ProviderLabel+" ("+recipient.Model+")")
		}
		if err := addEvent(ctx, tx, workspaceID, "backtest_confirmed", actor, deref(draft.ProviderID), draft.ProviderLabel, "", map[string]any{
			"run_id": id, "trigger": trigger, "sample_size": estimate.SampleSize, "sort_size": estimate.Sorting.SortSize, "knowledge": estimate.Knowledge,
			"estimate_micro_usd": estimate.EstimateMicroUSD, "draft": draft, "judge": judge, "recipients": recipients}, now); err != nil {
			return err
		}
		if state != TaskQueued {
			return nil
		}
		return s.advanceBacktest(ctx, tx, workspaceID, id)
	})
	if err != nil {
		return BacktestRun{}, err
	}
	return s.BacktestRunByID(ctx, workspaceID, id)
}

// BacktestFirstRun says why a workspace with a finished import has no backtest yet (nil when it has one,
// or no finished import): what its report offers instead of a run that started by itself.
type BacktestFirstRun struct {
	Reason           string    `json:"reason"`
	ImportFinishedAt time.Time `json:"import_finished_at"`
}

// The reasons a first backtest did not start after an import.
const (
	FirstRunDraftsOff      = "drafts_off"
	FirstRunOwnKey         = "own_key"
	FirstRunAllowanceShort = "allowance_short"
)

// firstRunReason is why the workspace's first backtest would not start by itself now: reply drafts off
// (nobody agreed to send ticket data), on the workspace's own key (which bills it, so a person confirms
// the cost), or "" when it would start (the server's provider, whose allowance bounds what it spends).
func (s *Service) firstRunReason(ctx context.Context, tx pgx.Tx, workspaceID string) (string, error) {
	slots, err := s.readSlots(ctx, tx, workspaceID, false)
	if err != nil {
		return "", err
	}
	row, found := slots[SlotDraft]
	switch {
	case !found || !s.view(SlotDraft, row, true).Active:
		return FirstRunDraftsOff, nil
	case !row.usesServer:
		return FirstRunOwnKey, nil
	}
	return "", nil
}

// BacktestFirstRunState is BacktestFirstRun for the workspace now.
func (s *Service) BacktestFirstRunState(ctx context.Context, workspaceID string) (*BacktestFirstRun, error) {
	var first *BacktestFirstRun
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var any bool
		var finished *time.Time
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ai_backtest_runs WHERE workspace_id=$1),
				(SELECT min(finished_at) FROM import_jobs WHERE workspace_id=$1 AND kind='import' AND state='finished')`, workspaceID).Scan(&any, &finished); err != nil {
			return err
		}
		if any || finished == nil {
			return nil
		}
		reason, err := s.firstRunReason(ctx, tx, workspaceID)
		if err != nil {
			return err
		}
		if reason == "" {
			// On the server's provider it would have started; what stopped it is the allowance.
			reason = FirstRunAllowanceShort
		}
		first = &BacktestFirstRun{Reason: reason, ImportFinishedAt: finished.UTC()}
		return nil
	})
	return first, err
}

// StartBacktestAfterImport starts the workspace's first backtest by itself once an import's report is
// ready, only while reply drafts are on the server's provider (turning drafts on was the admin's consent
// to send ticket data there, and the allowance bounds what it spends), as agentID (who ran the import)
// so the report's email reaches them. On the workspace's own key, which bills it, nothing starts: the
// report shows the estimate and waits for a person to confirm (#99 Q1b). A workspace that had a run
// already gets none.
func (s *Service) StartBacktestAfterImport(ctx context.Context, workspaceID, agentID string) (bool, error) {
	wanted := false
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var before bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ai_backtest_runs WHERE workspace_id=$1)`, workspaceID).Scan(&before); err != nil || before {
			return err
		}
		reason, err := s.firstRunReason(ctx, tx, workspaceID)
		wanted = err == nil && reason == ""
		return err
	})
	if err != nil || !wanted {
		return false, err
	}
	estimate, err := s.EstimateBacktest(ctx, workspaceID, BacktestInput{})
	if errors.Is(err, ErrFeatureOff) || errors.Is(err, ErrBacktestNoProvider) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = s.StartBacktest(ctx, workspaceID, Actor{AgentID: agentID}, BacktestInput{}, "import", estimate.EstimateMicroUSD)
	var changed *BacktestEstimateChanged
	switch {
	case errors.Is(err, ErrAllowanceReached):
		// The report offers Run, and says why when it is pressed.
		slog.Info("the backtest after an import did not start", "workspace_id", workspaceID, "reason", err.Error())
		return false, nil
	case errors.Is(err, ErrBacktestRunning), errors.As(err, &changed):
		return false, nil
	}
	return err == nil, err
}
