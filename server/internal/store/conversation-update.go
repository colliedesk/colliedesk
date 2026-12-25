package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

type ConversationUpdate struct {
	Status     *string
	Priority   *string
	AssigneeID **string
	TagIDs     *[]string
	// Group moves it into a group, or out of its group when it points at nil (conversation-group.go).
	Group **string
	// ActorID is the agent making the change; it is recorded when the assignee changes.
	ActorID string
	// TokenID is the AI agent's token making the change on ActorID's behalf, if one is.
	TokenID string
	// Quiet changes the status without telling the customer (the channel's status notices).
	Quiet bool
	// Fields are conversation field values to set, written before the status.
	Fields []FieldValueChange
	// FieldsMayBeMissing resolves or closes with required fields empty. Only what is not a person or an
	// agent deciding sets it: the Zalo team-only close and a saved reply's undo, which gives back
	// the status from before.
	FieldsMayBeMissing bool
}

// UpdateConversation changes a conversation; a status the team sets is told to its customer in its chat
// when the channel has words for it, unless the change is quiet. A resolve may also ask the customer for a
// rating by email an hour later (scheduleSurveys).
func (s *Store) UpdateConversation(ctx context.Context, workspaceID, id string, update ConversationUpdate) (domain.Conversation, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.Conversation, error) {
		var before map[string]string
		var asked []surveyAsked
		if update.Status != nil && !update.Quiet {
			var err error
			if before, err = statusesBefore(ctx, tx, workspaceID, []string{id}); err != nil {
				return domain.Conversation{}, err
			}
			// Who the resolve asks for a rating is read before it, while the conversation is still open or pending.
			if asked, err = s.surveysAsked(ctx, tx, workspaceID, []string{id}, *update.Status); err != nil {
				return domain.Conversation{}, err
			}
		}
		item, err := updateConversation(ctx, tx, workspaceID, id, update)
		if err == nil && before != nil {
			if err := s.sendStatusNotices(ctx, tx, workspaceID, before, *update.Status); err != nil {
				return domain.Conversation{}, err
			}
			if err := s.scheduleSurveys(ctx, tx, workspaceID, asked); err != nil {
				return domain.Conversation{}, err
			}
			item, err = getConversation(ctx, tx, workspaceID, id)
		}
		return s.withChannelRef(ctx, tx, workspaceID)(item, err)
	})
}

// UpdateConversationIn changes a conversation in the caller's transaction, as UpdateConversation does.
func UpdateConversationIn(ctx context.Context, tx pgx.Tx, workspaceID, id string, update ConversationUpdate) (domain.Conversation, error) {
	return updateConversation(ctx, tx, workspaceID, id, update)
}

