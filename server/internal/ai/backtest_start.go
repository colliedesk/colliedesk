package ai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/autoanswer"
	"github.com/colliedesk/colliedesk/server/internal/domain"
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

// usdFine is a cost a draft as the report's comparison writes it (usdFine in backtest-entry-messages.ts):
// to the hundredth of a cent, so two models that differ never read the same, and below that "<$0.0001".
func usdFine(micro int64) string {
	if micro > 0 && micro < 50 {
		return "<$0.0001"
	}
	if micro > 0 && micro < 10_000 {
		return fmt.Sprintf("$%.4f", float64(micro)/1e6)
	}
	return usdText(micro)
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
	// Purpose is the run's (BacktestInput.Purpose); SkippedChecked how many conversations a check of the
	// workspace leaves out because an earlier check that did not pass replayed them.
	Purpose        string `json:"purpose"`
	SkippedChecked int    `json:"skipped_checked"`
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
	// Sorting is the run's sorting pass (what came in), before its replays; nil for a run again, which
	// shows the earlier run's.
	Sorting *BacktestSortEstimate `json:"sorting"`
	// PerModel is each draft model's drafts and their cost; Judge grades every model's drafts.
	PerModel []BacktestEstimateModel `json:"per_model"`
	// AllowanceShort is set when the allowance left cannot pay for a sample worth scoring: nothing runs.
	AllowanceShort   *BacktestAllowanceShort `json:"allowance_short"`
	SampleOf         *BacktestSampleOf       `json:"sample_of"`
	Calls            int                     `json:"calls"`
	EstimateMicroUSD *int64                  `json:"estimate_micro_usd"`
	Recipients       []BacktestRecipient     `json:"recipients"`
	Allowance        *BacktestAllowance      `json:"allowance"`
	Minutes          int                     `json:"minutes"`
	Draft            BacktestEstimateModel   `json:"draft"`
	Judge            BacktestEstimateModel   `json:"judge"`
	// ProcedureSourcesLeftOut is how many conversations a trial leaves out because one of the
	// procedures it tries was written from them.
	ProcedureSourcesLeftOut int `json:"procedure_sources_left_out"`
	effort                  string
	priced                  bool
	models                  []BacktestModel
	draftCosts              []*int64
	judgeCost               *int64
	source                  *backtestSource
	// skipped are the runs whose conversations a check of the workspace leaves out (gateSkipped).
	skipped []string
	// procedures are those the run would use.
	procedures []BacktestProcedure
}

// BacktestSampleOf is the earlier run a run again replays: Kept of its SampleSize conversations are left.
type BacktestSampleOf struct {
	ID         string    `json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	SampleSize int       `json:"sample_size"`
	Kept       int       `json:"kept"`
	Knowledge  string    `json:"knowledge"`
}

// BacktestMaxModels is the most draft models one comparison runs.
const BacktestMaxModels = 3

// backtestSource is the earlier run a run again replays.
type backtestSource struct {
	id, knowledge        string
	createdAt            time.Time
	sampleSize, kept     int
	considered, eligible int
	judge                BacktestModel
	sortingRunID         *string
}

// backtestModels finds the draft models (the reply drafts feature's unless drafts names others; the
// feature need not be on: confirming a run is its own consent) and the judge (the feature's model unless
// judge names another, the same for every model of a comparison).
func (s *Service) backtestModels(ctx context.Context, tx pgx.Tx, workspaceID string, drafts []BacktestModelInput, judge *BacktestModelInput) (models []BacktestModel,
	grader BacktestModel, effort string, err error) {
	slots, err := s.readSlots(ctx, tx, workspaceID, false)
	if err != nil {
		return nil, grader, "", err
	}
	row, found := slots[SlotDraft]
	if !found || row.source() == SourceNone || row.model == nil {
		var providers int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM ai_providers WHERE workspace_id=$1`, workspaceID).Scan(&providers); err != nil {
			return nil, grader, "", err
		}
		if providers == 0 && (s.config.Server == nil || s.config.ServerOff) {
			return nil, grader, "", ErrBacktestNoProvider
		}
		return nil, grader, "", ErrFeatureOff
	}
	if row.usesServer && (s.config.Server == nil || s.config.ServerOff) {
		return nil, grader, "", ErrFeatureOff
	}
	feature, err := s.backtestModel(ctx, tx, workspaceID, row.source(), row.providerID, *row.model, "")
	if err != nil {
		if errors.Is(err, ErrNoServerProvider) {
			err = ErrFeatureOff
		}
		return nil, grader, "", err
	}
	if len(drafts) > BacktestMaxModels {
		return nil, grader, "", invalid("A comparison drafts with 1 to %d models.", BacktestMaxModels)
	}
	if len(drafts) == 0 {
		models = []BacktestModel{feature}
	}
	for i, draft := range drafts {
		var id *string
		if draft.ProviderID != "" {
			id = &draft.ProviderID
		}
		model, err := s.backtestModel(ctx, tx, workspaceID, draft.Source, id, strings.TrimSpace(draft.Model), fmt.Sprintf("drafts[%d]", i))
		if err != nil {
			return nil, grader, "", err
		}
		for _, earlier := range models {
			if sameBacktestModel(earlier, model) {
				return nil, grader, "", invalid("The model %s of %s is in drafts twice; compare different models.", model.Model, model.ProviderLabel)
			}
		}
		models = append(models, model)
	}
	grader = feature
	if judge != nil {
		var id *string
		if judge.ProviderID != "" {
			id = &judge.ProviderID
		}
		if grader, err = s.backtestModel(ctx, tx, workspaceID, judge.Source, id, strings.TrimSpace(judge.Model), "judge"); err != nil {
			return nil, grader, "", err
		}
	}
	return models, grader, row.effort, nil
}

