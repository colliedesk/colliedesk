package mcpserver

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/auth"
)

type replyOut struct {
	ConversationID string `json:"conversation_id"`
	// Warning says a person had a reply to this customer open and not sent yet.
	Warning string `json:"warning,omitempty"`
	// Status is the conversation's status once the status asked for is set; StatusNotSet says why it
	// was not, after the reply went.
	Status       string `json:"status,omitempty"`
	StatusNotSet string `json:"status_not_set,omitempty"`
	Message      struct {
		ID                  string             `json:"id"`
		Kind                string             `json:"kind"`
		CreatedAt           string             `json:"created_at"`
		Author              string             `json:"author,omitempty"`
		Delivery            string             `json:"delivery,omitempty"`
		Simulated           bool               `json:"simulated,omitempty"`
		DeliveryVia         *string            `json:"delivery_via,omitempty"`
		DeliveryViaReason   *string            `json:"delivery_via_reason,omitempty"`
		CC                  []string           `json:"cc,omitempty"`
		WrittenByAgentToken *tokenOut          `json:"written_by_agent_token,omitempty"`
		Attachments         []attachmentRowOut `json:"attachments,omitempty"`
	} `json:"message"`
}

func replySend(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ConversationID  string          `json:"conversation_id"`
		Body            string          `json:"body"`
		CC              []string        `json:"cc"`
		SeenReplyNumber *int            `json:"seen_reply_number"`
		AIDraftID       string          `json:"ai_draft_id"`
		AIDraftFileIDs  *[]string       `json:"ai_draft_file_ids"`
		Files           []inlineFileArg `json:"files"`
		Status          string          `json:"status"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.Body) == "" {
		return nil, &toolError{"The reply is empty. Write the reply text in body."}
	}
	if args.SeenReplyNumber == nil {
		return nil, &toolError{"Pass seen_reply_number: the latest_reply_number of colliedesk_conversation_get for this conversation. Nothing was sent."}
	}
	if args.AIDraftFileIDs != nil && args.AIDraftID == "" {
		return nil, &toolError{"ai_draft_file_ids goes with ai_draft_id, the draft whose files the reply carries. Nothing was sent."}
	}
	files, err := decodeFiles(args.Files)
	if err != nil {
		return nil, err
	}
	if args.Status != "" {
		// A reply sent without the status asked for is half the call, so the permission is checked first.
		me, err := c.me()
		if err != nil {
			return nil, err
		}
		if !slices.Contains(me.Permissions, auth.PermConversationsUpdate) {
			return nil, &toolError{"Setting status needs conversations:update, which this token does not have. Nothing was sent. " +
				"Send the reply without status, or ask the person you work for to give the token conversations:update (Settings → External AI agents)."}
		}
	}
	c.notFound = notFoundConversation(args.ConversationID)
	if args.Status == "resolved" {
		// As Send and resolve: nothing is sent when the resolve after it would be refused.
		values, err := c.fieldValues(args.ConversationID)
		if err != nil {
			return nil, err
		}
		if len(values.MissingToClose) > 0 {
			return nil, &toolError{"Nothing was sent. Resolving needs these fields filled in first: " + describeFields(values.MissingToClose, c.optionsByField()) +
				". Set them with colliedesk_conversation_update (fields), then send again, or send without status."}
		}
	}
	path := "/api/v1/conversations/" + url.PathEscape(args.ConversationID) + "/messages"
	var created restMessage
	if len(files) > 0 {
		fields := [][2]string{{"kind", "outgoing"}, {"body", args.Body}, {"seen_reply_number", strconv.Itoa(*args.SeenReplyNumber)}}
		for _, address := range args.CC {
			fields = append(fields, [2]string{"cc", address})
		}
		if args.AIDraftID != "" {
			fields = append(fields, [2]string{"ai_draft_id", args.AIDraftID})
		}
		if args.AIDraftFileIDs != nil {
			// One field per file kept; one empty field keeps none.
			if len(*args.AIDraftFileIDs) == 0 {
				fields = append(fields, [2]string{"ai_draft_file_ids", ""})
			}
			for _, id := range *args.AIDraftFileIDs {
				fields = append(fields, [2]string{"ai_draft_file_ids", id})
			}
		}
		contentType, form := messageForm(fields, files)
		err = c.rest.sendBytes(c.ctx, c.token, http.MethodPost, path, contentType, nil, form, &created)
	} else {
		request := map[string]any{"kind": "outgoing", "body": args.Body, "seen_reply_number": *args.SeenReplyNumber}
		if len(args.CC) > 0 {
			request["cc"] = args.CC
		}
		if args.AIDraftID != "" {
			request["ai_draft_id"] = args.AIDraftID
		}
		if args.AIDraftFileIDs != nil {
			request["ai_draft_file_ids"] = *args.AIDraftFileIDs
		}
		err = c.rest.do(c.ctx, c.token, http.MethodPost, path, nil, request, &created)
	}
	if failure, ok := err.(*restError); ok && failure.Status == http.StatusConflict && failure.Code == "reply_conflict" {
		return nil, c.replyConflict(args.ConversationID, *args.SeenReplyNumber)
	}
	if err == nil {
		c.wrote = true
	}
	if err := c.refuse(err, c.notFound); err != nil {
		return nil, err
	}
	out := replyOut{ConversationID: args.ConversationID}
	if args.Status != "" {
		out.Status, out.StatusNotSet = c.statusAfterReply(args.ConversationID, args.Status)
	}
	out.Message.ID, out.Message.Kind, out.Message.CreatedAt, out.Message.CC = created.ID, created.Kind, utc(created.CreatedAt), created.CC
	out.Message.WrittenByAgentToken = tokenOf(created)
	out.Message.Attachments = attachmentRows(created)
	if created.Delivery != nil {
		out.Message.Delivery, out.Message.Simulated = created.Delivery.Status, created.Delivery.Simulated
		out.Message.DeliveryVia, out.Message.DeliveryViaReason = created.Delivery.Via, created.Delivery.ViaReason
	}
	// The reply is saved already, so a failed team lookup only leaves the author's name out.
	if agents, err := c.agentsByID(); err == nil && created.AuthorAgentID != nil {
		out.Message.Author = authorOf(created, agents)
	}
	// Nor does a failed look at who else has the conversation open.
	var activity restActivity
	if err := c.get("/api/v1/inbox/activity", nil, &activity); err == nil {
		for _, item := range activity.Viewing {
			if item.ConversationID == args.ConversationID {
				out.Warning = writingWarning(viewersOut(item.Viewers))
			}
		}
	}
	return out, nil
}

// statusAfterReply sets the status asked for once the reply is saved, as Send and resolve does in the web
// app. A failure here is not the call's failure: the reply went, and a model that retries a failed call
// would send it twice. It comes back as text that says what to do instead.
func (c *call) statusAfterReply(conversationID, status string) (string, string) {
	var latest restConversation
	err := c.rest.do(c.ctx, c.token, http.MethodPatch, "/api/v1/conversations/"+url.PathEscape(conversationID), nil, map[string]any{"status": status}, &latest)
	if err == nil {
		return latest.Status, ""
	}
	why := "Colliedesk hit an internal problem."
	if failure, ok := err.(*restError); ok && failure.Message != "" {
		why = "Colliedesk refused it: " + failure.Message
	}
	return "", "The reply was sent, but the status was not set to " + status + ". " + why +
		" Set it with colliedesk_conversation_update (status " + status + "); do not send the reply again."
}

// writingWarning names the people who had a reply to this customer open and not sent when the agent's went.
func writingWarning(viewers []viewerOut) string {
	var people []string
	for _, viewer := range viewers {
		if viewer.Writing && viewer.AgentToken == nil {
			people = append(people, viewer.Name)
		}
	}
	if len(people) == 0 {
		return ""
	}
	return strings.Join(people, ", ") + ` had a reply to this customer open and not sent yet when yours went. Tell the user, so the customer does not get two answers.`
}

// replyConflict words a reply refused because someone replied after seen: what they wrote (team text;
// an imported or customer-written message is only pointed at), and what to do.
func (c *call) replyConflict(conversationID string, seen int) error {
	text := "Someone replied to this conversation after the version you read (seen_reply_number " + strconv.Itoa(seen) + "). Nothing was sent."
	var thread struct {
		Items []restMessage `json:"items"`
	}
	if err := c.get("/api/v1/conversations/"+url.PathEscape(conversationID)+"/messages", nil, &thread); err == nil {
		agents, _ := c.agentsByID()
		for _, message := range thread.Items {
			if message.Kind != "outgoing" || message.ReplyNumber == nil || *message.ReplyNumber <= seen {
				continue
			}
			text += "\n\nReply " + strconv.Itoa(*message.ReplyNumber) + " at " + utc(message.CreatedAt)
			if nativeTeamMessage(message) {
				text += " by " + authorOf(message, agents) + ":\n" + message.Body
			} else {
				text += ", imported from another helpdesk: read it with colliedesk_conversation_get."
			}
		}
	}
	return &toolError{text + "\n\nRead the conversation again with colliedesk_conversation_get, and send only if your reply still fits, with its new latest_reply_number."}
}

func replyRetry(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ConversationID string `json:"conversation_id"`
		MessageID      string `json:"message_id"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	c.notFound = "No reply " + args.MessageID + " on conversation " + args.ConversationID + " in this workspace. Use the ids from colliedesk_conversation_get."
	var retried restMessage
	path := "/api/v1/conversations/" + url.PathEscape(args.ConversationID) + "/messages/" + url.PathEscape(args.MessageID) + "/retry"
	if err := c.send(http.MethodPost, path, nil, &retried); err != nil {
		return nil, err
	}
	delivery := ""
	if retried.Delivery != nil {
		delivery = retried.Delivery.Status
	}
	return map[string]any{"conversation_id": args.ConversationID, "message_id": retried.ID, "delivery": delivery}, nil
}

