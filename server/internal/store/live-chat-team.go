package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// The team's side of a live chat: where a reply goes, who answered, and the list agents wait on.

// LivePresence is a conversation's live chat at the moment a reply is stored.
type LivePresence struct {
	SessionID string
	// Here: the chat is going and its visitor was seen in the last LiveVisitorHere.
	Here bool
	// Running: a live chat of the conversation has not ended.
	Running bool
}

// VisitorPresentIn reads, in the reply's transaction, the live chat of a conversation (or of one
// merged into it, however many steps back): whether one is going and whether its visitor is here now.
func VisitorPresentIn(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string, now time.Time) (LivePresence, error) {
	var presence LivePresence
	err := tx.QueryRow(ctx, `SELECT l.session_id::text,COALESCE(v.seen_at>$3,false) FROM live_chats l
		LEFT JOIN live_chat_visitors v ON v.workspace_id=l.workspace_id AND v.session_id=l.session_id
		WHERE l.workspace_id=$1 AND l.ended_at IS NULL AND l.conversation_id IN `+liveMergedSQL("$1::uuid", "$2")+`
		ORDER BY v.seen_at DESC NULLS LAST,l.requested_at DESC LIMIT 1`, workspaceID, conversationID, now.Add(-LiveVisitorHere)).Scan(&presence.SessionID, &presence.Here)
	if errors.Is(err, pgx.ErrNoRows) {
		return presence, nil
	}
	if err != nil {
		return presence, fmt.Errorf("read the live chat visitor: %w", err)
	}
	presence.Running = true
	return presence, nil
}

// AnswerLiveIn records, in the reply's transaction, the first team reply delivered in a session's
// chat: when and by whom, and the conversation goes to that person while nobody has it. A later reply
// changes nothing. It tells the chat's waiters on commit.
func (s *Store) AnswerLiveIn(ctx context.Context, tx pgx.Tx, workspaceID, sessionID, conversationID, messageID string) error {
	now := s.now()
	var author *string
	if err := tx.QueryRow(ctx, `SELECT author_agent_id::text FROM messages WHERE workspace_id=$1 AND id=$2`, workspaceID, messageID).Scan(&author); err != nil {
		return fmt.Errorf("read the reply's author: %w", err)
	}
	tag, err := tx.Exec(ctx, `UPDATE live_chats SET answered_at=GREATEST($3,requested_at),answered_by_agent_id=$4::uuid
		WHERE workspace_id=$1 AND session_id=$2 AND answered_at IS NULL`, workspaceID, sessionID, now, author)
	if err != nil {
		return fmt.Errorf("record the first live reply: %w", err)
	}
	if tag.RowsAffected() == 1 && author != nil {
		var assignee *string
		if err := tx.QueryRow(ctx, `SELECT assignee_id::text FROM conversations WHERE workspace_id=$1 AND id=$2 FOR NO KEY UPDATE`, workspaceID, conversationID).Scan(&assignee); err != nil {
			return fmt.Errorf("read the assignee: %w", err)
		}
		if assignee == nil {
			to := author
			if _, err := updateConversation(ctx, tx, workspaceID, conversationID, ConversationUpdate{AssigneeID: &to, ActorID: *author}); err != nil {
				return fmt.Errorf("assign the live chat: %w", err)
			}
		}
	}
	return notifyLive(ctx, tx, workspaceID, conversationID)
}

