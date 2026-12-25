package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Live chat (docs/internals/live-chat.md): after Talk to a person on a help chat channel that answers
// live, the visitor chats with whoever of the team is around. live_chats is the durable record; who
// is here, typing and waiting is presence in UNLOGGED tables. Every statement here filters on the
// workspace and reads the time from the store's clock, never the database's.

// LiveNotifyChannel is the NOTIFY channel a live chat's writers tell its waiters on. A payload is
// "<workspace_id>:<conversation_id>", or "<workspace_id>:" for the whole workspace; never words.
const LiveNotifyChannel = "colliedesk_live"

// Live chat timings and limits.
const (
	// LiveAgentAround: a tab or token that waited for live chats this recently counts as someone around.
	LiveAgentAround = 60 * time.Second
	// LiveTyping is how long a typing signal lasts.
	LiveTyping = 6 * time.Second
	// LiveWaitingCap: past this many chats waiting for a person, a new one goes by email.
	LiveWaitingCap = 20
	// liveLookback repeats the last moments before a cursor, for rows that committed late.
	liveLookback = 30 * time.Second
	// liveTimelineMost caps what one read of a visitor's chat returns.
	liveTimelineMost = 200
	// liveListedFor keeps an ended chat in the agents' list this long.
	liveListedFor = 10 * time.Minute
	// liveRecentReplies is the span the usual first reply is measured over, from at least
	// liveRecentSamples chats.
	liveRecentReplies = 30 * 24 * time.Hour
	liveRecentSamples = 5
)

// The two windows of a live chat; only an end-to-end build shortens them (cmd/collie e2e_chat.go).
var (
	// LiveVisitorHere: a visitor whose chat asked this recently is here; a reply then goes into the chat.
	LiveVisitorHere = 40 * time.Second
	// LiveUnseenFor: a reply the open chat did not show this long after it was written is emailed; a
	// chat nobody answered this long tells the visitor replies come by email.
	LiveUnseenFor = 2 * time.Minute
)

// Live chat states, as the visitor and the team read them.
const (
	LiveWaiting = "waiting"
	LiveOn      = "live"
	LiveEmail   = "email"
	LiveEnded   = "ended"
)

// liveTimes are the stored times of one live chat that decide its state.
type liveTimes struct {
	startedAs           string
	requestedAt         time.Time
	answeredAt, endedAt *time.Time
}

// state is the chat's state at now: ended, answered (live), gone to email (nobody was around, or
// nobody answered in LiveUnseenFor), or waiting.
func (l liveTimes) state(now time.Time) string {
	switch {
	case l.endedAt != nil:
		return LiveEnded
	case l.answeredAt != nil:
		return LiveOn
	case l.startedAs == LiveEmail || now.Sub(l.requestedAt) >= LiveUnseenFor:
		return LiveEmail
	}
	return LiveWaiting
}

// notifyLive tells the waiters of a conversation, and the workspace's agents, when tx commits.
func notifyLive(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_notify($1,$2)`, LiveNotifyChannel, workspaceID+":"+conversationID); err != nil {
		return fmt.Errorf("notify live chat: %w", err)
	}
	return nil
}

// NotifyLiveIn tells a conversation's live chat waiters when tx commits.
func NotifyLiveIn(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string) error {
	return notifyLive(ctx, tx, workspaceID, conversationID)
}

// NotifyDraftIn tells the request waiting for an AI draft when tx commits. It wakes nothing else:
// the hub keeps a draft: payload away from the workspace's live chat list.
func NotifyDraftIn(ctx context.Context, tx pgx.Tx, workspaceID, draftID string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_notify($1,$2)`, LiveNotifyChannel, workspaceID+":draft:"+draftID); err != nil {
		return fmt.Errorf("notify AI draft: %w", err)
	}
	return nil
}

// LiveChatGoingSQL is a condition that holds while a live chat is going on the conversation conv or on
// one merged into it, however many steps back (at most 8): ws and conv are SQL expressions.
func LiveChatGoingSQL(ws, conv string) string {
	return `EXISTS (SELECT 1 FROM live_chats lg WHERE lg.workspace_id=` + ws + ` AND lg.ended_at IS NULL AND lg.conversation_id IN ` + liveMergedSQL(ws, conv) + `)`
}

