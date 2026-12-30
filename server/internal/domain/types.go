package domain

import (
	"encoding/json"
	"errors"
	"time"
)

type Workspace struct {
	ID       string `json:"id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
	// Sandbox is true for the sandbox of another workspace, where replies look sent and reach nobody.
	Sandbox bool `json:"sandbox"`
}

type Agent struct {
	ID               string    `json:"id"`
	Email            string    `json:"email"`
	FirstName        string    `json:"first_name"`
	LastName         string    `json:"last_name"`
	DisplayName      string    `json:"display_name"`
	Roles            []RoleRef `json:"roles"`
	TimezoneOverride *string   `json:"timezone_override"`
	// SetupGuideHidden is read with the session; GET /auth/me returns it beside the agent.
	SetupGuideHidden bool `json:"-"`
	// NameAsked is read with the session: the person answered the web app's question for a name, with one
	// or with Not now. GET /auth/me returns ask_name from it.
	NameAsked bool `json:"-"`
	// TrialEmailsOff is read with the session; GET /auth/me returns its opposite as trial_emails (#242).
	TrialEmailsOff bool `json:"-"`
	// KBListColumns is the agent's stored choice of knowledge base list columns, nil before they chose;
	// GET /auth/me returns what they see (EffectiveKBListColumns).
	KBListColumns []string `json:"-"`
	// KBEditor is the article editor the agent chose, "visual" or "markdown"; nil until they choose.
	KBEditor *string `json:"-"`
	// PublicName is the name customers see on the help center articles the agent wrote; nil shows the
	// display name (HelpCenter.ShowAuthor). It never holds "@".
	PublicName *string `json:"public_name"`
}

// Session is a sign-in. Token is what an agent token was given, nil for a person's session; Role is
// the one role a person's session is limited to, if any.
type Session struct {
	ID         string      `json:"id"`
	AgentID    string      `json:"agent_id"`
	AgentEmail string      `json:"agent_email"`
	AgentName  string      `json:"agent_name"`
	Label      string      `json:"label"`
	Token      *TokenGrant `json:"token"`
	Role       *RoleRef    `json:"role"`
	// Permissions is what an agent token was given (Token.Permissions); empty for a person's session.
	Permissions []string `json:"permissions"`
	// Current marks the session that made the request; it is not stored.
	Current    bool       `json:"current"`
	CreatedAt  time.Time  `json:"created_at"`
	LastSeenAt time.Time  `json:"last_seen_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
	// App is the AI app an OAuth grant connected; nil for a person's session and an API token.
	App *ConnectedApp `json:"app"`
}

// ConnectedApp is what Settings shows of an AI app connected with OAuth, one per sign-in (device).
type ConnectedApp struct {
	ClientID    string    `json:"client_id"`
	UserAgent   string    `json:"user_agent"`
	ConnectedAt time.Time `json:"connected_at"`
	// NeedsReconnecting: the grant was disconnected, revoked or expired; the app must sign in again.
	NeedsReconnecting bool `json:"needs_reconnecting"`
}

type Invite struct {
	ID             string     `json:"id"`
	Email          string     `json:"email"`
	Roles          []RoleRef  `json:"roles"`
	CreatedByEmail string     `json:"created_by_email"`
	CreatedAt      time.Time  `json:"created_at"`
	ExpiresAt      time.Time  `json:"expires_at"`
	UsedAt         *time.Time `json:"used_at"`
	RevokedAt      *time.Time `json:"revoked_at"`
	// State is one of the InviteState values: what the server knows of the invite and its email.
	State string `json:"state"`
	// SentAt is when the mail relay last took an email of the invite; OpenedAt when a person first opened
	// its page.
	SentAt   *time.Time `json:"sent_at"`
	OpenedAt *time.Time `json:"opened_at"`
	// SendError is why the latest email did not go: "refused" or "gave_up".
	SendError *string `json:"send_error"`
}

// The states of an invite, in the order they take precedence.
const (
	InviteStateRevoked  = "revoked"
	InviteStateJoined   = "joined"
	InviteStateExpired  = "expired"
	InviteStateOpened   = "opened"
	InviteStateSending  = "sending"
	InviteStateSent     = "sent"
	InviteStateNotSent  = "not_sent"
	InviteStateLinkMade = "link_made"
)

