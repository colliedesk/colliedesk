package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/serverconfig"
	"github.com/colliedesk/colliedesk/server/internal/workspacehost"
)

func (a *API) getConfig(response http.ResponseWriter, _ *http.Request) {
	enabled := a.featureOn(serverconfig.FeatureCloudSignIn)
	var publishableKey *string
	if enabled {
		publishableKey = &a.config.CloudAuth.PublishableKey
	}
	version := a.config.Version
	if version == "" {
		version = "dev"
	}
	writeJSON(response, http.StatusOK, map[string]any{
		"version": version,
		// app_origin is APP_ORIGIN: where a person finds their workspace and signs a new team up, also
		// when the page runs on a workspace's own host.
		"app_origin":    a.config.Origin,
		"cloud_sign_in": map[string]any{"enabled": enabled, "publishable_key": publishableKey},
		// switched_off: billing is set up but the operator switched it off; a workspace with a subscription
		// still sees its plan and the portal.
		"billing": map[string]any{"enabled": a.featureOn(serverconfig.FeatureBilling), "switched_off": a.polar != nil && a.switchedOff(serverconfig.FeatureBilling)},
		// Same condition as signUpCloud: 404 unless both are configured, 503 while its settings are missing,
		// 409 feature_off while an operator switched it (or cloud sign-in, or billing) off.
		"signup":            map[string]any{"enabled": a.featureOn(serverconfig.FeatureSignup)},
		"limits":            map[string]any{"outgoing_attachments_bytes": attachments.MaxOutgoingBytes, "outgoing_attachments_files": attachments.MaxOutgoingFiles},
		"product_analytics": a.productAnalyticsConfig(),
		"ai":                map[string]any{"server_provider": a.ai.ServerConfigured()},
		"autofix":           a.autofixConfig(),
		"features":          a.featuresConfig(),
		// workspace_hosts: each workspace's desk runs on its own host (HELP_CENTER_DOMAIN); a browser
		// signed in on app_origin continues there (POST /api/v1/auth/handoff).
		"workspace_hosts": a.config.HelpCenterDomain != "",
	})
}

// productAnalyticsConfig tells the web app whether, and where, to report usage. With telemetry
// turned off the web app never loads the analytics library.
func (a *API) productAnalyticsConfig() map[string]any {
	analytics := a.config.ProductAnalytics
	if analytics == nil {
		return map[string]any{"enabled": false, "key": nil, "host": nil, "realm": nil}
	}
	return map[string]any{"enabled": true, "key": analytics.Key, "host": analytics.Host, "realm": analytics.Realm}
}

func (a *API) exchangeCloudSession(response http.ResponseWriter, request *http.Request) {
	if a.cloud == nil {
		writeError(response, http.StatusNotFound, "not_found", "Cloud sign-in is not configured.")
		return
	}
	origin := a.requestOrigin(request)
	if request.Header.Get("Origin") != origin {
		writeError(response, http.StatusForbidden, "csrf_rejected", "Origin does not match this Colliedesk instance.")
		return
	}
	token, ok := bearerToken(request.Header.Get("Authorization"))
	if !ok {
		writeError(response, http.StatusUnauthorized, "unauthorized", "A valid cloud session is required.")
		return
	}
	var input struct {
		WorkspaceSlug string `json:"workspace_slug"`
		Label         string `json:"label"`
		Timezone      string `json:"timezone"`
		Next          string `json:"next"`
		// StartTrial says the person came to start a trial: one workspace is then a choice beside it, not opened.
		StartTrial bool `json:"start_trial"`
	}
	if request.ContentLength != 0 {
		if err := decodeJSON(request, &input); err != nil {
			writeError(response, http.StatusUnauthorized, "unauthorized", "A valid cloud session is required.")
			return
		}
	}
	// On a workspace's own host the workspace is the host's, whatever the browser asks for, and the
	// identity token was issued to that host's page: its authorized party must be this host's origin
	// (requestOrigin, from the Host the middleware resolved, never from the body).
	if slug, ok := workspacehost.Slug(request.Context()); ok {
		input.WorkspaceSlug = slug
	}
	email, err := a.cloud.Verify(request.Context(), token, origin)
	a.countTrialSignIn(err == nil)
	if err != nil {
		writeError(response, http.StatusUnauthorized, "unauthorized", "A valid cloud session is required.")
		return
	}
	label := input.Label
	if label == "" {
		label = "Cloud sign-in"
	}
	if input.StartTrial && input.WorkspaceSlug == "" {
		choices, available, err := a.choicesBesideTrial(request.Context(), email)
		if err != nil {
			writeInternalError(response, err)
			return
		}
		if available && len(choices) > 0 {
			a.writeWorkspaceChoices(response, email, choices, true)
			return
		}
	}
	result, choices, err := a.auth.ExchangeCloud(request.Context(), email, input.WorkspaceSlug, label)
	if errors.Is(err, auth.ErrCloudAgentNotFound) {
		writeError(response, http.StatusForbidden, "forbidden", "This email is not an agent of the requested workspace.")
		return
	}
	if err != nil {
		writeError(response, http.StatusInternalServerError, "internal_error", "Cloud sign-in could not create a session.")
		return
	}
	if len(choices) > 0 {
		available, err := a.trialAvailable(request.Context(), email)
		if err != nil {
			writeInternalError(response, err)
			return
		}
		a.writeWorkspaceChoices(response, email, choices, available)
		return
	}
	a.startOnBrowserTimezone(request.Context(), &result, input.Timezone)
	if !a.finishBrowserSignIn(response, request, &result, input.Next) {
		return
	}
	writeJSON(response, http.StatusOK, result)
}

