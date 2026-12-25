// Package helpchat is the help center's AI chat channel: end users ask on the help center's chat page,
// in the chat box of an article or in a widget on the workspace's own site, an AI answers from the
// published articles, and "Talk to a person" opens a conversation with the chat's transcript. Its
// configuration is help_chat_channels (what the chat says first, the questions it offers, what the
// admin adds to the AI's instructions, the sites that may embed it, whether it answers live). It is a
// fallback type (docs/internals/live-chat.md): a reply goes into the visitor's open chat while a live
// chat's visitor is there, and leaves by email otherwise, with email's rules. The AI part (turns, the articles it reads, limits, the chat's cookie) is the
// ai package's: this adapter holds the surface, the hand-off and where its routes mount.
package helpchat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/channels/webform"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// Type is the help chat channel's type.
const Type channels.Type = domain.ChannelHelpChat

// Tag marks every conversation a hand-off opens.
const Tag = "help-chat"

// Limits of the configuration, as help_chat_channels checks them.
const (
	MaxGreeting     = 300
	MaxSuggestions  = 4
	MaxSuggestion   = 120
	MaxInstructions = 2000
)

// NewConversationLimit caps the conversations hand-offs open per window, apart from email's ceiling.
const NewConversationLimit = 50

// PerAddress caps the hand-offs one address sends per window, whatever email it types.
const PerAddress = 5

// IdentitySession is the contact identity of a chat session on its channel: a reply reaches the
// visitor's open chat by it, also when they gave no email.
const IdentitySession = "help_chat_session"

// ScopeLive is the scope of the lines a visitor writes in a live chat.
const ScopeLive = "live"

// LinesPerSession caps the lines one live chat writes per window, apart from the hand-offs' limit.
const LinesPerSession = 120

// LineRunes caps one line of a live chat.
const LineRunes = 2000

// ThreadKeyPrefix names the chat a hand-off came from: a second hand-off of one chat joins its
// conversation.
const ThreadKeyPrefix = "chat-session:"

// Config is what the type needs of the server: the help center routes of the chat, built by the
// server around the ai package. Nil serves none.
type Config struct {
	HelpCenterRoutes    []channels.HelpCenterRoute
	HelpCenterAdditions func(kit channels.HelpCenterKit) func(ctx context.Context, at channels.HelpCenter) (channels.HelpCenterAdditions, error)
	// ChatActive reports, in the caller's transaction, whether the workspace's AI chat can answer now:
	// on, and its provider still offers its model. Nil reads only whether the feature is on.
	ChatActive func(ctx context.Context, tx pgx.Tx, workspaceID string) (bool, error)
}

// Adapter is the help chat channel type.
type Adapter struct{ config Config }

// New returns the help chat channel type.
func New(config Config) *Adapter { return &Adapter{config: config} }

func (a *Adapter) Definition() channels.Definition {
	return channels.Definition{Type: Type, Name: "Help chat", Guide: "help-chat.md", Capabilities: []string{"help_center_chat", "site_chat", "handoff", "live_chat"},
		ReplyTo: IdentitySession, RepliesVia: domain.ChannelEmail, Scopes: []string{ScopeLive},
		// An unknown, off or locked chat answers the same, so nothing can be probed.
		WhenOff: channels.OffRefuse,
		Defaults: channels.Settings{JoinPolicy: channels.JoinPolicy{Kind: channels.JoinAlwaysReopen}, DefaultTags: []string{Tag},
			RateLimits: channels.RateLimits{WindowSeconds: int(store.InboundRateWindow.Seconds()), PerSender: PerAddress, NewConversations: NewConversationLimit,
				Scope: channels.ScopeChannel},
			Scopes: map[string]channels.Scope{ScopeLive: {Mode: channels.ModeAll,
				RateLimits: &channels.ScopeRateLimits{WindowSeconds: int(store.InboundRateWindow.Seconds()), PerSender: LinesPerSession}}}},
		HelpCenterRoutes: a.config.HelpCenterRoutes, HelpCenterAdditions: a.config.HelpCenterAdditions}
}

