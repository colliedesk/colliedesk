package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/channels/helpchat"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// Settings → Help chat: everything that decides what customers see of the help chat, and the one switch
// that makes it live (docs/user/help-chat.md, docs/internals/ai-chat.md "Going live in one step").
// GET /api/v1/help-chat reads it; PUT /api/v1/help-chat/live turns on, in one transaction, the channel
// (added when there is none), AI chat and the help center, or pauses the channel.

// helpChatSuggestions is how many suggested questions the defaults write from the articles.
const helpChatSuggestions = 2

// aiChatProviderURL is where the AI chat's provider is chosen in the app.
const aiChatProviderURL = "/settings/ai#ai-chat-provider"

type helpChatBlocker struct {
	Code    string  `json:"code"`
	Message string  `json:"message"`
	Fix     *string `json:"fix"`
}

type helpChatHelpCenter struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Enabled   bool     `json:"enabled"`
	URL       string   `json:"url"`
	Locale    string   `json:"locale"`
	Languages []string `json:"languages"`
}

type helpChatAI struct {
	Active      bool    `json:"active"`
	Source      string  `json:"source"`
	Label       *string `json:"label"`
	Model       *string `json:"model"`
	OffReason   *string `json:"off_reason"`
	SettingsURL string  `json:"settings_url"`
}

type helpChatDefaults struct {
	Greeting    string   `json:"greeting"`
	Suggestions []string `json:"suggestions"`
}

type helpChatSetupBody struct {
	Live       bool                    `json:"live"`
	Channel    *channelDetailBody      `json:"channel"`
	Channels   []store.HelpChatChannel `json:"channels"`
	HelpCenter helpChatHelpCenter      `json:"help_center"`
	Articles   int                     `json:"articles"`
	AI         helpChatAI              `json:"ai"`
	Defaults   helpChatDefaults        `json:"defaults"`
	Blockers   []helpChatBlocker       `json:"blockers"`
}

type helpChatChanged struct {
	// ChannelID is the help chat the call turned on or off, so an undo that sends the whole changed
	// back acts on it, not on the default one.
	ChannelID           *string `json:"channel_id"`
	ChannelCreated      bool    `json:"channel_created"`
	ChannelTurnedOn     bool    `json:"channel_turned_on"`
	ChannelTurnedOff    bool    `json:"channel_turned_off"`
	AIChatTurnedOn      bool    `json:"ai_chat_turned_on"`
	AIChatTurnedOff     bool    `json:"ai_chat_turned_off"`
	HelpCenterTurnedOn  bool    `json:"help_center_turned_on"`
	HelpCenterTurnedOff bool    `json:"help_center_turned_off"`
}

// errHelpChatNotFound: channel_id names no help chat channel of this workspace.
var errHelpChatNotFound = errors.New("no help chat channel with that id")

// errHelpChatCenterMoved: the channel moved to another help center between reading its articles and
// locking it; the go-live reads them again.
var errHelpChatCenterMoved = errors.New("the help chat moved to another help center; try again")

// helpChatRefused stops a go-live before it changes anything: a missing permission or a blocker.
type helpChatRefused struct {
	permissions []string
	blocker     *helpChatBlocker
}

func (r *helpChatRefused) Error() string { return "the help chat cannot change" }

// lackingFor refuses a change of AI chat (aiChat) or the help center (helpCenter) the caller may not
// make, naming every permission it lacks in one refusal: one new token is then enough.
func lackingFor(who auth.Principal, aiChat, helpCenter bool) *helpChatRefused {
	var missing []string
	if aiChat && !who.Can(auth.PermAISettingsUpdate) {
		missing = append(missing, auth.PermAISettingsUpdate)
	}
	if helpCenter && !who.Can(auth.PermHelpCenterUpdate) {
		missing = append(missing, auth.PermHelpCenterUpdate)
	}
	if len(missing) == 0 {
		return nil
	}
	return &helpChatRefused{permissions: missing}
}

// helpChatState is what one transaction read of a help chat.
type helpChatState struct {
	channel     channels.Channel
	found       bool
	surface     helpchat.Surface
	center      domain.HelpCenterSummary
	languages   []string
	choice      ai.ChatChoice
	public      *store.ChannelPublic
	channelList []store.HelpChatChannel
}

