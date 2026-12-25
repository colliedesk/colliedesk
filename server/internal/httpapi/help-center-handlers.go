package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/channels/hcrequest"
	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

const (
	helpCenterTLSAskPath = "/api/v1/public/help-center/tls-ask"
	// helpCenterPagesPerAddress is how many help center pages one client address may load per minute,
	// across every workspace; a reader never comes near it, a crawler slows down.
	helpCenterPagesPerAddress = 600
	// helpCenterSearchesPerAddress is how many help center searches one client address may run per
	// minute, across every workspace. A search reads every article of the workspace.
	helpCenterSearchesPerAddress = 30
	// helpCenterSuggestionsPerAddress is how many lists of suggestions one client address may ask for per
	// minute, across every workspace, besides the pages' limit. A key typed is a request (the script
	// waits 200 ms and cancels the one before), so a reader who types a question sends 5 to 10: 30 a
	// minute, a search's limit, would end after three questions. 120 is about four times the database
	// work of the 30 searches.
	helpCenterSuggestionsPerAddress = 120
	// requestSuggestionsPerMinute is how many lists of articles one client address may ask a web form
	// for while writing a request; the page asks after a pause in typing, so a person sends a few.
	requestSuggestionsPerMinute = 30
	// requestsAvoidedPerHour is how many presses of "This answered my question" one client address may
	// send per hour, across every form.
	requestsAvoidedPerHour = 10
	// helpCenterVotesPerAddress is how many votes one client address may post per minute, across every
	// workspace: a reader votes once or twice, a script that sends more slows down.
	helpCenterVotesPerAddress = 20
	// helpCenterVoteKeyName names the server secret that keys the address hash a vote keeps.
	helpCenterVoteKeyName = "kb_vote_address_key"
	// helpCenterSearchKeyName names the server secret that signs the search a result link carries.
	helpCenterSearchKeyName = "kb_search_link_key"
	// helpCenterHostLookupsPerAddress is how many host names the server does not know one client
	// address may make it look up per minute; each is a privileged query, and a random Host header
	// is free to send.
	helpCenterHostLookupsPerAddress = 10
)

func (a *API) newHelpCenter() *helpcenter.Site {
	return helpcenter.New(helpcenter.Config{Store: a.store, Objects: a.config.Attachments, Origin: a.config.Origin,
		Domain: a.config.HelpCenterDomain, Version: a.config.Version, Allow: a.allowHelpCenter, AllowLookup: a.allowHelpCenterHostLookup,
		AllowSuggest: a.allowHelpCenterSuggest, Now: a.now, AllowVote: a.allowHelpCenterVote, VoteKey: a.helpCenterKey(helpCenterVoteKeyName, "vote address key"),
		SearchKey:     a.helpCenterKey(helpCenterSearchKeyName, "search link key"),
		Client:        func(request *http.Request) string { return clientAddress(request, a.config.TrustedProxies) },
		ChannelRoutes: a.channelHelpCenterRoutes(), Additions: a.channelHelpCenterAdditions(),
		PageViews: a.config.PageViews, Team: signedIn,
		AllowRequest: a.allowHelpCenterRequest, ReceiveRequest: a.receiveHelpCenterRequest, AllowAvoided: a.allowRequestAvoided})
}

// allowRequestAvoided charges a press of "This answered my question" (the help center's request form or a
// web form) to its client address: a customer presses it once in a while, a script that counts more stops.
func (a *API) allowRequestAvoided(request *http.Request) (bool, time.Duration) {
	return a.requestsAvoided.allow(clientAddress(request, a.config.TrustedProxies), a.now())
}

// allowHelpCenterRequest charges a post to the request pages (a request, a sign-in link) to its client
// address, as the web form charges a submission: only once its origin passed.
func (a *API) allowHelpCenterRequest(request *http.Request) (bool, time.Duration) {
	return a.helpCenterRequests.allow(clientAddress(request, a.config.TrustedProxies), a.now())
}

// receiveHelpCenterRequest hands a request its visitor confirmed to its channel's pipeline, the one
// writer of conversations from a channel, and returns the conversation it opened, or found when the same
// request was confirmed before (its message is stored once, by the request's id).
func (a *API) receiveHelpCenterRequest(ctx context.Context, channel channels.Channel, request store.HelpCenterRequestConfirmation) (string, error) {
	confirmed := hcrequest.Confirmed{RequestID: request.ID, Email: request.Email, Subject: request.Subject, Description: request.Description,
		SubmittedAt: request.SubmittedAt}
	for _, file := range request.Files {
		confirmed.Files = append(confirmed.Files, hcrequest.File{Name: file.Name, ContentType: file.ContentType, Key: file.Object.Key,
			Size: file.Object.Size, SHA256: file.Object.SHA256})
	}
	body, err := json.Marshal(confirmed)
	if err != nil {
		return "", err
	}
	results, err := a.pipeline.Receive(ctx, channel, []channels.Raw{{JSON: body, ReceivedAt: a.now()}})
	if err != nil {
		return "", err
	}
	for _, result := range results {
		switch {
		case result.ConversationID != nil && *result.ConversationID != "":
			return *result.ConversationID, nil
		// The channel's rules kept it from the inbox (a blocked sender) or hold it for a person: the
		// request is confirmed all the same, and the team decides what it becomes.
		case result.Status == channels.ResultDropped || result.Status == channels.ResultHeld:
			return "", nil
		}
	}
	return "", fmt.Errorf("the confirmed request opened no conversation (%+v)", results)
}

