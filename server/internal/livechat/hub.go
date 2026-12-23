// Package livechat wakes the long-polls of live chat (docs/internals/live-chat.md): a visitor's
// GET /chat/live and the team's GET /api/v1/live-chats hold their request until a writer notifies
// their conversation or workspace. It also wakes a request waiting for an AI draft (key draft:<id>). One process holds one LISTEN connection; a waiter holds no
// database connection while it waits, and reads again under the workspace's row-level security once
// woken, so a notification carries ids only and wakes at worst a waiter that then finds nothing new.
package livechat

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/store"
)

// MaxWaiters caps the requests one process holds; one more is refused (ErrBusy).
const MaxWaiters = 5000

// ErrBusy refuses a wait past MaxWaiters: the route answers 503 with Retry-After.
var ErrBusy = errors.New("too many live chat waits at once")

// Listener is what the hub listens through: database.DB.ListenPayload.
type Listener interface {
	ListenPayload(ctx context.Context, channel string, deliver func(payload string)) error
}

// Hub holds the waiters of a process.
type Hub struct {
	listener Listener
	max      int
	mu       sync.Mutex
	waiters  map[string]map[chan struct{}]struct{}
	count    int
	ready    chan struct{}
	once     sync.Once
}

// New returns a hub on listener; Run must run for notifications to wake anyone (waiters still end at
// their timeout without it).
func New(listener Listener) *Hub {
	return &Hub{listener: listener, max: MaxWaiters, waiters: map[string]map[chan struct{}]struct{}{}, ready: make(chan struct{})}
}

// WithMax returns the hub with another cap, for tests.
func (h *Hub) WithMax(n int) *Hub {
	h.max = n
	return h
}

// Ready is closed once the hub listens for the first time.
func (h *Hub) Ready() <-chan struct{} { return h.ready }

// Waiting is how many requests the hub holds now.
func (h *Hub) Waiting() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.count
}

// Run listens until ctx ends. A lost connection is listened again after a backoff (1 s, doubling to
// 30 s); every waiter is woken each time the LISTEN is in place again, as it may have missed something.
func (h *Hub) Run(ctx context.Context) {
	backoff := time.Second
	for {
		started := time.Now()
		err := h.listener.ListenPayload(ctx, store.LiveNotifyChannel, h.deliver)
		if ctx.Err() != nil {
			h.wakeAll()
			return
		}
		slog.Warn("live chat listener lost its connection", "error", err)
		h.wakeAll()
		if time.Since(started) > time.Minute {
			backoff = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func (h *Hub) deliver(payload string) {
	if payload == "" {
		// Ready comes last: a waiter that subscribes once the hub is ready has missed nothing, so it is not woken.
		h.wakeAll()
		h.once.Do(func() { close(h.ready) })
		return
	}
	workspace, conversation, found := strings.Cut(payload, ":")
	if !found || workspace == "" {
		return
	}
	// An AI draft's notification wakes only the request waiting for that draft, never the team's live
	// chat list.
	if strings.HasPrefix(conversation, "draft:") {
		h.wake(payload)
		return
	}
	h.wake(workspace + ":")
	if conversation != "" {
		h.wake(payload)
	}
}

func (h *Hub) wake(key string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.waiters[key] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (h *Hub) wakeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, set := range h.waiters {
		for ch := range set {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
}

// Wait holds until a writer notifies the conversation (conversationID "" waits for anything of the
// workspace: the team's list), timeout passes, or ctx ends. woken is false on a timeout. A waiter past
// the cap gets ErrBusy at once.
func (h *Hub) Wait(ctx context.Context, workspaceID, conversationID string, timeout time.Duration) (bool, error) {
	ch, err := h.Subscribe(workspaceID, conversationID)
	if err != nil {
		return false, err
	}
	defer h.Unsubscribe(workspaceID, conversationID, ch)
	return Hold(ctx, ch, timeout)
}

// Subscribe registers a waiter before its caller reads, so nothing committed between the read and the
// wait is missed: the channel then holds one wake-up already. Unsubscribe must follow.
func (h *Hub) Subscribe(workspaceID, conversationID string) (chan struct{}, error) {
	key := workspaceID + ":" + conversationID
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.count >= h.max {
		return nil, ErrBusy
	}
	ch := make(chan struct{}, 1)
	if h.waiters[key] == nil {
		h.waiters[key] = map[chan struct{}]struct{}{}
	}
	h.waiters[key][ch] = struct{}{}
	h.count++
	return ch, nil
}

// Unsubscribe removes a waiter Subscribe registered.
func (h *Hub) Unsubscribe(workspaceID, conversationID string, ch chan struct{}) {
	key := workspaceID + ":" + conversationID
	h.mu.Lock()
	defer h.mu.Unlock()
	if set := h.waiters[key]; set != nil {
		if _, ok := set[ch]; ok {
			delete(set, ch)
			h.count--
		}
		if len(set) == 0 {
			delete(h.waiters, key)
		}
	}
}

// Hold waits on a channel Subscribe returned: woken is false on a timeout.
func Hold(ctx context.Context, ch chan struct{}, timeout time.Duration) (bool, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ch:
		return true, nil
	case <-timer.C:
		return false, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}
