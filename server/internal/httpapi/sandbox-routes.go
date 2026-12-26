package httpapi

import (
	"maps"
	"net/http"

	"github.com/colliedesk/colliedesk/server/internal/auth"
)

// A sandbox (workspaces.sandbox_of) sends nothing and is connected to nothing. Three things keep it so:
// the database marks its outgoing messages sent without sending them, the mail gate drops every email
// about it, and this table refuses the calls that would connect it to something outside.
//
// sandboxRoutes says what a sandbox does on every route that reaches outside the server or connects the
// workspace to something (TestEveryRouteReachingOutsideSaysWhatASandboxDoes).

type sandboxKind int

const (
	sandboxSimulated sandboxKind = iota + 1
	sandboxAllowed
	sandboxRefused
)

type sandboxRule struct {
	kind sandboxKind
	// why is the reason an allowed route is safe, or the sentence a refused call answers with.
	why string
}

// simulated: the call works as usual and whatever it would send is only recorded as sent.
var simulated = sandboxRule{kind: sandboxSimulated}

func allowed(why string) sandboxRule { return sandboxRule{kind: sandboxAllowed, why: why} }
func refused(why string) sandboxRule { return sandboxRule{kind: sandboxRefused, why: why} }

var (
	noChannels    = refused("A sandbox has only its sample channel and connects to no mailbox or app. Do this in your workspace.")
	noPublicSite  = refused("A sandbox has no public help center, chat or web form. Do this in your workspace.")
	noImports     = refused("A sandbox holds sample data only and imports nothing. Import into your workspace.")
	noAutofix     = refused("A sandbox connects to no coding agent or GitHub. Set up Autofix in your workspace.")
	noBilling     = refused("A sandbox has no plan or billing of its own. Do this in your workspace.")
	noSupport     = refused("A sandbox sends nothing to anyone. Send this from your workspace.")
	noInvites     = refused("Members come into a sandbox from its workspace. Invite people in your workspace.")
	noWebhooks    = refused("A sandbox sends nothing to other systems. Add webhooks in your workspace.")
	noLookups     = refused("A sandbox connects to no lookup server: its customers are samples. Do this in your workspace.")
	ownAIKey      = allowed("the AI provider is the workspace's own key (the included AI is off on Cloud)")
	closedSite    = allowed("the sandbox's help center cannot be turned on, so nothing of it is public")
	nothingToStop = allowed("it removes or revokes something the sandbox cannot have been given")
)

