package httpapi

import (
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/url"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/metaconversions"
	"github.com/colliedesk/colliedesk/server/internal/telemetry"
)

const (
	cloudSignupPath  = "/api/v1/auth/cloud/signup"
	brandNameMessage = "This name is not available. Choose another name, or contact us if it is your own brand."
)

// refuseBrand answers 422 and reports true when name contains a denied brand on the hosted cloud,
// where a workspace's names end up in mail headers, its subdomain and its help center. A self-hosted
// server names things as its operator likes.
func (a *API) refuseBrand(response http.ResponseWriter, name string) bool {
	if _, denied := domain.DeniedBrand(name); denied && a.limits {
		writeError(response, http.StatusUnprocessableEntity, "name_not_allowed", brandNameMessage)
		return true
	}
	return false
}

// signUpCloud starts a trial: a person whose email the identity provider verified names a workspace
// and becomes its admin. A server without both cloud sign-in and billing answers 404. The response is the redeemed session, as for cloud sign-in.
func (a *API) signUpCloud(response http.ResponseWriter, request *http.Request) {
	// Only the hosted cloud, where cloud sign-in and billing are both configured, can start trials.
	if a.cloud == nil || a.polar == nil {
		writeError(response, http.StatusNotFound, "not_found", "Cloud sign-up is not configured.")
		return
	}
	if a.config.SignupDisabled {
		writeError(response, http.StatusServiceUnavailable, "signup_unavailable", "Sign-up is temporarily unavailable. Please try again later.")
		return
	}
	if request.Header.Get("Origin") != a.config.Origin {
		writeError(response, http.StatusForbidden, "csrf_rejected", "Origin does not match this Colliedesk instance.")
		return
	}
	token, ok := bearerToken(request.Header.Get("Authorization"))
	if !ok {
		writeError(response, http.StatusUnauthorized, "unauthorized", "A valid cloud session is required.")
		return
	}
	var input struct {
		WorkspaceName string  `json:"workspace_name"`
		Goal          *string `json:"goal"`
		Role          *string `json:"role"`
		Source        *string `json:"source"`
		Timezone      string  `json:"timezone"`
		Next          string  `json:"next"`
		// Attribution is the sign-in link's utm_* keys and click IDs, as the sign-in page kept them.
		Attribution map[string]string `json:"attribution"`
		personNameInput
	}
	if err := decodeJSON(request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "A workspace name is required.")
		return
	}
	names, refusal := input.names()
	if refusal != "" {
		writeError(response, http.StatusBadRequest, "invalid_request", refusal)
		return
	}
	onboarding := domain.Onboarding{Goal: input.Goal, Role: input.Role, Source: input.Source}
	// A tracking value the server does not accept is dropped, never refused: it must not cost a trial.
	attribution := domain.ParseAttribution(input.Attribution, a.now())
	verified, err := a.cloud.Verify(request.Context(), token)
	if err != nil {
		writeError(response, http.StatusUnauthorized, "unauthorized", "A valid cloud session is required.")
		return
	}
	ip := clientIP(request, a.config.TrustedProxies)
	internal := a.hot().InternalSignups.Match(verified, ip)
	via, app := a.signupVia(input.Next), ""
	if via == signupViaAIAppConnector {
		app = a.signupApp(request.Context(), input.Next)
	}
	workspace, err := a.auth.SignUpCloud(request.Context(), auth.SignUp{Internal: internal, App: app, Email: verified, Name: input.WorkspaceName, Admin: names, ClientIP: ip, HostedMailDomain: a.hostedMailDomain(), Onboarding: onboarding, Attribution: attribution})
	switch {
	case errors.Is(err, auth.ErrInvalidEmail):
		writeError(response, http.StatusBadRequest, "invalid_request", "The identity provider returned an email address this service cannot use.")
		return
	case errors.Is(err, auth.ErrInvalidOnboarding):
		writeError(response, http.StatusBadRequest, "invalid_request", "goal, role and source must each be one of their listed values.")
		return
	case errors.Is(err, auth.ErrInvalidName):
		writeError(response, http.StatusBadRequest, "invalid_request", "The workspace name must be 2 to 60 characters.")
		return
	case errors.Is(err, auth.ErrNameNotAllowed):
		writeError(response, http.StatusUnprocessableEntity, "name_not_allowed", brandNameMessage)
		return
	case errors.Is(err, auth.ErrTrialAlreadyUsed):
		writeError(response, http.StatusConflict, "trial_already_used", "This email already started a Colliedesk trial. Sign in instead, or contact us.")
		return
	case errors.Is(err, auth.ErrSignupRateLimited):
		writeError(response, http.StatusTooManyRequests, "rate_limited", "Too many sign-ups from this network. Try again tomorrow, or contact us.")
		return
	case errors.Is(err, auth.ErrSlugUnavailable):
		writeError(response, http.StatusConflict, "slug_unavailable", "No address was free for this name. Try a different name.")
		return
	case err != nil:
		writeInternalError(response, err)
		return
	}
	// Never the email, and the address only at debug level: the trial record keeps no raw address.
	slog.Info("cloud sign-up", "workspace", workspace.Slug)
	slog.Debug("cloud sign-up client", "client_ip", ip)
	result, _, err := a.auth.ExchangeCloud(request.Context(), verified, workspace.Slug, "Cloud sign-up")
	if err != nil {
		writeInternalError(response, err)
		return
	}
	// Counted only once the person has a session, so a failed sign-in is not a started trial. The
	// answers are fixed lists, never free text, and the event carries no email.
	properties := map[string]any{"signup_via": via}
	if app != "" {
		properties["signup_app"] = app
	}
	maps.Copy(properties, onboarding.Properties())
	maps.Copy(properties, attribution.Properties())
	if visitor := telemetry.WebsiteVisitorID(request); visitor != "" {
		properties["website_visitor_id"] = visitor
	}
	if internal {
		properties["internal"] = true
	}
	a.recordFunnel("trial_started", workspace.ID, properties)
	a.queueStartTrial(request, workspace.ID, attribution, ip)
	a.startOnBrowserTimezone(request.Context(), &result, input.Timezone)
	// A team that works the inbox only through an AI app gets something to work on at once; a web
	// sign-up keeps the empty inbox, which says the next step itself.
	if via == signupViaAIAppConnector {
		a.addSampleConversations(request.Context(), workspace.ID, result.Agent)
	}
	if !a.finishBrowserSignIn(response, request, &result, input.Next) {
		return
	}
	writeJSON(response, http.StatusCreated, result)
}

