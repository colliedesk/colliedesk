package mcpserver

import (
	"encoding/json"
	"net/http"
	"net/url"
)

// The tools of every channel (a support address, a web form, later a chat account): the same calls
// for every type, as the web app's Settings > Channels makes them. A type's own actions (verifying an
// email domain) keep their own tools.

const (
	channelIDInput  = `"channel_id":{"type":"string",` + uuid + `,"description":"From colliedesk_channels_list."}`
	channelOutput   = `{"type":"object","required":["channel"],"properties":{"channel":{"type":"object"}}}`
	channelSettings = `"settings":{"type":"object","description":"The channel's rules over its type's defaults: join_policy {kind: always_reopen, within_days with days, never}, ` +
		`default_tags, default_priority, default_assignee_id, rate_limits {window_seconds, per_sender, new_conversations, scope}, commands (name to {action, phrases, tags, priority}), review, scopes, notices {received}. Never a secret."}`
	channelConfig = `"config":{"type":"object","description":"The type's configuration: email {support_address, sender_name}; web_form {allowed_origins, request_suggestions (articles while a visitor writes, on by default)}; help_chat {greeting, suggestions (at most 4), instructions, widget_origins, live (answer in the chat)}; ` +
		`help_center_request {} (nothing to set: it is added and turned on with colliedesk_help_center_update request_form, only its rules and on or off change here); ` +
		`zalo {oa_id, app_id (both to add one), staff_user_ids (adding one quietly closes the open conversations only that person wrote in), groups (group id to organization), site_verification (the code Zalo gives the app's URL prefix with the HTML file method; the meta tag or file name may be given; empty clears it)}. ` +
		`Setting up Zalo: Zalo takes the webhook only on a verified address, so give the person the channel's verification_prefix_url to verify in the Zalo app (URL prefix, HTML file method), ` +
		`set the code Zalo shows as site_verification with colliedesk_channels_save, then give them webhook_url for the app's webhook settings."}`
	channelDefault    = `"is_default":{"type":"boolean","enum":[true],"description":"true makes the channel its type's default; the one that was loses it."}`
	channelHelpCenter = `"help_center_id":{"type":["string","null"],` + uuid + `,"description":"Help chat and web form only: the help center it serves (from colliedesk_help_centers_list); null or left out serves the primary. ` +
		`A help chat answers from that help center's articles alone, and its conversations show its name."}`
	heldEventIDs = `"event_ids":{"type":"array","maxItems":500,"items":{"type":"string",` + uuid + `},"description":"Leave out for every held message."}`
)

func channelsListSpec() Spec {
	return Spec{
		Name:  "colliedesk_channels_list",
		Title: "List the channels",
		Description: `List the workspace's channels (its support email, its web form...) with their state (working, waiting for its first message, off, needs_attention with a reason code; a help chat's ai_chat_off is fixed by colliedesk_help_chat_live_set; no_recent_mail: a busy support address got no email for 24h), ` +
			`how many messages each holds because it was off, how many replies were not sent while it was off, and the channel types this server runs with how many of each the workspace has. A workspace may have several channels of a type (two support mailboxes, two web forms); one of each type is its default (is_default), which an admin can move.`,
		REST:   []string{"GET /api/v1/channels"},
		Input:  noArguments,
		Output: `{"type":"object","required":["channels","types"],"properties":{"channels":{"type":"array","items":{"type":"object"}},"types":{"type":"array","items":{"type":"object"}}}}`,
		run:    channelsList,
	}
}

func channelsGetSpec() Spec {
	return Spec{
		Name: "colliedesk_channels_get", Title: "Show a channel",
		Description: `Show one channel with its configuration as its type shows it (never a secret). A Zalo channel's config has the absolute verification_prefix_url and webhook_url to give the person for the Zalo app.`,
		REST:        []string{"GET /api/v1/channels/{id}"},
		Input:       `{"type":"object","additionalProperties":false,"required":["channel_id"],"properties":{` + channelIDInput + `}}`,
		Output:      channelOutput,
		run:         channelsGet,
	}
}

func channelsEventsSpec() Spec {
	return Spec{
		Name: "colliedesk_channels_events", Title: "Show the history of the channels",
		Description: `Show who added, renamed, turned on or off, changed or removed a channel, changed a secret (only its last four characters), and opened or discarded held messages, newest first. ` +
			`Give channel_id for one channel; give the next_cursor of a page for the page after it.`,
		REST: []string{"GET /api/v1/channels/events"},
		Input: `{"type":"object","additionalProperties":false,"properties":{"channel_id":{"type":"string",` + uuid + `},` +
			`"cursor":{"type":"string","maxLength":200}}}`,
		Output: `{"type":"object","required":["events","next_cursor"],"properties":{"events":{"type":"array","items":{"type":"object"}},"next_cursor":{"type":["string","null"]}}}`,
		run:    channelsEvents,
	}
}