// loadBacktestSource reads the earlier run a run again replays; it must have ended and replayed some.
// A run of another workspace is not found, as one that never existed.
func loadBacktestSource(ctx context.Context, tx pgx.Tx, workspaceID, id string) (*backtestSource, error) {
	if !isUUID(id) {
		return nil, ErrBacktestNotFound
	}
	source := &backtestSource{id: id}
	var state, purpose string
	var judgeProvider *string
	var sortSize *int
	err := tx.QueryRow(ctx, `SELECT r.state, r.knowledge, r.created_at, r.sample_size, r.considered, r.eligible, r.judge_source, r.judge_provider_id::text,
			r.judge_provider_label, r.judge_model, r.sort_size, r.sorting_run_id::text, r.purpose,
			(SELECT count(*) FROM ai_backtest_rows b WHERE b.workspace_id=r.workspace_id AND b.run_id=r.id)
		FROM ai_backtest_runs r WHERE r.workspace_id=$1 AND r.id=$2`, workspaceID, id).Scan(&state, &source.knowledge, &source.createdAt, &source.sampleSize,
		&source.considered, &source.eligible, &source.judge.Source, &judgeProvider, &source.judge.ProviderLabel, &source.judge.Model, &sortSize,
		&source.sortingRunID, &purpose, &source.kept)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrBacktestNotFound
	}
	if err != nil {
		return nil, err
	}
	if purpose == BacktestPurposeProcedures {
		return nil, invalid("That run tried procedures, so there is nothing to run again; start a new backtest or a new trial instead.")
	}
	if state == TaskQueued || state == TaskRunning || state == BacktestWaiting {
		return nil, invalid("That backtest has not ended yet; run again once it did.")
	}
	if source.sampleSize == 0 {
		return nil, invalid("That backtest replayed no conversation (too few agent replies), so there is nothing to run again; start a new backtest instead.")
	}
	if source.judge.Source == SourceProvider && judgeProvider == nil {
		return nil, invalid("The provider that scored that backtest was removed, so a run again could not score the same way; start a new backtest instead.")
	}
	source.judge.ProviderID = judgeProvider
	// The sorting a run again shows: the earlier run's own, or the one it showed.
	if sortSize != nil {
		source.sortingRunID = &source.id
	}
	source.createdAt = source.createdAt.UTC()
	return source, nil
}

