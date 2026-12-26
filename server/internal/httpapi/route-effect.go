package httpapi

import (
	"maps"
	"strings"
)

// Effect is what a route does to the workspace and to the people outside it. The MCP tools take their
// readOnlyHint and destructiveHint from the routes they call, so a route that changes what it does
// changes those hints with it, and a client asks before the calls that need it.
type Effect int

const (
	// EffectUnknown: the route has not said what it does (a DELETE with no row in routeEffects).
	EffectUnknown Effect = iota
	// Reads: nothing stored changes and nothing leaves the server for a person.
	Reads
	// Changes: it changes the workspace, and another call can change it back (a delete into the trash
	// is one).
	Changes
	// Final: it cannot be undone. It reaches a customer, deletes for good, or revokes a sign-in, a
	// link or a key.
	Final
	// ByBody: the body decides (a note or a reply on the same route), so each tool says what the body
	// it always sends does.
	ByBody
)

// RouteEffect says what the route "METHOD pattern" does: its row in routeEffects, else Reads for a GET
// and Changes for a POST, PUT or PATCH. A DELETE has no default: it is in the trash or gone for good,
// and only its row says which.
func RouteEffect(route string) Effect {
	if effect, ok := routeEffects[route]; ok {
		return effect
	}
	method, _, _ := strings.Cut(route, " ")
	switch method {
	case "GET":
		return Reads
	case "POST", "PUT", "PATCH":
		return Changes
	}
	return EffectUnknown
}

// RouteEffectTable returns the routes that do not follow their method's default, for the gate tests.
func RouteEffectTable() map[string]Effect { return maps.Clone(routeEffects) }

