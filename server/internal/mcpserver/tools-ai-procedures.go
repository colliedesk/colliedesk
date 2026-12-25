package mcpserver

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type restProcedureTool struct {
	ServerLabel       string  `json:"server_label"`
	Tool              string  `json:"tool"`
	Available         bool    `json:"available"`
	UnavailableReason *string `json:"unavailable_reason"`
}

// restProcedure is a procedure, or a version of one: the fields each answer has.
type restProcedure struct {
	ID          string                `json:"id"`
	Name        string                `json:"name"`
	UseWhen     string                `json:"use_when"`
	Steps       string                `json:"steps"`
	HandOffWhen string                `json:"hand_off_when"`
	Tools       []restProcedureTool   `json:"tools"`
	Version     int                   `json:"version"`
	LiveVersion *int                  `json:"live_version"`
	Numbers     json.RawMessage       `json:"numbers_30d"`
	LastReplay  json.RawMessage       `json:"last_replay"`
	LastChange  *restSavedReplyChange `json:"last_change"`
	UpdatedAt   string                `json:"updated_at"`
	DeletedAt   string                `json:"deleted_at"`
	PurgesAt    string                `json:"purges_at"`
}

type procedureTextOut struct {
	Name        string `json:"name"`
	UseWhen     string `json:"use_when"`
	Steps       string `json:"steps,omitempty"`
	HandOffWhen string `json:"hand_off_when,omitempty"`
}

type procedureToolOut struct {
	Name              string  `json:"name"`
	Available         bool    `json:"available"`
	UnavailableReason *string `json:"unavailable_reason,omitempty"`
}

type procedureOut struct {
	ID          string               `json:"procedure_id"`
	UpdatedAt   string               `json:"updated_at"`
	Version     int                  `json:"version"`
	Live        bool                 `json:"live"`
	LiveVersion *int                 `json:"live_version"`
	TeamText    procedureTextOut     `json:"team_text"`
	Tools       []procedureToolOut   `json:"tools"`
	Numbers     json.RawMessage      `json:"numbers_30d"`
	LastReplay  json.RawMessage      `json:"last_replay"`
	LastChange  *savedReplyChangeOut `json:"last_change"`
	DeletedAt   string               `json:"deleted_at,omitempty"`
	PurgesAt    string               `json:"purges_at,omitempty"`
}

func procedureToolsOut(tools []restProcedureTool) []procedureToolOut {
	out := make([]procedureToolOut, 0, len(tools))
	for _, tool := range tools {
		out = append(out, procedureToolOut{tool.ServerLabel + " / " + tool.Tool, tool.Available, tool.UnavailableReason})
	}
	return out
}

func procedureView(p restProcedure) procedureOut {
	return procedureOut{ID: p.ID, UpdatedAt: p.UpdatedAt, Version: p.Version, Live: p.LiveVersion != nil, LiveVersion: p.LiveVersion,
		TeamText: procedureTextOut{p.Name, p.UseWhen, p.Steps, p.HandOffWhen}, Tools: procedureToolsOut(p.Tools),
		Numbers: p.Numbers, LastReplay: p.LastReplay, LastChange: changeOut(p.LastChange), DeletedAt: p.DeletedAt, PurgesAt: p.PurgesAt}
}

func procedurePath(id string, rest ...string) string {
	return "/api/v1/ai/procedures/" + url.PathEscape(id) + strings.Join(rest, "")
}

// forProcedure words a 404 for the procedure the tool names.
func (c *call) forProcedure(id string) {
	c.notFound = "No procedure " + id + " in this workspace. List them with colliedesk_ai_procedures_list (trash true for deleted ones)."
}

type restProcedureList struct {
	Items     []restProcedure `json:"items"`
	Limit     int             `json:"limit"`
	LiveLimit int             `json:"live_limit"`
}

func (c *call) procedureList(trash bool) (restProcedureList, error) {
	query := url.Values{}
	if trash {
		query.Set("trash", "true")
	}
	var list restProcedureList
	return list, c.get("/api/v1/ai/procedures", query, &list)
}