func (s *Service) estimateBacktest(ctx context.Context, tx pgx.Tx, workspaceID string, input BacktestInput) (BacktestEstimate, error) {
	estimate := BacktestEstimate{Knowledge: input.Knowledge, RequestedSize: input.SampleSize, MinReplies: BacktestMinReplies, Recipients: []BacktestRecipient{},
		PerModel: []BacktestEstimateModel{}, Purpose: input.Purpose}
	switch estimate.Purpose {
	case "":
		estimate.Purpose = BacktestPurposeBacktest
	case BacktestPurposeBacktest:
	case BacktestPurposeGate:
		// The drafts' own judge grades it, against the reply the team sent: a lenient judge of a person's choosing
		// would open AI sending by itself on weak proof.
		if input.SampleOf != "" || len(input.Drafts) > 0 || input.Judge != nil || input.SampleSize != 0 ||
			(input.Knowledge != "" && input.Knowledge != BacktestAsOfReply) {
			return estimate, invalid("A check for auto-answer replays %d past conversations as of each reply, with the model drafts use, graded by "+
				"the drafts' own judge: leave sample_size, knowledge, judge, drafts and sample_of out.", autoanswer.ReplayGateSampleSize)
		}
		estimate.Knowledge, estimate.RequestedSize = BacktestAsOfReply, autoanswer.ReplayGateSampleSize
	case BacktestPurposeProcedures:
		if input.SampleOf != "" || len(input.Drafts) > 0 {
			return estimate, invalid("A trial of procedures replays the newest conversations with the model drafts use: leave drafts and sample_of out.")
		}
	default:
		return estimate, invalid("purpose is backtest, auto_answer_gate to check the workspace for AI sending replies by itself, or procedures to try procedures.")
	}
	if len(input.Procedures) > 0 && estimate.Purpose != BacktestPurposeProcedures {
		return estimate, invalid("procedures goes with purpose procedures.")
	}
	trial := estimate.Purpose == BacktestPurposeProcedures
	var err error
	if estimate.procedures, err = backtestProcedures(ctx, tx, workspaceID, estimate.Purpose, input.Procedures); err != nil {
		return estimate, err
	}
	if input.SampleOf != "" {
		source, err := loadBacktestSource(ctx, tx, workspaceID, input.SampleOf)
		if err != nil {
			return estimate, err
		}
		if input.SampleSize != 0 || input.Judge != nil {
			return estimate, invalid("A run again replays the earlier run's conversations with its judge: leave sample_size and judge out.")
		}
		estimate.source = source
		estimate.SampleOf = &BacktestSampleOf{ID: source.id, CreatedAt: source.createdAt, SampleSize: source.sampleSize, Kept: source.kept, Knowledge: source.knowledge}
		if estimate.Knowledge == "" {
			// Today's articles: the articles as they were would leave out the very edits a run again is for.
			estimate.Knowledge = BacktestCurrent
		}
	}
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
	models, grader, effort, err := s.backtestModels(ctx, tx, workspaceID, input.Drafts, input.Judge)
	if err != nil {
		return estimate, err
	}
	estimate.models, estimate.effort = models, effort
	if source := estimate.source; source != nil {
		grader = source.judge
		estimate.RequestedSize, estimate.Resolved, estimate.Available = source.sampleSize, source.considered, source.kept
		estimate.EnoughReplies = source.kept > 0
		estimate.SampleSize = source.kept
	} else {
		// A trial of procedures sorts nothing: it is about the procedures, not about what came in.
		sorting := BacktestSortEstimate{}
		if !trial {
			estimate.Sorting = &sorting
		}
		skipped, err := gateSkipped(ctx, tx, workspaceID, estimate.Purpose)
		if err != nil {
			return estimate, err
		}
		estimate.skipped = skipped
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM conversations WHERE workspace_id=$1 AND status IN ('resolved','closed')),
				(SELECT count(*) FROM (`+backtestCandidates+`) x), (SELECT count(*) FROM (`+backtestSortable+`) y),
				(SELECT count(*) FROM (`+backtestCandidates+` AND `+autoanswer.ReplaySkippedSQL("$2::uuid[]")+`) z)`,
			workspaceID, skipped).
			Scan(&estimate.Resolved, &estimate.Available, &sorting.Considered, &estimate.SkippedChecked); err != nil {
			return estimate, err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM (`+candidatesFor(estimate.Purpose, "$2")+`) x`,
			append([]any{workspaceID}, candidateArgs(estimate.Purpose, skipped, estimate.procedures)...)...).Scan(&estimate.Available); err != nil {
			return estimate, err
		}
		if trial {
			// What the trial leaves out: the candidates its procedures were written from.
			var candidates int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM (`+backtestCandidates+`) x`, workspaceID).Scan(&candidates); err != nil {
				return estimate, err
			}
			estimate.ProcedureSourcesLeftOut = candidates - estimate.Available
		}
		estimate.EnoughReplies = estimate.Available >= BacktestMinReplies
		estimate.SampleSize = min(estimate.RequestedSize, estimate.Available)
		if !estimate.EnoughReplies {
			estimate.SampleSize = 0
			if len(models) > 1 {
				// No model would draft anything: a comparison would compare nothing.
				return estimate, invalid("Comparing models needs at least %d resolved conversations with an agent reply to replay; this workspace has %d. "+
					"Leave drafts out to sort the inbox instead.", BacktestMinReplies, estimate.Available)
			}
		}
		// The sorting reads as many of the latest conversations as the run replays (200 by default).
		sorting.SortSize = min(estimate.RequestedSize, sorting.Considered)
	}
	estimate.Judge.BacktestModel = grader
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
	k := int64(len(models))
	// A replayed conversation costs a draft per model and a grade per draft.
	var perRow int64
	estimate.judgeCost = price(grader, typicalJudgeInput, typicalJudgeOutput)
	if estimate.judgeCost != nil {
		perRow += *estimate.judgeCost * k
		estimate.priced = true
	}
	// With procedures, a call on the draft model chooses one before each draft. The estimate counts
	// every conversation as drafted: the most it can cost.
	picks := len(estimate.procedures) > 0
	for _, model := range models {
		cost := price(model, typicalDraftInput, typicalDraftOutput)
		if cost != nil && picks {
			*cost += *price(model, typicalPickInput, typicalPickOutput)
		}
		estimate.draftCosts = append(estimate.draftCosts, cost)
		if cost != nil {
			perRow += *cost
			estimate.priced = true
		}
	}
	var sortEach *int64
	if estimate.Sorting != nil {
		sortEach = price(models[0], typicalSortInput, typicalSortOutput)
		estimate.priced = estimate.priced || sortEach != nil
	}
	if estimate.priced {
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
			sorts, sortCost := 0, deref64(sortEach)
			if estimate.Sorting != nil {
				sorts = estimate.Sorting.SortSize
			}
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
	n, sorts := estimate.SampleSize, 0
	var total int64
	if estimate.Sorting != nil {
		sorts = estimate.Sorting.SortSize
		estimate.Sorting.Calls, estimate.Sorting.MicroUSD = sorts, times(sortEach, sorts)
		total += deref64(estimate.Sorting.MicroUSD)
	}
	for i, model := range models {
		entry := BacktestEstimateModel{BacktestModel: model, Calls: n, MicroUSD: times(estimate.draftCosts[i], n)}
		total += deref64(entry.MicroUSD)
		estimate.PerModel = append(estimate.PerModel, entry)
	}
	estimate.Draft = estimate.PerModel[0]
	estimate.Judge.Calls = n * len(models)
	estimate.Judge.MicroUSD = times(estimate.judgeCost, estimate.Judge.Calls)
	total += deref64(estimate.Judge.MicroUSD)
	pickCalls := 0
	if picks {
		pickCalls = n
	}
	estimate.Calls = (n+pickCalls)*len(models) + estimate.Judge.Calls + sorts
	estimate.Minutes = int(math.Ceil(float64(n*len(models)*backtestSecondsPerRow+sorts*backtestSecondsPerSort) / 60))
	if estimate.priced {
		estimate.EstimateMicroUSD = &total
	}
	// Every provider the sample goes to, once: the first draft model also sorts, the judge reads the
	// agents' real replies.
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
	for i, model := range models {
		calls, cost := n+pickCalls, times(estimate.draftCosts[i], n)
		if i == 0 && sorts > 0 {
			calls += sorts
			if estimate.Sorting.MicroUSD != nil {
				sum := deref64(cost) + *estimate.Sorting.MicroUSD
				cost = &sum
			}
		}
		add(model, "draft", calls, cost)
	}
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

// liveBacktest is the workspace's queued or running run (never a model waiting for it), nil when there is
// none; a model left waiting alone still blocks a start, named by its own id.
func liveBacktest(ctx context.Context, tx pgx.Tx, workspaceID string) (*BacktestRunningError, error) {
	var live BacktestRunningError
	err := tx.QueryRow(ctx, `SELECT id::text, draft_model FROM ai_backtest_runs WHERE workspace_id=$1 AND state IN ('queued','running','waiting')
		ORDER BY state='waiting', group_position LIMIT 1`, workspaceID).Scan(&live.RunID, &live.Model)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &live, err
}

// StartBacktest starts a run, or a comparison of runs, when confirm is the estimate the person saw (nil
// when it had no price): the confirmation is the consent to send the sample to the providers it names,
// kept in the AI settings history. trigger is manual or import. The first run sorts the latest
// conversations, then replays; with fewer replayable conversations than BacktestMinReplies it replays none
// and ends not_enough_replies once it sorted. The other models of a comparison wait and replay the same
// conversations, as of the same replies, one after another. A run again replays an earlier run's.
func (s *Service) StartBacktest(ctx context.Context, workspaceID string, actor Actor, input BacktestInput, trigger string, confirm *int64) (BacktestRun, error) {
	var first string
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
		if estimate.Purpose == BacktestPurposeProcedures && !estimate.EnoughReplies {
			return invalid("A trial of procedures needs at least %d resolved conversations with an agent reply; this workspace has %d. "+
				"Make the procedure live and read its drafts instead.", BacktestMinReplies, estimate.Available)
		}
		if (confirm == nil) != (estimate.EstimateMicroUSD == nil) || (confirm != nil && *confirm != *estimate.EstimateMicroUSD) {
			return &BacktestEstimateChanged{Estimate: estimate}
		}
		if estimate.AllowanceShort != nil {
			return estimate.AllowanceShort
		}
		if estimate.source != nil && estimate.SampleSize == 0 {
			return invalid("None of that backtest's conversations are left to replay; start a new backtest instead.")
		}
		types, err := backtestTypes(ctx, tx, workspaceID)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&first); err != nil {
			return err
		}
		var sampleOf, sortingRun *string
		var sortSize, sortConsidered, spam any
		if source := estimate.source; source != nil {
			sampleOf, sortingRun = &source.id, source.sortingRunID
		} else if estimate.Sorting != nil {
			sortSize, sortConsidered, spam = estimate.Sorting.SortSize, estimate.Sorting.Considered, 0
		}
		judge := estimate.Judge.BacktestModel
		runIDs := []string{}
		for i, model := range estimate.models {
			id, state, finished := first, TaskQueued, (*time.Time)(nil)
			if i > 0 {
				if err := tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&id); err != nil {
					return err
				}
				state, sortSize, sortConsidered, spam = BacktestWaiting, nil, nil, nil
				if estimate.source == nil {
					sortingRun = &first
				}
			} else if !estimate.EnoughReplies && estimate.Sorting != nil && estimate.Sorting.SortSize == 0 {
				// Too few replies and nothing to sort: it ends at once.
				state, finished = BacktestNotEnoughReplies, &now
			}
			// The run's share of the estimate: its drafts and their grades, and the sorting for the first.
			var share *int64
			if estimate.priced {
				cost := (deref64(estimate.draftCosts[i]) + deref64(estimate.judgeCost)) * int64(estimate.SampleSize)
				if i == 0 && estimate.Sorting != nil {
					cost += deref64(estimate.Sorting.MicroUSD)
				}
				share = &cost
			}
			var code any
			if state == BacktestNotEnoughReplies {
				code = BacktestNotEnoughReplies
			}
			if _, err := tx.Exec(ctx, `INSERT INTO ai_backtest_runs(id,workspace_id,group_id,group_position,sample_of_run_id,sorting_run_id,state,error_code,
					trigger,knowledge,requested_size,sample_size,considered,eligible,draft_source,draft_provider_id,draft_provider_label,draft_model,draft_effort,
					judge_source,judge_provider_id,judge_provider_label,judge_model,grader_version,estimate_micro_usd,requested_by_agent_id,requested_by_token_id,
					created_at,finished_at,sort_size,sort_considered,sort_marked_spam,sort_types,purpose,procedures,procedure_sources_left_out)
				VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34,$35,$36)`,
				id, workspaceID, first, i+1, sampleOf, sortingRun, state, code, trigger, estimate.Knowledge, estimate.RequestedSize, estimate.SampleSize,
				estimate.Resolved, estimate.Available, model.Source, model.ProviderID, model.ProviderLabel, model.Model, estimate.effort,
				judge.Source, judge.ProviderID, judge.ProviderLabel, judge.Model, BacktestGraderVersion, share, nullable(actor.AgentID), nullable(actor.TokenID),
				now, finished, sortSize, sortConsidered, spam, types, estimate.Purpose, estimate.procedures, estimate.ProcedureSourcesLeftOut); err != nil {
				return err
			}
			runIDs = append(runIDs, id)
			switch {
			case i > 0:
				// Every later model replays the first run's conversations as of the same replies.
				_, err = tx.Exec(ctx, `INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at)
					SELECT workspace_id,$2,conversation_id,position,reply_message_id,replay_at FROM ai_backtest_rows WHERE workspace_id=$1 AND run_id=$3`,
					workspaceID, id, first)
			case estimate.source != nil:
				// As many as were confirmed (the allowance may have cut them), the earlier run's first.
				_, err = tx.Exec(ctx, `INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at)
					SELECT workspace_id,$2,conversation_id,position,reply_message_id,replay_at FROM ai_backtest_rows WHERE workspace_id=$1 AND run_id=$3
					ORDER BY position LIMIT $4`, workspaceID, id, estimate.source.id, estimate.SampleSize)
			default:
				if estimate.Sorting != nil {
					err = startBacktestSorting(ctx, tx, workspaceID, id, estimate.Sorting.SortSize)
				}
				if err == nil {
					_, err = tx.Exec(ctx, `INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at)
						SELECT $1,$2,x.id,row_number() OVER (ORDER BY x.replay_at DESC, x.id),x.reply_id,x.replay_at
						FROM (`+candidatesFor(estimate.Purpose, "$4")+` ORDER BY r.created_at DESC, c.id LIMIT $3) x`,
						append([]any{workspaceID, id, estimate.SampleSize}, candidateArgs(estimate.Purpose, estimate.skipped, estimate.procedures)...)...)
				}
			}
			if err != nil {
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
		}
		recipients := []string{}
		for _, recipient := range estimate.Recipients {
			recipients = append(recipients, recipient.ProviderLabel+" ("+recipient.Model+")")
		}
		var sortSizeDetail any
		if estimate.Sorting != nil {
			sortSizeDetail = estimate.Sorting.SortSize
		}
		draft := estimate.Draft.BacktestModel
		if err := addEvent(ctx, tx, workspaceID, "backtest_confirmed", actor, deref(draft.ProviderID), draft.ProviderLabel, "", map[string]any{
			"run_id": first, "run_ids": runIDs, "trigger": trigger, "sample_size": estimate.SampleSize, "sort_size": sortSizeDetail,
			"sample_of": nullable(input.SampleOf), "knowledge": estimate.Knowledge, "estimate_micro_usd": estimate.EstimateMicroUSD, "draft": draft,
			"drafts": estimate.models, "judge": judge, "recipients": recipients}, now); err != nil {
			return err
		}
		var firstState string
		if err := tx.QueryRow(ctx, `SELECT state FROM ai_backtest_runs WHERE workspace_id=$1 AND id=$2`, workspaceID, first).Scan(&firstState); err != nil {
			return err
		}
		if firstState != TaskQueued {
			// The first ended at once: the next model, if any, starts now.
			return s.startWaitingAfter(ctx, tx, workspaceID, first)
		}
		return s.advanceBacktest(ctx, tx, workspaceID, first)
	})
	if err != nil {
		return BacktestRun{}, err
	}
	return s.BacktestRunByID(ctx, workspaceID, first)
}

// startWaitingAfter starts the next model waiting in runID's comparison, when runID ended by itself.
func (s *Service) startWaitingAfter(ctx context.Context, tx pgx.Tx, workspaceID, runID string) error {
	var next string
	err := tx.QueryRow(ctx, `UPDATE ai_backtest_runs SET state='queued' WHERE workspace_id=$1 AND id=(
			SELECT w.id FROM ai_backtest_runs w JOIN ai_backtest_runs r ON r.workspace_id=w.workspace_id AND r.group_id=w.group_id
			WHERE r.workspace_id=$1 AND r.id=$2 AND w.state='waiting' ORDER BY w.group_position LIMIT 1)
		RETURNING id::text`, workspaceID, runID).Scan(&next)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.advanceBacktest(ctx, tx, workspaceID, next)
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
				(SELECT min(`+domain.ImportDoneAtSQL("j")+`) FROM import_jobs j WHERE j.workspace_id=$1 AND `+domain.ImportDoneSQL("j")+`)`, workspaceID).Scan(&any, &finished); err != nil {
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

// candidatesFor are the conversations a run of purpose can replay: a check of the workspace for
// auto-answer leaves out those an earlier check that did not pass replayed (#281 Q22), so it never repeats
// the same answers; a trial of procedures leaves out those they were written from (#825 Q9), which would
// score them higher than they are; a backtest takes the newest, as always.
// ids is the parameter holding candidateArgs.
func candidatesFor(purpose, ids string) string {
	switch purpose {
	case BacktestPurposeGate:
		return backtestCandidates + ` AND NOT ` + autoanswer.ReplaySkippedSQL(ids+"::uuid[]")
	case BacktestPurposeProcedures:
		return backtestCandidates + ` AND NOT EXISTS (SELECT 1 FROM ai_procedure_sources s WHERE s.workspace_id=$1 AND s.conversation_id=c.id
			AND s.procedure_id=ANY(` + ids + `::uuid[]))`
	}
	return backtestCandidates
}

// candidateArgs is the parameter candidatesFor reads for purpose: the skipped runs of a check, the
// procedures of a trial, none for a backtest.
func candidateArgs(purpose string, skipped []string, procedures []BacktestProcedure) []any {
	switch purpose {
	case BacktestPurposeGate:
		return []any{skipped}
	case BacktestPurposeProcedures:
		ids := []string{}
		for _, p := range procedures {
			ids = append(ids, p.ID)
		}
		return []any{ids}
	}
	return nil
}

// backtestProcedures are the procedures a run of purpose uses: for a trial the newest version of each
// one asked for (all that are not in the trash when none is), for a backtest the live ones, so it
// measures the drafts people get, and none for a check for auto-answer: AI never sends a draft written
// under a procedure.
func backtestProcedures(ctx context.Context, tx pgx.Tx, workspaceID, purpose string, ids []string) ([]BacktestProcedure, error) {
	if purpose == BacktestPurposeGate {
		return []BacktestProcedure{}, nil
	}
	trial := purpose == BacktestPurposeProcedures
	wanted := []string{}
	for _, id := range ids {
		if !isUUID(id) {
			return nil, ErrProcedureNotFound
		}
		if id = strings.ToLower(id); !slices.Contains(wanted, id) {
			wanted = append(wanted, id)
		}
	}
	rows, err := tx.Query(ctx, `SELECT p.id::text,v.name,v.version FROM ai_procedures p
		JOIN ai_procedure_versions v ON v.workspace_id=p.workspace_id AND v.procedure_id=p.id
			AND v.version=CASE WHEN $2::boolean THEN p.version ELSE p.live_version END
		WHERE p.workspace_id=$1 AND p.deleted_at IS NULL AND (cardinality($3::uuid[])=0 OR p.id=ANY($3::uuid[]))
		ORDER BY lower(v.name),p.id`, workspaceID, trial, wanted)
	if err != nil {
		return nil, err
	}
	procedures, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (BacktestProcedure, error) {
		var p BacktestProcedure
		return p, row.Scan(&p.ID, &p.Name, &p.Version)
	})
	if err != nil {
		return nil, err
	}
	if len(wanted) > 0 && len(procedures) != len(wanted) {
		return nil, ErrProcedureNotFound
	}
	if trial && len(procedures) == 0 {
		return nil, invalid("No procedure to try: write one first (POST /api/v1/ai/procedures).")
	}
	if procedures == nil {
		procedures = []BacktestProcedure{}
	}
	return procedures, nil
}

// gateSkipped are the runs whose conversations a run of purpose leaves out: for a check of the workspace,
// the earlier checks that did not pass; none for a backtest.
func gateSkipped(ctx context.Context, tx pgx.Tx, workspaceID, purpose string) ([]string, error) {
	skipped := []string{}
	if purpose != BacktestPurposeGate {
		return skipped, nil
	}
	err := tx.QueryRow(ctx, autoanswer.ReplayGateFailedIDsSQL, workspaceID).Scan(&skipped)
	return skipped, err
}