// liveMergedSQL is the set of conv and every conversation merged into it, as SQL.
func liveMergedSQL(ws, conv string) string {
	return `(WITH RECURSIVE merged(id,depth) AS (SELECT ` + conv + `::uuid,0 UNION ALL SELECT mc.id,merged.depth+1 FROM conversations mc
		JOIN merged ON mc.workspace_id=` + ws + ` AND mc.merged_into_id=merged.id WHERE merged.depth<8) SELECT id FROM merged)`
}

// liveChain is the conversation a live chat's conversation was merged into, followed to its end, as a
// CTE over $1 (workspace) and the conversation in column start of from.
const liveChainSQL = `WITH RECURSIVE chain(start,id,merged,depth) AS (
		SELECT c.id,c.id,c.merged_into_id,0 FROM conversations c WHERE c.workspace_id=$1 AND c.id=ANY($2::uuid[])
		UNION ALL SELECT chain.start,c.id,c.merged_into_id,chain.depth+1 FROM chain
			JOIN conversations c ON c.workspace_id=$1 AND c.id=chain.merged
			WHERE chain.depth<8),
	resolved AS (SELECT DISTINCT ON (start) start,id FROM chain ORDER BY start,depth DESC)`

// liveConversations maps each conversation to the one it ended up in after merges.
func liveConversations(ctx context.Context, tx pgx.Tx, workspaceID string, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, liveChainSQL+` SELECT start::text,id::text FROM resolved`, workspaceID, ids)
	if err != nil {
		return nil, fmt.Errorf("follow merged conversations: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var start, id string
		if err := rows.Scan(&start, &id); err != nil {
			return nil, err
		}
		out[start] = id
	}
	return out, rows.Err()
}

// LiveOnIn reports whether a help chat channel of the workspace that is on answers live.
func LiveOnIn(ctx context.Context, tx pgx.Tx, workspaceID string) (bool, error) {
	var on bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM help_chat_channels h JOIN channels c ON c.workspace_id=h.workspace_id AND c.id=h.channel_id
		WHERE h.workspace_id=$1 AND h.live AND c.enabled AND c.deleted_at IS NULL)`, workspaceID).Scan(&on)
	if err != nil {
		return false, fmt.Errorf("read live chat on: %w", err)
	}
	return on, nil
}

// LiveOn is LiveOnIn in its own transaction.
func (s *Store) LiveOn(ctx context.Context, workspaceID string) (bool, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (bool, error) { return LiveOnIn(ctx, tx, workspaceID) })
}

// StartLiveChat records that a chat session asked for a person on a channel, in the conversation its
// hand-off stored, and tells the team. The chat waits for a person when the channel answers live,
// someone of the team was around in the last LiveAgentAround, and fewer than LiveWaitingCap chats of
// the workspace wait; otherwise replies go by email. It returns "" when the channel does not answer
// live. A second hand-off of a chat that is still going keeps it; one after the chat ended starts it again.
func (s *Store) StartLiveChat(ctx context.Context, workspaceID, sessionID, channelID, conversationID, handoffMessageID string) (string, error) {
	now := s.now()
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (string, error) {
		var live bool
		err := tx.QueryRow(ctx, `SELECT live FROM help_chat_channels WHERE workspace_id=$1 AND channel_id=$2`, workspaceID, channelID).Scan(&live)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", fmt.Errorf("read live: %w", err)
		}
		if !live {
			return "", nil
		}
		var around bool
		var waiting int
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM live_chat_agents WHERE workspace_id=$1 AND seen_at>$2),
			(SELECT count(*) FROM live_chats WHERE workspace_id=$1 AND ended_at IS NULL AND answered_at IS NULL AND started_as='waiting' AND requested_at>$3 AND session_id<>$4)`,
			workspaceID, now.Add(-LiveAgentAround), now.Add(-LiveUnseenFor), sessionID).Scan(&around, &waiting); err != nil {
			return "", fmt.Errorf("read who is around: %w", err)
		}
		started := LiveEmail
		if around && waiting < LiveWaitingCap {
			started = LiveWaiting
		}
		var times liveTimes
		if err := tx.QueryRow(ctx, `INSERT INTO live_chats(workspace_id,session_id,channel_id,conversation_id,handoff_message_id,requested_at,started_as)
			VALUES($1,$2,$3,$4,NULLIF($5,'')::uuid,$6,$7)
			ON CONFLICT (workspace_id,session_id) DO UPDATE SET
				conversation_id=EXCLUDED.conversation_id,
				handoff_message_id=CASE WHEN live_chats.ended_at IS NULL THEN COALESCE(live_chats.handoff_message_id,EXCLUDED.handoff_message_id) ELSE EXCLUDED.handoff_message_id END,
				requested_at=CASE WHEN live_chats.ended_at IS NULL THEN live_chats.requested_at ELSE EXCLUDED.requested_at END,
				started_as=CASE WHEN live_chats.ended_at IS NULL THEN live_chats.started_as ELSE EXCLUDED.started_as END,
				answered_at=CASE WHEN live_chats.ended_at IS NULL THEN live_chats.answered_at END,
				answered_by_agent_id=CASE WHEN live_chats.ended_at IS NULL THEN live_chats.answered_by_agent_id END,
				ended_at=NULL,ended_by=NULL
			RETURNING started_as,requested_at,answered_at,ended_at`,
			workspaceID, sessionID, channelID, conversationID, handoffMessageID, now, started).Scan(&times.startedAs, &times.requestedAt, &times.answeredAt, &times.endedAt); err != nil {
			return "", fmt.Errorf("start live chat: %w", err)
		}
		if err := notifyLive(ctx, tx, workspaceID, conversationID); err != nil {
			return "", err
		}
		state := times.state(now)
		if state == LiveOn {
			state = LiveWaiting
		}
		return state, nil
	})
}