func conversationCreate(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ContactID string `json:"contact_id"`
		Subject   string `json:"subject"`
		ChannelID string `json:"channel_id"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.Subject) == "" {
		return nil, &toolError{"The subject is empty. Write a subject."}
	}
	c.notFound = "No contact " + args.ContactID + " in this workspace. Use an id from colliedesk_contacts_find."
	var created restConversation
	request := map[string]any{"contact_id": args.ContactID, "subject": args.Subject}
	if args.ChannelID != "" {
		request["channel_id"] = args.ChannelID
	}
	if err := c.send(http.MethodPost, "/api/v1/conversations", request, &created); err != nil {
		return nil, err
	}
	// The conversation is saved already, so a failed team lookup only leaves the assignee's name out.
	agents, _ := c.agentsByID()
	return map[string]any{"conversation": state(created, agents)}, nil
}

func contactCreate(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	var created restContact
	if err := c.send(http.MethodPost, "/api/v1/contacts", map[string]any{"name": strings.TrimSpace(args.Name), "email": strings.TrimSpace(args.Email)}, &created); err != nil {
		return nil, err
	}
	return map[string]any{"contact": contactRow(created)}, nil
}

func tagRename(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		Tag     string `json:"tag"`
		NewName string `json:"new_name"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.NewName) == "" {
		return nil, &toolError{"The new name is empty."}
	}
	tag, err := c.tagByName(args.Tag)
	if err != nil {
		return nil, err
	}
	var renamed restTag
	if err := c.send(http.MethodPatch, "/api/v1/tags/"+url.PathEscape(tag.ID), map[string]any{"name": strings.TrimSpace(args.NewName)}, &renamed); err != nil {
		return nil, err
	}
	return map[string]any{"tag": renamed}, nil
}

func tagDelete(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		Tag string `json:"tag"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	tag, err := c.tagByName(args.Tag)
	if err != nil {
		return nil, err
	}
	if err := c.send(http.MethodDelete, "/api/v1/tags/"+url.PathEscape(tag.ID), nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": tag}, nil
}

func tokenRevoke(c *call, _ map[string]any) (any, error) {
	if err := c.send(http.MethodPost, "/api/v1/auth/logout", nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"revoked": true, "message": "This token is revoked. Every later call with it fails; a workspace admin can create a new token in Settings."}, nil
}
