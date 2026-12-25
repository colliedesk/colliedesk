package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// Groups (#442, docs/user/groups.md). Who is in a group is read with team:read; without it a caller
// still sees every group and how many people are in each.

func (a *API) listGroups(response http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	var archived *bool
	counts := false
	switch query.Get("archived") {
	case "":
	case "true", "false":
		value := query.Get("archived") == "true"
		archived = &value
	default:
		writeError(response, http.StatusBadRequest, "invalid_request", "archived must be true or false.")
		return
	}
	switch query.Get("counts") {
	case "", "false":
	case "true":
		counts = true
	default:
		writeError(response, http.StatusBadRequest, "invalid_request", "counts must be true or false.")
		return
	}
	who := principal(request)
	groups, err := a.store.ListGroups(request.Context(), who.Workspace.ID, store.GroupQuery{AgentID: who.Agent.ID, Archived: archived,
		Counts: counts, People: who.Can(auth.PermTeamRead)})
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": groups, "limit": domain.MaxGroupsInUse})
}

// asSeen leaves out of a group who is in it, for a caller who may not read the team.
func asSeen(group domain.Group, who auth.Principal) domain.Group {
	if !who.Can(auth.PermTeamRead) {
		group.Members, group.Waiting = nil, nil
	}
	return group
}

func (a *API) createGroup(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		AgentIDs    []string `json:"agent_ids"`
	}
	if err := decodeJSON(request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "A group takes a name, a description and agent_ids, the team members in it.")
		return
	}
	who := principal(request)
	members := slices.Clone(input.AgentIDs)
	slices.Sort(members)
	fingerprint := []string{input.Name, input.Description, strings.Join(members, "\x00")}
	a.createOnce(response, request, createGroupOperation, fingerprint, func(ctx context.Context) (any, error) {
		group, err := a.store.CreateGroup(ctx, who.Workspace.ID, who.Agent.ID, store.GroupInput{Name: input.Name, Description: input.Description,
			AgentIDs: input.AgentIDs, Source: groupSourceFor(request)})
		if err != nil {
			writeStoreError(response, err)
			return nil, errAnswered
		}
		return asSeen(group, who), nil
	})
}

func (a *API) updateGroup(response http.ResponseWriter, request *http.Request) {
	var input struct {
		UpdatedAt      *time.Time `json:"updated_at"`
		Name           *string    `json:"name"`
		Description    *string    `json:"description"`
		Archived       *bool      `json:"archived"`
		AddAgentIDs    []string   `json:"add_agent_ids"`
		RemoveAgentIDs []string   `json:"remove_agent_ids"`
		DismissWaiting []string   `json:"dismiss_waiting"`
	}
	if err := decodeJSON(request, &input); err != nil || (input.Name == nil && input.Description == nil && input.Archived == nil &&
		len(input.AddAgentIDs) == 0 && len(input.RemoveAgentIDs) == 0 && len(input.DismissWaiting) == 0) {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send name, description or archived with the updated_at you last read, or add_agent_ids, remove_agent_ids or dismiss_waiting.")
		return
	}
	who := principal(request)
	group, err := a.store.UpdateGroup(request.Context(), who.Workspace.ID, who.Agent.ID, strings.ToLower(request.PathValue("id")), store.GroupChange{
		Seen: input.UpdatedAt, Name: input.Name, Description: input.Description, Archived: input.Archived,
		Add: input.AddAgentIDs, Remove: input.RemoveAgentIDs, DismissWaiting: input.DismissWaiting, Source: groupSourceFor(request)})
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, asSeen(group, who))
}

func (a *API) deleteGroup(response http.ResponseWriter, request *http.Request) {
	if err := a.store.DeleteGroup(request.Context(), principal(request).Workspace.ID, strings.ToLower(request.PathValue("id"))); err != nil {
		writeStoreError(response, err)
		return
	}
	response.WriteHeader(http.StatusNoContent)
}

// groupSourceFor says whether a person or an AI agent's token makes the call.
func groupSourceFor(request *http.Request) string {
	if tokenOf(request) != "" {
		return domain.GroupSourceToken
	}
	return domain.GroupSourcePerson
}

// groupChangeOf reads group_id of a conversation change: absent changes nothing, null takes the
// conversation out of its group. It answers 400 and reports false for anything but an id or null.
func groupChangeOf(response http.ResponseWriter, raw json.RawMessage) (**string, bool) {
	if len(raw) == 0 {
		return nil, true
	}
	var value *string
	if string(raw) != "null" && json.Unmarshal(raw, &value) != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "group_id is a group's id, or null for no group.")
		return nil, false
	}
	return &value, true
}

// writeGroupError answers the refusals of groups, and reports whether err was one.
func writeGroupError(response http.ResponseWriter, err error) bool {
	var invalid *domain.GroupError
	switch {
	case errors.As(err, &invalid):
		writeError(response, http.StatusBadRequest, "invalid_request", invalid.Message)
	case errors.Is(err, domain.ErrGroupNotFound):
		writeError(response, http.StatusNotFound, "not_found", "No group with that id in this workspace. List them with GET /api/v1/groups.")
	case errors.Is(err, domain.ErrGroupNameTaken):
		writeError(response, http.StatusConflict, "group_name_taken", "A group with this name is in use already. Names are compared ignoring case; pick another name.")
	case errors.Is(err, domain.ErrGroupLimit):
		writeError(response, http.StatusConflict, "group_limit", "A workspace keeps at most 100 groups in use and 300 with archived ones. Archive a group you no longer use first.")
	case errors.Is(err, domain.ErrGroupInUse):
		writeError(response, http.StatusConflict, "group_in_use", "A conversation is in this group, or a saved view or a rule names it (the trash included). Archive it instead (PATCH with archived: true): its conversations keep it.")
	case errors.Is(err, domain.ErrGroupChanged):
		writeError(response, http.StatusConflict, "changed_elsewhere", "Someone changed this group after you read it. Nothing was changed; read it again, then make your change.")
	default:
		return false
	}
	return true
}
