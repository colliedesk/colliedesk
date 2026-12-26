package helpchat

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// Why a help chat reply leaves by email instead (MessageDelivery.via_reason).
const (
	FallbackVisitorLeft = "visitor_left"
	FallbackFiles       = "files"
	FallbackCC          = "cc"
	FallbackNotSeen     = "not_seen"
)

// seenCheckEvery is how often the outbox asks whether the open chat showed a reply, until
// store.LiveUnseenFor passes and it is emailed.
const seenCheckEvery = 5 * time.Second

// outbound delivers a reply into the visitor's open chat: the chat reads it on its next poll (the
// reply's transaction wakes the poll), and the outbox marks it sent once the chat showed it, or hands
// it to email when the chat did not in store.LiveUnseenFor. Send makes no call outside the server.
type outbound struct{}

// deliveryMeta is what a chat delivery keeps for Send.
type deliveryMeta struct {
	SessionID string `json:"session_id"`
}

// Prepare delivers the reply in the chat when the conversation has a live chat whose visitor is here,
// on a channel that answers live, and the reply carries no copies and no files; it answers
// DeliveryFallback (email) in every other case. The first reply delivered in the chat answers it.
func (outbound) Prepare(ctx context.Context, tx pgx.Tx, request channels.PrepareRequest) (channels.Prepared, error) {
	host, ok := request.Host.(*store.Store)
	if !ok {
		return channels.Prepared{Status: channels.DeliveryFallback, Code: channels.FallbackNotLive}, nil
	}
	fallback := func(code string) (channels.Prepared, error) {
		return channels.Prepared{Status: channels.DeliveryFallback, Code: code}, nil
	}
	var live, files bool
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT live FROM help_chat_channels WHERE workspace_id=$1 AND channel_id=$2),false),
		EXISTS (SELECT 1 FROM attachments WHERE workspace_id=$1 AND message_id=NULLIF($3,'')::uuid)`, request.WorkspaceID, request.Channel.ID, request.MessageID).Scan(&live, &files); err != nil {
		return channels.Prepared{}, fmt.Errorf("read the live chat channel: %w", err)
	}
	if !live {
		return fallback(channels.FallbackNotLive)
	}
	presence, err := store.VisitorPresentIn(ctx, tx, request.WorkspaceID, request.ConversationID, host.Now())
	if err != nil {
		return channels.Prepared{}, err
	}
	switch {
	case !presence.Running:
		return fallback(channels.FallbackNotLive)
	case !presence.Here:
		return fallback(FallbackVisitorLeft)
	case len(request.CC) > 0:
		return fallback(FallbackCC)
	case files:
		return fallback(FallbackFiles)
	}
	if request.Check {
		return channels.Prepared{Status: channels.DeliveryQueued, Recipients: 1}, nil
	}
	if err := host.AnswerLiveIn(ctx, tx, request.WorkspaceID, presence.SessionID, request.ConversationID, request.MessageID); err != nil {
		return channels.Prepared{}, err
	}
	meta, _ := json.Marshal(deliveryMeta{SessionID: presence.SessionID})
	return channels.Prepared{Status: channels.DeliveryQueued, Recipients: 1, Meta: meta}, nil
}

// Send marks the reply sent once the open chat showed it, waits while it may still, and hands it to
// email after store.LiveUnseenFor.
func (outbound) Send(ctx context.Context, out channels.Outbound, kit channels.SendKit) channels.SendResult {
	host, ok := kit.Host().(*store.Store)
	var meta deliveryMeta
	if !ok || json.Unmarshal(out.Prepared, &meta) != nil || meta.SessionID == "" {
		return channels.Fallback(FallbackNotSeen, "")
	}
	seen, err := host.LiveReplySeen(ctx, out.WorkspaceID, meta.SessionID, out.Message.CreatedAt)
	if err != nil {
		return channels.Retry(err.Error())
	}
	if seen {
		return channels.Sent("")
	}
	due := out.Message.CreatedAt.Add(store.LiveUnseenFor)
	now := kit.Now()
	if !now.Before(due) {
		return channels.Fallback(FallbackNotSeen, "")
	}
	return channels.Defer(earlier(due, now.Add(seenCheckEvery)), "In the chat; emailed if the chat does not show it within 2 minutes.")
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