// How a trial started, as trial_started's signup_via says: a fixed value, never the page itself.
const (
	signupViaWeb            = "web"
	signupViaAIAppConnector = "ai_app_connector"
)

// signupVia says whether a sign-up came through an AI app's connector: its sign-in returns (next) to the
// consent page an AI app opens to connect with OAuth. Only that page of this server counts, as a path or
// under this server's origin; a query naming it, a longer path or another host is a sign-up on the web.
func (a *API) signupVia(next string) string {
	target, err := url.Parse(next)
	if err != nil || target.Opaque != "" || target.User != nil {
		return signupViaWeb
	}
	if (target.Scheme != "" || target.Host != "") && target.Scheme+"://"+target.Host != a.config.Origin {
		return signupViaWeb
	}
	if target.Path != oauthAuthorizePagePath {
		return signupViaWeb
	}
	return signupViaAIAppConnector
}

// queueStartTrial queues the report to Meta of a trial that came from a Meta ad. It only writes a row
// (metaconversions.Worker sends it), and a failure is logged: the trial exists either way. The Meta pixel's
// _fbp cookie goes with it when the browser has one: colliedesk.com sets it on .colliedesk.com only after
// the visitor accepted cookies there. Without a click ID nothing is queued, cookie or not.
func (a *API) queueStartTrial(request *http.Request, workspaceID string, attribution domain.Attribution, clientIP string) {
	if !a.config.MetaConversions.Enabled() || attribution.FBCLID == "" {
		return
	}
	err := metaconversions.RecordStartTrial(request.Context(), a.db, metaconversions.StartTrial{
		WorkspaceID: workspaceID, FBCLID: attribution.FBCLID, ClickIDSeenAt: attribution.ClickIDSeenAt, At: a.now(),
		ClientIP: clientIP, UserAgent: request.UserAgent(), SourceURL: a.config.Origin + "/sign-in", FBP: cookieValue(request, "_fbp"),
	})
	if err != nil {
		slog.Error("meta StartTrial not queued", "workspace", workspaceID, "error", err)
	}
}

// cookieValue is the value of the named cookie on request, or "".
func cookieValue(request *http.Request, name string) string {
	cookie, err := request.Cookie(name)
	if err != nil {
		return ""
	}
	return cookie.Value
}
