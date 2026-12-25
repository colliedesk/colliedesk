package mcpserver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
)

const aiLookupServerNotFound = "No lookup server with that id in this workspace. List them with colliedesk_ai_lookup_servers_get."

// fence moves what another system wrote under untrusted_customer_content, so a model reads it as data.
func fence(object any, keys ...string) {
	fields, ok := object.(map[string]any)
	if !ok {
		return
	}
	fenced := map[string]any{}
	for _, key := range keys {
		if value, ok := fields[key]; ok {
			fenced[key] = value
			delete(fields, key)
		}
	}
	fields["untrusted_customer_content"] = fenced
}

// fenceEach is an answer of the API with those fields of every item of its list fenced. Numbers keep
// their digits.
func fenceEach(raw json.RawMessage, list string, keys ...string) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var answer map[string]any
	if err := decoder.Decode(&answer); err != nil {
		return nil, err
	}
	items, _ := answer[list].([]any)
	for _, item := range items {
		fence(item, keys...)
	}
	return answer, nil
}

// fenceDraft is a draft with what its lookups sent and got back, and why AI would hand it off, fenced.
func fenceDraft(draft json.RawMessage) (map[string]any, error) {
	// The names of the fields the model chose are its own words too.
	fenced, err := fenceEach(draft, "lookups", "title", "input", "result", "chosen_by_ai")
	if err == nil {
		fence(fenced["procedure"], "handoff_reason")
	}
	return fenced, err
}

// draftAnswer is a tool's answer of one draft.
func draftAnswer(draft json.RawMessage) (any, error) {
	fenced, err := fenceDraft(draft)
	if err != nil {
		return nil, err
	}
	return map[string]any{"draft": fenced}, nil
}

func fenceLookupServer(server json.RawMessage) (map[string]any, error) {
	return fenceEach(server, "tools", "title", "description", "arguments")
}

// lookupServerAnswer runs a change and returns the server it answers.
func lookupServerAnswer(c *call, method, path string, body any) (any, error) {
	c.notFound = aiLookupServerNotFound
	var server json.RawMessage
	if err := c.send(method, path, body, &server); err != nil {
		return nil, err
	}
	fenced, err := fenceLookupServer(server)
	if err != nil {
		return nil, err
	}
	return map[string]any{"server": fenced}, nil
}

// lookupServerArguments is the server's path and the tool's other arguments as the route's body.
func lookupServerArguments(arguments map[string]any, rest string) (string, map[string]any) {
	id, _ := arguments["server_id"].(string)
	body := map[string]any{}
	for key, value := range arguments {
		if key != "server_id" {
			body[key] = value
		}
	}
	return "/api/v1/ai/lookup-servers/" + url.PathEscape(id) + rest, body
}

func aiLookupServersGet(c *call, arguments map[string]any) (any, error) {
	var list map[string]json.RawMessage
	if err := c.get("/api/v1/ai/lookup-servers", nil, &list); err != nil {
		return nil, err
	}
	answer := map[string]any{}
	for key, value := range list {
		answer[key] = value
	}
	var stored []json.RawMessage
	if err := json.Unmarshal(list["servers"], &stored); err != nil {
		return nil, err
	}
	servers := []any{}
	for _, server := range stored {
		fenced, err := fenceLookupServer(server)
		if err != nil {
			return nil, err
		}
		servers = append(servers, fenced)
	}
	query := url.Values{}
	if before, _ := arguments["before"].(string); before != "" {
		query.Set("before", before)
	}
	var calls struct {
		Items      []json.RawMessage `json:"items"`
		NextBefore *string           `json:"next_before"`
	}
	if err := c.get("/api/v1/ai/lookup-calls", query, &calls); err != nil {
		return nil, err
	}
	if calls.Items == nil {
		calls.Items = []json.RawMessage{}
	}
	answer["servers"], answer["calls"], answer["next_before"] = servers, calls.Items, calls.NextBefore
	return answer, nil
}

func aiLookupServerAdd(c *call, arguments map[string]any) (any, error) {
	return lookupServerAnswer(c, http.MethodPost, "/api/v1/ai/lookup-servers", arguments)
}

func aiLookupServerUpdate(c *call, arguments map[string]any) (any, error) {
	path, body := lookupServerArguments(arguments, "")
	return lookupServerAnswer(c, http.MethodPatch, path, body)
}

func aiLookupServerCredentialSet(c *call, arguments map[string]any) (any, error) {
	path, body := lookupServerArguments(arguments, "/credential")
	return lookupServerAnswer(c, http.MethodPut, path, body)
}

func aiLookupServerCheck(c *call, arguments map[string]any) (any, error) {
	path, _ := lookupServerArguments(arguments, "/check")
	return lookupServerAnswer(c, http.MethodPost, path, nil)
}

func aiLookupServerRemove(c *call, arguments map[string]any) (any, error) {
	path, _ := lookupServerArguments(arguments, "")
	c.notFound = aiLookupServerNotFound
	if err := c.send(http.MethodDelete, path, nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"removed": true}, nil
}