type Contact struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Email is nil for a customer known only on a channel (Identities).
	Email        *string `json:"email"`
	Organization *string `json:"organization"`
	// MergedIntoID is the contact this one was merged into; its conversations and new mail are there.
	MergedIntoID *string   `json:"merged_into_id"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	// Identities are who the customer is on channels that know them by something other than email.
	Identities []ContactIdentity `json:"identities"`
}

// ContactIdentity is who a contact is on one channel.
type ContactIdentity struct {
	ChannelID   string  `json:"channel_id"`
	Kind        string  `json:"kind"`
	Value       string  `json:"value"`
	DisplayName *string `json:"display_name"`
}

// EmailOf is the contact's email, or "" when it has none.
func (c Contact) EmailOf() string {
	if c.Email == nil {
		return ""
	}
	return *c.Email
}

type ContactDetail struct {
	Contact
	// ConversationCount counts the contact's history, which is read a page at a time from the
	// conversation list (an unpaged list cost one query per conversation).
	ConversationCount int      `json:"conversation_count"`
	MergedInto        *Contact `json:"merged_into"`
	// Merges are the contacts merged into this one and not undone, newest first.
	Merges []ContactMerge `json:"merges"`
}

// ContactMerge records one duplicate merged into a contact and exactly which conversations moved.
type ContactMerge struct {
	ID              string   `json:"id"`
	ContactID       string   `json:"contact_id"`
	MergedContact   Contact  `json:"merged_contact"`
	ConversationIDs []string `json:"conversation_ids"`
	MergedByAgentID *string  `json:"merged_by_agent_id"`
	// MergedByChannel is the channel that merged by itself (a help chat visitor gave an address another
	// contact has); nil for a person's merge.
	MergedByChannel *ChannelName `json:"merged_by_channel"`
	MergedAt        time.Time    `json:"merged_at"`
	UndoneAt        *time.Time   `json:"undone_at"`
}

// ContactMergeError refuses a merge, or a new conversation, that the merge rules do not allow; the
// text says which rule.
type ContactMergeError struct{ Reason string }

func (e *ContactMergeError) Error() string { return e.Reason }

// ContactExistsError refuses a new contact whose address is already a contact of the workspace. Use is
// the contact to work with: the one that address belongs to, or the one it was merged into.
type ContactExistsError struct{ Use Contact }

func (e *ContactExistsError) Error() string {
	return e.Use.Name + " (" + e.Use.EmailOf() + ") is already a customer with this address. Find them by name or email instead."
}

// ErrMergeUndone means the merge was undone already.
var ErrMergeUndone = errors.New("this merge was undone already")

// ErrEmailChannelMissing means a new conversation would be stored but never emailed.
var ErrEmailChannelMissing = errors.New("connect the email channel in Settings before starting a conversation by email")

type Tag struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
	// ConversationCount is set only when the list was asked for counts (GET /api/v1/tags?counts=true).
	ConversationCount *int `json:"conversation_count,omitempty"`
}

// ErrTagNameTaken means another tag of the workspace already has the name a rename asked for.
var ErrTagNameTaken = errors.New("another tag has this name")

type Conversation struct {
	ID        string `json:"id"`
	ContactID string `json:"contact_id"`
	// ContactName saves the reply box a second request for the customer's name.
	ContactName string `json:"contact_name"`
	// ContactOrganization is its customer's organization, the name the organization filter matches.
	ContactOrganization *string `json:"contact_organization"`
	Subject             string  `json:"subject"`
	Status              string  `json:"status"`
	Priority            string  `json:"priority"`
	AssigneeID          *string `json:"assignee_id"`
	Tags                []Tag   `json:"tags"`
	// Group is the group it is in (#442), nil for none.
	Group *ConversationGroup `json:"group"`
	// Channel is how the conversation started: one of the Channel* values.
	Channel string `json:"channel"`
	// ChannelID is the channel it came through; nil for one that came through none.
	ChannelID *string `json:"-"`
	// ReplyChannelID is the channel its replies were pinned to when its own channel cannot send them.
	ReplyChannelID *string `json:"-"`
	// ChannelRef is its channel and the one its replies leave through, nil when there is neither.
	ChannelRef *ChannelRef         `json:"channel_ref"`
	Origin     *ConversationOrigin `json:"origin"`
	// HelpCenter is the help center it came in through (its web form's or help chat's when it opened);
	// nil for one that came through none.
	HelpCenter *ConversationHelpCenter `json:"help_center"`
	CreatedAt  time.Time               `json:"created_at"`
	UpdatedAt  time.Time               `json:"updated_at"`
	// LatestReplyNumber is the number of the newest reply (0 before the first): a reply sent with an
	// older seen_reply_number is refused with ReplyConflictError.
	LatestReplyNumber int `json:"latest_reply_number"`
	// Number is its number in NumberSeries; DisplayRef the code customers see and type back ("#12").
	Number       int64  `json:"number"`
	NumberSeries string `json:"number_series"`
	DisplayRef   string `json:"display_ref"`
	// SLA is its response clocks; nil while the workspace's targets are off or none applies to it.
	SLA *ConversationSLA `json:"sla"`
	// LastStatusChange is the newest change of its status and who made it; nil when it never changed.
	LastStatusChange *StatusChangeView `json:"last_status_change"`
	// StatusNotices are the statuses that, set by the team now, would tell its customer (its chat channel
	// has words for them); read with one conversation only.
	StatusNotices []string `json:"status_notices,omitempty"`
	// RatingOn are the statuses of StatusNotices that would ask its customer for a rating by email (#120).
	RatingOn []string `json:"rating_on,omitempty"`
	// SyncedFrom is "freshdesk" while an import kept in sync with Freshdesk holds it and the team has not
	// switched (#98): replies to the customer are refused. Read with one conversation only.
	SyncedFrom *string `json:"synced_from,omitempty"`
	// ChatNotices are the statuses of StatusNotices its chat channel tells.
	ChatNotices []string `json:"chat_notices,omitempty"`
	// ArrivalRules are the arrival rules that ran as it opened; read with one conversation only.
	ArrivalRules []ArrivalRuleRun `json:"arrival_rules,omitempty"`
	// TimeRules are the rules after a wait that ran on it; read with one conversation only.
	TimeRules []ArrivalRuleRun `json:"time_rules,omitempty"`
	// MayTellCustomer says a status the team sets may tell its customer: its chat channel is live and has
	// words for a status other than this one (StatusNotices names which, on the detail).
	MayTellCustomer bool `json:"may_tell_customer"`
	// Satisfaction is its newest rating request and the customer's answer (#120); nil when none was asked.
	Satisfaction *Satisfaction `json:"satisfaction"`
	// ChatChannelID is the channel of the chat it is in (its newest linked item's), read with it.
	ChatChannelID *string `json:"-"`
	// LatestCustomerMessage is what its customer wrote last, one line of it; read with the conversation
	// list only (an inbox row shows it), nil there when the customer never wrote.
	LatestCustomerMessage *CustomerMessageExcerpt `json:"latest_customer_message,omitempty"`
}

// ConversationHelpCenter names the help center a conversation came in through.
type ConversationHelpCenter struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Handle  string `json:"handle"`
	Primary bool   `json:"primary"`
}

// CustomerMessageExcerpt is the start of a customer's message on one line, and when it arrived.
type CustomerMessageExcerpt struct {
	Excerpt   string    `json:"excerpt"`
	CreatedAt time.Time `json:"created_at"`
}

// ConversationSLA is a conversation's response clocks and the most pressing of their states: overdue,
// due_soon, ok (running), paused, stopped or met.
type ConversationSLA struct {
	State         string        `json:"state"`
	FirstResponse *SLAClockView `json:"first_response"`
	Resolution    *SLAClockView `json:"resolution"`
	// Alerts are the reminder and overdue emails its clocks sent, oldest first.
	Alerts []SLAAlertRecord `json:"alerts"`
}

// SLAAlertRecord is one reminder or overdue email of a conversation's clock.
type SLAAlertRecord struct {
	Clock      string    `json:"clock"`
	Threshold  string    `json:"threshold"`
	DueAt      time.Time `json:"due_at"`
	Status     string    `json:"status"`
	Recipients int       `json:"recipients"`
	At         time.Time `json:"at"`
}

// SLAClockView is one clock as the API shows it, read at the time of the request.
type SLAClockView struct {
	State               string     `json:"state"`
	DueAt               *time.Time `json:"due_at"`
	WarnAt              *time.Time `json:"warn_at"`
	MetAt               *time.Time `json:"met_at"`
	BreachedAt          *time.Time `json:"breached_at"`
	DueSoon             bool       `json:"due_soon"`
	Overdue             bool       `json:"overdue"`
	BusinessMinutesLeft *int       `json:"business_minutes_left"`
}

// ChannelRef names a conversation's channel and the one its replies leave through.
type ChannelRef struct {
	ID         string             `json:"id"`
	Type       string             `json:"type"`
	Name       string             `json:"name"`
	Enabled    bool               `json:"enabled"`
	Deleted    bool               `json:"deleted"`
	RepliesVia *ChannelRepliesVia `json:"replies_via"`
}

// ChannelRepliesVia is the channel replies leave through.
type ChannelRepliesVia struct {
	ID string `json:"id"`
	// Type is the channel's type: what a client reads to know how the replies leave (email settings only
	// for an email channel).
	Type    string `json:"type"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	// InsteadOf is the channel the replies would leave from, removed, when the default stands in for it.
	InsteadOf *ChannelName `json:"instead_of"`
}

