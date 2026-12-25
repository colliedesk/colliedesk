package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// Applying a saved reply's actions to a conversation (a macro, #117) and undoing it. Every application is
// a row in saved_reply_applications: the conversation's values before, what it changed and skipped, so
// its undo takes back exactly what it set and leaves what someone changed since.

// SavedReplyApply is one application: the conversation, the saved reply, and the reply sent with it.
type SavedReplyApply struct {
	ConversationID string
	SavedReplyID   string
	// MessageID is the reply sent with it in the conversation; "" when only the actions are applied.
	MessageID string
	// MayTell says the caller may write to customers (messages:send). Without it, a status that would
	// tell the customer (a chat notice, a rating request) is refused with a *StatusTellsError.
	MayTell bool
}

// StatusTellsError refuses a status that would tell the customer, for a caller who may not write to them.
type StatusTellsError struct{ ChannelName string }

func (e *StatusTellsError) Error() string {
	return "this status tells the customer (" + e.ChannelName + "), which needs messages:send"
}

// refuseStatusThatTells answers a *StatusTellsError when the caller may not write to customers and
// status would tell the customer of the conversation, as PATCH /conversations/{id} refuses it.
func (s *Store) refuseStatusThatTells(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string, status *string, mayTell bool) error {
	if status == nil || mayTell {
		return nil
	}
	previews, err := s.statusNoticePreview(ctx, tx, workspaceID, []string{conversationID}, *status)
	if err != nil {
		return err
	}
	if len(previews) > 0 {
		return &StatusTellsError{ChannelName: previews[0].ChannelName}
	}
	return nil
}

// savedReplyBefore is the conversation's values an application found, which its undo returns to.
type savedReplyBefore struct {
	Status     string   `json:"status"`
	Priority   string   `json:"priority"`
	AssigneeID *string  `json:"assignee_id"`
	TagIDs     []string `json:"tag_ids"`
}

// lockConversationValues locks the conversation and reads its values.
func lockConversationValues(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string) (savedReplyBefore, error) {
	var now savedReplyBefore
	err := tx.QueryRow(ctx, `SELECT status,priority,assignee_id::text,
			COALESCE((SELECT array_agg(tag_id::text ORDER BY tag_id) FROM conversation_tags ct WHERE ct.workspace_id=cv.workspace_id AND ct.conversation_id=cv.id),'{}')
		FROM conversations cv WHERE workspace_id=$1 AND id=$2 FOR NO KEY UPDATE`, workspaceID, conversationID).Scan(&now.Status, &now.Priority, &now.AssigneeID, &now.TagIDs)
	if errors.Is(err, pgx.ErrNoRows) {
		return now, ErrConversationNotFound
	}
	return now, err
}

// SavedReplyReplyText is the text of a saved reply filled in for a conversation, as the reply box fills
// it: the conversation's customer and the agent's signature name. It answers domain.ErrSavedReplyNotFound
// for a reply or a conversation the workspace does not have, and domain.ErrSavedReplyTrashed for a reply
// in the trash.
func (s *Store) SavedReplyReplyText(ctx context.Context, workspaceID, conversationID, replyID, agentID string) (string, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (string, error) {
		reply, err := readAppliedSavedReply(ctx, tx, workspaceID, conversationID, replyID, agentID)
		return reply.text, err
	})
}

type appliedSavedReply struct {
	title, text string
	actions     domain.SavedReplyActions
}