func updateConversation(ctx context.Context, tx pgx.Tx, workspaceID, id string, update ConversationUpdate) (domain.Conversation, error) {
	if update.TagIDs != nil {
		seen := make(map[string]bool, len(*update.TagIDs))
		for _, tagID := range *update.TagIDs {
			if seen[tagID] {
				continue
			}
			seen[tagID] = true
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tags WHERE workspace_id=$1 AND id=$2)`, workspaceID, tagID).Scan(&exists); err != nil {
				return domain.Conversation{}, fmt.Errorf("validate conversation tag: %w", err)
			}
			if !exists {
				return domain.Conversation{}, fmt.Errorf("validate conversation tag: unknown tag")
			}
		}
	}
	if update.AssigneeID != nil && *update.AssigneeID != nil {
		if err := ValidateAssignee(ctx, tx, workspaceID, **update.AssigneeID); err != nil {
			return domain.Conversation{}, err
		}
	}
	if update.Group != nil && *update.Group != nil {
		if err := lockTargetGroup(ctx, tx, workspaceID, **update.Group, []string{id}); err != nil {
			return domain.Conversation{}, err
		}
	}
	closing := update.Status != nil && !update.FieldsMayBeMissing && (*update.Status == "resolved" || *update.Status == "closed")
	if closing || len(update.Fields) > 0 {
		// Held until the commit: two changes at once see each other's values and status.
		var found bool
		err := tx.QueryRow(ctx, `SELECT true FROM conversations WHERE workspace_id=$1 AND id=$2 FOR NO KEY UPDATE`, workspaceID, id).Scan(&found)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Conversation{}, fmt.Errorf("update conversation: not found")
		}
		if err != nil {
			return domain.Conversation{}, fmt.Errorf("lock conversation: %w", err)
		}
	}
	if len(update.Fields) > 0 {
		if _, err := SetConversationFields(ctx, tx, workspaceID, id, update.Fields, Actor{AgentID: update.ActorID, TokenID: update.TokenID}); err != nil {
			return domain.Conversation{}, err
		}
	}
	if update.Status != nil {
		if err := refuseSpamStatus(ctx, tx, workspaceID, []string{id}); err != nil {
			return domain.Conversation{}, err
		}
		if closing {
			if err := refuseMissingFields(ctx, tx, workspaceID, []string{id}, *update.Status); err != nil {
				return domain.Conversation{}, err
			}
		}
		if err := setStatusCause(ctx, tx, statusChange{ActorID: update.ActorID, TokenID: update.TokenID, Cause: tokenCause(update.TokenID), Quiet: update.Quiet}); err != nil {
			return domain.Conversation{}, err
		}
	}
	result, err := tx.Exec(ctx, `UPDATE conversations SET
		status=COALESCE($3,status),priority=COALESCE($4,priority),
		assigned_at=CASE WHEN $5 AND assignee_id IS DISTINCT FROM $6::uuid THEN (CASE WHEN $6::uuid IS NULL THEN NULL ELSE now() END) ELSE assigned_at END,
		assigned_by_agent_id=CASE WHEN $5 AND assignee_id IS DISTINCT FROM $6::uuid THEN (CASE WHEN $6::uuid IS NULL THEN NULL ELSE NULLIF($7,'')::uuid END) ELSE assigned_by_agent_id END,
		assignee_id=CASE WHEN $5 THEN $6::uuid ELSE assignee_id END,updated_at=now()
		WHERE workspace_id=$1 AND id=$2`, workspaceID, id, update.Status, update.Priority, update.AssigneeID != nil, nullableString(update.AssigneeID), update.ActorID)
	if err != nil {
		return domain.Conversation{}, fmt.Errorf("update conversation: %w", err)
	}
	if result.RowsAffected() != 1 {
		return domain.Conversation{}, fmt.Errorf("update conversation: not found")
	}
	// After the status: a conversation the same call resolves keeps the person who handled it.
	if update.Group != nil {
		if _, err := moveToGroup(ctx, tx, workspaceID, []string{id}, groupMove{ID: *update.Group, AssigneeNamed: update.AssigneeID != nil,
			Source: groupSourceOf(update.TokenID)}); err != nil {
			return domain.Conversation{}, err
		}
	}
	if update.TagIDs != nil {
		if _, err := tx.Exec(ctx, `DELETE FROM conversation_tags WHERE workspace_id=$1 AND conversation_id=$2`, workspaceID, id); err != nil {
			return domain.Conversation{}, fmt.Errorf("clear conversation tags: %w", err)
		}
		for _, tagID := range *update.TagIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO conversation_tags(workspace_id,conversation_id,tag_id)
				SELECT $1,$2,t.id FROM tags t WHERE t.workspace_id=$1 AND t.id=$3`, workspaceID, id, tagID); err != nil {
				return domain.Conversation{}, fmt.Errorf("add conversation tag: %w", err)
			}
		}
	}
	return getConversation(ctx, tx, workspaceID, id)
}

func nullableString(value **string) any {
	if value == nil || *value == nil {
		return nil
	}
	return **value
}