// readHelpChat reads the help chat channel id ("" the default) and what it answers with, in tx.
func (a *API) readHelpChat(ctx context.Context, tx pgx.Tx, workspaceID, id string) (helpChatState, error) {
	var state helpChatState
	var err error
	if state.channel, state.found, err = a.store.HelpChatChannelIn(ctx, tx, workspaceID, id); err != nil {
		return state, err
	}
	if id != "" && !state.found {
		return state, errHelpChatNotFound
	}
	helpCenterID := ""
	if state.found {
		helpCenterID = state.channel.HelpCenterID
		if state.surface, err = helpchat.ReadSurface(ctx, tx, state.channel); err != nil {
			return state, err
		}
	}
	if state.center, state.languages, err = store.HelpChatHelpCenterIn(ctx, tx, workspaceID, helpCenterID); err != nil {
		return state, err
	}
	state.choice, err = a.ai.ChatChoiceIn(ctx, tx, workspaceID)
	return state, err
}

// helpChatSetup reads Settings → Help chat for the help chat channel id ("" the default one).
func (a *API) helpChatSetup(ctx context.Context, who auth.Principal, id string) (helpChatState, int, []string, error) {
	workspaceID := who.Workspace.ID
	var state helpChatState
	err := a.store.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var err error
		if state, err = a.readHelpChat(ctx, tx, workspaceID, id); err != nil {
			return err
		}
		if state.found {
			public, err := a.store.DescribeChannel(ctx, tx, state.channel)
			if err != nil {
				return err
			}
			state.public = &public
		}
		state.channelList, err = store.HelpChatChannelsIn(ctx, tx, workspaceID)
		return err
	})
	if err != nil {
		return state, 0, nil, err
	}
	articles, titles, err := a.ai.ChatArticles(ctx, workspaceID, state.center.ID, helpChatSuggestions)
	return state, articles, titles, err
}

// helpCenterLabel names a help center as people know it: its name, else its title, else the
// workspace's name, which its pages show then.
func helpCenterLabel(center domain.HelpCenterSummary, workspaceName string) string {
	switch {
	case center.Name != "":
		return center.Name
	case center.Title != "":
		return center.Title
	}
	return workspaceName
}

// helpChatGreeting is the greeting a help chat added by the switch starts with, in the help center's
// language, naming it as its pages do: its title, else the workspace.
func helpChatGreeting(center domain.HelpCenterSummary, workspaceName string) string {
	name := center.Title
	if name == "" {
		name = workspaceName
	}
	greeting := helpcenter.Fill(helpcenter.ChatWords(center.Locale).DefaultGreeting, "name", name)
	return cutRunes(greeting, helpchat.MaxGreeting)
}

// helpChatSuggestionsOf makes suggested questions of article titles: one line each, at most
// helpchat.MaxSuggestion characters.
func helpChatSuggestionsOf(titles []string) []string {
	suggestions := []string{}
	for _, title := range titles {
		if line := cutRunes(strings.Join(strings.Fields(title), " "), helpchat.MaxSuggestion); line != "" {
			suggestions = append(suggestions, line)
		}
	}
	return suggestions
}

// cutRunes shortens text to at most limit characters, ending it with an ellipsis when it cut.
func cutRunes(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return strings.TrimSpace(string([]rune(text)[:limit-1])) + "…"
}

// noAIModelBlocker says what fixes a chat no AI can answer.
func noAIModelBlocker(fix string) helpChatBlocker {
	message := "No AI can answer the chat: choose AI chat's provider in Settings → AI & agents → Features (" + aiChatProviderURL + "; colliedesk_ai_slot_set), " +
		"or turn on Answer live so the team answers. Nothing changed."
	switch fix {
	case ai.FixOperator:
		message = "This server has no AI for the chat: whoever runs it sets its AI provider (docs/self-host/environment-variables.md, AI provider), or turn on Answer live so the team answers. Nothing changed."
	case ai.FixServerOff:
		message = "The server's operator turned its AI off: ask whoever runs it, or turn on Answer live so the team answers. Nothing changed."
	}
	return helpChatBlocker{Code: "no_ai_model", Message: message, Fix: &fix}
}