func readAppliedSavedReply(ctx context.Context, tx pgx.Tx, workspaceID, conversationID, replyID, agentID string) (appliedSavedReply, error) {
	var reply appliedSavedReply
	if !savedReplyID.MatchString(replyID) || !savedReplyID.MatchString(conversationID) {
		return reply, domain.ErrSavedReplyNotFound
	}
	var body string
	var raw []byte
	var trashed bool
	err := tx.QueryRow(ctx, `SELECT title,body,actions,deleted_at IS NOT NULL FROM saved_replies WHERE workspace_id=$1 AND id=$2`,
		workspaceID, replyID).Scan(&reply.title, &body, &raw, &trashed)
	if errors.Is(err, pgx.ErrNoRows) {
		return reply, domain.ErrSavedReplyNotFound
	}
	if err != nil {
		return reply, fmt.Errorf("read saved reply: %w", err)
	}
	if trashed {
		return reply, domain.ErrSavedReplyTrashed
	}
	if reply.actions, err = readSavedReplyActions(raw); err != nil {
		return reply, err
	}
	var customer, displayName, email, status string
	err = tx.QueryRow(ctx, `SELECT COALESCE(k.name,''),COALESCE(a.display_name,''),COALESCE(a.email,''),c.status FROM conversations c
		LEFT JOIN contacts k ON k.workspace_id=c.workspace_id AND k.id=c.contact_id
		LEFT JOIN agents a ON a.workspace_id=c.workspace_id AND a.id=$3
		WHERE c.workspace_id=$1 AND c.id=$2`, workspaceID, conversationID, optionalID(agentID)).Scan(&customer, &displayName, &email, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return reply, ErrConversationNotFound
	}
	if err != nil {
		return reply, fmt.Errorf("read conversation for saved reply: %w", err)
	}
	// A conversation in Spam keeps its status: refused before any reply is sent.
	if status == "spam" && reply.actions.Status != nil {
		return reply, ErrConversationSpam
	}
	// A status that would close it with a required field empty is refused before any reply is sent.
	if reply.actions.Status != nil {
		if err := refuseMissingFields(ctx, tx, workspaceID, []string{conversationID}, *reply.actions.Status); err != nil {
			return reply, err
		}
	}
	reply.text = domain.RenderSavedReply(body, customer, domain.AgentSignatureName(displayName, email))
	return reply, nil
}

