package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/channels/helpchat"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/livechat"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// The visitor's side of a live chat (docs/internals/live-chat.md): routes of the help chat channel
// below the help center, found by the chat's cookie only, never by an id the browser sends. They call
// nothing outside the server (TestPublicPagesMakeNoExternalCall).

const (
	// liveHoldFor is the longest a visitor's GET /chat/live is held; half the time a chat counts as
	// open, at most, so a visitor who keeps polling never looks gone.
	liveHoldFor = 25 * time.Second
	// liveWriteFor bounds a held answer's write, past the server's write timeout.
	liveWriteFor = 30 * time.Second
	// liveLinesPerMinute bounds the lines one address writes; liveTypingEvery one chat's typing signals.
	liveLinesPerMinute = 20
	liveTypingEvery    = 2 * time.Second
	// liveEmailsPerMinute bounds the addresses one client gives.
	liveEmailsPerMinute = 5
	// liveHeldPerChat and liveHeldPerAddress bound the waits held at once.
	liveHeldPerChat    = 2
	liveHeldPerAddress = 4
)

// liveChatLimiters bound the visitors' live chat requests in this process.
type liveChatLimiters struct {
	lines, typing, emails *webFormLimiter
	mu                    sync.Mutex
	held                  map[string]int
}

func newLiveChatLimiters() *liveChatLimiters {
	return &liveChatLimiters{lines: newWindowLimiter(liveLinesPerMinute, webFormMaxKeys, time.Minute),
		typing: newWindowLimiter(1, webFormMaxKeys, liveTypingEvery), emails: newWindowLimiter(liveEmailsPerMinute, webFormMaxKeys, time.Minute),
		held: map[string]int{}}
}

// hold takes a place for a held wait of a chat from an address; release gives it back.
func (l *liveChatLimiters) hold(chat, address string) (release func(), ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	chatKey, addressKey := "chat:"+chat, "address:"+address
	if l.held[chatKey] >= liveHeldPerChat || l.held[addressKey] >= liveHeldPerAddress {
		return nil, false
	}
	l.held[chatKey]++
	l.held[addressKey]++
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		for _, key := range []string{chatKey, addressKey} {
			if l.held[key]--; l.held[key] <= 0 {
				delete(l.held, key)
			}
		}
	}, true
}

// liveSession is the browser's chat session, from its cookie; "" without one.
func (a *API) liveSession(c *helpChat) (string, error) {
	browser, token := c.browser()
	if token == "" {
		return "", nil
	}
	view, found, err := a.ai.ChatSessionOf(c.request.Context(), c.at.WorkspaceID, browser)
	if err != nil || !found {
		return "", err
	}
	return view.ID, nil
}

// helpChatLive is GET /chat/live: the browser's live chat, held up to liveHoldFor with wait=1 until
// something changes.
func (a *API) helpChatLive(c *helpChat) {
	ctx := c.request.Context()
	sessionID, err := a.liveSession(c)
	if err != nil {
		a.helpChatFailed(c, err)
		return
	}
	if sessionID == "" {
		c.response.WriteHeader(http.StatusNoContent)
		return
	}
	query := c.request.URL.Query()
	since, seen := liveTime(query.Get("since")), liveTime(query.Get("seen"))
	chat, found, err := a.store.LiveChatOf(ctx, c.at.WorkspaceID, sessionID)
	if err != nil {
		a.helpChatFailed(c, err)
		return
	}
	if !found {
		c.response.WriteHeader(http.StatusNoContent)
		return
	}
	if err := a.store.VisitorSeen(ctx, c.at.WorkspaceID, sessionID, seen); err != nil {
		a.helpChatFailed(c, err)
		return
	}
	if query.Get("wait") == "1" && chat.State != store.LiveEnded {
		release, ok := a.live.hold(sessionID, clientAddress(c.request, a.config.TrustedProxies))
		if !ok {
			c.response.Header().Set("Retry-After", "5")
			writeError(c.response, http.StatusTooManyRequests, "rate_limited", "Too many waits at once from this chat. Ask again in a moment.")
			return
		}
		defer release()
		// Registered before the read, so a write committed between the read and the wait still wakes it.
		woken, err := a.liveHub.Subscribe(c.at.WorkspaceID, chat.ConversationID)
		if errors.Is(err, livechat.ErrBusy) {
			c.response.Header().Set("Retry-After", "5")
			writeError(c.response, http.StatusServiceUnavailable, "busy", "The chat is busy. Ask again in a few seconds.")
			return
		}
		defer a.liveHub.Unsubscribe(c.at.WorkspaceID, chat.ConversationID, woken)
		_ = http.NewResponseController(c.response).SetWriteDeadline(time.Now().Add(liveWriteFor))
		messages, err := a.store.LiveTimeline(ctx, c.at.WorkspaceID, chat.ConversationID, chat.HandoffAt(), since, chat.HandoffID)
		if err != nil {
			a.helpChatFailed(c, err)
			return
		}
		if !newerThan(messages, since) {
			if _, err := livechat.Hold(ctx, woken, min(liveHoldFor, store.LiveVisitorHere/2)); err != nil {
				return
			}
			if err := a.store.VisitorSeen(ctx, c.at.WorkspaceID, sessionID, nil); err != nil {
				a.helpChatFailed(c, err)
				return
			}
		}
	}
	a.writeLive(c, sessionID)
}

