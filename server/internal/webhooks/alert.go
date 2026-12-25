package webhooks

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// tell emails, once, the people who can change a workspace's settings about each webhook that turned
// itself off. When none of the emails could leave for now, a later pass tries again.
func (w Worker) tell(ctx context.Context) error {
	if w.Mailer == nil || w.From == "" || ctx.Err() != nil {
		return nil
	}
	untold, err := w.Store.UntoldWebhooks(ctx)
	if err != nil {
		return err
	}
	for _, one := range untold {
		notice, err := w.Store.ClaimWebhookOffNotice(ctx, one)
		if err != nil {
			w.logger().Error("webhook notice", "workspace_id", one.WorkspaceID, "webhook_id", one.WebhookID, "error", err)
			continue
		}
		if notice == nil {
			continue
		}
		sent, again := 0, 0
		for _, to := range notice.Recipients {
			switch err := w.mail(ctx, one.WorkspaceID, *notice, to); {
			case err == nil:
				sent++
			case email.IsPermanent(err):
				w.logger().Warn("webhook notice rejected for good", "workspace_id", one.WorkspaceID)
			default:
				w.logger().Error("webhook notice not sent, will retry", "workspace_id", one.WorkspaceID, "error", err)
				again++
			}
		}
		if sent == 0 && again > 0 {
			if err := w.Store.ReturnWebhookOffNotice(context.WithoutCancel(ctx), one); err != nil {
				w.logger().Error("webhook notice not returned", "workspace_id", one.WorkspaceID, "error", err)
			}
		}
	}
	return nil
}

func (w Worker) mail(ctx context.Context, workspaceID string, notice store.WebhookOffNotice, to string) error {
	id, err := email.NewMessageID(w.From[strings.LastIndex(w.From, "@")+1:])
	if err != nil {
		return err
	}
	zone, err := time.LoadLocation(notice.Timezone)
	if err != nil {
		zone = time.UTC
	}
	body := fmt.Sprintf(`Colliedesk turned off the webhook "%s" of %s: nothing sent to it has succeeded since %s.

Nothing more is sent to it until you turn it on again. What was waiting is listed as not sent, and you can send it again.

Check the address, then turn the webhook on:
%s/settings/webhooks
`, notice.Name, notice.WorkspaceName, notice.FailingSince.In(zone).Format("2 January 2006 at 15:04 MST"), w.desk(notice.Slug))
	message, err := email.Compose(email.Outgoing{FromName: "Colliedesk", FromAddress: w.From, ToAddress: to,
		Subject: fmt.Sprintf("Colliedesk turned off the webhook %q", notice.Name), Body: body, MessageID: id, Date: w.now().Truncate(time.Second), Standalone: true})
	if err != nil {
		return err
	}
	return w.Mailer.Send(ctx, workspaceID, w.From, []string{to}, message)
}
