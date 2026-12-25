package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/sandbox"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

const (
	sandboxPath      = "/api/v1/sandbox"
	sandboxResetPath = "/api/v1/sandbox/reset"
	sandboxOpenPath  = "/api/v1/sandbox/open"
)

type sandboxStatus struct {
	Sandbox   *sandboxWorkspace `json:"sandbox"`
	InSandbox bool              `json:"in_sandbox"`
	Parent    *sandboxParent    `json:"parent"`
	CanReturn bool              `json:"can_return"`
}

type sandboxWorkspace struct {
	Slug          string     `json:"slug"`
	Name          string     `json:"name"`
	URL           string     `json:"url"`
	CreatedAt     time.Time  `json:"created_at"`
	SeededAt      *time.Time `json:"seeded_at"`
	Conversations int        `json:"conversations"`
}

type sandboxParent struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

func (a *API) sandboxes() *sandbox.Service {
	return &sandbox.Service{DB: a.db, Storage: a.config.Attachments, Now: a.now}
}

// sandboxPair names the sandbox the caller's call is about and the workspace it copies, from either
// side; found is false when the workspace has none.
func (a *API) sandboxPair(ctx context.Context, who auth.Principal) (sandboxID, parentID string, found bool, err error) {
	if who.Workspace.Sandbox {
		parent, found, err := a.auth.ParentOfSandbox(ctx, who.Workspace.ID)
		return who.Workspace.ID, parent.ID, found, err
	}
	ref, found, err := a.auth.SandboxOf(ctx, who.Workspace.ID)
	return ref.ID, who.Workspace.ID, found, err
}

func (a *API) sandboxStatusOf(ctx context.Context, who auth.Principal) (sandboxStatus, error) {
	status := sandboxStatus{InSandbox: who.Workspace.Sandbox}
	sandboxID, _, found, err := a.sandboxPair(ctx, who)
	if err != nil {
		return status, err
	}
	if found {
		info, err := a.store.SandboxInfo(ctx, sandboxID)
		// Deleted between the two reads: there is none.
		if err != nil && !errors.Is(err, store.ErrNotSandbox) {
			return status, err
		}
		if err == nil {
			status.Sandbox = &sandboxWorkspace{Slug: info.Slug, Name: info.Name, URL: a.auth.SandboxURL(info.Slug), CreatedAt: info.CreatedAt.UTC(),
				SeededAt: utc(info.SeededAt), Conversations: info.Conversations}
		}
	}
	if who.Workspace.Sandbox {
		parent, found, err := a.auth.ParentOfSandbox(ctx, who.Workspace.ID)
		if err != nil {
			return status, err
		}
		if found {
			status.Parent = &sandboxParent{Name: parent.Name, URL: a.auth.SandboxURL(parent.Slug)}
		}
		if status.CanReturn, err = a.auth.CanReturn(ctx, who); err != nil {
			return status, err
		}
	}
	return status, nil
}

func (a *API) writeSandboxStatus(response http.ResponseWriter, request *http.Request, code int) {
	status, err := a.sandboxStatusOf(request.Context(), principal(request))
	if err != nil {
		writeInternalError(response, err)
		return
	}
	writeJSON(response, code, status)
}

func (a *API) getSandbox(response http.ResponseWriter, request *http.Request) {
	a.writeSandboxStatus(response, request, http.StatusOK)
}

func (a *API) createSandbox(response http.ResponseWriter, request *http.Request) {
	who := principal(request)
	if who.Workspace.Sandbox {
		writeError(response, http.StatusConflict, "sandbox_refused", "A sandbox has no sandbox of its own. You are in the sandbox already.")
		return
	}
	ref, created, err := a.auth.CreateSandbox(request.Context(), who)
	if errors.Is(err, auth.ErrSlugUnavailable) {
		writeError(response, http.StatusConflict, "sandbox_refused", "No address is free for the sandbox. Try again.")
		return
	}
	if err != nil {
		writeInternalError(response, err)
		return
	}
	code := http.StatusOK
	if created {
		code = http.StatusCreated
		// The sandbox exists whatever happens to the samples: seeded_at stays null and Reset writes them.
		if err := a.sandboxes().Seed(context.WithoutCancel(request.Context()), ref.ID, who.Agent.Email); err != nil && !errors.Is(err, sandbox.ErrBusy) {
			slog.Error("sandbox not seeded", "workspace_id", ref.ID, "error", err)
		}
	}
	a.writeSandboxStatus(response, request, code)
}

func (a *API) deleteSandbox(response http.ResponseWriter, request *http.Request) {
	sandboxID, parentID, found, err := a.sandboxPair(request.Context(), principal(request))
	if err == nil && found {
		err = a.sandboxes().Delete(context.WithoutCancel(request.Context()), sandboxID, parentID)
	}
	if err != nil {
		writeInternalError(response, err)
		return
	}
	response.WriteHeader(http.StatusNoContent)
}

func (a *API) resetSandbox(response http.ResponseWriter, request *http.Request) {
	who := principal(request)
	sandboxID, _, found, err := a.sandboxPair(request.Context(), who)
	if err == nil && found {
		// Once begun it finishes, whether or not the caller waits.
		err = a.sandboxes().Reset(context.WithoutCancel(request.Context()), sandboxID, who.Agent.Email)
	}
	switch {
	case errors.Is(err, store.ErrNotSandbox), err == nil && !found:
		writeNoSandbox(response)
	// Another request is filling it: the answer is the sandbox as it stands.
	case err == nil, errors.Is(err, sandbox.ErrBusy):
		a.writeSandboxStatus(response, request, http.StatusOK)
	default:
		writeInternalError(response, err)
	}
}

// utc is the time as the API states it; nil stays nil.
func utc(at *time.Time) *time.Time {
	if at == nil {
		return nil
	}
	converted := at.UTC()
	return &converted
}

func writeNoSandbox(response http.ResponseWriter) {
	writeError(response, http.StatusNotFound, "not_found", "This workspace has no sandbox. PUT /api/v1/sandbox creates one.")
}

func (a *API) openSandbox(response http.ResponseWriter, request *http.Request) {
	who := principal(request)
	var link auth.SandboxLink
	var err error
	if who.Workspace.Sandbox {
		link, err = a.auth.ReturnFromSandbox(request.Context(), who)
	} else {
		link, err = a.auth.OpenSandbox(request.Context(), who)
	}
	switch {
	case errors.Is(err, auth.ErrNoSandbox):
		writeNoSandbox(response)
	case errors.Is(err, auth.ErrNoWayBack):
		a.writeNoWayBack(response, request, who)
	case err != nil:
		writeInternalError(response, err)
	default:
		link.ExpiresAt = utc(link.ExpiresAt)
		response.Header().Set("Cache-Control", "no-store")
		writeJSON(response, http.StatusOK, link)
	}
}

// writeNoWayBack names the address to sign in to the workspace at.
func (a *API) writeNoWayBack(response http.ResponseWriter, request *http.Request, who auth.Principal) {
	parent, found, err := a.auth.ParentOfSandbox(request.Context(), who.Workspace.ID)
	if err != nil || !found {
		writeInternalError(response, errors.Join(err, auth.ErrNoWayBack))
		return
	}
	writeError(response, http.StatusConflict, "no_way_back", "Sign in to "+parent.Name+" again at "+a.auth.SandboxURL(parent.Slug)+".")
}
