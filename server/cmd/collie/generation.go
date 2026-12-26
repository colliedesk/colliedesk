package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/autoclose"
	"github.com/colliedesk/colliedesk/server/internal/autofix/githubsync"
	"github.com/colliedesk/colliedesk/server/internal/autofixworker"
	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/channels/channelemail"
	"github.com/colliedesk/colliedesk/server/internal/channels/helpchat"
	"github.com/colliedesk/colliedesk/server/internal/channels/outbox"
	"github.com/colliedesk/colliedesk/server/internal/channels/pipeline"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/emailoutbox"
	"github.com/colliedesk/colliedesk/server/internal/gmailinbox"
	"github.com/colliedesk/colliedesk/server/internal/hcanalytics"
	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
	"github.com/colliedesk/colliedesk/server/internal/historymail"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/importjobs"
	"github.com/colliedesk/colliedesk/server/internal/intake"
	"github.com/colliedesk/colliedesk/server/internal/invitemail"
	"github.com/colliedesk/colliedesk/server/internal/kbreviewmail"
	"github.com/colliedesk/colliedesk/server/internal/kbviews"
	"github.com/colliedesk/colliedesk/server/internal/lifecycle"
	"github.com/colliedesk/colliedesk/server/internal/mailboxquiet"
	"github.com/colliedesk/colliedesk/server/internal/mailgate"
	"github.com/colliedesk/colliedesk/server/internal/mcpserver"
	"github.com/colliedesk/colliedesk/server/internal/mentionmail"
	"github.com/colliedesk/colliedesk/server/internal/metaconversions"
	"github.com/colliedesk/colliedesk/server/internal/netguard"
	"github.com/colliedesk/colliedesk/server/internal/pageview"
	"github.com/colliedesk/colliedesk/server/internal/providerdomain"
	"github.com/colliedesk/colliedesk/server/internal/requestmail"
	"github.com/colliedesk/colliedesk/server/internal/resend"
	"github.com/colliedesk/colliedesk/server/internal/results"
	"github.com/colliedesk/colliedesk/server/internal/serverconfig"
	"github.com/colliedesk/colliedesk/server/internal/sla"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/colliedesk/colliedesk/server/internal/telemetry"
	"github.com/colliedesk/colliedesk/server/internal/timerules"
	"github.com/colliedesk/colliedesk/server/internal/trialreminder"
	"github.com/colliedesk/colliedesk/server/internal/webhooks"
	"github.com/colliedesk/colliedesk/server/internal/webui"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The trial-ending emails look for due reminders this often; an answer to one goes to the support address
// the hosted cloud already names in its messages.
const (
	trialReminderEvery   = 5 * time.Minute
	trialReminderReplyTo = "support@colliedesk.com"
)

// process is what `collie serve` sets up once and keeps while its configuration changes: the pools, the
// attachment store, the import keys (only in memory without a key ring), one Cursor client (one call
// budget) and the API state a new configuration must not reset (httpapi.Carry).
type process struct {
	pool, requestPool *pgxpool.Pool
	db                *database.DB
	origin            string
	storage           *attachments.LocalDisk
	importKeys        *importjobs.Keys
	cursor            *autofixworker.Cursor
	carry             *httpapi.Carry
	// operatorOrigin is OPERATOR_ORIGIN when valid; operators signs operators in for every generation.
	operatorOrigin string
	operators      *auth.OperatorService
	configStore    *serverconfig.Store
	// views counts help center article views for every generation; serve writes what is left at shutdown.
	views *kbviews.Counter
	// analytics sends the same page views to each workspace's GA4 or Plausible, when it set one.
	analytics *hcanalytics.Sender
	wait      sync.WaitGroup
}

// reportEvery, when set, is how often the team report facts are refreshed (a minute otherwise);
// only end-to-end builds set it (e2e_report.go).
var reportEvery time.Duration

// aiTickEvery, when set, is how often the AI worker looks for due tasks (5 s otherwise); e2e builds
// set it (e2e_ai.go).
var aiTickEvery time.Duration