// ChannelName names a channel.
type ChannelName struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// How a conversation started (conversations.channel).
const (
	ChannelEmail   = "email"
	ChannelWebForm = "web_form"
	// ChannelHelpChat is the help center's AI chat: a conversation opens when an end user hands a chat
	// to the team.
	ChannelHelpChat = "help_chat"
	// ChannelHelpCenterRequest is a help center's Submit a request and My requests pages: a conversation
	// opens when a visitor confirms a request from the email sent to the address they typed.
	ChannelHelpCenterRequest = "help_center_request"
	// ChannelZalo is a Zalo Official Account: its one-to-one chats and the groups it is in.
	ChannelZalo = "zalo"
	// ChannelImported marks a conversation brought over from another helpdesk; Origin.Source keeps its own channel.
	ChannelImported = "imported"
	// ChannelAgent marks a conversation a team member started. An older image that does not know the column also writes it.
	ChannelAgent         = "agent"
	ChannelProblemReport = "problem_report"
	// ChannelArticleFeedback marks a conversation a reader opened with a "No" on a help center article
	// that left a line and an email address, when the workspace turns that on.
	ChannelArticleFeedback = "article_feedback"
)

// ConversationOrigins are the ways a conversation starts through no channel. With the registered
// channel types they are every value of conversations.channel (ConversationChannel in the contract).
var ConversationOrigins = []string{ChannelImported, ChannelAgent, ChannelProblemReport, ChannelArticleFeedback}