// writeLive answers the live chat as it is now.
func (a *API) writeLive(c *helpChat, sessionID string) {
	ctx := c.request.Context()
	cursor := a.now()
	chat, found, err := a.store.LiveChatOf(ctx, c.at.WorkspaceID, sessionID)
	if err != nil {
		a.helpChatFailed(c, err)
		return
	}
	if !found {
		c.response.WriteHeader(http.StatusNoContent)
		return
	}
	messages, err := a.store.LiveTimeline(ctx, c.at.WorkspaceID, chat.ConversationID, chat.HandoffAt(), liveTime(c.request.URL.Query().Get("since")), chat.HandoffID)
	if err != nil {
		a.helpChatFailed(c, err)
		return
	}
	var agent any
	if chat.AgentName != "" {
		agent = map[string]string{"name": chat.AgentName}
	}
	var email any
	if chat.Email != "" {
		email = chat.Email
	}
	writeJSON(c.response, http.StatusOK, map[string]any{"state": chat.State, "agent": agent, "agent_typing": chat.AgentTyping,
		"reply_minutes": chat.ReplyMinutes, "email": email, "messages": messages, "cursor": cursor, "retry_ms": 0})
}

func liveTime(value string) *time.Time {
	if value == "" {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return nil
	}
	parsed = parsed.UTC()
	return &parsed
}

// newerThan reports whether a line is newer than the cursor (every line is, without one).
func newerThan(lines []store.LiveLine, since *time.Time) bool {
	for _, line := range lines {
		if since == nil || line.At.After(*since) {
			return true
		}
	}
	return false
}

// helpChatLiveLine is POST /chat/live/messages: a line the visitor writes joins the conversation through
// the shared ingest, as the customer's message.
func (a *API) helpChatLiveLine(c *helpChat) {
	var input struct {
		Text  string `json:"text"`
		Press string `json:"press"`
	}
	if err := json.NewDecoder(io.LimitReader(c.request.Body, 32<<10)).Decode(&input); err != nil {
		writeError(c.response, http.StatusBadRequest, "invalid_request", "The body must be a JSON object with text.")
		return
	}
	text := strings.TrimSpace(input.Text)
	if text == "" || utf8.RuneCountInString(text) > helpchat.LineRunes || len(input.Press) > 64 {
		fields := map[string]string{"text": "Write a message of at most 2,000 characters."}
		writeJSON(c.response, http.StatusUnprocessableEntity, map[string]any{"error": errorBody(c.response, map[string]any{
			"code": "validation_failed", "message": fields["text"], "fields": fields})})
		return
	}
	ctx := c.request.Context()
	if allowed, wait := a.live.lines.allow(clientAddress(c.request, a.config.TrustedProxies)+"|"+c.at.WorkspaceID, a.now()); !allowed {
		c.response.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeError(c.response, http.StatusTooManyRequests, "rate_limited", "Too many messages. Wait a moment and send again.")
		return
	}
	sessionID, chat, ok := a.runningLive(c)
	if !ok {
		return
	}
	body, err := json.Marshal(helpchat.Line{Kind: helpchat.LineKind, SessionID: sessionID, Text: text, Press: input.Press})
	if err != nil {
		a.helpChatFailed(c, err)
		return
	}
	at := a.now()
	results, err := c.kit.Receive(ctx, c.channel, []channels.Raw{{JSON: body, ReceivedAt: at}})
	switch {
	case errors.Is(err, channels.ErrChannelOff), errors.Is(err, domain.ErrMailboxClosed):
		c.at.NotFound(c.response)
		return
	case errors.Is(err, store.ErrRateLimited):
		c.response.Header().Set("Retry-After", strconv.Itoa(int(store.InboundRateWindow.Seconds())))
		writeError(c.response, http.StatusTooManyRequests, "rate_limited", "Too many messages in this chat. Try again later.")
		return
	case err != nil:
		a.helpChatFailed(c, err)
		return
	}
	messageID := ""
	for _, result := range results {
		if result.MessageID != nil {
			messageID = *result.MessageID
		}
	}
	if messageID == "" {
		a.helpChatFailed(c, errors.New("the live chat line stored no message"))
		return
	}
	if err := a.store.VisitorSeen(ctx, c.at.WorkspaceID, sessionID, nil); err != nil {
		a.helpChatFailed(c, err)
		return
	}
	if err := a.store.NotifyLive(ctx, c.at.WorkspaceID, chat.ConversationID); err != nil {
		a.helpChatFailed(c, err)
		return
	}
	writeJSON(c.response, http.StatusCreated, store.LiveLine{ID: messageID, From: "visitor", Text: text, At: at.UTC()})
}

