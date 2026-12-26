package httpapi

import (
	"github.com/colliedesk/colliedesk/server/internal/livechat"
	"sync"
	"sync/atomic"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
)

// Carry is what a process keeps while its configuration is applied again (docs/internals/operator-console.md
// › Re-serve): a new API is built for the new configuration, and these go on from the old one, so a change
// never resets a rate limit, breaks an export link, loses a video upload's place or forgets an alert, and
// shutdown waits for every GitHub send of every configuration. One Carry serves every API of a process.
type Carry struct {
	// liveHub wakes the long-polls of live chat; one per process, listening once (Server.RunLive).
	liveHub *livechat.Hub
	// live bounds the visitors' live chat requests per address and chat.
	live                                *liveChatLimiters
	exports                             *exportLimiter
	exportLinks                         *exportLinks
	webForms, webFormClients            *webFormLimiter
	domainChecks, providerChecks        *webFormLimiter
	cursorCalls, problemReports         *webFormLimiter
	testMessages, forwardingChecks      *webFormLimiter
	migrationRequests                   *webFormLimiter
	webhookTests                        *webFormLimiter
	helpCenterPages, helpCenterSearches *webFormLimiter
	helpCenterVotes                     *webFormLimiter
	helpCenterRequests                  *webFormLimiter
	helpCenterSuggestions               *webFormLimiter
	requestSuggestions, requestsAvoided *webFormLimiter
	helpCenterHostLookups               *webFormLimiter
	channelFileLookups                  *webFormLimiter
	certificateNotes                    *webFormLimiter
	operatorSignIns, operatorSignInIPs  *webFormLimiter
	refusedLinks                        *webFormLimiter
	mailImageLimits                     *mailImageLimiter
	liveChecks                          *helpcenter.LiveChecks
	alerted                             *alertedSubscriptions
	kbUploads                           *kbUploadGate
	kbUploadStart                       *sync.Mutex
	dispatches                          *sync.WaitGroup
	founding                            *foundingState
	trial                               *trialEvidence
	helpChat                            *helpChatLimiters
	chatGate                            *ai.ChatGate
	oauth                               *oauthState
	// Hot holds the settings read at each use; Store applies a change at once.
	Hot *Hot
}

// operatorSignInsPerMinute bounds the tries of each operator link and ticket. Per client address the bound
// is wider and only a second layer: wrong trusted proxies put every client behind one address, and the
// lock after ten wrong codes is per operator.
const (
	operatorSignInsPerMinute           = 5
	operatorSignInsPerAddressPerMinute = 60
)

// channelFileLookupsPerAddress bounds the channel types' public files (a provider's site verification
// file) one client address may ask for per minute; each name that looks like one is a privileged lookup.
const channelFileLookupsPerAddress = 30