// LiveReplySeen reports whether the visitor's open chat showed a reply written at writtenAt.
func (s *Store) LiveReplySeen(ctx context.Context, workspaceID, sessionID string, writtenAt time.Time) (bool, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (bool, error) {
		var seen bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM live_chat_visitors WHERE workspace_id=$1 AND session_id=$2 AND seen_through>=$3)`,
			workspaceID, sessionID, writtenAt).Scan(&seen)
		return seen, err
	})
}

// LiveChatItem is a live chat as the team's list shows it (GET /api/v1/live-chats).
type LiveChatItem struct {
	ConversationID    string           `json:"conversation_id"`
	Number            int64            `json:"number"`
	Subject           string           `json:"subject"`
	ChannelID         string           `json:"channel_id"`
	Contact           LiveChatContact  `json:"contact"`
	State             string           `json:"state"`
	RequestedAt       time.Time        `json:"requested_at"`
	WaitingSince      *time.Time       `json:"waiting_since"`
	AnsweredBy        *LiveChatAgent   `json:"answered_by"`
	AnsweredAt        *time.Time       `json:"answered_at"`
	EndedAt           *time.Time       `json:"ended_at"`
	Visitor           LiveChatVisitor  `json:"visitor"`
	LatestReplyNumber int              `json:"latest_reply_number"`
	Lines             []domain.Message `json:"lines"`
}

// LiveChatContact is the visitor as the team knows them.
type LiveChatContact struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Email *string `json:"email"`
}

// LiveChatAgent names a team member.
type LiveChatAgent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// LiveChatVisitor is whether the visitor is here and typing.
type LiveChatVisitor struct {
	Here   bool       `json:"here"`
	Typing bool       `json:"typing"`
	SeenAt *time.Time `json:"seen_at"`
}

// liveListMost caps the chats one list holds.
const liveListMost = 50

// ActiveLiveChats lists the workspace's live chats that are going or ended in the last
// liveListedFor, newest first, with the visitor's lines since a cursor (less a short lookback).
func (s *Store) ActiveLiveChats(ctx context.Context, workspaceID string, since *time.Time) ([]LiveChatItem, error) {
	now := s.now()
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]LiveChatItem, error) {
		rows, err := tx.Query(ctx, `SELECT l.conversation_id::text,l.channel_id::text,l.started_as,l.requested_at,l.answered_at,l.ended_at,
				a.id::text,COALESCE(NULLIF(btrim(a.display_name),''),a.email),v.seen_at,COALESCE(v.typing_at>$3,false)
			FROM live_chats l LEFT JOIN agents a ON a.workspace_id=l.workspace_id AND a.id=l.answered_by_agent_id
			LEFT JOIN live_chat_visitors v ON v.workspace_id=l.workspace_id AND v.session_id=l.session_id
			WHERE l.workspace_id=$1 AND (l.ended_at IS NULL OR l.ended_at>$2)
			ORDER BY l.requested_at DESC LIMIT $4`, workspaceID, now.Add(-liveListedFor), now.Add(-LiveTyping), liveListMost)
		if err != nil {
			return nil, fmt.Errorf("list live chats: %w", err)
		}
		items := []LiveChatItem{}
		var ids []string
		for rows.Next() {
			var item LiveChatItem
			var times liveTimes
			var agentID, agentName *string
			if err := rows.Scan(&item.ConversationID, &item.ChannelID, &times.startedAs, &times.requestedAt, &times.answeredAt, &times.endedAt,
				&agentID, &agentName, &item.Visitor.SeenAt, &item.Visitor.Typing); err != nil {
				rows.Close()
				return nil, err
			}
			times.requestedAt = times.requestedAt.UTC()
			item.State, item.RequestedAt = times.state(now), times.requestedAt
			item.AnsweredAt, item.EndedAt, item.Visitor.SeenAt = domain.UTCOptional(times.answeredAt), domain.UTCOptional(times.endedAt), domain.UTCOptional(item.Visitor.SeenAt)
			if item.State == LiveWaiting {
				item.WaitingSince = &item.RequestedAt
			}
			if agentID != nil && agentName != nil {
				item.AnsweredBy = &LiveChatAgent{ID: *agentID, Name: *agentName}
			}
			item.Visitor.Here = item.State != LiveEnded && item.Visitor.SeenAt != nil && now.Sub(*item.Visitor.SeenAt) < LiveVisitorHere
			item.Visitor.Typing = item.Visitor.Typing && item.Visitor.Here
			item.Lines = []domain.Message{}
			items = append(items, item)
			ids = append(ids, item.ConversationID)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		chain, err := liveConversations(ctx, tx, workspaceID, ids)
		if err != nil {
			return nil, err
		}
		resolved := make([]string, 0, len(items))
		index := map[string][]int{}
		for i := range items {
			if to, ok := chain[items[i].ConversationID]; ok {
				items[i].ConversationID = to
			}
			resolved = append(resolved, items[i].ConversationID)
			index[items[i].ConversationID] = append(index[items[i].ConversationID], i)
		}
		if len(items) == 0 {
			return items, nil
		}
		details, err := tx.Query(ctx, `SELECT c.id::text,c.number,c.subject,(SELECT coalesce(max(m.reply_number),0) FROM messages m WHERE m.workspace_id=c.workspace_id AND m.conversation_id=c.id AND m.reply_number IS NOT NULL),ct.id::text,ct.name,NULLIF(ct.email,'')
			FROM conversations c JOIN contacts ct ON ct.workspace_id=c.workspace_id AND ct.id=c.contact_id
			WHERE c.workspace_id=$1 AND c.id=ANY($2::uuid[])`, workspaceID, resolved)
		if err != nil {
			return nil, fmt.Errorf("read live chat conversations: %w", err)
		}
		for details.Next() {
			var id, subject, contactID, name string
			var number int64
			var latest int
			var email *string
			if err := details.Scan(&id, &number, &subject, &latest, &contactID, &name, &email); err != nil {
				details.Close()
				return nil, err
			}
			for _, i := range index[id] {
				items[i].Number, items[i].Subject, items[i].LatestReplyNumber = number, subject, latest
				items[i].Contact = LiveChatContact{ID: contactID, Name: name, Email: email}
			}
		}
		details.Close()
		if err := details.Err(); err != nil {
			return nil, err
		}
		from := now.Add(-liveListedFor)
		if since != nil && since.Add(-liveLookback).After(from) {
			from = since.Add(-liveLookback)
		}
		lines, err := tx.Query(ctx, messageSelect+` WHERE m.workspace_id=$1 AND m.conversation_id=ANY($2::uuid[]) AND m.kind='incoming'
			AND m.detached_at IS NULL AND m.created_at>=$3 ORDER BY m.created_at,m.id`, workspaceID, resolved, from)
		if err != nil {
			return nil, fmt.Errorf("read live chat lines: %w", err)
		}
		defer lines.Close()
		for lines.Next() {
			message, err := scanMessage(lines)
			if err != nil {
				return nil, err
			}
			for _, i := range index[message.ConversationID] {
				items[i].Lines = append(items[i].Lines, message)
			}
		}
		return items, lines.Err()
	})
}
