package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/autoanswer"
	"github.com/jackc/pgx/v5"
)

// The workspace's check from a replay of its past conversations (#281, owner decision 29/11/2026,
// docs/internals/ai.md "Would have sent by itself"). Only a run "Run the replay" started
// (purpose auto_answer_gate) proves it: the newest finished one on the model drafts use now decides, and it
// passes with at least autoanswer.WorkspaceReplayDraftedNeeded questions drafted and none wrong. A backtest
// people start themselves never opens or closes it.

// Why the workspace's check keeps auto-answer closed, in readiness's workspace.missing.
const (
	// ReplayMissing: no check ran yet on this workspace.
	ReplayMissing = "replay"
	// ReplayOtherModel: the check ran on another model than drafts use now (#281 Q23).
	ReplayOtherModel = "replay_model"
	// ReplayHadWrong: the newest check on this model answered one question wrong.
	ReplayHadWrong = "replay_wrong"
	// ReplayTooFew: the newest check on this model drafted fewer than 300 questions.
	ReplayTooFew = "replay_too_few"
)

// ErrReplayNotFound: no run with that id in the workspace.
var ErrReplayNotFound = errors.New("no backtest with that id")

// NeedsActionShare is the share of replayed questions that needed a lookup or an action in another
// system above which the report says auto-answer cannot reach the target without actions (#281 R7, #104).
const NeedsActionShare = 0.2

// replayProofColumns reads the run g of workspace $1 as AutoAnswerReplayProof (with its draft model's
// source and provider).
const replayProofColumns = `g.id::text,g.draft_model,g.judge_model,g.finished_at,g.purpose,g.knowledge,g.state,
	count(x.class),count(*) FILTER (WHERE x.class='` + autoanswer.ReplaySendable + `'),
	count(*) FILTER (WHERE x.class='` + autoanswer.ReplayHanded + `'),count(*) FILTER (WHERE x.class='` + autoanswer.ReplayWrong + `'),
	count(*) FILTER (WHERE x.class IS NOT NULL AND x.cause IN ('needed_lookup','needed_fix_status'))
	FROM ai_backtest_runs g LEFT JOIN LATERAL (SELECT b.cause,` + autoanswer.ReplayRowSQL + ` AS class FROM ai_backtest_rows b
		WHERE b.workspace_id=g.workspace_id AND b.run_id=g.id) x ON true`

func scanReplayProof(row pgx.Row) (AutoAnswerReplayProof, error) {
	var p AutoAnswerReplayProof
	var finished *time.Time
	err := row.Scan(&p.RunID, &p.Model, &p.JudgeModel, &finished, &p.Purpose, &p.Knowledge, &p.State, &p.Drafted, &p.Sendable, &p.Handed, &p.Wrong, &p.NeedsAction)
	if finished != nil {
		at := finished.UTC()
		p.FinishedAt = &at
	}
	p.NeedsActions = p.Drafted > 0 && float64(p.NeedsAction) > NeedsActionShare*float64(p.Drafted)
	return p, err
}

// draftModelMatchSQL is true when run g drafted with what the draft slot of its workspace uses now.
const draftModelMatchSQL = `EXISTS (SELECT 1 FROM ai_slots s WHERE s.workspace_id=g.workspace_id AND s.slot='draft'
	AND (g.draft_source='server')=s.uses_server AND g.draft_provider_id IS NOT DISTINCT FROM s.provider_id AND g.draft_model=s.model)`

