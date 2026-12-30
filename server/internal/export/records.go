// Package export writes a whole workspace as one open, documented ZIP archive (see
// docs/user/export.md). Records are streamed one at a time so memory does not grow with the
// size of the workspace.
package export

import (
	"encoding/json"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// Agent is a person who signs in. Credentials, sessions and pairing links are never exported.
// Role is a set of permissions people hold. Permissions is null for the built-in Admin role, which holds
// every permission (also ones a later release adds); System is admin or agent for the two built-in roles.
// A deleted role stays, with deleted_at, because tokens and invites of the past name it.
type Role struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	System      *string    `json:"system"`
	Permissions []string   `json:"permissions"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	DeletedAt   *time.Time `json:"deleted_at"`
}

// AgentRole is one role a person holds.
type AgentRole struct {
	AgentID          string    `json:"agent_id"`
	RoleID           string    `json:"role_id"`
	GrantedByAgentID *string   `json:"granted_by_agent_id"`
	GrantedAt        time.Time `json:"granted_at"`
}

type Agent struct {
	ID               string    `json:"id"`
	Email            string    `json:"email"`
	FirstName        string    `json:"first_name"`
	LastName         string    `json:"last_name"`
	DisplayName      string    `json:"display_name"`
	Role             string    `json:"role"`
	TimezoneOverride *string   `json:"timezone_override"`
	CreatedAt        time.Time `json:"created_at"`
	// SLAAlertEmail is whether the agent gets the response-target reminder and overdue emails.
	SLAAlertEmail bool `json:"sla_alert_email"`
	// ResultsEmail is whether the agent gets the weekly results email.
	ResultsEmail bool `json:"results_email"`
	// DeactivatedAt is null for an active agent. A deactivated agent stays in the archive because
	// conversations and messages still name it.
	DeactivatedAt *time.Time `json:"deactivated_at"`
	// PublicName is the name customers see on the help center articles the agent wrote (null: the
	// display name).
	PublicName *string `json:"public_name"`
}

type Contact struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Email is null for a customer known only on a channel (identities).
	Email        *string `json:"email"`
	Organization *string `json:"organization"`
	// MergedIntoID is the contact this one was merged into; its conversations are there.
	MergedIntoID *string `json:"merged_into_id"`
	// SpamSince is when the customer was marked as spam: their later mail is filed in Spam. Null otherwise.
	SpamSince *time.Time `json:"spam_since"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	// Identities are who the customer is on a channel (channel_id, kind, value, display_name).
	Identities []domain.ContactIdentity `json:"identities"`
}

