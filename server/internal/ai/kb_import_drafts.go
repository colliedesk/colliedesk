package ai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// TaskKBImportDraft drafts the article of one topic of an import's offer (#349), on the reply-draft model.
const TaskKBImportDraft = "kb_import_draft"

// A topic's draft waits while the conversations it reads are still indexed for AI retrieval: it tries
// again every notIndexedRetry, for at most notIndexedWait from when it was queued.
const (
	notIndexedRetry = 30 * time.Second
	notIndexedWait  = 6 * time.Hour
)

// errNotIndexedYet sends a task back to the queue without counting an attempt.
var errNotIndexedYet = errors.New("the conversations of the topic are still being indexed")

// Refusals of a start or a change of an import's offer of drafts.
var (
	// ErrKBImportDraftsRunning refuses a start while the offer runs.
	ErrKBImportDraftsRunning = errors.New("the drafts of this import are being written")
)

// KBImportDraftsEstimateChanged refuses a start confirmed with a cost the estimate no longer gives.
type KBImportDraftsEstimateChanged struct{ Estimate domain.KBImportDraftsEstimate }

func (e *KBImportDraftsEstimateChanged) Error() string {
	return "the cost of the drafts changed since it was read"
}

// KBImportDraftsAllowanceShort refuses a start this month's included AI cannot pay for: Fits drafts fit.
type KBImportDraftsAllowanceShort struct {
	Fits     int
	Estimate domain.KBImportDraftsEstimate
}

func (e *KBImportDraftsAllowanceShort) Error() string {
	return fmt.Sprintf("this month's included AI pays for %d of these drafts", e.Fits)
}

// The most one draft reads and writes: what a person's draft from a gap is held to (typicalCallFits).
const kbImportDraftInput, kbImportDraftOutput = typicalDraftInput, draftMaxOutput

// kbImportDraftsEstimate prices drafting n topics on the reply-draft model now, from the server's prices
// only (never an average of past calls, which moves between a read and a start); on with false when no
// model writes reply drafts.
func (s *Service) kbImportDraftsEstimate(ctx context.Context, tx pgx.Tx, workspaceID string, n int) (domain.KBImportDraftsEstimate, Binding, bool, error) {
	estimate := domain.KBImportDraftsEstimate{Drafts: n, InputTokens: kbImportDraftInput, OutputTokens: kbImportDraftOutput, BilledTo: "server"}
	binding, err := s.resolveIn(ctx, tx, workspaceID, SlotDraft)
	if errors.Is(err, ErrFeatureOff) {
		return estimate, binding, false, nil
	}
	if err != nil {
		return estimate, binding, false, err
	}
	if binding.call.BilledTo != BilledToServer || s.config.Server == nil {
		estimate.BilledTo = "workspace"
		return estimate, binding, true, nil
	}
	per := estimateMicroUSD(s.config.Server.Prices, binding.Model, kbImportDraftInput, kbImportDraftOutput)
	cost := per * int64(n)
	estimate.PerDraftMicroUSD, estimate.CostMicroUSD = &per, &cost
	left, _, limited, err := s.allowanceLeft(ctx, tx, workspaceID)
	if err != nil || !limited {
		return estimate, binding, true, err
	}
	left = max(left, 0)
	estimate.AllowanceLeftMicroUSD = &left
	fits := n
	if per > 0 {
		fits = int(min(left/per, int64(domain.KBImportDraftsMax)))
	}
	estimate.Fits = &fits
	return estimate, binding, true, nil
}

// KBImportDraftsShown is the offer Knowledge gaps shows, with its estimate for every topic left to draft
// and whether a model writes reply drafts; nil when there is none.
func (s *Service) KBImportDraftsShown(ctx context.Context, workspaceID string) (*domain.KBImportDrafts, error) {
	var shown *domain.KBImportDrafts
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		drafts, found, err := store.ShownKBImportDrafts(ctx, tx, workspaceID)
		if err != nil || !found {
			return err
		}
		shown = &drafts
		err = s.fillKBImportDrafts(ctx, tx, workspaceID, shown)
		if err != nil && ctx.Err() == nil {
			// A provider that cannot be opened (a key that no longer decrypts) must not take the gaps
			// list down: the offer shows without its cost, and a start says what is wrong.
			slog.Error("estimate the drafts after an import", "workspace", workspaceID, "error", err)
			shown.Estimate = domain.KBImportDraftsEstimate{Drafts: len(shown.Draftable()), InputTokens: kbImportDraftInput, OutputTokens: kbImportDraftOutput,
				BilledTo: "server"}
			shown.AI = domain.KBImportDraftsAI{On: false}
			return nil
		}
		return err
	})
	return shown, err
}

