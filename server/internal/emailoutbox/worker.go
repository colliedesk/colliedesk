// Package emailoutbox is the email channel's sender: it sends queued replies through SMTP, or through
// the channel's connected mailbox (Gmail, Microsoft 365). The shared outbox worker (channels/outbox) claims, retries
// and backs off; Worker runs it with this sender, for the server and the tests of email delivery.
package emailoutbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/colliedesk/colliedesk/server/internal/netguard"
	"io"
	"log/slog"
	"net/mail"
	"os"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/autoanswer"
	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/channels/outbox"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/google"
	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
	"github.com/colliedesk/colliedesk/server/internal/microsoft"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

const (
	defaultMaxAttempts = 8
	defaultLease       = 5 * time.Minute
	defaultBatchSize   = 20
	maxErrorLength     = 500
	defaultHourlyLimit = 300
	limitDeferral      = 10 * time.Minute
	// pauseDeferral is how often a paused workspace's replies are looked at again; resuming makes them due at once.
	pauseDeferral = 10 * time.Minute
)

// Sender hands one composed reply to a mail relay: to must accept it, a refused copy is skipped and
// returned.
type Sender interface {
	SendCopying(ctx context.Context, from, to string, copies []string, message []byte) ([]email.RefusedCopy, error)
}

// Options tune the worker; zero values use the defaults.
type Options struct {
	// Wake starts a round at once (outbox.Options.Wake).
	Wake        <-chan struct{}
	Now         func() time.Time
	MaxAttempts int
	Lease       time.Duration
	BatchSize   int
	Logger      *slog.Logger
	// FromPolicy and MailFromDomain choose the sending identity (see email.FromPolicyVerified).
	FromPolicy     string
	MailFromDomain string
	// ReceivesPlatformReplies is set when this server takes mail for MailFromDomain (its forwarder has
	// MAIL_FROM_INBOUND_SECRET). Only then may Reply-To name a platform reply address.
	ReceivesPlatformReplies bool
	// Storage holds the files attached to replies; without it a reply with files fails permanently.
	Storage attachments.Storage
	// HourlyLimit caps replies sent per workspace per hour; zero uses the default.
	HourlyLimit int
	// Google sends the replies of workspaces that connected Gmail; nil fails them with the reason.
	Google *google.Config
	// Microsoft sends the replies of channels that connected Microsoft 365; nil fails them with the reason.
	Microsoft *microsoft.Config
	// SwitchedOff names the mailbox providers (google, microsoft) the operator switched off: their replies
	// wait, with the reason, and are sent once the provider is on again. The keep-alive still runs.
	SwitchedOff map[string]bool
	// AppOrigin is the server's public address, where the links of a rating request (/r/<token>) and of a reply
	// AI sent by itself (/f/<token>) lead unless the team's own domain serves them (linkOrigin); one a customer cannot open (empty, localhost, a private address) leaves the links out,
	// and the lines still say AI wrote the reply and how to reach a person. PrivateNetwork (the operator's
	// ai.allow_private_base_urls: a server on a network of its own, or a test) counts a private one.
	AppOrigin      string
	PrivateNetwork bool
}

// Worker drains the email outbox.
type Worker struct {
	store   *store.Store
	sender  Sender
	options Options
}

// New builds a worker over the store and sender. A nil sender (no SMTP relay) still sends through a
// connected mailbox.
func New(st *store.Store, sender Sender, options Options) *Worker {
	if options.Now == nil {
		options.Now = func() time.Time { return time.Now().UTC() }
	}
	if options.MaxAttempts <= 0 {
		options.MaxAttempts = defaultMaxAttempts
	}
	if options.Lease <= 0 {
		options.Lease = defaultLease
	}
	if options.BatchSize <= 0 {
		options.BatchSize = defaultBatchSize
	}
	if options.Logger == nil {
		options.Logger = slog.Default()
	}
	if options.HourlyLimit <= 0 {
		options.HourlyLimit = defaultHourlyLimit
	}
	if options.FromPolicy == "" {
		options.FromPolicy = email.FromPolicyVerified
	}
	return &Worker{store: st, sender: sender, options: options}
}

// Backoff is the wait after the given failed attempt: 30s, 1m, 2m, ... capped at one hour.
func Backoff(attempt int) time.Duration { return outbox.Backoff(attempt) }