// ApplySavedReply applies the saved reply's actions to the conversation, as a person's change: a status
// change tells the customer in their chat when the channel has words for it and a resolve may ask them
// for a rating, as PATCH /conversations/{id} does. A part that is already set, a deleted tag or a
// teammate who cannot be assigned is skipped and said; the rest is applied, in one transaction under the
// conversation's lock. actor.AgentID is who "me" assigns.
func (s *Store) ApplySavedReply(ctx context.Context, workspaceID string, actor Actor, apply SavedReplyApply) (domain.SavedReplyApplication, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.SavedReplyApplication, error) {
		reply, err := readAppliedSavedReply(ctx, tx, workspaceID, apply.ConversationID, apply.SavedReplyID, actor.AgentID)
		if err != nil {
			return domain.SavedReplyApplication{}, err
		}
		if apply.MessageID != "" {
			var kind string
			err := tx.QueryRow(ctx, `SELECT kind FROM messages WHERE workspace_id=$1 AND conversation_id=$2 AND id::text=$3`,
				workspaceID, apply.ConversationID, apply.MessageID).Scan(&kind)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				return domain.SavedReplyApplication{}, ErrSavedReplyMessageNotFound
			case err != nil:
				return domain.SavedReplyApplication{}, fmt.Errorf("read applied reply: %w", err)
			case kind != "outgoing":
				return domain.SavedReplyApplication{}, ErrSavedReplyMessageNotAReply
			}
		}
		actions := reply.actions
		skipped := []domain.SavedReplyPartNote{}
		// The teammate's row is locked before the conversation's (the lock order of every writer).
		var assignTo *string
		assign := false
		if actions.Assignee != nil {
			assign = true
			target := actions.Assignee.AgentID
			switch actions.Assignee.Kind {
			case domain.SavedReplyAssignNobody:
				target = ""
			case domain.SavedReplyAssignMe:
				target = actor.AgentID
			}
			if target != "" {
				active, err := LockActiveAgent(ctx, tx, workspaceID, target)
				if err != nil {
					return domain.SavedReplyApplication{}, err
				}
				if !active {
					assign = false
					skipped = append(skipped, domain.SavedReplyPartNote{Part: domain.SavedReplyPartAssignee, Name: agentName(ctx, tx, workspaceID, target), Reason: domain.SavedReplyAgentUnavailable})
				}
				assignTo = &target
			}
		}
		before, err := lockConversationValues(ctx, tx, workspaceID, apply.ConversationID)
		if err != nil {
			return domain.SavedReplyApplication{}, err
		}
		update := ConversationUpdate{ActorID: actor.AgentID, TokenID: actor.TokenID}
		var applied domain.SavedReplyApplied
		if actions.Status != nil {
			if *actions.Status == before.Status {
				skipped = append(skipped, domain.SavedReplyPartNote{Part: domain.SavedReplyPartStatus, Name: before.Status, Reason: domain.SavedReplyAlreadySet})
			} else {
				update.Status = actions.Status
				applied.Status = &domain.SavedReplyValueChange{From: &before.Status, To: actions.Status}
			}
		}
		if actions.Priority != nil {
			if *actions.Priority == before.Priority {
				skipped = append(skipped, domain.SavedReplyPartNote{Part: domain.SavedReplyPartPriority, Name: before.Priority, Reason: domain.SavedReplyAlreadySet})
			} else {
				update.Priority = actions.Priority
				applied.Priority = &domain.SavedReplyValueChange{From: &before.Priority, To: actions.Priority}
			}
		}
		if assign {
			if sameAgent(before.AssigneeID, assignTo) {
				skipped = append(skipped, domain.SavedReplyPartNote{Part: domain.SavedReplyPartAssignee, Name: assigneeName(ctx, tx, workspaceID, assignTo), Reason: domain.SavedReplyAlreadySet})
			} else {
				update.AssigneeID = &assignTo
				applied.Assignee = &domain.SavedReplyAssigneeChange{From: namedAgent(ctx, tx, workspaceID, before.AssigneeID), To: namedAgent(ctx, tx, workspaceID, assignTo)}
			}
		}
		names, err := loadSavedReplyNames(ctx, tx, workspaceID, []domain.SavedReplyActions{actions})
		if err != nil {
			return domain.SavedReplyApplication{}, err
		}
		applied.AddedTags, applied.RemovedTags = []domain.SavedReplyNamedTag{}, []domain.SavedReplyNamedTag{}
		for _, list := range []struct {
			ids  []string
			add  bool
			part string
		}{{actions.AddTagIDs, true, domain.SavedReplyPartAddTag}, {actions.RemoveTagIDs, false, domain.SavedReplyPartRemoveTag}} {
			for _, id := range list.ids {
				name, exists := names.tags[id]
				switch {
				case !exists:
					// Its name went with it; the id would mean nothing to a person.
					skipped = append(skipped, domain.SavedReplyPartNote{Part: list.part, Name: domain.SavedReplyDeletedTagName, Reason: domain.SavedReplyTagDeleted})
				case slices.Contains(before.TagIDs, id) == list.add:
					skipped = append(skipped, domain.SavedReplyPartNote{Part: list.part, Name: name, Reason: domain.SavedReplyAlreadySet})
				default:
					if _, err := setConversationTag(ctx, tx, workspaceID, apply.ConversationID, id, list.add); err != nil {
						return domain.SavedReplyApplication{}, err
					}
					tag := domain.SavedReplyNamedTag{ID: id, Name: name}
					if list.add {
						applied.AddedTags = append(applied.AddedTags, tag)
					} else {
						applied.RemovedTags = append(applied.RemovedTags, tag)
					}
				}
			}
		}
		if err := s.refuseStatusThatTells(ctx, tx, workspaceID, apply.ConversationID, update.Status, apply.MayTell); err != nil {
			return domain.SavedReplyApplication{}, err
		}
		if err := s.updateConversationAsPerson(ctx, tx, workspaceID, apply.ConversationID, update); err != nil {
			return domain.SavedReplyApplication{}, err
		}
		var id string
		err = tx.QueryRow(ctx, `INSERT INTO saved_reply_applications(workspace_id,conversation_id,saved_reply_id,saved_reply_title,reply_text,message_id,
				applied_by_agent_id,token_id,token_label,before,applied,skipped,created_at)
			SELECT $1,$2,$3,$4,$5,$6,$7,t.id,t.label,$9,$10,$11,clock_timestamp() FROM (SELECT 1) one
			LEFT JOIN sessions t ON t.workspace_id=$1 AND t.id=$8 RETURNING id::text`,
			workspaceID, apply.ConversationID, apply.SavedReplyID, reply.title, reply.text, optionalID(apply.MessageID),
			optionalID(actor.AgentID), optionalID(actor.TokenID), before, applied, skipped).Scan(&id)
		if err != nil {
			return domain.SavedReplyApplication{}, fmt.Errorf("record saved reply application: %w", err)
		}
		return readSavedReplyApplication(ctx, tx, workspaceID, id)
	})
}

// updateConversationAsPerson changes the conversation in tx as UpdateConversation does: a status change
// is told to the customer in their chat, and a resolve may ask them for a rating.
func (s *Store) updateConversationAsPerson(ctx context.Context, tx pgx.Tx, workspaceID, id string, update ConversationUpdate) error {
	if update.Status == nil && update.Priority == nil && update.AssigneeID == nil {
		return nil
	}
	var before map[string]string
	var asked []surveyAsked
	if update.Status != nil {
		var err error
		if before, err = statusesBefore(ctx, tx, workspaceID, []string{id}); err != nil {
			return err
		}
		if asked, err = s.surveysAsked(ctx, tx, workspaceID, []string{id}, *update.Status); err != nil {
			return err
		}
	}
	if _, err := updateConversation(ctx, tx, workspaceID, id, update); err != nil {
		return err
	}
	if before == nil {
		return nil
	}
	if err := s.sendStatusNotices(ctx, tx, workspaceID, before, *update.Status); err != nil {
		return err
	}
	return s.scheduleSurveys(ctx, tx, workspaceID, asked)
}