func (a *Adapter) Config() channels.ConfigPart     { return config{chatActive: a.config.ChatActive} }
func (a *Adapter) Inbound() channels.InboundPart   { return inbound{} }
func (a *Adapter) Outbound() channels.OutboundPart { return outbound{} }

// ConfigValue is the help chat's configuration as the API takes it; a field left out is kept.
type ConfigValue struct {
	Greeting      *string   `json:"greeting,omitempty"`
	Suggestions   *[]string `json:"suggestions,omitempty"`
	Instructions  *string   `json:"instructions,omitempty"`
	WidgetOrigins *[]string `json:"widget_origins,omitempty"`
	Live          *bool     `json:"live,omitempty"`
}

// Surface is a help chat channel's configuration as the chat and the API read it.
type Surface struct {
	ChannelID     string   `json:"channel_id"`
	Enabled       bool     `json:"enabled"`
	Greeting      string   `json:"greeting"`
	Suggestions   []string `json:"suggestions"`
	Instructions  string   `json:"instructions"`
	WidgetOrigins []string `json:"widget_origins"`
	// Live: the team answers live in the chat after Talk to a person.
	Live bool `json:"live"`
}

type config struct {
	chatActive func(ctx context.Context, tx pgx.Tx, workspaceID string) (bool, error)
}

func fieldError(field, message string) error {
	return &channels.FieldError{Fields: map[string]string{field: message}, Message: message}
}

// clean trims a text and refuses control characters other than line breaks and tabs.
func clean(value string) (string, bool) {
	value = strings.TrimSpace(value)
	for _, r := range value {
		if r < 0x20 && r != '\n' && r != '\t' || r == 0x7f {
			return "", false
		}
	}
	return value, utf8.ValidString(value)
}

func (config) Validate(_ context.Context, _ pgx.Tx, _ string, current *channels.Channel, patch json.RawMessage) (channels.ConfigChange, error) {
	var value ConfigValue
	if len(patch) > 0 {
		if err := json.Unmarshal(patch, &value); err != nil {
			return channels.ConfigChange{}, &channels.FieldError{Message: "The configuration must be greeting, suggestions, instructions, widget_origins and live."}
		}
	}
	detail := map[string]any{}
	if value.Greeting != nil {
		greeting, ok := clean(*value.Greeting)
		if !ok || utf8.RuneCountInString(greeting) > MaxGreeting {
			return channels.ConfigChange{}, fieldError("greeting", fmt.Sprintf("Write a greeting of at most %d characters.", MaxGreeting))
		}
		value.Greeting, detail["greeting"] = &greeting, true
	}
	if value.Suggestions != nil {
		suggestions := []string{}
		for _, suggestion := range *value.Suggestions {
			suggestion, ok := clean(suggestion)
			if !ok || strings.ContainsAny(suggestion, "\n\t") || utf8.RuneCountInString(suggestion) > MaxSuggestion {
				return channels.ConfigChange{}, fieldError("suggestions", fmt.Sprintf("Each suggested question is one line of at most %d characters.", MaxSuggestion))
			}
			if suggestion != "" {
				suggestions = append(suggestions, suggestion)
			}
		}
		if len(suggestions) > MaxSuggestions {
			return channels.ConfigChange{}, fieldError("suggestions", fmt.Sprintf("At most %d suggested questions.", MaxSuggestions))
		}
		value.Suggestions, detail["suggestions"] = &suggestions, len(suggestions)
	}
	if value.Instructions != nil {
		instructions, ok := clean(*value.Instructions)
		if !ok || utf8.RuneCountInString(instructions) > MaxInstructions {
			return channels.ConfigChange{}, fieldError("instructions", fmt.Sprintf("Write instructions of at most %d characters.", MaxInstructions))
		}
		value.Instructions, detail["instructions"] = &instructions, true
	}
	if value.WidgetOrigins != nil {
		origins, err := webform.NormalizeOrigins(*value.WidgetOrigins)
		if err != nil {
			return channels.ConfigChange{}, fieldError("widget_origins", err.Error())
		}
		value.WidgetOrigins, detail["widget_origins"] = &origins, origins
	}
	if value.Live != nil {
		detail["live"] = *value.Live
	}
	if current != nil && len(detail) == 0 {
		return channels.ConfigChange{}, nil
	}
	return channels.ConfigChange{Value: value, Detail: detail}, nil
}