// EndLiveChat ends a session's live chat (the visitor's End chat or New chat); one already ended is kept.
func (s *Store) EndLiveChat(ctx context.Context, workspaceID, sessionID, by string) error {
	now := s.now()
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		var conversationID string
		err := tx.QueryRow(ctx, `UPDATE live_chats SET ended_at=$3,ended_by=$4 WHERE workspace_id=$1 AND session_id=$2 AND ended_at IS NULL
			RETURNING conversation_id::text`, workspaceID, sessionID, now, by).Scan(&conversationID)
		if errors.Is(err, pgx.ErrNoRows) {
			return struct{}{}, nil
		}
		if err != nil {
			return struct{}{}, fmt.Errorf("end live chat: %w", err)
		}
		return struct{}{}, notifyLive(ctx, tx, workspaceID, conversationID)
	})
	return err
}

// LiveChatRunning reports whether a session's live chat is going (not ended).
func (s *Store) LiveChatRunning(ctx context.Context, workspaceID, sessionID string) (bool, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (bool, error) {
		var running bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM live_chats WHERE workspace_id=$1 AND session_id=$2 AND ended_at IS NULL)`, workspaceID, sessionID).Scan(&running)
		return running, err
	})
}

// VisitorSeen marks the visitor's open chat here now, and what it showed (the newest team reply's
// time, kept when older). A visitor who was not here tells the team.
func (s *Store) VisitorSeen(ctx context.Context, workspaceID, sessionID string, seenThrough *time.Time) error {
	now := s.now()
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		var back bool
		var conversationID string
		err := tx.QueryRow(ctx, `WITH before AS (SELECT seen_at FROM live_chat_visitors WHERE workspace_id=$1 AND session_id=$2),
			upsert AS (INSERT INTO live_chat_visitors(workspace_id,session_id,seen_at,seen_through) VALUES($1,$2,$3,$4)
				ON CONFLICT (workspace_id,session_id) DO UPDATE SET seen_at=EXCLUDED.seen_at,
					seen_through=GREATEST(live_chat_visitors.seen_through,EXCLUDED.seen_through) RETURNING 1)
			SELECT NOT EXISTS (SELECT 1 FROM before WHERE seen_at>$5),(SELECT conversation_id::text FROM live_chats WHERE workspace_id=$1 AND session_id=$2)
			FROM upsert`, workspaceID, sessionID, now, seenThrough, now.Add(-LiveVisitorHere)).Scan(&back, &conversationID)
		if err != nil {
			return struct{}{}, fmt.Errorf("mark the visitor here: %w", err)
		}
		if back {
			return struct{}{}, notifyLive(ctx, tx, workspaceID, conversationID)
		}
		return struct{}{}, nil
	})
	return err
}

// VisitorTyping marks the visitor typing now and tells the team.
func (s *Store) VisitorTyping(ctx context.Context, workspaceID, sessionID string) error {
	now := s.now()
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		var conversationID string
		err := tx.QueryRow(ctx, `WITH upsert AS (INSERT INTO live_chat_visitors(workspace_id,session_id,seen_at,typing_at) VALUES($1,$2,$3,$3)
				ON CONFLICT (workspace_id,session_id) DO UPDATE SET seen_at=$3,typing_at=$3 RETURNING 1)
			SELECT l.conversation_id::text FROM live_chats l, upsert WHERE l.workspace_id=$1 AND l.session_id=$2`, workspaceID, sessionID, now).Scan(&conversationID)
		if err != nil {
			return struct{}{}, fmt.Errorf("mark the visitor typing: %w", err)
		}
		return struct{}{}, notifyLive(ctx, tx, workspaceID, conversationID)
	})
	return err
}

// AgentWaiting records that an app tab or an agent token waits for live chats (someone is around),
// and removes the workspace's rows that are no longer, as presence does.
func (s *Store) AgentWaiting(ctx context.Context, workspaceID, authSessionID, clientID string) error {
	now := s.now()
	if clientID == "" {
		clientID = "default"
	}
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		batch := &pgx.Batch{}
		batch.Queue(`DELETE FROM live_chat_agents WHERE workspace_id=$1 AND seen_at<=$2`, workspaceID, now.Add(-LiveAgentAround))
		batch.Queue(`INSERT INTO live_chat_agents(workspace_id,auth_session_id,client_id,seen_at) VALUES($1,$2,$3,$4)
			ON CONFLICT (workspace_id,auth_session_id,client_id) DO UPDATE SET seen_at=EXCLUDED.seen_at`, workspaceID, authSessionID, clientID, now)
		results := tx.SendBatch(ctx, batch)
		defer results.Close()
		for range 2 {
			if _, err := results.Exec(); err != nil {
				return struct{}{}, fmt.Errorf("record an agent waiting: %w", err)
			}
		}
		return struct{}{}, nil
	})
	return err
}

// LiveChatOfVisitor is a session's live chat as its visitor reads it.
type LiveChatOfVisitor struct {
	ConversationID string
	State          string
	// AgentName is who answered in the chat, by display name; empty before.
	AgentName   string
	AgentTyping bool
	// Email is where replies go after the visitor leaves; empty while they gave none.
	Email        string
	ReplyMinutes *int
	// HandoffID is the hand-off's message; HandoffAt when it was stored.
	HandoffID string
	handoffAt *time.Time
}

// LiveChatOf reads a session's live chat for its visitor; found is false without one.
func (s *Store) LiveChatOf(ctx context.Context, workspaceID, sessionID string) (LiveChatOfVisitor, bool, error) {
	now := s.now()
	var view LiveChatOfVisitor
	found, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (bool, error) {
		var times liveTimes
		var conversationID string
		err := tx.QueryRow(ctx, `SELECT l.conversation_id::text,l.started_as,l.requested_at,l.answered_at,l.ended_at,
				COALESCE(NULLIF(btrim(a.display_name),''),CASE WHEN a.id IS NOT NULL THEN 'The team' END,''),m.created_at,COALESCE(l.handoff_message_id::text,'')
			FROM live_chats l LEFT JOIN agents a ON a.workspace_id=l.workspace_id AND a.id=l.answered_by_agent_id
			LEFT JOIN messages m ON m.workspace_id=l.workspace_id AND m.id=l.handoff_message_id
			WHERE l.workspace_id=$1 AND l.session_id=$2`, workspaceID, sessionID).
			Scan(&conversationID, &times.startedAs, &times.requestedAt, &times.answeredAt, &times.endedAt, &view.AgentName, &view.handoffAt, &view.HandoffID)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("read live chat: %w", err)
		}
		chain, err := liveConversations(ctx, tx, workspaceID, []string{conversationID})
		if err != nil {
			return false, err
		}
		view.ConversationID, view.State = chain[conversationID], times.state(now)
		// The visitor's own address: of the contact of the chat's own conversation (followed through a
		// contact merge, the same customer), never of another customer whose conversation it was merged into.
		if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT k.email FROM conversations o JOIN contacts ct ON ct.workspace_id=o.workspace_id AND ct.id=o.contact_id
				JOIN contacts k ON k.workspace_id=ct.workspace_id AND k.id=COALESCE(ct.merged_into_id,ct.id) WHERE o.workspace_id=$1 AND o.id=$5),''),
			EXISTS (SELECT 1 FROM conversation_presence p WHERE p.workspace_id=$1 AND p.conversation_id=$2 AND p.edited_at>$3 AND p.expires_at>$4)`,
			workspaceID, view.ConversationID, now.Add(-LiveTyping), now, conversationID).Scan(&view.Email, &view.AgentTyping); err != nil {
			return false, fmt.Errorf("read live chat contact: %w", err)
		}
		if view.State == LiveEnded {
			view.AgentTyping = false
		}
		if view.ReplyMinutes, err = liveReplyMinutes(ctx, tx, workspaceID, now); err != nil {
			return false, err
		}
		return true, nil
	})
	return view, found, err
}