// ConversationOrigin records where an imported conversation came from.
type ConversationOrigin struct {
	System     string `json:"system"`
	ExternalID string `json:"external_id"`
	// ResponderExternalID is the source agent the ticket was assigned to, for linking them later.
	ResponderExternalID *string    `json:"responder_external_id,omitempty"`
	Type                *string    `json:"type"`
	Source              *string    `json:"source"`
	DueAt               *time.Time `json:"due_at"`
	FirstResponseDueAt  *time.Time `json:"first_response_due_at"`
	CC                  []string   `json:"cc"`
	ForwardedTo         []string   `json:"forwarded_to"`
	// Mailboxes are the addresses the conversation was sent to at the source, most trusted first: its
	// replies leave from the email channel of the first one this workspace has.
	Mailboxes []string `json:"mailboxes,omitempty"`
	// Stats is what the source reported about the ticket, read once; nil when it reported nothing.
	Stats *OriginStats `json:"stats,omitempty"`
	// CustomFields are the source's ticket field values that no conversation field holds (#443).
	CustomFields []OriginCustomField `json:"custom_fields,omitempty"`
	// Group is the group the source had it in, kept whatever happens here.
	Group *OriginGroup `json:"group,omitempty"`
}

// OriginCustomField is one value of the source's ticket fields, exactly as the source gave it.
type OriginCustomField struct {
	Name  string          `json:"name"`
	Label string          `json:"label"`
	Value json.RawMessage `json:"value"`
}

