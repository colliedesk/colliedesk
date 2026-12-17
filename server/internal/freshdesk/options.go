package freshdesk

import (
	"context"
	"crypto/x509"
	"io"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
)

// Mode chooses what one run covers.
type Mode int

const (
	// ModeFull is the whole account, checked against independent totals: the only run whose report
	// can be OK. It is the zero value, so the CLI runs it.
	ModeFull Mode = iota
	// ModeRecent imports the tickets updated since Options.Since, newest first, and leaves everything
	// account-wide to a full run that follows: the knowledge base, the contact and saved-reply lists,
	// the id probe and the totals. Its report is interim, never OK. The in-app import runs it first so
	// a team can work on recent tickets while the rest arrives.
	ModeRecent
	// ModeSync is one pass of keeping a workspace in sync with Freshdesk after its import (#98): the
	// tickets updated since Options.Since, oldest first, plus the tickets of the account that failed
	// before, at most SyncMaxTickets changed tickets or SyncMaxDuration a pass. It lists nothing
	// account-wide but the agents: a new contact's company and a ticket's time entries are read by id.
	// Report.ListedUpTo is where the next pass lists from; Report.More says the pass stopped early.
	// Its report is interim, never OK.
	ModeSync
)

// Sync pass limits (ModeSync): what one pass does at most before it ends and the next starts.
const (
	DefaultSyncMaxTickets  = 200
	DefaultSyncMaxDuration = 5 * time.Minute
	// syncFailedRetries is how many failed tickets of the account a pass tries again.
	syncFailedRetries = 100
)

// Options configures one import run.
type Options struct {
	Mode          Mode
	WorkspaceSlug string
	// BaseURL is the account root, for example https://acme.freshdesk.com.
	BaseURL string
	APIKey  string
	// Since limits tickets to those updated at or after this instant.
	Since *time.Time
	// SyncMaxTickets and SyncMaxDuration bound a ModeSync pass; zero means the defaults.
	SyncMaxTickets  int
	SyncMaxDuration time.Duration
	// LastTicketID is the highest ticket number the operator sees in
	// Freshdesk; the id probe always covers at least this far.
	LastTicketID int64
	DryRun       bool
	// IncludePersonalCannedResponses also imports canned responses from personal folders. They become
	// shared with the whole workspace, so the default leaves them out and lists their ids.
	IncludePersonalCannedResponses bool
	// Origin (APP_ORIGIN) and HelpCenterDomain (HELP_CENTER_DOMAIN) give the help center's address
	// (helpcenter.SiteURL), which old Freshdesk help center links in imported articles and saved replies
	// are pointed at. Without Origin no link is rewritten and the links report is UNVERIFIED.
	Origin, HelpCenterDomain string
	// OldHelpCenterDomain is the old Freshdesk help center's own custom domain (OldHelpCenterHost), for
	// example support.acme.com: its /support/ links are this account's, like the account domain's.
	OldHelpCenterDomain string
	// SystemMail is true when the server can send its own email (SMTP and MAIL_FROM_DOMAIN): the help
	// center's request form needs it for the confirmation link, so without it the import does not turn
	// the form on (portal-request-form.go).
	SystemMail bool
	// Storage receives attachment bytes; not needed for a dry run.
	Storage attachments.Storage
	// Sleep waits between rate-limited requests; tests replace it.
	Sleep func(context.Context, time.Duration) error
	// MaxTicketPages is the list-endpoint page cap (Freshdesk: 300 pages).
	MaxTicketPages int
	// RateLimitPause is the wait after a response reports zero remaining calls.
	RateLimitPause time.Duration
	// ReserveRateLimit leaves part of the account's API limit to the customer's other integrations:
	// the run pauses once X-Ratelimit-Remaining falls to max(10, 20 % of X-Ratelimit-Total) instead of
	// zero. The in-app import sets it; the CLI, watched by an operator, does not.
	ReserveRateLimit bool

	// Cloud is true on Colliedesk Cloud, the only place a trial exists. A self-hosted run still
	// moves the stored end (nothing reads it) but reports nothing about it.
	Cloud bool
	// PaidStorageBytes replaces the attachment cap of every plan that counts imports when above zero; tests
	// use a small one.
	PaidStorageBytes int64
	// PlansOnSale are the plans the server sells; a storage refusal names the next one with more storage.
	PlansOnSale []string
	// MilestoneByCaller leaves the import_finished milestone to the caller, which writes it in the transaction
	// that ends its own record of the run (the in-app job). Without it the importer writes the milestone after
	// the run and returns the error when that fails: the command line is operator-facing.
	MilestoneByCaller bool
	// Now is the clock of the trial extension; nil means time.Now.
	Now func() time.Time

	// Progress receives one-line progress messages (the CLI passes stderr); nil is silent.
	Progress io.Writer
	// ProgressInterval is the minimum time between counter lines; default 30 s.
	ProgressInterval time.Duration
	// OnProgress receives every phase start, counter and rate-limit wait, unthrottled and outside any
	// lock of the run. The id probe calls it from several goroutines at once.
	OnProgress func(ProgressEvent)

	hooks testHooks
}

// testHooks are set only by tests (export_test.go).
type testHooks struct {
	rootCAs   *x509.CertPool
	allowDial map[string]bool
	// imageHosts are hosts (host:port) the fake servers answer on; the importer treats them as Freshdesk-hosted.
	imageHosts              map[string]bool
	apiTimeout, idleTimeout time.Duration
	probeAhead              int
}