// LiveReplyMinutes is the team's usual first reply in a live chat, in minutes (the median of the last
// 30 days, from liveRecentSamples chats); nil without enough of them.
func (s *Store) LiveReplyMinutes(ctx context.Context, workspaceID string) (*int, error) {
	now := s.now()
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (*int, error) { return liveReplyMinutes(ctx, tx, workspaceID, now) })
}

func liveReplyMinutes(ctx context.Context, tx pgx.Tx, workspaceID string, now time.Time) (*int, error) {
	var samples int
	var median *float64
	if err := tx.QueryRow(ctx, `SELECT count(*),percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM answered_at-requested_at))
		FROM live_chats WHERE workspace_id=$1 AND answered_at IS NOT NULL AND requested_at>$2`, workspaceID, now.Add(-liveRecentReplies)).Scan(&samples, &median); err != nil {
		return nil, fmt.Errorf("read the usual first reply: %w", err)
	}
	if samples < liveRecentSamples || median == nil {
		return nil, nil
	}
	minutes := max(1, int((*median+59)/60))
	return &minutes, nil
}

// LiveLine is one message of a live chat as its visitor reads it.
type LiveLine struct {
	ID         string    `json:"id"`
	From       string    `json:"from"`
	AuthorName *string   `json:"author_name"`
	Text       string    `json:"text"`
	At         time.Time `json:"at"`
	// ByEmail: a team reply that went, or goes, by email (not one whose email could not go).
	ByEmail bool `json:"delivered_by_email"`
}