func noArticlesBlocker() helpChatBlocker {
	fix := "write_article"
	return helpChatBlocker{Code: "no_articles", Fix: &fix,
		Message: "The chat answers only from published articles, and none is published: publish one in Knowledge base (colliedesk_kb_article_create). Nothing changed."}
}

// helpChatBlockers are what keep the chat from going live: a chat that answers live needs neither
// articles nor AI, since the team answers.
func helpChatBlockers(state helpChatState, articles int) []helpChatBlocker {
	blockers := []helpChatBlocker{}
	answersLive := state.found && state.surface.Live
	if articles == 0 && !answersLive {
		blockers = append(blockers, noArticlesBlocker())
	}
	if state.choice.Source == ai.SourceNone && !answersLive {
		blockers = append(blockers, noAIModelBlocker(state.choice.Fix))
	}
	return blockers
}

func (a *API) helpChatSetupBody(response http.ResponseWriter, request *http.Request, state helpChatState, articles int, titles []string) (helpChatSetupBody, bool) {
	centers := []domain.HelpCenterSummary{state.center}
	if !a.addressHelpCenters(response, request, centers) {
		return helpChatSetupBody{}, false
	}
	center := centers[0]
	choice := state.choice
	body := helpChatSetupBody{
		Live:     state.found && state.channel.Enabled && center.Enabled && (choice.Active || state.surface.Live),
		Channels: state.channelList,
		HelpCenter: helpChatHelpCenter{ID: center.ID, Name: helpCenterLabel(center, principal(request).Workspace.Name), Enabled: center.Enabled, URL: center.URL,
			Locale: center.Locale, Languages: state.languages},
		Articles: articles,
		AI: helpChatAI{Active: choice.Active, Source: choice.Source, Label: optionalText(choice.Label), Model: optionalText(choice.Model), OffReason: choice.OffReason,
			SettingsURL: aiChatProviderURL},
		Defaults: helpChatDefaults{Greeting: helpChatGreeting(center, principal(request).Workspace.Name), Suggestions: helpChatSuggestionsOf(titles)},
		Blockers: helpChatBlockers(state, articles),
	}
	for index := range body.Channels {
		if body.Channels[index].HelpCenterName == "" {
			body.Channels[index].HelpCenterName = principal(request).Workspace.Name
		}
	}
	if state.public != nil {
		detail := detailBody(a, *state.public)
		body.Channel = &detail
	}
	return body, true
}

func helpChatChannelParameter(response http.ResponseWriter, id string) bool {
	if id != "" && !uuidShape.MatchString(id) {
		writeError(response, http.StatusBadRequest, "invalid_request", "channel_id is a help chat channel's id (GET /api/v1/help-chat lists them in channels).")
		return false
	}
	return true
}

func writeHelpChatError(response http.ResponseWriter, err error) {
	if errors.Is(err, errHelpChatNotFound) {
		writeError(response, http.StatusNotFound, "not_found", "No help chat channel with that id in this workspace: GET /api/v1/help-chat lists them in channels.")
		return
	}
	writeStoreError(response, err)
}

func (a *API) getHelpChat(response http.ResponseWriter, request *http.Request) {
	id := request.URL.Query().Get("channel_id")
	if !helpChatChannelParameter(response, id) {
		return
	}
	state, articles, titles, err := a.helpChatSetup(request.Context(), principal(request), id)
	if err != nil {
		writeHelpChatError(response, err)
		return
	}
	if body, ok := a.helpChatSetupBody(response, request, state, articles, titles); ok {
		writeJSON(response, http.StatusOK, body)
	}
}

