// Package channels is the frame every channel type plugs into (docs/internals/channels.md). A channel
// is one way customers reach a workspace; its type is an Adapter of exactly three parts: its
// configuration, the parser that turns what arrives into Inbound messages, and the sender that hands
// a reply to the outside. Everything else is shared and knows no type: the ingest pipeline (the only
// writer of conversations, contacts and messages from a channel), the outbox, the journal of raw
// events, and the API, MCP and web pages.
//
// This package holds only the types and the registry, so the store, the pipeline and every adapter
// can import it. Adding a type is one adapter package and one line in channels/registry.
package channels

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Type names a channel type, as channel_types.type and conversations.channel hold it.
type Type string

// Channel is one channel row as the frame and the adapters see it.
type Channel struct {
	ID, WorkspaceID string
	Type            Type
	Name            string
	Enabled         bool
	// Settings are the channel's effective rules: its type's defaults with what the channel stores over them.
	Settings        Settings
	ExternalAccount string
	CreatedAt       time.Time
	UpdatedAt       time.Time
	DisabledAt      *time.Time
	DeletedAt       *time.Time
	// IsDefault marks the channel of its type that answers what names no channel.
	IsDefault bool
	// ProcessingPausedAt is set while the channel's processing is paused: what arrives waits in its
	// journal, nothing is decided or sent.
	ProcessingPausedAt *time.Time
	// HelpCenterID is the help center a help chat or web form serves; empty serves the primary (and
	// is always empty for another type).
	HelpCenterID string
}

// Live is whether the channel was not removed.
func (c Channel) Live() bool { return c.DeletedAt == nil }

// Join policies: when a message whose thread matches a conversation joins it.
const (
	// JoinAlwaysReopen joins the matching conversation and reopens it when resolved or closed.
	JoinAlwaysReopen = "always_reopen"
	// JoinWithinDays joins a resolved or closed conversation only within Days of its last change;
	// later a new conversation starts.
	JoinWithinDays = "within_days"
	// JoinNever opens a new conversation for every message.
	JoinNever = "never"
	// JoinOpenOnly joins only an open or pending conversation: a resolved or closed one is never added to,
	// whatever matched it (a reply, the place's thread, AI intake); a new conversation starts instead. Only a
	// reopen command naming the conversation reopens it.
	JoinOpenOnly = "open_only"
)

// JoinsOnlyOpen says the policy never adds a message to a resolved or closed conversation.
func (p JoinPolicy) JoinsOnlyOpen() bool { return p.Kind == JoinOpenOnly }

// JoinPolicy says when a message joins the conversation its thread matches.
type JoinPolicy struct {
	Kind string `json:"kind"`
	Days int    `json:"days,omitempty"`
}

// Rate limit scopes for new conversations.
const (
	ScopeWorkspace = "workspace"
	ScopeChannel   = "channel"
)

// RateLimits bound what one channel stores per window. Zero means no limit.
type RateLimits struct {
	WindowSeconds int `json:"window_seconds"`
	// PerSender caps the messages one sender (Inbound.Sender.Identity) stores on the channel per window.
	PerSender int `json:"per_sender"`
	// NewConversations caps the conversations opened per window: by every channel of the workspace
	// (ScopeWorkspace) or by this channel (ScopeChannel).
	NewConversations int    `json:"new_conversations"`
	Scope            string `json:"scope"`
}

// Window is the rate limit window.
func (r RateLimits) Window() time.Duration { return time.Duration(r.WindowSeconds) * time.Second }

// Command actions.
const (
	// ActionOpen opens a conversation with the command's tags and priority (the default).
	ActionOpen = "open"
	// ActionCancel throws away what is being collected.
	ActionCancel = "cancel"
	// ActionReopen adds the message to the conversation the customer names (Intent.Ref).
	ActionReopen = "reopen"
	// ActionConfirm sends what the customer is writing now, where a scope asks before it opens
	// (Gather.ConfirmSeconds); with nothing being written it is an ordinary message.
	ActionConfirm = "confirm"
	// ActionHelp answers with the channel's guide (Notices.Help): it opens nothing and is no part of a
	// request being written.
	ActionHelp = "help"
)

