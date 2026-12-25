package mcpserver

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// restNamed is a tag or a teammate with its name, as the saved reply routes answer them.
type restNamed struct {
	ID      string  `json:"id"`
	AgentID string  `json:"agent_id"`
	Name    *string `json:"name"`
}

func (n *restNamed) name() string {
	if n == nil {
		return "nobody"
	}
	if n.Name != nil {
		return *n.Name
	}
	return "a removed teammate"
}

// restSavedReplyActions is a saved reply's actions as the API answers them.
type restSavedReplyActions struct {
	Status     *string         `json:"status"`
	Priority   *string         `json:"priority"`
	Assignee   json.RawMessage `json:"assignee"`
	AddTags    []restNamed     `json:"add_tags"`
	RemoveTags []restNamed     `json:"remove_tags"`
}

type savedReplyActionsOut struct {
	Status     string   `json:"status,omitempty"`
	Priority   string   `json:"priority,omitempty"`
	Assignee   string   `json:"assignee,omitempty"`
	AssigneeID string   `json:"assignee_id,omitempty"`
	AddTags    []string `json:"add_tags,omitempty"`
	RemoveTags []string `json:"remove_tags,omitempty"`
}

func actionsOut(actions restSavedReplyActions) savedReplyActionsOut {
	var out savedReplyActionsOut
	if actions.Status != nil {
		out.Status = *actions.Status
	}
	if actions.Priority != nil {
		out.Priority = *actions.Priority
	}
	var kind string
	var agent restNamed
	switch {
	case json.Unmarshal(actions.Assignee, &kind) == nil:
		out.Assignee = kind
	case json.Unmarshal(actions.Assignee, &agent) == nil && agent.AgentID != "":
		out.Assignee, out.AssigneeID = agent.name(), agent.AgentID
	}
	for _, tag := range actions.AddTags {
		out.AddTags = append(out.AddTags, tag.name())
	}
	for _, tag := range actions.RemoveTags {
		out.RemoveTags = append(out.RemoveTags, tag.name())
	}
	return out
}

type restValueChange struct {
	From *string `json:"from"`
	To   *string `json:"to"`
}