var sandboxRoutes = map[string]sandboxRule{
	// Messages to customers: the database marks them sent, the mail gate drops the emails.
	"POST /api/v1/conversations":                                       simulated,
	"POST /api/v1/conversations/{id}/messages":                         simulated,
	"POST /api/v1/conversations/{id}/messages/{messageId}/retry":       simulated,
	"PATCH /api/v1/conversations/{id}":                                 simulated,
	"PATCH /api/v1/conversations":                                      simulated,
	"POST /api/v1/conversations/{id}/saved-replies/{replyId}/apply":    simulated,
	"POST /api/v1/saved-reply-applications/{id}/undo":                  simulated,
	"POST " + intakeDecideRoute:                                        simulated,
	"POST /api/v1/channels/{id}/held/replay":                           simulated,
	"POST /api/v1/operator/lifecycle-emails/{workspace_id}/{key}/send": allowed("an operator's call; a sandbox has no trial emails and the mail gate drops any"),

	"POST /api/v1/webhooks":                        noWebhooks,
	"PATCH /api/v1/webhooks/{id}":                  noWebhooks,
	"POST /api/v1/webhooks/{id}/secret":            noWebhooks,
	"POST /api/v1/webhooks/{id}/test":              noWebhooks,
	"POST /api/v1/webhooks/{id}/deliveries/resend": noWebhooks,
	"DELETE /api/v1/webhooks/{id}":                 nothingToStop,

	"POST /api/v1/billing/migration-request": noSupport,
	"POST " + problemReportPath:              noSupport,
	"POST /api/v1/auth/invites":              noInvites,
	"POST /api/v1/auth/invites/bulk":         noInvites,
	"POST /api/v1/auth/invites/{id}/resend":  noInvites,

	"POST /api/v1/ai/chat/preview":                  ownAIKey,
	"POST /api/v1/conversations/{id}/ai-drafts":     ownAIKey,
	"POST /api/v1/ai/backtests":                     ownAIKey,
	"POST /api/v1/ai/procedures/suggestions":        ownAIKey,
	"POST /api/v1/conversations/{id}/ai-triage":     ownAIKey,
	"POST /api/v1/kb/gaps/{id}/draft":               ownAIKey,
	"POST /api/v1/kb/gaps/import-drafts/{id}/start": ownAIKey,
	"POST /api/v1/intake/gatherings/{id}/requeue":   ownAIKey,
	"POST /api/v1/ai/models":                        ownAIKey,
	"POST /api/v1/ai/providers":                     ownAIKey,
	"PATCH /api/v1/ai/providers/{id}":               ownAIKey,
	"PUT /api/v1/ai/providers/{id}/key":             ownAIKey,
	"POST /api/v1/ai/providers/{id}/check":          ownAIKey,

	"POST /api/v1/ai/lookup-servers":                noLookups,
	"PATCH /api/v1/ai/lookup-servers/{id}":          noLookups,
	"PUT /api/v1/ai/lookup-servers/{id}/credential": noLookups,
	"POST /api/v1/ai/lookup-servers/{id}/check":     noLookups,
	"DELETE /api/v1/ai/lookup-servers/{id}":         nothingToStop,

	"POST /api/v1/imports":             noImports,
	"POST /api/v1/imports/{id}/start":  noImports,
	"PUT /api/v1/imports/{id}/sync":    noImports,
	"POST /api/v1/imports/{id}/sync":   noImports,
	"POST /api/v1/imports/{id}/switch": noImports,

	"POST /api/v1/conversations/{id}/fixes":                      noAutofix,
	"POST /api/v1/autofix/fixes/{id}/retry":                      noAutofix,
	"POST /api/v1/autofix/fixes/{id}/cancel":                     noAutofix,
	"PUT /api/v1/autofix/connectors/{kind}":                      noAutofix,
	"PUT /api/v1/autofix/connectors/cursor_api/key":              noAutofix,
	"POST /api/v1/autofix/connectors/{kind}/check":               noAutofix,
	"POST /api/v1/autofix/github/installations":                  noAutofix,
	"GET /api/v1/autofix/github/installations/{id}/repositories": noAutofix,
	"POST /api/v1/autofix/repos":                                 noAutofix,
	"DELETE /api/v1/autofix/github/installations/{id}":           nothingToStop,

	"POST /api/v1/billing/checkout":   noBilling,
	"POST /api/v1/billing/portal":     noBilling,
	"POST /api/v1/trial-offer/accept": noBilling,

	"POST /api/v1/channels":                                noChannels,
	"PUT /api/v1/channels/email":                           noChannels,
	"POST " + gmailPath:                                    noChannels,
	"POST " + microsoftPath:                                noChannels,
	"POST /api/v1/channels/{id}/email/gmail":               noChannels,
	"POST /api/v1/channels/{id}/email/microsoft":           noChannels,
	"POST /api/v1/channels/{id}/check":                     noChannels,
	"PUT /api/v1/channels/{id}/credentials":                noChannels,
	"POST /api/v1/channels/email/secret":                   noChannels,
	"POST /api/v1/channels/{id}/email/secret":              noChannels,
	"POST /api/v1/channels/email/domain-verification":      noChannels,
	"POST /api/v1/channels/{id}/email/domain-verification": noChannels,
	"POST /api/v1/channels/email/test-message":             noChannels,
	"POST /api/v1/channels/{id}/email/test-message":        noChannels,
	"POST /api/v1/channels/{id}/email/forwarding-check":    noChannels,
	"DELETE /api/v1/channels/email":                        noChannels,
	"DELETE /api/v1/channels/{id}":                         noChannels,
	"DELETE " + gmailPath:                                  nothingToStop,
	"DELETE /api/v1/channels/{id}/email/gmail":             nothingToStop,

	"POST /api/v1/kb/images/import":           refused("A sandbox fetches nothing from the web. Upload the image file instead."),
	"PUT /api/v1/help-center/analytics":       noPublicSite,
	"POST /api/v1/help-center/analytics/test": noPublicSite,
	"POST /api/v1/help-center/domain/check":   noPublicSite,
	"PUT /api/v1/help-center":                 noPublicSite,
	"PUT /api/v1/help-chat/live":              noPublicSite,
	"PUT /api/v1/help-center/domain":          noPublicSite,
	"POST /api/v1/help-centers":               noPublicSite,
	"PATCH /api/v1/help-centers/{id}":         noPublicSite,
	"PUT /api/v1/channels/web-form":           noPublicSite,
	"PATCH /api/v1/workspace/slug":            refused("A sandbox keeps its address. Change your workspace's address in the workspace."),
	"POST /api/v1/results/share-link":         refused("A sandbox's results are sample data and cannot be shared by link."),

	"PUT /api/v1/help-center/theme":                                                  closedSite,
	"PUT /api/v1/help-center/languages":                                              closedSite,
	"PUT /api/v1/help-center/search-console":                                         closedSite,
	"DELETE /api/v1/help-center/domain":                                              closedSite,
	"DELETE /api/v1/help-centers/{id}":                                               closedSite,
	"PATCH /api/v1/kb/collections/{id}":                                              closedSite,
	"POST /api/v1/kb/collections/{id}/restore":                                       closedSite,
	"PUT /api/v1/kb/order":                                                           closedSite,
	"PUT /api/v1/kb/collections/{id}/translations/{locale}":                          closedSite,
	"DELETE /api/v1/kb/collections/{id}/translations/{locale}":                       closedSite,
	"POST /api/v1/kb/articles":                                                       closedSite,
	"PATCH /api/v1/kb/articles/{id}":                                                 closedSite,
	"POST /api/v1/kb/articles/{id}/draft/publish":                                    closedSite,
	"POST /api/v1/kb/articles/{id}/translations/{locale}/draft/publish":              closedSite,
	"POST /api/v1/kb/articles/publish":                                               closedSite,
	"POST /api/v1/kb/articles/bulk":                                                  closedSite,
	"POST /api/v1/kb/bulk-operations/{id}/undo":                                      closedSite,
	"POST /api/v1/kb/articles/{id}/votes/reset":                                      closedSite,
	"DELETE /api/v1/kb/articles/{id}":                                                closedSite,
	"POST /api/v1/kb/articles/{id}/restore":                                          closedSite,
	"POST /api/v1/kb/articles/{id}/translations":                                     closedSite,
	"PATCH /api/v1/kb/articles/{id}/translations/{locale}":                           closedSite,
	"PUT /api/v1/kb/articles/{id}/translations/{locale}/attachments":                 closedSite,
	"DELETE /api/v1/kb/articles/{id}/translations/{locale}":                          closedSite,
	"POST /api/v1/kb/articles/{id}/translations/{locale}/restore":                    closedSite,
	"POST /api/v1/kb/articles/{id}/translations/{locale}/versions/{version}/restore": closedSite,
	"POST /api/v1/kb/media/{id}/replace":                                             closedSite,
	"POST /api/v1/kb/media-replacements/{id}/undo":                                   closedSite,
	"PATCH /api/v1/agents/me/display-name":                                           closedSite,
	"PATCH /api/v1/agents/{id}":                                                      closedSite,
}

// SandboxRoutesTable says, per route, whether a sandbox refuses it, for the gate tests.
func SandboxRoutesTable() map[string]bool {
	table := map[string]bool{}
	for route, rule := range maps.All(sandboxRoutes) {
		table[route] = rule.kind == sandboxRefused
	}
	return table
}

// refuseInSandbox answers 409 sandbox_refused and reports true when the call would connect a sandbox to
// something outside.
func refuseInSandbox(response http.ResponseWriter, route Route, who auth.Principal) bool {
	rule := sandboxRoutes[route.Method+" "+route.Pattern]
	if !who.Workspace.Sandbox || rule.kind != sandboxRefused {
		return false
	}
	writeError(response, http.StatusConflict, "sandbox_refused", rule.why)
	return true
}
