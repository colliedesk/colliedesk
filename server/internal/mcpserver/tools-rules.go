package mcpserver

import (
	"encoding/json"
	"net/http"
	"net/url"
)

const ruleNotFound = "No rule with that id in this workspace. List them with colliedesk_rules_list (trash true for deleted ones)."

func rulesList(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		Trash bool `json:"trash"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	path := "/api/v1/rules"
	if args.Trash {
		path += "/trash"
	}
	var list struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := c.get(path, nil, &list); err != nil {
		return nil, err
	}
	if list.Items == nil {
		list.Items = []json.RawMessage{}
	}
	return map[string]any{"rules": list.Items}, nil
}

// ruleAnswer renders the rule a write returned: the REST shape, which already names the assignee and tags.
func (c *call) ruleAnswer(method, path string, body any) (any, error) {
	c.notFound = ruleNotFound
	var rule json.RawMessage
	if err := c.send(method, path, body, &rule); err != nil {
		return nil, err
	}
	return map[string]any{"rule": rule}, nil
}

func rulePath(id, rest string) string {
	return "/api/v1/rules/" + url.PathEscape(id) + rest
}

func ruleSave(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ID         string          `json:"rule_id"`
		UpdatedAt  string          `json:"updated_at"`
		Name       *string         `json:"name"`
		Enabled    *bool           `json:"enabled"`
		Match      *string         `json:"match"`
		Trigger    *string         `json:"trigger"`
		Wait       json.RawMessage `json:"wait"`
		Conditions json.RawMessage `json:"conditions"`
		Actions    json.RawMessage `json:"actions"`
		Position   *int            `json:"position"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	if args.Name != nil {
		body["name"] = *args.Name
	}
	if args.Enabled != nil {
		body["enabled"] = *args.Enabled
	}
	if args.Match != nil {
		body["match"] = *args.Match
	}
	if args.Conditions != nil {
		body["conditions"] = args.Conditions
	}
	if args.Wait != nil {
		body["wait"] = args.Wait
	}
	if args.Actions != nil {
		actions, err := c.ruleActions(args.Actions)
		if err != nil {
			return nil, err
		}
		body["actions"] = actions
	}
	if args.Position != nil {
		body["position"] = *args.Position
	}
	if args.ID == "" {
		if args.UpdatedAt != "" {
			return nil, &toolError{"updated_at goes with rule_id: pass both to change a rule, neither to add one."}
		}
		timed := args.Trigger != nil && *args.Trigger == "time"
		if timed && args.Wait == nil {
			return nil, &toolError{"A time rule needs wait {state, hours}: state waiting_on_team, pending or open_unassigned, hours 1 to 8760."}
		}
		if args.Name == nil || (args.Conditions == nil && !timed) || args.Actions == nil {
			return nil, &toolError{"A new rule needs name, conditions and actions (a time rule: name, wait and actions). To change a rule, pass its rule_id and updated_at from colliedesk_rules_list."}
		}
		if args.Trigger != nil {
			body["trigger"] = *args.Trigger
		}
		return c.ruleAnswer(http.MethodPost, "/api/v1/rules", body)
	}
	if args.UpdatedAt == "" {
		return nil, &toolError{"To change a rule pass the updated_at you last read (colliedesk_rules_list)."}
	}
	if args.Trigger != nil {
		return nil, &toolError{"A rule keeps when it runs: leave trigger out to change it, or add a new rule with that trigger."}
	}
	if len(body) == 0 {
		return nil, &toolError{"Nothing to change: pass name, enabled, match, conditions, actions, wait or position."}
	}
	body["updated_at"] = args.UpdatedAt
	return c.ruleAnswer(http.MethodPatch, rulePath(args.ID, ""), body)
}

// ruleActions turns the group a rule names into the group_id the API takes.
func (c *call) ruleActions(raw json.RawMessage) (any, error) {
	var actions map[string]json.RawMessage
	if json.Unmarshal(raw, &actions) != nil {
		return raw, nil
	}
	named, ok := actions["group"]
	if !ok {
		return raw, nil
	}
	delete(actions, "group")
	var name *string
	if err := json.Unmarshal(named, &name); err != nil {
		return nil, &toolError{"actions.group is a group's name or id, or none."}
	}
	var group *restGroup
	if name != nil {
		found, err := c.resolveGroup(*name)
		if err != nil {
			return nil, err
		}
		group = found
	}
	id, err := json.Marshal(groupID(group))
	if err != nil {
		return nil, err
	}
	actions["group_id"] = id
	return actions, nil
}

func ruleTrash(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ID     string `json:"rule_id"`
		Action string `json:"action"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	if args.Action == "restore" {
		return c.ruleAnswer(http.MethodPost, rulePath(args.ID, "/restore"), nil)
	}
	return c.ruleAnswer(http.MethodDelete, rulePath(args.ID, ""), nil)
}
