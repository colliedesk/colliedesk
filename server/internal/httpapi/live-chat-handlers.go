package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/livechat"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// liveListWaitMost is the longest GET /api/v1/live-chats holds its answer.
const liveListWaitMost = 25

// liveCursorOldest: a cursor older than this counts as this old, as the inbox activity's does.
const liveCursorOldest = 10 * time.Minute

// listLiveChats is GET /api/v1/live-chats: the workspace's live chats, held up to wait seconds until one
// starts or changes. The call counts its caller as someone of the team around.
func (a *API) listLiveChats(response http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	var cursor *time.Time
	if raw := query.Get("cursor"); raw != "" {
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			writeError(response, http.StatusBadRequest, "invalid_request", "cursor must be an RFC 3339 timestamp: the now of the previous answer.")
			return
		}
		if oldest := a.now().Add(-liveCursorOldest); parsed.Before(oldest) {
			parsed = oldest
		}
		cursor = &parsed
	}
	wait := 0
	if raw := query.Get("wait"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > liveListWaitMost {
			writeError(response, http.StatusUnprocessableEntity, "invalid_wait", "wait is 0 to 25 seconds. Ask again with wait=25 or less; call again after each answer to keep listening.")
			return
		}
		wait = n
	}
	clientID := query.Get("client_id")
	if len(clientID) > 64 {
		writeError(response, http.StatusBadRequest, "invalid_request", "client_id is at most 64 characters.")
		return
	}
	ctx := request.Context()
	who := principal(request)
	workspaceID := who.Workspace.ID
	if err := a.store.AgentWaiting(ctx, workspaceID, who.SessionID, clientID); err != nil {
		writeStoreError(response, err)
		return
	}
	now := a.now()
	if wait > 0 {
		woken, err := a.liveHub.Subscribe(workspaceID, "")
		if errors.Is(err, livechat.ErrBusy) {
			response.Header().Set("Retry-After", "5")
			writeError(response, http.StatusServiceUnavailable, "busy", "The server holds as many waits as it can. Ask again in a few seconds.")
			return
		}
		defer a.liveHub.Unsubscribe(workspaceID, "", woken)
		_ = http.NewResponseController(response).SetWriteDeadline(time.Now().Add(liveWriteFor))
		chats, err := a.store.ActiveLiveChats(ctx, workspaceID, cursor)
		if err != nil {
			writeStoreError(response, err)
			return
		}
		if !liveListChangedSince(chats, cursor) {
			if _, err := livechat.Hold(ctx, woken, time.Duration(wait)*time.Second); err != nil {
				return
			}
			now = a.now()
		} else {
			a.writeLiveList(response, request, workspaceID, now, chats)
			return
		}
	}
	chats, err := a.store.ActiveLiveChats(ctx, workspaceID, cursor)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	a.writeLiveList(response, request, workspaceID, now, chats)
}

func (a *API) writeLiveList(response http.ResponseWriter, request *http.Request, workspaceID string, now time.Time, chats any) {
	on, err := a.store.LiveOn(request.Context(), workspaceID)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"now": now, "live_on": on, "chats": chats})
}

// liveListChangedSince reports whether the list holds something the caller has not seen: any chat
// without a cursor, else a chat asked for, answered or ended after it, or a visitor line after it.
func liveListChangedSince(chats []store.LiveChatItem, cursor *time.Time) bool {
	if cursor == nil {
		return len(chats) > 0
	}
	after := func(at *time.Time) bool { return at != nil && at.After(*cursor) }
	for _, chat := range chats {
		requested := chat.RequestedAt
		if after(&requested) || after(chat.AnsweredAt) || after(chat.EndedAt) {
			return true
		}
		for _, line := range chat.Lines {
			created := line.CreatedAt
			if after(&created) {
				return true
			}
		}
	}
	return false
}
