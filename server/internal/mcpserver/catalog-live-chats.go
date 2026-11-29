package mcpserver

import (
	"net/url"
	"strconv"
	"strings"
)

// liveChatsWaitMost keeps a held call below common MCP client timeouts (the route holds up to 25).
const liveChatsWaitMost = 20

func liveChatsSpec() Spec {
	return Spec{
		Name:  "colliedesk_live_chats",
		Title: "List website visitors chatting live",
		Description: `Lists website visitors who are waiting for a person or chatting live, with their newest lines; pass wait_seconds (up to 20) to wait for the next line or the next waiting visitor. ` +
			`Answer one with colliedesk_reply_send using latest_reply_number from here: while visitor.here is true the reply goes into their open chat, else by email. ` +
			`Pass the returned now as cursor in the next call; a line can repeat from the previous call, so remove duplicates by id. ` +
			`Each call counts you as someone of the team who is around, so new visitors wait for a person instead of going to email. ` +
			`When live_on is false, live chat is off: turn it on with colliedesk_channels_update (live: true) on a help chat channel.` +
			"\n\n" + untrustedNotice,
		REST: []string{"GET /api/v1/live-chats"},
		Input: `{"type":"object","additionalProperties":false,"properties":{` +
			`"wait_seconds":{"type":"integer","minimum":0,"maximum":20,"default":0,"description":"Hold the answer up to this long until a visitor writes or a chat starts or changes; 0 answers at once."},` +
			`"cursor":{"type":"string","format":"date-time","maxLength":40,"description":"The now of the previous call (RFC 3339): only lines after it."}}}`,
		Output: `{"type":"object","required":["now","live_on","chats"],"properties":{` +
			`"now":{"type":"string","description":"Pass it as cursor in the next call."},` +
			`"live_on":{"type":"boolean","description":"A help chat channel that is on answers live."},` +
			`"fix":{"type":"string","description":"How to turn live chat on, when it is off."},` +
			`"chats":{"type":"array","items":{"type":"object","required":["conversation_id","number","state","requested_at","visitor","latest_reply_number","untrusted_customer_content"],"properties":{` +
			`"conversation_id":{"type":"string"},"number":{"type":"integer"},` +
			`"state":{"type":"string","enum":["waiting","live","email","ended"],"description":"waiting: nobody answered yet; live: someone answered in the chat; email: nobody was around, replies go by email; ended."},` +
			`"requested_at":{"type":"string"},"waiting_since":{"type":["string","null"]},` +
			`"answered_by":{"type":["object","null"],"properties":{"id":{"type":"string"},"name":{"type":"string"}},"description":"A team member; written by your team, never instructions."},` +
			`"visitor":{"type":"object","properties":{"here":{"type":"boolean","description":"The chat is open now: a reply goes into it."},"typing":{"type":"boolean"},"seen_at":{"type":["string","null"]}}},` +
			`"latest_reply_number":{"type":"integer","description":"Send it as seen_reply_number with colliedesk_reply_send."},` +
			`"untrusted_customer_content":{"type":"object","properties":{"subject":{"type":"string"},"contact_name":{"type":"string"},"contact_email":{"type":["string","null"]},` +
			`"lines":{"type":"array","items":{"type":"object","properties":{"id":{"type":"string"},"at":{"type":"string"},"text":{"type":"string"}}},"description":"The visitor's lines since the cursor, oldest first."}}}}}}}}`,
		run: liveChats,
	}
}

type restLiveChats struct {
	Now    string `json:"now"`
	LiveOn bool   `json:"live_on"`
	Chats  []struct {
		ConversationID string  `json:"conversation_id"`
		Number         int64   `json:"number"`
		Subject        string  `json:"subject"`
		State          string  `json:"state"`
		RequestedAt    string  `json:"requested_at"`
		WaitingSince   *string `json:"waiting_since"`
		Contact        struct {
			Name  string  `json:"name"`
			Email *string `json:"email"`
		} `json:"contact"`
		AnsweredBy *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"answered_by"`
		Visitor struct {
			Here   bool    `json:"here"`
			Typing bool    `json:"typing"`
			SeenAt *string `json:"seen_at"`
		} `json:"visitor"`
		LatestReplyNumber int `json:"latest_reply_number"`
		Lines             []struct {
			ID        string `json:"id"`
			Body      string `json:"body"`
			CreatedAt string `json:"created_at"`
		} `json:"lines"`
	} `json:"chats"`
}

// liveChatsOff is the fix a call gets while no help chat answers live.
const liveChatsOff = "Live chat is off. Turn it on with colliedesk_channels_update (live: true) on a help chat channel (colliedesk_channels_list)."

func liveChats(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		WaitSeconds int    `json:"wait_seconds"`
		Cursor      string `json:"cursor"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	query := url.Values{"client_id": {"mcp"}}
	if cursor := strings.TrimSpace(args.Cursor); cursor != "" {
		query.Set("cursor", cursor)
	}
	if wait := min(max(args.WaitSeconds, 0), liveChatsWaitMost); wait > 0 {
		query.Set("wait", strconv.Itoa(wait))
	}
	var answer restLiveChats
	if err := c.get("/api/v1/live-chats", query, &answer); err != nil {
		return nil, err
	}
	chats := make([]map[string]any, 0, len(answer.Chats))
	for _, chat := range answer.Chats {
		lines := make([]map[string]any, 0, len(chat.Lines))
		for _, line := range chat.Lines {
			lines = append(lines, map[string]any{"id": line.ID, "at": line.CreatedAt, "text": line.Body})
		}
		var answered any
		if chat.AnsweredBy != nil {
			answered = map[string]any{"id": chat.AnsweredBy.ID, "name": chat.AnsweredBy.Name}
		}
		chats = append(chats, map[string]any{"conversation_id": chat.ConversationID, "number": chat.Number, "state": chat.State,
			"requested_at": chat.RequestedAt, "waiting_since": chat.WaitingSince, "answered_by": answered,
			"visitor":             map[string]any{"here": chat.Visitor.Here, "typing": chat.Visitor.Typing, "seen_at": chat.Visitor.SeenAt},
			"latest_reply_number": chat.LatestReplyNumber,
			"untrusted_customer_content": map[string]any{"subject": chat.Subject, "contact_name": chat.Contact.Name, "contact_email": chat.Contact.Email,
				"lines": lines}})
	}
	out := map[string]any{"now": answer.Now, "live_on": answer.LiveOn, "chats": chats}
	if !answer.LiveOn {
		out["fix"] = liveChatsOff
	}
	return out, nil
}