// worker is the shared outbox worker that sends email through w.
func (w *Worker) worker() *outbox.Worker {
	return outbox.New(w.store, outbox.Options{Wake: w.options.Wake, Now: w.options.Now, MaxAttempts: w.options.MaxAttempts, Lease: w.options.Lease,
		BatchSize: w.options.BatchSize, Logger: w.options.Logger, Senders: map[channels.Type]channels.OutboundPart{domain.ChannelEmail: w}})
}

// ProcessDue sends every due delivery once and returns how many were attempted.
func (w *Worker) ProcessDue(ctx context.Context) (int, error) { return w.worker().ProcessDue(ctx) }

// Run processes the outbox every interval until the context ends.
func (w *Worker) Run(ctx context.Context, interval time.Duration) { w.worker().Run(ctx, interval) }

// emailHost is what the email channel needs of the store that queues a reply.
type emailHost interface {
	PrepareEmailReply(ctx context.Context, tx pgx.Tx, request channels.PrepareRequest) (channels.Prepared, error)
}

// Prepare fixes the reply's Message-ID and reply token and applies the trial's rules, in the
// transaction that stores it.
func (w *Worker) Prepare(ctx context.Context, tx pgx.Tx, request channels.PrepareRequest) (channels.Prepared, error) {
	host, ok := request.Host.(emailHost)
	if !ok {
		return channels.Prepared{}, errors.New("the email channel needs the store to queue a reply")
	}
	return host.PrepareEmailReply(ctx, tx, request)
}

// Send sends one claimed reply through SMTP or a connected mailbox.
func (w *Worker) Send(ctx context.Context, out channels.Outbound, kit channels.SendKit) channels.SendResult {
	sender := *w
	if host, ok := kit.Host().(*store.Store); ok {
		sender.store = host
	}
	item, err := sender.store.EmailDelivery(ctx, out.WorkspaceID, out.DeliveryID, out.Attempt)
	if err != nil {
		sender.options.Logger.Warn("load email delivery", "workspace", out.WorkspaceID, "error", err)
		return channels.Failed("The reply could not be loaded for sending.")
	}
	return sender.deliver(ctx, item)
}

// linkOrigin is where the customer's links of the email lead: the custom domain of the conversation's help
// center while a customer can open it (store.CustomerLinkHost), else the server's own address, which opens
// every link.
func (w *Worker) linkOrigin(ctx context.Context, item store.Delivery) string {
	host, err := w.store.CustomerLinkHost(ctx, item.WorkspaceID, item.MessageID)
	if err != nil {
		w.options.Logger.Error("find the help center domain for a customer's link", "workspace", item.WorkspaceID, "error", err)
		host = ""
	}
	if host == "" {
		return strings.TrimRight(w.options.AppOrigin, "/")
	}
	return helpcenter.SiteURL(w.options.AppOrigin, "", "", host)
}

// withFeedback writes the feedback link of a reply AI sent by itself into the delivery (#281). Without it the
// reply still goes, with its line saying AI wrote it.
func (w *Worker) withFeedback(ctx context.Context, item *store.Delivery) {
	// A customer could not open a link to a server without a public address (#281: such a server never sends
	// by itself, and a reply sent before APP_ORIGIN changed keeps its line to reach a person).
	if !item.AutoReplied || item.AutoDraftID == "" || !netguard.LinkableOrigin(w.options.AppOrigin, w.options.PrivateNetwork) {
		return
	}
	token, err := w.store.AutoAnswerFeedbackToken(ctx, item.WorkspaceID, item.AutoDraftID)
	if err != nil {
		w.options.Logger.Error("make the feedback link of a reply AI sent", "error", err)
		return
	}
	item.FeedbackURL = w.linkOrigin(ctx, *item) + "/f/" + token
}

// autoAnswerFooter is what the email of a reply AI sent says under it, in the primary help center's
// language: AI wrote it from the team's articles, the two links (#281 Q14), and always the way to a person.
func autoAnswerFooter(item store.Delivery) string {
	words := autoanswer.TextFor(item.AutoAnswerLocale)
	footer := "\n\n--\n" + fmt.Sprintf(words.Written, item.WorkspaceName)
	if item.FeedbackURL == "" {
		// Every reply AI sends says how to reach a person, link or not (owner decision 29/11/2026).
		return footer + "\n" + words.ReachPerson
	}
	return footer + "\n" + words.Question + "\n" + words.HelpedLink + "\n" + item.FeedbackURL + "?v=helped\n" +
		words.DidntLink + "\n" + item.FeedbackURL + "?v=didnt\n" + words.ReplyAnyway
}