func channelsSaveSpec() Spec {
	return Spec{
		Name: "colliedesk_channels_save", Title: "Add or change a channel",
		Description: `Without channel_id, add a channel of a type with its configuration. With channel_id, change that channel; its type stays. ` + "\n\n" + `Add a channel of a type with its configuration. A workspace may have several of a type (two support mailboxes, two web forms): give each a name that tells them apart; ` +
			`a name or a support address another channel has is refused, and the error names that channel. The first channel of a type is its default; is_default true makes a later one the default. ` +
			`Adding the first email channel connects the support address, like colliedesk_email_channel_update. A help chat goes live with AI chat and its help center in one call: colliedesk_help_chat_live_set.` + "\n\n" + `Rename a channel, make it its type's default (is_default true: what names no channel goes to it), turn it on or off, or change its configuration or its rules (settings). While a channel is off it receives nothing: ` +
			`what arrives is held for a person to open or discard (the web form instead answers as if it did not exist), and replies are saved but not sent until it is on again. ` +
			`processing_paused true pauses a Zalo channel's processing (what arrives waits in its journal as it came, nothing is decided, opened or sent), false resumes it: what arrived is then processed in order by its rules. ` +
			`To make a help chat live with AI chat and its help center use colliedesk_help_chat_live_set. It is safe to repeat.`,
		REST: []string{"POST /api/v1/channels", "PATCH /api/v1/channels/{id}"},
		Input: `{"type":"object","additionalProperties":false,"properties":{` + channelIDInput + `,"type":{"type":"string","enum":` + channelTypeEnum + `,"description":"New channel only."},` +
			`"name":{"type":"string","minLength":1,"maxLength":80},"enabled":{"type":"boolean"},` + channelDefault + `,` + channelConfig + `,` + channelSettings + `,` + channelHelpCenter + `,` +
			`"processing_paused":{"type":"boolean","description":"Change only: true pauses the channel's processing, false resumes it (Zalo channels only)."}}}`,
		Output: channelOutput,
		run:    channelsSave,
	}
}

func channelsCheckSpec() Spec {
	return Spec{
		Name: "colliedesk_channels_check", Title: "Check a channel",
		Description: `Read a channel's state again: working, or what needs attention and why. It changes nothing.`,
		Idempotent:  true,
		REST:        []string{"POST /api/v1/channels/{id}/check"},
		Input:       `{"type":"object","additionalProperties":false,"required":["channel_id"],"properties":{` + channelIDInput + `}}`,
		Output:      channelOutput,
		run:         channelsCheck,
	}
}

func channelsHeldReplaySpec() Spec {
	return Spec{
		Name: "colliedesk_channels_held_replay", Title: "Open the messages a channel held",
		Description: `Open as conversations the messages a channel held while it was off (all, or those of event_ids), as they would have been had it been on; ` +
			`or add them to conversation_id, a conversation of this workspace. Works while the channel is still off.`,

		REST: []string{"POST /api/v1/channels/{id}/held/replay"},
		Input: `{"type":"object","additionalProperties":false,"required":["channel_id"],"properties":{` + channelIDInput + `,` + heldEventIDs + `,` +
			`"conversation_id":{"type":"string",` + uuid + `}}}`,
		Output: `{"type":"object","required":["results"],"properties":{"results":{"type":"array","items":{"type":"object"}}}}`,
		run:    channelsHeldReplay,
	}
}

func channelsCredentialsSetSpec() Spec {
	return Spec{
		Name:  "colliedesk_channels_credentials_set",
		Title: "Set a channel's secret",
		Description: `Store a secret a channel's type needs (an access token of its account). It is sealed and only its last four characters are shown again. ` +
			`The names by type: zalo: app_secret, oa_secret_key, access_token, refresh_token (email, web_form and help_chat keep none here).`,

		REST: []string{"PUT /api/v1/channels/{id}/credentials"},
		Input: `{"type":"object","additionalProperties":false,"required":["channel_id","name","value"],"properties":{` + channelIDInput + `,` +
			`"name":{"type":"string","pattern":"^[a-z][a-z0-9_]{0,40}$"},"value":{"type":"string","minLength":1,"maxLength":4096}}}`,
		Output: `{"type":"object","required":["name","hint"],"properties":{"name":{"type":"string"},"hint":{"type":["string","null"]}}}`,
		run:    channelsCredentialsSet,
	}
}

func channelsDeleteSpec() Spec {
	return Spec{
		Name:        "colliedesk_channels_delete",
		Title:       "Remove a channel",
		Description: `Remove a channel: its configuration and secrets are deleted, its conversations stay with its name. Removing email disconnects it. It cannot be undone: add the channel again to get it back.`,
		REST:        []string{"DELETE /api/v1/channels/{id}"},
		Input:       `{"type":"object","additionalProperties":false,"required":["channel_id"],"properties":{` + channelIDInput + `}}`,
		Output:      `{"type":"object","required":["deleted"],"properties":{"deleted":{"type":"boolean"}}}`,
		run:         channelsDelete,
	}
}

