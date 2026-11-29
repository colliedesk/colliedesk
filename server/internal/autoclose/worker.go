// Package autoclose closes the conversations of a chat channel that stayed resolved past the channel's
// auto_close_hours, telling their customers with the channel's closed notice, and tells the customers
// of a bulk status change after it commits.
package autoclose

import (
	"context"
	"log/slog"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/store"
)

// Worker closes what is due, in every workspace.
type Worker struct {
	Store *store.Store
}

// batch is the most conversations one round closes.
const batch = 200

// RunOnce closes the conversations due by now and returns how many it closed.
func (w Worker) RunOnce(ctx context.Context, now time.Time) (int, error) {
	due, err := w.Store.AutoCloseDue(ctx, now, batch)
	if err != nil {
		return 0, err
	}
	closed := 0
	for _, conversation := range due {
		ok, err := w.Store.AutoClose(ctx, conversation, now)
		if err != nil {
			return closed, err
		}
		if ok {
			closed++
		}
	}
	return closed, nil
}

// Run closes what is due every interval until ctx ends.
func (w Worker) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if _, err := w.RunOnce(ctx, time.Now().UTC()); err != nil && ctx.Err() == nil {
			slog.Warn("auto-close round failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Notices tells the customers of the conversations a bulk status change marked, in every workspace: the
// change commits first and the notices follow within a round (store.SendDueStatusNotices).
type Notices struct {
	Store *store.Store
}

// RunOnce tells every marked conversation and returns how many marks it took.
func (n Notices) RunOnce(ctx context.Context) (int, error) {
	total := 0
	for {
		taken, err := n.Store.SendDueStatusNotices(ctx, batch)
		total += taken
		if err != nil || taken < batch {
			return total, err
		}
	}
}

// Run tells what is marked every interval until ctx ends.
func (n Notices) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if _, err := n.RunOnce(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("status notice round failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Surveys sends the rating requests whose hour after the resolve is over, in every workspace (#120,
// store.SendDueSatisfactionSurveys).
type Surveys struct {
	Store *store.Store
}

// RunOnce sends every due request and returns how many it sent or cancelled.
func (v Surveys) RunOnce(ctx context.Context, now time.Time) (int, error) {
	total := 0
	for {
		done, err := v.Store.SendDueSatisfactionSurveys(ctx, now, batch)
		total += done
		if err != nil || done < batch {
			return total, err
		}
	}
}

// Run sends what is due every interval until ctx ends.
func (v Surveys) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if _, err := v.RunOnce(ctx, time.Now().UTC()); err != nil && ctx.Err() == nil {
			slog.Warn("rating request round failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