// procedureNamed is the id of the procedure with that name (ignoring case) or id, looked for outside
// the trash first; withTrash looks in the trash too.
func (c *call) procedureNamed(given string, withTrash bool) (string, error) {
	for _, trash := range []bool{false, true} {
		if trash && !withTrash {
			break
		}
		list, err := c.procedureList(trash)
		if err != nil {
			return "", err
		}
		for _, p := range list.Items {
			if p.ID == given || strings.EqualFold(p.Name, strings.TrimSpace(given)) {
				return p.ID, nil
			}
		}
	}
	return "", &toolError{"No procedure " + strconv.Quote(given) + " in this workspace. List them with colliedesk_ai_procedures_list."}
}

// procedureFollowedAs is the id of the live procedure a draft calls given: its id, or the name of the
// version drafts follow, which an edit not made live yet may have changed. Anything else is looked up
// as procedureNamed does.
func (c *call) procedureFollowedAs(given string) (string, error) {
	list, err := c.procedureList(false)
	if err != nil {
		return "", err
	}
	found := []string{}
	for _, p := range list.Items {
		if p.LiveVersion == nil {
			continue
		}
		name := p.Name
		if *p.LiveVersion != p.Version {
			var followed restProcedureList
			query := url.Values{"limit": {"1"}, "before_version": {strconv.Itoa(*p.LiveVersion + 1)}}
			if err := c.get("/api/v1/ai/procedures/"+url.PathEscape(p.ID)+"/versions", query, &followed); err != nil {
				return "", err
			}
			if len(followed.Items) > 0 {
				name = followed.Items[0].Name
			}
		}
		if p.ID == given || strings.EqualFold(name, strings.TrimSpace(given)) {
			found = append(found, p.ID)
		}
	}
	switch len(found) {
	case 0:
		return c.procedureNamed(given, false)
	case 1:
		return found[0], nil
	}
	return "", &toolError{"More than one live procedure is called " + strconv.Quote(given) + ": give one of these ids, " + strings.Join(found, ", ") + "."}
}