// runningLive is the browser's session and its live chat, while one is going; otherwise it answers 409
// not_live and ok is false.
func (a *API) runningLive(c *helpChat) (string, store.LiveChatOfVisitor, bool) {
	sessionID, err := a.liveSession(c)
	if err != nil {
		a.helpChatFailed(c, err)
		return "", store.LiveChatOfVisitor{}, false
	}
	var chat store.LiveChatOfVisitor
	found := false
	if sessionID != "" {
		if chat, found, err = a.store.LiveChatOf(c.request.Context(), c.at.WorkspaceID, sessionID); err != nil {
			a.helpChatFailed(c, err)
			return "", chat, false
		}
	}
	if !found || chat.State == store.LiveEnded {
		writeError(c.response, http.StatusConflict, "not_live", "This chat has no live chat. Ask for a person first, or start a new chat.")
		return "", chat, false
	}
	return sessionID, chat, true
}

// helpChatLiveTyping is POST /chat/live/typing: the team sees the visitor typing for a few seconds.
func (a *API) helpChatLiveTyping(c *helpChat) {
	sessionID, _, ok := a.runningLive(c)
	if !ok {
		return
	}
	if allowed, _ := a.live.typing.allow(sessionID, a.now()); allowed {
		if err := a.store.VisitorTyping(c.request.Context(), c.at.WorkspaceID, sessionID); err != nil {
			a.helpChatFailed(c, err)
			return
		}
	}
	c.response.WriteHeader(http.StatusNoContent)
}

// helpChatLiveEmail is POST /chat/live/email: where replies reach the visitor after they leave.
func (a *API) helpChatLiveEmail(c *helpChat) {
	var input struct {
		Email string `json:"email"`
		Name  string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(c.request.Body, 16<<10)).Decode(&input); err != nil {
		writeError(c.response, http.StatusBadRequest, "invalid_request", "The body must be a JSON object with an email.")
		return
	}
	submission, fields := validateWebForm(input.Email, "", "")
	if fields == nil {
		fields = map[string]string{}
	}
	input.Name = strings.Join(strings.Fields(input.Name), " ")
	if utf8.RuneCountInString(input.Name) > 120 {
		fields["name"] = "Name is too long: at most 120 characters."
	}
	if len(fields) > 0 {
		writeJSON(c.response, http.StatusUnprocessableEntity, map[string]any{"error": errorBody(c.response, map[string]any{
			"code": "validation_failed", "message": webFormFieldsMessage(fields), "fields": fields})})
		return
	}
	if allowed, wait := a.live.emails.allow(clientAddress(c.request, a.config.TrustedProxies)+"|"+c.at.WorkspaceID, a.now()); !allowed {
		c.response.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeError(c.response, http.StatusTooManyRequests, "rate_limited", "Too many requests. Wait a moment and try again.")
		return
	}
	sessionID, _, ok := a.runningLive(c)
	if !ok {
		return
	}
	address, err := a.store.SetLiveChatEmail(c.request.Context(), c.at.WorkspaceID, sessionID, submission.Email, input.Name)
	switch {
	case errors.Is(err, store.ErrNotLive):
		writeError(c.response, http.StatusConflict, "not_live", "This chat has no live chat. Ask for a person first, or start a new chat.")
		return
	case errors.Is(err, store.ErrLiveEmailSet):
		writeError(c.response, http.StatusConflict, "email_set", "This chat already has an email address. To change it, write it in the chat and the team will update it.")
		return
	case err != nil:
		a.helpChatFailed(c, err)
		return
	}
	writeJSON(c.response, http.StatusOK, map[string]string{"email": address})
}
