package mcpserver

import (
	"encoding/json"
	"net/http"
	"net/url"
)

const importNotFound = "No import with that id in this workspace. List them with colliedesk_imports_list."

func importPath(id, rest string) string {
	return "/api/v1/imports/" + url.PathEscape(id) + rest
}

func importsList(c *call, _ map[string]any) (any, error) {
	var list struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := c.get("/api/v1/imports", nil, &list); err != nil {
		return nil, err
	}
	if list.Items == nil {
		list.Items = []json.RawMessage{}
	}
	return map[string]any{"imports": list.Items}, nil
}

type importIDArgument struct {
	ID string `json:"import_id"`
}

func importGet(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[importIDArgument](arguments)
	if err != nil {
		return nil, err
	}
	c.notFound = importNotFound
	var job json.RawMessage
	if err := c.get(importPath(args.ID, ""), nil, &job); err != nil {
		return nil, err
	}
	return map[string]any{"import": job}, nil
}

// importAnswer runs a change and returns the job it answers.
func importAnswer(c *call, method, path string, body any) (any, error) {
	c.notFound = importNotFound
	var job json.RawMessage
	if err := c.send(method, path, body, &job); err != nil {
		return nil, err
	}
	return map[string]any{"import": job}, nil
}

func importPreview(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		Domain                         string `json:"domain"`
		APIKey                         string `json:"api_key"`
		RecentDays                     *int   `json:"recent_days"`
		IncludePersonalCannedResponses bool   `json:"include_personal_canned_responses"`
		OldHelpCenterDomain            string `json:"old_help_center_domain"`
		KeepInSync                     bool   `json:"keep_in_sync"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	options := map[string]any{"include_personal_canned_responses": args.IncludePersonalCannedResponses, "keep_in_sync": args.KeepInSync}
	if args.RecentDays != nil {
		options["recent_days"] = *args.RecentDays
	}
	if args.OldHelpCenterDomain != "" {
		options["old_help_center_domain"] = args.OldHelpCenterDomain
	}
	return importAnswer(c, http.MethodPost, "/api/v1/imports", map[string]any{"source": "freshdesk", "domain": args.Domain, "api_key": args.APIKey, "options": options})
}

func importStart(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[importIDArgument](arguments)
	if err != nil {
		return nil, err
	}
	return importAnswer(c, http.MethodPost, importPath(args.ID, "/start"), nil)
}

func importCancel(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[importIDArgument](arguments)
	if err != nil {
		return nil, err
	}
	return importAnswer(c, http.MethodPost, importPath(args.ID, "/cancel"), nil)
}

func importSyncPause(c *call, arguments map[string]any) (any, error) {
	return importSyncPaused(c, arguments, true)
}

func importSyncResume(c *call, arguments map[string]any) (any, error) {
	return importSyncPaused(c, arguments, false)
}

func importSyncPaused(c *call, arguments map[string]any, paused bool) (any, error) {
	args, err := decodeArguments[struct {
		ID     string `json:"import_id"`
		Action string `json:"action"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	return importAnswer(c, http.MethodPut, importPath(args.ID, "/sync"), map[string]any{"paused": paused})
}

func importSyncNow(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ID     string `json:"import_id"`
		Action string `json:"action"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	return importAnswer(c, http.MethodPost, importPath(args.ID, "/sync"), nil)
}

func importSwitch(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ID               string `json:"import_id"`
		AcceptIncomplete bool   `json:"accept_incomplete"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	var body any
	if args.AcceptIncomplete {
		body = map[string]any{"accept_incomplete": true}
	}
	return importAnswer(c, http.MethodPost, importPath(args.ID, "/switch"), body)
}

func importKeySet(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ID     string `json:"import_id"`
		APIKey string `json:"api_key"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	return importAnswer(c, http.MethodPut, importPath(args.ID, "/key"), map[string]any{"api_key": args.APIKey})
}

func importReport(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ID     string `json:"import_id"`
		Format string `json:"format"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	c.notFound = "No report for that import yet, or no import with that id. Check its state with colliedesk_import_get."
	if args.Format == "markdown" {
		_, body, err := c.download(importPath(args.ID, "/report?format=markdown"), 4<<20)
		if err != nil {
			return nil, err
		}
		return map[string]any{"markdown": string(body)}, nil
	}
	var report json.RawMessage
	if err := c.get(importPath(args.ID, "/report"), nil, &report); err != nil {
		return nil, err
	}
	return map[string]any{"report": report}, nil
}

func importUndo(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[importIDArgument](arguments)
	if err != nil {
		return nil, err
	}
	return importAnswer(c, http.MethodPost, importPath(args.ID, "/undo"), nil)
}

func importPeopleList(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[importIDArgument](arguments)
	if err != nil {
		return nil, err
	}
	c.notFound = importNotFound
	var list struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := c.get(importPath(args.ID, "/people"), nil, &list); err != nil {
		return nil, err
	}
	if list.Items == nil {
		list.Items = []json.RawMessage{}
	}
	return map[string]any{"people": list.Items}, nil
}

type importPersonArguments struct {
	ID      string `json:"import_id"`
	Person  string `json:"freshdesk_agent_id"`
	AgentID string `json:"agent_id"`
}

func importPersonChange(c *call, arguments map[string]any, method string, link bool) (any, error) {
	args, err := decodeArguments[importPersonArguments](arguments)
	if err != nil {
		return nil, err
	}
	c.notFound = "No such import, or no Freshdesk agent with that id in it. List them with colliedesk_import_people_list."
	var body any
	if link {
		body = map[string]any{"agent_id": args.AgentID}
	}
	var person json.RawMessage
	if err := c.send(method, importPath(args.ID, "/people/"+url.PathEscape(args.Person)+"/link"), body, &person); err != nil {
		return nil, err
	}
	return map[string]any{"person": person}, nil
}

func importPersonLink(c *call, arguments map[string]any) (any, error) {
	if id, _ := arguments["agent_id"].(string); id == "" {
		return nil, &toolError{"link needs agent_id: the Colliedesk agent (colliedesk_agents_list) who becomes the author."}
	}
	return importPersonChange(c, arguments, http.MethodPut, true)
}

func importPersonUnlink(c *call, arguments map[string]any) (any, error) {
	if _, given := arguments["agent_id"]; given {
		return nil, &toolError{"agent_id goes with action link; unlink takes only the import and the Freshdesk agent."}
	}
	return importPersonChange(c, arguments, http.MethodDelete, false)
}
