package domain

import (
	"errors"
	"strings"
	"time"
)

// Limits of arrival rules (#103, docs/user/rules.md). Names and values count characters.
const (
	MaxArrivalRuleName       = 80
	MaxArrivalRules          = 100
	MaxArrivalRuleConditions = 10
	MaxArrivalRuleValue      = 200
	MaxArrivalRuleTags       = 10
	// ArrivalRuleTrashRetention is how long a deleted rule can be restored before it is gone.
	ArrivalRuleTrashRetention = 30 * 24 * time.Hour
	// ArrivalRuleStatsWindow is how far back a rule's matches and failures are counted.
	ArrivalRuleStatsWindow = 30 * 24 * time.Hour
)

// The fields a condition reads.
const (
	RuleFieldFrom       = "from"
	RuleFieldFromDomain = "from_domain"
	RuleFieldTo         = "to"
	RuleFieldSubject    = "subject"
	RuleFieldBody       = "body"
)

// The actions of a rule, as a run names what it did.
const (
	RuleActionAssign   = "assign"
	RuleActionAddTags  = "add_tags"
	RuleActionPriority = "priority"
	RuleActionStatus   = "status"
	RuleActionGroup    = "group"
	// RuleActionUnassign records that putting a conversation in a group removed an assignee outside it.
	RuleActionUnassign = "unassign"
)

// When a rule runs (#867): as a customer's message opens a conversation, or after a conversation waited.
const (
	RuleTriggerArrival = "arrival"
	RuleTriggerTime    = "time"
)

// The states a rule after a wait waits on (docs/user/rules.md).
const (
	// RuleWaitWaitingOnTeam: open, and the customer wrote last.
	RuleWaitWaitingOnTeam = "waiting_on_team"
	RuleWaitPending       = "pending"
	// RuleWaitOpenUnassigned: open and assigned to no one, counted from when it was last unassigned.
	RuleWaitOpenUnassigned = "open_unassigned"
	// MaxRuleWaitHours is a year, like response targets.
	MaxRuleWaitHours = 8760
	// MaxTimeRuleConditions leaves room in the stored conditions for the waited condition.
	MaxTimeRuleConditions = MaxArrivalRuleConditions - 1
	// RuleFieldWaited is the first stored condition of a rule after a wait: an older image does not know
	// it and never matches it, so it never runs the rule. The API never shows it.
	RuleFieldWaited = "waited"
)

// RuleWait is when a rule after a wait acts: once a conversation has been in State for more than Hours.
type RuleWait struct {
	State string `json:"state"`
	Hours int    `json:"hours"`
}

// RuleRunWait is the wait a rule after a wait ran for, as the rule was then.
type RuleRunWait struct {
	State string    `json:"state"`
	Hours int       `json:"hours"`
	Since time.Time `json:"since"`
}

// Warnings on a rule that no longer works as written.
const (
	RuleWarningAgentInactive = "agent_inactive"
	RuleWarningNoActions     = "no_actions"
	RuleWarningGroupArchived = "group_archived"
)

type ArrivalRuleCondition struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

// NamedRef is a row named by its id and its name.
type NamedRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ArrivalRuleAssignee struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

type ArrivalRuleActions struct {
	Assignee *ArrivalRuleAssignee `json:"assignee"`
	Tags     []NamedRef           `json:"tags"`
	Priority *string              `json:"priority"`
	Status   *string              `json:"status"`
	// Group is the group it puts the conversation in, nil when it does not.
	Group *ConversationGroup `json:"group"`
}

// ArrivalRule is a rule as the API shows it, with what it did in the last 30 days.
type ArrivalRule struct {
	ID            string                 `json:"id"`
	Name          string                 `json:"name"`
	Enabled       bool                   `json:"enabled"`
	Trigger       string                 `json:"trigger"`
	Wait          *RuleWait              `json:"wait"`
	ActiveSince   *time.Time             `json:"active_since"`
	Position      int                    `json:"position"`
	Match         string                 `json:"match"`
	Conditions    []ArrivalRuleCondition `json:"conditions"`
	Actions       ArrivalRuleActions     `json:"actions"`
	MatchedCount  int                    `json:"matched_count"`
	LastMatchedAt *time.Time             `json:"last_matched_at"`
	LastError     *string                `json:"last_error"`
	LastErrorAt   *time.Time             `json:"last_error_at"`
	Warnings      []string               `json:"warnings"`
	CreatedAt     time.Time              `json:"created_at"`
	UpdatedAt     time.Time              `json:"updated_at"`
	DeletedAt     *time.Time             `json:"deleted_at"`
	// DeletedBy is who moved the rule to the trash; null when it is not in the trash.
	DeletedBy *SavedReplyPerson `json:"deleted_by"`
	PurgesAt  *time.Time        `json:"purges_at"`
}

// ArrivalRuleApplied is one action a rule took on a conversation.
type ArrivalRuleApplied struct {
	Action   string     `json:"action"`
	Agent    *NamedRef  `json:"agent,omitempty"`
	Tags     []NamedRef `json:"tags,omitempty"`
	Priority string     `json:"priority,omitempty"`
	Status   string     `json:"status,omitempty"`
	Group    *NamedRef  `json:"group,omitempty"`
}

// ArrivalRuleSkipped is an action a rule could not take; the others still ran.
type ArrivalRuleSkipped struct {
	Action string    `json:"action"`
	Reason string    `json:"reason"`
	Agent  *NamedRef `json:"agent,omitempty"`
	Group  *NamedRef `json:"group,omitempty"`
}

// ArrivalRuleRun is one rule that ran on a conversation, named as it was then: as it opened, or after a
// wait (Wait set).
type ArrivalRuleRun struct {
	RuleID  *string              `json:"rule_id"`
	Name    string               `json:"name"`
	At      time.Time            `json:"at"`
	Outcome string               `json:"outcome"`
	Applied []ArrivalRuleApplied `json:"applied"`
	Skipped []ArrivalRuleSkipped `json:"skipped"`
	Wait    *RuleRunWait         `json:"wait,omitempty"`
}

var (
	ErrArrivalRuleNotFound  = errors.New("arrival rule not found")
	ErrArrivalRuleNameTaken = errors.New("an arrival rule with this name already exists")
	ErrArrivalRuleLimit     = errors.New("a workspace keeps at most 100 arrival rules")
	// ErrArrivalRuleChanged: someone saved the rule after the caller read it; nothing changed.
	ErrArrivalRuleChanged = errors.New("arrival rule changed since it was read")
)

// InvalidArrivalRuleError names each field of a rule that cannot be saved, with how to fix it.
type InvalidArrivalRuleError struct {
	Fields map[string]string
}

func (e *InvalidArrivalRuleError) Error() string {
	parts := make([]string, 0, len(e.Fields))
	for field, message := range e.Fields {
		parts = append(parts, field+": "+message)
	}
	return "invalid arrival rule: " + strings.Join(parts, "; ")
}
