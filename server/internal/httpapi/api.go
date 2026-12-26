package httpapi

import (
	"context"
	"errors"
	"github.com/colliedesk/colliedesk/server/internal/autofixworker"
	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/channels/channelemail"
	"github.com/colliedesk/colliedesk/server/internal/channels/hcrequest"
	"github.com/colliedesk/colliedesk/server/internal/channels/helpchat"
	"github.com/colliedesk/colliedesk/server/internal/channels/pipeline"
	"github.com/colliedesk/colliedesk/server/internal/channels/registry"
	"github.com/colliedesk/colliedesk/server/internal/channels/zalo"
	"github.com/colliedesk/colliedesk/server/internal/livechat"
	"github.com/colliedesk/colliedesk/server/internal/netguard"
	"github.com/colliedesk/colliedesk/server/internal/webhooks"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/autofix/githubsync"
	"github.com/colliedesk/colliedesk/server/internal/cloudauth"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/github"
	"github.com/colliedesk/colliedesk/server/internal/google"
	"github.com/colliedesk/colliedesk/server/internal/hcanalytics"
	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
	"github.com/colliedesk/colliedesk/server/internal/importjobs"
	"github.com/colliedesk/colliedesk/server/internal/intake"
	"github.com/colliedesk/colliedesk/server/internal/lifecycle"
	"github.com/colliedesk/colliedesk/server/internal/mailgate"
	"github.com/colliedesk/colliedesk/server/internal/mailimage"
	"github.com/colliedesk/colliedesk/server/internal/metaconversions"
	"github.com/colliedesk/colliedesk/server/internal/microsoft"
	"github.com/colliedesk/colliedesk/server/internal/pageview"
	"github.com/colliedesk/colliedesk/server/internal/polar"
	"github.com/colliedesk/colliedesk/server/internal/resend"
	"github.com/colliedesk/colliedesk/server/internal/serverconfig"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const sessionCookie = "colliedesk_session"

// Mailer hands one composed message of a workspace to the mail relay; a sandbox sends none.
type Mailer = mailgate.Mailer

type Config struct {
	Origin string
	// KBVideoMaxBytes (KB_VIDEO_MAX_BYTES) is the largest knowledge base video; 0 is
	// domain.MaxKBVideoBytes.
	KBVideoMaxBytes int64
	// HelpCenterDomain (HELP_CENTER_DOMAIN) gives each workspace the host name <slug>.<domain>: its root
	// leads to the desk's sign-in and its help center is under /help. Empty serves the help center on
	// <Origin>/help/<slug> only.
	HelpCenterDomain string
	// Version is the build stamped into the binary, reported by GET /api/v1/config; empty reports "dev".
	Version   string
	CloudAuth cloudauth.Config
	Email     email.Config
	// Google is the operator's OAuth client for connecting Gmail; with a setting missing, Gmail cannot be
	// connected and the settings name what is missing.
	Google google.Config
	// Microsoft is the operator's app registration for connecting Microsoft 365; with a setting missing,
	// Microsoft 365 cannot be connected and the settings name what is missing. It seals with Google.Keys.
	Microsoft microsoft.Config
	// GitHub is the operator's GitHub App that Autofix works through; with a setting missing, Autofix is
	// off and GET /api/v1/config names what is missing.
	GitHub github.Config
	// Cursor is Cursor's API for Autofix, shared with the worker of the process so they keep one call
	// budget. Nil uses Cursor itself; a Cursor without a Store gets the API's.
	Cursor *autofixworker.Cursor
	// ImportKeys holds the Freshdesk keys of in-app imports; the worker of the process shares it. Nil
	// makes one from Google.Keys (tests).
	ImportKeys *importjobs.Keys
	// AI is the server's AI provider and the rules for workspace providers (AI_SERVER_*,
	// AI_ALLOW_PRIVATE_BASE_URLS). Without its own key ring it seals keys with Google.Keys.
	AI          ai.Config
	Attachments attachments.Storage
	// MailImages fetches the remote images of incoming email for the image proxy; nil uses the
	// production fetcher (public addresses only). MailImageConcurrency caps fetches running at once
	// (default 8); more get 503 with Retry-After.
	MailImages *mailimage.Fetcher
	// MailImageConcurrency caps fetches running at once (default 8) and MailImageWorkspaceConcurrency the
	// share of one workspace (default 4). A request over the cap waits up to MailImageQueueWait (default
	// 10 s) for a slot, then gets 503 with Retry-After.
	MailImageConcurrency          int
	MailImageWorkspaceConcurrency int
	MailImageQueueWait            time.Duration
	// MailImageCacheBytes caps the image cache of one workspace (default 1 GiB, MAIL_IMAGE_CACHE_BYTES);
	// past it an image is served without being kept. The periodic sweep applies the same cap to the whole cache.
	MailImageCacheBytes int64
	// UploadTimeout is the longest one multipart message upload may take to arrive (default 3 minutes).
	UploadTimeout time.Duration
	// RequestPool, when set, runs workspace-scoped queries as a separate request login
	// (DATABASE_REQUEST_URL); nil runs them on the owner pool.
	RequestPool *pgxpool.Pool
	// Billing turns on Polar billing for the hosted cloud; the zero value leaves it off.
	Billing polar.Config
	// AlertEmail is the operator address told about a paid subscription that matches no workspace and about
	// a workspace whose email sending was paused for spam complaints (BILLING_ALERT_EMAIL). Empty, or without AlertMailer or Email.MailFromDomain, turns the alert off.
	AlertEmail  string
	AlertMailer Mailer
	// Now is the clock for the trial, the lock and plan limits; nil uses the system clock.
	Now func() time.Time
	// LookupTXT resolves DNS TXT records for domain verification; nil uses the system resolver.
	LookupTXT func(ctx context.Context, name string) ([]string, error)
	// LookupCNAME returns the end of a host name's CNAME chain, for the help center's custom domain
	// check; nil uses the system resolver.
	LookupCNAME func(ctx context.Context, host string) (string, error)
	// OAuthMetadataClient fetches the client ID metadata documents of AI apps; nil is the guarded client
	// (oauth-clients.go). Tests set one that reaches their local server.
	OAuthMetadataClient *http.Client
	// HelpCenterAddressTransport opens a custom domain's help center address after a DNS check proved
	// the claim; nil dials public addresses only and checks certificates (helpcenter.NewAddressTransport).
	HelpCenterAddressTransport http.RoundTripper
	// HelpCenterProbe fetches a help center page under a domain on trial (D12) and returns its HTTP status;
	// nil uses an HTTP client with a short timeout.
	HelpCenterProbe func(ctx context.Context, url string) (int, error)
	// MaxConcurrentExports caps workspace exports running at once on this server (default 2);
	// more get 429. ExportWriteTimeout is how long one write to a slow client may block
	// (default 60 s) before the export is aborted and its database connection released.
	MaxConcurrentExports int
	ExportWriteTimeout   time.Duration
	// ExportTimeout is the longest one export may run in total (default 2 h), however slowly the
	// client keeps reading.
	ExportTimeout time.Duration
	// TrustedProxies are the reverse proxies whose X-Forwarded-For is believed when finding the
	// client address of a sign-up or of a public web form submission (TRUSTED_PROXIES). Empty trusts
	// none: the peer address is the client.
	TrustedProxies []netip.Prefix
	// SignupHashKey keys the hashes of the sign-up records (SIGNUP_HASH_KEY, at least 32 bytes).
	SignupHashKey string
	// SignupDisabled turns cloud sign-up off (503 signup_unavailable) while its settings are missing;
	// serve sets it and logs why rather than refusing to start.
	SignupDisabled bool
	// InternalSignups marks the team's own sign-ups in the funnel (INTERNAL_SIGNUP_EMAILS, INTERNAL_SIGNUP_NETWORKS).
	InternalSignups InternalSignups
	// Random is the entropy for generated workspace slug suffixes; nil uses crypto/rand.
	Random io.Reader
	// Funnel receives the cloud's trial, activation (email channel, reply, teammate) and payment
	// events; nil records nothing.
	Funnel FunnelRecorder
	// Lifecycle is the trial email sequence of cloud sign-ups (#242): the operator console's Trials screen
	// reads it and sends its drafts through it. Nil reads only, and sends nothing.
	Lifecycle *lifecycle.Service
	// MetaConversions reports trials and first payments of sign-ups from Meta ads to Meta's Conversions API
	// (queued here, sent by metaconversions.Worker). Zero on a self-hosted server: it reports nothing.
	MetaConversions metaconversions.Config
	// ProductAnalytics is the PostHog project the web app reports to; nil (telemetry turned off
	// with DISABLE_TELEMETRY or DO_NOT_TRACK, or a development build) keeps it from loading.
	ProductAnalytics *ProductAnalytics
	// ProblemReportWorkspace is the slug of the workspace on this server that receives "Report a problem"
	// reports as conversations (PROBLEM_REPORT_WORKSPACE). Empty answers 404 not_configured, so the web app
	// offers a GitHub issue instead.
	ProblemReportWorkspace string
	// ExtraChannelTypes are channel types run after the registered ones; tests prove the frame with a
	// type no server ships (channeltest.Loopback). Each needs its channel_types row.
	ExtraChannelTypes []channels.Adapter
	// Zalo is where the Zalo type reaches Zalo; a test points it at a stand-in.
	Zalo zalo.Config
	// SwitchedOff are the features an operator switched off (serverconfig features.<name> = false). Their
	// settings and what they hold stay: the app hides them, the routes that use them answer 409 feature_off,
	// and what keeps their data whole (webhooks, inbound mail, keep-alive) runs on (feature-switches.go).
	SwitchedOff map[string]bool
	// PageViews receives an event for each public help center page a reader is served (the view counter,
	// kbviews); nil sends none. The process owns it, so it outlives a configuration reload.
	PageViews pageview.Consumer
	// Analytics sends the page views of workspaces that turned on help center analytics to their GA4 or
	// Plausible; the process owns it, and it is also in PageViews. nil leaves the settings editable but
	// sends nothing and refuses a test send.
	Analytics *hcanalytics.Sender
	// Carry is the state the APIs of one process share across configurations (re-serve); nil makes a new one.
	Carry *Carry
	// OperatorOrigin is OPERATOR_ORIGIN: the operator console's own host. Empty serves it at Origin/operator.
	OperatorOrigin string
	// Operators signs the operators of the server in; nil makes one with the Gmail key ring.
	Operators *auth.OperatorService
	// ServerConfig is the server's own configuration, for the operator console; CheckConfig builds a
	// snapshot the way serve does (nil checks nothing); Environ reads the process environment (bootstrap
	// and leftovers; nil reads nothing).
	ServerConfig *serverconfig.Store
	CheckConfig  func(serverconfig.Snapshot) error
	Environ      func(string) string
}

// ProductAnalytics names the PostHog project key and host the web app sends usage events to, and
// the realm ("cloud" or "self-hosted") its events carry.
type ProductAnalytics struct {
	Key   string
	Host  string
	Realm string
}

// FunnelRecorder takes one sign-up, activation or payment event of a workspace. Record must not block the
// request; telemetry.Funnel sends in the background.
type FunnelRecorder interface {
	Record(event, workspaceID string, properties map[string]any)
}

type Route struct {
	Method     string
	Pattern    string
	Permission string
}

type API struct {
	// githubSync is Autofix's GitHub App (nil while its settings are missing): the calls, the webhook and
	// the reconcile pass.
	githubSync *githubsync.Service
	// dispatches counts the fixes being sent to GitHub by goroutines of this process.
	dispatches *sync.WaitGroup
	// limits is true on the hosted cloud, where the trial, lock and agent cap apply.
	limits bool
	// helpChat bounds the help center's AI chat per client address.
	helpChat *helpChatLimiters
	// liveHub wakes live chat long-polls; live bounds the visitors' live chat requests.
	liveHub *livechat.Hub
	live    *liveChatLimiters
	config  Config
	// db and preview count, across workspaces, what an operator's change would do (numbers only).
	db      *database.DB
	preview *serverconfig.Preview
	// alerted dedupes the operator alert for paid subscriptions without a workspace.
	alerted *alertedSubscriptions
	auth    *auth.Service
	cloud   *cloudauth.Verifier
	// operatorCloud checks the operator console's cloud sign-ins: the same identity provider, but only
	// tokens issued to the console's origin (cloud_auth.authorized_parties is the app's and stays so).
	operatorCloud *cloudauth.Verifier
	store         *store.Store
	// pipeline runs what channels receive into the store (internal/channels).
	pipeline *pipeline.Pipeline
	// exports admits workspace exports; see exportLimiter.
	exports     *exportLimiter
	exportLinks *exportLinks
	// mailImageSigner signs the proxy addresses of remote email images; mailImageFetcher fetches them;
	// mailImageLimits bounds the fetches running at once.
	mailImageSigner  *mailimage.Signer
	mailImageFetcher *mailimage.Fetcher
	mailImageLimits  *mailImageLimiter
	// webForms limits the public web form per client address and workspace.
	webForms       *webFormLimiter
	webFormClients *webFormLimiter
	// helpCenterPages, helpCenterSearches and helpCenterVotes count each client address's help center
	// pages, searches and votes.
	helpCenterPages, helpCenterSearches *webFormLimiter
	helpCenterVotes                     *webFormLimiter
	helpCenterSuggestions               *webFormLimiter
	// requestSuggestions and requestsAvoided count each client address's articles asked for while
	// writing a request (a web form's), and its presses of "This answered my question" (both forms).
	requestSuggestions, requestsAvoided *webFormLimiter
	// helpCenterRequests counts each client address's posts to the request pages (a request, a sign-in
	// link), as the web form counts its submissions.
	helpCenterRequests *webFormLimiter
	helpCenter         *helpcenter.Site
	// liveChecks bounds the DNS checks the reverse proxy's certificate question starts.
	liveChecks *helpcenter.LiveChecks
	// certificateNotes lets the certificate question record a certificate once an hour per host name.
	certificateNotes *webFormLimiter
	// operatorSignIns limits the tries of operator links, tickets and client addresses.
	operatorSignIns, operatorSignInIPs *webFormLimiter
	// refusedLinks counts, per client address, the one-time links redeem and the invite preview refused.
	refusedLinks *webFormLimiter
	// helpCenterHostLookups counts each client address's lookups of host names the server does not know.
	helpCenterHostLookups *webFormLimiter
	// channelFileLookups counts each client address's requests for a channel type's public file.
	channelFileLookups *webFormLimiter
	// domainChecks limits how often agent tokens make the server look up DNS for one workspace.
	domainChecks *webFormLimiter
	// providerChecks limits the domain checks of one workspace that reach the email provider.
	providerChecks *webFormLimiter
	// cursorCalls limits the calls of one workspace a person makes reach Cursor (check, set the key),
	// so they cannot spend the call budget Cursor gives the key.
	cursorCalls *webFormLimiter
	// problemReports limits the problem reports one agent may file per hour.
	problemReports *webFormLimiter
	// oauth limits client registrations and remembers client ID metadata documents.
	oauth *oauthState
	// testMessages limits the test messages a workspace sends itself per hour.
	testMessages *webFormLimiter
	// forwardingChecks limits the forwarding checks a workspace sends its support mailboxes per hour.
	forwardingChecks *webFormLimiter
	// migrationRequests limits the Freshdesk migration requests a workspace sends per hour.
	migrationRequests *webFormLimiter
	// webhookTests limits the test events a workspace sends per minute; webhookSender sends them.
	webhookTests  *webFormLimiter
	webhookSender webhooks.Sender
	polar         *polar.Client
	// resend verifies sending domains through the provider; nil when RESEND_API_KEY is not set.
	resend   *resend.Client
	founding *foundingState
	now      func() time.Time
	// kbUploads serializes the parts of one video upload and bounds the parts a workspace sends at once.
	kbUploads *kbUploadGate
	// kbUploadStart lets one upload start at a time, so each disk check counts the uploads started
	// before it (the server runs as one process).
	kbUploadStart *sync.Mutex
	// imports starts and reads in-app imports; the worker in `collie serve` runs them.
	imports *importjobs.Service
	// ai reads and changes the workspace's AI providers and features.
	ai *ai.Service
	// cursor is config.Cursor, filled in.
	cursor *autofixworker.Cursor
	// mux serves every route; an approved agent request is replayed through it as the approver.
	mux *http.ServeMux
}

type routeSpec struct {
	Route
	handler http.HandlerFunc
}

type principalKey struct{}

// Server is the HTTP handler of the API. RefreshFounding is the one thing the process starts besides
// serving.
type Server struct {
	http.Handler
	api *API
}

// Operators signs in the operators of the server, for the operator MCP endpoint.
func (s *Server) Operators() *auth.OperatorService { return s.api.config.Operators }

// RunLive listens for live chat writes and wakes the waiting requests, until ctx ends. Every server
// generation of the process runs it; they share one hub, and a wake-up twice is harmless.
func (s *Server) RunLive(ctx context.Context) { s.api.liveHub.Run(ctx) }

// LiveHub is the hub of the live chat long-polls.
func (s *Server) LiveHub() *livechat.Hub { return s.api.liveHub }

// AI is the service of the workspaces' AI settings and task queue, which the worker of the process shares.
func (s *Server) AI() *ai.Service { return s.api.ai }

// Store is the API's store, which the AI worker sends the replies AI sends by itself through (#281).
func (s *Server) Store() *store.Store { return s.api.store }

// FoundingLeft is how many Founding places are left and whether that is known, for the trial emails.
func (s *Server) FoundingLeft() (int, bool) { return s.api.FoundingLeft() }

// TellOperatorOfMissedSubscriptions sends the new-subscription notices the webhook could not.
func (s *Server) TellOperatorOfMissedSubscriptions(ctx context.Context) {
	s.api.TellOperatorOfMissedSubscriptions(ctx)
}

// GitHubSync is Autofix's GitHub side (the reconcile pass, the repository check), nil while the server's
// GitHub App is not set up.
func (s *Server) GitHubSync() *githubsync.Service { return s.api.githubSync }

// IntakeHandler decides the intake cards of chat channels for the AI worker; a nil gate opens an action's
// gate only when the scope's readiness does (otherwise AI suggests and the rules apply).
func (s *Server) IntakeHandler(gate intake.Gate) ai.Handler {
	return s.api.intakeService().WithGate(gate).AIHandler()
}

// RefreshFounding counts the Founding slots at Polar and closes Founding when they are used up. It
// does nothing when billing is off.
func (s *Server) RefreshFounding(ctx context.Context) error { return s.api.refreshFounding(ctx) }

// Outbound is the outbound email policy of a configuration: whether replies can be emailed now and
// from which identity.
func Outbound(config Config) store.OutboundPolicy {
	return store.OutboundPolicy{
		// Switched off reads as not set up: the channel says it cannot send, and its replies wait in the outbox.
		GmailEnabled:     config.Google.Enabled() && !config.SwitchedOff[serverconfig.FeatureGmail],
		MicrosoftEnabled: config.Microsoft.Enabled() && !config.SwitchedOff[serverconfig.FeatureMicrosoft],
		Enabled:          config.Email.SMTP.Configured(),
		// The same condition as the email outbox worker serve runs (cmd/collie generation.go).
		Worker:                config.Email.SMTP.Configured() || config.Google.Enabled() || config.Microsoft.Enabled(),
		RequireVerifiedDomain: config.Email.FromPolicy != email.FromPolicyAny,
		FallbackDomain:        config.Email.MailFromDomain,
	}
}

// Channels is the registry of channel types a configuration runs. revoke, when given, revokes the
// mailbox grant of a removed email channel at its provider.
func Channels(config Config, outbound store.OutboundPolicy, helpChat helpchat.Config, revoke ...func(*store.SealedGrant, string, string)) *channels.Registry {
	email := channelemail.Config{TrustedAuthServID: config.Email.TrustedAuthServID,
		HostedMailDomain: config.Email.HostedMailDomain, PlatformForwarding: config.Email.PlatformInboundSecret != "",
		Cloud: config.Billing.Enabled(), Outbound: outbound, ServerSender: serverSender(config)}
	if len(revoke) > 0 {
		email.RevokeGrant = revoke[0]
	}
	zaloConfig := config.Zalo
	zaloConfig.Origin, zaloConfig.HostDomain = config.Origin, config.HelpCenterDomain
	// A help center's request channel shows the addresses of its pages, as the help center builds them.
	requests := hcrequest.Config{Address: func(ctx context.Context, tx pgx.Tx, workspaceID, helpCenterID string) (string, error) {
		site, found, err := store.HelpCenterSiteIn(ctx, tx, workspaceID, helpCenterID)
		if err != nil || !found {
			return "", err
		}
		return helpcenter.HelpCenterAddress(config.Origin, config.HelpCenterDomain, site), nil
	}}
	registered := registry.New(registry.Config{Email: email, HelpChat: helpChat, HelpCenterRequest: requests, Zalo: zaloConfig})
	if len(config.ExtraChannelTypes) == 0 {
		return registered
	}
	adapters := make([]channels.Adapter, 0, len(registered.Types())+len(config.ExtraChannelTypes))
	for _, kind := range registered.Types() {
		adapter, _ := registered.Adapter(kind)
		adapters = append(adapters, adapter)
	}
	extended, err := channels.NewRegistry(append(adapters, config.ExtraChannelTypes...)...)
	if err != nil {
		panic(err) // a programming error of the test that added the type
	}
	return extended
}

func New(pool *pgxpool.Pool, config Config) *Server {
	config.Origin = strings.TrimRight(config.Origin, "/")
	if config.LookupTXT == nil {
		config.LookupTXT = net.DefaultResolver.LookupTXT
	}
	if config.LookupCNAME == nil {
		config.LookupCNAME = net.DefaultResolver.LookupCNAME
	}
	if config.HelpCenterAddressTransport == nil {
		config.HelpCenterAddressTransport = helpcenter.NewAddressTransport()
	}
	outbound := Outbound(config)
	requestPool := config.RequestPool
	if requestPool == nil {
		requestPool = pool
	}
	db := database.NewSplit(pool, requestPool)
	clock := config.Now
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	// Billing switched off bills and locks no workspace; its subscriptions stay as they are (feature-switches.go).
	limits := config.Billing.Enabled() && !config.SwitchedOff[serverconfig.FeatureBilling]
	carry := config.Carry
	if carry == nil {
		carry = NewCarry(config)
	}
	api := &API{config: config, now: clock, limits: limits, exports: carry.exports, exportLinks: carry.exportLinks, webForms: carry.webForms, webFormClients: carry.webFormClients,
		domainChecks: carry.domainChecks, providerChecks: carry.providerChecks, cursorCalls: carry.cursorCalls, problemReports: carry.problemReports, oauth: carry.oauth,
		testMessages: carry.testMessages, forwardingChecks: carry.forwardingChecks, migrationRequests: carry.migrationRequests, webhookTests: carry.webhookTests,
		webhookSender: webhooks.NewSender(config.AI.AllowPrivateBaseURLs, nil, nil), helpCenterPages: carry.helpCenterPages, helpCenterSearches: carry.helpCenterSearches, helpCenterVotes: carry.helpCenterVotes, helpCenterSuggestions: carry.helpCenterSuggestions, helpCenterRequests: carry.helpCenterRequests,
		requestSuggestions: carry.requestSuggestions, requestsAvoided: carry.requestsAvoided,
		helpCenterHostLookups: carry.helpCenterHostLookups, channelFileLookups: carry.channelFileLookups, certificateNotes: carry.certificateNotes, operatorSignIns: carry.operatorSignIns, operatorSignInIPs: carry.operatorSignInIPs, refusedLinks: carry.refusedLinks, mailImageLimits: carry.mailImageLimits, liveChecks: carry.liveChecks,
		alerted: carry.alerted, kbUploads: carry.kbUploads, kbUploadStart: carry.kbUploadStart, dispatches: carry.dispatches, founding: carry.founding, helpChat: carry.helpChat,
		auth: auth.NewWithDB(db, config.Origin).WithWorkspaceHosts(config.HelpCenterDomain).WithClock(clock).WithPlanLimits(limits).WithPlansOnSale(config.Billing.PlansOnSale()),
		store: store.NewWithDB(db).WithObjects(config.Attachments).WithOutbound(outbound).WithClock(clock).WithPlanLimits(limits).WithPlansOnSale(config.Billing.PlansOnSale()).
			WithSealKeys(config.Google.Keys).WithHelpCenterHosts(config.Origin, config.HelpCenterDomain).WithArticleAboutLines(helpcenter.AboutLines()).
			WithSurveyLinks(netguard.LinkableOrigin(config.Origin, config.AI.AllowPrivateBaseURLs))}
	api.store = api.store.WithChannels(Channels(config, outbound, helpchat.Config{HelpCenterRoutes: api.helpChatRoutes(), HelpCenterAdditions: api.helpChatAdditions,
		ChatActive: func(ctx context.Context, tx pgx.Tx, workspaceID string) (bool, error) {
			return api.ai.ChatActiveIn(ctx, tx, workspaceID)
		}}, api.revokeSealed))
	api.pipeline = pipeline.New(api.store, clock)
	if carry.liveHub == nil {
		carry.liveHub = livechat.New(db)
	}
	api.liveHub, api.live = carry.liveHub, carry.live
	api.auth = api.auth.WithSignupKey(config.SignupHashKey)
	importKeys := config.ImportKeys
	if importKeys == nil {
		importKeys = importjobs.NewKeys(config.Google.Keys)
	}
	api.imports = importjobs.NewService(db, importKeys)
	api.imports.SetClock(clock)
	api.cursor = config.Cursor
	if api.cursor == nil {
		api.cursor = &autofixworker.Cursor{}
	}
	if api.cursor.Store == nil {
		api.cursor.Store = api.store
	}
	if api.cursor.Now == nil {
		api.cursor.Now = clock
	}
	aiConfig := config.AI
	if !aiConfig.Keys.Configured() {
		aiConfig.Keys = config.Google.Keys
	}
	aiConfig.PlanLimits = limits
	// Drafts reach auto only where something proves who sent an email (#281 Q3).
	aiConfig.ChecksSenders = config.Email.TrustedAuthServID != ""
	aiConfig.FeedbackLinks = netguard.LinkableOrigin(config.Origin, aiConfig.AllowPrivateBaseURLs)
	if config.SwitchedOff[serverconfig.FeatureAIServer] {
		if aiConfig.Server != nil {
			aiConfig.ServerOffLabel = aiConfig.Server.Label
		}
		aiConfig.Server, aiConfig.ServerOff = nil, true
	}
	if aiConfig.ChatGate == nil {
		aiConfig.ChatGate = carry.chatGate
	}
	api.ai = ai.NewService(db, aiConfig)
	api.ai.SetClock(clock)
	api.mailImageSigner = mailimage.NewSigner(api.mailImageKey())
	api.mailImageFetcher = config.MailImages
	if api.mailImageFetcher == nil {
		api.mailImageFetcher = mailimage.NewFetcher(mailimage.Options{})
	}
	if config.Email.ResendAPIKey != "" {
		api.resend = &resend.Client{APIKey: config.Email.ResendAPIKey, Base: config.Email.ResendAPIBase}
	}
	if config.Random != nil {
		api.auth = api.auth.WithRandom(config.Random)
	}
	if config.CloudAuth.Enabled() {
		api.cloud = cloudauth.New(config.CloudAuth)
		api.operatorCloud = cloudauth.New(config.CloudAuth.ForParty(api.operatorOrigin()))
	}
	if config.Billing.Enabled() {
		api.polar = polar.NewClient(config.Billing)
	}
	if config.GitHub.Enabled() {
		// serve checks the key first (github.Config.Check); a key that does not parse leaves Autofix off.
		if app, err := github.NewApp(config.GitHub); err == nil {
			api.githubSync = githubsync.New(api.store, app)
		} else {
			slog.Error("autofix: the GitHub App settings do not work", "error", err)
		}
	}
	if api.config.Operators == nil {
		base := strings.TrimRight(config.Origin, "/") + "/operator"
		if config.OperatorOrigin != "" {
			base = config.OperatorOrigin
		}
		api.config.Operators = auth.NewOperatorService(db, config.Google.Keys, base, func() bool { return api.hot().RequireTOTP }).WithClock(clock)
	}
	if api.config.ServerConfig == nil {
		api.config.ServerConfig = serverconfig.NewStore(db, config.Google.Keys, api.environ())
	}
	api.db, api.preview = db, serverconfig.NewPreview(db)
	api.helpCenter = api.newHelpCenter()
	mux := http.NewServeMux()
	api.mux = mux
	for _, route := range append(api.routeSpecs(), api.channelTypeRoutes()...) {
		if billingRoute(route.Route) && api.polar == nil {
			continue
		}
		if route.Pattern == resendWebhookPath && config.Email.ResendWebhookSecret == "" {
			continue
		}
		if route.Permission == auth.PermissionOperator {
			mux.Handle(route.Method+" "+route.Pattern, api.authorizeOperator(route.Route, route.handler))
			continue
		}
		if route.Pattern == "/api/v1/agent-requests/{id}/approve" || route.Pattern == "/api/v1/agent-requests/{id}/reject" {
			// The two approval routes serve both realms: the console names the operator realm, and a
			// workspace credential is never looked up for it (docs/internals/operator-console.md).
			workspace, operator := api.authorize(route.Route, route.handler), api.decideOperatorRequest(strings.HasSuffix(route.Pattern, "/approve"))
			mux.HandleFunc(route.Method+" "+route.Pattern, func(response http.ResponseWriter, request *http.Request) {
				if request.Header.Get("X-Colliedesk-Realm") == "operator" {
					operator(response, request)
					return
				}
				workspace(response, request)
			})
			continue
		}
		// The switch is checked before authorize: an agent token hears feature_off at once, never a request
		// filed for a person to approve into the same refusal.
		mux.Handle(route.Method+" "+route.Pattern, api.featureGate(route.Route, api.authorize(route.Route, route.handler)))
	}
	// A provider's own webhook this server has not set up (billing, Resend) is not there: without this,
	// the routes of the workspace's webhooks, which share the path, would answer 405 for it.
	mux.HandleFunc("POST /api/v1/webhooks/{provider}", http.NotFound)
	// The CORS preflight of the public web form is sent by the browser, never by an agent.
	mux.HandleFunc("OPTIONS "+webFormSubmitPattern, api.preflightWebForm)
	mux.HandleFunc("OPTIONS "+webFormChannelPattern, api.preflightWebForm)
	mux.HandleFunc("OPTIONS "+webFormSuggestPattern, api.preflightWebForm)
	mux.HandleFunc("OPTIONS "+webFormAvoidedPattern, api.preflightWebForm)
	api.mountOAuth(mux)
	return &Server{Handler: WithRequestID(api.observeTrial(api.channelFiles(mux))), api: api}
}

// observeTrial counts, while a trial change runs, the distinct client addresses this process sees, so the
// operator can tell whether trusted proxies read them right (one address for everyone is a sign they do not).
func (a *API) observeTrial(next http.Handler) http.Handler {
	if a.config.Carry == nil || a.config.Carry.Hot == nil {
		return next
	}
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if version := a.config.Carry.Hot.Trial(); version != 0 {
			a.config.Carry.trial.observe(version, clientIP(request, a.config.TrustedProxies))
		}
		next.ServeHTTP(response, request)
	})
}