// newestGateRun reads the newest finished check of workspace $1, on the model drafts use now when
// sameModel is set; nil when there is none.
func newestGateRun(ctx context.Context, tx pgx.Tx, workspaceID string, sameModel bool) (*AutoAnswerReplayProof, error) {
	match := "true"
	if sameModel {
		match = draftModelMatchSQL
	}
	p, err := scanReplayProof(tx.QueryRow(ctx, `SELECT `+replayProofColumns+`
		WHERE g.id=(SELECT g.id FROM ai_backtest_runs g WHERE g.workspace_id=$1 AND g.purpose='`+autoanswer.ReplayGatePurpose+`'
			AND g.state='finished' AND g.knowledge='as_of_reply' AND `+match+` ORDER BY g.finished_at DESC, g.id LIMIT 1) AND g.workspace_id=$1
		GROUP BY g.id`, workspaceID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the workspace's check: %w", err)
	}
	return &p, nil
}

// newestWrongGateRun is the newest of the checks failed (ReplayGateFailedIDsSQL) that answered one wrong;
// nil when none did.
func newestWrongGateRun(ctx context.Context, tx pgx.Tx, workspaceID string, failed []string) (*AutoAnswerReplayProof, error) {
	rows, err := tx.Query(ctx, `SELECT `+replayProofColumns+` WHERE g.workspace_id=$1 AND g.id=ANY($2::uuid[])
		GROUP BY g.id ORDER BY g.finished_at DESC, g.id`, workspaceID, failed)
	if err != nil {
		return nil, fmt.Errorf("read the checks that did not pass: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		p, err := scanReplayProof(rows)
		if err != nil {
			return nil, err
		}
		if p.Wrong > 0 {
			return &p, nil
		}
	}
	return nil, rows.Err()
}

// AutoAnswerReplayOf reads one run of the workspace as auto-answer reads it (GET
// /api/v1/ai/backtests/{id}/auto-answer): its four numbers, and whether it opens auto-answer now.
func (s *Store) AutoAnswerReplayOf(ctx context.Context, workspaceID, runID string) (AutoAnswerReplay, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (AutoAnswerReplay, error) {
		var replay AutoAnswerReplay
		p, err := scanReplayProof(tx.QueryRow(ctx, `SELECT `+replayProofColumns+` WHERE g.workspace_id=$1 AND g.id=$2 GROUP BY g.id`, workspaceID, runID))
		if errors.Is(err, pgx.ErrNoRows) {
			return replay, ErrReplayNotFound
		}
		if err != nil {
			return replay, fmt.Errorf("read the replay: %w", err)
		}
		replay.AutoAnswerReplayProof, replay.Needed = p, autoanswer.WorkspaceReplayDraftedNeeded
		w, err := workspaceGateOf(ctx, tx, workspaceID)
		if err != nil {
			return replay, err
		}
		replay.Workspace = w
		switch {
		case p.Purpose != autoanswer.ReplayGatePurpose:
			replay.NotAGate = "backtest"
		case p.Knowledge != "as_of_reply":
			replay.NotAGate = "knowledge"
		case p.State != "finished":
			replay.NotAGate = "not_finished"
		}
		replay.Decides = w.Replay != nil && w.Replay.RunID == p.RunID && !slices.Contains(w.Missing, ReplayOtherModel)
		replay.Opens = replay.Decides && w.Gate == GateOpen && w.Source == WorkspaceGateReplay
		return replay, nil
	})
}

// AutoAnswerReplay is a run as auto-answer reads it. NotAGate says why it can never prove the workspace
// (backtest: people started it themselves; not_finished; knowledge: it read today's articles), "" for a
// check; Decides says the workspace's gate reads this run now, Opens that it passed and opens it.
type AutoAnswerReplay struct {
	AutoAnswerReplayProof
	Needed    int                     `json:"needed"`
	NotAGate  string                  `json:"not_a_gate"`
	Decides   bool                    `json:"decides"`
	Opens     bool                    `json:"opens"`
	Workspace AutoAnswerWorkspaceGate `json:"workspace"`
}

// historyLeftSQL counts, up to $2, the conversations of workspace $1 a new check would replay, leaving out
// those the runs $3 replayed.
var historyLeftSQL = `SELECT count(*) FROM (SELECT 1 FROM (` + autoanswer.ReplayCandidatesSQL + `
	AND NOT ` + autoanswer.ReplaySkippedSQL("$3::uuid[]") + `) x LIMIT $2) y`

// workspaceGateOf reads the workspace's part of the gate.
func workspaceGateOf(ctx context.Context, tx pgx.Tx, workspaceID string) (AutoAnswerWorkspaceGate, error) {
	w := AutoAnswerWorkspaceGate{Source: WorkspaceGateNone, Needed: autoanswer.WorkspaceReplayDraftedNeeded, Missing: []string{}}
	var imported int
	if err := tx.QueryRow(ctx, importedConversationsSQL, workspaceID).Scan(&imported); err != nil {
		return w, fmt.Errorf("count the imported history: %w", err)
	}
	if err := tx.QueryRow(ctx, `SELECT model FROM ai_slots WHERE workspace_id=$1 AND slot='draft'`, workspaceID).Scan(&w.DraftsModel); err != nil &&
		!errors.Is(err, pgx.ErrNoRows) {
		return w, fmt.Errorf("read the drafts model: %w", err)
	}
	w.HasImport = imported >= autoanswer.ImportedConversationsForReplay
	if !w.HasImport {
		w.Gate = GateOpen
		return w, nil
	}
	w.Source = WorkspaceGateReplay
	proof, err := newestGateRun(ctx, tx, workspaceID, true)
	if err != nil {
		return w, err
	}
	switch {
	case proof != nil && proof.Wrong > 0:
		w.Missing = append(w.Missing, ReplayHadWrong)
	case proof != nil && proof.Drafted < autoanswer.WorkspaceReplayDraftedNeeded:
		w.Missing = append(w.Missing, ReplayTooFew)
	case proof != nil:
	default:
		// None on this model: the newest on another model says which one was checked.
		if proof, err = newestGateRun(ctx, tx, workspaceID, false); err != nil {
			return w, err
		}
		if proof != nil {
			w.Missing = append(w.Missing, ReplayOtherModel)
		} else {
			w.Missing = append(w.Missing, ReplayMissing)
		}
	}
	w.Replay = proof
	if len(w.Missing) > 0 {
		// Too little history left for a new check (#281 Q22): the last check stays shown, so its wrong answers
		// can be read and their articles fixed. Only a workspace without that history (fewer than 300 imported,
		// Q-B8) earns the gate from its articles alone.
		var failed []string
		if err := tx.QueryRow(ctx, autoanswer.ReplayGateFailedIDsSQL, workspaceID).Scan(&failed); err != nil {
			return w, fmt.Errorf("read the checks that did not pass: %w", err)
		}
		var left int
		if err := tx.QueryRow(ctx, historyLeftSQL, workspaceID, autoanswer.WorkspaceReplayDraftedNeeded, failed).Scan(&left); err != nil {
			return w, fmt.Errorf("count the history left to check: %w", err)
		}
		if left < autoanswer.WorkspaceReplayDraftedNeeded {
			// It stays locked until enough new conversations resolve for another check: auto-answer is switched
			// on only after a check of at least 300 drafted with none wrong (owner). Any check that answered one
			// wrong, on any model, is the one shown; a later one that drafted too few proves nothing (#281 B10).
			wrong, err := newestWrongGateRun(ctx, tx, workspaceID, failed)
			if err != nil {
				return w, err
			}
			if wrong != nil {
				w.Replay, w.Missing = wrong, []string{ReplayHadWrong}
			}
			w.HistoryUsedUp, w.ResolvedToRecheck = true, autoanswer.WorkspaceReplayDraftedNeeded-left
		}
	}
	w.Gate = gateOf(w.Missing)
	return w, nil
}
