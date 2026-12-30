package mcpserver

import (
	"encoding/json"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// The shapes below are the parts of the REST answers (contracts/openapi.yaml) that tools read.

type restMe struct {
	Agent     restAgent `json:"agent"`
	Workspace struct {
		ID       string `json:"id"`
		Slug     string `json:"slug"`
		Name     string `json:"name"`
		Timezone string `json:"timezone"`
		Sandbox  bool   `json:"sandbox"`
	} `json:"workspace"`
	// Permissions are what this call may do: a token's given permissions limited to its person's.
	Permissions []string `json:"permissions"`
	// Token is nil for a person's own sign-in.
	Token *restTokenGrant `json:"token"`
	// KBEditor is the article editor the member chose, "visual" or "markdown"; nil until they choose.
	KBEditor *string `json:"kb_editor"`
	// Plan is nil on a self-hosted server.
	Plan          *restPlan            `json:"plan"`
	KBListColumns domain.KBListColumns `json:"kb_list_columns"`
	// Satisfaction is whether the workspace asks customers for a rating after a resolve (#120).
	Satisfaction *domain.SatisfactionSettings `json:"satisfaction"`
}

type restPlan struct {
	Plan          string `json:"plan"`
	TrialEndsAt   string `json:"trial_ends_at"`
	Locked        bool   `json:"locked"`
	TrialExtended bool   `json:"trial_extended"`
}

type restAgent struct {
	ID          string        `json:"id"`
	Email       string        `json:"email"`
	FirstName   string        `json:"first_name"`
	LastName    string        `json:"last_name"`
	DisplayName string        `json:"display_name"`
	Roles       []restRoleRef `json:"roles"`
	// TimezoneOverride is set only in the answer of /auth/me.
	TimezoneOverride *string `json:"timezone_override"`
	PublicName       *string `json:"public_name"`
}

type restRoleRef struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	System *string `json:"system"`
}

// restTokenGrant is how an agent token got its permissions: from a role it follows, a list picked
// when it was made, or (legacy) a tier from before roles.
type restTokenGrant struct {
	Kind        string       `json:"kind"`
	Role        *restRoleRef `json:"role"`
	RoleHeld    *bool        `json:"role_held"`
	Permissions []string     `json:"permissions"`
	LegacyTier  *string      `json:"legacy_tier"`
}

type restTag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type restContact struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Email        string    `json:"email"`
	Organization *string   `json:"organization"`
	MergedIntoID *string   `json:"merged_into_id"`
	CreatedAt    time.Time `json:"created_at"`
}

type restConversation struct {
	ID         string                    `json:"id"`
	ContactID  string                    `json:"contact_id"`
	Subject    string                    `json:"subject"`
	Status     string                    `json:"status"`
	Priority   string                    `json:"priority"`
	AssigneeID *string                   `json:"assignee_id"`
	Tags       []restTag                 `json:"tags"`
	Group      *domain.ConversationGroup `json:"group"`
	// HelpCenter is the help center it came in through; nil for none.
	HelpCenter *domain.ConversationHelpCenter `json:"help_center"`
	Channel    string                         `json:"channel"`
	CreatedAt  time.Time                      `json:"created_at"`
	UpdatedAt  time.Time                      `json:"updated_at"`
	// LatestReplyNumber is the number of the newest reply, for seen_reply_number.
	LatestReplyNumber int `json:"latest_reply_number"`
	// DisplayRef is the code customers see and type back.
	DisplayRef string `json:"display_ref"`
	// SLA is its response clocks, as the API shows them.
	SLA json.RawMessage `json:"sla"`
	// LastStatusChange is the newest change of its status and who made it, as the API shows it.
	LastStatusChange json.RawMessage `json:"last_status_change"`
	// MayTellCustomer says a status set now may tell its customer in their chat.
	MayTellCustomer bool `json:"may_tell_customer"`
	// SyncedFrom is "freshdesk" while an import keeps the conversation in sync (#98); replies are refused.
	SyncedFrom *string `json:"synced_from"`
	// TrialReplyRefusal is why the trial would refuse a reply now (GET one conversation only).
	TrialReplyRefusal *domain.TrialReplyRefusal `json:"trial_reply_refusal"`
	// Satisfaction is its newest rating request and the customer's answer (#120).
	Satisfaction *domain.Satisfaction `json:"satisfaction"`
	// ArrivalRules are the arrival rules that ran as it opened (GET one conversation only).
	ArrivalRules json.RawMessage `json:"arrival_rules"`
	// TimeRules are the rules after a wait that ran on it (GET one conversation only).
	TimeRules json.RawMessage `json:"time_rules"`
	// Origin holds what an import kept as text (GET one conversation only).
	Origin *struct {
		CustomFields []domain.OriginCustomField `json:"custom_fields"`
	} `json:"origin"`
}

