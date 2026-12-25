// Package timerules runs the rules after a wait (#867, docs/user/rules.md): each minute it finds the
// conversations that have been in a rule's state longer than its hours, in every workspace, and runs
// each rule on each at most once per wait. Like internal/autoclose, it lists what is due on the
// privileged path and runs each in its own workspace (store.RunTimeRule).
package timerules

import (
	"context"
	"log/slog"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/store"
)

// Worker runs what is due, in every workspace.
type Worker struct {
	Store *store.Store
}

const (
	// batch is the most pairs of a rule and a conversation one listing returns.
	batch = 200
	// batches is the most listings one round takes; a longer backlog waits for the next round.
	batches = 10
)

// RunOnce runs the rules due by now and returns how many ran. A rule or a conversation that fails is
// logged and skipped; the round goes on. The rules' scan marks move only when the round went through
// everything due without an error.
func (w Worker) RunOnce(ctx context.Context, now time.Time) (int, error) {
	scans, began, err := w.Store.TimeRuleScans(ctx)
	if err != nil || len(scans) == 0 {
		return 0, err
	}
	ran, complete := 0, false
	for range batches {
		due, err := w.Store.TimeRulesDue(ctx, now, batch)
		if err != nil {
			return ran, err
		}
		failed := false
		for _, candidate := range due {
			ok, err := w.Store.RunTimeRule(ctx, candidate, now)
			if err != nil {
				if ctx.Err() != nil {
					return ran, ctx.Err()
				}
				failed = true
				slog.Warn("rules after a wait: a conversation was skipped this round", "workspace", candidate.WorkspaceID,
					"rule", candidate.RuleID, "conversation", candidate.ConversationID, "error", err)
				continue
			}
			if ok {
				ran++
			}
		}
		if failed {
			// What failed is listed again next round.
			return ran, nil
		}
		if len(due) < batch {
			complete = true
			break
		}
	}
	if !complete {
		return ran, nil
	}
	// The mark is the earlier of the database's time as the round began and now: a wait written after
	// the round began is due after the mark.
	mark := began
	if now.Before(mark) {
		mark = now
	}
	return ran, w.Store.MarkTimeRulesScanned(ctx, scans, mark)
}

// Run runs what is due every interval until ctx ends.
func (w Worker) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if _, err := w.RunOnce(ctx, time.Now().UTC()); err != nil && ctx.Err() == nil {
			slog.Warn("rules after a wait: round failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