// Channel is one channel of the workspace, removed ones included. Its secrets are never exported.
type Channel struct {
	ID              string          `json:"id"`
	Type            string          `json:"type"`
	Name            string          `json:"name"`
	Enabled         bool            `json:"enabled"`
	Settings        json.RawMessage `json:"settings"`
	Config          any             `json:"config"`
	ExternalAccount *string         `json:"external_account"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
	DisabledAt      *time.Time      `json:"disabled_at"`
	DeletedAt       *time.Time      `json:"deleted_at"`
	// IsDefault marks its type's default channel.
	IsDefault bool `json:"is_default"`
	// ProcessingPausedAt is when its processing was paused; null while it runs.
	ProcessingPausedAt *time.Time `json:"processing_paused_at"`
	// AutoCloseSince is when auto-close was turned on: only conversations resolved after it close by
	// themselves. Null while it is off.
	AutoCloseSince *time.Time `json:"auto_close_since"`
	// HelpCenterID is the help center a help chat or web form serves; null is the primary (and every
	// other type).
	HelpCenterID *string `json:"help_center_id"`
}

// ChannelAILevel is the level a channel sets for an AI feature on one of its scopes (” is the
// whole channel), with intake's options there.
type ChannelAILevel struct {
	ChannelID string          `json:"channel_id"`
	Scope     string          `json:"scope"`
	Slot      string          `json:"slot"`
	Level     string          `json:"level"`
	Options   json.RawMessage `json:"options"`
	UpdatedBy *string         `json:"updated_by"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// AISourceConsent is an admin's consent that intake may send a kind of context (images,
// contact_profile, external:<name>) besides the conversation's text.
type AISourceConsent struct {
	SourceClass string    `json:"source_class"`
	ConsentedBy *string   `json:"consented_by"`
	ConsentedAt time.Time `json:"consented_at"`
}

// IntakeGathering is what a customer said in one go on a chat scope that collects messages, and how it
// was decided: by the rules, AI or a person, or waiting in the queue.
type IntakeGathering struct {
	ID                string     `json:"id"`
	ChannelID         string     `json:"channel_id"`
	Scope             string     `json:"scope"`
	LaneKey           string     `json:"lane_key"`
	ThreadID          *string    `json:"thread_id"`
	ContactID         *string    `json:"contact_id"`
	State             string     `json:"state"`
	ReviewReason      *string    `json:"review_reason"`
	RulesAction       string     `json:"rules_action"`
	RulesBasis        string     `json:"rules_basis"`
	RulesRule         string     `json:"rules_rule"`
	RulesTarget       *string    `json:"rules_target"`
	ConversationID    *string    `json:"conversation_id"`
	DecidedBy         *string    `json:"decided_by"`
	DecidedAt         *time.Time `json:"decided_at"`
	DecidedByAgentID  *string    `json:"decided_by_agent_id"`
	DecidedByTokenID  *string    `json:"decided_by_token_id"`
	Fallback          bool       `json:"fallback"`
	IgnoreReason      *string    `json:"ignore_reason"`
	OpenedAt          time.Time  `json:"opened_at"`
	ClosedAt          time.Time  `json:"closed_at"`
	DecideBy          *time.Time `json:"decide_by"`
	RequeuedAt        *time.Time `json:"requeued_at"`
	RequeuedByAgentID *string    `json:"requeued_by_agent_id"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// MessageMove is one move of customer messages between conversations, or back to a chat's intake queue,
// with its undo.
type MessageMove struct {
	ID                  string          `json:"id"`
	MessageIDs          []string        `json:"message_ids"`
	FromConversationID  string          `json:"from_conversation_id"`
	ToConversationID    *string         `json:"to_conversation_id"`
	CreatedConversation bool            `json:"created_conversation"`
	ClosedSource        bool            `json:"closed_source"`
	SourceStatusBefore  *string         `json:"source_status_before"`
	TargetStatusBefore  *string         `json:"target_status_before"`
	ThreadKeysMoved     json.RawMessage `json:"thread_keys_moved"`
	GatheringID         *string         `json:"gathering_id"`
	DecisionID          *string         `json:"decision_id"`
	MovedByAgentID      *string         `json:"moved_by_agent_id"`
	MovedByTokenID      *string         `json:"moved_by_token_id"`
	MovedAt             time.Time       `json:"moved_at"`
	UndoneAt            *time.Time      `json:"undone_at"`
	UndoneByAgentID     *string         `json:"undone_by_agent_id"`
	UndoneByTokenID     *string         `json:"undone_by_token_id"`
}

// AIBacktest is one AI backtest with its rows: each replayed conversation's draft, grade and cited
// sources. A row's draft text is null 90 days after the run ended; the agent's reply is the message
// reply_message_id names, in conversations.ndjson.
type AIBacktest struct {
	ID                 string     `json:"id"`
	State              string     `json:"state"`
	ErrorCode          *string    `json:"error_code"`
	Trigger            string     `json:"trigger"`
	Knowledge          string     `json:"knowledge"`
	RequestedSize      int        `json:"requested_size"`
	SampleSize         int        `json:"sample_size"`
	Considered         int        `json:"considered"`
	Eligible           int        `json:"eligible"`
	KBEditedAfter      int        `json:"kb_edited_after"`
	DraftSource        string     `json:"draft_source"`
	DraftProviderID    *string    `json:"draft_provider_id"`
	DraftProviderLabel string     `json:"draft_provider_label"`
	DraftModel         string     `json:"draft_model"`
	DraftEffort        string     `json:"draft_effort"`
	JudgeSource        string     `json:"judge_source"`
	JudgeProviderID    *string    `json:"judge_provider_id"`
	JudgeProviderLabel string     `json:"judge_provider_label"`
	JudgeModel         string     `json:"judge_model"`
	GraderVersion      string     `json:"grader_version"`
	EstimateMicroUSD   *int64     `json:"estimate_micro_usd"`
	CostMicroUSD       *int64     `json:"cost_micro_usd"`
	RequestedByAgentID *string    `json:"requested_by_agent_id"`
	RequestedByTokenID *string    `json:"requested_by_token_id"`
	CancelledByAgentID *string    `json:"cancelled_by_agent_id"`
	CreatedAt          time.Time  `json:"created_at"`
	StartedAt          *time.Time `json:"started_at"`
	FinishedAt         *time.Time `json:"finished_at"`
	EmailSentAt        *time.Time `json:"email_sent_at"`
	// A comparison: the runs of one GroupID drafted the same conversations, in GroupPosition order.
	// SampleOfRunID: the earlier run a run again replayed; SortingRunID: the run whose sorting it shows.
	GroupID       string  `json:"group_id"`
	GroupPosition int     `json:"group_position"`
	SampleOfRunID *string `json:"sample_of_run_id"`
	// Procedures are those the run used, [{id, version, name}] (#825).
	Procedures json.RawMessage `json:"procedures"`
	// ProcedureSourcesLeftOut counts the conversations a trial left out as a procedure was written from them.
	ProcedureSourcesLeftOut int `json:"procedure_sources_left_out"`
	// Purpose: backtest, auto_answer_gate for a check of the workspace for auto-answer (#281), or
	// procedures for a trial of procedures.
	Purpose      string  `json:"purpose"`
	SortingRunID *string `json:"sorting_run_id"`
	// The sorting pass: SortSize conversations sorted (null: a run without one), of SortConsidered; those
	// the team marked spam in the span, left out; the ticket types offered; and each sorted conversation.
	SortSize       *int                  `json:"sort_size"`
	SortConsidered *int                  `json:"sort_considered"`
	SortMarkedSpam *int                  `json:"sort_marked_spam"`
	SortTypes      []string              `json:"sort_types"`
	Rows           []AIBacktestRow       `json:"rows"`
	Sorted         []AIBacktestSortedRow `json:"sorted"`
}

// AIBacktestSortedRow is one conversation a backtest sorted. reason is null 90 days after the run ended.
type AIBacktestSortedRow struct {
	ConversationID string     `json:"conversation_id"`
	Position       int        `json:"position"`
	State          string     `json:"state"`
	ErrorCode      *string    `json:"error_code"`
	Automated      *bool      `json:"automated"`
	Need           *string    `json:"need"`
	TypeExpected   *string    `json:"type_expected"`
	TypeGuess      *string    `json:"type_guess"`
	Reason         *string    `json:"reason"`
	CostMicroUSD   *int64     `json:"cost_micro_usd"`
	SortedAt       *time.Time `json:"sorted_at"`
	TextClearedAt  *time.Time `json:"text_cleared_at"`
}

// AIBacktestRow is one replayed conversation of a backtest.
type AIBacktestRow struct {
	ConversationID string          `json:"conversation_id"`
	Position       int             `json:"position"`
	ReplyMessageID string          `json:"reply_message_id"`
	ReplayAt       time.Time       `json:"replay_at"`
	State          string          `json:"state"`
	ErrorCode      *string         `json:"error_code"`
	DraftText      *string         `json:"draft_text"`
	MissingInfo    *string         `json:"missing_info"`
	ReplyNeeded    *bool           `json:"reply_needed"`
	Warnings       json.RawMessage `json:"warnings"`
	SourceCount    int             `json:"source_count"`
	DraftModel     *string         `json:"draft_model"`
	Score          *string         `json:"score"`
	Cause          *string         `json:"cause"`
	Reason         *string         `json:"reason"`
	Similarity     *float64        `json:"similarity"`
	CostMicroUSD   *int64          `json:"cost_micro_usd"`
	ProviderCost   *float64        `json:"provider_cost"`
	// HasMissingInfo and WarningCount stay when the texts go; NULL has_missing_info: never drafted.
	HasMissingInfo *bool `json:"has_missing_info"`
	WarningCount   int   `json:"warning_count"`
	// DraftLatencyMS, DraftCostMicroUSD and DraftProviderCost are the draft call alone, without its grade;
	// the provider's cost is in its own unit (OpenRouter: credits).
	DraftLatencyMS    *int64             `json:"draft_latency_ms"`
	DraftCostMicroUSD *int64             `json:"draft_cost_micro_usd"`
	DraftProviderCost *float64           `json:"draft_provider_cost"`
	DraftedAt         *time.Time         `json:"drafted_at"`
	ScoredAt          *time.Time         `json:"scored_at"`
	TextClearedAt     *time.Time         `json:"text_cleared_at"`
	Sources           []AIBacktestSource `json:"sources"`
	// The procedure the row was written under, null for none, and whether it gave the conversation to a
	// person.
	ProcedureID      *string `json:"procedure_id"`
	ProcedureVersion *int    `json:"procedure_version"`
	HandedOff        bool    `json:"handed_off"`
}

// AIBacktestSource is an article (and language) or a past conversation a row's draft cited.
type AIBacktestSource struct {
	Position             int     `json:"position"`
	KBArticleID          *string `json:"kb_article_id"`
	KBLocale             *string `json:"kb_locale"`
	SourceConversationID *string `json:"source_conversation_id"`
}

// IntakeEvalRun is one recorded offline evaluation of a channel scope's intake.
type IntakeEvalRun struct {
	ID            string          `json:"id"`
	ChannelID     string          `json:"channel_id"`
	Scope         string          `json:"scope"`
	Model         string          `json:"model"`
	PromptVersion string          `json:"prompt_version"`
	DatasetSHA256 string          `json:"dataset_sha256"`
	Counts        json.RawMessage `json:"counts"`
	RunByAgentID  *string         `json:"run_by_agent_id"`
	RunByTokenID  *string         `json:"run_by_token_id"`
	CreatedAt     time.Time       `json:"created_at"`
}

// IntakeDecision is one time AI or a person decided a gathering, as it was.
type IntakeDecision struct {
	ID                     string          `json:"id"`
	GatheringID            string          `json:"gathering_id"`
	Decider                string          `json:"decider"`
	Basis                  string          `json:"basis"`
	Action                 string          `json:"action"`
	TargetConversationID   *string         `json:"target_conversation_id"`
	RunnerUpConversationID *string         `json:"runner_up_conversation_id"`
	RunnerUpConfidence     *float64        `json:"runner_up_confidence"`
	Command                *string         `json:"command"`
	Subject                *string         `json:"subject"`
	ReplyKind              *string         `json:"reply_kind"`
	RelatedConversationID  *string         `json:"related_conversation_id"`
	Confidence             *float64        `json:"confidence"`
	Reason                 *string         `json:"reason"`
	Applied                bool            `json:"applied"`
	IgnoreReason           *string         `json:"ignore_reason"`
	NotAppliedReason       *string         `json:"not_applied_reason"`
	ItemsSeen              []string        `json:"items_seen"`
	Fallback               bool            `json:"fallback"`
	CorrectsDecisionID     *string         `json:"corrects_decision_id"`
	FollowsDecisionID      *string         `json:"follows_decision_id"`
	Manifest               json.RawMessage `json:"manifest"`
	TaskID                 *string         `json:"task_id"`
	Model                  *string         `json:"model"`
	PromptVersion          *string         `json:"prompt_version"`
	LatencyMS              *int            `json:"latency_ms"`
	ErrorCode              *string         `json:"error_code"`
	AgentID                *string         `json:"agent_id"`
	TokenID                *string         `json:"token_id"`
	CreatedAt              time.Time       `json:"created_at"`
}

// ChannelThread is a place of a chat channel: a one-to-one chat or a group.
type ChannelThread struct {
	ID                 string     `json:"id"`
	ChannelID          string     `json:"channel_id"`
	Kind               string     `json:"kind"`
	ExternalID         string     `json:"external_id"`
	Name               *string    `json:"name"`
	ContactID          *string    `json:"contact_id"`
	OpensConversations bool       `json:"opens_conversations"`
	LastItemAt         *time.Time `json:"last_item_at"`
	CreatedAt          time.Time  `json:"created_at"`
}

// ChannelThreadItem is one message said in a chat place, a customer's, the team's or the channel's,
// with what became of it.
type ChannelThreadItem struct {
	ID                string     `json:"id"`
	ChannelID         string     `json:"channel_id"`
	ThreadID          string     `json:"thread_id"`
	Direction         string     `json:"direction"`
	Role              string     `json:"role"`
	SenderKind        *string    `json:"sender_kind"`
	SenderValue       *string    `json:"sender_value"`
	SenderName        *string    `json:"sender_name"`
	ContactID         *string    `json:"contact_id"`
	AgentID           *string    `json:"agent_id"`
	ExternalID        *string    `json:"external_id"`
	QuoteExternalID   *string    `json:"quote_external_id"`
	Body              string     `json:"body"`
	InboundEventID    *string    `json:"inbound_event_id"`
	MessageID         *string    `json:"message_id"`
	GatheringID       *string    `json:"gathering_id"`
	Disposition       string     `json:"disposition"`
	DispositionReason *string    `json:"disposition_reason"`
	OccurredAt        time.Time  `json:"occurred_at"`
	AlertedAt         *time.Time `json:"alerted_at"`
}

// ChannelSender is someone who wrote in a channel's chat places: where and when they last wrote.
type ChannelSender struct {
	ChannelID   string    `json:"channel_id"`
	SenderKind  string    `json:"sender_kind"`
	SenderValue string    `json:"sender_value"`
	Name        *string   `json:"name"`
	Role        string    `json:"role"`
	LastAt      time.Time `json:"last_at"`
	ThreadID    string    `json:"thread_id"`
}

// ConversationThreadKey is a key that joins a channel's next message to a conversation, such as a chat
// user's or group's id; MessageID is the message that recorded it. Email reply tokens are never exported.
type ConversationThreadKey struct {
	ConversationID string    `json:"conversation_id"`
	ChannelType    string    `json:"channel_type"`
	Key            string    `json:"key"`
	MessageID      *string   `json:"message_id"`
	CreatedAt      time.Time `json:"created_at"`
}

// ImportItem is one line of an import's ledger: a record of the old helpdesk (source, entity, source_id)
// and what the import did with it (target_id, status, error), so a later run and an undo know it.
type ImportItem struct {
	Source          string          `json:"source"`
	Entity          string          `json:"entity"`
	SourceID        string          `json:"source_id"`
	ParentSourceID  *string         `json:"parent_source_id"`
	TargetID        *string         `json:"target_id"`
	Status          string          `json:"status"`
	Error           string          `json:"error"`
	SourceUpdatedAt *time.Time      `json:"source_updated_at"`
	Meta            json.RawMessage `json:"meta"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

// Workspace is the workspace in manifest.json. StatusHistorySince is when its status history became
// complete: a resolution or reopen before it was never recorded. TimezoneChosenAt is when an admin last
// chose its timezone, nil while it is the UTC default nobody chose (which the creator's first sign-in
// replaces with their browser's zone); a workspace recreated from the export keeps it.
type Workspace struct {
	domain.Workspace
	StatusHistorySince time.Time  `json:"status_history_since"`
	TimezoneChosenAt   *time.Time `json:"timezone_chosen_at"`
}

// ConversationThreadItem says an item is, or was, part of a conversation, and how it came to it.
type ConversationThreadItem struct {
	ID                string     `json:"id"`
	ConversationID    string     `json:"conversation_id"`
	ItemID            string     `json:"item_id"`
	Reason            string     `json:"reason"`
	DecisionID        *string    `json:"decision_id"`
	LinkedByAgentID   *string    `json:"linked_by_agent_id"`
	LinkedAt          time.Time  `json:"linked_at"`
	UnlinkedAt        *time.Time `json:"unlinked_at"`
	UnlinkedByAgentID *string    `json:"unlinked_by_agent_id"`
}

// ChannelEvent is one change to a channel (channel_events).
type ChannelEvent struct {
	ID           string          `json:"id"`
	ChannelID    string          `json:"channel_id"`
	ChannelType  string          `json:"channel_type"`
	ChannelName  string          `json:"channel_name"`
	Kind         string          `json:"kind"`
	ActorAgentID *string         `json:"actor_agent_id"`
	ActorTokenID *string         `json:"actor_token_id"`
	Detail       json.RawMessage `json:"detail"`
	CreatedAt    time.Time       `json:"created_at"`
}

// ChannelInboundEvent is a raw event a channel received that is not a message: held, collected,
// failed, dropped, or kept without a conversation (a group's chatter). Its raw payload is here, or in
// the archive at raw_path; its fetched files are in the archive too.
type ChannelInboundEvent struct {
	ID              string          `json:"id"`
	ChannelID       string          `json:"channel_id"`
	ExternalEventID *string         `json:"external_event_id"`
	State           string          `json:"state"`
	Raw             json.RawMessage `json:"raw"`
	RawPath         *string         `json:"raw_path"`
	HoldReason      *string         `json:"hold_reason"`
	DropReason      *string         `json:"drop_reason"`
	Error           *string         `json:"error"`
	// DecisionBasis and DecisionRule are what the channel's rules decided (match, default, person, and
	// the rule's name); null for what the frame handled before them or what is still being collected.
	DecisionBasis *string `json:"decision_basis"`
	DecisionRule  *string `json:"decision_rule"`
	// Command is the channel command a collected message named.
	Command *string `json:"command"`
	// GatheringID is the batch of intake it belongs to.
	GatheringID *string              `json:"gathering_id"`
	ReceivedAt  time.Time            `json:"received_at"`
	ProcessedAt *time.Time           `json:"processed_at"`
	Files       []ChannelInboundFile `json:"files"`
	RawKey      string               `json:"-"`
	RawSize     int64                `json:"-"`
}

// ChannelInboundFile is a file fetched for an event, or why it could not be.
type ChannelInboundFile struct {
	Name        string  `json:"name"`
	ContentType string  `json:"content_type"`
	Status      string  `json:"status"`
	Size        *int64  `json:"size"`
	SHA256      *string `json:"sha256"`
	Error       *string `json:"error"`
	Path        *string `json:"path"`
	StorageKey  string  `json:"-"`
}

// ContactMerge is one duplicate merged into a contact, undone or not, with the conversations it moved.
type ContactMerge struct {
	ID              string   `json:"id"`
	ContactID       string   `json:"contact_id"`
	MergedContactID string   `json:"merged_contact_id"`
	ConversationIDs []string `json:"conversation_ids"`
	MergedByAgentID *string  `json:"merged_by_agent_id"`
	// MergedByChannelID is the channel that merged by itself (a help chat visitor gave another contact's address).
	MergedByChannelID *string    `json:"merged_by_channel_id"`
	TokenID           *string    `json:"token_id"`
	CreatedAt         time.Time  `json:"created_at"`
	UndoneAt          *time.Time `json:"undone_at"`
	UndoneByAgentID   *string    `json:"undone_by_agent_id"`
}

type Tag struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Color     string    `json:"color"`
	CreatedAt time.Time `json:"created_at"`
}

// SavedReply is a reply the team shares; its body may hold the variables {{customer.name}} and {{agent.name}}.
type SavedReply struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
	// Actions is what applying it changes (a macro), by id: status, priority, assignee ("me", "nobody"
	// or {"agent_id"}), add_tag_ids, remove_tag_ids; {} for a plain saved reply.
	Actions          json.RawMessage `json:"actions"`
	CreatedByAgentID *string         `json:"created_by_agent_id"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
	// DeletedAt is set while the reply is in the trash; it is deleted for good 30 days later.
	DeletedAt        *time.Time `json:"deleted_at"`
	DeletedByAgentID *string    `json:"deleted_by_agent_id"`
}

// SavedView is a named set of filters of the inbox or of the knowledge base article list (area),
// personal (owner_agent_id set) or shared, also in the trash.
type SavedView struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Area             string          `json:"area"`
	Scope            string          `json:"scope"`
	OwnerAgentID     *string         `json:"owner_agent_id"`
	Filters          json.RawMessage `json:"filters"`
	CreatedByAgentID *string         `json:"created_by_agent_id"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
	DeletedAt        *time.Time      `json:"deleted_at"`
}