// OriginStats are a source ticket's own timestamps (Freshdesk include=stats). The results page reads
// ResolvedAt for the imported baseline.
type OriginStats struct {
	// Status is the ticket's status (mapped to Colliedesk's) when these were read: a resolve time
	// counts for the baseline only while the ticket was still resolved or closed.
	Status           string     `json:"status"`
	ResolvedAt       *time.Time `json:"resolved_at"`
	FirstRespondedAt *time.Time `json:"first_responded_at"`
	ClosedAt         *time.Time `json:"closed_at"`
}

// MessageOrigin records where an imported message came from and who it was addressed to.
type MessageOrigin struct {
	System     string `json:"system"`
	ExternalID string `json:"external_id"`
	// AuthorExternalID is the source agent who wrote the item, for linking them later; nil for a customer.
	AuthorExternalID *string  `json:"author_external_id,omitempty"`
	Kind             string   `json:"kind"`
	From             *string  `json:"from"`
	To               []string `json:"to"`
	CC               []string `json:"cc"`
	BCC              []string `json:"bcc"`
}

type TimeEntry struct {
	ID             string    `json:"id"`
	ConversationID string    `json:"conversation_id"`
	AgentID        *string   `json:"agent_id"`
	AgentName      string    `json:"agent_name"`
	Minutes        int       `json:"minutes"`
	Note           string    `json:"note"`
	Billable       bool      `json:"billable"`
	ExecutedAt     time.Time `json:"executed_at"`
	// UpdatedAt is when a person last changed it here, nil when nobody did; TokenLabel the label of the
	// agent token it was logged with.
	UpdatedAt  *time.Time `json:"updated_at"`
	TokenLabel *string    `json:"token_label"`
}

// MessageToken names the agent token a message was written with. AgentName is the display name of
// the agent the token acts as, or their email when they have none.
type MessageToken struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	AgentName string `json:"agent_name"`
}

type Message struct {
	ID             string        `json:"id"`
	ConversationID string        `json:"conversation_id"`
	AuthorAgentID  *string       `json:"author_agent_id"`
	AuthorName     *string       `json:"author_name"`
	AgentToken     *MessageToken `json:"agent_token"`
	// AgentRequestID names the agent request a person approved to send this message (a reply draft).
	AgentRequestID *string `json:"agent_request_id"`
	// AIDraftID names the AI draft a reply was written from.
	AIDraftID *string `json:"ai_draft_id"`
	// AIDraftOutcome says whether the reply was sent as the draft was written or edited.
	AIDraftOutcome *string `json:"ai_draft_outcome"`
	// AIDraftSource says who wrote that draft: ai, or written by an agent token (DraftedBy).
	AIDraftSource *string       `json:"ai_draft_source"`
	DraftedBy     *MessageToken `json:"drafted_by"`
	// AutoAnswer is set on a reply AI sent by itself (ai_draft_outcome auto_sent): whether a person is
	// asked to check it, their check, and the articles it cited.
	AutoAnswer  *MessageAutoAnswer `json:"auto_answer,omitempty"`
	Kind        string             `json:"kind"`
	Body        string             `json:"body"`
	BodyHTML    *string            `json:"body_html"`
	Origin      *MessageOrigin     `json:"origin"`
	Attachments []Attachment       `json:"attachments"`
	// CC lists the addresses an outgoing reply was copied to; empty for every other message.
	CC        []string         `json:"cc"`
	CreatedAt time.Time        `json:"created_at"`
	Delivery  *MessageDelivery `json:"delivery"`
	Email     *IncomingEmail   `json:"email"`
	// ReplyNumber numbers the replies of a conversation in the order they were stored, 1 first; nil for
	// a note or a customer message.
	ReplyNumber *int `json:"reply_number"`
	// ChannelID is the channel that carried it; ExternalID its id there ("<type>:<id>"); ChannelMeta
	// what the channel knows of it.
	ChannelID   *string         `json:"channel_id"`
	ExternalID  *string         `json:"external_id"`
	ChannelMeta json.RawMessage `json:"channel_meta"`
	// OtherContactID is the contact whose conversation a customer message was moved from, while it sits
	// in a conversation of another contact.
	OtherContactID *string `json:"other_contact_id"`
	// IntakeReplyKind is what intake said a chat customer's message added to the conversation it joined:
	// an acknowledgement kept a resolved conversation resolved.
	IntakeReplyKind *string `json:"intake_reply_kind,omitempty"`
	// NoticeKind marks a reply the channel sent by itself (received: its received notice); nil for a
	// reply of the team.
	NoticeKind *string `json:"notice_kind"`
	// Satisfaction is the rating request a message with notice_kind satisfaction_survey sent, and the
	// customer's answer; nil on every other message.
	Satisfaction *Satisfaction `json:"satisfaction,omitempty"`
	// Mentions are the teammates a private note asks, in the order they were asked; empty otherwise.
	Mentions []NoteMention `json:"mentions"`
}

