package webhooks

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/mailgate"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/colliedesk/colliedesk/server/internal/workspacehost"
)

const (
	// inFlight is how many deliveries one server process sends at once.
	inFlight = 8
	// lease is how long a claimed delivery is this worker's: longer than a try takes.
	lease = time.Minute
)

// waits are the pauses after each failed try; there is one try more than there are waits, about 28
// hours in all.
var waits = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 5 * time.Hour, 10 * time.Hour, 10 * time.Hour}

// Worker sends the deliveries that are due and emails a workspace's admins about a webhook that turned
// itself off.
type Worker struct {
	Store  *store.Store
	Sender Sender
	// Origin and HelpCenterDomain make the links to a workspace's desk.
	Origin, HelpCenterDomain string
	// Mailer and From send the email about a webhook that stopped; without them only its page says it.
	Mailer mailgate.Mailer
	From   string
	Now    func() time.Time
	Logger *slog.Logger
}

func (w Worker) now() time.Time {
	if w.Now != nil {
		return w.Now().UTC()
	}
	return time.Now().UTC()
}

func (w Worker) logger() *slog.Logger {
	if w.Logger != nil {
		return w.Logger
	}
	return slog.Default()
}

func (w Worker) desk(slug string) string {
	return workspacehost.Origin(w.Origin, w.HelpCenterDomain, slug)
}

// RunOnce sends until nothing is due, then tells the admins of webhooks that turned off.
func (w Worker) RunOnce(ctx context.Context) error {
	return errors.Join(w.pass(ctx, nil), w.tell(ctx))
}

// Run looks for work every interval until the context ends; while it sends, it goes on looking.
func (w Worker) Run(ctx context.Context, every time.Duration) {
	var upkeep sync.WaitGroup
	// On its own clock: a backlog keeps one pass sending for hours, and neither the email about a
	// webhook that stopped nor the expiry of old events waits for it.
	upkeep.Go(func() {
		w.repeat(ctx, every, func(<-chan time.Time) error { return errors.Join(w.expire(ctx), w.tell(ctx)) })
	})
	w.repeat(ctx, every, func(tick <-chan time.Time) error { return w.pass(ctx, tick) })
	upkeep.Wait()
}

// repeat calls work at once and then every interval, until the context ends.
func (w Worker) repeat(ctx context.Context, every time.Duration, work func(tick <-chan time.Time) error) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		if err := work(ticker.C); err != nil && ctx.Err() == nil {
			w.logger().Error("send webhooks", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// expire keeps as not sent what nothing tried for 3 days.
func (w Worker) expire(ctx context.Context) error {
	expired, err := w.Store.ExpireWebhookDeliveries(ctx, w.now())
	if expired > 0 {
		w.logger().Warn("webhook deliveries never tried for 3 days are not sent", "count", expired)
	}
	return err
}

// pass claims and sends until nothing is due and nothing is being sent. A slot freed by one send, and
// each tick, claims again, so a server that hangs holds only its own slot. It returns once every send it
// started has ended.
func (w Worker) pass(ctx context.Context, tick <-chan time.Time) error {
	// Before the first claim, so that a server back after days sends nothing that old.
	if err := w.expire(ctx); err != nil {
		return err
	}
	done, sending := make(chan struct{}), 0
	var failed error
	for {
		if free := inFlight - sending; free > 0 && failed == nil && ctx.Err() == nil {
			claims, err := w.Store.ClaimDueWebhooks(ctx, w.now(), free, lease)
			failed = err
			for _, claim := range claims {
				sending++
				go func() {
					w.Deliver(ctx, claim)
					done <- struct{}{}
				}()
			}
		}
		if sending == 0 {
			break
		}
		select {
		case <-done:
			sending--
		case <-tick:
		}
	}
	return failed
}

// Deliver makes one try of a claimed delivery and records it. A delivery it could not read or record
// stays claimed until the lease ends, and is then tried again.
func (w Worker) Deliver(ctx context.Context, claim store.WebhookClaim) {
	logger := w.logger().With("workspace_id", claim.WorkspaceID, "webhook_id", claim.WebhookID, "delivery_id", claim.DeliveryID)
	send, err := w.Store.LoadWebhookSend(ctx, claim, w.desk)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		logger.Error("webhook delivery not read", "error", err)
		// A test is tried once: whoever pressed the button is waiting for its end.
		if claim.Type == domain.WebhookTest || claim.Attempts > len(waits) {
			code := "internal"
			w.finish(ctx, logger, claim, store.WebhookOutcome{Attempt: domain.WebhookAttempt{At: w.now(), Error: &code}, Status: domain.WebhookFailed, Reason: domain.WebhookExhausted})
		}
		return
	}
	if send == nil {
		return
	}
	attempt, asked := w.Sender.send(ctx, *send, w.now())
	// A server that is stopping leaves the delivery claimed: it goes again, with the same id.
	if attempt.Code == nil && ctx.Err() != nil {
		return
	}
	w.finish(ctx, logger, claim, outcome(send.Type, claim.Attempts, attempt, asked))
}

func (w Worker) finish(ctx context.Context, logger *slog.Logger, claim store.WebhookClaim, result store.WebhookOutcome) {
	if err := w.Store.FinishWebhookDelivery(context.WithoutCancel(ctx), claim, result); err != nil {
		logger.Error("webhook try not recorded", "error", err)
	}
}

// outcome says what follows a try: 2xx is sent, 410 ends it for good, anything else goes again after
// the next wait, or after what the receiver asked for when that is longer. A test gets one try.
func outcome(kind string, attempts int, attempt domain.WebhookAttempt, asked time.Duration) store.WebhookOutcome {
	result := store.WebhookOutcome{Attempt: attempt, Status: domain.WebhookFailed, Reason: domain.WebhookExhausted}
	switch {
	case attempt.Code != nil && *attempt.Code >= 200 && *attempt.Code < 300:
		result.Status, result.Reason = domain.WebhookSent, ""
	case attempt.Code != nil && *attempt.Code == http.StatusGone:
		result.Reason = domain.WebhookGone
	case kind != domain.WebhookTest && attempts <= len(waits):
		result.Status, result.Reason = domain.WebhookQueued, ""
		result.Next = attempt.At.Add(max(waits[attempts-1], asked))
	}
	return result
}