// SavedReplyApplication is one saved reply applied to a conversation (a macro) and its undo: the
// conversation's values before, what it changed and skipped (with names, as they were then), and what
// the undo kept because someone changed it since.
type SavedReplyApplication struct {
	ID               string          `json:"id"`
	ConversationID   string          `json:"conversation_id"`
	SavedReplyID     *string         `json:"saved_reply_id"`
	SavedReplyTitle  string          `json:"saved_reply_title"`
	ReplyText        string          `json:"reply_text"`
	MessageID        *string         `json:"message_id"`
	AppliedByAgentID *string         `json:"applied_by_agent_id"`
	TokenID          *string         `json:"token_id"`
	TokenLabel       *string         `json:"token_label"`
	Before           json.RawMessage `json:"before"`
	Applied          json.RawMessage `json:"applied"`
	Skipped          json.RawMessage `json:"skipped"`
	CreatedAt        time.Time       `json:"created_at"`
	UndoneAt         *time.Time      `json:"undone_at"`
	UndoneByAgentID  *string         `json:"undone_by_agent_id"`
	Kept             json.RawMessage `json:"kept"`
}

// SavedReplyVersion is one version of a saved reply: what it said after a change, who made the change,
// through which agent token, and the agent request a person approved for it.
type SavedReplyVersion struct {
	SavedReplyID        string          `json:"saved_reply_id"`
	Version             int             `json:"version"`
	Kind                string          `json:"kind"`
	RestoredFromVersion *int            `json:"restored_from_version"`
	Title               string          `json:"title"`
	Body                string          `json:"body"`
	Actions             json.RawMessage `json:"actions"`
	ChangedByAgentID    *string         `json:"changed_by_agent_id"`
	TokenID             *string         `json:"token_id"`
	TokenLabel          *string         `json:"token_label"`
	AgentRequestID      *string         `json:"agent_request_id"`
	CreatedAt           time.Time       `json:"created_at"`
}

// KBCollection is a knowledge base collection, also in the trash. SourceMeta is what an import read
// that has no column of its own.
type KBCollection struct {
	ID          string  `json:"id"`
	ParentID    *string `json:"parent_id"`
	Name        string  `json:"name"`
	Slug        string  `json:"slug"`
	Description string  `json:"description"`
	Position    int     `json:"position"`
	// DefaultTemplateID is the template every new article in the collection starts from.
	DefaultTemplateID *string `json:"default_template_id"`
	// RequireApproval is inherit (the help center's setting), on or off: whether publishing an article
	// in the collection needs a teammate's approval.
	RequireApproval string `json:"require_approval"`
	// ArticleOrder is manual (by position), title, newest or updated: how it lists its articles.
	ArticleOrder string `json:"article_order"`
	// Visibility is who may read it: everyone, signed_in, help_chat or agents. EffectiveVisibility is
	// what its parents make of it, the most restrictive of them all (signed_in with help_chat is agents).
	Visibility          string          `json:"visibility"`
	EffectiveVisibility string          `json:"effective_visibility"`
	SourceMeta          json.RawMessage `json:"source_meta"`
	CreatedAt           time.Time       `json:"created_at"`
	UpdatedAt           time.Time       `json:"updated_at"`
	DeletedAt           *time.Time      `json:"deleted_at"`
	DeletedByAgentID    *string         `json:"deleted_by_agent_id"`
	// Translations are its name and description in the help center's other languages; source_meta is
	// set while a name is as an import wrote it.
	Translations []KBCollectionTranslation `json:"translations"`
}