func (a *API) setHelpChatLive(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Live      *bool  `json:"live"`
		ChannelID string `json:"channel_id"`
		// Restore is the changed of the go-live being undone, sent back whole: only what it turned on
		// and the channel matter, the other flags are read and left.
		Restore *struct {
			helpChatChanged
		} `json:"restore"`
	}
	if err := decodeJSON(request, &input); err != nil || input.Live == nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send live (true: customers can chat; false: pause), and optionally channel_id and, with live false, restore.")
		return
	}
	if *input.Live && input.Restore != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "restore undoes a go-live: send it with live false.")
		return
	}
	if input.ChannelID == "" && input.Restore != nil && input.Restore.ChannelID != nil {
		input.ChannelID = *input.Restore.ChannelID
	}
	if !helpChatChannelParameter(response, input.ChannelID) {
		return
	}
	who := principal(request)
	// The route is decided by its body (byHandler): channels:update is the least every call needs.
	if !who.Can(auth.PermChannelsUpdate) {
		a.writePermissionMissing(response, request, who, auth.PermChannelsUpdate)
		return
	}
	workspaceID := who.Workspace.ID
	ctx := request.Context()
	var changed helpChatChanged
	var channelID string
	var err error
	for attempt := 0; ; attempt++ {
		// A go-live reads the articles before its transaction: ChatArticles takes connections of its
		// own, and taking them while holding the lock below leaves switches sent at once waiting on
		// each other for a connection once the pool is spent.
		var centerID string
		var articles int
		var titles []string
		if *input.Live {
			if centerID, err = a.helpChatCenter(ctx, workspaceID, input.ChannelID); err == nil {
				articles, titles, err = a.ai.ChatArticles(ctx, workspaceID, centerID, helpChatSuggestions)
			}
			if err != nil {
				break
			}
		}
		changed, channelID = helpChatChanged{}, input.ChannelID
		err = a.store.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
			// The type's lock first, then the help center's row, as adding a channel takes them: two
			// switches at once add one channel.
			if err := store.LockHelpChatsIn(ctx, tx, workspaceID); err != nil {
				return err
			}
			state, err := a.readHelpChat(ctx, tx, workspaceID, input.ChannelID)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `SELECT 1 FROM help_centers WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, workspaceID, state.center.ID); err != nil {
				return err
			}
			if *input.Live {
				if state.center.ID != centerID {
					return errHelpChatCenterMoved
				}
				return a.goLive(ctx, tx, who, request, state, articles, titles, &changed, &channelID)
			}
			// A pause turns the channel off; an undo only when the go-live turned it on (or added it).
			restore := input.Restore
			channel := restore == nil || restore.ChannelTurnedOn || restore.ChannelCreated
			return a.pauseHelpChat(ctx, tx, who, request, state, channel, restore != nil && restore.AIChatTurnedOn,
				restore != nil && restore.HelpCenterTurnedOn, &changed)
		})
		if !errors.Is(err, errHelpChatCenterMoved) || attempt == 2 {
			break
		}
	}
	var refused *helpChatRefused
	switch {
	case errors.As(err, &refused) && refused.blocker != nil:
		writeError(response, http.StatusConflict, refused.blocker.Code, refused.blocker.Message)
		return
	case errors.As(err, &refused):
		a.writePermissionMissing(response, request, who, refused.permissions...)
		return
	case errors.Is(err, errHelpChatNotFound):
		writeHelpChatError(response, err)
		return
	case errors.Is(err, ai.ErrNoChatModel):
		a.writeNoChatModel(ctx, response, workspaceID)
		return
	case err != nil:
		var field *channels.FieldError
		if errors.As(err, &field) || errors.Is(err, channels.ErrNotFound) {
			writeChannelError(response, err)
			return
		}
		writeAIError(response, err)
		return
	}
	if changed.ChannelCreated {
		if public, err := a.store.GetChannelPublic(ctx, workspaceID, channelID); err == nil {
			a.recordActivation(workspaceID, nil, public)
		}
	}
	state, articles, titles, err := a.helpChatSetup(ctx, who, channelID)
	if err != nil {
		writeHelpChatError(response, err)
		return
	}
	if body, ok := a.helpChatSetupBody(response, request, state, articles, titles); ok {
		writeJSON(response, http.StatusOK, map[string]any{"setup": body, "changed": changed})
	}
}

// helpChatCenter is the id of the help center the help chat channel id ("" the default) answers from.
func (a *API) helpChatCenter(ctx context.Context, workspaceID, id string) (string, error) {
	var center string
	err := a.store.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		state, err := a.readHelpChat(ctx, tx, workspaceID, id)
		center = state.center.ID
		return err
	})
	return center, err
}

// goLive turns on, in tx, what customers need to chat: the channel (added for the primary help center
// with the default greeting and suggested questions when there is none), AI chat unless the channel
// answers live, and the help center. It checks every permission and blocker before changing anything.
func (a *API) goLive(ctx context.Context, tx pgx.Tx, who auth.Principal, request *http.Request, state helpChatState, articles int, titles []string, changed *helpChatChanged, channelID *string) error {
	if blockers := helpChatBlockers(state, articles); len(blockers) > 0 {
		return &helpChatRefused{blocker: &blockers[0]}
	}
	answersLive := state.found && state.surface.Live
	// A chat already live (answered live without AI) is left as it is: the switch sent again changes
	// nothing. Otherwise AI chat goes on whenever there is an AI; answering live only spares a chat
	// that has none.
	live := state.found && state.channel.Enabled && state.center.Enabled && (state.choice.Active || answersLive)
	turnAIOn := !live && !state.choice.Active && state.choice.Source != ai.SourceNone
	turnHelpCenterOn := !state.center.Enabled
	if refused := lackingFor(who, turnAIOn, turnHelpCenterOn); refused != nil {
		return refused
	}
	actor := channelActor(request)
	on := true
	switch {
	case !state.found:
		config, err := json.Marshal(helpchat.ConfigValue{Greeting: stringPointer(helpChatGreeting(state.center, who.Workspace.Name)), Suggestions: slicePointer(helpChatSuggestionsOf(titles))})
		if err != nil {
			return err
		}
		channel, err := a.store.CreateChannelTx(ctx, tx, who.Workspace.ID, helpchat.Type, store.ChannelInput{Enabled: &on, Config: config}, actor)
		if err != nil {
			return err
		}
		*channelID, changed.ChannelCreated, changed.ChannelTurnedOn = channel.ID, true, true
	case !state.channel.Enabled:
		if _, err := a.store.UpdateChannelTx(ctx, tx, who.Workspace.ID, state.channel.ID, store.ChannelInput{Enabled: &on}, actor); err != nil {
			return err
		}
		*channelID, changed.ChannelTurnedOn = state.channel.ID, true
	default:
		*channelID = state.channel.ID
	}
	changed.ChannelID = stringPointer(*channelID)
	var err error
	if turnAIOn {
		if changed.AIChatTurnedOn, err = a.ai.TurnChatOnIn(ctx, tx, who.Workspace.ID, aiActor(request)); err != nil {
			return err
		}
	}
	if turnHelpCenterOn {
		if changed.HelpCenterTurnedOn, err = store.SetHelpCenterEnabledIn(ctx, tx, who.Workspace.ID, state.center.ID, true); err != nil {
			return err
		}
	}
	return nil
}

// pauseHelpChat turns the channel off in tx (channel), and, undoing a go-live, AI chat and the help
// center: each only when that go-live turned it on. AI chat is the workspace's, for its other chats too, so a pause alone keeps it.
func (a *API) pauseHelpChat(ctx context.Context, tx pgx.Tx, who auth.Principal, request *http.Request, state helpChatState, channel, aiChat, helpCenter bool,
	changed *helpChatChanged) error {
	if refused := lackingFor(who, aiChat, helpCenter); refused != nil {
		return refused
	}
	if state.found {
		changed.ChannelID = stringPointer(state.channel.ID)
	}
	if channel && state.found && state.channel.Enabled {
		off := false
		if _, err := a.store.UpdateChannelTx(ctx, tx, who.Workspace.ID, state.channel.ID, store.ChannelInput{Enabled: &off}, channelActor(request)); err != nil {
			return err
		}
		changed.ChannelTurnedOff = true
	}
	var err error
	if aiChat {
		if changed.AIChatTurnedOff, err = a.ai.TurnChatOffIn(ctx, tx, who.Workspace.ID, aiActor(request)); err != nil {
			return err
		}
	}
	if helpCenter {
		if changed.HelpCenterTurnedOff, err = store.SetHelpCenterEnabledIn(ctx, tx, who.Workspace.ID, state.center.ID, false); err != nil {
			return err
		}
	}
	return nil
}

func stringPointer(value string) *string { return &value }

func slicePointer(values []string) *[]string { return &values }