// NoteMention is one teammate a private note asks: whether they get an email for it and when they read it.
type NoteMention struct {
	AgentID string     `json:"agent_id"`
	Name    string     `json:"name"`
	ByEmail bool       `json:"by_email"`
	ReadAt  *time.Time `json:"read_at"`
}

// Mention is a note that asks the person reading their Mentions list, with where it is and who asked.
type Mention struct {
	ID             string        `json:"id"`
	ConversationID string        `json:"conversation_id"`
	MessageID      string        `json:"message_id"`
	Subject        string        `json:"subject"`
	DisplayRef     string        `json:"display_ref"`
	Excerpt        string        `json:"excerpt"`
	AuthorAgentID  *string       `json:"author_agent_id"`
	AuthorName     *string       `json:"author_name"`
	AgentToken     *MessageToken `json:"agent_token"`
	CreatedAt      time.Time     `json:"created_at"`
	ReadAt         *time.Time    `json:"read_at"`
}

// ReplyConflictError refuses a reply whose sender had seen replies up to a number older than the
// conversation's latest: Newer are the replies after it, oldest first by time.
type ReplyConflictError struct {
	Latest int
	Newer  []Message
}

func (e *ReplyConflictError) Error() string {
	return "someone replied to this conversation after you started writing"
}

type Attachment struct {
	ID          string `json:"id"`
	MessageID   string `json:"message_id"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
	// Inline is true when the bytes are embedded in the message's HTML, which already shows the image.
	Inline    bool      `json:"inline"`
	CreatedAt time.Time `json:"created_at"`
}

// MessageDelivery is the email delivery state of an outgoing reply.
type MessageDelivery struct {
	Status   string `json:"status"`
	Attempts int    `json:"attempts"`
	// LastError says why in words; ReasonCode is the fixed code beside it (channel_off, no_recipient…).
	LastError  *string    `json:"last_error"`
	ReasonCode *string    `json:"reason_code"`
	SentAt     *time.Time `json:"sent_at"`
	// Retryable says a person's retry may succeed: a failed delivery that would not fail the same way again.
	Retryable bool `json:"retryable"`
	// Via is where a help chat reply went: DeliveryViaChat (the visitor's open chat) or DeliveryViaEmail
	// (ViaReason says why); nil on every other conversation.
	Via       *string `json:"via"`
	ViaReason *string `json:"via_reason"`
	// Simulated is true for a reply in a sandbox: it looks sent and reached nobody.
	Simulated bool `json:"simulated"`
}

// Where a help chat reply went (MessageDelivery.Via).
const (
	DeliveryViaChat  = "chat"
	DeliveryViaEmail = "email"
)

// Doors an inbound message can come through.
const (
	ViaPlatform  = "platform"
	ViaWorkspace = "workspace"
	// ViaGmail marks mail read from the channel's connected Gmail inbox; authentication is Gmail's own verdict.
	ViaGmail = "gmail"
	// ViaWebForm marks a message typed into the public web form: the address was never verified.
	ViaWebForm = "web_form"
	// ViaProblemReport marks a report an agent filed with "Report a problem": the sender is a signed-in agent.
	ViaProblemReport = "problem_report"
	// ViaHelpCenter marks a line a reader left under a help center article (authentication none: the address
	// was never verified), or a request sent from a help center's form and confirmed from the email sent to
	// its address (authentication pass: proven). Only the server sets it.
	ViaHelpCenter = "help_center"
)

// IncomingEmail is the envelope of a message that arrived by email.
type IncomingEmail struct {
	From           string `json:"from"`
	Authentication string `json:"authentication"`
	// SenderAligned is true when the receiving server's trusted stamp vouches for the From domain itself
	// (DMARC passed for it, or a DKIM signature of exactly that domain). AI sends by itself only to such
	// mail (#281 Q3); mail stored before it was kept has none, and is never answered by AI.
	SenderAligned bool `json:"sender_aligned,omitempty"`
	// CC are the other addresses on the Cc line, without our own; mail stored before they were kept has none.
	CC []string `json:"cc,omitempty"`
	// Via is how the message arrived: ViaPlatform, ViaWorkspace, ViaGmail or ViaWebForm. Mail stored before this field
	// existed has none.
	Via string `json:"via,omitempty"`
	// SubmittedAt is when a visitor sent a help center's request form (via help_center, authentication pass):
	// the message is dated when they confirmed it.
	SubmittedAt *time.Time        `json:"submitted_at,omitempty"`
	Attachments []EmailAttachment `json:"attachments"`
	// OriginalAttachmentID is the stored, gzip-compressed raw message (an attachment of this message).
	OriginalAttachmentID *string `json:"original_attachment_id"`
}

// EmailAttachment names an attachment seen in an inbound message; stored bytes are in Message.Attachments.
type EmailAttachment struct {
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
}

type EmailChannel struct {
	// ChannelID is the channel these settings belong to.
	ChannelID string `json:"channel_id"`
	// HostedLocal is the local part of the channel's forwarding address on the hosted cloud.
	HostedLocal    string `json:"-"`
	SupportAddress string `json:"support_address"`
	// SenderName is the name customers see in the From line of every reply the channel sends.
	SenderName       string     `json:"sender_name"`
	SecretSet        bool       `json:"secret_set"`
	SecretRotatedAt  *time.Time `json:"secret_rotated_at"`
	Domain           string     `json:"domain"`
	DomainVerifiedAt *time.Time `json:"domain_verified_at"`
	DNSRecordName    string     `json:"dns_record_name"`
	DNSRecordValue   string     `json:"dns_record_value"`
	// DNSRecords are the records the email provider lists for the domain; empty when verification is by TXT
	// record or the provider has not created the domain yet.
	DNSRecords []DNSRecord `json:"dns_records"`
	// DNSRecordsExpiredAt is set when the provider domain stayed unverified too long and was released; verifying again clears it.
	DNSRecordsExpiredAt *time.Time `json:"dns_records_expired_at"`
	// ProviderDomainID is the provider's id for the domain; it never leaves the server.
	ProviderDomainID string    `json:"-"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// ForwardingCheck is the latest "Check forwarding" message of an email channel: when it left for the support
// address, and when the first mail after it came through the mailbox: the check itself or a customer's (nil while
// none did).
type ForwardingCheck struct {
	SentAt, ArrivedAt *time.Time
}

// DNSRecord is one record the email provider asks the workspace to publish, with its last reported status.
type DNSRecord struct {
	Record   string `json:"record"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Value    string `json:"value"`
	Priority *int   `json:"priority"`
	Status   string `json:"status"`
}

// WebForm is the workspace's public website form channel. Off until an admin turns it on.
type WebForm struct {
	// ChannelID is the form's channel; empty for a workspace that never set one up.
	ChannelID string `json:"channel_id,omitempty"`
	Enabled   bool   `json:"enabled"`
	// AllowedOrigins are the exact origins (scheme://host[:port]) whose pages may call the form.
	AllowedOrigins []string `json:"allowed_origins"`
	// SubmitPath is the path a website posts to; the host is the instance's own.
	SubmitPath string `json:"submit_path"`
	// LegacySlug marks the form the workspace's older address /api/v1/public/forms/<slug> posts to.
	LegacySlug bool `json:"legacy_slug"`
	// RequestSuggestions: the form's page may ask for articles that answer what a visitor writes (on by default).
	RequestSuggestions bool `json:"request_suggestions"`
}

func UTC(value time.Time) time.Time { return value.UTC() }

func UTCOptional(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	normalized := value.UTC()
	return &normalized
}

// MarshalJSON writes the origin as the contract has it whatever the row held: an import that recorded
// none of its lists (a bundle, an older row) reads with empty lists, never null.
func (o ConversationOrigin) MarshalJSON() ([]byte, error) {
	type plain ConversationOrigin
	if o.CC == nil {
		o.CC = []string{}
	}
	if o.ForwardedTo == nil {
		o.ForwardedTo = []string{}
	}
	return json.Marshal(plain(o))
}

// MarshalJSON writes the origin as the contract has it: lists are never null, and an item the source did
// not classify is "other".
func (o MessageOrigin) MarshalJSON() ([]byte, error) {
	type plain MessageOrigin
	for _, list := range []*[]string{&o.To, &o.CC, &o.BCC} {
		if *list == nil {
			*list = []string{}
		}
	}
	if o.Kind == "" {
		o.Kind = "other"
	}
	return json.Marshal(plain(o))
}

// StatusChangeView is one change of a conversation's status: to what, when, and by whom (agent: a team
// member; token: an AI agent's token; customer: the customer writing again; command: a customer's reopen
// command; auto_close: the channel closing it by itself; import: an import). Name is the team member's or
// the token's.
type StatusChangeView struct {
	To   string    `json:"to"`
	At   time.Time `json:"at"`
	By   string    `json:"by"`
	Name *string   `json:"name,omitempty"`
}

// MessageAutoAnswer is what the timeline says of a reply AI sent by itself (#281): Check is needed (a
// person is asked to check it) or not_needed (not picked; it can be checked anyway); Verdict is the
// person's check, right or wrong, nil until someone checks it.
type MessageAutoAnswer struct {
	DraftID       string                     `json:"draft_id"`
	Check         string                     `json:"check"`
	Verdict       *string                    `json:"verdict"`
	CheckedByName *string                    `json:"checked_by_name"`
	CheckedAt     *time.Time                 `json:"checked_at"`
	Articles      []MessageAutoAnswerArticle `json:"articles"`
	// Feedback is the customer's answer (helped or didnt), nil until they pressed one; FeedbackChangedFrom is
	// helped when they first said it helped, then that it did not; FeedbackUnassigned says "It didn't" took
	// the conversation from its assignee. Resolution is how AI's answer was confirmed (helped, silent).
	Feedback            *string    `json:"feedback"`
	FeedbackAt          *time.Time `json:"feedback_at"`
	FeedbackChangedFrom *string    `json:"feedback_changed_from"`
	FeedbackUnassigned  bool       `json:"feedback_unassigned"`
	Resolution          *string    `json:"resolution"`
	ResolvedAt          *time.Time `json:"resolved_at"`
}

// MessageAutoAnswerArticle is an article a reply AI sent cited, by its title.
type MessageAutoAnswerArticle struct {
	ID     string `json:"id"`
	Number int64  `json:"number"`
	Title  string `json:"title"`
}

// Satisfaction is one rating request of a conversation and the customer's answer (#120,
// docs/user/satisfaction.md). State is scheduled, sent, rated or cancelled.
type Satisfaction struct {
	ID           string             `json:"id"`
	State        string             `json:"state"`
	Rating       *string            `json:"rating"`
	Comment      *string            `json:"comment"`
	Changed      bool               `json:"changed"`
	CreatedAt    time.Time          `json:"created_at"`
	DueAt        time.Time          `json:"due_at"`
	SentAt       *time.Time         `json:"sent_at"`
	RatedAt      *time.Time         `json:"rated_at"`
	ExpiresAt    *time.Time         `json:"expires_at"`
	CancelReason *string            `json:"cancel_reason"`
	CancelledAt  *time.Time         `json:"cancelled_at"`
	Agent        *SatisfactionAgent `json:"agent"`
	MessageID    *string            `json:"message_id"`
}

// SatisfactionAgent is the team member a rating counts for: the assignee when the conversation was resolved.
type SatisfactionAgent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SatisfactionSettings says whether a workspace asks for ratings and whether a request can go out now.
type SatisfactionSettings struct {
	Enabled       bool    `json:"enabled"`
	Sends         bool    `json:"sends"`
	BlockedReason *string `json:"blocked_reason"`
	DelayMinutes  int     `json:"delay_minutes"`
	LinkDays      int     `json:"link_days"`
	RepeatDays    int     `json:"repeat_days"`
	// Cancelled is, in the answer of turning ratings off, how many waiting requests it cancelled.
	Cancelled *int `json:"cancelled,omitempty"`
}
