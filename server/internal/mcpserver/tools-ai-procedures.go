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
	// A suggestion from history: origin history, needs_confirmation until a person turned it on.
	Origin            string             `json:"origin"`
	NeedsConfirmation bool               `json:"needs_confirmation"`
	Warnings          []procedureWarning `json:"warnings"`
	Sources           []restSource       `json:"source_conversations"`
}

type procedureWarning struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type restSource struct {
	ConversationID string  `json:"conversation_id"`
	Number         int64   `json:"number"`
	Subject        *string `json:"subject"`
	ResolvedAt     string  `json:"resolved_at"`
}

type sourceOut struct {
	ConversationID string            `json:"conversation_id"`
	Number         int64             `json:"number"`
	ResolvedAt     string            `json:"resolved_at"`
	Untrusted      map[string]string `json:"untrusted_customer_content,omitempty"`
}

// untrustedProcedure is what customers' words reach in a suggestion: its text until a person turned it
// on, and what there is to check in it.
type untrustedProcedure struct {
	*procedureTextOut
	Warnings []procedureWarning `json:"warnings,omitempty"`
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
	TeamText    *procedureTextOut    `json:"team_text,omitempty"`
	Untrusted   *untrustedProcedure  `json:"untrusted_customer_content,omitempty"`
	Tools       []procedureToolOut   `json:"tools"`
	Numbers     json.RawMessage      `json:"numbers_30d"`
	LastReplay  json.RawMessage      `json:"last_replay"`
	LastChange  *savedReplyChangeOut `json:"last_change"`
	DeletedAt   string               `json:"deleted_at,omitempty"`
	PurgesAt    string               `json:"purges_at,omitempty"`

	Origin            string      `json:"origin,omitempty"`
	NeedsConfirmation bool        `json:"needs_confirmation"`
	Sources           []sourceOut `json:"source_conversations,omitempty"`
}

func procedureToolsOut(tools []restProcedureTool) []procedureToolOut {
	out := make([]procedureToolOut, 0, len(tools))
	for _, tool := range tools {
		out = append(out, procedureToolOut{tool.ServerLabel + " / " + tool.Tool, tool.Available, tool.UnavailableReason})
	}
	return out
}

func procedureView(p restProcedure) procedureOut {
	out := procedureOut{ID: p.ID, UpdatedAt: p.UpdatedAt, Version: p.Version, Live: p.LiveVersion != nil, LiveVersion: p.LiveVersion,
		Tools: procedureToolsOut(p.Tools), Numbers: p.Numbers, LastReplay: p.LastReplay, LastChange: changeOut(p.LastChange),
		DeletedAt: p.DeletedAt, PurgesAt: p.PurgesAt, Origin: p.Origin, NeedsConfirmation: p.NeedsConfirmation}
	text := procedureTextOut{p.Name, p.UseWhen, p.Steps, p.HandOffWhen}
	if p.NeedsConfirmation {
		out.Untrusted = &untrustedProcedure{procedureTextOut: &text}
	} else {
		out.TeamText = &text
	}
	if len(p.Warnings) > 0 {
		if out.Untrusted == nil {
			out.Untrusted = &untrustedProcedure{}
		}
		out.Untrusted.Warnings = p.Warnings
	}
	for _, source := range p.Sources {
		one := sourceOut{ConversationID: source.ConversationID, Number: source.Number, ResolvedAt: source.ResolvedAt}
		if source.Subject != nil {
			one.Untrusted = map[string]string{"subject": *source.Subject}
		}
		out.Sources = append(out.Sources, one)
	}
	return out
}

// brief leaves out of a listed procedure what colliedesk_ai_procedure_get reads.
func (p procedureOut) brief() procedureOut {
	p.Sources = nil
	for _, text := range []**procedureTextOut{&p.TeamText} {
		if *text != nil {
			short := **text
			short.Steps, short.HandOffWhen = "", ""
			*text = &short
		}
	}
	if p.Untrusted != nil && p.Untrusted.procedureTextOut != nil {
		short := *p.Untrusted.procedureTextOut
		short.Steps, short.HandOffWhen = "", ""
		p.Untrusted = &untrustedProcedure{&short, p.Untrusted.Warnings}
	}
	return p
}

func procedurePath(id string, rest ...string) string {
	return "/api/v1/ai/procedures/" + url.PathEscape(id) + strings.Join(rest, "")
}

// forProcedure words a 404 for the procedure the tool names.
func (c *call) forProcedure(id string) {
	c.notFound = "No procedure " + id + " in this workspace. List them with colliedesk_ai_procedures_list (trash true for deleted ones)."
}

