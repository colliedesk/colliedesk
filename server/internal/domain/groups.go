package domain

import (
	"errors"
	"time"
)

// Groups are the queues a team keeps (Billing, Technical): a conversation is in at most one. They sort
// work and never limit who may read a conversation (docs/internals/groups.md).

// Limits of groups.
const (
	MaxGroupsInUse      = 100
	MaxGroupsTotal      = 300
	MaxGroupName        = 80
	MaxGroupDescription = 500
	// MaxGroupMembersPerCall bounds the people one call adds or removes.
	MaxGroupMembersPerCall = 200
	// MaxGroupFilter bounds the values of the `group` filter.
	MaxGroupFilter = 50
)

// Who put a conversation in a group (or took it out), or a person in one. An import writes over only
// what an import wrote.
const (
	GroupSourcePerson = "person"
	GroupSourceToken  = "token"
	GroupSourceImport = "import"
	GroupSourceRule   = "rule"
	GroupSourceSplit  = "split"
)

// The values of the `group` filter besides a group id.
const (
	GroupFilterMine = "mine"
	GroupFilterNone = "none"
)

// ConversationGroup names the group a conversation is in.
type ConversationGroup struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Archived bool   `json:"archived"`
}

// GroupMember is a person in a group; Active false is someone deactivated, who keeps their place.
type GroupMember struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Active bool   `json:"active"`
}

// GroupWaiting is someone an import found in a group who has no account here yet.
type GroupWaiting struct {
	ExternalID string `json:"external_id"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	Invited    bool   `json:"invited"`
	// InactiveAtSource: the source had them as inactive at the last import.
	InactiveAtSource bool `json:"inactive_at_source"`
}

// Group is a group as the API shows it. Members and Waiting are nil for a caller who may not read the
// team; OpenConversations and Conversations are nil unless counts were asked for.
type Group struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Mine        bool       `json:"mine"`
	ArchivedAt  *time.Time `json:"archived_at"`
	// MemberCount counts the people in it, deactivated ones included.
	MemberCount       int            `json:"member_count"`
	Members           []GroupMember  `json:"members"`
	Waiting           []GroupWaiting `json:"waiting"`
	OpenConversations *int           `json:"open_conversations"`
	Conversations     *int           `json:"conversations"`
	// ImportedFrom is "freshdesk" for a group an import created.
	ImportedFrom *string   `json:"imported_from"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// OriginGroup is the group a ticket was in at the source, kept whatever happens here.
type OriginGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var (
	ErrGroupNotFound  = errors.New("group not found")
	ErrGroupNameTaken = errors.New("a group with this name already exists")
	ErrGroupLimit     = errors.New("a workspace keeps at most 100 groups in use and 300 with archived ones")
	ErrGroupInUse     = errors.New("the group is in use")
	// ErrGroupChanged: someone changed the group after the caller read it; nothing changed.
	ErrGroupChanged = errors.New("group changed since it was read")
)

// GroupError is a refusal of what a call asks of groups, with how to fix it.
type GroupError struct{ Message string }

func (e *GroupError) Error() string { return e.Message }

// UnknownGroup is the refusal of a group a conversation cannot be put in: the same for an archived one
// and one of another workspace, so the answer tells nothing about another workspace.
func UnknownGroup() error {
	return &GroupError{Message: "No group in use with that id in this workspace. List them with GET /api/v1/groups."}
}
