package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/arrivalrules"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// Rules (#103, docs/user/rules.md): the routes of Settings → Rules and colliedesk_rule_*. A rule runs as
// a conversation opens (arrival) or after a conversation waited (time, #867).

type arrivalRuleActionsBody struct {
	AssigneeID *string  `json:"assignee_id"`
	TagIDs     []string `json:"tag_ids"`
	Priority   *string  `json:"priority"`
	Status     *string  `json:"status"`
	GroupID    *string  `json:"group_id"`
}

var (
	rulePriorities = []string{"low", "normal", "high", "urgent"}
	ruleStatuses   = []string{"open", "pending", "resolved", "closed", "spam"}
)

// checkedRuleActions holds actions to their shape; whether the assignee and tags are the workspace's is
// the store's to say.
func checkedRuleActions(body arrivalRuleActionsBody, problems map[string]string) store.ArrivalRuleActionsInput {
	actions := store.ArrivalRuleActionsInput{AssigneeID: body.AssigneeID, Priority: body.Priority, Status: body.Status}
	if body.AssigneeID != nil {
		id := strings.ToLower(*body.AssigneeID)
		if !contactIDPattern.MatchString(id) {
			problems["actions.assignee_id"] = "Pick a team member by id from GET /api/v1/agents (colliedesk_agents_list)."
		}
		actions.AssigneeID = &id
	}
	if body.GroupID != nil {
		id := strings.ToLower(*body.GroupID)
		if !contactIDPattern.MatchString(id) {
			problems["actions.group_id"] = "Pick a group by id from GET /api/v1/groups (colliedesk_groups_list)."
		}
		actions.GroupID = &id
	}
	if len(body.TagIDs) > domain.MaxArrivalRuleTags {
		problems["actions.tag_ids"] = "A rule adds at most 10 tags."
	}
	for _, tagID := range body.TagIDs {
		tagID = strings.ToLower(tagID)
		if !contactIDPattern.MatchString(tagID) {
			problems["actions.tag_ids"] = "Pick tags by id from GET /api/v1/tags (colliedesk_tags_list)."
			continue
		}
		if !slices.Contains(actions.TagIDs, tagID) {
			actions.TagIDs = append(actions.TagIDs, tagID)
		}
	}
	if body.Priority != nil && !slices.Contains(rulePriorities, *body.Priority) {
		problems["actions.priority"] = "priority is low, normal, high or urgent."
	}
	if body.Status != nil && !slices.Contains(ruleStatuses, *body.Status) {
		problems["actions.status"] = "status is open, pending, resolved, closed or spam."
	}
	return actions
}

func writeArrivalRuleError(response http.ResponseWriter, err error) {
	var invalid *domain.InvalidArrivalRuleError
	switch {
	case errors.As(err, &invalid):
		writeRuleProblems(response, invalid.Fields)
	case errors.Is(err, domain.ErrArrivalRuleNameTaken):
		writeError(response, http.StatusConflict, "rule_name_taken", "A rule with this name already exists (names are compared ignoring case). Pick another name, or rename that rule first.")
	case errors.Is(err, domain.ErrArrivalRuleLimit):
		writeError(response, http.StatusConflict, "rule_limit", "This workspace has 100 rules already. Delete one first.")
	case errors.Is(err, domain.ErrArrivalRuleChanged):
		writeError(response, http.StatusConflict, "changed_elsewhere", "Someone changed this rule after you read it. Nothing was changed; read it again, then make your change.")
	case errors.Is(err, domain.ErrArrivalRuleNotFound):
		writeError(response, http.StatusNotFound, "not_found", "The rule was not found.")
	default:
		writeStoreError(response, err)
	}
}

// writeRuleProblems answers 422 validation_failed naming each bad field and how to fix it.
func writeRuleProblems(response http.ResponseWriter, problems map[string]string) {
	writeErrorWith(response, http.StatusUnprocessableEntity, "validation_failed", "The rule was not saved; fix each field in fields.", map[string]any{"fields": problems})
}

func arrivalRuleID(response http.ResponseWriter, request *http.Request) (string, bool) {
	id := strings.ToLower(request.PathValue("id"))
	if !contactIDPattern.MatchString(id) {
		writeArrivalRuleError(response, domain.ErrArrivalRuleNotFound)
		return "", false
	}
	return id, true
}

func (a *API) listArrivalRules(response http.ResponseWriter, request *http.Request) {
	items, err := a.store.ListArrivalRules(request.Context(), principal(request).Workspace.ID)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": items})
}

func (a *API) listDeletedArrivalRules(response http.ResponseWriter, request *http.Request) {
	items, err := a.store.ListDeletedArrivalRules(request.Context(), principal(request).Workspace.ID)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": items})
}