// Save writes what the change sets, keeping the rest.
func (config) Save(ctx context.Context, tx pgx.Tx, channel channels.Channel, change channels.ConfigChange) (channels.Event, error) {
	value, _ := change.Value.(ConfigValue)
	if _, err := tx.Exec(ctx, `INSERT INTO help_chat_channels(workspace_id,channel_id,greeting,suggestions,instructions,widget_origins,live)
		VALUES($1,$2,COALESCE($3,''),COALESCE($4,'{}'::text[]),COALESCE($5,''),COALESCE($6,'{}'::text[]),COALESCE($7,false))
		ON CONFLICT(workspace_id,channel_id) DO UPDATE SET greeting=COALESCE($3,help_chat_channels.greeting),
			suggestions=COALESCE($4,help_chat_channels.suggestions),instructions=COALESCE($5,help_chat_channels.instructions),
			widget_origins=COALESCE($6,help_chat_channels.widget_origins),live=COALESCE($7,help_chat_channels.live),updated_at=now()`,
		channel.WorkspaceID, channel.ID, value.Greeting, value.Suggestions, value.Instructions, value.WidgetOrigins, value.Live); err != nil {
		return channels.Event{}, fmt.Errorf("save help chat: %w", err)
	}
	// Turning live answers off ends the live chats going on the channel: their replies go by email.
	if value.Live != nil && !*value.Live {
		if _, err := tx.Exec(ctx, `UPDATE live_chats SET ended_at=now(),ended_by='expired' WHERE workspace_id=$1 AND channel_id=$2 AND ended_at IS NULL`,
			channel.WorkspaceID, channel.ID); err != nil {
			return channels.Event{}, fmt.Errorf("end the live chats: %w", err)
		}
	}
	return channels.Event{Kind: "config_changed", Detail: change.Detail}, nil
}

// ReadSurface reads a channel's configuration in a transaction of its workspace.
func ReadSurface(ctx context.Context, tx pgx.Tx, channel channels.Channel) (Surface, error) {
	surface := Surface{ChannelID: channel.ID, Enabled: channel.Enabled, Suggestions: []string{}, WidgetOrigins: []string{}}
	err := tx.QueryRow(ctx, `SELECT greeting,suggestions,instructions,widget_origins,live FROM help_chat_channels WHERE workspace_id=$1 AND channel_id=$2`,
		channel.WorkspaceID, channel.ID).Scan(&surface.Greeting, &surface.Suggestions, &surface.Instructions, &surface.WidgetOrigins, &surface.Live)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Surface{}, err
	}
	return surface, nil
}

func (config) Public(ctx context.Context, tx pgx.Tx, channel channels.Channel) (any, error) {
	return ReadSurface(ctx, tx, channel)
}

func (config) Summary(ctx context.Context, tx pgx.Tx, channel channels.Channel) (string, error) {
	surface, err := ReadSurface(ctx, tx, channel)
	if err != nil {
		return "", err
	}
	if len(surface.WidgetOrigins) == 0 {
		return "Help center", nil
	}
	return "Help center, " + strings.Join(surface.WidgetOrigins, ", "), nil
}

func (config) Credentials() []channels.CredentialSpec { return nil }

// ReasonAIChatOff: the channel is on but the workspace's AI chat feature is off or cannot run (the
// server's operator removed its provider or the chat's model) and it does not answer live, so the help
// center shows no chat.
const ReasonAIChatOff = "ai_chat_off"

// ReasonLiveNoEmail: the channel answers live, but no email channel of the workspace is on, so a
// reply to a visitor who left cannot go out.
const ReasonLiveNoEmail = "live_no_email"