type restPartNote struct {
	Part   string `json:"part"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

type restSavedReplyApplication struct {
	ID             string `json:"id"`
	ConversationID string `json:"conversation_id"`
	SavedReply     struct {
		Title string `json:"title"`
	} `json:"saved_reply"`
	ReplyText string  `json:"reply_text"`
	MessageID *string `json:"message_id"`
	Message   *struct {
		Delivery *struct {
			Status    string `json:"status"`
			Simulated bool   `json:"simulated"`
		} `json:"delivery"`
	} `json:"message"`
	Applied struct {
		Status   *restValueChange `json:"status"`
		Priority *restValueChange `json:"priority"`
		Assignee *struct {
			From *restNamed `json:"from"`
			To   *restNamed `json:"to"`
		} `json:"assignee"`
		AddedTags   []restNamed `json:"added_tags"`
		RemovedTags []restNamed `json:"removed_tags"`
	} `json:"applied"`
	Skipped   []restPartNote `json:"skipped"`
	Kept      []restPartNote `json:"kept"`
	AppliedBy *restPerson    `json:"applied_by"`
	Token     *struct {
		Label string `json:"label"`
	} `json:"token"`
	CreatedAt    string  `json:"created_at"`
	UndoneAt     *string `json:"undone_at"`
	Conversation struct {
		Status   string      `json:"status"`
		Priority string      `json:"priority"`
		Assignee *restNamed  `json:"assignee"`
		Tags     []restNamed `json:"tags"`
	} `json:"conversation"`
}

type savedReplyApplicationOut struct {
	ApplicationID  string   `json:"application_id"`
	ConversationID string   `json:"conversation_id"`
	SavedReply     string   `json:"saved_reply"`
	ReplyText      string   `json:"reply_text"`
	MessageID      *string  `json:"message_id"`
	Delivery       string   `json:"delivery,omitempty"`
	Simulated      bool     `json:"simulated,omitempty"`
	Changed        []string `json:"changed"`
	Skipped        []string `json:"skipped"`
	Kept           []string `json:"kept,omitempty"`
	AppliedBy      *string  `json:"applied_by"`
	ViaToken       *string  `json:"via_token"`
	At             string   `json:"at"`
	UndoneAt       *string  `json:"undone_at"`
	Conversation   struct {
		Status   string   `json:"status"`
		Priority string   `json:"priority"`
		Assignee *string  `json:"assignee"`
		Tags     []string `json:"tags"`
	} `json:"conversation"`
	Next string `json:"next,omitempty"`
}

var partReasons = map[string]string{
	"already_set":       "it was already so",
	"tag_deleted":       "the tag was deleted",
	"agent_unavailable": "the teammate cannot be assigned",
	"changed_since":     "someone changed it since",
}

func noteLines(notes []restPartNote) []string {
	lines := []string{}
	for _, note := range notes {
		// A tag deleted before it was applied has no name left; one an undo found deleted keeps its name.
		if note.Reason == domain.SavedReplyTagDeleted && note.Name == domain.SavedReplyDeletedTagName {
			lines = append(lines, strings.ReplaceAll(note.Part, "_", " ")+": the tag was deleted")
			continue
		}
		lines = append(lines, strings.ReplaceAll(note.Part, "_", " ")+" "+note.Name+": "+partReasons[note.Reason])
	}
	return lines
}

func applicationOut(a restSavedReplyApplication) savedReplyApplicationOut {
	out := savedReplyApplicationOut{ApplicationID: a.ID, ConversationID: a.ConversationID, SavedReply: a.SavedReply.Title, ReplyText: a.ReplyText,
		MessageID: a.MessageID, Changed: []string{}, Skipped: noteLines(a.Skipped), At: a.CreatedAt, UndoneAt: a.UndoneAt}
	if a.Message != nil && a.Message.Delivery != nil {
		out.Delivery, out.Simulated = a.Message.Delivery.Status, a.Message.Delivery.Simulated
	}
	value := func(v *string) string {
		if v == nil {
			return "none"
		}
		return *v
	}
	if change := a.Applied.Status; change != nil {
		out.Changed = append(out.Changed, "status: "+value(change.From)+" -> "+value(change.To))
	}
	if change := a.Applied.Priority; change != nil {
		out.Changed = append(out.Changed, "priority: "+value(change.From)+" -> "+value(change.To))
	}
	if change := a.Applied.Assignee; change != nil {
		out.Changed = append(out.Changed, "assignee: "+change.From.name()+" -> "+change.To.name())
	}
	for _, tag := range a.Applied.AddedTags {
		out.Changed = append(out.Changed, "added tag "+tag.name())
	}
	for _, tag := range a.Applied.RemovedTags {
		out.Changed = append(out.Changed, "removed tag "+tag.name())
	}
	if a.UndoneAt != nil {
		out.Kept = noteLines(a.Kept)
	}
	if a.AppliedBy != nil {
		out.AppliedBy = &a.AppliedBy.Name
	}
	if a.Token != nil {
		out.ViaToken = &a.Token.Label
	}
	out.Conversation.Status, out.Conversation.Priority = a.Conversation.Status, a.Conversation.Priority
	if a.Conversation.Assignee != nil {
		name := a.Conversation.Assignee.name()
		out.Conversation.Assignee = &name
	}
	out.Conversation.Tags = []string{}
	for _, tag := range a.Conversation.Tags {
		out.Conversation.Tags = append(out.Conversation.Tags, tag.name())
	}
	return out
}

// savedReplyByTitle finds the id of a live saved reply by its title, ignoring case.
func (c *call) savedReplyByTitle(title string) (string, error) {
	items, err := c.savedReplyList("/api/v1/saved-replies")
	if err != nil {
		return "", err
	}
	for _, item := range items {
		if strings.EqualFold(item.Title, strings.TrimSpace(title)) {
			return item.ID, nil
		}
	}
	return "", &toolError{"No saved reply titled \"" + title + "\" outside the trash. List them with colliedesk_saved_replies_list."}
}

func savedReplyApply(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ConversationID string         `json:"conversation_id"`
		SavedReplyID   string         `json:"saved_reply_id"`
		Title          string         `json:"title"`
		Reply          map[string]any `json:"reply"`
		ApplicationID  string         `json:"application_id"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	if args.ConversationID == "" || (args.SavedReplyID == "") == (args.Title == "") || args.ApplicationID != "" {
		return nil, &toolError{"apply takes conversation_id and saved_reply_id or title (not both), and reply to send one first."}
	}
	id := args.SavedReplyID
	if id == "" {
		if id, err = c.savedReplyByTitle(args.Title); err != nil {
			return nil, err
		}
	}
	body := map[string]any{}
	if args.Reply != nil {
		body["reply"] = args.Reply
	}
	c.notFound = "No conversation " + args.ConversationID + " or saved reply " + id + " in this workspace. Find them with colliedesk_inbox_search and colliedesk_saved_replies_list."
	var applied restSavedReplyApplication
	path := "/api/v1/conversations/" + url.PathEscape(args.ConversationID) + "/saved-replies/" + url.PathEscape(id) + "/apply"
	if err := c.send(http.MethodPost, path, body, &applied); err != nil {
		return nil, err
	}
	out := applicationOut(applied)
	out.Next = "To take the actions back, call this tool with action undo and application_id " + applied.ID + "."
	if applied.MessageID != nil {
		out.Next += " The reply stays sent."
	}
	return map[string]any{"application": out}, nil
}

func savedReplyApplyUndo(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ApplicationID  string         `json:"application_id"`
		ConversationID string         `json:"conversation_id"`
		SavedReplyID   string         `json:"saved_reply_id"`
		Title          string         `json:"title"`
		Reply          map[string]any `json:"reply"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	if args.ApplicationID == "" || args.SavedReplyID != "" || args.Title != "" || args.Reply != nil {
		return nil, &toolError{"undo takes application_id only (from apply, or list with conversation_id)."}
	}
	c.notFound = "No application " + args.ApplicationID + " in this workspace. List them with this tool, action list and conversation_id."
	var undone restSavedReplyApplication
	if err := c.send(http.MethodPost, "/api/v1/saved-reply-applications/"+url.PathEscape(args.ApplicationID)+"/undo", nil, &undone); err != nil {
		return nil, err
	}
	out := applicationOut(undone)
	if undone.MessageID != nil {
		out.Next = "The reply it sent stays sent."
	}
	return map[string]any{"application": out}, nil
}

func savedReplyApplications(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ConversationID string `json:"conversation_id"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	if args.ConversationID == "" || len(arguments) != 1 {
		return nil, &toolError{"list takes conversation_id only."}
	}
	c.notFound = "No conversation " + args.ConversationID + " in this workspace. Find it with colliedesk_inbox_search."
	var page struct {
		Items []restSavedReplyApplication `json:"items"`
	}
	if err := c.get("/api/v1/conversations/"+url.PathEscape(args.ConversationID)+"/saved-reply-applications", nil, &page); err != nil {
		return nil, err
	}
	out := make([]savedReplyApplicationOut, 0, len(page.Items))
	for _, item := range page.Items {
		out = append(out, applicationOut(item))
	}
	return map[string]any{"applications": out}, nil
}