// UndoSavedReplyApplication takes back what the application set, each part only while it is still what
// the saved reply set; a part someone changed since is kept and named. Undoing again changes nothing.
func (s *Store) UndoSavedReplyApplication(ctx context.Context, workspaceID string, actor Actor, id string, mayTell bool) (domain.SavedReplyApplication, error) {
	if !savedReplyID.MatchString(id) {
		return domain.SavedReplyApplication{}, domain.ErrSavedReplyApplicationNotFound
	}
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.SavedReplyApplication, error) {
		var conversationID string
		var undone bool
		var rawBefore, rawApplied []byte
		err := tx.QueryRow(ctx, `SELECT conversation_id::text,undone_at IS NOT NULL,before,applied FROM saved_reply_applications
			WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, workspaceID, id).Scan(&conversationID, &undone, &rawBefore, &rawApplied)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.SavedReplyApplication{}, domain.ErrSavedReplyApplicationNotFound
		}
		if err != nil {
			return domain.SavedReplyApplication{}, fmt.Errorf("read saved reply application: %w", err)
		}
		if undone {
			return readSavedReplyApplication(ctx, tx, workspaceID, id)
		}
		var applied domain.SavedReplyApplied
		if err := json.Unmarshal(rawApplied, &applied); err != nil {
			return domain.SavedReplyApplication{}, fmt.Errorf("read saved reply application: %w", err)
		}
		kept := []domain.SavedReplyPartNote{}
		// The teammate it gives the conversation back to is locked first, as every writer does.
		giveBack := false
		if applied.Assignee != nil {
			giveBack = true
			if from := applied.Assignee.From; from != nil {
				active, err := LockActiveAgent(ctx, tx, workspaceID, from.AgentID)
				if err != nil {
					return domain.SavedReplyApplication{}, err
				}
				if !active {
					giveBack = false
					kept = append(kept, domain.SavedReplyPartNote{Part: domain.SavedReplyPartAssignee, Name: agentName(ctx, tx, workspaceID, from.AgentID), Reason: domain.SavedReplyAgentUnavailable})
				}
			}
		}
		now, err := lockConversationValues(ctx, tx, workspaceID, conversationID)
		if err != nil {
			return domain.SavedReplyApplication{}, err
		}
		// Undoing gives back the status from before, required fields or not.
		update := ConversationUpdate{ActorID: actor.AgentID, TokenID: actor.TokenID, FieldsMayBeMissing: true}
		if change := applied.Status; change != nil {
			if now.Status == *change.To {
				update.Status = change.From
			} else {
				kept = append(kept, domain.SavedReplyPartNote{Part: domain.SavedReplyPartStatus, Name: now.Status, Reason: domain.SavedReplyChangedSince})
			}
		}
		if change := applied.Priority; change != nil {
			if now.Priority == *change.To {
				update.Priority = change.From
			} else {
				kept = append(kept, domain.SavedReplyPartNote{Part: domain.SavedReplyPartPriority, Name: now.Priority, Reason: domain.SavedReplyChangedSince})
			}
		}
		if change := applied.Assignee; change != nil {
			var to, from *string
			if change.To != nil {
				to = &change.To.AgentID
			}
			if change.From != nil {
				from = &change.From.AgentID
			}
			switch {
			case !sameAgent(now.AssigneeID, to):
				kept = append(kept, domain.SavedReplyPartNote{Part: domain.SavedReplyPartAssignee, Name: assigneeName(ctx, tx, workspaceID, now.AssigneeID), Reason: domain.SavedReplyChangedSince})
			case giveBack:
				update.AssigneeID = &from
			}
		}
		for _, tag := range applied.AddedTags {
			if !slices.Contains(now.TagIDs, tag.ID) {
				continue // removed since: nothing to take back
			}
			if _, err := setConversationTag(ctx, tx, workspaceID, conversationID, tag.ID, false); err != nil {
				return domain.SavedReplyApplication{}, err
			}
		}
		for _, tag := range applied.RemovedTags {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tags WHERE workspace_id=$1 AND id=$2)`, workspaceID, tag.ID).Scan(&exists); err != nil {
				return domain.SavedReplyApplication{}, err
			}
			switch {
			case !exists:
				kept = append(kept, domain.SavedReplyPartNote{Part: domain.SavedReplyPartRemoveTag, Name: tag.Name, Reason: domain.SavedReplyTagDeleted})
			case !slices.Contains(now.TagIDs, tag.ID):
				if _, err := setConversationTag(ctx, tx, workspaceID, conversationID, tag.ID, true); err != nil {
					return domain.SavedReplyApplication{}, err
				}
			}
		}
		if err := s.refuseStatusThatTells(ctx, tx, workspaceID, conversationID, update.Status, mayTell); err != nil {
			return domain.SavedReplyApplication{}, err
		}
		if err := s.updateConversationAsPerson(ctx, tx, workspaceID, conversationID, update); err != nil {
			return domain.SavedReplyApplication{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE saved_reply_applications SET undone_at=clock_timestamp(),undone_by_agent_id=$3,kept=$4 WHERE workspace_id=$1 AND id=$2`,
			workspaceID, id, optionalID(actor.AgentID), kept); err != nil {
			return domain.SavedReplyApplication{}, fmt.Errorf("record saved reply undo: %w", err)
		}
		return readSavedReplyApplication(ctx, tx, workspaceID, id)
	})
}

// SavedReplyApplications returns the newest applications of a saved reply to the conversation, newest
// first. A conversation the workspace does not have is ErrConversationNotFound.
func (s *Store) SavedReplyApplications(ctx context.Context, workspaceID, conversationID string) ([]domain.SavedReplyApplication, error) {
	if !savedReplyID.MatchString(conversationID) {
		return nil, ErrConversationNotFound
	}
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]domain.SavedReplyApplication, error) {
		state, err := conversationState(ctx, tx, workspaceID, conversationID)
		if err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, savedReplyApplicationSelect+` WHERE x.workspace_id=$1 AND x.conversation_id=$2 ORDER BY x.created_at DESC, x.id DESC LIMIT $3`,
			workspaceID, conversationID, domain.MaxSavedReplyApplications)
		if err != nil {
			return nil, fmt.Errorf("list saved reply applications: %w", err)
		}
		items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.SavedReplyApplication, error) {
			return scanSavedReplyApplication(row)
		})
		if err != nil {
			return nil, fmt.Errorf("list saved reply applications: %w", err)
		}
		for index := range items {
			items[index].Conversation = state
		}
		return items, nil
	})
}

// ErrSavedReplyMessageNotAReply means message_id names a note or a customer message, not a reply.
var ErrSavedReplyMessageNotAReply = errors.New("message_id names a note or a customer message, not a reply")

// ErrSavedReplyMessageNotFound means message_id names no reply sent in the conversation.
var ErrSavedReplyMessageNotFound = errors.New("message_id names no reply sent in this conversation")

const savedReplyApplicationSelect = `SELECT x.id::text,x.conversation_id::text,x.saved_reply_id::text,x.saved_reply_title,x.reply_text,x.message_id::text,
	x.applied,x.skipped,x.applied_by_agent_id::text,COALESCE(NULLIF(a.display_name,''),a.email),x.token_id::text,x.token_label,x.created_at,
	x.undone_at,x.undone_by_agent_id::text,COALESCE(NULLIF(u.display_name,''),u.email),x.kept
	FROM saved_reply_applications x
	LEFT JOIN agents a ON a.workspace_id=x.workspace_id AND a.id=x.applied_by_agent_id
	LEFT JOIN agents u ON u.workspace_id=x.workspace_id AND u.id=x.undone_by_agent_id`

func scanSavedReplyApplication(row pgx.Row) (domain.SavedReplyApplication, error) {
	var item domain.SavedReplyApplication
	var applied, skipped, kept []byte
	var appliedByID, appliedBy, tokenID, tokenLabel, undoneByID, undoneBy *string
	if err := row.Scan(&item.ID, &item.ConversationID, &item.SavedReply.ID, &item.SavedReply.Title, &item.ReplyText, &item.MessageID,
		&applied, &skipped, &appliedByID, &appliedBy, &tokenID, &tokenLabel, &item.CreatedAt, &item.UndoneAt, &undoneByID, &undoneBy, &kept); err != nil {
		return item, err
	}
	item.CreatedAt, item.UndoneAt = domain.UTC(item.CreatedAt), domain.UTCOptional(item.UndoneAt)
	item.AppliedBy, item.UndoneBy = savedReplyPerson(appliedByID, appliedBy), savedReplyPerson(undoneByID, undoneBy)
	if tokenLabel != nil {
		item.Token = &domain.SavedReplyToken{ID: tokenID, Label: *tokenLabel}
	}
	for _, part := range []struct {
		raw  []byte
		into any
	}{{applied, &item.Applied}, {skipped, &item.Skipped}, {kept, &item.Kept}} {
		if err := json.Unmarshal(part.raw, part.into); err != nil {
			return item, fmt.Errorf("read saved reply application: %w", err)
		}
	}
	if item.Applied.AddedTags == nil {
		item.Applied.AddedTags = []domain.SavedReplyNamedTag{}
	}
	if item.Applied.RemovedTags == nil {
		item.Applied.RemovedTags = []domain.SavedReplyNamedTag{}
	}
	return item, nil
}

func readSavedReplyApplication(ctx context.Context, tx pgx.Tx, workspaceID, id string) (domain.SavedReplyApplication, error) {
	item, err := scanSavedReplyApplication(tx.QueryRow(ctx, savedReplyApplicationSelect+` WHERE x.workspace_id=$1 AND x.id=$2`, workspaceID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return item, domain.ErrSavedReplyApplicationNotFound
	}
	if err != nil {
		return item, err
	}
	item.Conversation, err = conversationState(ctx, tx, workspaceID, item.ConversationID)
	return item, err
}

// conversationState is the conversation's status, priority, assignee and tags, with names.
func conversationState(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string) (domain.SavedReplyApplicationConversation, error) {
	var state domain.SavedReplyApplicationConversation
	var assigneeID, assigneeName *string
	var tags []byte
	err := tx.QueryRow(ctx, `SELECT c.status,c.priority,c.assignee_id::text,COALESCE(NULLIF(a.display_name,''),a.email),
			COALESCE((SELECT jsonb_agg(jsonb_build_object('id',t.id,'name',t.name) ORDER BY lower(t.name),t.id) FROM conversation_tags ct
				JOIN tags t ON t.workspace_id=ct.workspace_id AND t.id=ct.tag_id WHERE ct.workspace_id=c.workspace_id AND ct.conversation_id=c.id),'[]')
		FROM conversations c LEFT JOIN agents a ON a.workspace_id=c.workspace_id AND a.id=c.assignee_id
		WHERE c.workspace_id=$1 AND c.id=$2`, workspaceID, conversationID).Scan(&state.Status, &state.Priority, &assigneeID, &assigneeName, &tags)
	if errors.Is(err, pgx.ErrNoRows) {
		return state, ErrConversationNotFound
	}
	if err != nil {
		return state, fmt.Errorf("read conversation state: %w", err)
	}
	if assigneeID != nil {
		state.Assignee = &domain.SavedReplyNamedAgent{AgentID: *assigneeID, Name: assigneeName}
	}
	if err := json.Unmarshal(tags, &state.Tags); err != nil {
		return state, fmt.Errorf("read conversation tags: %w", err)
	}
	return state, nil
}

func sameAgent(a, b *string) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

// agentName is a teammate's name, or their id when they were removed.
func agentName(ctx context.Context, tx pgx.Tx, workspaceID, id string) string {
	if named := namedAgent(ctx, tx, workspaceID, &id); named != nil && named.Name != nil {
		return *named.Name
	}
	return id
}

// assigneeName names an assignee for a skipped or kept part; nil is "Nobody".
func assigneeName(ctx context.Context, tx pgx.Tx, workspaceID string, id *string) string {
	if id == nil {
		return "Nobody"
	}
	return agentName(ctx, tx, workspaceID, *id)
}

func namedAgent(ctx context.Context, tx pgx.Tx, workspaceID string, id *string) *domain.SavedReplyNamedAgent {
	if id == nil {
		return nil
	}
	named := &domain.SavedReplyNamedAgent{AgentID: *id}
	var name string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(NULLIF(display_name,''),email) FROM agents WHERE workspace_id=$1 AND id=$2`, workspaceID, *id).Scan(&name); err == nil {
		named.Name = &name
	}
	return named
}

// ErrConversationNotFound means the id names no conversation of the workspace.
var ErrConversationNotFound = fmt.Errorf("conversation not found: %w", pgx.ErrNoRows)