// Command matches.
const (
	// MatchFuzzy compares a message's first words folded (FoldText) and forgives one wrong letter of a
	// phrase of five letters or more (the default).
	MatchFuzzy = "fuzzy"
	// MatchWords compares them folded and forgives no wrong letter, only a missing or doubled space
	// between the words of the phrase.
	MatchWords = "words"
	// MatchExact compares the whole message, with its accents, in any case.
	MatchExact = "exact"
)

// Command is a command customers type at the start of a message, as a workspace sets it up: its
// phrases come only from the channel's settings, never from a list built into the server.
type Command struct {
	Action string `json:"action,omitempty"`
	// Match is how its phrases are compared with a message (MatchFuzzy when empty).
	Match    string   `json:"match,omitempty"`
	Phrases  []string `json:"phrases,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Priority string   `json:"priority,omitempty"`
	// AskDescription, where messages are collected, answers the command alone (no words after it, no
	// file) by asking for a description: the request opens only once it has one.
	AskDescription string `json:"ask_description,omitempty"`
}

// Notice kinds, as their messages are marked (notice_kind).
const (
	NoticeReceived       = "received"
	NoticeUnmatched      = "unmatched"
	NoticeAskConfirm     = "ask_confirm"
	NoticeCancelled      = "cancelled"
	NoticeAskDescription = "ask_description"
	NoticeExpired        = "expired"
	// NoticeReopenNotFound answers a reopen command whose code names no conversation of the customer's
	// (mistyped, someone else's, another group's): the same words whatever the reason.
	NoticeReopenNotFound = "reopen_not_found"
	// NoticeReopenLegacy answers a reopen command naming a code of the system before (below where the
	// channel's series was taken over), with the new conversation it opened instead.
	NoticeReopenLegacy = "reopen_legacy"
	// NoticeReopened and NoticeReopenNoted answer a reopen command that found its conversation: resolved or
	// closed, it opened again; still open or pending, it took the message.
	NoticeReopened    = "reopened"
	NoticeReopenNoted = "reopen_noted"
	// NoticeHelp answers a help command with the channel's guide.
	NoticeHelp = "help"
	// NoticeStatusPending, NoticeStatusResolved and NoticeStatusClosed tell a customer the team changed
	// their conversation's status; one the team opens again is told with NoticeReopened.
	NoticeStatusPending  = "status_pending"
	NoticeStatusResolved = "status_resolved"
	NoticeStatusClosed   = "status_closed"
)

// Notices are the messages a channel sends the customer by itself; an empty text is off.
type Notices struct {
	// Received answers the first message of a new conversation.
	Received string `json:"received,omitempty"`
	// Unmatched answers, in its chat, a message a scope with unmatched notice opens nothing for.
	Unmatched string `json:"unmatched,omitempty"`
	// UnmatchedEverySeconds is the least time between two unmatched notices of one chat (one customer
	// writing on, or a bot answering the notice); 0 answers every message. Merge fills in the default.
	UnmatchedEverySeconds *int `json:"unmatched_every_seconds,omitempty"`
	// AskConfirm asks whether a request being written is complete (Gather.ConfirmSeconds).
	AskConfirm string `json:"ask_confirm,omitempty"`
	// Cancelled says a cancel command threw away the request being written.
	Cancelled string `json:"cancelled,omitempty"`
	// Expired tells a customer their request waiting for a description expired (Gather.ExpireSeconds).
	Expired string `json:"expired,omitempty"`
	// ReopenNotFound and ReopenLegacy answer a reopen command (NoticeReopenNotFound, NoticeReopenLegacy).
	ReopenNotFound string `json:"reopen_not_found,omitempty"`
	ReopenLegacy   string `json:"reopen_legacy,omitempty"`
	Reopened       string `json:"reopened,omitempty"`
	ReopenNoted    string `json:"reopen_noted,omitempty"`
	// Help answers a help command (NoticeHelp).
	Help string `json:"help,omitempty"`
	// StatusPending, StatusResolved and StatusClosed tell the customer the team set the conversation to
	// that status (NoticeStatusPending…); empty is quiet. Reopened (above) tells them it is open again.
	StatusPending  string `json:"status_pending,omitempty"`
	StatusResolved string `json:"status_resolved,omitempty"`
	StatusClosed   string `json:"status_closed,omitempty"`
	// HelpEverySeconds is the least time between two help notices of one chat; 0 answers each help.
	// Merge fills in the default.
	HelpEverySeconds *int `json:"help_every_seconds,omitempty"`
}

// DefaultUnmatchedEverySeconds is how long a chat waits for its next unmatched notice when the channel
// sets nothing.
const DefaultUnmatchedEverySeconds = 300

// DefaultHelpEverySeconds is how long a chat waits for its next help notice when the channel sets nothing.
const DefaultHelpEverySeconds = 300

// NoticePlaceholders are the {name} placeholders each notice kind may use, which the frame fills when it
// sends the notice. A placeholder of no list is refused when the settings are saved.
var NoticePlaceholders = map[string][]string{NoticeReceived: {"ref"}, NoticeUnmatched: {}, NoticeAskConfirm: {}, NoticeCancelled: {},
	NoticeAskDescription: {}, NoticeExpired: {}, NoticeReopenNotFound: {"ref"}, NoticeReopenLegacy: {"ref", "old_ref"},
	NoticeReopened: {"ref"}, NoticeReopenNoted: {"ref"}, NoticeHelp: {},
	NoticeStatusPending: {"ref", "subject"}, NoticeStatusResolved: {"ref", "subject"}, NoticeStatusClosed: {"ref", "subject"}}

// noticePlaceholder is how a placeholder is written: {name}, lower case letters and underscores.
var noticePlaceholder = regexp.MustCompile(`\{([a-z_]+)\}`)

// UnknownPlaceholder is the first placeholder of text that a notice of kind may not use, "" when none.
func UnknownPlaceholder(kind, text string) string {
	for _, match := range noticePlaceholder.FindAllStringSubmatch(text, -1) {
		if !slices.Contains(NoticePlaceholders[kind], match[1]) {
			return match[0]
		}
	}
	return ""
}

// RenderNotice fills the placeholders of a notice's text with values; one without a value is left out.
func RenderNotice(text string, values map[string]string) string {
	return noticePlaceholder.ReplaceAllStringFunc(text, func(placeholder string) string {
		return values[placeholder[1:len(placeholder)-1]]
	})
}

// Settings are a channel's rules for what arrives and what leaves. They never hold a secret.
type Settings struct {
	JoinPolicy JoinPolicy `json:"join_policy"`
	// AutoCloseHours closes a conversation that stayed resolved this long (wall-clock, from its resolve or
	// the customer's last message after it); nil or 0 never.
	AutoCloseHours    *int     `json:"auto_close_hours,omitempty"`
	DefaultTags       []string `json:"default_tags,omitempty"`
	DefaultPriority   string   `json:"default_priority,omitempty"`
	DefaultAssigneeID string   `json:"default_assignee_id,omitempty"`
	// NumberSeries is the series of the workspace the conversations it opens are numbered in (empty: the
	// default one, "#n").
	NumberSeries string             `json:"number_series,omitempty"`
	RateLimits   RateLimits         `json:"rate_limits"`
	Commands     map[string]Command `json:"commands,omitempty"`
	Notices      Notices            `json:"notices,omitempty"`
	// Review holds a collected message that named no command for a person to decide (hold_reason review).
	Review bool `json:"review,omitempty"`
	// Scopes change these rules for one kind of conversation of the type (a chat's one-to-one messages
	// and its groups); the keys are the type's Definition.Scopes.
	Scopes map[string]Scope `json:"scopes,omitempty"`
}

// Scope modes.
const (
	// ModeAll makes every message of the scope a customer message (the default).
	ModeAll = "all"
	// ModeCommands opens a conversation only for a message that names a command; others join an
	// open conversation or what is being collected, or are archived.
	ModeCommands = "commands"
)

// Gather is a scope's collecting window, in seconds.
type Gather struct {
	QuietSeconds int `json:"quiet_seconds"`
	MaxSeconds   int `json:"max_seconds"`
	// PreCommandSeconds takes what a sender said this long before a command into the command's batch
	// (a screenshot sent just before "report a bug"), unless the batch named a command of its own. 0: a
	// command always starts a batch of its own.
	PreCommandSeconds int `json:"pre_command_seconds,omitempty"`
	// ConfirmSeconds asks before a commanded batch opens (a one-to-one request written over several
	// messages): once the customer is quiet, the channel sends Notices.AskConfirm and waits this long; a
	// confirm command opens it at once, more messages join it and ask again, silence opens it. 0 asks not.
	ConfirmSeconds int `json:"confirm_seconds,omitempty"`
	// ExpireSeconds throws away a request still waiting for its description (Command.AskDescription) this
	// long after the customer's last message; their next message is told so (Notices.Expired). 0 keeps it.
	ExpireSeconds int `json:"expire_seconds,omitempty"`
}

// Unmatched rules of a scope that opens conversations only on a command.
const (
	// UnmatchedJoinOpen joins a message that names no command to its sender's open or pending
	// conversation on the channel when there is exactly one; otherwise the message is kept unresolved.
	UnmatchedJoinOpen = "join_open"
	// UnmatchedNotice keeps a message that names no command in its chat and answers it there with the
	// channel's unmatched notice.
	UnmatchedNotice = "notice"
)

// Scope is the rules of one scope; a field left out keeps the channel's.
type Scope struct {
	Mode       string      `json:"mode,omitempty"`
	JoinPolicy *JoinPolicy `json:"join_policy,omitempty"`
	Gather     *Gather     `json:"gather,omitempty"`
	Review     *bool       `json:"review,omitempty"`
	// CutOnCommand: a command closes what its sender was collecting and starts a batch of its own (the
	// default); false adds it to the batch being collected (a one-to-one chat composing a request).
	CutOnCommand *bool `json:"cut_on_command,omitempty"`
	// Unmatched is what a commands-only scope does with a message that names no command and continues
	// nothing being collected: empty joins the open conversation its thread finds, else keeps it;
	// UnmatchedJoinOpen joins the sender's only open conversation on the channel.
	Unmatched string `json:"unmatched,omitempty"`
	// RateLimits, when set, replaces the channel's per-sender limit and window for the scope's messages
	// (a live chat counts its lines per session, apart from the hand-offs); the ceiling of new
	// conversations stays the channel's. Nil keeps the channel's limits.
	RateLimits *ScopeRateLimits `json:"rate_limits,omitempty"`
}

// ScopeRateLimits are a scope's own per-sender limit: at most PerSender messages in WindowSeconds.
type ScopeRateLimits struct {
	WindowSeconds int `json:"window_seconds"`
	PerSender     int `json:"per_sender"`
}

// Cuts says a command starts a batch of its own in this scope.
func (s Scope) Cuts() bool { return s.CutOnCommand == nil || *s.CutOnCommand }

// ForScope returns the rules of a scope: the channel's with what the scope sets over them.
func (s Settings) ForScope(scope string) (Settings, Scope) {
	rules, ok := s.Scopes[scope]
	if !ok || scope == "" {
		return s, Scope{Mode: ModeAll}
	}
	if rules.Mode == "" {
		rules.Mode = ModeAll
	}
	merged := s
	if rules.JoinPolicy != nil {
		merged.JoinPolicy = *rules.JoinPolicy
	}
	if rules.Review != nil {
		merged.Review = *rules.Review
	}
	return merged, rules
}

// Merge returns s with every field override sets replacing it; override is JSON a channel stores.
func (s Settings) Merge(override json.RawMessage) (Settings, error) {
	// s is a type's defaults, shared by every channel of the type: decoding writes into the maps and the
	// slice it finds, so it decodes into copies of them.
	merged := s
	merged.DefaultTags = slices.Clone(s.DefaultTags)
	merged.Commands = maps.Clone(s.Commands)
	merged.Scopes = maps.Clone(s.Scopes)
	if len(override) > 0 {
		if err := json.Unmarshal(override, &merged); err != nil {
			return Settings{}, err
		}
	}
	if merged.Notices.UnmatchedEverySeconds == nil {
		every := DefaultUnmatchedEverySeconds
		merged.Notices.UnmatchedEverySeconds = &every
	}
	if merged.Notices.HelpEverySeconds == nil {
		every := DefaultHelpEverySeconds
		merged.Notices.HelpEverySeconds = &every
	}
	return merged, nil
}

// When a channel is off, a type either keeps what arrives for a person to open later (the default)
// or refuses it the way it refuses an unknown address.
const (
	OffHold   = "hold"
	OffRefuse = "refuse"
)

// Definition is what a type declares about itself. It is data: the frame reads it, never the type's name.
type Definition struct {
	Type Type
	// Identified says the type's messages carry the channel's id of them, so the same message
	// delivered twice is stored once. A form post has none: two posts are two messages.
	Identified bool
	// SharedIdentity says a customer is the same on every channel of the type (an email address), so
	// the type's default channel answers the conversations of one that was removed.
	SharedIdentity bool
	// Name is the name a new channel of the type gets when none is given.
	Name string
	// Guide is the type's page of the user guide, a file of docs/user.
	Guide string
	// Capabilities are fixed codes the web app turns into words: what the channel can carry.
	Capabilities []string
	// FileLimits bound the files the frame fetches for the type's events (MediaSource).
	FileLimits FileLimits
	// Scopes are the keys of Settings.Scopes the type gives its messages (Inbound.Scope).
	Scopes []string
	// IntakeScopes are the scopes where AI may decide what a message is (open a conversation, join
	// one, or not a request): a chat's, where messages are collected first (each has a Gather in
	// Defaults). A type without them (email, a web form) keeps its rules and has no intake.
	IntakeScopes []string
	// SharedScopes are the scopes where several customers write in one place (a chat's groups): there,
	// a reply to another customer's message is no evidence of which request it belongs to.
	SharedScopes []string
	// RepliesVia names the type that carries this type's replies when it sends none itself. A type that
	// sends and names one too is a fallback type: its own sender delivers while it can reach the
	// customer now (its channel live and on, an address of its ReplyTo kind, Prepare not answering
	// DeliveryFallback), and the carrier delivers otherwise, with the carrier's rules. Its replies are
	// shown as leaving through the carrier (ChannelRef.RepliesVia).
	RepliesVia Type
	// CarriesOtherReplies makes the type carry the replies of conversations that came through no
	// channel that sends (one a team member started, an import, a problem report).
	CarriesOtherReplies bool
	// ReplyTo is the identity kind a reply is addressed to (IdentityEmail, or a kind of the type's
	// contact identities). A customer without one gets no delivery on the channel.
	ReplyTo string
	// ActivationEvent is the product event a channel of the type records when it is connected or moved
	// to another account (its summary changed); empty records none.
	ActivationEvent string
	// WhenOff is OffHold or OffRefuse.
	WhenOff  string
	Defaults Settings
	// Routes are the type's own HTTP entry points (a webhook) and admin actions, mounted by the API.
	Routes []Route
	// HelpCenterRoutes are the type's pages and calls on every address of a workspace's help center
	// (a chat), mounted by the help center below its root once the help center was found open.
	HelpCenterRoutes []HelpCenterRoute
	// HelpCenterAdditions, when set, says what the type adds to the help center's own pages now.
	HelpCenterAdditions func(kit HelpCenterKit) func(ctx context.Context, at HelpCenter) (HelpCenterAdditions, error)
	// Tools are the MCP tools of the type's own admin actions.
	Tools []ToolSpec
	// Files are the public files the type serves below a directory of its own under /api/v1 (a
	// provider's site verification file), by names a mux pattern cannot hold.
	Files []File
}

// Route is one HTTP route of a type, mounted under /api/v1 with its token tier.
type Route struct {
	Method, Path string
	// Public routes take no session (a webhook authenticates itself); others need a signed-in admin.
	Public bool
	// Permission names the token permission the route needs; empty for a public route.
	Permission string
	// AlwaysAsk makes an agent token's call a request a person approves.
	AlwaysAsk bool
	Handler   func(kit RouteKit) http.HandlerFunc
}

// File is a public file of a type: GET and HEAD of /api/v1 + Dir + "/" + a name Name matches, answered
// before the mux, because a Go mux wildcard is a whole segment ("zalo_verifier{code}.html" is not a
// pattern) and a wildcard segment below /channels/<type>/ would collide with /channels/{id}/<literal>.
// Like a type's Routes it is outside Routes() and the token tiers: no session and no token reaches it.
// A name Serve does not find, another method and every other path go on to the mux, so they answer
// exactly as a path the server does not have.
type File struct {
	Dir   string
	Name  *regexp.Regexp
	Serve func(kit RouteKit) func(ctx context.Context, name string) (PublicFile, bool, error)
}

// PublicFile is the body of a File and how long a cache may keep it.
type PublicFile struct {
	ContentType string
	Body        []byte
	MaxAge      time.Duration
}

// RouteKit is what the API gives a type's route.
type RouteKit interface {
	// Receive runs raw events of a channel through the pipeline.
	Receive(ctx context.Context, channel Channel, raws []Raw) ([]IngestResult, error)
	// FindChannel finds a live channel of the route's type by its external account.
	FindChannel(ctx context.Context, externalAccount string) (Channel, bool, error)
	// WriteError writes the API's error body.
	WriteError(w http.ResponseWriter, status int, code, message string)
	// Credential opens a secret of a channel of the route's type (a webhook's signing key); found is
	// false when none is stored.
	Credential(ctx context.Context, channel Channel, name string) (value string, found bool, err error)
	// InWorkspace runs fn in a transaction of a channel's workspace (the type records what it saw of a
	// delivery in its own table).
	InWorkspace(ctx context.Context, channel Channel, fn func(pgx.Tx) error) error
	// SiteVerificationHeld says whether a live channel of the route's type, in any workspace, holds a
	// provider's site verification code (public by nature); only the yes or no leaves the lookup.
	SiteVerificationHeld(ctx context.Context, code string) (bool, error)
}

// HelpCenterRoute is one route of a type on the help center: Path is below the help center's root
// ("/chat", "/chat/turns/{turn_id}"), on its own host name, below /help/<slug> and on its custom
// domain alike. A help center host never reaches /api/v1, so what a type serves to the visitors of a
// help center is mounted here.
type HelpCenterRoute struct {
	Method, Path string
	Handler      func(kit HelpCenterKit) HelpCenterHandler
}

// HelpCenterHandler answers a request to a help center route, at the open help center it reached.
type HelpCenterHandler func(response http.ResponseWriter, request *http.Request, at HelpCenter)

// HelpCenter is the open help center a request reached: on, and its workspace not locked.
type HelpCenter struct {
	WorkspaceID, Slug, Name string
	// HelpCenterID is the help center of the workspace the request reached; Primary says it is the
	// primary one, which a channel with no help center serves.
	HelpCenterID string
	Primary      bool
	Trial        bool
	// Address is the help center's public address, without a trailing slash; Base is the path its own
	// links start with: "" on a host name of its own, /help/<slug> on the app's origin.
	Address, Base string
	// NotFound writes the answer of a help center that does not exist or is off: the same status,
	// headers and bytes, so a route of a channel that is off tells nothing more.
	NotFound func(response http.ResponseWriter)
	// Look is how the help center's own pages look, for a page of the type to look the same.
	Look HelpCenterLook
	// Languages are the languages besides the primary one that customers see; their pages are below
	// <Base>/<locale>.
	Languages []string
}

// HelpCenterLook is a help center's frame as its pages show it: language, title, address of its home
// and search, its style sheets (site.css, then the brand sheet), favicon and logo, and the brand's
// accent colors as #rrggbb ("" when the brand sets no color).
type HelpCenterLook struct {
	Lang, SiteTitle, Home, SearchURL string
	Style, BrandStyle, Favicon       string
	LightOnly, NoIndex               bool
	LogoURL, LogoAlt                 string
	LogoWidth, LogoHeight            int
	Accent, AccentInk                string
}

// HelpCenterAdditions are what a type adds to the help center's own pages while it is on: a link in the
// header and on the home page (Ask AI), and on article pages a style sheet, a script and a button of
// its own (a chat box). Paths are below the help center's root. Version changes with them and is part
// of the pages' ETag, so a page cached before the type turned on or off is not served again.
type HelpCenterAdditions struct {
	Link, LinkLabel             string
	ArticleStyle, ArticleScript string
	ArticleBox                  bool
	// BoxConfig is what the article's box needs (JSON), put in its data-config attribute.
	BoxConfig string
	Version   string
}

// HelpCenterKit is what the API gives a type's help center route.
type HelpCenterKit interface {
	RouteKit
	// Channel finds a live channel of the route's type that serves the help center at: the one with
	// id, or when id is empty the type's default if it serves at, else its oldest channel that does. A
	// channel of another workspace, type or help center is not found.
	Channel(ctx context.Context, at HelpCenter, id string) (Channel, bool, error)
}

// ToolSpec is an MCP tool of a type's own action, in neutral terms the MCP server translates.
type ToolSpec struct {
	Name, Description string
	// Method and Path name the Route the tool calls.
	Method, Path string
	InputSchema  json.RawMessage
}

// Adapter is a channel type: exactly three parts and its definition.
type Adapter interface {
	Definition() Definition
	Config() ConfigPart
	Inbound() InboundPart
	// Outbound is nil when the type sends nothing (Definition.RepliesVia names who does).
	Outbound() OutboundPart
}

// Status states a channel can be in. off and not_connected are the frame's; an adapter reports
// working or needs_attention with a reason code.
const (
	StateWorking = "working"
	// StateWaiting is the frame's for a working channel on which nothing has arrived yet.
	StateWaiting        = "waiting"
	StateOff            = "off"
	StateNeedsAttention = "needs_attention"
	StateNotConnected   = "not_connected"
	// StateRemoved is a removed channel's, shown only where removed channels are listed.
	StateRemoved = "removed"
	// ReasonNoMessageYet is the reason of StateWaiting.
	ReasonNoMessageYet = "no_message_yet"
)

// Status is a channel's state with a fixed reason code the web app explains.
type Status struct {
	State      string `json:"state"`
	ReasonCode string `json:"reason_code,omitempty"`
	Message    string `json:"message,omitempty"`
}

// RemoveFollowUp is the optional part of a ConfigPart whose type has something to undo outside once a
// channel is removed (revoking a grant at a provider): BeforeRemove reads what it needs in the removing
// transaction, and the frame runs after once that transaction committed.
type RemoveFollowUp interface {
	BeforeRemove(ctx context.Context, tx pgx.Tx, channel Channel) (after func(context.Context), err error)
}

// ConfigChange is a validated change of a channel's own configuration, to be saved by the same adapter.
type ConfigChange struct {
	Value any
	// Name is what a new channel is called when no name is given and its type has a channel already
	// (an email channel's support address); empty for the type's name with a number.
	Name string
	// ExternalAccount, when not nil, replaces the channel's external account.
	ExternalAccount *string
	// Detail is recorded in the channel's history; never a secret.
	Detail map[string]any
	// ActorAgentID and ActorTokenID are who saves the change, for what Save changes beyond the channel.
	ActorAgentID, ActorTokenID string
}

// Event is what a saved change adds to the channel's history.
type Event struct {
	Kind   string
	Detail map[string]any
}

// FieldError is a validation error of one configuration field.
type FieldError struct {
	Fields  map[string]string
	Message string
	// Code is the API error code; empty is invalid_request.
	Code string
}

func (e *FieldError) Error() string { return e.Message }

// CredentialSpec names a secret the type keeps sealed in channel_credentials.
type CredentialSpec struct {
	Name, Label string
}

// ConfigPart is the type's configuration: its own table, validated and saved by the frame's one
// Configure path, whichever route asked.
type ConfigPart interface {
	// Validate reads a patch (the type's configuration schema in contracts/openapi.yaml). current is
	// nil when the channel is being created.
	Validate(ctx context.Context, tx pgx.Tx, workspaceID string, current *Channel, patch json.RawMessage) (ConfigChange, error)
	// Save writes the change to the type's table for the channel, created or not.
	Save(ctx context.Context, tx pgx.Tx, channel Channel, change ConfigChange) (Event, error)
	// Public is the configuration the API shows; never a secret.
	Public(ctx context.Context, tx pgx.Tx, channel Channel) (any, error)
	// Summary is the one line under the channel's name (an address, an origin).
	Summary(ctx context.Context, tx pgx.Tx, channel Channel) (string, error)
	Credentials() []CredentialSpec
	// Status is working or needs_attention; the frame reports off and not_connected itself.
	Status(ctx context.Context, tx pgx.Tx, channel Channel) (Status, error)
	// Remove deletes the type's own rows of a channel being removed.
	Remove(ctx context.Context, tx pgx.Tx, channel Channel) error
	// Snapshot reads what Parse needs of the type's own tables (a map of chat groups), read-only and
	// never a secret; nil when it needs nothing.
	Snapshot(ctx context.Context, tx pgx.Tx, channel Channel) (any, error)
}