func Routes() []Route {
	return []Route{
		{http.MethodGet, "/api/v1/config", auth.PermissionPublic},
		{http.MethodPost, "/api/v1/auth/cloud/exchange", auth.PermissionPublic},
		{http.MethodGet, cloudWorkspacesPath, auth.PermissionPublic},
		{http.MethodPost, cloudSignupPath, auth.PermissionPublic},
		{http.MethodPost, "/api/v1/auth/redeem", auth.PermissionPublic},
		{http.MethodGet, "/api/v1/auth/invite-preview", auth.PermissionPublic},
		{http.MethodPut, "/api/v1/auth/invite-opened", auth.PermissionPublic},
		{http.MethodPost, "/api/v1/operator/auth/redeem", auth.PermissionPublic},
		{http.MethodPost, "/api/v1/operator/auth/totp", auth.PermissionPublic},
		{http.MethodPost, "/api/v1/operator/auth/cloud", auth.PermissionPublic},
		{http.MethodGet, "/api/v1/operator/auth/me", auth.PermissionOperator},
		{http.MethodPost, "/api/v1/operator/auth/logout", auth.PermissionOperator},
		{http.MethodPost, "/api/v1/operator/tokens", auth.PermissionOperator},
		{http.MethodGet, "/api/v1/operator/status", auth.PermissionOperator},
		{http.MethodGet, "/api/v1/operator/config", auth.PermissionOperator},
		{http.MethodPatch, "/api/v1/operator/config", auth.PermissionOperator},
		{http.MethodPost, "/api/v1/operator/config/check", auth.PermissionOperator},
		{http.MethodGet, "/api/v1/operator/config/versions", auth.PermissionOperator},
		{http.MethodPost, "/api/v1/operator/config/versions/{id}/restore", auth.PermissionOperator},
		{http.MethodPost, "/api/v1/operator/config/trial/confirm", auth.PermissionOperator},
		{http.MethodPost, "/api/v1/operator/config/trial/revert", auth.PermissionOperator},
		{http.MethodGet, "/api/v1/operator/billing/products", auth.PermissionOperator},
		{http.MethodPost, "/api/v1/operator/billing/products", auth.PermissionOperator},
		{http.MethodPatch, "/api/v1/operator/billing/products/{id}", auth.PermissionOperator},
		{http.MethodGet, "/api/v1/operator/audit", auth.PermissionOperator},
		{http.MethodGet, "/api/v1/operator/requests", auth.PermissionOperator},
		{http.MethodGet, "/api/v1/operator/requests/{id}", auth.PermissionOperator},
		{http.MethodPost, "/api/v1/operator/requests/{id}/cancel", auth.PermissionOperator},
		{http.MethodGet, "/api/v1/operator/operators", auth.PermissionOperator},
		{http.MethodPost, "/api/v1/operator/operators", auth.PermissionOperator},
		{http.MethodDelete, "/api/v1/operator/operators/{id}", auth.PermissionOperator},
		{http.MethodDelete, "/api/v1/operator/sessions/{id}", auth.PermissionOperator},
		{http.MethodGet, "/api/v1/operator/trials", auth.PermissionOperator},
		{http.MethodGet, "/api/v1/operator/trials/activation", auth.PermissionOperator},
		{http.MethodPut, "/api/v1/operator/trials/{workspace_id}/pause", auth.PermissionOperator},
		{http.MethodDelete, "/api/v1/operator/trials/{workspace_id}/pause", auth.PermissionOperator},
		{http.MethodGet, "/api/v1/operator/lifecycle-emails", auth.PermissionOperator},
		{http.MethodPost, "/api/v1/operator/lifecycle-emails/{workspace_id}/{key}/send", auth.PermissionOperator},
		{http.MethodPost, "/api/v1/operator/lifecycle-emails/{workspace_id}/{key}/discard", auth.PermissionOperator},
		{http.MethodPost, "/api/v1/auth/logout", auth.PermissionSession},
		{http.MethodGet, "/api/v1/auth/me", auth.PermissionSession},
		{http.MethodGet, "/api/v1/auth/sessions", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/auth/sessions/{id}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/auth/tokens", auth.PermissionSession},
		{http.MethodPost, "/api/v1/auth/invites", auth.PermissionSession},
		{http.MethodGet, "/api/v1/auth/invites", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/auth/invites/{id}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/auth/invites/bulk", auth.PermissionSession},
		{http.MethodPost, "/api/v1/auth/invites/{id}/resend", auth.PermissionSession},
		{http.MethodGet, "/api/v1/conversations", auth.PermissionSession},
		{http.MethodPost, "/api/v1/conversations", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/conversations", auth.PermissionSession},
		{http.MethodGet, "/api/v1/conversations/{id}", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/conversations/{id}", auth.PermissionSession},
		{http.MethodPut, "/api/v1/conversations/spam", auth.PermissionSession},
		{http.MethodPut, "/api/v1/conversations/{id}/tags/{tagId}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/conversations/{id}/tags/{tagId}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/conversations/{id}/messages", auth.PermissionSession},
		{http.MethodPost, "/api/v1/conversations/{id}/messages", auth.PermissionSession},
		{http.MethodGet, "/api/v1/conversations/{id}/time-entries", auth.PermissionSession},
		{http.MethodPost, "/api/v1/conversations/{id}/time-entries", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/conversations/{id}/time-entries/{entryId}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/conversations/{id}/time-entries/{entryId}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/conversations/{id}/time-entries/{entryId}/restore", auth.PermissionSession},
		{http.MethodGet, "/api/v1/time-entries/report", auth.PermissionSession},
		{http.MethodGet, "/api/v1/time-entries/export.csv", auth.PermissionSession},
		{http.MethodPut, "/api/v1/conversations/{id}/presence", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/conversations/{id}/presence/{clientId}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/inbox/activity", auth.PermissionSession},
		{http.MethodGet, "/api/v1/live-chats", auth.PermissionSession},
		{http.MethodGet, "/api/v1/attachments/{id}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/attachments/{id}/thumbnail", auth.PermissionSession},
		{http.MethodGet, mailimage.ProxyPath, auth.PermissionSession},
		{http.MethodGet, "/api/v1/contacts", auth.PermissionSession},
		{http.MethodPost, "/api/v1/contacts", auth.PermissionSession},
		{http.MethodGet, "/api/v1/contacts/{id}", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/contacts/{id}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/contacts/{id}/merges", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/contacts/{id}/merges/{mergeId}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/agents", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/workspace/timezone", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/workspace/slug", auth.PermissionSession},
		{http.MethodGet, "/api/v1/conversation-number-series", auth.PermissionSession},
		{http.MethodPut, "/api/v1/conversation-number-series/{series}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/response-targets", auth.PermissionSession},
		{http.MethodPut, "/api/v1/response-targets", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/workspace/name", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/agents/me/timezone", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/agents/me/sla-alerts", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/agents/me/display-name", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/agents/{id}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/tags", auth.PermissionSession},
		{http.MethodPost, "/api/v1/tags", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/tags/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/tags/{id}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/saved-replies", auth.PermissionSession},
		{http.MethodPost, "/api/v1/saved-replies", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/saved-replies/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/saved-replies/{id}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/saved-replies/trash", auth.PermissionSession},
		{http.MethodPost, "/api/v1/saved-replies/{id}/restore", auth.PermissionSession},
		{http.MethodGet, "/api/v1/saved-replies/{id}/versions", auth.PermissionSession},
		{http.MethodPost, "/api/v1/saved-replies/{id}/versions/{version}/restore", auth.PermissionSession},
		{http.MethodPost, "/api/v1/conversations/{id}/saved-replies/{replyId}/apply", auth.PermissionSession},
		{http.MethodGet, "/api/v1/conversations/{id}/saved-reply-applications", auth.PermissionSession},
		{http.MethodPost, "/api/v1/saved-reply-applications/{id}/undo", auth.PermissionSession},
		{http.MethodGet, "/api/v1/saved-views", auth.PermissionSession},
		{http.MethodPost, "/api/v1/saved-views", auth.PermissionSession},
		{http.MethodGet, "/api/v1/saved-views/trash", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/saved-views/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/saved-views/{id}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/saved-views/{id}/restore", auth.PermissionSession},
		{http.MethodGet, "/api/v1/conversation-fields", auth.PermissionSession},
		{http.MethodPost, "/api/v1/conversation-fields", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/conversation-fields/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/conversation-fields/{id}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/conversations/{id}/fields", auth.PermissionSession},
		{http.MethodGet, "/api/v1/groups", auth.PermissionSession},
		{http.MethodPost, "/api/v1/groups", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/groups/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/groups/{id}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/rules", auth.PermissionSession},
		{http.MethodPost, "/api/v1/rules", auth.PermissionSession},
		{http.MethodGet, "/api/v1/rules/trash", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/rules/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/rules/{id}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/rules/{id}/restore", auth.PermissionSession},
		{http.MethodGet, "/api/v1/webhooks", auth.PermissionSession},
		{http.MethodPost, "/api/v1/webhooks", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/webhooks/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/webhooks/{id}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/webhooks/{id}/secret", auth.PermissionSession},
		{http.MethodPost, "/api/v1/webhooks/{id}/test", auth.PermissionSession},
		{http.MethodGet, "/api/v1/webhooks/{id}/deliveries", auth.PermissionSession},
		{http.MethodPost, "/api/v1/webhooks/{id}/deliveries/resend", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/collections", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/collections", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/collections/trash", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/kb/collections/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/kb/collections/{id}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/collections/{id}/restore", auth.PermissionSession},
		{http.MethodPut, "/api/v1/kb/order", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/articles", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/articles", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/articles/trash", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/articles/export.csv", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/articles/{id}", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/kb/articles/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/kb/articles/{id}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/articles/{id}/restore", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/articles/{id}/versions", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/articles/{id}/versions/{version}/restore", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/articles/{id}/ai-exclusion", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/kb/articles/{id}/ai-exclusion", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/articles/{id}/draft/publish", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/kb/articles/{id}/draft", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/articles/{id}/votes", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/articles/{id}/votes/reset", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/articles/{id}/conflicts", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/articles/{id}/conflicts/clear", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/articles/{id}/stats", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/articles/{id}/reviews", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/reviews/{id}/approve", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/articles/{id}/reviews", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/reviews", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/tags", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/reviews/{id}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/reviews/{id}/request-changes", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/reviews/{id}/withdraw", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/reviews/approve", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/articles/publish", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/articles/bulk", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/bulk-operations/{id}/undo", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/articles/{id}/translations/{locale}/reviews", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/articles/{id}/translations/{locale}/reviews", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/images", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/images/{id}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/images/import", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/media", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/kb/media/{id}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/media/trash", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/media/trash", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/media/trash-unused", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/media/restore", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/media/purge", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/kb/media/{id}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/media/{id}/restore", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/media/{id}/replace", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/media-replacements/{id}/undo", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/media-uploads", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/media-uploads", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/media-uploads/{id}", auth.PermissionSession},
		{http.MethodPut, "/api/v1/kb/media-uploads/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/kb/media-uploads/{id}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/media-uploads/{id}/complete", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/media/{id}", auth.PermissionSession},
		{http.MethodPut, "/api/v1/kb/media/{id}/poster", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/media/{id}/poster/{version}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/media/{id}/details", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/media/{id}/thumbnail", auth.PermissionSession},
		{http.MethodGet, "/api/v1/help-center", auth.PermissionSession},
		{http.MethodPut, "/api/v1/help-center", auth.PermissionSession},
		{http.MethodGet, "/api/v1/help-center/theme", auth.PermissionSession},
		{http.MethodPut, "/api/v1/help-center/theme", auth.PermissionSession},
		{http.MethodGet, "/api/v1/help-center/search-console", auth.PermissionSession},
		{http.MethodPut, "/api/v1/help-center/search-console", auth.PermissionSession},
		{http.MethodGet, "/api/v1/help-center/analytics", auth.PermissionSession},
		{http.MethodPut, "/api/v1/help-center/analytics", auth.PermissionSession},
		{http.MethodPost, "/api/v1/help-center/analytics/test", auth.PermissionSession},
		{http.MethodGet, "/api/v1/help-center/freshdesk-redirect", auth.PermissionSession},
		{http.MethodPost, "/api/v1/help-center/theme/check", auth.PermissionSession},
		{http.MethodGet, "/api/v1/help-center/domain", auth.PermissionSession},
		{http.MethodPut, "/api/v1/help-center/domain", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/help-center/domain", auth.PermissionSession},
		{http.MethodPost, "/api/v1/help-center/domain/check", auth.PermissionSession},
		{http.MethodPost, "/api/v1/help-center/theme/preview", auth.PermissionSession},
		{http.MethodGet, helpCenterTLSAskPath, auth.PermissionPublic},
		{http.MethodPost, "/api/v1/conversations/{id}/messages/{messageId}/retry", auth.PermissionSession},
		{http.MethodGet, "/api/v1/channels/email", auth.PermissionSession},
		{http.MethodPut, "/api/v1/channels/email", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/channels/email", auth.PermissionSession},
		{http.MethodPost, "/api/v1/channels/email/domain-verification", auth.PermissionSession},
		{http.MethodPost, "/api/v1/channels/email/inbound", auth.PermissionChannelInbound},
		{http.MethodPost, "/api/v1/channels/email/inbound/recipient", auth.PermissionChannelInbound},
		{http.MethodPost, "/api/v1/channels/email/secret", auth.PermissionSession},
		{http.MethodPost, gmailPath, auth.PermissionSession},
		{http.MethodDelete, gmailPath, auth.PermissionSession},
		{http.MethodGet, gmailCallbackPath, auth.PermissionPublic},
		{http.MethodGet, "/api/v1/billing", auth.PermissionSession},
		{http.MethodPost, "/api/v1/billing/checkout", auth.PermissionSession},
		{http.MethodPost, "/api/v1/billing/portal", auth.PermissionSession},
		{http.MethodPost, "/api/v1/billing/migration-request", auth.PermissionSession},
		{http.MethodGet, "/api/v1/trial-offer", auth.PermissionSession},
		{http.MethodPost, "/api/v1/trial-offer/accept", auth.PermissionSession},
		{http.MethodPost, polarWebhookPath, auth.PermissionPublic},
		{http.MethodPost, resendWebhookPath, auth.PermissionPublic},
		{http.MethodGet, foundingPath, auth.PermissionPublic},
		{http.MethodGet, "/api/v1/export", auth.PermissionSession},
		{http.MethodGet, "/api/v1/channels/web-form", auth.PermissionSession},
		{http.MethodPut, "/api/v1/channels/web-form", auth.PermissionSession},
		{http.MethodPost, webFormSubmitPattern, auth.PermissionPublic},
		{http.MethodPost, "/api/v1/export/link", auth.PermissionSession},
		{http.MethodGet, exportLinkPath + "{token}", auth.PermissionPublic},
		{http.MethodPost, "/api/v1/agent-requests/{id}/approve", auth.PermissionSession},
		{http.MethodPost, "/api/v1/agent-requests/{id}/reject", auth.PermissionSession},
		{http.MethodPost, problemReportPath, auth.PermissionSession},
		// The order is the contract fixture's: each case finds its job in the state it needs.
		{http.MethodGet, "/api/v1/imports", auth.PermissionSession},
		{http.MethodGet, "/api/v1/imports/{id}", auth.PermissionSession},
		{http.MethodPut, "/api/v1/imports/{id}/key", auth.PermissionSession},
		{http.MethodPost, "/api/v1/imports/{id}/cancel", auth.PermissionSession},
		{http.MethodPost, "/api/v1/imports/{id}/start", auth.PermissionSession},
		{http.MethodPost, "/api/v1/imports", auth.PermissionSession},
		{http.MethodGet, "/api/v1/imports/{id}/report", auth.PermissionSession},
		{http.MethodPost, "/api/v1/imports/{id}/undo", auth.PermissionSession},
		{http.MethodGet, "/api/v1/imports/{id}/people", auth.PermissionSession},
		{http.MethodPut, "/api/v1/imports/{id}/people/{externalId}/link", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/imports/{id}/people/{externalId}/link", auth.PermissionSession},
		{http.MethodPut, "/api/v1/imports/{id}/sync", auth.PermissionSession},
		{http.MethodPost, "/api/v1/imports/{id}/sync", auth.PermissionSession},
		{http.MethodPost, "/api/v1/imports/{id}/switch", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai", auth.PermissionSession},
		{http.MethodPost, "/api/v1/ai/providers", auth.PermissionSession},
		{http.MethodPost, "/api/v1/ai/models", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/ai/providers/{id}", auth.PermissionSession},
		{http.MethodPut, "/api/v1/ai/providers/{id}/key", auth.PermissionSession},
		{http.MethodPost, "/api/v1/ai/providers/{id}/check", auth.PermissionSession},
		{http.MethodPut, "/api/v1/ai/slots/{slot}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/ai/providers/{id}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai/usage", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai/lookup-servers", auth.PermissionSession},
		{http.MethodPost, "/api/v1/ai/lookup-servers", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/ai/lookup-servers/{id}", auth.PermissionSession},
		{http.MethodPut, "/api/v1/ai/lookup-servers/{id}/credential", auth.PermissionSession},
		{http.MethodPost, "/api/v1/ai/lookup-servers/{id}/check", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/ai/lookup-servers/{id}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai/lookup-calls", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai/procedures", auth.PermissionSession},
		{http.MethodPost, "/api/v1/ai/procedures", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai/procedures/{id}", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/ai/procedures/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/ai/procedures/{id}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/ai/procedures/{id}/restore", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai/procedures/{id}/versions", auth.PermissionSession},
		{http.MethodPost, "/api/v1/ai/procedures/{id}/versions/{version}/restore", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai/procedures/{id}/drafts", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai/procedures/suggestions/estimate", auth.PermissionSession},
		{http.MethodPost, "/api/v1/ai/procedures/suggestions", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/ai/procedures/suggestions/{id}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai/chat/usage", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai/chat/sessions", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai/chat/sessions/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/ai/chat/sessions/{id}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/ai/chat/preview", auth.PermissionSession},
		{http.MethodGet, "/api/v1/help-chat", auth.PermissionSession},
		{http.MethodPut, "/api/v1/help-chat/live", auth.PermissionSession},
		{http.MethodPut, "/api/v1/ai/automatic-limits", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai/backtests", auth.PermissionSession},
		{http.MethodPost, "/api/v1/ai/backtests", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai/backtests/estimate", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai/backtests/{id}", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/ai/backtests/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/ai/backtests/{id}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai/backtests/{id}/rows", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai/backtests/{id}/rows/{conversationId}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/ai/backtests/{id}/sorted", auth.PermissionSession},
		{http.MethodPost, "/api/v1/conversations/{id}/ai-drafts", auth.PermissionSession},
		{http.MethodGet, "/api/v1/conversations/{id}/ai-drafts", auth.PermissionSession},
		{http.MethodGet, "/api/v1/conversations/{id}/ai-drafts/{draftId}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/conversations/{id}/ai-drafts/{draftId}/discard", auth.PermissionSession},
		{http.MethodGet, "/api/v1/conversations/{id}/ai-triage", auth.PermissionSession},
		{http.MethodPost, "/api/v1/conversations/{id}/ai-triage", auth.PermissionSession},
		{http.MethodPost, "/api/v1/conversations/{id}/ai-triage/{suggestionId}/accept", auth.PermissionSession},
		{http.MethodPost, "/api/v1/conversations/{id}/ai-triage/{suggestionId}/dismiss", auth.PermissionSession},
		{http.MethodPost, "/api/v1/conversations/{id}/ai-triage/{suggestionId}/undo", auth.PermissionSession},
		{http.MethodGet, "/api/v1/results", auth.PermissionSession},
		{http.MethodGet, "/api/v1/results/report", auth.PermissionSession},
		{http.MethodGet, "/api/v1/results/report/export.csv", auth.PermissionSession},
		{http.MethodGet, "/api/v1/results/history", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/results/history", auth.PermissionSession},
		{http.MethodGet, "/api/v1/results/share-link", auth.PermissionSession},
		{http.MethodPost, "/api/v1/results/share-link", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/results/share-link", auth.PermissionSession},
		{http.MethodPost, "/api/v1/results/shared", auth.PermissionPublic},
		{http.MethodPatch, "/api/v1/agents/me/results-email", auth.PermissionSession},
		{http.MethodGet, "/api/v1/workspace/setup", auth.PermissionSession},
		{http.MethodPut, "/api/v1/agents/me/setup-guide", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/workspace/onboarding", auth.PermissionSession},
		{http.MethodPut, "/api/v1/workspace/setup/steps/{step}/dismissal", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/workspace/setup/steps/{step}/dismissal", auth.PermissionSession},
		{http.MethodPut, "/api/v1/agents/me/trial-emails", auth.PermissionSession},
		{http.MethodPut, "/api/v1/agents/me/kb-list-columns", auth.PermissionSession},
		{http.MethodPut, "/api/v1/agents/me/kb-editor", auth.PermissionSession},
		{http.MethodGet, "/api/v1/channels", auth.PermissionSession},
		{http.MethodPost, "/api/v1/channels", auth.PermissionSession},
		{http.MethodGet, "/api/v1/channels/events", auth.PermissionSession},
		{http.MethodGet, "/api/v1/channels/{id}", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/channels/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/channels/{id}", auth.PermissionSession},
		{http.MethodPut, "/api/v1/channels/{id}/credentials", auth.PermissionSession},
		{http.MethodPost, "/api/v1/channels/{id}/check", auth.PermissionSession},
		{http.MethodPost, "/api/v1/channels/{id}/held/replay", auth.PermissionSession},
		{http.MethodPost, "/api/v1/channels/{id}/held/discard", auth.PermissionSession},
		{http.MethodGet, "/api/v1/channels/{id}/ai", auth.PermissionSession},
		// The handler decides by the body: a token below its tier, or a raise, files a request.
		{http.MethodPut, channelAIRoute, auth.PermissionSession},
		{http.MethodPut, "/api/v1/ai/source-consents/{class}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/ai/source-consents/{class}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/channels/{id}/ai/intake/readiness", auth.PermissionSession},
		{http.MethodPost, "/api/v1/channels/{id}/ai/intake/evaluations", auth.PermissionSession},
		{http.MethodGet, "/api/v1/channels/{id}/ai/intake/evaluations", auth.PermissionSession},
		{http.MethodGet, "/api/v1/conversations/{id}/chat", auth.PermissionSession},
		{http.MethodGet, "/api/v1/channels/{id}/threads", auth.PermissionSession},
		{http.MethodGet, "/api/v1/channels/{id}/threads/{threadId}/items", auth.PermissionSession},
		{http.MethodGet, "/api/v1/channels/{id}/senders", auth.PermissionSession},
		{http.MethodGet, "/api/v1/channel-thread-items", auth.PermissionSession},
		{http.MethodGet, "/api/v1/intake/gatherings", auth.PermissionSession},
		{http.MethodGet, "/api/v1/intake/gatherings/{id}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/intake/gatherings/{id}/items/{itemId}/files/{index}", auth.PermissionSession},
		{http.MethodPost, intakeDecideRoute, auth.PermissionSession},
		{http.MethodPost, "/api/v1/intake/gatherings/{id}/requeue", auth.PermissionSession},
		{http.MethodGet, "/api/v1/intake/summary", auth.PermissionSession},
		{http.MethodGet, "/api/v1/intake/stats", auth.PermissionSession},
		{http.MethodGet, "/api/v1/conversations/{id}/intake", auth.PermissionSession},
		{http.MethodPost, "/api/v1/conversations/{id}/messages/move", auth.PermissionSession},
		{http.MethodGet, "/api/v1/conversations/{id}/message-moves", auth.PermissionSession},
		{http.MethodPost, "/api/v1/message-moves/{id}/undo", auth.PermissionSession},
		// One email channel or web form of several; the routes above without an id act on the default one.
		{http.MethodGet, "/api/v1/channels/{id}/email", auth.PermissionSession},
		{http.MethodPost, "/api/v1/channels/{id}/email/domain-verification", auth.PermissionSession},
		{http.MethodPost, "/api/v1/channels/{id}/email/secret", auth.PermissionSession},
		{http.MethodPost, channelGmailPath, auth.PermissionSession},
		{http.MethodDelete, channelGmailPath, auth.PermissionSession},
		{http.MethodPost, webFormChannelPattern, auth.PermissionPublic},
		// A web form's page while a visitor writes: the articles that may answer, and "This answered my question".
		{http.MethodPost, webFormSuggestPattern, auth.PermissionPublic},
		{http.MethodPost, webFormAvoidedPattern, auth.PermissionPublic},
		// Microsoft 365, beside Gmail: the default email channel, the callbacks, then one channel of several.
		{http.MethodPost, microsoftPath, auth.PermissionSession},
		{http.MethodDelete, microsoftPath, auth.PermissionSession},
		{http.MethodGet, microsoftCallbackPath, auth.PermissionPublic},
		{http.MethodGet, microsoftAdminConsentPath, auth.PermissionPublic},
		{http.MethodPost, channelMicrosoftPath, auth.PermissionSession},
		{http.MethodDelete, channelMicrosoftPath, auth.PermissionSession},
		// Autofix: what was sent to coding agents and where each fix is.
		{http.MethodGet, "/api/v1/autofix/status", auth.PermissionSession},
		{http.MethodGet, "/api/v1/autofix/fixes", auth.PermissionSession},
		{http.MethodGet, "/api/v1/autofix/fixes/{id}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/conversations/{id}/fixes", auth.PermissionSession},
		// Autofix settings: the GitHub App's installations and the connected repositories.
		{http.MethodGet, "/api/v1/autofix/settings", auth.PermissionSession},
		{http.MethodPost, "/api/v1/autofix/github/installations", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/autofix/github/installations/{id}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/autofix/github/installations/{id}/repositories", auth.PermissionSession},
		{http.MethodGet, autofixCallbackPath, auth.PermissionPublic},
		{http.MethodPost, "/api/v1/autofix/repos", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/autofix/repos/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/autofix/repos/{id}", auth.PermissionSession},
		{http.MethodPut, "/api/v1/autofix/repos/{id}/include-notes", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/autofix/repos/{id}/include-notes", auth.PermissionSession},
		{http.MethodPost, githubWebhookPath, auth.PermissionPublic},
		// Autofix: sending a conversation to a coding agent and a person's changes to its fix.
		{http.MethodPost, "/api/v1/conversations/{id}/fixes/preview", auth.PermissionSession},
		{http.MethodPost, "/api/v1/conversations/{id}/fixes", auth.PermissionSession},
		{http.MethodPost, "/api/v1/autofix/fixes/{id}/retry", auth.PermissionSession},
		{http.MethodPost, "/api/v1/autofix/fixes/{id}/cancel", auth.PermissionSession},
		{http.MethodPut, "/api/v1/autofix/fixes/{id}/deployed", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/autofix/fixes/{id}/deployed", auth.PermissionSession},
		{http.MethodPut, "/api/v1/autofix/fixes/{id}/pull-request", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/autofix/fixes/{id}/pull-request", auth.PermissionSession},
		// Autofix's coding agents: turned on with the admin's data consent, checked, and Cursor's key.
		{http.MethodPut, "/api/v1/autofix/connectors/{kind}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/autofix/connectors/{kind}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/autofix/connectors/{kind}/check", auth.PermissionSession},
		{http.MethodPut, "/api/v1/autofix/connectors/cursor_api/key", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/autofix/connectors/cursor_api/key", auth.PermissionSession},
		// A test message from the signed-in agent, on the default email channel or one of several.
		{http.MethodPost, "/api/v1/channels/email/test-message", auth.PermissionSession},
		{http.MethodPost, "/api/v1/channels/{id}/email/test-message", auth.PermissionSession},
		// What Gmail sent to confirm a new forwarding address, shown in the email setup.
		{http.MethodGet, "/api/v1/channels/{id}/email/forwarding-confirmation", auth.PermissionSession},
		// An email to the support address that must come back through the mailbox's forwarding.
		{http.MethodPost, "/api/v1/channels/{id}/email/forwarding-check", auth.PermissionSession},
		{http.MethodGet, "/api/v1/roles", auth.PermissionSession},
		{http.MethodPost, "/api/v1/roles", auth.PermissionSession},
		{http.MethodGet, "/api/v1/roles/{id}", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/roles/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/roles/{id}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/roles/{id}/reset", auth.PermissionSession},
		{http.MethodPost, "/api/v1/roles/{id}/restore", auth.PermissionSession},
		{http.MethodPut, "/api/v1/agents/{id}/roles", auth.PermissionSession},
		{http.MethodPost, replyDraftsPath, auth.PermissionSession},
		{http.MethodPost, "/api/v1/conversations/{id}/ai-drafts/{draftId}/restore", auth.PermissionSession},
		{http.MethodGet, "/api/v1/conversations/{id}/ai-drafts/{draftId}/files/{fileId}", auth.PermissionSession},
		{http.MethodGet, "/api/v1/help-center/languages", auth.PermissionSession},
		{http.MethodPut, "/api/v1/help-center/languages", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/translations", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/translations/trash", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/articles/{id}/translations", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/articles/{id}/translations/{locale}", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/kb/articles/{id}/translations/{locale}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/kb/articles/{id}/translations/{locale}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/articles/{id}/translations/{locale}/restore", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/articles/{id}/translations/{locale}/versions", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/articles/{id}/translations/{locale}/versions/{version}/restore", auth.PermissionSession},
		{http.MethodPut, "/api/v1/kb/collections/{id}/translations/{locale}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/kb/collections/{id}/translations/{locale}", auth.PermissionSession},
		// OAuth for AI apps: the consent page reads the app, then the person allows it.
		{http.MethodGet, oauthClientRoutePath, auth.PermissionPublic},
		{http.MethodPost, oauthAllowRoutePath, auth.PermissionSession},
		// Mentions: a note asks teammates; each reads their own list and marks it read.
		{http.MethodPut, "/api/v1/conversations/{id}/messages/{messageId}/mentions", auth.PermissionSession},
		{http.MethodGet, "/api/v1/mentions", auth.PermissionSession},
		{http.MethodPut, "/api/v1/mentions/read", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/agents/me/mention-email", auth.PermissionSession},
		// Files an article or translation lists for download under its text.
		{http.MethodPut, "/api/v1/kb/articles/{id}/attachments", auth.PermissionSession},
		{http.MethodPut, "/api/v1/kb/articles/{id}/translations/{locale}/attachments", auth.PermissionSession},
		// Knowledge base article templates: never public; a new article copies one once.
		{http.MethodGet, "/api/v1/kb/templates", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/templates", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/templates/trash", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/templates/{id}", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/kb/templates/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/kb/templates/{id}", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/templates/{id}/restore", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/templates/{id}/versions", auth.PermissionSession},
		{http.MethodPost, "/api/v1/kb/templates/{id}/versions/{version}/restore", auth.PermissionSession},
		// The unpublished changes of a published translation.
		{http.MethodPost, "/api/v1/kb/articles/{id}/translations/{locale}/draft/publish", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/kb/articles/{id}/translations/{locale}/draft", auth.PermissionSession},
		// What readers searched for on the help center.
		{http.MethodGet, "/api/v1/kb/searches/report", auth.PermissionSession},
		// The workspace's help centers: the primary one and those below it or on their own domain.
		{http.MethodGet, "/api/v1/help-centers", auth.PermissionSession},
		{http.MethodPost, "/api/v1/help-centers", auth.PermissionSession},
		{http.MethodGet, "/api/v1/help-centers/{id}", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/help-centers/{id}", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/help-centers/{id}", auth.PermissionSession},
		// Knowledge gaps: what readers asked for and did not find.
		{http.MethodGet, "/api/v1/kb/gaps", auth.PermissionSession},
		{http.MethodGet, "/api/v1/kb/gaps/{id}", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/kb/gaps/{id}", auth.PermissionSession},
		// A draft article written by the AI from a gap and the resolved conversations that match it.
		{http.MethodPost, "/api/v1/kb/gaps/{id}/draft", auth.PermissionSession},
		// An import's offer of drafts for its most frequent questions: started once its cost is read, stopped, folded.
		{http.MethodPost, "/api/v1/kb/gaps/import-drafts/{id}/start", auth.PermissionSession},
		{http.MethodPatch, "/api/v1/kb/gaps/import-drafts/{id}", auth.PermissionSession},
		// A conversation's request for an article, filed as a knowledge gap, and taking it back.
		{http.MethodPost, "/api/v1/conversations/{id}/article-request", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/conversations/{id}/article-request", auth.PermissionSession},
		// A draft started from a gap beside the conversations that asked for it, and one made from a sent reply.
		{http.MethodPost, "/api/v1/kb/gaps/{id}/article", auth.PermissionSession},
		{http.MethodPost, "/api/v1/conversations/{id}/messages/{messageId}/article", auth.PermissionSession},
		// Shadow auto-answer (#281): which articles AI would answer by itself.
		{http.MethodGet, "/api/v1/ai/draft/readiness", auth.PermissionSession},
		// AI sends by itself (#281): Stop a reply on hold, and a person's check of a reply AI sent.
		{http.MethodPost, "/api/v1/conversations/{id}/ai-drafts/{draftId}/auto-send/stop", auth.PermissionSession},
		{http.MethodPut, "/api/v1/conversations/{id}/ai-drafts/{draftId}/check", auth.PermissionSession},
		{http.MethodDelete, "/api/v1/conversations/{id}/ai-drafts/{draftId}/check", auth.PermissionSession},
		// The customer's one-tap answer under a reply AI sent (#281), and the team's list of them.
		{http.MethodGet, feedbackPagePath, auth.PermissionPublic},
		{http.MethodPost, feedbackPagePath, auth.PermissionPublic},
		{http.MethodGet, "/api/v1/ai/auto-answer/feedback", auth.PermissionSession},
		// A replay of past conversations as auto-answer reads it (#281): its four numbers and whether it opens.
		{http.MethodGet, "/api/v1/ai/backtests/{id}/auto-answer", auth.PermissionSession},
		// Customer ratings after a resolve (#120): on or off, and the customer's page behind the two links.
		{http.MethodPatch, "/api/v1/workspace/satisfaction", auth.PermissionSession},
		{http.MethodGet, satisfactionPagePath, auth.PermissionPublic},
		{http.MethodPost, satisfactionPagePath, auth.PermissionPublic},
		{http.MethodGet, "/api/v1/help-centers/{id}/pending-requests", auth.PermissionSession},
		// The workspace's sandbox (docs/user/sandbox.md): sample conversations that send nothing.
		{http.MethodGet, sandboxPath, auth.PermissionSession},
		{http.MethodPut, sandboxPath, auth.PermissionSession},
		{http.MethodPost, sandboxResetPath, auth.PermissionSession},
		{http.MethodPost, sandboxOpenPath, auth.PermissionSession},
		{http.MethodDelete, sandboxPath, auth.PermissionSession},
	}
}

func (a *API) authorize(route Route, next http.HandlerFunc) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		permission := route.Permission
		if permission == auth.PermissionPublic || permission == auth.PermissionChannelInbound {
			// Channel routes authenticate their own secret in the handler; sessions never grant them.
			next(response, request)
			return
		}
		raw, viaCookie, ok := credential(request)
		if !ok {
			writeError(response, http.StatusUnauthorized, "unauthorized", "A valid session is required.")
			return
		}
		principal, err := a.auth.Authenticate(request.Context(), raw, viaCookie)
		if err != nil {
			// A cookie that no longer signs in here (revoked, expired, or another workspace's on a
			// workspace host) is dropped, so the browser stops sending it.
			if viaCookie && errors.Is(err, auth.ErrInvalidCredential) {
				clearSessionCookie(response)
			}
			// Only the browser holding the cookie learns that its own session was revoked; the web app then
			// ends the sign-in provider's session too, as on Sign out.
			if errors.Is(err, auth.ErrSessionRevoked) {
				writeError(response, http.StatusUnauthorized, "session_revoked", "This session was signed out from another device or by an admin. Sign in again.")
				return
			}
			writeError(response, http.StatusUnauthorized, "unauthorized", "A valid session is required.")
			return
		}
		if refuseAnotherWorkspace(response, request, route, principal) || a.refuseByAccess(response, request, route, principal) {
			return
		}
		if viaCookie && writes(request.Method) && request.Header.Get("Origin") != a.requestOrigin(request) {
			writeError(response, http.StatusForbidden, "csrf_rejected", "Origin does not match this Colliedesk instance.")
			return
		}
		if a.refuseIfLocked(response, route, principal) || a.refuseIfSeatPaused(response, route, principal) || refuseInSandbox(response, route, principal) {
			return
		}
		if viaCookie && request.URL.Path != "/api/v1/auth/logout" {
			setSessionCookie(response, raw)
		}
		ctx := context.WithValue(request.Context(), principalKey{}, principal)
		next(response, request.WithContext(ctx))
	}
}

// workspaceHeader names the workspace the caller believes it acts in: the web app sends the one its tab
// shows. A sandbox opened on the workspace's own address takes over the cookie in every tab, so without
// it a tab left there would write to real customers.
const workspaceHeader = "X-Workspace-Id"

// refuseAnotherWorkspace refuses a call that names another workspace than its credential's, before the
// handler reads or writes anything. A call without the header is served as before, and signing out works
// from any tab.
func refuseAnotherWorkspace(response http.ResponseWriter, request *http.Request, route Route, principal auth.Principal) bool {
	named := request.Header.Values(workspaceHeader)
	if len(named) == 0 || route.Pattern == "/api/v1/auth/logout" || len(named) == 1 && named[0] == principal.Workspace.ID {
		return false
	}
	writeError(response, http.StatusConflict, "workspace_changed", "This tab was opened in another workspace. Reload the page.")
	return true
}

func credential(request *http.Request) (string, bool, bool) {
	if header := request.Header.Get("Authorization"); header != "" {
		const prefix = "Bearer "
		if !strings.HasPrefix(header, prefix) || len(header) == len(prefix) {
			return "", false, false
		}
		return strings.TrimSpace(strings.TrimPrefix(header, prefix)), false, true
	}
	cookie, err := request.Cookie(sessionCookie)
	if err != nil || cookie.Value == "" {
		return "", false, false
	}
	return cookie.Value, true, true
}

func writes(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

func principal(request *http.Request) auth.Principal {
	return request.Context().Value(principalKey{}).(auth.Principal)
}