func (c config) Status(ctx context.Context, tx pgx.Tx, channel channels.Channel) (channels.Status, error) {
	var on bool
	var err error
	if c.chatActive != nil {
		on, err = c.chatActive(ctx, tx, channel.WorkspaceID)
	} else {
		err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ai_slots WHERE workspace_id=$1 AND slot='chat' AND enabled)`, channel.WorkspaceID).Scan(&on)
	}
	if err != nil {
		return channels.Status{}, err
	}
	var live, email bool
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT live FROM help_chat_channels WHERE workspace_id=$1 AND channel_id=$2),false),
		EXISTS (SELECT 1 FROM channels WHERE workspace_id=$1 AND type=$3 AND enabled AND deleted_at IS NULL)`,
		channel.WorkspaceID, channel.ID, string(domain.ChannelEmail)).Scan(&live, &email); err != nil {
		return channels.Status{}, err
	}
	switch {
	case !on && !live:
		return channels.Status{State: channels.StateNeedsAttention, ReasonCode: ReasonAIChatOff}, nil
	case live && !email:
		return channels.Status{State: channels.StateNeedsAttention, ReasonCode: ReasonLiveNoEmail}, nil
	}
	return channels.Status{State: channels.StateWorking}, nil
}

func (config) Remove(ctx context.Context, tx pgx.Tx, channel channels.Channel) error {
	_, err := tx.Exec(ctx, `DELETE FROM help_chat_channels WHERE workspace_id=$1 AND channel_id=$2`, channel.WorkspaceID, channel.ID)
	return err
}

func (config) Snapshot(context.Context, pgx.Tx, channels.Channel) (any, error) { return nil, nil }

// Handoff is an end user's "Talk to a person": who they are (typed, never verified; on a channel that
// answers live the email may be left out), what they add, and the chat as the team reads it.
type Handoff struct {
	SessionID string `json:"session_id"`
	Email     string `json:"email"`
	Name      string `json:"name,omitempty"`
	Note      string `json:"note,omitempty"`
	// Chat is the AI chat, kept with the message (channel_meta.handoff) and never as the customer's words.
	Chat *HandoffChat `json:"chat,omitempty"`
	// Transcript is the chat as text, from hand-offs journaled before Chat: kept as one turn.
	Transcript string `json:"transcript,omitempty"`
	// FirstQuestion names the conversation.
	FirstQuestion string `json:"first_question,omitempty"`
	// Address is a hash of where the request came from (the client's address): the rate limits count
	// it, so typing another email each time does not get past them.
	Address string `json:"address"`
	// Press names one press of the form's button; a repeat of it is the duplicate of what it stored.
	Press string `json:"press,omitempty"`
}

// HandoffChat is the AI chat a hand-off carries (the contract's HelpChatHandoffMeta).
type HandoffChat struct {
	Question  *string         `json:"question"`
	Article   *HandoffLink    `json:"article"`
	Sources   []HandoffSource `json:"sources"`
	Turns     []HandoffTurn   `json:"turns"`
	SinceLast bool            `json:"since_last,omitempty"`
}

// HandoffLink is an article the chat was about.
type HandoffLink struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// HandoffSource is an article an answer cited; URL is nil for one the help center does not show.
type HandoffSource struct {
	Title string  `json:"title"`
	URL   *string `json:"url"`
}

// HandoffTurn is one message of the AI chat: from the customer or the AI.
type HandoffTurn struct {
	From string `json:"from"`
	Text string `json:"text"`
}

// Line is what a visitor writes in a live chat: it joins the chat's conversation as the customer's.
type Line struct {
	Kind      string `json:"kind"`
	SessionID string `json:"session_id"`
	Text      string `json:"text"`
	Press     string `json:"press,omitempty"`
}

// LineKind marks a Line among the hand-offs a channel receives.
const LineKind = "line"

// AskedForAPerson is a hand-off's message when the visitor wrote nothing and asked nothing.
const AskedForAPerson = "Asked for a person."

// AddressKey hashes a client's address for Handoff.Address: the journal never keeps the address itself.
func AddressKey(workspaceID, address string) string {
	sum := sha256.Sum256([]byte(workspaceID + "\x00" + address))
	return hex.EncodeToString(sum[:12])
}

type inbound struct{}

func (inbound) Mode() channels.IngestMode { return channels.Sync }