// trialAvailable says whether sign-up would give this verified email a trial: it is on here, and the mailbox
// never had one. The daily limit of a network is left to the sign-up itself, whose refusal says to come back.
func (a *API) trialAvailable(ctx context.Context, email string) (bool, error) {
	if !a.featureOn(serverconfig.FeatureSignup) {
		return false, nil
	}
	used, err := a.auth.TrialUsed(ctx, email)
	return err == nil && !used, err
}

// choicesBesideTrial lists the workspaces of a person who came to start a trial, when they can start one.
func (a *API) choicesBesideTrial(ctx context.Context, email string) ([]auth.WorkspaceChoice, bool, error) {
	available, err := a.trialAvailable(ctx, email)
	if err != nil || !available {
		return nil, false, err
	}
	choices, err := a.auth.CloudWorkspaces(ctx, email)
	return choices, true, err
}

func (a *API) writeWorkspaceChoices(response http.ResponseWriter, email string, choices []auth.WorkspaceChoice, trialAvailable bool) {
	writeJSON(response, http.StatusConflict, map[string]any{"email": email, "workspaces": a.withHosts(choices), "trial_available": trialAvailable})
}

// cloudWorkspacesPath lists the workspaces of a verified identity (listCloudWorkspaces).
const cloudWorkspacesPath = "/api/v1/auth/cloud/workspaces"

// listCloudWorkspaces answers the workspaces of the identity token's verified email, for the account menu's
// switch. The email is the token's, never the session's: a workspace's agent email is not proven, since an
// admin can invite any address and use the link. The token must be issued to this host's page (or to
// APP_ORIGIN's), like the exchange's.
func (a *API) listCloudWorkspaces(response http.ResponseWriter, request *http.Request) {
	if a.cloud == nil {
		writeError(response, http.StatusNotFound, "not_found", "Cloud sign-in is not configured.")
		return
	}
	token, ok := bearerToken(request.Header.Get("Authorization"))
	if !ok {
		writeError(response, http.StatusUnauthorized, "unauthorized", "A valid cloud session is required.")
		return
	}
	email, err := a.cloud.Verify(request.Context(), token, a.requestOrigin(request))
	if err != nil {
		writeError(response, http.StatusUnauthorized, "unauthorized", "A valid cloud session is required.")
		return
	}
	choices, err := a.auth.CloudWorkspaces(request.Context(), email)
	if err != nil {
		writeInternalError(response, err)
		return
	}
	response.Header().Set("Cache-Control", "no-store")
	writeJSON(response, http.StatusOK, map[string]any{"workspaces": a.withHosts(choices)})
}

// withHosts names, on each choice, the host its desk runs on, so a person tells two workspaces apart by
// their addresses; nil where the workspace has no host of its own (no HELP_CENTER_DOMAIN).
func (a *API) withHosts(choices []auth.WorkspaceChoice) []auth.WorkspaceChoice {
	for index := range choices {
		if host := workspacehost.Host(a.config.HelpCenterDomain, choices[index].Slug); host != "" {
			choices[index].Host = &host
		}
	}
	return choices
}

func bearerToken(header string) (string, bool) {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, prefix))
	return token, token != ""
}

// autofixConfig tells the web app whether Autofix can be used on this server (its GitHub App is set up)
// and, when not, which settings the operator still needs; the web app hides Autofix while it is off.
func (a *API) autofixConfig() map[string]any {
	// Public: never the names of the server's settings, only why Autofix is off (the console names them).
	off := a.offReason(serverconfig.FeatureAutofix, a.config.GitHub.Missing())
	return map[string]any{"available": off == nil, "missing_settings": []string{}, "off_reason": off}
}
