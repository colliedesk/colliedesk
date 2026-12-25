// Package invitemail emails each invited person their own link (docs/user/invites.md), from the platform
// address. Invites only queue the emails, so no press waits for the mail relay; the link is made when the
// email goes (auth.ClaimInviteEmail).
package invitemail

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/mailgate"
	"golang.org/x/text/unicode/norm"
)

// Mailer hands one composed message of a workspace to the mail relay; a sandbox sends none.
type Mailer = mailgate.Mailer

// Sender emails what invites queued.
type Sender struct {
	Auth   *auth.Service
	Mailer Mailer
	// From is the platform sender address (noreply@MAIL_FROM_DOMAIN).
	From string
	// Hosted is whether strangers sign up on this server (billing is on): a name that names a well-known
	// brand then stays out of the email.
	Hosted bool
	Logger *slog.Logger
}

// AbandonedAfter is how long a claim may stay sending before another round takes it again: longer than
// any send to the relay can take (email.SMTPTimeout), so a slow send is never sent twice.
const AbandonedAfter = 10 * time.Minute

// RunOnce sends what waits and returns how many emails went.
func (s Sender) RunOnce(ctx context.Context) (int, error) {
	logger := s.Logger
	if logger == nil {
		logger = slog.Default()
	}
	due, err := s.Auth.DueInviteEmails(ctx, AbandonedAfter, 200)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, item := range due {
		mail, claimed, err := s.Auth.ClaimInviteEmail(ctx, item, AbandonedAfter)
		if err != nil {
			return sent, err
		}
		if !claimed {
			continue
		}
		failed := s.send(ctx, mail)
		switch {
		case failed == nil:
			sent++
		case email.IsRefusal(failed):
			logger.Warn("invite email rejected for good", "workspace_id", mail.WorkspaceID)
		default:
			logger.Error("invite email not sent, will retry", "workspace_id", mail.WorkspaceID, "error", failed)
		}
		if err := s.Auth.SettleInviteEmail(context.WithoutCancel(ctx), mail, failed); err != nil {
			logger.Error("invite email not settled", "workspace_id", mail.WorkspaceID, "error", err)
		}
	}
	return sent, nil
}

func (s Sender) send(ctx context.Context, mail auth.InviteEmail) error {
	message, err := Compose(mail, s.From, time.Now(), s.Hosted)
	if err != nil {
		return err
	}
	return s.Mailer.Send(ctx, mail.WorkspaceID, s.From, []string{mail.To}, message)
}

// Compose is one invite email. The workspace, person and role names are typed by customers and reach a
// stranger's inbox, so a name that could be a link or a header gives way to the email or the slug.
func Compose(mail auth.InviteEmail, from string, date time.Time, hosted bool) ([]byte, error) {
	id, err := email.NewMessageID(from[strings.LastIndex(from, "@")+1:])
	if err != nil {
		return nil, err
	}
	inviter := shownName(mail.InviterName, mail.InviterEmail, hosted)
	workspace := shownName(mail.WorkspaceName, mail.Slug, hosted)
	var roles []string
	for _, role := range mail.Roles {
		if name := shownName(role, "", hosted); name != "" {
			roles = append(roles, name)
		}
	}
	who := inviter
	if inviter != mail.InviterEmail && mail.InviterEmail != "" {
		who = inviter + " (" + mail.InviterEmail + ")"
	}
	as := ""
	if len(roles) > 0 {
		as = " as " + strings.Join(roles, ", ")
	}
	body := who + " invited you to " + workspace + " on Colliedesk" + as + ".\n\n" +
		"Open this link to join:\n" + mail.Link + "\n\n" +
		"The link works once, until " + mail.ExpiresAt.UTC().Format("2 January 2006 at 15:04 UTC") + ".\n\n" +
		"If you did not expect this, ignore it. Nobody joins until you open the link."
	return email.Compose(email.Outgoing{FromName: "Colliedesk", FromAddress: from, ToAddress: mail.To,
		Subject: inviter + " invited you to " + workspace + " on Colliedesk", Body: body,
		MessageID: id, Date: date.UTC().Truncate(time.Second), Standalone: true})
}

// looksLikeAddress matches what a mail app turns into a link: a scheme, www., word.word or an IPv4 address.
var looksLikeAddress = regexp.MustCompile(`(?i)://|www\.|[\p{L}\p{M}\p{N}]\.\p{L}[\p{L}\p{M}]|\b\d{1,3}(\.\d{1,3}){3}\b`)

// asRead is name as a mail app or a browser may read it: compatibility forms unified, characters nobody
// sees dropped, and the ideographic full stop a dot.
func asRead(name string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.Is(unicode.Cf, r):
			return -1
		case r == '\u3002':
			return '.'
		}
		return r
	}, norm.NFKC.String(name))
}

const maxShownName = 60

// shownName is name as the email may show it, cut to 60 characters, or fallback.
func shownName(name, fallback string, hosted bool) string {
	clean, ok := domain.NormalizeHeaderName(name)
	if !ok || looksLikeAddress.MatchString(asRead(clean)) {
		return fallback
	}
	if _, brand := domain.DeniedBrand(clean); brand && hosted {
		return fallback
	}
	if utf8.RuneCountInString(clean) > maxShownName {
		clean = strings.TrimSpace(string([]rune(clean)[:maxShownName]))
	}
	return clean
}

// Run sends what waits every interval until the context ends.
func (s Sender) Run(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		if _, err := s.RunOnce(ctx); err != nil && ctx.Err() == nil {
			slog.Default().Error("invite emails", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
