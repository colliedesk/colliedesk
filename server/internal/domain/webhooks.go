package domain

import (
	"errors"
	"time"
)

// The events a webhook can ask for, and the type of the test a person sends from its page.
const (
	WebhookConversationCreated = "conversation.created"
	WebhookConversationAssign  = "conversation.assigned"
	WebhookStatusChanged       = "conversation.status_changed"
	WebhookCustomerReplied     = "conversation.customer_replied"
	WebhookTest                = "webhook.test"
)

// WebhookEvents are the events a webhook can ask for.
var WebhookEvents = []string{WebhookConversationCreated, WebhookConversationAssign, WebhookStatusChanged, WebhookCustomerReplied}

// Why a webhook is off.
const (
	WebhookOffPerson  = "person"
	WebhookOffFailing = "failing"
	WebhookOffGone    = "gone"
	// WebhookOffRestored: restore-workspace.sh brought the workspace back from a backup.
	WebhookOffRestored = "restored"
)

// The states of a delivery and why one failed or was never sent.
const (
	WebhookQueued  = "queued"
	WebhookSent    = "sent"
	WebhookFailed  = "failed"
	WebhookNotSent = "not_sent"

	WebhookExhausted       = "exhausted"
	WebhookGone            = "gone"
	WebhookTurnedOff       = "turned_off"
	WebhookWorkspaceLocked = "workspace_locked"
	WebhookExpired         = "expired"
	WebhookRestored        = "restored"
)

// MaxWebhooks is how many webhooks a workspace may have.
const MaxWebhooks = 10

var (
	ErrWebhookNotFound = errors.New("no webhook with that id")
	ErrWebhookLimit    = errors.New("the workspace has the most webhooks it may have")
	ErrWebhookChanged  = errors.New("the webhook changed after it was read")
	ErrWebhookOff      = errors.New("the webhook is off")
)

// Webhook is an address of another system that is told about conversations.
type Webhook struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	URL            string     `json:"url"`
	Events         []string   `json:"events"`
	IncludeMessage bool       `json:"include_message"`
	Enabled        bool       `json:"enabled"`
	OffReason      *string    `json:"off_reason"`
	OffAt          *time.Time `json:"off_at"`
	LastSuccessAt  *time.Time `json:"last_success_at"`
	FailingSince   *time.Time `json:"failing_since"`
	Waiting        int        `json:"waiting"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// WebhookAttempt is one try of a delivery: the status the address answered, or what went wrong.
type WebhookAttempt struct {
	At    time.Time `json:"at"`
	Code  *int      `json:"code"`
	Error *string   `json:"error"`
	MS    int       `json:"ms"`
}

// WebhookConversationRef names the conversation a delivery is about.
type WebhookConversationRef struct {
	ID  string `json:"id"`
	Ref string `json:"ref"`
}

// WebhookDelivery is one event for one webhook, as its log shows it.
type WebhookDelivery struct {
	ID            string                  `json:"id"`
	EventID       string                  `json:"event_id"`
	Type          string                  `json:"type"`
	Conversation  *WebhookConversationRef `json:"conversation"`
	Status        string                  `json:"status"`
	Reason        *string                 `json:"reason"`
	Attempts      int                     `json:"attempts"`
	Log           []WebhookAttempt        `json:"log"`
	NextAttemptAt *time.Time              `json:"next_attempt_at"`
	Body          *string                 `json:"body"`
	CreatedAt     time.Time               `json:"created_at"`
}

// WebhookEvent is the body of a delivery, version 1. It is public (docs/user/webhooks.md): fields are
// only ever added.
type WebhookEvent struct {
	ID        string           `json:"id"`
	Type      string           `json:"type"`
	Version   int              `json:"version"`
	CreatedAt time.Time        `json:"created_at"`
	Workspace WebhookWorkspace `json:"workspace"`
	Data      WebhookData      `json:"data"`
}

type WebhookWorkspace struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type WebhookData struct {
	Conversation WebhookConversation `json:"conversation"`
	Changes      *WebhookChanges     `json:"changes,omitempty"`
	Message      *WebhookMessage     `json:"message,omitempty"`
}

type WebhookConversation struct {
	ID        string         `json:"id"`
	Ref       string         `json:"ref"`
	Subject   string         `json:"subject"`
	Status    string         `json:"status"`
	Priority  string         `json:"priority"`
	Channel   string         `json:"channel"`
	Tags      []string       `json:"tags"`
	Assignee  *WebhookMember `json:"assignee"`
	Group     *WebhookGroup  `json:"group"`
	Contact   WebhookContact `json:"contact"`
	URL       string         `json:"url"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// WebhookGroup is the group of a conversation, archived or not.
type WebhookGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// WebhookMember is the assignee of a conversation.
type WebhookMember struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type WebhookContact struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Email        *string `json:"email"`
	Organization *string `json:"organization"`
}

// WebhookPerson names someone on the team in changes.
type WebhookPerson struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// WebhookChanges says what changed: the assignee on conversation.assigned, the status on
// conversation.status_changed.
type WebhookChanges struct {
	Assignee *WebhookAssigneeChange `json:"assignee,omitempty"`
	Status   *WebhookStatusChange   `json:"status,omitempty"`
}

type WebhookAssigneeChange struct {
	From *WebhookPerson `json:"from"`
	To   *WebhookPerson `json:"to"`
}

type WebhookStatusChange struct {
	From string `json:"from"`
	To   string `json:"to"`
	By   string `json:"by"`
}

// WebhookMessage is the customer's reply; Body and Truncated only for a webhook that includes what the
// customer wrote.
type WebhookMessage struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Body      *string   `json:"body,omitempty"`
	Truncated *bool     `json:"truncated,omitempty"`
}