// routeEffects lists every DELETE and every other route that does not do what its method says.
var routeEffects = map[string]Effect{
	// A POST that stores nothing: it checks or previews what the body would do.
	"POST /api/v1/ai/models":                        Reads,
	"POST /api/v1/conversations/{id}/fixes/preview": Reads,
	"POST /api/v1/help-center/theme/check":          Reads,
	"POST /api/v1/help-center/theme/preview":        Reads,
	"POST /api/v1/operator/config/check":            Reads,
	// A web form's page asks which articles may answer what a visitor writes; the words are sent in
	// the body so no address or log keeps them, and nothing is stored.
	"POST " + webFormSuggestPattern: Reads,

	// The body decides: a note stays in the team, a reply or a started conversation reaches the customer.
	"POST /api/v1/conversations":               ByBody,
	"POST /api/v1/conversations/{id}/messages": ByBody,
	// With reply, a saved reply's application emails the reply; without, it changes the conversation.
	"POST /api/v1/conversations/{id}/saved-replies/{replyId}/apply": ByBody,

	// A POST, PUT or PATCH that cannot be undone.
	"POST /api/v1/conversations/{id}/messages/{messageId}/retry": Final, // sends the reply again
	"POST /api/v1/kb/media/purge":                                Final, // deletes trashed files for good
	"POST /api/v1/auth/logout":                                   Final, // revokes the session or token
	"POST /api/v1/operator/auth/logout":                          Final,
	"POST /api/v1/channels/email/secret":                         Final, // the old forwarding address stops
	"POST /api/v1/channels/{id}/email/secret":                    Final,
	"POST /api/v1/imports/{id}/undo":                             Final, // deletes what the import made
	"POST /api/v1/channels/{id}/held/discard":                    Final, // held messages are dropped
	"POST /api/v1/kb/articles/{id}/votes/reset":                  Final, // the earlier votes stay readable, never count again
	"POST /api/v1/kb/articles/{id}/conflicts/clear":              Final, // no undo: the cleared replies stay readable, and a new contradiction flags the article again

	// What a webhook sent cannot be taken back, and a deleted one is gone with its log.
	"POST /api/v1/webhooks/{id}/test":              Final,
	"POST /api/v1/webhooks/{id}/deliveries/resend": Final,
	"DELETE /api/v1/webhooks/{id}":                 Final,

	// A drafted trial email goes to the customer, or is dropped and never drafted again (#242).
	"POST /api/v1/operator/lifecycle-emails/{workspace_id}/{key}/send":    Final,
	"POST /api/v1/operator/lifecycle-emails/{workspace_id}/{key}/discard": Final,

	// A DELETE that cannot be undone: gone for good, or a revocation.
	"DELETE /api/v1/auth/sessions/{id}":                        Final,
	"DELETE /api/v1/auth/invites/{id}":                         Final,
	"DELETE /api/v1/operator/operators/{id}":                   Final,
	"DELETE /api/v1/operator/sessions/{id}":                    Final,
	"DELETE /api/v1/conversations/{id}/time-entries/{entryId}": Changes, // restore brings it back
	"DELETE /api/v1/tags/{id}":                                 Final,
	"DELETE /api/v1/conversation-fields/{id}":                  Final, // only a field nothing ever used
	"DELETE /api/v1/groups/{id}":                               Final, // only a group nothing ever used
	"DELETE /api/v1/channels/{id}":                             Final,
	"DELETE /api/v1/channels/email":                            Final,
	"DELETE /api/v1/channels/email/gmail":                      Final,
	"DELETE /api/v1/channels/{id}/email/gmail":                 Final,
	"DELETE /api/v1/channels/email/microsoft":                  Final,
	"DELETE /api/v1/channels/{id}/email/microsoft":             Final,
	"DELETE /api/v1/ai/providers/{id}":                         Final, // erases its key
	"DELETE /api/v1/ai/lookup-servers/{id}":                    Final, // erases its credential
	"DELETE /api/v1/ai/chat/sessions/{id}":                     Final,
	"DELETE /api/v1/ai/backtests/{id}":                         Final, // erases its drafts
	"DELETE /api/v1/autofix/github/installations/{id}":         Final,
	"DELETE /api/v1/autofix/repos/{id}":                        Final,
	"DELETE /api/v1/autofix/connectors/cursor_api/key":         Final, // erases the key
	"DELETE " + sandboxPath:                                    Final, // everything in the sandbox
	"POST " + sandboxResetPath:                                 Final, // deletes what was added to the sandbox
	"DELETE /api/v1/results/share-link":                        Final, // the link stops; a new one has a new address

	// A DELETE that another call reverses: a trash with undelete, an unlink, a switch turned off.
	"DELETE /api/v1/conversations/{id}/tags/{tagId}": Changes,
	// Takes a check of a reply AI sent back; PUT sets it again (#281).
	"DELETE /api/v1/conversations/{id}/ai-drafts/{draftId}/check": Changes,
	"DELETE /api/v1/conversations/{id}/presence/{clientId}":       Changes,
	"DELETE /api/v1/conversations/{id}/article-request":           Changes,
	"DELETE /api/v1/contacts/{id}/merges/{mergeId}":               Changes,
	"DELETE /api/v1/saved-replies/{id}":                           Changes,
	"DELETE /api/v1/ai/procedures/{id}":                           Changes,
	"DELETE /api/v1/kb/templates/{id}":                            Changes,
	"DELETE /api/v1/saved-views/{id}":                             Changes,
	"DELETE /api/v1/rules/{id}":                                   Changes,
	"DELETE /api/v1/kb/collections/{id}":                          Changes,
	"DELETE /api/v1/kb/collections/{id}/translations/{locale}":    Changes,
	"DELETE /api/v1/kb/articles/{id}":                             Changes,
	"DELETE /api/v1/kb/articles/{id}/translations/{locale}":       Changes,
	"DELETE /api/v1/kb/articles/{id}/ai-exclusion":                Changes,
	"DELETE /api/v1/kb/articles/{id}/draft":                       Changes,
	"DELETE /api/v1/kb/articles/{id}/translations/{locale}/draft": Changes,
	"DELETE /api/v1/kb/media/{id}":                                Changes,
	"DELETE /api/v1/kb/media-uploads/{id}":                        Changes,
	"DELETE /api/v1/help-center/domain":                           Changes,
	"DELETE /api/v1/help-centers/{id}":                            Final,
	"DELETE /api/v1/imports/{id}/people/{externalId}/link":        Changes,
	"DELETE /api/v1/ai/source-consents/{class}":                   Changes,
	"DELETE /api/v1/autofix/repos/{id}/include-notes":             Changes,
	"DELETE /api/v1/autofix/fixes/{id}/deployed":                  Changes,
	"DELETE /api/v1/autofix/fixes/{id}/pull-request":              Changes,
	"DELETE /api/v1/autofix/connectors/{kind}":                    Changes,
	"DELETE /api/v1/roles/{id}":                                   Changes,

	// Brings a dismissed setup step back, and resumes a workspace's paused trial emails (#242).
	"DELETE /api/v1/workspace/setup/steps/{step}/dismissal": Changes,
	"DELETE /api/v1/operator/trials/{workspace_id}/pause":   Changes,
}

// RouteReachesOutside says the route may reach people or systems outside the workspace (the MCP
// openWorldHint): it emails or messages a customer, calls a third party in the request or in a job it
// queues, or changes what the public help center shows. "May": a route that does so only for some
// bodies or states is listed too.
func RouteReachesOutside(route string) bool { _, ok := routesReachingOutside[route]; return ok }