// NewCarry makes the state a process's APIs share, sized by config as New would.
func NewCarry(config Config) *Carry {
	clock := config.Now
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	return &Carry{
		exports: newExportLimiter(config.MaxConcurrentExports), exportLinks: newExportLinks(),
		webForms: newWebFormLimiter(webFormMaxPerWorkspace, webFormMaxKeys), webFormClients: newWebFormLimiter(webFormMaxPerAddress, webFormMaxKeys),
		domainChecks:      newWindowLimiter(tokenDomainChecksPerHour, webFormMaxKeys, time.Hour),
		providerChecks:    newWindowLimiter(1, webFormMaxKeys, domain.ProviderCheckMinInterval),
		cursorCalls:       newWindowLimiter(cursorCallsPerMinute, webFormMaxKeys, time.Minute),
		problemReports:    newWindowLimiter(problemReportsPerHour, webFormMaxKeys, time.Hour),
		testMessages:      newWindowLimiter(testMessagesPerHour, webFormMaxKeys, time.Hour),
		forwardingChecks:  newWindowLimiter(forwardingChecksPerHour, webFormMaxKeys, time.Hour),
		migrationRequests: newWindowLimiter(migrationRequestsPerHour, webFormMaxKeys, time.Hour),
		webhookTests:      newWindowLimiter(webhookTestsPerMinute, webFormMaxKeys, time.Minute),
		helpCenterPages:   newWebFormLimiter(helpCenterPagesPerAddress, webFormMaxKeys), helpCenterSearches: newWebFormLimiter(helpCenterSearchesPerAddress, webFormMaxKeys),
		helpCenterVotes:       newWebFormLimiter(helpCenterVotesPerAddress, webFormMaxKeys),
		helpCenterRequests:    newWebFormLimiter(webFormMaxPerWorkspace, webFormMaxKeys),
		helpCenterSuggestions: newWebFormLimiter(helpCenterSuggestionsPerAddress, webFormMaxKeys),
		requestSuggestions:    newWindowLimiter(requestSuggestionsPerMinute, webFormMaxKeys, time.Minute),
		requestsAvoided:       newWindowLimiter(requestsAvoidedPerHour, webFormMaxKeys, time.Hour),
		helpCenterHostLookups: newWebFormLimiter(helpCenterHostLookupsPerAddress, webFormMaxKeys), certificateNotes: newWindowLimiter(1, webFormMaxKeys, time.Hour),
		channelFileLookups: newWebFormLimiter(channelFileLookupsPerAddress, webFormMaxKeys),
		operatorSignIns:    newWindowLimiter(operatorSignInsPerMinute, webFormMaxKeys, time.Minute),
		operatorSignInIPs:  newWindowLimiter(operatorSignInsPerAddressPerMinute, webFormMaxKeys, time.Minute),
		refusedLinks:       newWindowLimiter(refusedLinksPerAddressPerMinute, webFormMaxKeys, time.Minute),
		mailImageLimits:    newMailImageLimiter(config.MailImageConcurrency, config.MailImageWorkspaceConcurrency, config.MailImageQueueWait),
		liveChecks:         helpcenter.NewLiveChecks(helpCenterLiveChecks, helpCenterLiveCheckBackoff, helpCenterLiveCheckHosts, clock),
		alerted:            &alertedSubscriptions{}, kbUploads: &kbUploadGate{}, kbUploadStart: &sync.Mutex{}, dispatches: &sync.WaitGroup{},
		founding: &foundingState{}, trial: &trialEvidence{}, helpChat: &helpChatLimiters{}, chatGate: ai.NewChatGate(),
		oauth: newOAuthState(), live: newLiveChatLimiters(),
	}
}

// WaitForAutofixSends waits for the fixes being sent to GitHub by any API of the process.
func (c *Carry) WaitForAutofixSends() { c.dispatches.Wait() }

// HotSettings are the settings an API reads at each use instead of at New, so a change applies at once.
type HotSettings struct {
	AlertEmail             string
	InternalSignups        InternalSignups
	ProblemReportWorkspace string
	KBVideoMaxBytes        int64
	MailImageCacheBytes    int64
	// KBSearchRetention is kb_searches.retention_days: the daily job deletes help center searches older.
	KBSearchRetention time.Duration
	// KBEmailPerSender and KBEmailPerWorkspace are kb_email.max_per_sender_per_hour and
	// kb_email.max_per_workspace_per_hour; 0 is the default (domain.KBEmailCaps).
	KBEmailPerSender, KBEmailPerWorkspace int
	// RequireTOTP is operator.require_totp: an operator must set up an authenticator to sign in.
	RequireTOTP bool
}

// Hot holds the current HotSettings of a process, and the trial change it runs (D12), if any.
type Hot struct {
	current atomic.Pointer[HotSettings]
	trial   atomic.Int64
}

// SetTrial records the version of the trial change the process runs; 0 when none.
func (h *Hot) SetTrial(version int64) { h.trial.Store(version) }

// Trial is the version of the trial change the process runs; 0 when none.
func (h *Hot) Trial() int64 { return h.trial.Load() }

// NewHot holds settings.
func NewHot(settings HotSettings) *Hot {
	hot := &Hot{}
	hot.Store(settings)
	return hot
}

// Store applies settings to every request that starts after it.
func (h *Hot) Store(settings HotSettings) { h.current.Store(&settings) }

// Load returns the current settings.
func (h *Hot) Load() HotSettings { return *h.current.Load() }

// hot is what the API reads at each use: the process's Hot when there is one, else the Config it was
// built with (tests, the CLI).
func (a *API) hot() HotSettings {
	if a.config.Carry != nil && a.config.Carry.Hot != nil {
		return a.config.Carry.Hot.Load()
	}
	return HotSettings{AlertEmail: a.config.AlertEmail, InternalSignups: a.config.InternalSignups, ProblemReportWorkspace: a.config.ProblemReportWorkspace,
		KBVideoMaxBytes: a.config.KBVideoMaxBytes, MailImageCacheBytes: a.config.MailImageCacheBytes}
}