// Parse makes a message of a hand-off, or of a line a visitor writes in a live chat. The end user
// typed the address and nothing checked it.
func (inbound) Parse(_ context.Context, _ channels.Channel, _ any, raw channels.Raw) ([]channels.Inbound, error) {
	sentAt := raw.ReceivedAt
	if sentAt.IsZero() {
		sentAt = time.Now().UTC()
	}
	var line Line
	if err := json.Unmarshal(raw.JSON, &line); err == nil && line.Kind == LineKind {
		return parseLine(line, sentAt)
	}
	var handoff Handoff
	if err := json.Unmarshal(raw.JSON, &handoff); err != nil {
		return nil, fmt.Errorf("read help chat hand-off: %w", err)
	}
	address := strings.ToLower(strings.TrimSpace(handoff.Email))
	subject := "Help chat"
	first := strings.Join(strings.Fields(handoff.FirstQuestion), " ")
	if first != "" {
		if utf8.RuneCountInString(first) > 120 {
			first = string([]rune(first)[:119]) + "…"
		}
		subject += ": " + first
	}
	// The message is the customer's own words; the AI chat goes with it, folded, in its meta.
	text := strings.TrimSpace(handoff.Note)
	if text == "" {
		text = strings.TrimSpace(handoff.FirstQuestion)
	}
	if text == "" {
		text = AskedForAPerson
	}
	chat := handoff.Chat
	if chat == nil {
		chat = &HandoffChat{}
		if first != "" {
			chat.Question = &first
		}
		if transcript := strings.TrimSpace(handoff.Transcript); transcript != "" {
			chat.Turns = []HandoffTurn{{From: "customer", Text: transcript}}
		}
	}
	if chat.Sources == nil {
		chat.Sources = []HandoffSource{}
	}
	if chat.Turns == nil {
		chat.Turns = []HandoffTurn{}
	}
	meta, err := json.Marshal(map[string]any{"handoff": chat})
	if err != nil {
		return nil, err
	}
	externalID := ""
	if handoff.Press != "" {
		externalID = "press:" + handoff.Press
	}
	in := channels.Inbound{
		ExternalID: externalID,
		Sender:     channels.Sender{Identity: channels.Identity{Kind: channels.IdentityEmail, Value: address}, Name: strings.TrimSpace(handoff.Name), Email: address},
		Subject:    subject, Text: text, SentAt: sentAt, Meta: meta,
	}
	if handoff.SessionID != "" {
		key := ThreadKeyPrefix + handoff.SessionID
		in.Thread = channels.Thread{Keys: []string{key}, Record: []string{key}}
		// The chat's identity reaches the visitor's open chat, with or without an email.
		in.Sender.Identity = channels.Identity{Kind: IdentitySession, Value: handoff.SessionID}
		// A contact is never named by the chat's id: by the address's name, or "Website visitor".
		if in.Sender.Name == "" {
			in.Sender.Name = store.LiveVisitorName
			if at := strings.LastIndex(address, "@"); at > 0 {
				in.Sender.Name = address[:at]
			}
		}
	}
	if handoff.Address != "" {
		in.RateKey = "address:" + handoff.Address
	}
	return []channels.Inbound{in}, nil
}

// parseLine makes the customer's message of a live chat line, in the chat's conversation.
func parseLine(line Line, sentAt time.Time) ([]channels.Inbound, error) {
	text := strings.TrimSpace(line.Text)
	if line.SessionID == "" || text == "" {
		return nil, fmt.Errorf("read live chat line: no chat or no text")
	}
	if utf8.RuneCountInString(text) > LineRunes {
		text = string([]rune(text)[:LineRunes])
	}
	key := ThreadKeyPrefix + line.SessionID
	in := channels.Inbound{
		Sender:  channels.Sender{Identity: channels.Identity{Kind: IdentitySession, Value: line.SessionID}},
		Subject: "Help chat", Text: text, SentAt: sentAt, Scope: ScopeLive, Meta: json.RawMessage(`{"live":true}`),
		Thread:  channels.Thread{Keys: []string{key}, Record: []string{key}},
		RateKey: "session:" + line.SessionID,
	}
	if line.Press != "" {
		in.ExternalID = "line:" + line.Press
	}
	return []channels.Inbound{in}, nil
}