type restProcedureList struct {
	Items      []restProcedure `json:"items"`
	Limit      int             `json:"limit"`
	LiveLimit  int             `json:"live_limit"`
	Suggestion json.RawMessage `json:"suggestion"`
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
		out = append(out, procedureView(item).brief())
	}
	answer := map[string]any{"procedures": out, "limit": list.Limit, "live_limit": list.LiveLimit}
	if !trash {
		answer["suggestion"] = list.Suggestion
	}
	return answer, nil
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
			TeamText  *procedureTextOut  `json:"team_text,omitempty"`
			Untrusted *procedureTextOut  `json:"untrusted_customer_content,omitempty"`
			Tools     []procedureToolOut `json:"tools"`
		}
		versions := make([]versionOut, 0, len(page.Items))
		for _, item := range page.Items {
			version := versionOut{savedReplyChangeOut: *changeOut(&item.restSavedReplyChange), Tools: procedureToolsOut(item.Tools)}
			text := &procedureTextOut{item.Name, item.UseWhen, item.Steps, item.HandOffWhen}
			// An earlier version of a suggestion nobody confirmed is AI's words from customers' too.
			if procedure.NeedsConfirmation {
				version.Untrusted = text
			} else {
				version.TeamText = text
			}
			versions = append(versions, version)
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
		ConfirmLive bool      `json:"confirm_live"`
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
		if args.ConfirmLive {
			body["confirm_live"] = true
		}
		// Read raw: the refusal of an unconfirmed suggestion is worded for the tools.
		err := c.rest.do(c.ctx, c.token, http.MethodPatch, procedurePath(args.ID), nil, body, &saved)
		var failure *restError
		switch {
		case err == nil:
			c.wrote = true
		case errors.As(err, &failure) && failure.Code == "confirm_needed":
			return nil, &toolError{"AI wrote this procedure from your history and nobody has turned it on yet. Show the person its steps and warnings " +
				"(colliedesk_ai_procedure_get), and only when they say they read it and want it on, call again with live true and confirm_live true. Nothing changed."}
		default:
			return nil, c.refuse(err, c.notFound)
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

// aiProceduresSuggest asks AI to suggest procedures from the workspace's history: the estimate first,
// the run once the person agreed to it, or the stop of a run.
func aiProceduresSuggest(c *call, arguments map[string]any) (any, error) {
	const path = "/api/v1/ai/procedures/suggestions"
	if id, _ := arguments["stop"].(string); id != "" {
		c.notFound = "No run of suggestions with that id in this workspace: suggestion of colliedesk_ai_procedures_list names the newest one."
		var run json.RawMessage
		if err := c.send(http.MethodPatch, path+"/"+url.PathEscape(id), map[string]any{"state": "cancelled"}, &run); err != nil {
			return nil, err
		}
		return map[string]any{"suggestion": run}, nil
	}
	confirm, sent := arguments["confirm"].(bool)
	if !sent {
		return nil, &toolError{"Send confirm false for the estimate, confirm true with its estimate_micro_usd to start, or stop with a run's id."}
	}
	if !confirm {
		var estimate json.RawMessage
		if err := c.get(path+"/estimate", nil, &estimate); err != nil {
			return nil, err
		}
		return map[string]any{"estimate": estimate}, nil
	}
	estimate, sent := arguments["estimate_micro_usd"]
	if !sent {
		return nil, &toolError{"Send estimate_micro_usd with confirm true: the estimate_micro_usd of the estimate the person agreed to (null when it had none). " +
			"Read it with confirm false."}
	}
	var run json.RawMessage
	err := c.rest.do(c.ctx, c.token, http.MethodPost, path, nil, map[string]any{"confirm": true, "estimate_micro_usd": estimate}, &run)
	var failure *restError
	switch {
	case err == nil:
		c.wrote = true
	case errors.As(err, &failure) && failure.Code == "estimate_changed":
		var answer struct {
			Estimate json.RawMessage `json:"estimate"`
		}
		_ = json.Unmarshal(failure.Body, &answer)
		return map[string]any{"estimate": answer.Estimate, "estimate_changed": true,
			"message": "Nothing started: the estimate changed since it was read. Show this estimate to the person; if they agree, call again with confirm true " +
				"and its estimate_micro_usd."}, nil
	case errors.As(err, &failure) && failure.Code == "already_running":
		return nil, &toolError{"Suggestions are being written already: see suggestion in colliedesk_ai_procedures_list, or stop that run with stop and its id."}
	default:
		return nil, c.refuse(err, "")
	}
	return map[string]any{"suggestion": run}, nil
}