// procedureOfRun is the id of the procedure of a backtest that given names: by the name the run's
// report shows, or by its id or the name it has now. One the run never used is refused, so that a
// filter is never silently empty.
func (c *call) procedureOfRun(runID, given string) (string, error) {
	var run struct {
		Procedures []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"procedures"`
	}
	if err := c.get("/api/v1/ai/backtests/"+url.PathEscape(runID), nil, &run); err != nil {
		return "", err
	}
	found, used := []string{}, []string{}
	for _, p := range run.Procedures {
		used = append(used, strconv.Quote(p.Name)+" ("+p.ID+")")
		if p.ID == given || strings.EqualFold(p.Name, strings.TrimSpace(given)) {
			found = append(found, p.ID)
		}
	}
	if len(found) == 1 {
		return found[0], nil
	}
	if len(found) == 0 {
		if id, err := c.procedureNamed(given, true); err == nil {
			for _, p := range run.Procedures {
				if p.ID == id {
					return id, nil
				}
			}
		}
	}
	if len(used) == 0 {
		return "", &toolError{"That backtest followed no procedure."}
	}
	return "", &toolError{"Give one procedure that backtest used, by name or id: " + strings.Join(used, ", ") + ". " + strconv.Quote(given) + " is not one of them or names more than one."}
}

func aiProceduresList(c *call, arguments map[string]any) (any, error) {
	trash, _ := arguments["trash"].(bool)
	list, err := c.procedureList(trash)
	if err != nil {
		return nil, err
	}
	out := make([]procedureOut, 0, len(list.Items))
	for _, item := range list.Items {
		view := procedureView(item)
		view.TeamText.Steps, view.TeamText.HandOffWhen = "", ""
		out = append(out, view)
	}
	return map[string]any{"procedures": out, "limit": list.Limit, "live_limit": list.LiveLimit}, nil
}

func aiProcedureGet(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ID            string `json:"procedure_id"`
		Name          string `json:"name"`
		History       bool   `json:"history"`
		BeforeVersion int    `json:"before_version"`
		Drafts        string `json:"drafts"`
		Before        string `json:"before"`
		Limit         int    `json:"limit"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	if (args.ID == "") == (args.Name == "") {
		return nil, &toolError{"Give procedure_id or name, not both."}
	}
	id := args.ID
	if id == "" {
		if id, err = c.procedureNamed(args.Name, true); err != nil {
			return nil, err
		}
	}
	c.forProcedure(id)
	var procedure restProcedure
	if err := c.get(procedurePath(id), nil, &procedure); err != nil {
		return nil, err
	}
	answer := map[string]any{"procedure": procedureView(procedure)}
	if args.History {
		query := url.Values{"limit": {"5"}}
		if args.Limit > 0 {
			query.Set("limit", strconv.Itoa(args.Limit))
		}
		if args.BeforeVersion > 0 {
			query.Set("before_version", strconv.Itoa(args.BeforeVersion))
		}
		var page struct {
			Items []struct {
				restSavedReplyChange
				Name        string              `json:"name"`
				UseWhen     string              `json:"use_when"`
				Steps       string              `json:"steps"`
				HandOffWhen string              `json:"hand_off_when"`
				Tools       []restProcedureTool `json:"tools"`
			} `json:"items"`
			NextBeforeVersion *int `json:"next_before_version"`
		}
		if err := c.get(procedurePath(id, "/versions"), query, &page); err != nil {
			return nil, err
		}
		type versionOut struct {
			savedReplyChangeOut
			TeamText procedureTextOut   `json:"team_text"`
			Tools    []procedureToolOut `json:"tools"`
		}
		versions := make([]versionOut, 0, len(page.Items))
		for _, item := range page.Items {
			versions = append(versions, versionOut{*changeOut(&item.restSavedReplyChange),
				procedureTextOut{item.Name, item.UseWhen, item.Steps, item.HandOffWhen}, procedureToolsOut(item.Tools)})
		}
		answer["versions"], answer["next_before_version"] = versions, page.NextBeforeVersion
	}
	if args.Drafts != "" {
		query := url.Values{"outcome": {args.Drafts}}
		if args.Limit > 0 {
			query.Set("limit", strconv.Itoa(args.Limit))
		}
		if args.Before != "" {
			query.Set("before", args.Before)
		}
		var raw json.RawMessage
		if err := c.get(procedurePath(id, "/drafts"), query, &raw); err != nil {
			return nil, err
		}
		page, err := fenceEach(raw, "items", "subject")
		if err != nil {
			return nil, err
		}
		answer["drafts"], answer["next_before"] = page["items"], page["next_before"]
	}
	return answer, nil
}

// lookupToolRefs turns "server / tool" names into what the procedure routes take.
func (c *call) lookupToolRefs(names []string) ([]map[string]string, error) {
	refs := make([]map[string]string, 0, len(names))
	if len(names) == 0 {
		return refs, nil
	}
	var list struct {
		Servers []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
			Tools []struct {
				Name    string `json:"name"`
				Allowed bool   `json:"allowed"`
			} `json:"tools"`
		} `json:"servers"`
	}
	if err := c.get("/api/v1/ai/lookup-servers", nil, &list); err != nil {
		return nil, err
	}
next:
	for _, name := range names {
		allowed := []string{}
		for _, server := range list.Servers {
			for _, tool := range server.Tools {
				full := server.Label + " / " + tool.Name
				if cut := strings.LastIndex(name, " / "); cut >= 0 && strings.EqualFold(strings.TrimSpace(name[:cut]), server.Label) && strings.TrimSpace(name[cut+3:]) == tool.Name {
					refs = append(refs, map[string]string{"server_id": server.ID, "tool": tool.Name})
					continue next
				}
				if tool.Allowed {
					allowed = append(allowed, full)
				}
			}
		}
		if len(allowed) == 0 {
			return nil, &toolError{"No lookup tool is allowed yet: allow one with colliedesk_ai_lookup_server_update, or leave tools out."}
		}
		return nil, &toolError{"No lookup tool " + strconv.Quote(name) + ". Allowed tools: " + strings.Join(allowed, ", ") + "."}
	}
	return refs, nil
}

