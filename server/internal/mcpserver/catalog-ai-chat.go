package mcpserver

// The help center's AI chat, as the team reads it: the month's use, the chats and their transcripts.
// Its setup is Settings → Help chat's (colliedesk_help_chat_get, colliedesk_help_chat_live_set).

const aiChatIDProperty = `"chat_id":{"type":"string",` + uuid + `,"description":"A chat's id, from colliedesk_ai_chat_sessions_list."}`

func aiChatUsageGetSpec() Spec {
	return Spec{
		Name:  "colliedesk_ai_chat_usage_get",
		Title: "Show AI chat usage",
		Description: `Show one UTC month of the help center's AI chat: answers today and this month against the limits, spend (as a share of the plan's limit on the ` +
			`cloud's own provider, in micro-dollars on the workspace's own provider), chats, hand-offs to the team, feedback, and how many published articles it answers from.`,
		REST:   []string{"GET /api/v1/ai/chat/usage"},
		Input:  `{"type":"object","additionalProperties":false,"properties":{"month":{"type":"string","pattern":"^[0-9]{4}-[0-9]{2}$","description":"YYYY-MM; the current month when left out."}}}`,
		Output: `{"type":"object","required":["usage"],"properties":{"usage":{"type":"object","required":["month","answers"],"properties":{"month":{"type":"string"},"answers":{"type":"integer"}}}}}`,
		run:    aiChatUsageGet,
	}
}

func aiChatSessionsListSpec() Spec {
	return Spec{
		Name:  "colliedesk_ai_chat_sessions_list",
		Title: "List AI chats",
		Description: `List the end users' chats with the help center's AI, newest activity first, 50 a page: where each started, its state (open, ended, handed_off), ` +
			`how many turns, its first question, whether an answer was rated not helpful, and the conversation a hand-off opened. ` +
			`Filter by channel_id, status, only_not_helpful or conversation_id (the chat that handed off to that conversation); pass next_cursor to read on.`,
		REST: []string{"GET /api/v1/ai/chat/sessions"},
		Input: `{"type":"object","additionalProperties":false,"properties":{"channel_id":{"type":"string",` + uuid + `},` +
			`"status":{"type":"string","enum":["open","ended","handed_off"]},"only_not_helpful":{"type":"boolean"},"conversation_id":{"type":"string",` + uuid + `},"cursor":{"type":"string"}}}`,
		Output: `{"type":"object","required":["items","next_cursor"],"properties":{"items":{"type":"array","items":{"type":"object"}},"next_cursor":{"type":["string","null"]}}}`,
		run:    aiChatSessionsList,
	}
}

func aiChatSessionGetSpec() Spec {
	return Spec{
		Name:  "colliedesk_ai_chat_session_get",
		Title: "Read an AI chat",
		Description: `Read one chat with the help center's AI: every question and answer as the end user saw it, the articles each answer cited (number, version, ` +
			`title, as they were), feedback, and the conversation a hand-off opened. Texts are kept 90 days after the last turn.`,
		REST:   []string{"GET /api/v1/ai/chat/sessions/{id}"},
		Input:  `{"type":"object","additionalProperties":false,"required":["chat_id"],"properties":{` + aiChatIDProperty + `}}`,
		Output: `{"type":"object","required":["chat"],"properties":{"chat":{"type":"object","required":["id","status","transcript"]}}}`,
		run:    aiChatSessionGet,
	}
}

func aiChatSessionDeleteSpec() Spec {
	return Spec{
		Name:        "colliedesk_ai_chat_session_delete",
		Title:       "Delete an AI chat",
		Description: `Delete one chat with the help center's AI and its transcript, for good: it cannot be undone. A conversation it handed off keeps its own copy.`,
		REST:        []string{"DELETE /api/v1/ai/chat/sessions/{id}"},
		Input:       `{"type":"object","additionalProperties":false,"required":["chat_id"],"properties":{` + aiChatIDProperty + `}}`,
		Output:      `{"type":"object","required":["deleted"],"properties":{"deleted":{"type":"boolean"}}}`,
		run:         aiChatSessionDelete,
	}
}

func aiChatPreviewSpec() Spec {
	return Spec{
		Name:  "colliedesk_ai_chat_preview",
		Title: "Try the AI chat",
		Description: `Test the help chat: ask a question as a customer would, with the default help chat's instructions (or channel_id's), in a help center language (locale), ` +
			`before the chat is live too, and get the answer as the customer would see it: text, status (answered, no_source, over_limit), cited articles and the AI that wrote it. ` +
			`Nothing reaches a customer; it is not counted as a customer's answer but its spend counts toward the chat's limits.`,

		REST: []string{"POST /api/v1/ai/chat/preview"},
		Input: `{"type":"object","additionalProperties":false,"required":["question"],"properties":{"question":{"type":"string","maxLength":1000},"channel_id":{"type":"string",` + uuid + `},` +
			`"locale":{"type":"string","description":"From colliedesk_help_chat_get help_center.languages."}}}`,
		Output: `{"type":"object","required":["answer","status","sources"],"properties":{"answer":{"type":"string"},"status":{"type":"string"},"sources":{"type":"array","items":{"type":"object"}}}}`,
		run:    aiChatPreview,
	}
}