// withSurvey writes the page of a rating request into the delivery (#120): the email carries its two links,
// never the database. A server whose address a customer cannot open no longer sends one.
func (w *Worker) withSurvey(ctx context.Context, item *store.Delivery) error {
	if item.SurveyID == "" {
		return nil
	}
	if !netguard.LinkableOrigin(w.options.AppOrigin, w.options.PrivateNetwork) {
		return errNoSurveyLinks
	}
	token, err := w.store.SatisfactionToken(ctx, item.WorkspaceID, item.SurveyID)
	if err != nil {
		return err
	}
	item.SurveyURL = w.linkOrigin(ctx, *item) + "/r/" + token
	return nil
}

var errNoSurveyLinks = errors.New("This server has no public address, so the rating request cannot carry its links: whoever runs it sets APP_ORIGIN.")

func (w *Worker) deliver(ctx context.Context, item store.Delivery) channels.SendResult {
	w.withFeedback(ctx, &item)
	if err := w.withSurvey(ctx, &item); errors.Is(err, errNoSurveyLinks) {
		return channels.Failed(err.Error())
	} else if err != nil {
		return channels.Retry(truncate(err.Error()))
	}
	if item.SupportAddress == "" {
		return channels.Failed("The email channel is not connected.")
	}
	if item.EmailPaused {
		result := channels.Defer(w.options.Now().Add(pauseDeferral), domain.EmailPausedDeliveryNote)
		result.HeldByPause = true
		return result
	}
	sent, err := w.store.CountSentSince(ctx, item.WorkspaceID, w.options.Now().Add(-time.Hour))
	if err != nil {
		return channels.Retry(truncate(err.Error()))
	}
	if sent >= w.options.HourlyLimit {
		return channels.Defer(w.options.Now().Add(limitDeferral),
			fmt.Sprintf("Waiting: this workspace reached its hourly limit of %d emailed replies.", w.options.HourlyLimit))
	}
	if provider, ok := domain.MailboxProviderOf(item.Transport); ok {
		return w.deliverMailbox(ctx, item, provider)
	}
	if w.sender == nil {
		return channels.Failed("Outgoing email is not configured on this server: ask whoever runs it to set up outgoing email.")
	}
	from, envelope, ok := w.identity(item)
	if !ok {
		return channels.Failed("Verify the support address domain in Settings before replies can be emailed.")
	}
	files, err := w.loadFiles(ctx, item)
	if errors.Is(err, errFileMissing) {
		return channels.Failed(truncate(err.Error()))
	}
	if err != nil {
		return channels.Retry(truncate(err.Error()))
	}
	copies, unusable := usableCopies(item.CC)
	message, err := w.compose(item, from, copies, files)
	if err != nil {
		return channels.Failed(truncate(err.Error()))
	}
	refused, sendErr := w.sender.SendCopying(ctx, envelope, item.ContactEmail, copies, message)
	switch {
	case sendErr == nil:
		return channels.Sent(truncate(missedCopies(append(unusable, refused...))))
	case email.IsPermanent(sendErr):
		return channels.Failed(truncate(sendErr.Error()))
	default:
		return channels.Retry(truncate(sendErr.Error()))
	}
}

// compose renders the reply from the given identity. Reply-To carries the conversation token on every
// transport, so the customer's answer threads even when a relay or Gmail rewrites our Message-ID.
func (w *Worker) compose(item store.Delivery, from mail.Address, copies []string, files []email.File) ([]byte, error) {
	body := item.Body
	if item.AutoReplied {
		body += autoAnswerFooter(item)
	}
	if item.SurveyURL != "" {
		body = store.SatisfactionEmailText(item.AutoAnswerLocale, item.Subject, item.SurveyURL)
	}
	return email.Compose(email.Outgoing{Files: files, AutoReplied: item.AutoReplied,
		FromName: from.Name, FromAddress: from.Address, ReplyTo: w.replyTo(item),
		ReplyToName: item.SenderName,
		ToName:      item.ContactName, ToAddress: item.ContactEmail, Cc: copies, Subject: item.Subject, Body: body,
		MessageID: item.EmailMessageID, InReplyTo: item.InReplyTo, References: item.References, Date: w.options.Now(), Opening: item.Opening,
	})
}