func aiProcedureSave(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ID          string    `json:"procedure_id"`
		UpdatedAt   string    `json:"updated_at"`
		Name        *string   `json:"name"`
		UseWhen     *string   `json:"use_when"`
		Steps       *string   `json:"steps"`
		HandOffWhen *string   `json:"hand_off_when"`
		Tools       *[]string `json:"tools"`
		Live        *bool     `json:"live"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	for key, value := range map[string]*string{"name": args.Name, "use_when": args.UseWhen, "steps": args.Steps, "hand_off_when": args.HandOffWhen} {
		if value != nil {
			body[key] = *value
		}
	}
	switch {
	case args.ID == "" && (args.Name == nil || args.UseWhen == nil || args.Steps == nil):
		return nil, &toolError{"A new procedure needs name, use_when and steps. To change one, give procedure_id and updated_at."}
	case args.ID != "" && args.UpdatedAt == "":
		return nil, &toolError{"Give updated_at as you read it (colliedesk_ai_procedure_get)."}
	case args.ID != "" && len(body) == 0 && args.Tools == nil && args.Live == nil:
		return nil, &toolError{"Give what to change: name, use_when, steps, hand_off_when, tools or live."}
	}
	if args.Tools != nil {
		if body["tools"], err = c.lookupToolRefs(*args.Tools); err != nil {
			return nil, err
		}
	}
	var saved restProcedure
	if args.ID != "" {
		c.forProcedure(args.ID)
		body["updated_at"] = args.UpdatedAt
		if args.Live != nil {
			body["live"] = *args.Live
		}
		if err := c.send(http.MethodPatch, procedurePath(args.ID), body, &saved); err != nil {
			return nil, err
		}
		return map[string]any{"procedure": procedureView(saved)}, nil
	}
	if err := c.send(http.MethodPost, "/api/v1/ai/procedures", body, &saved); err != nil {
		return nil, err
	}
	if args.Live != nil && *args.Live {
		id := saved.ID
		if err := c.send(http.MethodPatch, procedurePath(id), map[string]any{"updated_at": saved.UpdatedAt, "live": true}, &saved); err != nil {
			var refused *toolError
			if errors.As(err, &refused) {
				return nil, &toolError{"The procedure was written but is not live (procedure_id " + id + "; do not write it again): " + refused.Error()}
			}
			return nil, err
		}
	}
	return map[string]any{"procedure": procedureView(saved)}, nil
}

type procedureChangeArguments struct {
	ID        string `json:"procedure_id"`
	UpdatedAt string `json:"updated_at"`
	Version   int    `json:"version"`
}

func aiProcedureDelete(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[procedureChangeArguments](arguments)
	if err != nil {
		return nil, err
	}
	c.forProcedure(args.ID)
	if err := c.send(http.MethodDelete, procedurePath(args.ID, "?updated_at=", url.QueryEscape(args.UpdatedAt)), nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"procedure_id": args.ID, "in_trash": true}, nil
}

// procedureRestore brings a procedure, or one of its versions, back.
func procedureRestore(c *call, path, updatedAt string) (procedureOut, error) {
	var restored restProcedure
	if err := c.send(http.MethodPost, path, map[string]any{"updated_at": updatedAt}, &restored); err != nil {
		return procedureOut{}, err
	}
	return procedureView(restored), nil
}

func aiProcedureUndelete(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[procedureChangeArguments](arguments)
	if err != nil {
		return nil, err
	}
	c.forProcedure(args.ID)
	restored, err := procedureRestore(c, procedurePath(args.ID, "/restore"), args.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return map[string]any{"procedure_id": args.ID, "in_trash": false, "procedure": restored}, nil
}

func aiProcedureVersionRestore(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[procedureChangeArguments](arguments)
	if err != nil {
		return nil, err
	}
	c.notFound = "No procedure " + args.ID + " with version " + strconv.Itoa(args.Version) + " in this workspace. See colliedesk_ai_procedure_get (history)."
	restored, err := procedureRestore(c, procedurePath(args.ID, "/versions/", strconv.Itoa(args.Version), "/restore"), args.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return map[string]any{"procedure": restored}, nil
}