// KBCollectionTranslation is a collection's name and description in one language.
type KBCollectionTranslation struct {
	Locale      string          `json:"locale"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	SourceMeta  json.RawMessage `json:"source_meta"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

// KBArticle is a knowledge base article in Markdown, also in the trash. SourceHTML is the original HTML
// an import read; ImageIDs are the images its versions link (files under kb-images/).
type KBArticle struct {
	ID           string `json:"id"`
	CollectionID string `json:"collection_id"`
	// CollectionIDs are every collection the article is listed in, CollectionID (its home) first, also
	// collections in the trash.
	CollectionIDs  []string `json:"collection_ids"`
	Position       int      `json:"position"`
	Number         int64    `json:"number"`
	Title          string   `json:"title"`
	Slug           string   `json:"slug"`
	BodyMD         string   `json:"body_md"`
	SEOTitle       string   `json:"seo_title"`
	SEODescription string   `json:"seo_description"`
	// ShowContents tells whether the article's page lists its headings.
	ShowContents bool   `json:"show_contents"`
	Status       string `json:"status"`
	// Visibility is who may read it, as on KBCollection; EffectiveVisibility also counts every collection
	// it is in and their parents.
	Visibility          string          `json:"visibility"`
	EffectiveVisibility string          `json:"effective_visibility"`
	PublishedAt         *time.Time      `json:"published_at"`
	AuthorAgentID       *string         `json:"author_agent_id"`
	SourceMeta          json.RawMessage `json:"source_meta"`
	SourceHTML          *string         `json:"source_html"`
	ImageIDs            []string        `json:"image_ids"`
	// Tags are the published tags, sorted; a published article's draft keeps its own list.
	Tags             []string   `json:"tags"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	DeletedAt        *time.Time `json:"deleted_at"`
	DeletedByAgentID *string    `json:"deleted_by_agent_id"`
	// AIExcludedAt is set while AI may not read the article (in any language), by AIExcludedByAgentID.
	AIExcludedAt        *time.Time `json:"ai_excluded_at"`
	AIExcludedByAgentID *string    `json:"ai_excluded_by_agent_id"`
}

// KBArticleVersion is one version of an article: what it said after a change and who made it.
type KBArticleVersion struct {
	ArticleID           string  `json:"article_id"`
	Version             int     `json:"version"`
	Kind                string  `json:"kind"`
	RestoredFromVersion *int    `json:"restored_from_version"`
	Title               string  `json:"title"`
	Slug                string  `json:"slug"`
	BodyMD              string  `json:"body_md"`
	SEOTitle            string  `json:"seo_title"`
	SEODescription      string  `json:"seo_description"`
	ShowContents        bool    `json:"show_contents"`
	Status              string  `json:"status"`
	CollectionID        *string `json:"collection_id"`
	ChangedByAgentID    *string `json:"changed_by_agent_id"`
	TokenID             *string `json:"token_id"`
	TokenLabel          *string `json:"token_label"`
	AgentRequestID      *string `json:"agent_request_id"`
	// AuthorFromAgentID and AuthorToAgentID are set on a version of kind author_change: whom the
	// article was credited to before and after.
	AuthorFromAgentID *string   `json:"author_from_agent_id"`
	AuthorToAgentID   *string   `json:"author_to_agent_id"`
	CreatedAt         time.Time `json:"created_at"`
}

// KBArticleTranslation is an article's version in another language, also in the trash. Outdated is
// set while the article's own words changed since it was last brought up to date.
type KBArticleTranslation struct {
	ArticleID        string          `json:"article_id"`
	Locale           string          `json:"locale"`
	Title            string          `json:"title"`
	Slug             string          `json:"slug"`
	BodyMD           string          `json:"body_md"`
	Status           string          `json:"status"`
	PublishedAt      *time.Time      `json:"published_at"`
	SEOTitle         string          `json:"seo_title"`
	SEODescription   string          `json:"seo_description"`
	Outdated         bool            `json:"outdated"`
	OutdatedAt       *time.Time      `json:"outdated_at"`
	AuthorAgentID    *string         `json:"author_agent_id"`
	SourceMeta       json.RawMessage `json:"source_meta"`
	SourceHTML       *string         `json:"source_html"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
	DeletedAt        *time.Time      `json:"deleted_at"`
	DeletedByAgentID *string         `json:"deleted_by_agent_id"`
}

// KBArticleTranslationVersion is one version of a translation, as KBArticleVersion is of an article.
type KBArticleTranslationVersion struct {
	ArticleID           string    `json:"article_id"`
	Locale              string    `json:"locale"`
	Version             int       `json:"version"`
	Kind                string    `json:"kind"`
	RestoredFromVersion *int      `json:"restored_from_version"`
	Title               string    `json:"title"`
	Slug                string    `json:"slug"`
	BodyMD              string    `json:"body_md"`
	SEOTitle            string    `json:"seo_title"`
	SEODescription      string    `json:"seo_description"`
	Status              string    `json:"status"`
	ChangedByAgentID    *string   `json:"changed_by_agent_id"`
	TokenID             *string   `json:"token_id"`
	TokenLabel          *string   `json:"token_label"`
	AgentRequestID      *string   `json:"agent_request_id"`
	CreatedAt           time.Time `json:"created_at"`
}

// HelpCenterLanguage is a language of the help center besides its primary one.
type HelpCenterLanguage struct {
	Locale    string    `json:"locale"`
	Visible   bool      `json:"visible"`
	Position  int       `json:"position"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// KBImage is an image of the knowledge base library; its bytes are the file at Path. Name and Alt are
// what the library shows; Width and Height the size shown (null until the server read them); Kept
// keeps it from the purge; DeletedAt marks it in the library's trash. StorageKey stays out of the
// archive, and so do thumbnails, which the server makes again.
type KBImage struct {
	ID               string     `json:"id"`
	ContentType      string     `json:"content_type"`
	Size             int64      `json:"size"`
	SHA256           string     `json:"sha256"`
	Path             string     `json:"path"`
	Name             string     `json:"name"`
	Alt              string     `json:"alt"`
	Width            *int       `json:"width"`
	Height           *int       `json:"height"`
	Kept             bool       `json:"kept"`
	CreatedByAgentID *string    `json:"created_by_agent_id"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	UpdatedByAgentID *string    `json:"updated_by_agent_id"`
	DeletedAt        *time.Time `json:"deleted_at"`
	DeletedByAgentID *string    `json:"deleted_by_agent_id"`
	StorageKey       string     `json:"-"`
}

// KBVideo is a video of the knowledge base media library; its bytes are the file at Path and its
// poster, if it has one, the file at PosterPath. DurationMS is null when the file did not say.
type KBVideo struct {
	ID                string     `json:"id"`
	ContentType       string     `json:"content_type"`
	Size              int64      `json:"size"`
	SHA256            string     `json:"sha256"`
	Path              string     `json:"path"`
	PosterPath        *string    `json:"poster_path"`
	Name              string     `json:"name"`
	Alt               string     `json:"alt"`
	Width             *int       `json:"width"`
	Height            *int       `json:"height"`
	DurationMS        *int64     `json:"duration_ms"`
	Codecs            []string   `json:"codecs"`
	Kept              bool       `json:"kept"`
	CreatedByAgentID  *string    `json:"created_by_agent_id"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	UpdatedByAgentID  *string    `json:"updated_by_agent_id"`
	DeletedAt         *time.Time `json:"deleted_at"`
	DeletedByAgentID  *string    `json:"deleted_by_agent_id"`
	StorageKey        string     `json:"-"`
	PosterKey         string     `json:"-"`
	PosterSize        int64      `json:"-"`
	PosterContentType string     `json:"-"`
}

// KBMediaReplacement is one replacement of a library item in the articles that showed it: the articles
// that got a version naming ToMediaID instead of FromMediaID (and the number of that version), the
// translations rewritten with their text before and after, and when it was undone, if it was.
type KBMediaReplacement struct {
	ID                string          `json:"id"`
	FromMediaID       string          `json:"from_media_id"`
	ToMediaID         string          `json:"to_media_id"`
	ArticleIDs        []string        `json:"article_ids"`
	ArticleVersions   []int           `json:"article_versions"`
	Translations      json.RawMessage `json:"translations"`
	SkippedArticleIDs []string        `json:"skipped_article_ids"`
	ReplacedByAgentID *string         `json:"replaced_by_agent_id"`
	CreatedAt         time.Time       `json:"created_at"`
	UndoneAt          *time.Time      `json:"undone_at"`
	UndoneByAgentID   *string         `json:"undone_by_agent_id"`
	InPlace           bool            `json:"in_place"`
}

// KBArticleVoteReset is one press of "Reset votes" on an article: the counts the page showed until then,
// imported votes included, and who reset them (a person, or an AI agent through a token).
type KBArticleVoteReset struct {
	ID             string    `json:"id"`
	ArticleID      string    `json:"article_id"`
	Helpful        int       `json:"helpful"`
	NotHelpful     int       `json:"not_helpful"`
	ResetByAgentID *string   `json:"reset_by_agent_id"`
	TokenID        *string   `json:"token_id"`
	TokenLabel     *string   `json:"token_label"`
	CreatedAt      time.Time `json:"created_at"`
}

// KBArticleVote is one reader's answer to "Was this article helpful?". Voter is the hex SHA-256 the
// server keeps of the reader's cookie, never the cookie; ResetID names the reset that closed the vote.
type KBArticleVote struct {
	ID        string  `json:"id"`
	ArticleID string  `json:"article_id"`
	Voter     string  `json:"voter"`
	Helpful   bool    `json:"helpful"`
	Missing   *string `json:"missing"`
	ResetID   *string `json:"reset_id"`
	// ConversationID is the conversation the vote opened (article feedback), null when none.
	ConversationID *string   `json:"conversation_id"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// KBArticleView is how many times readers opened one language of an article on one day, the day in
// the workspace's timezone (YYYY-MM-DD). Nothing about the readers is kept, so nothing is exported.
type KBArticleView struct {
	ArticleID string `json:"article_id"`
	Locale    string `json:"locale"`
	Day       string `json:"day"`
	Views     int64  `json:"views"`
}

// KBArticleUse is a sent reply that used an article: Kind is link (the reply linked the article) or
// ai_source (the reply was an AI draft that quoted it). A reply that did both has a line for each.
type KBArticleUse struct {
	ArticleID      string    `json:"article_id"`
	ConversationID string    `json:"conversation_id"`
	MessageID      string    `json:"message_id"`
	Kind           string    `json:"kind"`
	CreatedAt      time.Time `json:"created_at"`
}

// KBArticleRequestOpened is a conversation opened from an article: Via is help_chat (a help chat about
// the article was handed off to the team) or email (its first email carried the article's Still need
// help? line).
type KBArticleRequestOpened struct {
	ArticleID      string    `json:"article_id"`
	ConversationID string    `json:"conversation_id"`
	Via            string    `json:"via"`
	CreatedAt      time.Time `json:"created_at"`
}

// KBRequestAvoided is a request avoided with an article: a customer writing a request on HelpCenterID's
// request form (Via request_form) or on a web form (web_form, the primary help center's articles) was
// shown it and said it answered them. Nothing they typed is kept.
type KBRequestAvoided struct {
	ArticleID    string    `json:"article_id"`
	HelpCenterID string    `json:"help_center_id"`
	Via          string    `json:"via"`
	CreatedAt    time.Time `json:"created_at"`
}

// HelpCenter is the public help center's settings, its theme and the knowledge base counters. A null
// theme field is the default look; the logo and favicon are kb-images.ndjson ids.
type HelpCenter struct {
	Enabled bool   `json:"enabled"`
	Title   string `json:"title"`
	// Locale is the primary language; Languages the others, each shown to customers or not.
	Locale    string               `json:"locale"`
	Languages []HelpCenterLanguage `json:"languages"`
	// RequireApproval: publishing an article or a translation needs a teammate's approval, unless a
	// collection it is in says otherwise (kb-collections.ndjson).
	RequireApproval bool `json:"require_approval"`
	// ShowTags: an article's page shows its published tags to readers.
	ShowTags bool `json:"show_tags"`
	// FeedbackConversations: a not-helpful vote that leaves a line and an email address opens a
	// conversation (kb-article-votes.ndjson names it).
	FeedbackConversations bool      `json:"feedback_conversations"`
	ContentVersion        int64     `json:"content_version"`
	LastArticleNumber     int64     `json:"last_article_number"`
	UpdatedAt             time.Time `json:"updated_at"`
	LogoMediaID           *string   `json:"logo_media_id"`
	FaviconMediaID        *string   `json:"favicon_media_id"`
	LogoAlt               string    `json:"logo_alt"`
	LinkbackURL           *string   `json:"linkback_url"`
	ContactURL            *string   `json:"contact_url"`
	ContactPhone          *string   `json:"contact_phone"`
	ColorPrimary          *string   `json:"color_primary"`
	ColorHeader           *string   `json:"color_header"`
	ColorHeaderText       *string   `json:"color_header_text"`
	ColorBackground       *string   `json:"color_background"`
	ColorText             *string   `json:"color_text"`
	ColorLink             *string   `json:"color_link"`
	ColorFooter           *string   `json:"color_footer"`
	BodyFont              *string   `json:"body_font"`
	HeadingFont           *string   `json:"heading_font"`
	CustomCSS             string    `json:"custom_css"`
	// HomeLabel and SolutionsLabel name the header's tabs on the primary language's pages (null: the
	// translated Home and Solutions).
	HomeLabel      *string `json:"home_label"`
	SolutionsLabel *string `json:"solutions_label"`
	// ContactOff: no page shows a contact link, whatever contact_url says.
	ContactOff bool `json:"contact_off"`
	// HeaderLinks and FooterLinks are the admin's links ([] when none); SocialLinks one address per
	// network (null when none).
	HeaderLinks []domain.ThemeLink `json:"header_links"`
	FooterLinks []domain.ThemeLink `json:"footer_links"`
	SocialLinks domain.ThemeSocial `json:"social_links"`
	// GoogleSiteVerification and BingSiteVerification are the Search Console tokens (null when none).
	GoogleSiteVerification *string `json:"google_site_verification"`
	BingSiteVerification   *string `json:"bing_site_verification"`
	// CustomDomain is the help center's custom host name (null when none), CustomDomainStatus pending or
	// active, CustomDomainVerifiedAt when its DNS check first passed. The proof token is not exported.
	CustomDomain           *string    `json:"custom_domain"`
	CustomDomainStatus     *string    `json:"custom_domain_status"`
	CustomDomainVerifiedAt *time.Time `json:"custom_domain_verified_at"`
	// Analytics is where the help center sends its page views (null before the first save).
	Analytics *HelpCenterAnalytics `json:"analytics"`
	// ShowArticleCounts: home cards and the Solutions page show each topic's number of articles. Null
	// is never set, which shows none, like false (an import turns on only a null one).
	ShowArticleCounts *bool `json:"show_article_counts"`
	// ShowAuthor: an article's page shows its author's public name; null until someone set it (no
	// author shown), so a later Freshdesk import may still turn it on.
	ShowAuthor *bool `json:"show_author"`
	// RequestSuggestions: Submit a request shows articles that may answer a request before it is sent.
	RequestSuggestions bool `json:"request_suggestions"`
}

// HelpCenterAnalytics is the workspace's own GA4 or Plausible target. The GA4 API secret is never
// exported, only whether one is stored; after a restore, type it again.
type HelpCenterAnalytics struct {
	Provider         string    `json:"provider"`
	Enabled          bool      `json:"enabled"`
	GA4MeasurementID *string   `json:"ga4_measurement_id"`
	GA4APISecretSet  bool      `json:"ga4_api_secret_set"`
	PlausibleDomain  *string   `json:"plausible_domain"`
	PlausibleBaseURL string    `json:"plausible_base_url"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// AgentRequest is a call an agent token asked a person to approve, and what became of it. The answer
// of an approved call is not exported: credentials and links are never stored, and other answers are
// the records exported elsewhere. Body, EditedBody and SavedReplyBefore are null once 90 days passed
// after the decision.
type AgentRequest struct {
	ID             string          `json:"id"`
	Kind           string          `json:"kind"`
	Status         string          `json:"status"`
	Method         string          `json:"method"`
	Route          string          `json:"route"`
	Path           string          `json:"path"`
	Body           json.RawMessage `json:"body"`
	EditedBody     json.RawMessage `json:"edited_body"`
	Summary        string          `json:"summary"`
	ConversationID *string         `json:"conversation_id"`
	TokenID        *string         `json:"token_id"`
	TokenLabel     string          `json:"token_label"`
	TokenScope     string          `json:"token_scope"`
	// TokenPermissions is what the token held when it asked (resource:action); empty before permissions.
	TokenPermissions   []string   `json:"token_permissions"`
	RequestedByAgentID *string    `json:"requested_by_agent_id"`
	DecidedByAgentID   *string    `json:"decided_by_agent_id"`
	DecidedAt          *time.Time `json:"decided_at"`
	Reason             *string    `json:"reason"`
	ResultStatus       *int32     `json:"result_status"`
	ResultNote         *string    `json:"result_note"`
	CreatedAt          time.Time  `json:"created_at"`
	ExpiresAt          time.Time  `json:"expires_at"`
	// SavedReplyID and SavedReplyBefore name the saved reply a request acts on and keep it as the token
	// saw it (with the version a restore applies).
	SavedReplyID     *string         `json:"saved_reply_id"`
	SavedReplyBefore json.RawMessage `json:"saved_reply_before"`
	// Notices are what a status-change request showed it would tell customers, as it was when the
	// token asked; null for other requests.
	Notices json.RawMessage `json:"notices"`
}

// ImportJob is an import from another helpdesk run inside the app, or its undo. It never holds the
// API key of the other helpdesk; the preview, progress and reports are as the job saved them.
type ImportJob struct {
	ID            string          `json:"id"`
	Kind          string          `json:"kind"`
	Source        string          `json:"source"`
	Domain        string          `json:"domain"`
	AccountSource *string         `json:"account_source"`
	UndoOf        *string         `json:"undo_of"`
	State         string          `json:"state"`
	Phase         string          `json:"phase"`
	Options       json.RawMessage `json:"options"`
	Preview       json.RawMessage `json:"preview"`
	InterimReport json.RawMessage `json:"interim_report"`
	Report        json.RawMessage `json:"report"`
	Status        *string         `json:"status"`
	ErrorCode     *string         `json:"error_code"`
	ErrorMessage  *string         `json:"error_message"`
	CreatedBy     *string         `json:"created_by"`
	CreatedAt     time.Time       `json:"created_at"`
	StartedAt     *time.Time      `json:"started_at"`
	FinishedAt    *time.Time      `json:"finished_at"`
}

// ImportPerson is an agent of an imported Freshdesk account and the agent of the workspace it is
// linked to (the author of their imported replies).
type ImportPerson struct {
	Source         string    `json:"source"`
	ExternalID     string    `json:"external_id"`
	Name           string    `json:"name"`
	Email          string    `json:"email"`
	Active         bool      `json:"active"`
	LinkedAgentID  *string   `json:"linked_agent_id"`
	LinkedByEmail  bool      `json:"linked_by_email"`
	ChosenByPerson bool      `json:"chosen_by_person"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// AIProvider is a provider the workspace added for its AI features. It never holds the key: a
// restored workspace enters its keys again.
type AIProvider struct {
	ID             string    `json:"id"`
	Kind           string    `json:"kind"`
	Label          string    `json:"label"`
	BaseURL        *string   `json:"base_url"`
	AuthKind       string    `json:"auth_kind"`
	KeyHint        *string   `json:"key_hint"`
	Models         []string  `json:"models"`
	CheckStatus    string    `json:"check_status"`
	CheckErrorCode *string   `json:"check_error_code"`
	CheckedAt      time.Time `json:"checked_at"`
	CreatedBy      *string   `json:"created_by"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	// Routing is OpenRouter's routing by data policy, as stored: {"data_collection":"deny","zdr":true},
	// {} for OpenRouter's default.
	Routing json.RawMessage `json:"routing"`
}

// AILookupServer is an MCP server AI may look customer data up on, with the tools it offered when
// last read. The credential is not exported.
type AILookupServer struct {
	ID             string    `json:"id"`
	Label          string    `json:"label"`
	URL            string    `json:"url"`
	AuthKind       string    `json:"auth_kind"`
	HeaderName     *string   `json:"header_name"`
	CredentialHint *string   `json:"credential_hint"`
	Enabled        bool      `json:"enabled"`
	CheckStatus    string    `json:"check_status"`
	CheckErrorCode *string   `json:"check_error_code"`
	CheckedAt      time.Time `json:"checked_at"`
	CreatedBy      *string   `json:"created_by"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	// Tools are the tools the server offered: name, title, description, input_schema, read_only,
	// fingerprint (hex), offered, allowed, customer_argument, any_customer, changed_at, allowed_by,
	// allowed_at.
	Tools json.RawMessage `json:"tools"`
}

// AIProcedure tells reply drafts how to handle one kind of request, also one in the trash
// (deleted_at). version is its newest text; live_version the one drafts follow, null when it is not
// live. tools is [{server_id, tool}].
type AIProcedure struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	UseWhen          string          `json:"use_when"`
	Steps            string          `json:"steps"`
	HandOffWhen      string          `json:"hand_off_when"`
	Tools            json.RawMessage `json:"tools"`
	Version          int             `json:"version"`
	LiveVersion      *int            `json:"live_version"`
	CreatedByAgentID *string         `json:"created_by_agent_id"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
	DeletedAt        *time.Time      `json:"deleted_at"`
	DeletedByAgentID *string         `json:"deleted_by_agent_id"`
	// Origin is person, or history for one AI suggested: RunID the run that wrote it, Warnings what to
	// check in it, ConfirmedAt when a person first turned it on, SourceConversationIDs the conversations
	// it was written from.
	Origin                string          `json:"origin"`
	RunID                 *string         `json:"run_id"`
	Warnings              json.RawMessage `json:"warnings"`
	ConfirmedAt           *time.Time      `json:"confirmed_at"`
	SourceConversationIDs []string        `json:"source_conversation_ids"`
}

// AIProcedureRun is one run of suggested procedures from the workspace's history. Kinds, the kinds of
// request it found with their conversations, is erased 90 days after it ended.
type AIProcedureRun struct {
	ID                 string          `json:"id"`
	State              string          `json:"state"`
	Trigger            string          `json:"trigger"`
	Conversations      int             `json:"conversations"`
	ConversationsRead  int             `json:"conversations_read"`
	Kinds              json.RawMessage `json:"kinds"`
	KindsFound         int             `json:"kinds_found"`
	Written            int             `json:"written"`
	ErrorCode          *string         `json:"error_code"`
	EstimateMicroUSD   *int64          `json:"estimate_micro_usd"`
	CostMicroUSD       *int64          `json:"cost_micro_usd"`
	RequestedByAgentID *string         `json:"requested_by_agent_id"`
	RequestedByTokenID *string         `json:"requested_by_token_id"`
	CreatedAt          time.Time       `json:"created_at"`
	FinishedAt         *time.Time      `json:"finished_at"`
}

// AIProcedureVersion is one version of a procedure: what it said and who made the change.
type AIProcedureVersion struct {
	ProcedureID         string          `json:"procedure_id"`
	Version             int             `json:"version"`
	Kind                string          `json:"kind"`
	RestoredFromVersion *int            `json:"restored_from_version"`
	Name                string          `json:"name"`
	UseWhen             string          `json:"use_when"`
	Steps               string          `json:"steps"`
	HandOffWhen         string          `json:"hand_off_when"`
	Tools               json.RawMessage `json:"tools"`
	ChangedByAgentID    *string         `json:"changed_by_agent_id"`
	TokenID             *string         `json:"token_id"`
	TokenLabel          *string         `json:"token_label"`
	CreatedAt           time.Time       `json:"created_at"`
}

// AILookupCall is one call a reply draft asked a lookup server for. Input and result are erased with
// the draft's text.
type AILookupCall struct {
	ID                 string          `json:"id"`
	DraftID            *string         `json:"draft_id"`
	TaskID             *string         `json:"task_id"`
	ServerID           *string         `json:"server_id"`
	ServerLabel        string          `json:"server_label"`
	Tool               string          `json:"tool"`
	ToolTitle          *string         `json:"tool_title"`
	AnyCustomer        bool            `json:"any_customer"`
	FilledByColliedesk *string         `json:"filled_by_colliedesk"`
	Input              json.RawMessage `json:"input"`
	Result             *string         `json:"result"`
	ResultCut          bool            `json:"result_cut"`
	Sent               bool            `json:"sent"`
	Used               bool            `json:"used"`
	Automatic          bool            `json:"automatic"`
	Status             string          `json:"status"`
	ErrorCode          *string         `json:"error_code"`
	StartedAt          time.Time       `json:"started_at"`
	FinishedAt         *time.Time      `json:"finished_at"`
	LatencyMS          *int            `json:"latency_ms"`
	TextClearedAt      *time.Time      `json:"text_cleared_at"`
}

// AISlot is one AI feature's setting: where it runs, the model, on or off, and who consented.
type AISlot struct {
	Slot       string  `json:"slot"`
	UsesServer bool    `json:"uses_server"`
	ProviderID *string `json:"provider_id"`
	Model      *string `json:"model"`
	// FallbackModel is intake's: the model it tries when Model fails.
	FallbackModel *string `json:"fallback_model"`
	Effort        string  `json:"effort"`
	Enabled       bool    `json:"enabled"`
	// DefaultLevel is what the feature does by itself where no channel says otherwise: off, suggest,
	// auto. Automatic is the older switch it replaced, read from it (triage auto, drafts suggest).
	DefaultLevel string     `json:"default_level"`
	Automatic    bool       `json:"automatic"`
	AutoParts    []string   `json:"auto_parts"`
	ConsentedBy  *string    `json:"consented_by"`
	ConsentedAt  *time.Time `json:"consented_at"`
	UpdatedBy    *string    `json:"updated_by"`
	UpdatedAt    time.Time  `json:"updated_at"`
	// MonthlyCapMicroUSD is the AI chat feature's own monthly spending limit; null is none.
	MonthlyCapMicroUSD *int64 `json:"monthly_cap_micro_usd"`
}

// AIChatSession is one end user's chat with the help center's AI and its transcript; never the
// cookie's token or its hash. Texts are null once they expired (90 days after the last turn).
type AIChatSession struct {
	ID             string       `json:"id"`
	ChannelID      string       `json:"channel_id"`
	Surface        string       `json:"surface"`
	Status         string       `json:"status"`
	ConversationID *string      `json:"conversation_id"`
	HandedOffAt    *time.Time   `json:"handed_off_at"`
	HistoryCutAt   *time.Time   `json:"history_cut_at"`
	CreatedAt      time.Time    `json:"created_at"`
	LastTurnAt     time.Time    `json:"last_turn_at"`
	EndedAt        *time.Time   `json:"ended_at"`
	Turns          []AIChatTurn `json:"turns"`
}

// LiveChat is a help chat session that asked for a person on a channel that answers live: when, in
// which conversation, who answered first and how it ended. Who was here and typing is presence and is
// never exported.
type LiveChat struct {
	SessionID         string     `json:"session_id"`
	ChannelID         string     `json:"channel_id"`
	ConversationID    string     `json:"conversation_id"`
	HandoffMessageID  *string    `json:"handoff_message_id"`
	RequestedAt       time.Time  `json:"requested_at"`
	StartedAs         string     `json:"started_as"`
	AnsweredAt        *time.Time `json:"answered_at"`
	AnsweredByAgentID *string    `json:"answered_by_agent_id"`
	EndedAt           *time.Time `json:"ended_at"`
	EndedBy           *string    `json:"ended_by"`
}

// AIChatTurn is one question and its answer, with the articles it cited as they were and its feedback.
type AIChatTurn struct {
	ID                  string          `json:"id"`
	Seq                 int             `json:"seq"`
	Question            *string         `json:"question"`
	Answer              *string         `json:"answer"`
	ViewingKBArticleID  *string         `json:"viewing_kb_article_id"`
	Status              string          `json:"status"`
	ErrorCode           *string         `json:"error_code"`
	Model               *string         `json:"model"`
	TTFTMS              *int            `json:"ttft_ms"`
	InputTokens         *int64          `json:"input_tokens"`
	CacheReadTokens     *int64          `json:"cache_read_tokens"`
	CacheCreationTokens *int64          `json:"cache_creation_tokens"`
	OutputTokens        *int64          `json:"output_tokens"`
	CreatedAt           time.Time       `json:"created_at"`
	FinishedAt          *time.Time      `json:"finished_at"`
	Sources             []AIChatSource  `json:"sources"`
	Feedback            *AIChatFeedback `json:"feedback"`
}

// AIChatSource is an article an answer cited.
type AIChatSource struct {
	Ordinal        int     `json:"ordinal"`
	KBArticleID    *string `json:"kb_article_id"`
	ArticleNumber  int64   `json:"article_number"`
	ArticleVersion int     `json:"article_version"`
	Title          *string `json:"title"`
	Folder         *string `json:"folder"`
}

// AIChatFeedback is how the end user rated an answer.
type AIChatFeedback struct {
	Rating    string    `json:"rating"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// AISettingsEvent is one change to the AI settings.
type AISettingsEvent struct {
	ID            string          `json:"id"`
	Kind          string          `json:"kind"`
	ActorAgentID  *string         `json:"actor_agent_id"`
	ActorTokenID  *string         `json:"actor_token_id"`
	ProviderID    *string         `json:"provider_id"`
	ProviderLabel *string         `json:"provider_label"`
	Slot          *string         `json:"slot"`
	Detail        json.RawMessage `json:"detail"`
	CreatedAt     time.Time       `json:"created_at"`
}

// AIUsage is one call to an AI provider. No prompt and no answer is ever stored.
type AIUsage struct {
	ID                string          `json:"id"`
	Feature           string          `json:"feature"`
	BilledTo          string          `json:"billed_to"`
	ProviderID        *string         `json:"provider_id"`
	ProviderKind      string          `json:"provider_kind"`
	ProviderLabel     string          `json:"provider_label"`
	Model             string          `json:"model"`
	Status            string          `json:"status"`
	ErrorCode         *string         `json:"error_code"`
	StopReason        *string         `json:"stop_reason"`
	ServedModel       *string         `json:"served_model"`
	InputTokens       *int64          `json:"input_tokens"`
	OutputTokens      *int64          `json:"output_tokens"`
	CacheReadTokens   *int64          `json:"cache_read_tokens"`
	CacheWriteTokens  *int64          `json:"cache_write_tokens"`
	Hops              json.RawMessage `json:"hops"`
	ProviderRequestID *string         `json:"provider_request_id"`
	ActorAgentID      *string         `json:"actor_agent_id"`
	ActorTokenID      *string         `json:"actor_token_id"`
	StartedAt         time.Time       `json:"started_at"`
	FinishedAt        *time.Time      `json:"finished_at"`
	LatencyMS         *int            `json:"latency_ms"`
	TaskID            *string         `json:"task_id"`
	Automatic         bool            `json:"automatic"`
	CostMicroUSD      *int64          `json:"cost_micro_usd"`
	// ReservedMicroUSD is the most the call could cost, held against the allowance while it ran.
	ReservedMicroUSD *int64 `json:"reserved_micro_usd"`
	// ProviderCost is what the provider said the call cost, in its own unit (OpenRouter: credits).
	ProviderCost *float64 `json:"provider_cost"`
}

// AIDraft is one AI reply draft and how it ended. Its text and prompt are empty 90 days after it ended.
type AIDraft struct {
	ID                 string  `json:"id"`
	ConversationID     string  `json:"conversation_id"`
	TaskID             *string `json:"task_id"`
	RequestedByAgentID *string `json:"requested_by_agent_id"`
	RequestedByTokenID *string `json:"requested_by_token_id"`
	Prompt             string  `json:"prompt"`
	Status             string  `json:"status"`
	// Source is ai for a draft AI generated, written for a reply an agent token wrote for a person to send.
	Source string `json:"source"`
	// CC is the list a written draft copies; null when it copies no one.
	CC               []string        `json:"cc"`
	Text             *string         `json:"text"`
	MissingInfo      *string         `json:"missing_info"`
	Sources          json.RawMessage `json:"sources"`
	Warnings         json.RawMessage `json:"warnings"`
	Model            *string         `json:"model"`
	Outcome          *string         `json:"outcome"`
	Similarity       *float64        `json:"similarity"`
	SentMessageID    *string         `json:"sent_message_id"`
	Automatic        bool            `json:"automatic"`
	AnswersMessageID *string         `json:"answers_message_id"`
	ReplyNeeded      *bool           `json:"reply_needed"`
	CreatedAt        time.Time       `json:"created_at"`
	ReadyAt          *time.Time      `json:"ready_at"`
	DecidedAt        *time.Time      `json:"decided_at"`
	DecidedByAgentID *string         `json:"decided_by_agent_id"`
	TextClearedAt    *time.Time      `json:"text_cleared_at"`
	// RestoredAt and RestoredByAgentID say when and by whom an earlier written draft was brought back.
	RestoredAt        *time.Time `json:"restored_at"`
	RestoredByAgentID *string    `json:"restored_by_agent_id"`
	// Shadow auto-answer (#281): whether an automatic draft was a send candidate, whether AI would have
	// sent it, the first rule it failed, and the gate it was measured against; null before #281.
	AutoSendCandidate *bool           `json:"auto_send_candidate"`
	WouldAutoSend     *bool           `json:"would_auto_send"`
	AutoSendExcluded  *string         `json:"auto_send_excluded"`
	GateSnapshot      json.RawMessage `json:"gate_snapshot"`
	// AI sends by itself (#281): when the reply AI would send was due, when, why and by whom it was
	// stopped, whether a person was asked to check the reply AI sent, and that check (null without one).
	AutoSendAt               *time.Time      `json:"auto_send_at"`
	AutoSendStoppedAt        *time.Time      `json:"auto_send_stopped_at"`
	AutoSendStoppedByAgentID *string         `json:"auto_send_stopped_by_agent_id"`
	AutoSendStoppedReason    *string         `json:"auto_send_stopped_reason"`
	AutoCheckWanted          *bool           `json:"auto_check_wanted"`
	AutoCheck                json.RawMessage `json:"auto_check"`
	// LookedUp says the draft asked a lookup server about the customer: AI never sends it by itself.
	LookedUp bool `json:"looked_up"`
	// The procedure the draft was written under (#825): what was asked (auto, person or none), what the
	// choice came to (picked, none, failed, or null), the procedure with the version and name followed,
	// and whether it gave the conversation to a person. handoff_reason is erased with the text;
	// procedure_id is null once the procedure was deleted for good.
	ProcedureAsked   string  `json:"procedure_asked"`
	ProcedurePick    *string `json:"procedure_pick"`
	ProcedureID      *string `json:"procedure_id"`
	ProcedureVersion *int    `json:"procedure_version"`
	ProcedureName    *string `json:"procedure_name"`
	HandedOff        bool    `json:"handed_off"`
	HandoffReason    *string `json:"handoff_reason"`
	// Files are the files left with a written draft, copied under ai-drafts/<id>/ (Path); empty once it
	// was sent (the reply's attachments hold the ones sent) or 90 days after it ended.
	Files []AIDraftFile `json:"files"`
}

// AIDraftFile is one file of a written draft, its bytes at Path in the archive.
type AIDraftFile struct {
	ID          string    `json:"id"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"content_type"`
	Size        int64     `json:"size"`
	SHA256      string    `json:"sha256"`
	CreatedAt   time.Time `json:"created_at"`
	Path        string    `json:"path"`
	StorageKey  string    `json:"-"`
}

// ResultsBaseline is the baseline the results page measures against (docs/user/results.md): the import
// it comes from, when that import's first full run finished, its reconcile status (null for an import
// made before results existed) and the numbers as stored.
type ResultsBaseline struct {
	Source       string    `json:"source"`
	AnchorAt     time.Time `json:"anchor_at"`
	ImportStatus *string   `json:"import_status"`
	// ImportCause says why the import has that status (archive_refused), or null.
	ImportCause *string         `json:"import_cause"`
	ComputedAt  *time.Time      `json:"computed_at"`
	Numbers     json.RawMessage `json:"numbers"`
}

// ResultsHistory is what the team typed into "In your history" of the Results page
// (docs/user/results.md): the minutes a reply takes, when the old help desk renews and whether it was
// cancelled, and the switch steps skipped. The numbers themselves are counted from the tickets.
type ResultsHistory struct {
	MinutesPerReply    *float64   `json:"minutes_per_reply"`
	OldDeskRenewsOn    *string    `json:"old_desk_renews_on"`
	OldDeskCancelledAt *time.Time `json:"old_desk_cancelled_at"`
	SkippedSteps       []string   `json:"skipped_steps"`
	UpdatedByAgentID   *string    `json:"updated_by_agent_id"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// AIAutomaticLimits is how many automatic AI tasks the workspace runs a UTC day and a minute, how
// many drafts and intake decisions of them a day, and how many lookups drafts make a day; written
// once someone set them.
type AIAutomaticLimits struct {
	PerDay       int       `json:"per_day"`
	PerMinute    int       `json:"per_minute"`
	DraftPerDay  int       `json:"draft_per_day"`
	IntakePerDay int       `json:"intake_per_day"`
	LookupPerDay int       `json:"lookup_per_day"`
	UpdatedBy    *string   `json:"updated_by"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// ResponseTargets are the workspace's response targets (SLA), written once someone saved them: business
// hours in a timezone, holidays, targets by priority in business minutes, the warning before a target,
// the channels they apply to (null: all) and whether reminder emails go out.
type ResponseTargets struct {
	Enabled           bool            `json:"enabled"`
	Timezone          *string         `json:"timezone"`
	Hours             json.RawMessage `json:"hours"`
	Holidays          json.RawMessage `json:"holidays"`
	Targets           json.RawMessage `json:"targets"`
	WarnBeforeMinutes int             `json:"warn_before_minutes"`
	ChannelIDs        []string        `json:"channel_ids"`
	AlertEmail        bool            `json:"alert_email"`
	// EnabledAt is when they were turned on: conversations opened from then on are measured.
	EnabledAt *time.Time `json:"enabled_at"`
	// AlertsSince is when reminder emails were turned on: alerts are sent from then on.
	AlertsSince      *time.Time `json:"alerts_since"`
	UpdatedAt        time.Time  `json:"updated_at"`
	UpdatedByAgentID *string    `json:"updated_by_agent_id"`
}

// MigrationRequest is a request an admin sent Colliedesk to move the workspace's Freshdesk data.
type MigrationRequest struct {
	ID               string    `json:"id"`
	RequestedBy      *string   `json:"requested_by"`
	FreshdeskAddress string    `json:"freshdesk_address"`
	Times            string    `json:"times"`
	RequestedAt      time.Time `json:"requested_at"`
}

// AutofixInstallation is a GitHub App installation the workspace connected for Autofix.
type AutofixInstallation struct {
	ID                  string    `json:"id"`
	InstallationID      int64     `json:"installation_id"`
	AccountLogin        string    `json:"account_login"`
	AccountType         string    `json:"account_type"`
	RepositorySelection string    `json:"repository_selection"`
	Status              string    `json:"status"`
	ConnectedByAgentID  *string   `json:"connected_by_agent_id"`
	ConnectedByName     string    `json:"connected_by_name"`
	ConnectedAt         time.Time `json:"connected_at"`
}

// AutofixRepo is a repository connected for fixes.
type AutofixRepo struct {
	ID                  string     `json:"id"`
	InstallationID      *int64     `json:"installation_id"`
	GitHubRepoID        int64      `json:"github_repo_id"`
	FullName            string     `json:"full_name"`
	Visibility          string     `json:"visibility"`
	VisibilityCheckedAt time.Time  `json:"visibility_checked_at"`
	DefaultBranch       string     `json:"default_branch"`
	IncludeNotes        bool       `json:"include_notes"`
	DefaultConnector    *string    `json:"default_connector"`
	PausedReason        *string    `json:"paused_reason"`
	PausedAt            *time.Time `json:"paused_at"`
	ConnectedByAgentID  *string    `json:"connected_by_agent_id"`
	ConnectedByName     string     `json:"connected_by_name"`
	ConnectedAt         time.Time  `json:"connected_at"`
}

// AutofixConnector is a coding agent's settings and the consent given for it; never its key, only whether
// one is set, by whom and when.
type AutofixConnector struct {
	Kind                 string     `json:"kind"`
	Enabled              bool       `json:"enabled"`
	Mode                 *string    `json:"mode"`
	ConsentAgentID       *string    `json:"consent_agent_id"`
	ConsentName          *string    `json:"consent_name"`
	ConsentAt            *time.Time `json:"consent_at"`
	ConsentVersion       *string    `json:"consent_version"`
	CredentialSet        bool       `json:"credential_set"`
	CredentialSetByAgent *string    `json:"credential_set_by_agent_id"`
	CredentialSetByName  *string    `json:"credential_set_by_name"`
	CredentialSetAt      *time.Time `json:"credential_set_at"`
	LastCheckAt          *time.Time `json:"last_check_at"`
	LastCheckResult      *string    `json:"last_check_result"`
	LastCheckMessage     *string    `json:"last_check_message"`
}

// Fix is one fix attempt: exactly what was sent, where, by whom, and where it went.
type Fix struct {
	ID                string     `json:"id"`
	ConversationID    string     `json:"conversation_id"`
	AttemptNo         int        `json:"attempt_no"`
	PreviousAttemptID *string    `json:"previous_attempt_id"`
	RepoID            *string    `json:"repo_id"`
	RepoFullName      string     `json:"repo_full_name"`
	Connector         string     `json:"connector"`
	State             string     `json:"state"`
	OutcomeReason     *string    `json:"outcome_reason"`
	StateChangedAt    time.Time  `json:"state_changed_at"`
	SentTitle         string     `json:"sent_title"`
	SentBody          string     `json:"sent_body"`
	SentMessageIDs    []string   `json:"sent_message_ids"`
	SentNotes         bool       `json:"sent_notes"`
	CreatedByKind     string     `json:"created_by_kind"`
	CreatedByAgentID  *string    `json:"created_by_agent_id"`
	CreatedByName     string     `json:"created_by_name"`
	CreatedByTokenID  *string    `json:"created_by_token_id"`
	ApprovedRequestID *string    `json:"approved_request_id"`
	GitHubLogin       *string    `json:"github_login"`
	CopilotAssignment *string    `json:"copilot_assignment"`
	IssueNumber       *int       `json:"issue_number"`
	VendorRef         *string    `json:"vendor_ref"`
	VendorURL         *string    `json:"vendor_url"`
	Branch            *string    `json:"branch"`
	PRNumber          *int       `json:"pr_number"`
	PRURL             *string    `json:"pr_url"`
	PRLinkedBy        *string    `json:"pr_linked_by"`
	MergeSHA          *string    `json:"merge_sha"`
	MergedAt          *time.Time `json:"merged_at"`
	MergedByLogin     *string    `json:"merged_by_login"`
	DeployedAt        *time.Time `json:"deployed_at"`
	DeployedByAgentID *string    `json:"deployed_by_agent_id"`
	DeployedByName    *string    `json:"deployed_by_name"`
	CreatedAt         time.Time  `json:"created_at"`
}

// FixEvent is one line of a fix's timeline.
type FixEvent struct {
	ID        int64           `json:"id"`
	FixID     string          `json:"fix_id"`
	Kind      string          `json:"kind"`
	FromState *string         `json:"from_state"`
	ToState   *string         `json:"to_state"`
	ActorKind string          `json:"actor_kind"`
	ActorID   *string         `json:"actor_id"`
	ActorName *string         `json:"actor_name"`
	Data      json.RawMessage `json:"data"`
	CreatedAt time.Time       `json:"created_at"`
}

// AITriage is one AI triage suggestion and what a person did with it.
// AIAutoAnswerFeedback is a customer's answer under a reply AI sent by itself (#281): the link's token is
// never exported, only when it was made and how long it works.
type AIAutoAnswerFeedback struct {
	DraftID     string     `json:"draft_id"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	Verdict     *string    `json:"verdict"`
	VotedAt     *time.Time `json:"voted_at"`
	ChangedFrom *string    `json:"changed_from"`
	Unassigned  bool       `json:"unassigned"`
}

// AIAutoAnswerResolution is a confirmed resolution of a reply AI sent: the customer said it helped, or 7
// quiet days (silent). Billing reads them later (#262).
type AIAutoAnswerResolution struct {
	DraftID     string    `json:"draft_id"`
	Kind        string    `json:"kind"`
	ConfirmedAt time.Time `json:"confirmed_at"`
}

// SatisfactionSurvey is a rating request after a resolve and the customer's answer (#120): the link's
// token is never exported. AgentID is whom it counts for (the assignee when resolved), MessageID the
// request on the conversation's timeline.
type SatisfactionSurvey struct {
	ID             string     `json:"id"`
	ConversationID string     `json:"conversation_id"`
	StatusChangeID string     `json:"status_change_id"`
	AgentID        *string    `json:"agent_id"`
	MessageID      *string    `json:"message_id"`
	State          string     `json:"state"`
	CancelReason   *string    `json:"cancel_reason"`
	CancelledAt    *time.Time `json:"cancelled_at"`
	DueAt          time.Time  `json:"due_at"`
	SentAt         *time.Time `json:"sent_at"`
	ExpiresAt      *time.Time `json:"expires_at"`
	Rating         *string    `json:"rating"`
	Comment        *string    `json:"comment"`
	RatedAt        *time.Time `json:"rated_at"`
	Changed        bool       `json:"changed"`
	CreatedAt      time.Time  `json:"created_at"`
}

type AITriage struct {
	ID                 string          `json:"id"`
	ConversationID     string          `json:"conversation_id"`
	TaskID             *string         `json:"task_id"`
	Automatic          bool            `json:"automatic"`
	RequestedByAgentID *string         `json:"requested_by_agent_id"`
	RequestedByTokenID *string         `json:"requested_by_token_id"`
	Status             string          `json:"status"`
	TagIDs             []string        `json:"tag_ids"`
	Priority           *string         `json:"priority"`
	AssigneeAgentID    *string         `json:"assignee_agent_id"`
	Needs              json.RawMessage `json:"needs"`
	Reason             *string         `json:"reason"`
	Sources            json.RawMessage `json:"sources"`
	Base               json.RawMessage `json:"base"`
	Stale              json.RawMessage `json:"stale"`
	Model              *string         `json:"model"`
	Outcome            *string         `json:"outcome"`
	Applied            json.RawMessage `json:"applied"`
	AutoAppliedAt      *time.Time      `json:"auto_applied_at"`
	AutoApplied        json.RawMessage `json:"auto_applied"`
	Skipped            json.RawMessage `json:"skipped"`
	UndoneParts        json.RawMessage `json:"undone_parts"`
	Kept               json.RawMessage `json:"kept"`
	UndoneAt           *time.Time      `json:"undone_at"`
	UndoneByAgentID    *string         `json:"undone_by_agent_id"`
	CreatedAt          time.Time       `json:"created_at"`
	ReadyAt            *time.Time      `json:"ready_at"`
	DecidedAt          *time.Time      `json:"decided_at"`
	DecidedByAgentID   *string         `json:"decided_by_agent_id"`
}

// Attachment describes one file. Path is its location in the archive; StorageKey is where the
// server reads the bytes from and never leaves the server.
type Attachment struct {
	ID          string    `json:"id"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"content_type"`
	Size        int64     `json:"size"`
	SHA256      string    `json:"sha256"`
	CreatedAt   time.Time `json:"created_at"`
	Path        string    `json:"path"`
	StorageKey  string    `json:"-"`
}

type Message struct {
	ID             string                `json:"id"`
	ConversationID string                `json:"conversation_id"`
	AuthorAgentID  *string               `json:"author_agent_id"`
	AuthorName     *string               `json:"author_name"`
	Kind           string                `json:"kind"`
	Body           string                `json:"body"`
	BodyHTML       *string               `json:"body_html"`
	Origin         *domain.MessageOrigin `json:"origin"`
	EmailMessageID *string               `json:"email_message_id"`
	EmailMeta      json.RawMessage       `json:"email_meta"`
	// AgentRequestID names the agent request a person approved to send this reply.
	AgentRequestID *string `json:"agent_request_id"`
	// AIDraftID names the AI draft the reply was written from.
	AIDraftID *string `json:"ai_draft_id"`
	// CC is the list a reply was copied to; null when it copied no one.
	CC []string `json:"cc"`
	// ChannelID is the channel that carried it, ExternalID its id there, ChannelMeta what the channel knows of it.
	ChannelID   *string         `json:"channel_id"`
	ExternalID  *string         `json:"external_id"`
	ChannelMeta json.RawMessage `json:"channel_meta"`
	// DecisionBasis and DecisionRule say why a message from a channel is in this conversation: what the
	// channel's rules decided (match, default, person; new_thread, thread_key…). Null for the others.
	DecisionBasis *string `json:"decision_basis"`
	DecisionRule  *string `json:"decision_rule"`
	// Command is the channel command its collected batch named (a chat's "report a bug").
	Command *string `json:"command"`
	// GatheringID is the batch of a chat's intake it came from.
	GatheringID *string `json:"gathering_id"`
	// OtherContactID is the contact whose conversation a customer message was moved from; DetachedAt when a
	// chat message was taken back to the intake queue (it is out of the timeline, not deleted).
	OtherContactID    *string    `json:"other_contact_id"`
	DetachedAt        *time.Time `json:"detached_at"`
	DetachedByAgentID *string    `json:"detached_by_agent_id"`
	// IntakeReplyKind is what intake said a chat message added to its conversation (acknowledgement:
	// it kept a resolved conversation resolved).
	IntakeReplyKind *string `json:"intake_reply_kind"`
	// NoticeKind marks a reply the channel sent by itself (received, a reopen or help answer, a status
	// notice), not one of the team.
	NoticeKind *string `json:"notice_kind"`
	// AgentTokenID is the API token that wrote it (an AI agent's), with AuthorAgentID its owner; null
	// for one a person wrote.
	AgentTokenID *string      `json:"agent_token_id"`
	CreatedAt    time.Time    `json:"created_at"`
	Attachments  []Attachment `json:"attachments"`
}

// ConversationHead holds the fields of a conversation line that precede its messages.
type ConversationHead struct {
	ID         string  `json:"id"`
	ContactID  string  `json:"contact_id"`
	Subject    string  `json:"subject"`
	Status     string  `json:"status"`
	Priority   string  `json:"priority"`
	AssigneeID *string `json:"assignee_id"`
	Channel    string  `json:"channel"`
	ChannelID  *string `json:"channel_id"`
	// ChannelScope is the scope of its channel's type the first message came in (a chat's group).
	ChannelScope *string `json:"channel_scope"`
	// ReplyChannelID is the channel its replies were pinned to when its own channel cannot send.
	ReplyChannelID *string `json:"reply_channel_id"`
	// MergedIntoID is where its customer messages went when a move closed it as no new request.
	MergedIntoID *string `json:"merged_into_id"`
	// GroupID is the group it is in (groups.ndjson), null for none. GroupSource says who set or cleared
	// it last: import, person, token (an AI agent), rule or split; null when nobody did.
	GroupID     *string `json:"group_id"`
	GroupSource *string `json:"group_source"`
	// HelpCenterID is the help center it came in through (a web form or help chat that serves one);
	// null for email and the other channels.
	HelpCenterID *string                    `json:"help_center_id"`
	Origin       *domain.ConversationOrigin `json:"origin"`
	TagIDs       []string                   `json:"tag_ids"`
	CreatedAt    time.Time                  `json:"created_at"`
	UpdatedAt    time.Time                  `json:"updated_at"`
	// AssignedAt and AssignedByAgentID are when and by whom it was last assigned; null when nobody did.
	AssignedAt        *time.Time `json:"assigned_at"`
	AssignedByAgentID *string    `json:"assigned_by_agent_id"`
	// HeldAt is when it was held over the Free plan's monthly quota (hidden until an upgrade or the month
	// ends); null when it is not held.
	HeldAt *time.Time `json:"held_at"`
	// NumberSeries, Number and NumberYear number it; DisplayRef is the code its customer saw.
	NumberSeries string `json:"number_series"`
	Number       int64  `json:"number"`
	NumberYear   int    `json:"number_year"`
	DisplayRef   string `json:"display_ref"`
	// NumberFormat is the format its code was made with.
	NumberFormat string `json:"number_format"`
	// SLAApplies says response targets apply to it; SLA is its clocks as last counted.
	SLAApplies bool            `json:"sla_applies"`
	SLA        json.RawMessage `json:"sla"`
	// Fields are the values of its custom fields, a cleared one with a null value. The fields
	// themselves are in conversation-fields.ndjson.
	Fields []ConversationFieldValue `json:"fields"`
}

// ConversationFieldValue is one custom field of a conversation: text, a number, a date
// (YYYY-MM-DD) or a dropdown choice's label, with who wrote it last and from where.
type ConversationFieldValue struct {
	FieldID  string  `json:"field_id"`
	Name     string  `json:"name"`
	Type     string  `json:"type"`
	Value    *string `json:"value"`
	OptionID *string `json:"option_id"`
	// Source is person, token (an AI agent) or import.
	Source           string    `json:"source"`
	UpdatedByAgentID *string   `json:"updated_by_agent_id"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// ConversationField is a custom field of conversations, archived ones included.
type ConversationField struct {
	ID                string                    `json:"id"`
	Name              string                    `json:"name"`
	Type              string                    `json:"type"`
	RequiredOnClose   bool                      `json:"required_on_close"`
	Position          int                       `json:"position"`
	Options           []ConversationFieldOption `json:"options"`
	CreatedByAgentID  *string                   `json:"created_by_agent_id"`
	CreatedAt         time.Time                 `json:"created_at"`
	UpdatedAt         time.Time                 `json:"updated_at"`
	ArchivedAt        *time.Time                `json:"archived_at"`
	ArchivedByAgentID *string                   `json:"archived_by_agent_id"`
}

// ConversationFieldOption is one choice of a dropdown field.
type ConversationFieldOption struct {
	ID         string     `json:"id"`
	Label      string     `json:"label"`
	Position   int        `json:"position"`
	ArchivedAt *time.Time `json:"archived_at"`
}

// Group is a team group, archived ones included, with everyone in it, those removed, and those an
// import found in it who have no account yet. A conversation's group_id and a rule's name it.
type Group struct {
	ID                string         `json:"id"`
	Name              string         `json:"name"`
	Description       string         `json:"description"`
	CreatedByAgentID  *string        `json:"created_by_agent_id"`
	CreatedAt         time.Time      `json:"created_at"`
	UpdatedAt         time.Time      `json:"updated_at"`
	ArchivedAt        *time.Time     `json:"archived_at"`
	ArchivedByAgentID *string        `json:"archived_by_agent_id"`
	Members           []GroupMember  `json:"members"`
	Waiting           []GroupWaiting `json:"waiting"`
}

// GroupMember is one person of a group. Source is person, token (an AI agent) or import; RemovedAt is
// set for someone taken out, whom an import does not add again.
type GroupMember struct {
	AgentID   string     `json:"agent_id"`
	Source    string     `json:"source"`
	AddedAt   time.Time  `json:"added_at"`
	RemovedAt *time.Time `json:"removed_at"`
}

// GroupWaiting is someone the imported account has in the group: AgentID is the team member they
// became, null while they have no account.
type GroupWaiting struct {
	Source     string `json:"source"`
	ExternalID string `json:"external_id"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	// InactiveAtSource: the source had them as inactive at the last import.
	InactiveAtSource bool       `json:"inactive_at_source"`
	AgentID          *string    `json:"agent_id"`
	DismissedAt      *time.Time `json:"dismissed_at"`
}

// NumberSeries is a series conversations are numbered in.
type NumberSeries struct {
	Series    string `json:"series"`
	Format    string `json:"format"`
	Next      int64  `json:"next"`
	Start     int64  `json:"start"`
	StartYear *int   `json:"start_year"`
	// Formats are every format the series has had, which read the codes it gave.
	Formats   []string  `json:"formats"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// StatusChange is one change of a conversation's status (conversation_status_changes). Source is
// colliedesk or import; ActorAgentID is the person who changed it, when known.
type StatusChange struct {
	ID           string    `json:"id"`
	FromStatus   string    `json:"from_status"`
	ToStatus     string    `json:"to_status"`
	ChangedAt    time.Time `json:"changed_at"`
	ActorAgentID *string   `json:"actor_agent_id"`
	Source       string    `json:"source"`
	// Cause is who changed it: agent, token, customer, command, auto_close or import. ActorTokenID is
	// the API token of a token's change (ActorAgentID is then its owner), and Quiet a change made with
	// notify:false, which told the customer nothing.
	Cause        string  `json:"cause"`
	ActorTokenID *string `json:"actor_token_id"`
	Quiet        bool    `json:"quiet"`
}

// Conversation is one line of conversations.ndjson with everything that hangs off it.
type Conversation struct {
	ConversationHead
	Messages      []Message          `json:"messages"`
	TimeEntries   []domain.TimeEntry `json:"time_entries"`
	StatusChanges []StatusChange     `json:"status_changes"`
}

// Sink receives the records of one workspace in archive order: Workspace, then Agent*, Contact*,
// ContactMerge*, Tag*, ConversationField*, Group*, SavedReply*, SavedReplyVersion*, SavedView*, AgentRequest*, ImportJob*, ImportPerson*, ImportItem*, AIProvider*, AISlot*, AISettingsEvent*, AISourceConsent*, AIUsage*, AILookupServer*, AILookupCall*, AIProcedure*, AIProcedureVersion*, AIProcedureRun*, AIDraft*, AITriage*, AIChatSession*, LiveChat*, ResultsBaseline*, ResultsHistory*, AIAutomaticLimits*, ResponseTargets*, MigrationRequest*, AutofixInstallation*, AutofixRepo*, AutofixConnector*, Fix*, FixEvent*, Channel*, ChannelEvent*, ChannelAILevel*, ChannelInboundEvent*, ChannelThread*, ChannelThreadItem*, ChannelSender*, NumberSeries*, ConversationThreadItem*, ConversationThreadKey*, IntakeGathering*, IntakeDecision*, IntakeEvalRun*, MessageMove*, SavedReplyApplication*, AIBacktest*, then per conversation BeginConversation, Message*, EndConversation. A conversation is
// streamed message by message because one thread can be larger than any sensible page. Writer is the Sink that builds the archive.
type Sink interface {
	Workspace(Workspace) error
	Agent(Agent) error
	Role(Role) error
	AgentRole(AgentRole) error
	Contact(Contact) error
	ContactMerge(ContactMerge) error
	Tag(Tag) error
	ConversationField(ConversationField) error
	Group(Group) error
	SavedReply(SavedReply) error
	SavedReplyVersion(SavedReplyVersion) error
	SavedView(SavedView) error
	ArrivalRule(ArrivalRule) error
	ConversationRuleRun(ConversationRuleRun) error
	Webhook(Webhook) error
	KBTemplate(KBTemplate) error
	KBTemplateVersion(KBTemplateVersion) error
	KBCollection(KBCollection) error
	KBArticle(KBArticle) error
	KBArticleVersion(KBArticleVersion) error
	KBArticleTranslation(KBArticleTranslation) error
	KBArticleTranslationVersion(KBArticleTranslationVersion) error
	KBArticleDraft(KBArticleDraft) error
	KBImage(KBImage) error
	KBVideo(KBVideo) error
	KBFile(KBFile) error
	KBArticleAttachment(KBArticleAttachment) error
	KBMediaReplacement(KBMediaReplacement) error
	KBArticleVoteReset(KBArticleVoteReset) error
	KBArticleVote(KBArticleVote) error
	KBArticleView(KBArticleView) error
	KBArticleUse(KBArticleUse) error
	KBArticleRequestOpened(KBArticleRequestOpened) error
	KBRequestAvoided(KBRequestAvoided) error
	KBSearch(KBSearch) error
	KBReview(KBReview) error
	KBReviewReviewer(KBReviewReviewer) error
	KBArticleConflict(KBArticleConflict) error
	HelpCenter(HelpCenter) error
	AgentRequest(AgentRequest) error
	ImportJob(ImportJob) error
	ImportPerson(ImportPerson) error
	ImportItem(ImportItem) error
	AIProvider(AIProvider) error
	AISlot(AISlot) error
	AISettingsEvent(AISettingsEvent) error
	AISourceConsent(AISourceConsent) error
	AIUsage(AIUsage) error
	AILookupServer(AILookupServer) error
	AILookupCall(AILookupCall) error
	AIProcedure(AIProcedure) error
	AIProcedureVersion(AIProcedureVersion) error
	AIProcedureRun(AIProcedureRun) error
	AIDraft(AIDraft) error
	AITriage(AITriage) error
	AIAutoAnswerFeedback(AIAutoAnswerFeedback) error
	AIAutoAnswerResolution(AIAutoAnswerResolution) error
	SatisfactionSurvey(SatisfactionSurvey) error
	AIChatSession(AIChatSession) error
	LiveChat(LiveChat) error
	ResultsBaseline(ResultsBaseline) error
	ResultsHistory(ResultsHistory) error
	AIAutomaticLimits(AIAutomaticLimits) error
	ResponseTargets(ResponseTargets) error
	MigrationRequest(MigrationRequest) error
	AutofixInstallation(AutofixInstallation) error
	AutofixRepo(AutofixRepo) error
	AutofixConnector(AutofixConnector) error
	Fix(Fix) error
	FixEvent(FixEvent) error
	Channel(Channel) error
	ChannelEvent(ChannelEvent) error
	ChannelAILevel(ChannelAILevel) error
	ChannelInboundEvent(ChannelInboundEvent) error
	ChannelThread(ChannelThread) error
	ChannelThreadItem(ChannelThreadItem) error
	ChannelSender(ChannelSender) error
	NumberSeries(NumberSeries) error
	ConversationThreadItem(ConversationThreadItem) error
	ConversationThreadKey(ConversationThreadKey) error
	IntakeGathering(IntakeGathering) error
	IntakeDecision(IntakeDecision) error
	IntakeEvalRun(IntakeEvalRun) error
	MessageMove(MessageMove) error
	SavedReplyApplication(SavedReplyApplication) error
	AIBacktest(AIBacktest) error
	BeginConversation(ConversationHead) error
	Message(Message) error
	EndConversation(timeEntries []domain.TimeEntry, statusChanges []StatusChange) error
}

// Webhook is an address of another system that is told about conversations (docs/user/webhooks.md).
// Its signing secret is never exported, nor its delivery log.
type Webhook struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	URL              string     `json:"url"`
	Events           []string   `json:"events"`
	IncludeMessage   bool       `json:"include_message"`
	Enabled          bool       `json:"enabled"`
	OffReason        *string    `json:"off_reason"`
	OffAt            *time.Time `json:"off_at"`
	CreatedByAgentID *string    `json:"created_by_agent_id"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// ArrivalRule is a rule that routes a customer's message as it opens a conversation (docs/user/rules.md):
// its conditions, what it does, its place in the order, and when it went to the trash. A rule in the
// trash keeps the place it returns to.
type ArrivalRule struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Enabled    bool            `json:"enabled"`
	Position   int             `json:"position"`
	Match      string          `json:"match"`
	Conditions json.RawMessage `json:"conditions"`
	// Trigger is arrival or time; a rule after a wait (time) has WaitState and WaitHours, and counts
	// its hours from ActiveSince at the earliest (#867).
	Trigger          string     `json:"trigger"`
	WaitState        *string    `json:"wait_state"`
	WaitHours        *int       `json:"wait_hours"`
	ActiveSince      *time.Time `json:"active_since"`
	AssigneeID       *string    `json:"assignee_id"`
	TagIDs           []string   `json:"tag_ids"`
	Priority         *string    `json:"priority"`
	Status           *string    `json:"status"`
	GroupID          *string    `json:"group_id"`
	CreatedByAgentID *string    `json:"created_by_agent_id"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	DeletedAt        *time.Time `json:"deleted_at"`
	DeletedByAgentID *string    `json:"deleted_by_agent_id"`
}

// ConversationRuleRun is a rule that ran on a conversation: what it applied and skipped, or the error it
// failed with. RuleID is null once the rule is deleted for good; RuleName is its name then. A rule
// after a wait names the wait it ran for (WaitStartedAt) and its wait then; an arrival rule has none.
type ConversationRuleRun struct {
	ID             string          `json:"id"`
	ConversationID string          `json:"conversation_id"`
	RuleID         *string         `json:"rule_id"`
	RuleName       string          `json:"rule_name"`
	RanAt          time.Time       `json:"ran_at"`
	Outcome        string          `json:"outcome"`
	Applied        json.RawMessage `json:"applied"`
	Skipped        json.RawMessage `json:"skipped"`
	Error          *string         `json:"error"`
	WaitState      *string         `json:"wait_state"`
	WaitHours      *int            `json:"wait_hours"`
	WaitStartedAt  *time.Time      `json:"wait_started_at"`
}