// RoutesReachingOutsideTable returns routesReachingOutside, for the gate tests.
func RoutesReachingOutsideTable() map[string]string { return maps.Clone(routesReachingOutside) }

// routesReachingOutside lists each such route with what it reaches. On the two routes the body decides
// (ByBody), a tool reaches outside only when its body is Final: a reply, a started conversation.
var routesReachingOutside = map[string]string{
	// A customer or someone outside the team gets a message.
	"POST /api/v1/conversations":                                    "starts the conversation by email",
	"POST /api/v1/conversations/{id}/messages":                      "a reply is emailed",
	"POST /api/v1/conversations/{id}/messages/{messageId}/retry":    "sends the reply again",
	"PATCH /api/v1/conversations/{id}":                              "a status change may tell the customer in their chat, or ask them for a rating by email",
	"PATCH /api/v1/conversations":                                   "status changes may tell the customers in their chats, or ask them for a rating by email",
	"POST /api/v1/conversations/{id}/saved-replies/{replyId}/apply": "a reply is emailed, and a status change may tell the customer in their chat or ask them for a rating by email",
	"POST /api/v1/saved-reply-applications/{id}/undo":               "a status change may tell the customer in their chat",
	"POST " + intakeDecideRoute:                                     "creating replays the chat, which may send the received notice",
	"POST /api/v1/channels/{id}/held/replay":                        "replaying may send the received notice",
	"POST /api/v1/billing/migration-request":                        "emails Colliedesk support",
	"POST " + problemReportPath:                                     "files the report with Colliedesk support",

	// The team's support mailbox gets a short email.
	"POST /api/v1/channels/{id}/email/forwarding-check": "emails the support address",
	// A person invited by email gets their link (#444).
	"POST /api/v1/auth/invites/bulk":        "emails each invited person their link",
	"POST /api/v1/auth/invites/{id}/resend": "emails the invited person their link",
	// The workspace's events are sent to an address an admin typed (#336).
	"POST /api/v1/webhooks":                        "conversations are sent to the address",
	"PATCH /api/v1/webhooks/{id}":                  "conversations are sent to the address",
	"POST /api/v1/webhooks/{id}/secret":            "changes how what is sent there is signed",
	"POST /api/v1/webhooks/{id}/test":              "sends a sample event to the address",
	"POST /api/v1/webhooks/{id}/deliveries/resend": "sends events to the address again",

	// A drafted trial email an operator sends (#242).
	"POST /api/v1/operator/lifecycle-emails/{workspace_id}/{key}/send": "emails the trial email to the workspace's team",

	// A third party is called, in the request or in a job it queues.
	"POST /api/v1/ai/chat/preview":                               "AI provider",
	"POST /api/v1/conversations/{id}/ai-drafts":                  "AI provider",
	"POST /api/v1/ai/backtests":                                  "AI provider",
	"POST /api/v1/ai/procedures/suggestions":                     "AI provider",
	"POST /api/v1/conversations/{id}/ai-triage":                  "AI provider",
	"POST /api/v1/kb/gaps/{id}/draft":                            "AI provider",
	"POST /api/v1/kb/gaps/import-drafts/{id}/start":              "AI provider",
	"POST /api/v1/intake/gatherings/{id}/requeue":                "AI provider",
	"POST /api/v1/ai/models":                                     "AI provider",
	"POST /api/v1/ai/providers":                                  "AI provider",
	"PATCH /api/v1/ai/providers/{id}":                            "AI provider",
	"PUT /api/v1/ai/providers/{id}/key":                          "AI provider",
	"POST /api/v1/ai/providers/{id}/check":                       "AI provider",
	"POST /api/v1/ai/lookup-servers":                             "the workspace's MCP server",
	"PUT /api/v1/ai/lookup-servers/{id}/credential":              "the workspace's MCP server",
	"POST /api/v1/ai/lookup-servers/{id}/check":                  "the workspace's MCP server",
	"POST /api/v1/imports":                                       "Freshdesk",
	"POST /api/v1/imports/{id}/start":                            "Freshdesk",
	"PUT /api/v1/imports/{id}/sync":                              "Freshdesk",
	"POST /api/v1/imports/{id}/sync":                             "Freshdesk",
	"POST /api/v1/imports/{id}/switch":                           "Freshdesk",
	"POST /api/v1/conversations/{id}/fixes":                      "Cursor or GitHub",
	"POST /api/v1/autofix/fixes/{id}/retry":                      "Cursor or GitHub",
	"POST /api/v1/autofix/fixes/{id}/cancel":                     "Cursor or GitHub",
	"PUT /api/v1/autofix/connectors/cursor_api/key":              "Cursor",
	"POST /api/v1/autofix/connectors/{kind}/check":               "Cursor",
	"GET /api/v1/autofix/github/installations/{id}/repositories": "GitHub",
	"POST /api/v1/autofix/repos":                                 "GitHub",
	"DELETE /api/v1/autofix/github/installations/{id}":           "GitHub",
	"POST /api/v1/billing/checkout":                              "billing provider",
	"POST /api/v1/billing/portal":                                "billing provider",
	"POST /api/v1/channels/email/domain-verification":            "DNS or the mail provider",
	"POST /api/v1/channels/{id}/email/domain-verification":       "DNS or the mail provider",
	"POST /api/v1/help-center/domain/check":                      "DNS and the custom domain",
	"DELETE /api/v1/channels/email":                              "revokes the Google grant",
	"DELETE /api/v1/channels/email/gmail":                        "revokes the Google grant",
	"DELETE /api/v1/channels/{id}/email/gmail":                   "revokes the Google grant",
	"DELETE /api/v1/channels/{id}":                               "revokes an email channel's Google grant",
	"POST /api/v1/kb/images/import":                              "downloads the image from its web address",
	"PUT /api/v1/help-center/analytics":                          "sends readers' page views to GA4 or Plausible",
	"POST /api/v1/help-center/analytics/test":                    "GA4 or Plausible",

	// What the public help center, a public link or the public web form shows.
	"PUT /api/v1/help-center":                                                        "public site",
	"PUT /api/v1/help-chat/live":                                                     "public site",
	"PUT /api/v1/help-center/theme":                                                  "public site",
	"PUT /api/v1/help-center/languages":                                              "public site",
	"PUT /api/v1/help-center/search-console":                                         "public site",
	"PUT /api/v1/help-center/domain":                                                 "public site",
	"DELETE /api/v1/help-center/domain":                                              "public site",
	"POST /api/v1/help-centers":                                                      "public site",
	"PATCH /api/v1/help-centers/{id}":                                                "public site",
	"DELETE /api/v1/help-centers/{id}":                                               "public site",
	"PATCH /api/v1/workspace/slug":                                                   "public site address",
	"PATCH /api/v1/kb/collections/{id}":                                              "public site",
	"POST /api/v1/kb/collections/{id}/restore":                                       "public site",
	"PUT /api/v1/kb/order":                                                           "public site",
	"PUT /api/v1/kb/collections/{id}/translations/{locale}":                          "public site",
	"DELETE /api/v1/kb/collections/{id}/translations/{locale}":                       "public site",
	"POST /api/v1/kb/articles":                                                       "may publish",
	"PATCH /api/v1/kb/articles/{id}":                                                 "may publish or unpublish, or change the author a published article shows",
	"POST /api/v1/kb/articles/{id}/draft/publish":                                    "public site",
	"POST /api/v1/kb/articles/{id}/translations/{locale}/draft/publish":              "public site",
	"POST /api/v1/kb/articles/publish":                                               "public site",
	"POST /api/v1/kb/articles/bulk":                                                  "may publish or unpublish, or change the author published articles show",
	"POST /api/v1/kb/bulk-operations/{id}/undo":                                      "may republish or unpublish",
	"POST /api/v1/kb/articles/{id}/votes/reset":                                      "the count a published article shows",
	"DELETE /api/v1/kb/articles/{id}":                                                "may unpublish",
	"POST /api/v1/kb/articles/{id}/restore":                                          "may republish",
	"POST /api/v1/kb/articles/{id}/translations":                                     "may publish",
	"PATCH /api/v1/kb/articles/{id}/translations/{locale}":                           "may change a published translation",
	"PUT /api/v1/kb/articles/{id}/translations/{locale}/attachments":                 "may change a published translation",
	"DELETE /api/v1/kb/articles/{id}/translations/{locale}":                          "may unpublish",
	"POST /api/v1/kb/articles/{id}/translations/{locale}/restore":                    "may republish",
	"POST /api/v1/kb/articles/{id}/translations/{locale}/versions/{version}/restore": "may change a published translation",
	"POST /api/v1/kb/media/{id}/replace":                                             "published articles show it",
	"POST /api/v1/kb/media-replacements/{id}/undo":                                   "published articles show it",
	"POST /api/v1/results/share-link":                                                "a public link",
	"PUT /api/v1/channels/web-form":                                                  "the public form",
	// A help center that shows authors shows the member's public name, else display name, on the
	// articles they wrote (show_author).
	"PATCH /api/v1/agents/me/display-name": "the author name published articles show",
	"PATCH /api/v1/agents/{id}":            "the author name published articles show",
}