// LiveTimeline is what the visitor's chat shows of its conversation after the hand-off: the customer's
// messages and the team's replies (never notes, never the channel's own notices), following merges,
// since a cursor less a short lookback, oldest first, at most liveTimelineMost (the newest of them).
// The hand-off's own message (handoffID) is left out: the chat already shows what led to it.
func (s *Store) LiveTimeline(ctx context.Context, workspaceID, conversationID string, after *time.Time, since *time.Time, handoffID string) ([]LiveLine, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]LiveLine, error) {
		var from time.Time
		if after != nil {
			from = *after
		}
		if since != nil && since.Add(-liveLookback).After(from) {
			from = since.Add(-liveLookback)
		}
		rows, err := tx.Query(ctx, `SELECT * FROM (SELECT m.id::text,m.kind,
				CASE WHEN m.kind='outgoing' THEN COALESCE(NULLIF(btrim(a.display_name),''),'The team') END,
				m.body,m.created_at,COALESCE(o.fallback_from IS NOT NULL AND o.status<>'failed',false)
			FROM messages m LEFT JOIN agents a ON a.workspace_id=m.workspace_id AND a.id=m.author_agent_id
			LEFT JOIN channel_outbox o ON o.workspace_id=m.workspace_id AND o.message_id=m.id
			WHERE m.workspace_id=$1 AND m.conversation_id=$2 AND m.kind IN ('incoming','outgoing') AND m.notice_kind IS NULL
				AND m.detached_at IS NULL AND m.created_at>=$3 AND m.id::text<>$5
			ORDER BY m.created_at DESC,m.id DESC LIMIT $4) recent ORDER BY 5,1`, workspaceID, conversationID, from, liveTimelineMost, handoffID)
		if err != nil {
			return nil, fmt.Errorf("read live chat timeline: %w", err)
		}
		return pgx.CollectRows(rows, func(row pgx.CollectableRow) (LiveLine, error) {
			var line LiveLine
			var kind string
			err := row.Scan(&line.ID, &kind, &line.AuthorName, &line.Text, &line.At, &line.ByEmail)
			line.From, line.At = "team", line.At.UTC()
			if kind == "incoming" {
				line.From = "visitor"
			}
			return line, err
		})
	})
}

// HandoffAt is when the hand-off's message was stored: the visitor's chat shows what follows it.
func (v LiveChatOfVisitor) HandoffAt() *time.Time { return v.handoffAt }
