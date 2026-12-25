// Package requestmail sends the emails of a help center's request pages (docs/user/help-center-requests.md):
// a request's confirmation link and a sign-in link of My requests, from the platform address, in the
// help center's language. The pages only queue them, so no page waits for the mail relay and a page
// answers the same whether or not an email goes.
package requestmail

import (
	"context"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
	"github.com/colliedesk/colliedesk/server/internal/mailgate"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// Mailer hands one composed message of a workspace to the mail relay; a sandbox sends none.
type Mailer = mailgate.Mailer

// Sender emails what the request pages queued.
type Sender struct {
	Store  *store.Store
	Mailer Mailer
	// From is the platform sender address (noreply@MAIL_FROM_DOMAIN).
	From string
	// Hosted is whether strangers sign up on this server (billing is on): a title that names a well-known
	// brand is then not the sender's name.
	Hosted bool
	Logger *slog.Logger
}

// AbandonedAfter is how long a claim may stay sending before another round takes it again: longer than
// any send to the relay can take (email.SMTPTimeout), so a slow send is never sent twice.
const AbandonedAfter = 10 * time.Minute

// Paths of the links below the address of the help center's pages.
const (
	ConfirmPath = "/requests/confirm/"
	SignInPath  = "/requests/sign-in/"
)

// RunOnce sends what waits and returns how many emails went.
func (s Sender) RunOnce(ctx context.Context) (int, error) {
	logger := s.Logger
	if logger == nil {
		logger = slog.Default()
	}
	due, err := s.Store.DueHelpCenterRequestEmails(ctx, AbandonedAfter, 200)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, item := range due {
		mail, claimed, err := s.Store.ClaimHelpCenterRequestEmail(ctx, item, AbandonedAfter)
		if err != nil {
			return sent, err
		}
		if !claimed {
			continue
		}
		status := s.send(ctx, mail, logger)
		if status == "sent" {
			sent++
		}
		if err := s.Store.SettleHelpCenterRequestEmail(context.WithoutCancel(ctx), item, status); err != nil {
			logger.Error("help center request email not settled", "workspace_id", item.WorkspaceID, "error", err)
		}
	}
	return sent, nil
}

// Link is the address an email links to: the page's confirmation or sign-in path with the token.
func Link(mail store.HelpCenterRequestEmail) string {
	path := SignInPath
	if mail.Kind == store.HelpCenterRequestEmailConfirm {
		path = ConfirmPath
	}
	return strings.TrimRight(mail.Page.Address, "/") + path + mail.Token
}

// Compose is the email of one queued link: from the help center's title at the platform address, with the
// help center's host and the link, and nothing the visitor typed. The host is the name when there is no
// title, when the title overrides the text direction, and, hosted (Sender.Hosted), when it names a
// well-known brand: anyone can have this email sent to a stranger's address.
func Compose(mail store.HelpCenterRequestEmail, from string, date time.Time, hosted bool) ([]byte, error) {
	id, err := email.NewMessageID(from[strings.LastIndex(from, "@")+1:])
	if err != nil {
		return nil, err
	}
	host := mail.Page.Address
	if parsed, err := url.Parse(mail.Page.Address); err == nil && parsed.Host != "" {
		host = parsed.Host
	}
	subject, body := helpcenter.RequestMail(mail.Page.Locale, mail.Kind == store.HelpCenterRequestEmailConfirm, mail.Page.Title, host, Link(mail))
	name := host
	if title, ok := domain.NormalizeHeaderName(helpcenter.RequestMailTitle(mail.Page.Title)); ok {
		if _, brand := domain.DeniedBrand(title); !brand || !hosted {
			name = title
		}
	}
	return email.Compose(email.Outgoing{FromName: name, FromAddress: from, ToAddress: mail.To, Subject: subject, Body: body,
		MessageID: id, Date: date.UTC().Truncate(time.Second), Standalone: true})
}

// send emails one link: sent, rejected for good, or "" when it failed for now (it goes again later, with
// a new token).
func (s Sender) send(ctx context.Context, mail store.HelpCenterRequestEmail, logger *slog.Logger) string {
	message, err := Compose(mail, s.From, time.Now(), s.Hosted)
	if err != nil {
		logger.Error("help center request email cannot be composed", "workspace_id", mail.WorkspaceID, "error", err)
		return "rejected"
	}
	switch err := s.Mailer.Send(ctx, mail.WorkspaceID, s.From, []string{mail.To}, message); {
	case err == nil:
		return "sent"
	case email.IsPermanent(err):
		logger.Warn("help center request email rejected for good", "workspace_id", mail.WorkspaceID)
		return "rejected"
	default:
		logger.Error("help center request email not sent, will retry", "workspace_id", mail.WorkspaceID, "error", err)
		return ""
	}
}

// Run sends what waits every interval until the context ends.
func (s Sender) Run(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		if _, err := s.RunOnce(ctx); err != nil && ctx.Err() == nil {
			slog.Default().Error("help center request emails", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