func channelsHeldDiscardSpec() Spec {
	return Spec{
		Name:        "colliedesk_channels_held_discard",
		Title:       "Discard the messages a channel held",
		Description: `Throw away messages a channel held while it was off (all, or those of event_ids). It cannot be undone; the history keeps how many. To keep them, use colliedesk_channels_held_replay.`,
		REST:        []string{"POST /api/v1/channels/{id}/held/discard"},
		Input:       `{"type":"object","additionalProperties":false,"required":["channel_id"],"properties":{` + channelIDInput + `,` + heldEventIDs + `}}`,
		Output:      `{"type":"object","required":["discarded"],"properties":{"discarded":{"type":"integer"}}}`,
		run:         channelsHeldDiscard,
	}
}

func channelPath(c *call, arguments map[string]any, suffix string) string {
	id, _ := arguments["channel_id"].(string)
	c.notFound = "No channel " + id + " in this workspace. List them with colliedesk_channels_list."
	return "/api/v1/channels/" + url.PathEscape(id) + suffix
}

// channelBody is the call's arguments without the path's id.
func channelBody(arguments map[string]any) map[string]any {
	body := map[string]any{}
	for key, value := range arguments {
		if key != "channel_id" {
			body[key] = value
		}
	}
	return body
}

func channelsList(c *call, _ map[string]any) (any, error) {
	var list struct {
		Items []json.RawMessage `json:"items"`
		Types []json.RawMessage `json:"types"`
	}
	if err := c.get("/api/v1/channels", nil, &list); err != nil {
		return nil, err
	}
	return map[string]any{"channels": list.Items, "types": list.Types}, nil
}

func channelsGet(c *call, arguments map[string]any) (any, error) {
	var channel json.RawMessage
	if err := c.get(channelPath(c, arguments, ""), nil, &channel); err != nil {
		return nil, err
	}
	return map[string]any{"channel": channel}, nil
}

func channelsEvents(c *call, arguments map[string]any) (any, error) {
	query := url.Values{}
	for _, key := range []string{"channel_id", "cursor"} {
		if value, _ := arguments[key].(string); value != "" {
			query.Set(key, value)
		}
	}
	var page struct {
		Items      []json.RawMessage `json:"items"`
		NextCursor *string           `json:"next_cursor"`
	}
	if err := c.get("/api/v1/channels/events", query, &page); err != nil {
		return nil, err
	}
	return map[string]any{"events": page.Items, "next_cursor": page.NextCursor}, nil
}

// channelsSave adds a channel without channel_id and changes the one it names with it.
func channelsSave(c *call, arguments map[string]any) (any, error) {
	if _, change := arguments["channel_id"]; change {
		if _, given := arguments["type"]; given {
			return nil, &toolError{"A channel's type never changes: leave type out to change this channel, or leave channel_id out to add a channel of that type."}
		}
		if len(arguments) == 1 {
			return nil, &toolError{"Nothing to change. Give name, enabled, is_default, config, settings, help_center_id or processing_paused."}
		}
		return channelsUpdate(c, arguments)
	}
	if kind, _ := arguments["type"].(string); kind == "" {
		return nil, &toolError{"A new channel needs its type. To change a channel, give its channel_id (colliedesk_channels_list)."}
	}
	if _, given := arguments["processing_paused"]; given {
		return nil, &toolError{"processing_paused changes a channel that exists: give its channel_id."}
	}
	return channelsCreate(c, arguments)
}

func channelsCreate(c *call, arguments map[string]any) (any, error) {
	var channel json.RawMessage
	if err := c.send(http.MethodPost, "/api/v1/channels", arguments, &channel); err != nil {
		return nil, err
	}
	return map[string]any{"channel": channel}, nil
}

func channelsUpdate(c *call, arguments map[string]any) (any, error) {
	var channel json.RawMessage
	if err := c.send(http.MethodPatch, channelPath(c, arguments, ""), channelBody(arguments), &channel); err != nil {
		return nil, err
	}
	return map[string]any{"channel": channel}, nil
}

func channelsCheck(c *call, arguments map[string]any) (any, error) {
	var channel json.RawMessage
	if err := c.send(http.MethodPost, channelPath(c, arguments, "/check"), nil, &channel); err != nil {
		return nil, err
	}
	return map[string]any{"channel": channel}, nil
}

func channelsHeldReplay(c *call, arguments map[string]any) (any, error) {
	var result struct {
		Results []json.RawMessage `json:"results"`
	}
	if err := c.send(http.MethodPost, channelPath(c, arguments, "/held/replay"), channelBody(arguments), &result); err != nil {
		return nil, err
	}
	return map[string]any{"results": result.Results}, nil
}

func channelsCredentialsSet(c *call, arguments map[string]any) (any, error) {
	var stored struct {
		Name string  `json:"name"`
		Hint *string `json:"hint"`
	}
	if err := c.send(http.MethodPut, channelPath(c, arguments, "/credentials"), channelBody(arguments), &stored); err != nil {
		return nil, err
	}
	return stored, nil
}

func channelsDelete(c *call, arguments map[string]any) (any, error) {
	if _, err := passOn(c, http.MethodDelete, channelPath(c, arguments, ""), nil); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": true}, nil
}

func channelsHeldDiscard(c *call, arguments map[string]any) (any, error) {
	return passOn(c, http.MethodPost, channelPath(c, arguments, "/held/discard"), channelBody(arguments))
}