// signedIn reports whether request carries a Colliedesk session: a team member looking at the help
// center. The cookie is not checked; a forged one only leaves that page view uncounted.
func signedIn(request *http.Request) bool {
	_, err := request.Cookie(sessionCookie)
	return err == nil
}

// allowHelpCenter charges a help center request to its client address: every page to one limiter, and
// a search to a second, smaller one as well.
func (a *API) allowHelpCenter(request *http.Request, search bool) (bool, time.Duration) {
	client, now := clientAddress(request, a.config.TrustedProxies), a.now()
	if allowed, wait := a.helpCenterPages.allow(client, now); !allowed {
		return false, wait
	}
	if search {
		return a.helpCenterSearches.allow(client, now)
	}
	return true, 0
}

// allowHelpCenterSuggest charges a list of suggestions to its client address, besides the pages' limit.
func (a *API) allowHelpCenterSuggest(request *http.Request) (bool, time.Duration) {
	return a.helpCenterSuggestions.allow(clientAddress(request, a.config.TrustedProxies), a.now())
}

// allowHelpCenterVote charges a vote whose origin passed to its client address.
func (a *API) allowHelpCenterVote(request *http.Request) (bool, time.Duration) {
	return a.helpCenterVotes.allow(clientAddress(request, a.config.TrustedProxies), a.now())
}

// helpCenterKey loads a key of the help center from the database, where the first process to start
// stored it: every replica, deploy and restart uses the same one, so the readers one address adds to an
// article are counted across them and a search link signed by one opens on another. Without it the
// server stops, with the reason.
func (a *API) helpCenterKey(name, what string) []byte {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	key, err := a.store.ServerSecret(ctx, name)
	if err != nil {
		panic(fmt.Sprintf("cannot read the %s from the database (run `collie migrate` first?): %v", what, err))
	}
	return key
}

// allowHelpCenterHostLookup charges a lookup of a host name the server does not know to the request's
// client address, before the privileged query runs.
func (a *API) allowHelpCenterHostLookup(request *http.Request) (bool, time.Duration) {
	return a.helpCenterHostLookups.allow(clientAddress(request, a.config.TrustedProxies), a.now())
}

// helpCenterHome is the public address of the requesting workspace's help center, its custom domain
// while that is active and the workspace is paid (helpcenter.SiteURL); on a failure it answers and
// reports false.
func (a *API) helpCenterHome(response http.ResponseWriter, request *http.Request) (string, bool) {
	who := principal(request)
	if awaitingPayment(who.Access) {
		return helpcenter.SiteURL(a.config.Origin, a.config.HelpCenterDomain, who.Workspace.Slug, ""), true
	}
	home, err := a.helpCenter.Address(request.Context(), who.Workspace.ID, who.Workspace.Slug)
	if err != nil {
		writeStoreError(response, err)
		return "", false
	}
	return home, true
}

// WrapHelpCenter serves the public help centers in front of next (the web app and the API).
// A page of the app loaded on APP_ORIGIN with a session of a workspace that has its own host moves there.
func (s *Server) WrapHelpCenter(next http.Handler) http.Handler {
	return s.api.helpCenter.Wrap(s.api.handOffAppPages(next))
}

// askHelpCenterCertificate answers the reverse proxy's on-demand TLS question: 200 only for a workspace's
// own host name <slug>.<HELP_CENTER_DOMAIN> (its root leads to the desk's sign-in, so every existing
// workspace has one, whatever its help center), or a host name the server serves a help center on that
// is open (on, workspace not locked): a claim's CNAME target hc-<claim>.<HELP_CENTER_DOMAIN> (which redirects), an active custom domain, or a
// pending one whose DNS check passes now. Every other case is the same 404, so the proxy never gets a
// certificate for a name nobody serves, and the answer tells nothing about why. A claim target or custom
// domain is looked up through helpcenter.Site.CertifyHost: names nobody claims are remembered, and a
// client may make the server look up only helpCenterHostLookupsPerAddress unknown names a minute.
func (a *API) askHelpCenterCertificate(response http.ResponseWriter, request *http.Request) {
	name := request.URL.Query().Get("domain")
	if len(name) > 253 {
		writeError(response, http.StatusNotFound, "not_found", "The requested resource was not found.")
		return
	}
	var open bool
	var err error
	if slug, ok := helpcenter.DomainSlug(name, a.config.HelpCenterDomain); ok {
		_, open, err = a.store.WorkspaceForMailSlug(request.Context(), slug)
	} else if claim, ok := helpcenter.DomainClaim(name, a.config.HelpCenterDomain); ok {
		open, err = a.helpCenter.CertifyHost(request, helpcenter.ClaimHost(a.config.HelpCenterDomain, claim),
			func(ctx context.Context) (bool, bool, error) { return a.certifyClaimHost(ctx, claim) })
	} else if host, invalid := helpcenter.CustomHost(name, a.config.Origin, a.config.HelpCenterDomain); invalid == nil {
		open, err = a.helpCenter.CertifyHost(request, host,
			func(ctx context.Context) (bool, bool, error) { return a.certifyCustomHost(ctx, host) })
	}
	if err != nil {
		writeInternalError(response, err)
		return
	}
	if !open {
		writeError(response, http.StatusNotFound, "not_found", "The requested resource was not found.")
		return
	}
	response.Header().Set("Cache-Control", "no-store")
	response.WriteHeader(http.StatusOK)
}

// HelpCenterRoutes lists the channel types' routes below every help center, "METHOD path", for the
// gate that holds them to the contract.
func (s *Server) HelpCenterRoutes() []string {
	var list []string
	for _, route := range s.api.channelHelpCenterRoutes() {
		list = append(list, route.Method+" "+route.Path)
	}
	return list
}
