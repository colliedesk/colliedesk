package mcpserver

import (
	"encoding/json"
	"net/http"
	"net/url"
)

// Settings → Help chat for an AI agent: read what decides what customers see of the help chat, and
// make it live (or pause it) in one call, as the page's one switch does.

func helpChatGetSpec() Spec {
	return Spec{
		Name: "colliedesk_help_chat_get", Title: "Show the help chat",
		Description: `Read the help chat as Settings → Help chat shows it: whether customers can chat (live), the channel and every help chat, its help center (on or off, its languages), ` +
			`how many published articles it answers from, which AI answers, the default greeting and suggested questions, and blockers with their fix.`,
		REST:   []string{"GET /api/v1/help-chat"},
		Input:  `{"type":"object","additionalProperties":false,"properties":{"channel_id":{"type":"string",` + uuid + `,"description":"Left out: the default help chat."}}}`,
		Output: `{"type":"object","required":["help_chat"],"properties":{"help_chat":{"type":"object"}}}`,
		run:    helpChatGet,
	}
}

func helpChatLiveSetSpec() Spec {
	return Spec{
		Name: "colliedesk_help_chat_live_set", Title: "Make the help chat live",
		Description: `Make the help chat live for customers in one call, or pause it. live true adds the help chat if there is none, turns it on, and turns on AI chat and the help center if they are off: ` +
			`say so to the person you work for, since customers' questions then go to the AI provider and the published articles go online. ` +
			`live false turns only the channel off; to undo a go-live send live false with restore set to the whole changed it returned. A blocker or a missing permission changes nothing and says what fixes it.`,
		Idempotent: true,
		REST:       []string{"PUT /api/v1/help-chat/live"},
		Input: `{"type":"object","additionalProperties":false,"required":["live"],"properties":{"live":{"type":"boolean"},"channel_id":{"type":"string",` + uuid + `},` +
			`"restore":{"type":"object","properties":{"channel_id":{"type":["string","null"]},"ai_chat_turned_on":{"type":"boolean"},"help_center_turned_on":{"type":"boolean"}}}}}`,
		Output: `{"type":"object","required":["help_chat","changed"],"properties":{"help_chat":{"type":"object"},"changed":{"type":"object"}}}`,
		run:    helpChatLiveSet,
	}
}

const helpChatNotFound = "No help chat of this workspace has that id. colliedesk_help_chat_get lists them in channels."

func helpChatGet(c *call, arguments map[string]any) (any, error) {
	c.notFound = helpChatNotFound
	query := url.Values{}
	if id, _ := arguments["channel_id"].(string); id != "" {
		query.Set("channel_id", id)
	}
	var setup json.RawMessage
	if err := c.get("/api/v1/help-chat", query, &setup); err != nil {
		return nil, err
	}
	return map[string]any{"help_chat": setup}, nil
}

func helpChatLiveSet(c *call, arguments map[string]any) (any, error) {
	c.notFound = helpChatNotFound
	var result struct {
		Setup   json.RawMessage `json:"setup"`
		Changed json.RawMessage `json:"changed"`
	}
	if err := c.send(http.MethodPut, "/api/v1/help-chat/live", arguments, &result); err != nil {
		return nil, err
	}
	return map[string]any{"help_chat": result.Setup, "changed": result.Changed}, nil
}
