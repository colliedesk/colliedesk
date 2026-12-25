package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// MaxSavedReplyActionTags bounds the tags one saved reply adds, and the tags it removes.
const MaxSavedReplyActionTags = 20

// MaxSavedReplyApplications is how many applications of a conversation GET .../saved-reply-applications lists.
const MaxSavedReplyApplications = 20

// The assignee a saved reply sets: whoever applies it, nobody, or one teammate.
const (
	SavedReplyAssignMe     = "me"
	SavedReplyAssignNobody = "nobody"
)

var savedReplyUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// SavedReplyAssignee is the assignee part of a saved reply's actions. It reads and writes as "me",
// "nobody" or {"agent_id": ...}.
type SavedReplyAssignee struct {
	// Kind is SavedReplyAssignMe, SavedReplyAssignNobody, or "" for AgentID.
	Kind    string
	AgentID string
}

func (a SavedReplyAssignee) MarshalJSON() ([]byte, error) {
	if a.Kind != "" {
		return json.Marshal(a.Kind)
	}
	return json.Marshal(map[string]string{"agent_id": a.AgentID})
}

func (a *SavedReplyAssignee) UnmarshalJSON(raw []byte) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] == '"' {
		var kind string
		if err := json.Unmarshal(raw, &kind); err != nil {
			return err
		}
		if kind != SavedReplyAssignMe && kind != SavedReplyAssignNobody {
			return &InvalidSavedReplyError{`assignee is "me", "nobody" or {"agent_id": "<teammate id>"}.`}
		}
		*a = SavedReplyAssignee{Kind: kind}
		return nil
	}
	var object struct {
		AgentID string `json:"agent_id"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&object); err != nil || object.AgentID == "" {
		return &InvalidSavedReplyError{`assignee is "me", "nobody" or {"agent_id": "<teammate id>"}.`}
	}
	*a = SavedReplyAssignee{AgentID: object.AgentID}
	return nil
}

// SavedReplyActions is what applying a saved reply changes on a conversation, by id, as it is stored.
// The zero value is a plain saved reply.
type SavedReplyActions struct {
	Status       *string             `json:"status,omitempty"`
	Priority     *string             `json:"priority,omitempty"`
	Assignee     *SavedReplyAssignee `json:"assignee,omitempty"`
	AddTagIDs    []string            `json:"add_tag_ids,omitempty"`
	RemoveTagIDs []string            `json:"remove_tag_ids,omitempty"`
}

// Empty reports whether the actions change nothing.
func (a SavedReplyActions) Empty() bool {
	return a.Status == nil && a.Priority == nil && a.Assignee == nil && len(a.AddTagIDs) == 0 && len(a.RemoveTagIDs) == 0
}

var (
	savedReplyStatuses   = []string{"open", "pending", "resolved", "closed"}
	savedReplyPriorities = []string{"low", "normal", "high", "urgent"}
)

// CheckSavedReplyActions refuses actions the API cannot store: an unknown status or priority, an id
// that is no id, too many tags, a tag twice, or a tag both added and removed. Whether the tags and the
// teammate belong to the workspace is the store's to check. Tag ids are lowered to one spelling.
func CheckSavedReplyActions(actions *SavedReplyActions) error {
	if actions.Status != nil && !slices.Contains(savedReplyStatuses, *actions.Status) {
		return &InvalidSavedReplyError{"status is open, pending, resolved or closed (Spam is set with the Spam action)."}
	}
	if actions.Priority != nil && !slices.Contains(savedReplyPriorities, *actions.Priority) {
		return &InvalidSavedReplyError{"priority is low, normal, high or urgent."}
	}
	if actions.Assignee != nil && actions.Assignee.Kind == "" {
		if !savedReplyUUID.MatchString(actions.Assignee.AgentID) {
			return &InvalidSavedReplyError{"assignee.agent_id is the id of a teammate."}
		}
		actions.Assignee.AgentID = strings.ToLower(actions.Assignee.AgentID)
	}
	for _, list := range []struct {
		name string
		ids  *[]string
	}{{"add_tag_ids", &actions.AddTagIDs}, {"remove_tag_ids", &actions.RemoveTagIDs}} {
		if len(*list.ids) > MaxSavedReplyActionTags {
			return &InvalidSavedReplyError{fmt.Sprintf("%s holds at most %d tags.", list.name, MaxSavedReplyActionTags)}
		}
		seen := map[string]bool{}
		for index, id := range *list.ids {
			if !savedReplyUUID.MatchString(id) {
				return &InvalidSavedReplyError{fmt.Sprintf("%s holds tag ids; %q is not one.", list.name, id)}
			}
			id = strings.ToLower(id)
			if seen[id] {
				return &InvalidSavedReplyError{fmt.Sprintf("%s names a tag twice.", list.name)}
			}
			seen[id] = true
			(*list.ids)[index] = id
		}
	}
	for _, id := range actions.AddTagIDs {
		if slices.Contains(actions.RemoveTagIDs, id) {
			return &InvalidSavedReplyError{"A tag cannot be both added and removed."}
		}
	}
	if len(actions.AddTagIDs) == 0 {
		actions.AddTagIDs = nil
	}
	if len(actions.RemoveTagIDs) == 0 {
		actions.RemoveTagIDs = nil
	}
	return nil
}

// SavedReplyNamedTag is a tag with its name.
type SavedReplyNamedTag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SavedReplyNamedAgent is a teammate with their name; Name is nil once they were removed.
type SavedReplyNamedAgent struct {
	AgentID string  `json:"agent_id"`
	Name    *string `json:"name"`
}

// SavedReplyActionsView is a saved reply's actions as the API answers them, with names. Assignee is
// nil, "me", "nobody" or a SavedReplyNamedAgent. A tag deleted since is left out.
type SavedReplyActionsView struct {
	Status     *string              `json:"status"`
	Priority   *string              `json:"priority"`
	Assignee   any                  `json:"assignee"`
	AddTags    []SavedReplyNamedTag `json:"add_tags"`
	RemoveTags []SavedReplyNamedTag `json:"remove_tags"`
}

// Parts of a saved reply's actions, and why one was skipped or kept.
const (
	SavedReplyPartStatus    = "status"
	SavedReplyPartPriority  = "priority"
	SavedReplyPartAssignee  = "assignee"
	SavedReplyPartAddTag    = "add_tag"
	SavedReplyPartRemoveTag = "remove_tag"

	SavedReplyAlreadySet       = "already_set"
	SavedReplyTagDeleted       = "tag_deleted"
	SavedReplyAgentUnavailable = "agent_unavailable"
	SavedReplyChangedSince     = "changed_since"
)

// SavedReplyDeletedTagName names, in a skipped part, a tag deleted since the saved reply was written.
const SavedReplyDeletedTagName = "a deleted tag"

// SavedReplyPartNote names a part an application skipped, or its undo kept, and why.
type SavedReplyPartNote struct {
	Part   string `json:"part"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// SavedReplyValueChange is a status or priority an application changed.
type SavedReplyValueChange struct {
	From *string `json:"from"`
	To   *string `json:"to"`
}

// SavedReplyAssigneeChange is the assignee an application changed; nil is nobody.
type SavedReplyAssigneeChange struct {
	From *SavedReplyNamedAgent `json:"from"`
	To   *SavedReplyNamedAgent `json:"to"`
}

// SavedReplyApplied is what an application changed, with names as they were then.
type SavedReplyApplied struct {
	Status      *SavedReplyValueChange    `json:"status"`
	Priority    *SavedReplyValueChange    `json:"priority"`
	Assignee    *SavedReplyAssigneeChange `json:"assignee"`
	AddedTags   []SavedReplyNamedTag      `json:"added_tags"`
	RemovedTags []SavedReplyNamedTag      `json:"removed_tags"`
}

// SavedReplyApplicationConversation is the conversation after an application or its undo.
type SavedReplyApplicationConversation struct {
	Status   string                `json:"status"`
	Priority string                `json:"priority"`
	Assignee *SavedReplyNamedAgent `json:"assignee"`
	Tags     []SavedReplyNamedTag  `json:"tags"`
}

// SavedReplyApplicationReply names the saved reply an application applied; ID is nil once it was purged.
type SavedReplyApplicationReply struct {
	ID    *string `json:"id"`
	Title string  `json:"title"`
}

// SavedReplyApplication is one saved reply applied to one conversation, and its undo.
type SavedReplyApplication struct {
	ID             string                            `json:"id"`
	ConversationID string                            `json:"conversation_id"`
	SavedReply     SavedReplyApplicationReply        `json:"saved_reply"`
	ReplyText      string                            `json:"reply_text"`
	MessageID      *string                           `json:"message_id"`
	Message        *Message                          `json:"message"`
	Applied        SavedReplyApplied                 `json:"applied"`
	Skipped        []SavedReplyPartNote              `json:"skipped"`
	AppliedBy      *SavedReplyPerson                 `json:"applied_by"`
	Token          *SavedReplyToken                  `json:"token"`
	CreatedAt      time.Time                         `json:"created_at"`
	UndoneAt       *time.Time                        `json:"undone_at"`
	UndoneBy       *SavedReplyPerson                 `json:"undone_by"`
	Kept           []SavedReplyPartNote              `json:"kept"`
	Conversation   SavedReplyApplicationConversation `json:"conversation"`
}

var (
	// ErrSavedReplyTrashed means the saved reply to apply is in the trash.
	ErrSavedReplyTrashed = errors.New("this saved reply is in the trash; restore it before applying it")
	// ErrSavedReplyApplicationNotFound means the id names no application in the workspace.
	ErrSavedReplyApplicationNotFound = errors.New("saved reply application not found")
)

// savedReplyVariable matches {{customer.name}} and {{agent.name}} with the space or tab before them.
// The class of spaces inside the braces is JavaScript's \s, as web/src/lib/saved-reply-variables.ts reads it.
var savedReplyVariable = regexp.MustCompile(`([ \t]?)\{\{[\s\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}\x{0b}]*(customer\.name|agent\.name)[\s\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}\x{0b}]*\}\}`)

// RenderSavedReply fills {{customer.name}} and {{agent.name}} as the web app's reply box does
// (web/src/lib/saved-reply-variables.ts, same cases in testdata/saved-reply-variables.json): a missing
// name leaves nothing behind and takes the space before it; any other {{…}} stays as written.
func RenderSavedReply(body, customerName, agentName string) string {
	values := map[string]string{"customer.name": strings.TrimSpace(customerName), "agent.name": strings.TrimSpace(agentName)}
	return savedReplyVariable.ReplaceAllStringFunc(body, func(match string) string {
		parts := savedReplyVariable.FindStringSubmatch(match)
		if value := values[parts[2]]; value != "" {
			return parts[1] + value
		}
		return ""
	})
}

// AgentSignatureName is the name {{agent.name}} stands for: the display name, or the part of the
// email before the @ without a +tag.
func AgentSignatureName(displayName, email string) string {
	if name := strings.TrimSpace(displayName); name != "" {
		return name
	}
	local, _, _ := strings.Cut(email, "@")
	local, _, _ = strings.Cut(local, "+")
	return strings.TrimSpace(local)
}
