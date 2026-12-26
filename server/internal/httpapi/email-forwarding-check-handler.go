package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// forwardingChecksPerHour bounds the emails a workspace sends an address it typed itself: enough to fix the
// forwarding and try again, too few to bother a stranger.
const forwardingChecksPerHour = 5

const forwardingCheckSendTimeout = 15 * time.Second

type forwardingCheck struct {
	// Available: this server can send the check and the support address is a mailbox that can forward.
	Available bool       `json:"available"`
	SentAt    *time.Time `json:"sent_at"`
	// ArrivedAt is when mail came through the mailbox after it: the check, or a customer's.
	ArrivedAt *time.Time `json:"arrived_at"`
}

// serverSender is the address the server's own mail leaves from; empty without a sending domain.
func serverSender(config Config) string {
	if config.Email.MailFromDomain == "" {
		return ""
	}
	return "noreply@" + config.Email.MailFromDomain
}

func (a *API) canCheckForwarding(channel *domain.EmailChannel) bool {
	return a.config.AlertMailer != nil && serverSender(a.config) != "" && !email.UnderDomain(channel.SupportAddress, a.config.Email.HostedMailDomain)
}

// sendForwardingCheck emails the channel's support address a short message that must come back through the
// mailbox's own forwarding. When it does, the pipeline drops it as forwarding_check and the forwarding is
// proven (store.forwardedRule), before any customer writes.
func (a *API) sendForwardingCheck(response http.ResponseWriter, request *http.Request) {
	workspaceID := principal(request).Workspace.ID
	target, ok := a.requestedEmailChannel(response, request)
	if !ok {
		return
	}
	if email.UnderDomain(target.SupportAddress, a.config.Email.HostedMailDomain) {
		writeError(response, http.StatusConflict, "nothing_to_forward",
			"Mail to "+target.SupportAddress+" already arrives here, so there is no forwarding to check. Save the address your customers write to first.")
		return
	}
	if !a.canCheckForwarding(target) {
		writeError(response, http.StatusServiceUnavailable, "mail_unavailable",
			"This server cannot send mail, so it cannot check the forwarding. Send an email to "+target.SupportAddress+" from another address instead.")
		return
	}
	a.createOnce(response, request, sendForwardingCheckOperation, []string{target.ChannelID, target.SupportAddress}, func(ctx context.Context) (any, error) {
		return a.deliverForwardingCheck(ctx, response, workspaceID, target)
	})
}

// deliverForwardingCheck counts one check against the workspace's hourly allowance and sends it; a refusal is
// written to response and returned as errAnswered.
func (a *API) deliverForwardingCheck(ctx context.Context, response http.ResponseWriter, workspaceID string, target *domain.EmailChannel) (any, error) {
	pause, err := a.store.GetEmailPause(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if pause != nil {
		writeError(response, http.StatusConflict, "sending_paused", "Email sending of this workspace is paused after spam complaints, so no check was sent.")
		return nil, errAnswered
	}
	if allowed, wait := a.forwardingChecks.allow(workspaceID, a.now()); !allowed {
		response.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeError(response, http.StatusTooManyRequests, "rate_limited",
			fmt.Sprintf("A workspace can check its forwarding %d times an hour. Try again later.", forwardingChecksPerHour))
		return nil, errAnswered
	}
	proposed, err := email.NewToken()
	if err != nil {
		return nil, err
	}
	code, err := a.store.StartForwardingCheck(ctx, workspaceID, target.ChannelID, target.SupportAddress, proposed[:16])
	if errors.Is(err, store.ErrEmailChannelMissing) {
		writeError(response, http.StatusConflict, "address_changed", "The support address changed just now. Reload the page and check again.")
		return nil, errAnswered
	}
	if err != nil {
		return nil, err
	}
	// Taken before the message leaves: one that comes back at once arrived after it.
	sentAt := a.now().Truncate(time.Microsecond)
	message, err := a.forwardingCheckMessage(target.SupportAddress, code, sentAt)
	if err != nil {
		return nil, err
	}
	sendCtx, cancel := context.WithTimeout(ctx, forwardingCheckSendTimeout)
	defer cancel()
	if err := a.config.AlertMailer.Send(sendCtx, workspaceID, serverSender(a.config), []string{target.SupportAddress}, message); err != nil {
		if email.IsRefusal(err) {
			writeError(response, http.StatusConflict, "address_refused",
				"The mail server refused "+target.SupportAddress+". Check the spelling of your support address.")
			return nil, errAnswered
		}
		slog.Error("forwarding check not sent", "workspace_id", workspaceID, "channel_id", target.ChannelID, "error", err)
		writeError(response, http.StatusBadGateway, "mail_not_sent", "The check could not be sent. Try again in a minute.")
		return nil, errAnswered
	}
	if err := a.store.SaveForwardingCheckSent(ctx, workspaceID, target.ChannelID, code, sentAt); err != nil {
		return nil, err
	}
	return map[string]any{"sent_to": target.SupportAddress, "sent_at": sentAt}, nil
}

// forwardingCheckMessage is the email a person may see in their support mailbox, so it says what it is.
func (a *API) forwardingCheckMessage(supportAddress, code string, at time.Time) ([]byte, error) {
	id, err := email.NewMessageID(a.config.Email.MailFromDomain)
	if err != nil {
		return nil, err
	}
	return email.Compose(email.Outgoing{FromName: "Colliedesk", FromAddress: serverSender(a.config), ToAddress: supportAddress,
		Subject: "Colliedesk forwarding check " + code, MessageID: id, Date: at.Truncate(time.Second), Standalone: true,
		Body: "Colliedesk sent this email because someone on your team selected Check forwarding.\n\n" +
			"If " + supportAddress + " forwards to Colliedesk, this message comes back by itself and the setup page says so. You do not need to reply or forward it.\n\n" +
			"If the setup page still waits, this mailbox receives email but does not forward it yet: open its forwarding settings and turn forwarding on.\n\n" +
			"Check code: " + code + "\n"})
}