// replyTo is where the customer's answer goes: the support address with the conversation token. Until
// mail has reached the channel through the support mailbox, that mailbox may still forward to the old
// help desk, so a server that receives mail for its platform mail domain asks for the answer at the
// conversation's platform reply address instead, which always reaches Colliedesk.
func (w *Worker) replyTo(item store.Delivery) string {
	if !item.Forwarded && w.options.ReceivesPlatformReplies && w.options.MailFromDomain != "" && item.ReplyToken != "" {
		return email.PlatformReplyTo(item.ReplyToken, w.options.MailFromDomain)
	}
	return email.PlusAddress(item.SupportAddress, item.ReplyToken)
}

// usableCopies splits a stored Cc list into the addresses a message can carry and the rest, which are
// reported instead of failing the reply to the customer.
func usableCopies(cc []string) ([]string, []email.RefusedCopy) {
	var usable []string
	var unusable []email.RefusedCopy
	for _, address := range cc {
		if email.ValidAddress(address) {
			usable = append(usable, address)
		} else {
			unusable = append(unusable, email.RefusedCopy{Address: address, Reason: "not a plain email address"})
		}
	}
	return usable, unusable
}

// missedCopies describes the copied addresses a sent reply did not reach; empty when it reached all.
func missedCopies(missed []email.RefusedCopy) string {
	if len(missed) == 0 {
		return ""
	}
	parts := make([]string, len(missed))
	for i, copy := range missed {
		parts[i] = copy.Address + " (" + copy.Reason + ")"
	}
	return "Sent to the customer, but not to: " + strings.Join(parts, "; ")
}

// errFileMissing marks a file that is gone or no longer matches its checksum: permanent for the delivery.
var errFileMissing = errors.New("attached file is unusable")

// loadFiles reads the reply's files from storage. A file that is gone is permanent: sending the reply
// without it would reach the customer as a text-only message the agent did not write.
func (w *Worker) loadFiles(ctx context.Context, item store.Delivery) ([]email.File, error) {
	files := make([]email.File, 0, len(item.Files))
	for _, stored := range item.Files {
		if w.options.Storage == nil {
			return nil, fmt.Errorf("%w: attachment storage is not configured, so %q cannot be sent", errFileMissing, stored.Filename)
		}
		data, err := readStored(ctx, w.options.Storage, stored.StorageKey)
		switch {
		case errors.Is(err, os.ErrNotExist):
			return nil, fmt.Errorf("%w: %q is no longer in attachment storage, so the reply was not sent", errFileMissing, stored.Filename)
		case err != nil:
			return nil, fmt.Errorf("read attachment %q: %w", stored.Filename, err)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != stored.SHA256 {
			return nil, fmt.Errorf("%w: %q in attachment storage does not match what was uploaded, so the reply was not sent", errFileMissing, stored.Filename)
		}
		files = append(files, email.File{Filename: stored.Filename, ContentType: stored.ContentType, Data: data})
	}
	return files, nil
}

func readStored(ctx context.Context, storage attachments.Storage, key string) ([]byte, error) {
	body, err := storage.Open(ctx, key)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return io.ReadAll(io.LimitReader(body, attachments.MaxOutgoingBytes+1))
}

// identity returns the From header and envelope sender. A shared relay may send as the support address
// only for a verified domain; otherwise it sends from the platform domain and keeps the support address
// in Reply-To, so the customer's reply still reaches the workspace and threads.
func (w *Worker) identity(item store.Delivery) (mail.Address, string, bool) {
	if w.options.FromPolicy == email.FromPolicyAny || item.DomainVerified {
		return mail.Address{Name: item.SenderName, Address: item.SupportAddress}, item.SupportAddress, true
	}
	if w.options.MailFromDomain == "" || item.ReplyToken == "" {
		return mail.Address{}, "", false
	}
	address := email.PlatformReplyFrom(item.ReplyToken, item.EmailMessageID, w.options.MailFromDomain)
	return mail.Address{Name: item.SenderName, Address: address}, address, true
}

func truncate(value string) string {
	if len(value) <= maxErrorLength {
		return value
	}
	return strings.ToValidUTF8(value[:maxErrorLength], "") + "…"
}