// Go runs a loop that does not depend on the configuration for the life of the process.
func (p *process) Go(ctx context.Context, run func(context.Context)) {
	p.wait.Add(1)
	go func() {
		defer p.wait.Done()
		run(ctx)
	}()
}

// generation is the API and the workers built from one version of the configuration. A new version
// builds a new generation; the old one's workers stop before the new one's start, and the handler swaps,
// so the port never closes (docs/internals/operator-console.md › Re-serve).
type generation struct {
	handler  http.Handler
	api      *httpapi.Server
	imports  *importjobs.Worker
	workers  []func(context.Context)
	cancel   context.CancelFunc
	wait     sync.WaitGroup
	stopOnce sync.Once
}

// Go registers a worker; Start runs every one.
func (g *generation) Go(run func(context.Context)) { g.workers = append(g.workers, run) }

// Handler serves this generation's requests.
func (g *generation) Handler() http.Handler { return g.handler }

// Start runs the workers until Stop or ctx ends.
func (g *generation) Start(ctx context.Context) {
	ctx, g.cancel = context.WithCancel(ctx)
	for _, run := range g.workers {
		g.wait.Add(1)
		go func() {
			defer g.wait.Done()
			run(ctx)
		}()
	}
}

// Stop ends the workers and waits up to timeout for them; false means some were still running.
func (g *generation) Stop(timeout time.Duration) bool {
	stopped := true
	g.stopOnce.Do(func() {
		if g.cancel != nil {
			g.cancel()
		}
		done := make(chan struct{})
		go func() { g.wait.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(timeout):
			stopped = false
		}
	})
	return stopped
}

// Busy says what keeps the generation from being replaced now: an in-app import it runs.
func (g *generation) Busy() string {
	if g.imports != nil && g.imports.Running() > 0 {
		return "an import running in the app"
	}
	return ""
}

// hotSettings are the settings the API reads at each use.
func hotSettings(config builtConfig) httpapi.HotSettings {
	return httpapi.HotSettings{AlertEmail: config.BillingAlertEmail, InternalSignups: config.InternalSignups,
		ProblemReportWorkspace: config.ProblemReportWorkspace, KBVideoMaxBytes: config.KBVideoMaxBytes, MailImageCacheBytes: config.MailImageCacheBytes,
		KBSearchRetention: config.KBSearchRetention, RequireTOTP: config.RequireTOTP,
		KBEmailPerSender: config.KBEmailCaps.PerSender, KBEmailPerWorkspace: config.KBEmailCaps.PerWorkspace}
}

