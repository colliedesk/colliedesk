package httpapi_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/channels/channeltest"
	"github.com/colliedesk/colliedesk/server/internal/channels/helpchat"
	"github.com/colliedesk/colliedesk/server/internal/channels/outbox"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

const fallbackChat channels.Type = "fallback_chat"

// fallbackDesk is a workspace with an email channel and a chat of a fallback type (loopback that
// sends itself and names email as its carrier), with one customer conversation on the chat.
type fallbackDesk struct {
	api                                  http.Handler
	pool                                 *pgxpool.Pool
	loop                                 *channeltest.Loopback
	admin, workspace, chat, emailChannel string
	conversation                         string
}

func newFallbackDesk(t *testing.T, name string) fallbackDesk {
	t.Helper()
	loop := channeltest.NewLoopback(fallbackChat, channels.Sync)
	loop.RepliesVia = "email"
	pool := testPool(t)
	if _, err := pool.Exec(context.Background(), `INSERT INTO channel_types(type,connectable) VALUES($1,true)`, string(fallbackChat)); err != nil {
		t.Fatal(err)
	}
	api, service, _, _ := testAPIOnPool(t, pool, func(config *httpapi.Config) { config.ExtraChannelTypes = []channels.Adapter{loop} })
	d := fallbackDesk{api: api, pool: pool, loop: loop}
	d.admin = createSession(t, api, service, name, "admin@"+name+".example.com")
	d.workspace = workspaceID(t, api, d.admin)
	connectEmail(t, api, d.admin, "support@"+name+".example.com")
	d.emailChannel = queryString(t, pool, `SELECT id::text FROM channels WHERE workspace_id=$1 AND type='email'`, d.workspace)
	d.chat = create(t, api, d.admin, "/api/v1/channels", map[string]any{"type": string(fallbackChat), "config": map[string]any{"account": name}})
	response := request(t, api, http.MethodPost, "/api/v1/channels/"+string(fallbackChat)+"/webhook", map[string]any{"account": name,
		"events": []map[string]any{{"id": "first", "from": "ivy", "name": "Ivy", "text": "Hello?"}}}, "", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("webhook: %d %s", response.Code, response.Body.String())
	}
	d.conversation = queryString(t, pool, `SELECT id::text FROM conversations WHERE workspace_id=$1 AND channel_id=$2`, d.workspace, d.chat)
	// The customer is reachable by email too.
	if _, err := pool.Exec(context.Background(), `UPDATE contacts SET email='ivy@customer.example' WHERE id=(SELECT contact_id FROM conversations WHERE id=$1)`, d.conversation); err != nil {
		t.Fatal(err)
	}
	return d
}

func (d fallbackDesk) reply(t *testing.T, body string) string {
	t.Helper()
	return create(t, d.api, d.admin, "/api/v1/conversations/"+d.conversation+"/messages", map[string]any{"kind": "outgoing", "body": body})
}

// delivery is where a reply's delivery is queued: its type, channel, status, and why it fell back.
func (d fallbackDesk) delivery(t *testing.T, message string) (kind, channel, status, from, reason string) {
	t.Helper()
	row := d.pool.QueryRow(context.Background(), `SELECT channel_type,COALESCE(channel_id::text,''),status,COALESCE(fallback_from,''),COALESCE(fallback_reason,'')
		FROM channel_outbox WHERE message_id=$1`, message)
	if err := row.Scan(&kind, &channel, &status, &from, &reason); err != nil {
		t.Fatal(err)
	}
	return
}