type restDelivery struct {
	// Simulated: the workspace is a sandbox, so the message is recorded as sent and reached nobody.
	Simulated bool    `json:"simulated"`
	Status    string  `json:"status"`
	Via       *string `json:"via"`
	ViaReason *string `json:"via_reason"`
}

type restMessage struct {
	ID            string    `json:"id"`
	Kind          string    `json:"kind"`
	Body          string    `json:"body"`
	AuthorAgentID *string   `json:"author_agent_id"`
	AuthorName    *string   `json:"author_name"`
	CreatedAt     time.Time `json:"created_at"`
	ReplyNumber   *int      `json:"reply_number"`
	// NoticeKind names a message the channel sent by itself (a received or status notice).
	NoticeKind *string `json:"notice_kind"`
	// Mentions are the teammates a note asks.
	Mentions   []restNoteMention `json:"mentions"`
	AgentToken *struct {
		Label     string `json:"label"`
		AgentName string `json:"agent_name"`
	} `json:"agent_token"`
	// Origin is set on a message imported from another helpdesk; Kind is how that system classified it.
	Origin *struct {
		Kind string `json:"kind"`
	} `json:"origin"`
	Delivery *restDelivery `json:"delivery"`
	CC       []string      `json:"cc"`
	Email    *struct {
		From string `json:"from"`
	} `json:"email"`
	Attachments []struct {
		ID       string `json:"id"`
		Filename string `json:"filename"`
		Size     int64  `json:"size"`
	} `json:"attachments"`
}

type restContactDetail struct {
	restContact
	ConversationCount int                `json:"conversation_count"`
	Merges            []restContactMerge `json:"merges"`
}

type restTimeEntry struct {
	ID         string     `json:"id"`
	AgentID    *string    `json:"agent_id"`
	AgentName  string     `json:"agent_name"`
	Minutes    int        `json:"minutes"`
	Note       string     `json:"note"`
	Billable   bool       `json:"billable"`
	ExecutedAt time.Time  `json:"executed_at"`
	UpdatedAt  *time.Time `json:"updated_at"`
	TokenLabel *string    `json:"token_label"`
	Imported   bool       `json:"imported"`
	Editable   bool       `json:"editable"`
}

type restActivityItem struct {
	ID          string     `json:"id"`
	Subject     string     `json:"subject"`
	ContactName string     `json:"contact_name"`
	AssigneeID  *string    `json:"assignee_id"`
	CreatedAt   time.Time  `json:"created_at"`
	AssignedAt  time.Time  `json:"assigned_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	IncomingAt  *time.Time `json:"incoming_at"`
}

type restActivity struct {
	Now              time.Time          `json:"now"`
	NewConversations []restActivityItem `json:"new_conversations"`
	AssignedToMe     []restActivityItem `json:"assigned_to_me"`
	Updated          []restActivityItem `json:"updated"`
	Viewing          []struct {
		ConversationID string       `json:"conversation_id"`
		Viewers        []restViewer `json:"viewers"`
	} `json:"viewing"`
}

type restNoteMention struct {
	AgentID string     `json:"agent_id"`
	Name    string     `json:"name"`
	ByEmail bool       `json:"by_email"`
	ReadAt  *time.Time `json:"read_at"`
}
