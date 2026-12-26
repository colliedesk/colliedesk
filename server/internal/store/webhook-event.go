package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// webhookBodyLimit is the most of a customer's text an event carries, in bytes.
const webhookBodyLimit = 64 << 10

// webhookQueued is what a trigger kept of an event (webhook_queue in the migration).
type webhookQueued struct {
	conversationID string
	messageID      *string
	changes        []byte
	includeMessage bool
}

// fillWebhookData reads the conversation of an event as it is now and names what changed in it. It
// runs inside the delivery's own workspace.
func fillWebhookData(ctx context.Context, tx pgx.Tx, event *domain.WebhookEvent, queued webhookQueued, desk string) error {
	workspaceID := event.Workspace.ID
	conversation := &event.Data.Conversation
	var assigneeID, assigneeName, assigneeEmail, groupID, groupName *string
	err := tx.QueryRow(ctx, `SELECT c.id::text,coalesce(c.display_ref,''),c.subject,c.status,c.priority,c.channel,c.created_at,c.updated_at,
			ARRAY(SELECT t.name FROM conversation_tags ct JOIN tags t ON t.workspace_id=ct.workspace_id AND t.id=ct.tag_id
				WHERE ct.workspace_id=c.workspace_id AND ct.conversation_id=c.id ORDER BY t.name),
			a.id::text,coalesce(nullif(a.display_name,''),a.email),a.email,g.id::text,g.name,
			k.id::text,k.name,nullif(k.email,''),nullif(k.organization,'')
		FROM conversations c JOIN contacts k ON k.workspace_id=c.workspace_id AND k.id=c.contact_id
		LEFT JOIN agents a ON a.workspace_id=c.workspace_id AND a.id=c.assignee_id
		LEFT JOIN agent_groups g ON g.workspace_id=c.workspace_id AND g.id=c.group_id
		WHERE c.workspace_id=$1 AND c.id=$2`, workspaceID, queued.conversationID).
		Scan(&conversation.ID, &conversation.Ref, &conversation.Subject, &conversation.Status, &conversation.Priority, &conversation.Channel,
			&conversation.CreatedAt, &conversation.UpdatedAt, &conversation.Tags, &assigneeID, &assigneeName, &assigneeEmail, &groupID, &groupName,
			&conversation.Contact.ID, &conversation.Contact.Name, &conversation.Contact.Email, &conversation.Contact.Organization)
	if err != nil {
		return fmt.Errorf("read conversation for webhook: %w", err)
	}
	if assigneeID != nil {
		conversation.Assignee = &domain.WebhookMember{ID: *assigneeID, Name: *assigneeName, Email: *assigneeEmail}
	}
	if groupID != nil {
		conversation.Group = &domain.WebhookGroup{ID: *groupID, Name: *groupName}
	}
	conversation.URL = desk + "/conversations/" + conversation.ID
	conversation.CreatedAt, conversation.UpdatedAt = conversation.CreatedAt.UTC(), conversation.UpdatedAt.UTC()

	if len(queued.changes) > 0 {
		var changed struct {
			Status   *domain.WebhookStatusChange `json:"status"`
			Assignee *struct{ From, To *string } `json:"assignee"`
		}
		if err := json.Unmarshal(queued.changes, &changed); err != nil {
			return fmt.Errorf("read what changed: %w", err)
		}
		changes := domain.WebhookChanges{Status: changed.Status}
		if changed.Assignee != nil {
			changes.Assignee = &domain.WebhookAssigneeChange{}
			if changes.Assignee.From, err = webhookPerson(ctx, tx, workspaceID, changed.Assignee.From); err != nil {
				return err
			}
			if changes.Assignee.To, err = webhookPerson(ctx, tx, workspaceID, changed.Assignee.To); err != nil {
				return err
			}
		}
		if changes.Status != nil || changes.Assignee != nil {
			event.Data.Changes = &changes
		}
	}
	if queued.messageID == nil {
		return nil
	}
	var message domain.WebhookMessage
	var body string
	err = tx.QueryRow(ctx, `SELECT id::text,created_at,body FROM messages WHERE workspace_id=$1 AND id=$2 AND kind='incoming'`, workspaceID, *queued.messageID).
		Scan(&message.ID, &message.CreatedAt, &body)
	if err != nil {
		return fmt.Errorf("read reply for webhook: %w", err)
	}
	message.CreatedAt = message.CreatedAt.UTC()
	if queued.includeMessage {
		cut := len(body) > webhookBodyLimit
		if cut {
			end := webhookBodyLimit
			for end > 0 && !utf8.RuneStart(body[end]) {
				end--
			}
			body = body[:end]
		}
		message.Body, message.Truncated = &body, &cut
	}
	event.Data.Message = &message
	return nil
}

// webhookPerson names a member of the team; nil for none.
func webhookPerson(ctx context.Context, tx pgx.Tx, workspaceID string, id *string) (*domain.WebhookPerson, error) {
	if id == nil {
		return nil, nil
	}
	person := domain.WebhookPerson{ID: *id}
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT coalesce(nullif(display_name,''),email) FROM agents WHERE workspace_id=$1 AND id=$2),'')`,
		workspaceID, *id).Scan(&person.Name)
	if err != nil {
		return nil, fmt.Errorf("name a person for webhook: %w", err)
	}
	return &person, nil
}

// withoutMessageText takes what the customer wrote out of a frozen body; changed says there was any.
func withoutMessageText(body []byte) (stripped []byte, changed bool, err error) {
	var event domain.WebhookEvent
	if err := json.Unmarshal(body, &event); err != nil {
		return nil, false, fmt.Errorf("read webhook event: %w", err)
	}
	message := event.Data.Message
	if message == nil || message.Body == nil {
		return body, false, nil
	}
	message.Body, message.Truncated = nil, nil
	if stripped, err = json.Marshal(event); err != nil {
		return nil, false, fmt.Errorf("write webhook event: %w", err)
	}
	return stripped, true, nil
}

// sampleWebhookEvent is what the test button sends: an event of the same shape about nobody's
// conversation.
func sampleWebhookEvent(id string, workspace domain.WebhookWorkspace, desk string, now time.Time) domain.WebhookEvent {
	const none = "00000000-0000-0000-0000-000000000000"
	email := "customer@example.com"
	return domain.WebhookEvent{ID: id, Type: domain.WebhookTest, Version: 1, CreatedAt: now, Workspace: workspace,
		Data: domain.WebhookData{Conversation: domain.WebhookConversation{
			ID: none, Ref: "#0", Subject: "Test from Colliedesk", Status: "open", Priority: "normal", Channel: "email", Tags: []string{},
			Contact: domain.WebhookContact{ID: none, Name: "Test customer", Email: &email},
			URL:     desk + "/conversations/" + none, CreatedAt: now, UpdatedAt: now,
		}}}
}