// newGeneration builds the API and the workers of config, read from loaded. It starts nothing.
func newGeneration(p *process, loaded serverconfig.Loaded, config builtConfig, logger *slog.Logger) *generation {
	g := &generation{}
	db, origin, storage := p.db, p.origin, p.storage
	billing, billingWarning := billingAtStart(config.Billing, lockedScreenShipped)
	if billingWarning != "" {
		logger.Error(billingWarning)
	}
	// Switches turn features off without touching their settings (serverconfig features.go): billing
	// switched off bills and locks nobody and deletes nothing, and still takes Polar's webhook (the API).
	off := config.SwitchedOff
	billingOn := billing.Enabled() && !off[serverconfig.FeatureBilling]
	trustedProxies, internalSignups, signupKey, cloudAuth := config.TrustedProxies, config.InternalSignups, config.SignupHashKey, config.CloudAuth
	signupWarning := signupProblem(cloudAuth.Enabled(), billing.Enabled(), trustedProxies, signupKey)
	if signupWarning != "" {
		logger.Error(signupWarning)
	}
	if cloudAuth.Enabled() && billing.Enabled() && signupWarning == "" {
		service := auth.NewWithDB(db, origin)
		g.Go(func(ctx context.Context) { sweepSignupAddresses(ctx, service) })
	}
	// Microsoft 365 seals its grants with the same ring as Gmail (MAILBOX_TOKEN_KEYS).
	emailConfig, googleConfig, microsoftConfig, helpCenterDomain, aiServer := config.Email, config.Google, config.Microsoft, config.HelpCenterDomain, config.AIServer
	if aiServer != nil && aiServer.Allowance != nil && aiServer.Kind != aiprovider.KindAnthropic {
		logger.Warn("ai.server.monthly_allowance holds only while the OpenAI-compatible server reports token usage; calls without usage cost nothing against it")
	}
	googleConfig.Base = googleBaseURL
	microsoftConfig.Base = microsoftBaseURL
	githubConfig := config.GitHub
	githubConfig.Base = githubBaseURL
	// What channels receive and send goes through their types (docs/internals/channels.md): the outbox
	// worker sends every channel's replies, email through SMTP, Gmail or Microsoft 365; without any,
	// replies that need them fail with the reason. The journal worker processes what Async channels received.
	channelConfig := httpapi.Config{Email: emailConfig, Google: googleConfig, Microsoft: microsoftConfig, Billing: billing, ExtraChannelTypes: e2eChannelTypes, Zalo: e2eZalo}
	channelStore := store.NewWithDB(db).WithObjects(storage).WithChannels(httpapi.Channels(channelConfig, httpapi.Outbound(channelConfig), helpchat.Config{})).
		WithSealKeys(googleConfig.Keys).WithPlanLimits(billingOn).WithSurveyLinks(netguard.LinkableOrigin(origin, config.AllowPrivateBaseURLs)).
		// Mail the journal worker ingests (a connected mailbox) counts the article its Still need help? line names.
		WithHelpCenterHosts(origin, helpCenterDomain).WithArticleAboutLines(helpcenter.AboutLines())
	var sender emailoutbox.Sender
	if emailConfig.SMTP.Configured() {
		sender = email.SMTPSender{Config: emailConfig.SMTP}
	}
	// Every mail the server itself sends about a workspace goes through this gate, so a sandbox sends
	// none (docs/internals/email.md). The outbox sender above needs none: nothing of a sandbox is queued.
	gate := mailgate.Gate{DB: db, SMTP: email.SMTPSender{Config: emailConfig.SMTP}}
	// The journal wakes the outbox when it queued something, so a notice goes out as soon as it is due.
	wake := make(chan struct{}, 1)
	if httpapi.Outbound(channelConfig).Worker {
		// A server with a mailbox provider and no relay still sends email; replies that need SMTP fail with the reason.
		worker := emailoutbox.New(channelStore, sender,
			emailoutbox.Options{Wake: wake, FromPolicy: emailConfig.FromPolicy, MailFromDomain: emailConfig.MailFromDomain,
				ReceivesPlatformReplies: emailConfig.ReceivesPlatformReplies(), Storage: storage, Google: &googleConfig, Microsoft: &microsoftConfig,
				SwitchedOff: map[string]bool{domain.MailboxGoogle: off[serverconfig.FeatureGmail], domain.MailboxMicrosoft: off[serverconfig.FeatureMicrosoft]}, AppOrigin: origin,
				PrivateNetwork: config.AllowPrivateBaseURLs})
		g.Go(func(ctx context.Context) { worker.Run(ctx, 5*time.Second) })
		// A quiet Microsoft 365 mailbox would lose its grant after 90 days unused; this refreshes it weekly
		// and shows a revoked one before a customer waits for a reply. It runs while Microsoft 365 is switched
		// off too, so switching it on again finds the grants alive.
		if microsoftConfig.Enabled() {
			g.Go(func(ctx context.Context) { worker.RunKeepAlive(ctx, time.Hour) })
		}
	} else {
		// Without either, email waits for a server that can send it; every other channel is sent here.
		worker := outbox.New(channelStore, outbox.Options{Wake: wake, Skip: []channels.Type{channelemail.Type}})
		g.Go(func(ctx context.Context) { worker.Run(ctx, 5*time.Second) })
	}
	journal := pipeline.New(channelStore, nil).WithWake(wake)
	// Response clocks a change made stale are counted again (docs/user/response-targets.md).
	g.Go(func(ctx context.Context) { sla.Worker{Store: channelStore}.Run(ctx, 15*time.Second) })
	// A chat channel's resolved conversations close by themselves after its auto_close_hours.
	g.Go(func(ctx context.Context) { autoclose.Worker{Store: channelStore}.Run(ctx, time.Minute) })
	// Rules after a wait act on conversations that waited longer than their hours (docs/user/rules.md).
	g.Go(func(ctx context.Context) { timerules.Worker{Store: channelStore}.Run(ctx, time.Minute) })
	// A bulk status change tells its customers in their chats a few seconds after it commits.
	g.Go(func(ctx context.Context) { autoclose.Notices{Store: channelStore}.Run(ctx, 5*time.Second) })
	// A rating request goes an hour after the resolve that asked it, while the conversation stays resolved.
	// It queues an email as a reply does, so its store knows how this server sends email.
	surveys := channelStore.WithOutbound(httpapi.Outbound(channelConfig))
	g.Go(func(ctx context.Context) { autoclose.Surveys{Store: surveys}.Run(ctx, 30*time.Second) })
	// An email channel that usually gets mail every day and had none for a day shows a warning; the people
	// who can change channels hear of it once, from the platform address, on a server that sends mail
	// (docs/user/email-channel.md "When no email arrives").
	quiet := mailboxquiet.Worker{Store: channelStore, Origin: origin, HelpCenterDomain: helpCenterDomain, HostedMailDomain: emailConfig.HostedMailDomain}
	if emailConfig.SMTP.Configured() && emailConfig.MailFromDomain != "" {
		quiet.Mailer, quiet.From = gate, "noreply@"+emailConfig.MailFromDomain
	}
	g.Go(func(ctx context.Context) { quiet.Run(ctx, 15*time.Minute) })
	// Outbound webhooks tell other systems about conversations (docs/user/webhooks.md). They reach a
	// private address only where the operator allows private base URLs; the people who can change the
	// workspace's settings are emailed about one that turned itself off.
	hooks := webhooks.Worker{Store: channelStore, Sender: webhooks.NewSender(config.AllowPrivateBaseURLs, nil, nil), Origin: origin, HelpCenterDomain: helpCenterDomain}
	if emailConfig.SMTP.Configured() && emailConfig.MailFromDomain != "" {
		hooks.Mailer, hooks.From = gate, "noreply@"+emailConfig.MailFromDomain
	}
	g.Go(func(ctx context.Context) { hooks.Run(ctx, 2*time.Second) })
	// Their reminder and overdue emails go from the platform address, on a server that sends mail.
	if emailConfig.SMTP.Configured() && emailConfig.MailFromDomain != "" {
		alerts := sla.Alerts{Store: channelStore, Mailer: gate, From: "noreply@" + emailConfig.MailFromDomain,
			Origin: origin, HelpCenterDomain: helpCenterDomain}
		g.Go(func(ctx context.Context) { alerts.Run(ctx, time.Minute) })
		// A teammate a private note mentions is emailed once, from the same address (docs/user/mentions.md).
		mentions := mentionmail.Sender{Store: channelStore, Mailer: gate, From: "noreply@" + emailConfig.MailFromDomain,
			Origin: origin, HelpCenterDomain: helpCenterDomain}
		g.Go(func(ctx context.Context) { mentions.Run(ctx, 15*time.Second) })
		// A reviewer of a knowledge base text is emailed when asked, and its author when it is decided
		// (docs/user/knowledge-base.md).
		reviews := kbreviewmail.Sender{Store: channelStore, Mailer: gate, From: "noreply@" + emailConfig.MailFromDomain,
			Origin: origin, HelpCenterDomain: helpCenterDomain}
		g.Go(func(ctx context.Context) { reviews.Run(ctx, 15*time.Second) })
		// A help center's request pages email a request's confirmation and My requests' sign-in links
		// (docs/user/help-center-requests.md); the pages only queue them.
		requests := requestmail.Sender{Store: channelStore, Mailer: gate, From: "noreply@" + emailConfig.MailFromDomain, Hosted: billingOn}
		g.Go(func(ctx context.Context) { requests.Run(ctx, 5*time.Second) })
		// Each invited person is emailed their own link (docs/user/invites.md); inviting only queues it.
		invites := invitemail.Sender{Auth: auth.NewWithDB(db, origin).WithWorkspaceHosts(helpCenterDomain), Mailer: gate,
			From: "noreply@" + emailConfig.MailFromDomain, Hosted: billingOn}
		g.Go(func(ctx context.Context) { invites.Run(ctx, 5*time.Second) })
	}
	g.Go(func(ctx context.Context) { journal.Run(ctx, 2*time.Second) })
	// A connected Gmail inbox is read for new mail once the operator turned reading on (google.read_mailbox)
	// and the grant includes gmail.readonly; forwarding keeps working beside it (docs/internals/email.md).
	if inboxes := (&gmailinbox.Reader{Store: channelStore, Google: googleConfig, Pipeline: journal, Logger: logger}); inboxes.Enabled() && !off[serverconfig.FeatureGmail] {
		g.Go(func(ctx context.Context) { inboxes.Run(ctx, time.Minute) })
	}
	// What chat intake did not decide in time gets the channel's rules (docs/internals/channels.md "Intake").
	intakeSweep := intake.New(channelStore, journal, nil)
	g.Go(func(ctx context.Context) { intakeSweep.Run(ctx, 15*time.Second) })
	if emailConfig.ResendAPIKey != "" {
		// Provider domains a workspace stopped using, or left behind by being deleted, free their slots here.
		client := &resend.Client{APIKey: emailConfig.ResendAPIKey, Base: emailConfig.ResendAPIBase}
		sweep := providerdomain.New(store.NewWithDB(db), client, providerdomain.Options{})
		g.Go(func(ctx context.Context) { sweep.Run(ctx, time.Minute) })
	}
	// In-app imports run here, on the owner pool like the CLI. Their keys are sealed with the Gmail ring
	// (MAILBOX_TOKEN_KEYS); without one they stay in this process's memory (p.importKeys).
	var importPlans []string
	if billingOn {
		importPlans = billing.PlansOnSale()
	}
	importOptions := importjobs.WorkerOptions{Pool: p.pool, DB: db, Keys: p.importKeys, Storage: storage,
		Cloud: billingOn, PlansOnSale: importPlans, BaseURL: freshdeskBaseURL, Configure: importJobNetwork, Origin: origin, HelpCenterDomain: helpCenterDomain}
	// The admins hear when an import ends, from the platform address, as for retention notices.
	if emailConfig.SMTP.Configured() && emailConfig.MailFromDomain != "" {
		importOptions.Mailer, importOptions.MailFrom = gate, "noreply@"+emailConfig.MailFromDomain
	}
	// The first AI backtest starts by itself after an import's report, once the AI service exists (below).
	var backtests atomic.Pointer[ai.Service]
	importOptions.AfterReport = func(ctx context.Context, workspaceID, agentID string) error {
		if service := backtests.Load(); service != nil {
			// The procedures suggested from the imported history start by themselves on the same terms.
			_, err := service.StartBacktestAfterImport(ctx, workspaceID, agentID)
			_, suggestErr := service.StartSuggestionsAfterImport(ctx, workspaceID, agentID)
			return errors.Join(err, suggestErr)
		}
		return nil
	}
	g.imports = importjobs.NewWorker(importOptions)
	g.Go(g.imports.Run)
	warnWithoutTrustedProxies(logger, trustedProxies)
	// The hosted cloud is cloud sign-in with billing; a self-hosted server may use sign-in alone.
	hostedCloud := cloudAuth.Enabled() && billing.Enabled()
	telemetryConfig := telemetry.ConfigFromEnv(loaded.Getenv, origin, hostedCloud, version)
	// The snapshot answers DISABLE_TELEMETRY for the setting too: say which turned it off.
	if telemetryConfig.OffReason == "DISABLE_TELEMETRY is set" && os.Getenv("DISABLE_TELEMETRY") == "" {
		telemetryConfig.OffReason = "telemetry.enabled is false"
	}
	// The cloud's workspace snapshots read each workspace's email step through the channel types this server runs.
	usage := telemetry.New(db, telemetryConfig, nil).WithStore(channelStore)
	g.Go(func(ctx context.Context) { usage.Run(ctx, logger) })
	// Trials and first payments of sign-ups from Meta ads are reported to Meta from the hosted cloud only;
	// a self-hosted server reads no variable for it (docs/internals/ad-conversions.md).
	metaConfig := metaconversions.ConfigFromEnv(os.Getenv, hostedCloud)
	if metaConfig.Enabled() {
		logger.Info("meta conversions api on", "dataset", metaConfig.DatasetID, "graph_version", metaconversions.GraphVersion, "test_events", metaConfig.TestEventCode != "")
		metaWorker := metaconversions.NewWorker(db, metaConfig, metaconversions.WorkerOptions{Logger: logger})
		g.Go(func(ctx context.Context) { metaWorker.Run(ctx, 15*time.Second) })
	}
	// The results page only reads numbers this worker computes (docs/internals/results.md). It also sends
	// the weekly email to admins, from the platform address, when the server can send mail.
	resultsWorker := results.NewWorker(db)
	if reportEvery > 0 {
		resultsWorker.ReportEvery = reportEvery
	}
	if emailConfig.SMTP.Configured() && emailConfig.MailFromDomain != "" {
		resultsWorker.WithMail(results.Mail{Mailer: gate, From: "noreply@" + emailConfig.MailFromDomain, Origin: origin, HelpCenterDomain: helpCenterDomain,
			Locked: func(ctx context.Context, tx pgx.Tx, workspaceID string, now time.Time) (bool, error) {
				if !billingOn {
					return false, nil
				}
				access, err := store.WorkspaceAccess(ctx, tx, workspaceID, now)
				return access.Locked, err
			}})
	}
	g.Go(resultsWorker.Run)
	// The trial email sequence of cloud sign-ups (#242) runs on the hosted cloud with a sender
	// (lifecycle.from) and its switch on; the setup step funnel events need billing only. A self-hosted server
	// runs neither. The sequence reads the Founding places the API counts.
	trialEmailsOn := billingOn && emailConfig.SMTP.Configured() && emailConfig.MailFromDomain != "" && config.LifecycleFrom != "" &&
		!off[serverconfig.FeatureTrialEmails]
	var foundingCounter interface{ FoundingLeft() (int, bool) }
	if config.LifecycleSinceInvalid {
		logger.Error("lifecycle.since is not an RFC3339 time; the trial emails start from the upgrade that added them")
	}
	if config.LifecycleFrom != "" {
		if _, err := mail.ParseAddress(config.LifecycleFrom); err != nil {
			logger.Error("lifecycle.from is not an address with a name, like Chinh <chinh@colliedesk.com>; no trial email is sent", "error", err)
		}
	}
	lifecycleConfig := lifecycle.Config{DB: db, Store: channelStore, Origin: origin, HelpCenterDomain: helpCenterDomain, ReplyWorkspace: config.LifecycleReplyWorkspace,
		Since: config.LifecycleSince,
		Founding: func() (int, bool) {
			if foundingCounter == nil {
				return 0, false
			}
			return foundingCounter.FoundingLeft()
		}}
	if trialEmailsOn {
		lifecycleConfig.Mailer, lifecycleConfig.From, lifecycleConfig.ReplyTo = gate, config.LifecycleFrom, config.LifecycleReplyTo
	}
	// On the hosted cloud the admins hear when a trial is about to end (three days before, and on the day),
	// from the platform address; answers go to the support address. A cloud sign-up in the trial email
	// sequence hears it from E7 and E8 instead.
	if billingOn && emailConfig.SMTP.Configured() && emailConfig.MailFromDomain != "" {
		reminders := trialreminder.New(trialreminder.Config{DB: db, Mailer: gate, From: "noreply@" + emailConfig.MailFromDomain,
			ReplyTo: trialReminderReplyTo, Origin: origin, HelpCenterDomain: helpCenterDomain, SkipCloudSignups: trialEmailsOn, Since: config.LifecycleSince})
		g.Go(func(ctx context.Context) { reminders.Run(ctx, trialReminderEvery) })
	}
	if billingOn {
		retentionService, err := newRetentionService(db, origin, billing, config.Retention)
		if err != nil {
			logger.Error("workspace retention is not running", "error", err)
		} else {
			g.Go(func(ctx context.Context) { sweepRetention(ctx, retentionService) })
		}
	}
	// Workspace AI keys are sealed with the same ring as Gmail and imports (MAILBOX_TOKEN_KEYS).
	aiConfig := ai.Config{Server: aiServer, Keys: googleConfig.Keys, AllowPrivateBaseURLs: config.AllowPrivateBaseURLs, PlanLimits: billingOn}
	// The person who ran a backtest hears when it ends, from the platform address, as for import notices.
	if emailConfig.SMTP.Configured() && emailConfig.MailFromDomain != "" {
		aiConfig.BacktestMail = &ai.BacktestMail{Mailer: gate, From: "noreply@" + emailConfig.MailFromDomain,
			Origin: origin, HelpCenterDomain: helpCenterDomain}
	}
	if aiServer == nil && config.AIServerOffLabel != "" {
		// Provider set to Off with its models kept: workspaces that picked it see it greyed, as when switched off.
		aiConfig.ServerOff, aiConfig.ServerOffLabel = true, config.AIServerOffLabel
	}
	funnel := telemetry.NewFunnel(telemetryConfig, nil)
	if billingOn {
		lifecycleConfig.Funnel = funnel
	}
	lifecycleService := lifecycle.New(lifecycleConfig)
	if trialEmailsOn || billingOn {
		g.Go(func(ctx context.Context) { lifecycleService.Run(ctx, trialReminderEvery) })
	}
	apiConfig := httpapi.Config{Cursor: p.cursor, AI: aiConfig, ImportKeys: p.importKeys, Origin: origin, HelpCenterDomain: helpCenterDomain, Version: version, CloudAuth: cloudAuth,
		Email: emailConfig, Google: googleConfig, Microsoft: microsoftConfig, GitHub: githubConfig, Attachments: storage, MailImageCacheBytes: config.MailImageCacheBytes,
		KBVideoMaxBytes: config.KBVideoMaxBytes, RequestPool: p.requestPool, Billing: billing, TrustedProxies: trustedProxies, SignupHashKey: signupKey,
		SignupDisabled: signupWarning != "", InternalSignups: internalSignups, Funnel: funnel, MetaConversions: metaConfig,
		ProblemReportWorkspace: config.ProblemReportWorkspace, SwitchedOff: off, Carry: p.carry, OperatorOrigin: p.operatorOrigin, Operators: p.operators,
		ServerConfig: p.configStore, CheckConfig: func(snap serverconfig.Snapshot) error { _, err := checkSnapshot(snap); return err }, Environ: os.Getenv,
		ExtraChannelTypes: e2eChannelTypes, Zalo: e2eZalo, Lifecycle: lifecycleService}
	// Only a set consumer goes in, so a nil pointer never sits inside the interface.
	var pageViews pageview.Fanout
	if p.views != nil {
		pageViews = append(pageViews, p.views)
	}
	if p.analytics != nil {
		pageViews = append(pageViews, p.analytics)
		apiConfig.Analytics = p.analytics
	}
	if len(pageViews) > 0 {
		apiConfig.PageViews = pageViews
	}
	// The web app reports how it is used, on the cloud and self-hosted alike; the same switch as the
	// usage report (DISABLE_TELEMETRY / DO_NOT_TRACK) turns it off.
	if telemetryConfig.Enabled() {
		apiConfig.ProductAnalytics = &httpapi.ProductAnalytics{Key: telemetryConfig.ProjectKey, Host: telemetryConfig.Endpoint, Realm: telemetryConfig.Realm}
	}
	if emailConfig.SMTP.Configured() {
		apiConfig.AlertEmail = config.BillingAlertEmail
		apiConfig.AlertMailer = gate
	}
	apiConfig.LookupCNAME, apiConfig.LookupTXT = lookupCNAME, lookupTXT
	apiConfig.HelpCenterAddressTransport = helpCenterAddressTransport
	api := httpapi.New(p.pool, apiConfig)
	foundingCounter = api
	g.api = api
	// "In your history" (#350): the team hears when its history is ready and before a renewal, self-hosted
	// too, and the operator hears of subscriptions the webhook could not tell.
	if emailConfig.SMTP.Configured() && emailConfig.MailFromDomain != "" {
		mails := historymail.New(historymail.Config{DB: db, Mailer: gate, From: "noreply@" + emailConfig.MailFromDomain,
			ReplyTo: trialReminderReplyTo, Origin: origin, HelpCenterDomain: helpCenterDomain, Billing: billingOn})
		every := trialReminderEvery
		if reportEvery > 0 {
			every = reportEvery
		}
		g.Go(func(ctx context.Context) { mails.Run(ctx, every, api.TellOperatorOfMissedSubscriptions) })
	}
	g.Go(func(ctx context.Context) { recheckHelpCenterDomainsDaily(ctx, api) })
	// Live chat's long-polls wake on the writes of every process (LISTEN/NOTIFY, docs/internals/live-chat.md).
	g.Go(api.RunLive)
	// AI tasks run in this process with the API's service, so a queued task wakes the worker at once.
	backtests.Store(api.AI())
	aiWorker := ai.NewWorker(api.AI(), db, ai.WorkerOptions{Interval: aiTickEvery})
	aiWorker.Handle(ai.SlotDraft, api.AI().DraftHandler())
	aiWorker.Handle(ai.SlotTriage, api.AI().TriageHandler())
	aiWorker.Handle(ai.SlotIntake, api.IntakeHandler(nil))
	aiWorker.Handle(ai.TaskBacktestDraft, api.AI().BacktestDraftHandler())
	aiWorker.Handle(ai.TaskBacktestJudge, api.AI().BacktestJudgeHandler())
	aiWorker.Handle(ai.TaskBacktestSort, api.AI().BacktestSortHandler())
	aiWorker.Handle(ai.TaskKBImportDraft, api.AI().KBImportDraftHandler())
	aiWorker.Handle(ai.TaskProcedureKinds, api.AI().ProcedureSuggestionHandler())
	aiWorker.Handle(ai.TaskProcedureWrite, api.AI().ProcedureSuggestionHandler())
	aiWorker.SendWith(api.Store())
	g.Go(aiWorker.Run)
	// Sent replies are checked against the published articles they are about, a capped number a day.
	g.Go(func(ctx context.Context) {
		api.AI().RunKBConflictChecks(ctx, 30*time.Second, func(err error) {
			slog.Error("check sent replies against the knowledge base", "error", err)
		})
	})
	// Autofix follows GitHub every ten minutes too, for a server the App's webhook cannot reach. Switched off,
	// nothing new is sent (the API refuses it) but the fixes already sent are still followed to their end.
	if sync := api.GitHubSync(); sync != nil {
		g.Go(func(ctx context.Context) { sync.Run(ctx, githubsync.ReconcileEvery) })
		// Fixes sent to Cursor: the worker reads each repository on GitHub before a fix leaves for it.
		fixes := &autofixworker.Worker{Cursor: p.cursor, Repos: sync}
		every := 5 * time.Second
		if cursorReadEvery > 0 {
			every = cursorReadEvery
		}
		g.Go(func(ctx context.Context) { fixes.Run(ctx, every) })
	}
	if billingOn {
		g.Go(func(ctx context.Context) { refreshFoundingAtStart(ctx, api) })
	}
	// The console's sign-in page offers cloud sign-in when it is configured (POST /api/v1/operator/auth/cloud).
	var consoleSignIn webui.ConsoleSignIn
	if cloudAuth.Enabled() {
		consoleSignIn.PublishableKey = cloudAuth.PublishableKey
	}
	// The help center is outermost: a request to a help center host never reaches the app, the API or MCP.
	inner := mcpserver.Mount(mcpserver.Config{API: api, Auth: auth.NewWithDB(db, origin), Version: version, Operators: p.operators, Origin: origin, Funnel: funnel}, webui.Handler(api, consoleSignIn))
	g.handler = operatorHost(origin, p.operatorOrigin, api.WrapHelpCenter(inner), inner, webui.OperatorHandler("", consoleSignIn))
	return g
}