func (s *Service) fillKBImportDrafts(ctx context.Context, tx pgx.Tx, workspaceID string, drafts *domain.KBImportDrafts) error {
	estimate, _, on, err := s.kbImportDraftsEstimate(ctx, tx, workspaceID, len(drafts.Draftable()))
	drafts.Estimate, drafts.AI = estimate, domain.KBImportDraftsAI{On: on}
	return err
}

// StartKBImportDrafts queues a draft for each chosen topic of the offer (every pending or failed one
// when gapIDs is empty), once the caller confirmed what they cost: cost is the estimate as read (nil
// when the workspace's own provider bills them). The drafts go to collectionID.
func (s *Service) StartKBImportDrafts(ctx context.Context, workspaceID string, actor Actor, id string, gapIDs []string, collectionID string, cost *int64) (domain.KBImportDrafts, error) {
	var drafts domain.KBImportDrafts
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM kb_import_drafts WHERE workspace_id=$1 AND id=$2::uuid FOR UPDATE`, workspaceID, id).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrKBImportDraftsNotFound
		}
		if err != nil {
			return err
		}
		switch status {
		case domain.KBImportDraftsRunning:
			return ErrKBImportDraftsRunning
		case domain.KBImportDraftsWaiting:
			return invalid("The topics of this import are still being read. Try again in a minute.")
		case domain.KBImportDraftsTooFew:
			return invalid("This import has too few solved conversations of its last 90 days to name topics, so there is nothing to draft.")
		}
		if drafts, err = store.ReadKBImportDrafts(ctx, tx, workspaceID, id); err != nil {
			return err
		}
		draftable := drafts.Draftable()
		chosen := draftable
		if len(gapIDs) > 0 {
			chosen = gapIDs
			for _, gap := range gapIDs {
				if !slices.Contains(draftable, gap) {
					return invalid("Each of gap_ids must be a topic of this offer that is pending or failed: %s is not. Read them in import_drafts.topics of GET /api/v1/kb/gaps.", gap)
				}
			}
		}
		if len(chosen) == 0 {
			return invalid("Every topic of this offer was drafted already.")
		}
		estimate, _, on, err := s.kbImportDraftsEstimate(ctx, tx, workspaceID, len(chosen))
		if err != nil {
			return err
		}
		if !on {
			return ErrFeatureOff
		}
		if (cost == nil) != (estimate.CostMicroUSD == nil) || (cost != nil && *cost != *estimate.CostMicroUSD) {
			return &KBImportDraftsEstimateChanged{Estimate: estimate}
		}
		if estimate.Fits != nil && *estimate.Fits < len(chosen) {
			return &KBImportDraftsAllowanceShort{Fits: *estimate.Fits, Estimate: estimate}
		}
		for _, gap := range chosen {
			task, err := s.Enqueue(ctx, tx, workspaceID, NewTask{Kind: TaskKBImportDraft, Actor: actor, KBImportDraftID: id})
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE kb_import_draft_topics SET status='queued', error_code=NULL, ai_task_id=$4
				WHERE workspace_id=$1 AND run_id=$2 AND gap_id=$3`, workspaceID, id, gap, task); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE kb_import_drafts SET status='running', stop_reason=NULL, stopped_by_agent_id=NULL, collection_id=$3, cost_micro_usd=$4,
				started_by_agent_id=$5, started_by_token_id=$6, started_at=$7, finished_at=NULL, hidden_at=NULL, chosen=$8, ended=0
			WHERE workspace_id=$1 AND id=$2`, workspaceID, id, collectionID, cost, nullable(actor.AgentID), nullable(actor.TokenID), s.now().UTC(), len(chosen)); err != nil {
			return err
		}
		if drafts, err = store.ReadKBImportDrafts(ctx, tx, workspaceID, id); err != nil {
			return err
		}
		return s.fillKBImportDrafts(ctx, tx, workspaceID, &drafts)
	})
	return drafts, err
}

// UpdateKBImportDrafts stops a running offer (stop): its topics not drafted yet go back to pending and
// their tasks are cancelled; what was drafted stays. hidden folds the offer on Knowledge gaps, or shows it.
func (s *Service) UpdateKBImportDrafts(ctx context.Context, workspaceID string, actor Actor, id string, stop bool, hidden *bool) (domain.KBImportDrafts, error) {
	var drafts domain.KBImportDrafts
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM kb_import_drafts WHERE workspace_id=$1 AND id=$2::uuid FOR UPDATE`, workspaceID, id).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrKBImportDraftsNotFound
		}
		if err != nil {
			return err
		}
		if stop && status == domain.KBImportDraftsRunning {
			if err := stopKBImportDrafts(ctx, tx, workspaceID, id, "stopped", CodeCancelledByPerson, actor.AgentID, s.now().UTC()); err != nil {
				return err
			}
		}
		if hidden != nil {
			if _, err := tx.Exec(ctx, `UPDATE kb_import_drafts SET hidden_at=CASE WHEN $3 THEN COALESCE(hidden_at, $4) END WHERE workspace_id=$1 AND id=$2`,
				workspaceID, id, *hidden, s.now().UTC()); err != nil {
				return err
			}
		}
		if drafts, err = store.ReadKBImportDrafts(ctx, tx, workspaceID, id); err != nil {
			return err
		}
		return s.fillKBImportDrafts(ctx, tx, workspaceID, &drafts)
	})
	return drafts, err
}