func (d fallbackDesk) repliesVia(t *testing.T) string {
	t.Helper()
	var item struct {
		Channel struct {
			RepliesVia *struct {
				ID string `json:"id"`
			} `json:"replies_via"`
		} `json:"channel_ref"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/conversations/"+d.conversation, nil, d.admin, nil), &item)
	if item.Channel.RepliesVia == nil {
		return ""
	}
	return item.Channel.RepliesVia.ID
}

// A fallback type sends its own replies while it can reach the customer; when its Prepare says it
// cannot, the reply leaves by its carrier as a type that sends nothing would: on the carrier's channel,
// pinned on first use, saying why. The conversation shows its replies leaving by the carrier before and
// after, pinned or not.
func TestAReplyAFallbackTypeCannotDeliverLeavesByItsCarrier(t *testing.T) {
	d := newFallbackDesk(t, "fallback-a")
	if via := d.repliesVia(t); via != d.emailChannel {
		t.Fatalf("unpinned conversation replies via %q, want the email channel %s", via, d.emailChannel)
	}
	own := d.reply(t, "In the chat.")
	if kind, channel, status, from, _ := d.delivery(t, own); kind != string(fallbackChat) || channel != d.chat || status != "queued" || from != "" {
		t.Fatalf("own delivery = %s %s %s from=%q, want queued on the chat", kind, channel, status, from)
	}
	d.loop.FallbackCode = "visitor_left"
	defer func() { d.loop.FallbackCode = "" }()
	carried := d.reply(t, "By email.")
	if kind, channel, status, from, reason := d.delivery(t, carried); kind != "email" || channel != d.emailChannel || status != "queued" ||
		from != string(fallbackChat) || reason != "visitor_left" {
		t.Fatalf("fallen-back delivery = %s %s %s from=%q reason=%q", kind, channel, status, from, reason)
	}
	if pinned := queryString(t, d.pool, `SELECT COALESCE(reply_channel_id::text,'') FROM conversations WHERE id=$1`, d.conversation); pinned != d.emailChannel {
		t.Fatalf("pinned to %q, want the email channel", pinned)
	}
	if via := d.repliesVia(t); via != d.emailChannel {
		t.Fatalf("pinned conversation replies via %q, want %s", via, d.emailChannel)
	}
}

// A fallback type whose own channel is off, then removed, replies by its carrier without being asked.
func TestAFallbackTypeOffOrRemovedRepliesByItsCarrier(t *testing.T) {
	d := newFallbackDesk(t, "fallback-b")
	if response := request(t, d.api, http.MethodPatch, "/api/v1/channels/"+d.chat, map[string]any{"enabled": false}, d.admin, nil); response.Code != http.StatusOK {
		t.Fatalf("turn off: %d %s", response.Code, response.Body.String())
	}
	off := d.reply(t, "While off.")
	if kind, channel, status, from, reason := d.delivery(t, off); kind != "email" || channel != d.emailChannel || status != "queued" ||
		from != string(fallbackChat) || reason != channels.FallbackNotLive {
		t.Fatalf("reply while off = %s %s %s from=%q reason=%q", kind, channel, status, from, reason)
	}
	if response := request(t, d.api, http.MethodDelete, "/api/v1/channels/"+d.chat, nil, d.admin, nil); response.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", response.Code, response.Body.String())
	}
	removed := d.reply(t, "After removal.")
	if kind, channel, status, _, reason := d.delivery(t, removed); kind != "email" || channel != d.emailChannel || status != "queued" || reason != channels.FallbackNotLive {
		t.Fatalf("reply after removal = %s %s %s reason=%q", kind, channel, status, reason)
	}
}

// A delivery the fallback type's sender hands back (OutcomeFallback) moves, the same row, to the carrier:
// routed and prepared as the carrier would, its attempts counted afresh, the reason kept.
func TestADeliveryThatFallsBackIsSentByTheCarrierWithItsRules(t *testing.T) {
	d := newFallbackDesk(t, "fallback-c")
	reply := d.reply(t, "Not seen in the chat.")
	rowID := queryString(t, d.pool, `SELECT id::text FROM channel_outbox WHERE message_id=$1`, reply)
	registry := httpapi.Channels(httpapi.Config{ExtraChannelTypes: []channels.Adapter{d.loop}}, store.OutboundPolicy{Enabled: true}, helpchat.Config{})
	st := store.New(d.pool).WithChannels(registry).WithOutbound(store.OutboundPolicy{Enabled: true})
	d.loop.Endpoint.Script(channels.Fallback("not_seen", ""))
	clock := time.Now().UTC().Add(time.Minute)
	worker := outbox.New(st, outbox.Options{Now: func() time.Time { return clock }, Skip: []channels.Type{"email"}})
	if _, err := worker.ProcessDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if kind, channel, status, from, reason := d.delivery(t, reply); kind != "email" || channel != d.emailChannel || status != "queued" ||
		from != string(fallbackChat) || reason != "not_seen" {
		t.Fatalf("after the fallback = %s %s %s from=%q reason=%q error=%s", kind, channel, status, from, reason,
			queryString(t, d.pool, `SELECT COALESCE(last_error_code,'')||' '||COALESCE(last_error,'') FROM channel_outbox WHERE message_id=$1`, reply))
	}
	if same := queryString(t, d.pool, `SELECT id::text FROM channel_outbox WHERE message_id=$1`, reply); same != rowID {
		t.Fatalf("the delivery is another row: %s, want %s", same, rowID)
	}
	if attempts := queryString(t, d.pool, `SELECT attempts::text FROM channel_outbox WHERE id=$1`, rowID); attempts != "0" {
		t.Fatalf("attempts = %s, want 0", attempts)
	}
	if channel := queryString(t, d.pool, `SELECT channel_id::text FROM messages WHERE id=$1`, reply); channel != d.emailChannel {
		t.Fatalf("the reply's channel is %s, want the email channel", channel)
	}
	if external := queryString(t, d.pool, `SELECT COALESCE(external_id,'') FROM messages WHERE id=$1`, reply); len(external) < 7 || external[:6] != "email:" {
		t.Fatalf("the reply's id is %q, want an email Message-ID", external)
	}
}

// A scope with rate limits of its own counts its messages by them, and the rest of the channel keeps
// the channel's: two a sender in a one-to-one chat, three a sender in a group.
func TestAScopeRateLimitReplacesTheChannelsForItsMessages(t *testing.T) {
	const scoped channels.Type = "scoped_chat"
	loop := channeltest.NewLoopback(scoped, channels.Sync)
	loop.Defaults.RateLimits.PerSender = 2
	loop.Defaults.Scopes = map[string]channels.Scope{"group": {RateLimits: &channels.ScopeRateLimits{PerSender: 3, WindowSeconds: 600}}}
	pool := testPool(t)
	if _, err := pool.Exec(context.Background(), `INSERT INTO channel_types(type,connectable) VALUES($1,true)`, string(scoped)); err != nil {
		t.Fatal(err)
	}
	api, service, _, _ := testAPIOnPool(t, pool, func(config *httpapi.Config) { config.ExtraChannelTypes = []channels.Adapter{loop} })
	admin := createSession(t, api, service, "Scoped Desk", "admin@scoped.example.com")
	create(t, api, admin, "/api/v1/channels", map[string]any{"type": string(scoped), "config": map[string]any{"account": "scoped"}})
	send := func(id, from, group string) {
		event := map[string]any{"id": id, "from": from, "name": from, "text": "Line " + id}
		if group != "" {
			event["group"] = group
		}
		request(t, api, http.MethodPost, "/api/v1/channels/"+string(scoped)+"/webhook", map[string]any{"account": "scoped", "events": []any{event}}, "", nil)
	}
	for i := range 4 {
		send("direct-"+strconv.Itoa(i), "ivy", "")
		send("group-"+strconv.Itoa(i), "max", "team")
	}
	stored := func(prefix string) string {
		return queryString(t, pool, `SELECT count(*)::text FROM messages WHERE kind='incoming' AND body LIKE $1`, "Line "+prefix+"%")
	}
	if direct, group := stored("direct-"), stored("group-"); direct != "2" || group != "3" {
		t.Fatalf("stored %s direct and %s group lines, want 2 (the channel's limit) and 3 (the scope's)", direct, group)
	}
}
