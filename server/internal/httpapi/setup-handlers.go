package httpapi

import (
	"net/http"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// getSetupProgress tells where the workspace stands on getting started.
func (a *API) getSetupProgress(response http.ResponseWriter, request *http.Request) {
	who := principal(request)
	// The AI drafts step is unavailable on a server without built-in AI for drafts (and no provider of the
	// workspace); the reply targets suggestion is read only for someone who may change the targets.
	progress, err := a.store.SetupProgress(request.Context(), who.Workspace.ID, a.now(), store.SetupOptions{
		ServerDrafts: a.ai.ServerOffers(ai.SlotDraft), CanSetTargets: who.Can(auth.PermWorkspaceUpdate)})
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, progress)
}

// setSetupGuideHidden hides the setup guide for the caller, or shows it again.
func (a *API) setSetupGuideHidden(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Hidden *bool `json:"hidden"`
	}
	if err := decodeJSON(request, &input); err != nil || input.Hidden == nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send hidden: true or false.")
		return
	}
	who := principal(request)
	if err := a.store.SetSetupGuideHidden(request.Context(), who.Workspace.ID, who.Agent.ID, *input.Hidden); err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"hidden": *input.Hidden})
}

// dismissSetupStep sets a setup step aside for the workspace (#242) and answers the setup progress.
func (a *API) dismissSetupStep(response http.ResponseWriter, request *http.Request) {
	a.changeSetupStep(response, request, true)
}

// restoreSetupStep brings a dismissed setup step back and answers the setup progress.
func (a *API) restoreSetupStep(response http.ResponseWriter, request *http.Request) {
	a.changeSetupStep(response, request, false)
}

func (a *API) changeSetupStep(response http.ResponseWriter, request *http.Request, dismiss bool) {
	step := request.PathValue("step")
	if !store.IsSetupKey(step) {
		writeError(response, http.StatusNotFound, "not_found", "No setup step is called "+step+". Use one of "+strings.Join(store.SetupKeys, ", ")+".")
		return
	}
	who := principal(request)
	var err error
	if dismiss {
		err = a.store.DismissSetupStep(request.Context(), who.Workspace.ID, who.Agent.ID, step, a.now().UTC())
	} else {
		err = a.store.RestoreSetupStep(request.Context(), who.Workspace.ID, step)
	}
	if err != nil {
		writeStoreError(response, err)
		return
	}
	a.getSetupProgress(response, request)
}

// setTrialEmails turns the emails from Chinh about the trial on or off for the caller (#242).
func (a *API) setTrialEmails(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Subscribed *bool `json:"subscribed"`
	}
	if err := decodeJSON(request, &input); err != nil || input.Subscribed == nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send subscribed: true or false.")
		return
	}
	who := principal(request)
	if err := a.store.SetTrialEmails(request.Context(), who.Workspace.ID, who.Agent.ID, *input.Subscribed); err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"subscribed": *input.Subscribed})
}