// stopKBImportDrafts ends a running offer for reason: the queued topics go back to pending and their
// tasks are cancelled with code.
func stopKBImportDrafts(ctx context.Context, tx pgx.Tx, workspaceID, id, reason, code, by string, now time.Time) error {
	if _, err := tx.Exec(ctx, `UPDATE ai_tasks t SET state='cancelled', error_code=$3, claim_token=NULL, lease_until=NULL, finished_at=$4
		FROM kb_import_draft_topics p WHERE p.workspace_id=$1 AND p.run_id=$2 AND p.status='queued'
			AND t.workspace_id=p.workspace_id AND t.id=p.ai_task_id AND t.state IN ('queued','running')`, workspaceID, id, code, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE kb_import_draft_topics SET status='pending' WHERE workspace_id=$1 AND run_id=$2 AND status='queued'`, workspaceID, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE kb_import_drafts SET status='stopped', stop_reason=$3, finished_at=$4, stopped_by_agent_id=$5
		WHERE workspace_id=$1 AND id=$2 AND status='running'`, workspaceID, id, reason, now, nullable(by))
	return err
}

// kbImportDraftTaskEnded records, in the transaction where the worker fails or cancels a task, the topic
// it drafted as failed with code. A topic a person stopped is pending again already and stays so.
func kbImportDraftTaskEnded(ctx context.Context, tx pgx.Tx, workspaceID, taskID, state, code string, now time.Time) error {
	if code == "" {
		code = CodeInternal
	}
	var runID string
	err := tx.QueryRow(ctx, `UPDATE kb_import_draft_topics SET status='failed', error_code=$3
		WHERE workspace_id=$1 AND ai_task_id=$2 AND status='queued' RETURNING run_id::text`, workspaceID, taskID, code).Scan(&runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if code == CodeAllowanceReached {
		if _, err := tx.Exec(ctx, `UPDATE kb_import_drafts SET ended=LEAST(ended+1, chosen) WHERE workspace_id=$1 AND id=$2`, workspaceID, runID); err != nil {
			return err
		}
		// The included AI ran out: the topics still queued wait for a start next month, or with fewer.
		return stopKBImportDrafts(ctx, tx, workspaceID, runID, CodeAllowanceReached, CodeAllowanceReached, "", now)
	}
	return finishKBImportDraftsIfDone(ctx, tx, workspaceID, runID, now)
}

// finishKBImportDraftsIfDone ends a running offer none of whose topics waits any more.
func finishKBImportDraftsIfDone(ctx context.Context, tx pgx.Tx, workspaceID, runID string, now time.Time) error {
	if _, err := tx.Exec(ctx, `UPDATE kb_import_drafts SET ended=LEAST(ended+1, chosen) WHERE workspace_id=$1 AND id=$2`, workspaceID, runID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE kb_import_drafts r SET status='done', finished_at=$3 WHERE r.workspace_id=$1 AND r.id=$2 AND r.status='running'
		AND NOT EXISTS (SELECT 1 FROM kb_import_draft_topics t WHERE t.workspace_id=r.workspace_id AND t.run_id=r.id AND t.status='queued')`, workspaceID, runID, now)
	return err
}

// KBImportDraftHandler drafts the article of an import's topic: it waits until the topic's conversations
// are indexed, skips a topic a published article covers by now without a call, checks the call fits the
// allowance left, and keeps the article as a draft in the offer's collection, written by whoever started
// it, in the same transaction that marks the topic drafted.
func (s *Service) KBImportDraftHandler() Handler {
	return HandlerFunc(func(ctx context.Context, run *Run) error {
		var topic struct {
			runID, gapID, collectionID string
		}
		var prompt kbGapPrompt
		skip := ""
		err := s.db.InWorkspace(ctx, run.Task.WorkspaceID, func(tx pgx.Tx) error {
			var collection *string
			err := tx.QueryRow(ctx, `SELECT t.run_id::text, t.gap_id::text, r.collection_id::text FROM kb_import_draft_topics t
				JOIN kb_import_drafts r ON r.workspace_id=t.workspace_id AND r.id=t.run_id
				WHERE t.workspace_id=$1 AND t.ai_task_id=$2 AND t.status='queued' AND r.status='running'`, run.Task.WorkspaceID, run.Task.ID).
				Scan(&topic.runID, &topic.gapID, &collection)
			if errors.Is(err, pgx.ErrNoRows) {
				return &TaskError{Code: CodeCancelledByPerson, Cancelled: true}
			}
			if err != nil {
				return err
			}
			var live bool
			if collection != nil {
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM kb_collections WHERE workspace_id=$1 AND id=$2 AND deleted_at IS NULL)`,
					run.Task.WorkspaceID, *collection).Scan(&live); err != nil {
					return err
				}
			}
			if !live {
				// The collection went to the trash or was deleted: no call is paid for an article with nowhere to go.
				skip = "no_collection"
				return nil
			}
			topic.collectionID = *collection
			if skip, err = store.KBGapNoLongerNeeded(ctx, tx, run.Task.WorkspaceID, topic.gapID); err != nil || skip != "" {
				return err
			}
			var waiting bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ai_retrieval_pending p JOIN kb_gap_signals k
					ON k.workspace_id=p.workspace_id AND k.kind='recurring_topic' AND k.source_id=p.conversation_id::text
				WHERE p.workspace_id=$1 AND k.gap_id=$2)`, run.Task.WorkspaceID, topic.gapID).Scan(&waiting); err != nil {
				return err
			}
			if waiting {
				return errNotIndexedYet
			}
			if run.Binding.call.BilledTo == BilledToServer {
				if err := s.typicalCallFits(ctx, tx, run.Task.WorkspaceID, run.Binding.Model, kbImportDraftInput, kbImportDraftOutput); err != nil {
					return err
				}
			}
			prompt, err = readKBGapPrompt(ctx, tx, run.Task.WorkspaceID, topic.gapID)
			if errors.Is(err, domain.ErrKBGapNotFound) {
				return &TaskError{Code: CodeCancelledByPerson, Cancelled: true}
			}
			return err
		})
		if err != nil {
			return err
		}
		now := s.now().UTC()
		if skip != "" {
			return run.Record(ctx, func(tx pgx.Tx) error {
				status, code := skip, (*string)(nil)
				if skip == "no_collection" {
					status, code = domain.KBImportTopicFailed, &skip
				}
				if _, err := tx.Exec(ctx, `UPDATE kb_import_draft_topics SET status=$3, error_code=$4 WHERE workspace_id=$1 AND ai_task_id=$2`,
					run.Task.WorkspaceID, run.Task.ID, status, code); err != nil {
					return err
				}
				return finishKBImportDraftsIfDone(ctx, tx, run.Task.WorkspaceID, topic.runID, now)
			})
		}
		draft, err := writeKBGapDraft(ctx, prompt, run.Binding.Model, run.Binding.Effort, func(ctx context.Context, request aiprovider.Request) (aiprovider.Response, error) {
			return run.Metered(ctx, request)
		})
		var failed *KBGapDraftError
		if errors.As(err, &failed) {
			return &TaskError{Code: "ai_failed"}
		}
		if err != nil {
			return err
		}
		return run.Record(ctx, func(tx pgx.Tx) error {
			article, err := store.InsertKBArticle(ctx, tx, run.Task.WorkspaceID, store.Actor{AgentID: run.Task.Actor.AgentID, TokenID: run.Task.Actor.TokenID},
				store.KBArticleInput{CollectionID: topic.collectionID, Title: draft.Title, BodyMD: draft.BodyMD, Status: domain.KBDraft,
					GapID: topic.gapID, GapConversationIDs: draft.ConversationIDs})
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE kb_import_draft_topics SET status='drafted', error_code=NULL, kb_article_id=$3 WHERE workspace_id=$1 AND ai_task_id=$2`,
				run.Task.WorkspaceID, run.Task.ID, article.ID); err != nil {
				return err
			}
			return finishKBImportDraftsIfDone(ctx, tx, run.Task.WorkspaceID, topic.runID, now)
		})
	})
}
