package store

import (
	"context"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// inboxActivityLookback widens every poll backwards. A conversation's created_at is taken before its
// transaction commits (inbound mail waits on a lock and object storage first), so a poll can move
// its cursor past a row it could not see yet. The browser removes the repeats.
const inboxActivityLookback = "2 minutes"

// inboxActivityMaxAge bounds how far back a cursor may reach. An older cursor is treated as this
// old, so a stale or forged cursor cannot turn a poll into a scan of the whole history; an agent who
// was away longer reloads the inbox.
const inboxActivityMaxAge = "10 minutes"

// liveChatNowSQL is the cursor with whether a help chat channel that is on answers live (one EXISTS).
const liveChatNowSQL = `SELECT now(),EXISTS (SELECT 1 FROM help_chat_channels h JOIN channels c ON c.workspace_id=h.workspace_id AND c.id=h.channel_id
	WHERE h.workspace_id=$1 AND h.live AND c.enabled AND c.deleted_at IS NULL)`

// InboxActivityLimit caps each activity list; an agent who was away longer reloads the inbox.
const InboxActivityLimit = 50

type NewConversationActivity struct {
	ID          string    `json:"id"`
	Subject     string    `json:"subject"`
	ContactName string    `json:"contact_name"`
	CreatedAt   time.Time `json:"created_at"`
}

type AssignedConversationActivity struct {
	ID          string    `json:"id"`
	Subject     string    `json:"subject"`
	ContactName string    `json:"contact_name"`
	AssignedAt  time.Time `json:"assigned_at"`
	// ByAI: AI assigned it, applying a triage suggestion by itself.
	ByAI bool `json:"by_ai"`
}

// UpdatedConversationActivity is a conversation that changed inside the polled window. IncomingAt is
// the newest customer message in that window and is nil for any other change.
type UpdatedConversationActivity struct {
	ID          string     `json:"id"`
	Subject     string     `json:"subject"`
	ContactName string     `json:"contact_name"`
	AssigneeID  *string    `json:"assignee_id"`
	UpdatedAt   time.Time  `json:"updated_at"`
	IncomingAt  *time.Time `json:"incoming_at"`
}

// InboxActivity is what happened in the inbox after a cursor. Now is the server clock and the
// cursor for the next call, so browser clock skew never matters.
type InboxActivity struct {
	Now              time.Time                      `json:"now"`
	NewConversations []NewConversationActivity      `json:"new_conversations"`
	AssignedToMe     []AssignedConversationActivity `json:"assigned_to_me"`
	Updated          []UpdatedConversationActivity  `json:"updated"`
	// Viewing is who else has a conversation open right now, on every call, the first included.
	Viewing []ConversationViewing `json:"viewing"`
	// LiveChat: a help chat channel that is on answers live; the inbox then waits on GET /api/v1/live-chats.
	LiveChat bool `json:"live_chat"`
}

// InboxActivity lists conversations created after since, conversations somebody else assigned to
// the caller after since, and conversations changed after since, and who else has a conversation open
// now. A nil since returns empty lists, the initial cursor and who has a conversation open, so the
// list markers show from the first poll.
func (s *Store) InboxActivity(ctx context.Context, workspaceID string, caller PresenceCaller, since *time.Time) (InboxActivity, error) {
	agentID, presenceNow := caller.AgentID, s.now()
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (InboxActivity, error) {
		activity := InboxActivity{NewConversations: []NewConversationActivity{}, AssignedToMe: []AssignedConversationActivity{}, Updated: []UpdatedConversationActivity{}}
		// now() is the transaction start and is the same in every statement, so the lists and the
		// cursor agree: a row created after it is returned by the next call, never lost between two.
		if since == nil {
			batch := &pgx.Batch{}
			batch.Queue(liveChatNowSQL, workspaceID)
			queueInboxViewing(batch, workspaceID, caller, presenceNow)
			results := tx.SendBatch(ctx, batch)
			defer results.Close()
			if err := results.QueryRow().Scan(&activity.Now, &activity.LiveChat); err != nil {
				return InboxActivity{}, fmt.Errorf("read inbox activity cursor: %w", err)
			}
			activity.Now = domain.UTC(activity.Now)
			return readInboxViewing(results, activity)
		}
		// One round trip: this endpoint is polled by every open tab.
		batch := &pgx.Batch{}
		batch.Queue(liveChatNowSQL, workspaceID)
		batch.Queue(`SELECT c.id::text,c.subject,ct.name,c.created_at
			FROM conversations c JOIN contacts ct ON ct.workspace_id=c.workspace_id AND ct.id=c.contact_id
			WHERE c.workspace_id=$1 AND c.created_at>GREATEST($2::timestamptz,now()-$5::interval)-$4::interval AND c.created_at<=now() AND c.status<>'spam'
			ORDER BY c.created_at DESC LIMIT $3`, workspaceID, *since, InboxActivityLimit, inboxActivityLookback, inboxActivityMaxAge)
		batch.Queue(`SELECT c.id::text,c.subject,ct.name,c.assigned_at,
				EXISTS (SELECT 1 FROM ai_triage_suggestions s WHERE s.workspace_id=c.workspace_id AND s.conversation_id=c.id
					AND s.auto_applied_at IS NOT NULL AND s.auto_applied->>'assignee_agent_id'=c.assignee_id::text) AND c.assigned_by_agent_id IS NULL
			FROM conversations c JOIN contacts ct ON ct.workspace_id=c.workspace_id AND ct.id=c.contact_id
			WHERE c.workspace_id=$1 AND c.assignee_id=$5 AND c.assigned_at>GREATEST($2::timestamptz,now()-$6::interval)-$4::interval AND c.assigned_at<=now()
			AND c.assigned_by_agent_id IS DISTINCT FROM $5::uuid AND c.status<>'spam'
			ORDER BY c.assigned_at DESC LIMIT $3`, workspaceID, *since, InboxActivityLimit, inboxActivityLookback, agentID, inboxActivityMaxAge)
		// Conversations with a customer message come from their own bounded list and rank first, so a
		// bulk change of many other conversations can never push a customer reply out of the capped list.
		batch.Queue(`WITH incoming AS (
				SELECT m.conversation_id,max(m.created_at) AS incoming_at FROM messages m
				WHERE m.workspace_id=$1 AND m.kind='incoming' AND m.detached_at IS NULL AND m.created_at>GREATEST($2::timestamptz,now()-$5::interval)-$4::interval AND m.created_at<=now()
				GROUP BY m.conversation_id ORDER BY max(m.created_at) DESC LIMIT $3),
			changed AS (
				SELECT c.id FROM conversations c
				WHERE c.workspace_id=$1 AND c.updated_at>GREATEST($2::timestamptz,now()-$5::interval)-$4::interval AND c.updated_at<=now()
				ORDER BY c.updated_at DESC LIMIT $3)
			SELECT c.id::text,c.subject,ct.name,c.assignee_id::text,c.updated_at,CASE WHEN c.status<>'spam' THEN i.incoming_at END
			FROM conversations c JOIN contacts ct ON ct.workspace_id=c.workspace_id AND ct.id=c.contact_id
			LEFT JOIN incoming i ON i.conversation_id=c.id
			WHERE c.workspace_id=$1 AND c.id IN (SELECT conversation_id FROM incoming UNION SELECT id FROM changed)
			ORDER BY i.incoming_at IS NULL, c.updated_at DESC LIMIT $3`, workspaceID, *since, InboxActivityLimit, inboxActivityLookback, inboxActivityMaxAge)
		queueInboxViewing(batch, workspaceID, caller, presenceNow)
		results := tx.SendBatch(ctx, batch)
		defer results.Close()
		if err := results.QueryRow().Scan(&activity.Now, &activity.LiveChat); err != nil {
			return InboxActivity{}, fmt.Errorf("read inbox activity cursor: %w", err)
		}
		activity.Now = domain.UTC(activity.Now)
		created, err := results.Query()
		if err != nil {
			return InboxActivity{}, fmt.Errorf("list new conversations: %w", err)
		}
		for created.Next() {
			var item NewConversationActivity
			if err := created.Scan(&item.ID, &item.Subject, &item.ContactName, &item.CreatedAt); err != nil {
				created.Close()
				return InboxActivity{}, fmt.Errorf("scan new conversation: %w", err)
			}
			item.CreatedAt = domain.UTC(item.CreatedAt)
			activity.NewConversations = append(activity.NewConversations, item)
		}
		created.Close()
		if err := created.Err(); err != nil {
			return InboxActivity{}, fmt.Errorf("list new conversations: %w", err)
		}
		assigned, err := results.Query()
		if err != nil {
			return InboxActivity{}, fmt.Errorf("list assigned conversations: %w", err)
		}
		for assigned.Next() {
			var item AssignedConversationActivity
			if err := assigned.Scan(&item.ID, &item.Subject, &item.ContactName, &item.AssignedAt, &item.ByAI); err != nil {
				assigned.Close()
				return InboxActivity{}, fmt.Errorf("scan assigned conversation: %w", err)
			}
			item.AssignedAt = domain.UTC(item.AssignedAt)
			activity.AssignedToMe = append(activity.AssignedToMe, item)
		}
		assigned.Close()
		if err := assigned.Err(); err != nil {
			return InboxActivity{}, fmt.Errorf("list assigned conversations: %w", err)
		}
		updated, err := results.Query()
		if err != nil {
			return InboxActivity{}, fmt.Errorf("list updated conversations: %w", err)
		}
		for updated.Next() {
			var item UpdatedConversationActivity
			if err := updated.Scan(&item.ID, &item.Subject, &item.ContactName, &item.AssigneeID, &item.UpdatedAt, &item.IncomingAt); err != nil {
				updated.Close()
				return InboxActivity{}, fmt.Errorf("scan updated conversation: %w", err)
			}
			item.UpdatedAt = domain.UTC(item.UpdatedAt)
			if item.IncomingAt != nil {
				incoming := domain.UTC(*item.IncomingAt)
				item.IncomingAt = &incoming
			}
			activity.Updated = append(activity.Updated, item)
		}
		updated.Close()
		if err := updated.Err(); err != nil {
			return InboxActivity{}, fmt.Errorf("list updated conversations: %w", err)
		}
		return readInboxViewing(results, activity)
	})
}

// readInboxViewing reads the batch's list of who has a conversation open into activity.
func readInboxViewing(results pgx.BatchResults, activity InboxActivity) (InboxActivity, error) {
	rows, err := results.Query()
	if err != nil {
		return InboxActivity{}, fmt.Errorf("list viewing: %w", err)
	}
	if activity.Viewing, err = collectInboxViewing(rows); err != nil {
		return InboxActivity{}, err
	}
	return activity, nil
}