func (a *API) createArrivalRule(response http.ResponseWriter, request *http.Request) {
	var body struct {
		Name       string                        `json:"name"`
		Enabled    *bool                         `json:"enabled"`
		Trigger    *string                       `json:"trigger"`
		Wait       *domain.RuleWait              `json:"wait"`
		Match      *string                       `json:"match"`
		Conditions []domain.ArrivalRuleCondition `json:"conditions"`
		Actions    *arrivalRuleActionsBody       `json:"actions"`
		Position   *int                          `json:"position"`
	}
	if err := decodeJSON(request, &body); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "A rule is a JSON object with name, conditions [{field, value}] and actions {assignee_id, tag_ids, priority, status, group_id}.")
		return
	}
	problems := map[string]string{}
	input := store.ArrivalRuleInput{Enabled: true, Match: "all", Trigger: domain.RuleTriggerArrival, Wait: body.Wait}
	if body.Trigger != nil {
		input.Trigger = *body.Trigger
	}
	var message string
	if input.Name, message = arrivalrules.CheckName(body.Name); message != "" {
		problems["name"] = message
	}
	if body.Enabled != nil {
		input.Enabled = *body.Enabled
	}
	if body.Match != nil {
		input.Match = *body.Match
		if message := arrivalrules.CheckMatch(input.Match); message != "" {
			problems["match"] = message
		}
	}
	arrivalrules.CheckTimeShape(input.Trigger, input.Wait, input.Match, problems)
	input.Conditions = arrivalrules.CheckConditions(body.Conditions, input.Trigger, problems)
	if body.Actions == nil {
		problems["actions"] = "Give the rule at least one action: an assignee, tags, a priority, a status or a group."
	} else {
		input.Actions = checkedRuleActions(*body.Actions, problems)
	}
	if body.Position != nil {
		if *body.Position < 1 {
			problems["position"] = "position is 1 or more; leave it out to add the rule last."
		}
		input.Position = *body.Position
	}
	if len(problems) > 0 {
		writeRuleProblems(response, problems)
		return
	}
	who := principal(request)
	conditions, _ := json.Marshal(input.Conditions)
	actions, _ := json.Marshal(input.Actions)
	wait, _ := json.Marshal(input.Wait)
	key := []string{input.Name, strconv.FormatBool(input.Enabled), input.Match, string(conditions), string(actions), strconv.Itoa(input.Position),
		input.Trigger, string(wait)}
	a.createOnce(response, request, createArrivalRuleOperation, key, func(ctx context.Context) (any, error) {
		rule, err := a.store.CreateArrivalRule(ctx, who.Workspace.ID, who.Agent.ID, input)
		if err != nil {
			writeArrivalRuleError(response, err)
			return nil, errAnswered
		}
		return rule, nil
	})
}

func (a *API) updateArrivalRule(response http.ResponseWriter, request *http.Request) {
	id, ok := arrivalRuleID(response, request)
	if !ok {
		return
	}
	var body struct {
		UpdatedAt  *time.Time                    `json:"updated_at"`
		Name       *string                       `json:"name"`
		Enabled    *bool                         `json:"enabled"`
		Match      *string                       `json:"match"`
		Conditions []domain.ArrivalRuleCondition `json:"conditions"`
		Actions    json.RawMessage               `json:"actions"`
		Wait       *domain.RuleWait              `json:"wait"`
		Trigger    json.RawMessage               `json:"trigger"`
		Position   *int                          `json:"position"`
	}
	if err := decodeJSON(request, &body); err != nil || body.UpdatedAt == nil ||
		(body.Name == nil && body.Enabled == nil && body.Match == nil && body.Conditions == nil && body.Actions == nil && body.Wait == nil &&
			body.Trigger == nil && body.Position == nil) {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send the updated_at you last read, and what to change: name, enabled, match, conditions, actions, wait or position.")
		return
	}
	problems := map[string]string{}
	if body.Trigger != nil {
		problems["trigger"] = "A rule keeps when it runs; add a new rule instead."
	}
	change := store.ArrivalRuleChange{Seen: *body.UpdatedAt, Enabled: body.Enabled, Position: body.Position, Wait: body.Wait}
	if body.Name != nil {
		name, message := arrivalrules.CheckName(*body.Name)
		if message != "" {
			problems["name"] = message
		}
		change.Name = &name
	}
	if body.Match != nil {
		if message := arrivalrules.CheckMatch(*body.Match); message != "" {
			problems["match"] = message
		}
		change.Match = body.Match
	}
	if body.Conditions != nil {
		// The store checks what the rule's kind takes once it has read the rule.
		change.Conditions = arrivalrules.CheckConditions(body.Conditions, "", problems)
	}
	if body.Actions != nil {
		// Only the actions named change; a null or an empty list clears one.
		var named arrivalRuleActionsBody
		var keys map[string]json.RawMessage
		if json.Unmarshal(body.Actions, &named) != nil || json.Unmarshal(body.Actions, &keys) != nil || keys == nil {
			problems["actions"] = "actions is an object of assignee_id, tag_ids, priority, status and group_id."
		} else {
			change.ActionKeys = map[string]bool{}
			for key := range keys {
				switch key {
				case "assignee_id", "tag_ids", "priority", "status", "group_id":
					change.ActionKeys[key] = true
				default:
					problems["actions."+key] = "actions holds assignee_id, tag_ids, priority, status and group_id only."
				}
			}
			actions := checkedRuleActions(named, problems)
			change.Actions = &actions
		}
	}
	if body.Position != nil && *body.Position < 1 {
		problems["position"] = "position is 1 or more."
	}
	if len(problems) > 0 {
		writeRuleProblems(response, problems)
		return
	}
	rule, err := a.store.UpdateArrivalRule(request.Context(), principal(request).Workspace.ID, id, change)
	if err != nil {
		writeArrivalRuleError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, rule)
}

func (a *API) deleteArrivalRule(response http.ResponseWriter, request *http.Request) {
	id, ok := arrivalRuleID(response, request)
	if !ok {
		return
	}
	rule, err := a.store.DeleteArrivalRule(request.Context(), principal(request).Workspace.ID, id, principal(request).Agent.ID)
	if err != nil {
		writeArrivalRuleError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, rule)
}

func (a *API) restoreArrivalRule(response http.ResponseWriter, request *http.Request) {
	id, ok := arrivalRuleID(response, request)
	if !ok {
		return
	}
	workspaceID := principal(request).Workspace.ID
	a.runOnce(response, request, http.StatusOK, restoreArrivalRuleOperation, []string{id}, func(ctx context.Context) (any, error) {
		rule, err := a.store.RestoreArrivalRule(ctx, workspaceID, id)
		if err != nil {
			writeArrivalRuleError(response, err)
			return nil, errAnswered
		}
		return rule, nil
	})
}
