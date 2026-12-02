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
)

// Warnings on a rule that no longer works as written.
const (
	RuleWarningAgentInactive = "agent_inactive"
	RuleWarningNoActions     = "no_actions"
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
}

// ArrivalRule is a rule as the API shows it, with what it did in the last 30 days.
type ArrivalRule struct {
	ID            string                 `json:"id"`
	Name          string                 `json:"name"`
	Enabled       bool                   `json:"enabled"`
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
}

// ArrivalRuleSkipped is an action a rule could not take; the others still ran.
type ArrivalRuleSkipped struct {
	Action string    `json:"action"`
	Reason string    `json:"reason"`
	Agent  *NamedRef `json:"agent,omitempty"`
}

// ArrivalRuleRun is one rule that ran as a conversation opened, named as it was then.
type ArrivalRuleRun struct {
	RuleID  *string              `json:"rule_id"`
	Name    string               `json:"name"`
	At      time.Time            `json:"at"`
	Outcome string               `json:"outcome"`
	Applied []ArrivalRuleApplied `json:"applied"`
	Skipped []ArrivalRuleSkipped `json:"skipped"`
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
