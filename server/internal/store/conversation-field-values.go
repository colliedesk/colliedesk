package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// The values of a conversation's fields, and the rule that a conversation is not resolved or closed
// by a person or an AI agent while a required one is empty.

// FieldValueChange sets one field of a conversation; a nil Value clears it.
type FieldValueChange struct {
	FieldID string
	Value   *string
}

// SetConversationFields writes the values in the caller's transaction, after it locked the
// conversation's row, and reports whether any changed. A value that is already set is left as it
// was, with its source; clearing keeps a row with no value, so an import does not fill it again.
func SetConversationFields(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string, changes []FieldValueChange, actor Actor) (bool, error) {
	if len(changes) > domain.MaxFieldsPerCall {
		return false, &domain.FieldValueError{Message: "fields takes at most 100 values in one call."}
	}
	ids := make([]string, 0, len(changes))
	seen := map[string]bool{}
	for i := range changes {
		id := strings.ToLower(changes[i].FieldID)
		if !savedReplyID.MatchString(id) {
			return false, unknownField(changes[i].FieldID)
		}
		if seen[id] {
			return false, &domain.FieldValueError{Message: "fields lists " + id + " twice."}
		}
		seen[id], changes[i].FieldID = true, id
		ids = append(ids, id)
	}
	// Shared locks hold a delete or an archive of these fields off until the values are written.
	rows, err := tx.Query(ctx, `SELECT id::text,name,type,archived_at IS NOT NULL FROM conversation_fields
		WHERE workspace_id=$1 AND id=ANY($2::uuid[]) ORDER BY id FOR SHARE`, workspaceID, ids)
	if err != nil {
		return false, fmt.Errorf("lock conversation fields: %w", err)
	}
	type definition struct {
		name, kind string
		archived   bool
	}
	fields := map[string]definition{}
	var id string
	var field definition
	if _, err := pgx.ForEachRow(rows, []any{&id, &field.name, &field.kind, &field.archived}, func() error { fields[id] = field; return nil }); err != nil {
		return false, fmt.Errorf("lock conversation fields: %w", err)
	}
	options, err := fieldOptions(ctx, tx, workspaceID, ids)
	if err != nil {
		return false, err
	}
	source := domain.FieldSourcePerson
	if actor.TokenID != "" {
		source = domain.FieldSourceToken
	}
	changed := false
	for _, change := range changes {
		field, ok := fields[change.FieldID]
		if !ok {
			return false, unknownField(change.FieldID)
		}
		var value domain.FieldValue
		if change.Value != nil {
			if value, err = domain.CleanFieldValue(field.kind, *change.Value, options[change.FieldID]); err != nil {
				var refused *domain.FieldValueError
				if errors.As(err, &refused) {
					return false, &domain.FieldValueError{Message: field.name + ": " + refused.Message}
				}
				return false, err
			}
		}
		if value.Empty() {
			tag, err := tx.Exec(ctx, `UPDATE conversation_field_values v SET value_text=NULL,value_number=NULL,value_date=NULL,option_id=NULL,
				source=$4,updated_by_agent_id=$5,updated_at=now()
				WHERE v.workspace_id=$1 AND v.conversation_id=$2 AND v.field_id=$3 AND `+fieldNotEmpty,
				workspaceID, conversationID, change.FieldID, source, optionalID(actor.AgentID))
			if err != nil {
				return false, fmt.Errorf("clear field value: %w", err)
			}
			changed = changed || tag.RowsAffected() > 0
			continue
		}
		var same bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM conversation_field_values v WHERE v.workspace_id=$1 AND v.conversation_id=$2 AND v.field_id=$3
			AND v.value_text IS NOT DISTINCT FROM $4::text AND v.value_number IS NOT DISTINCT FROM $5::numeric
			AND v.value_date IS NOT DISTINCT FROM $6::date AND v.option_id IS NOT DISTINCT FROM $7::uuid)`,
			workspaceID, conversationID, change.FieldID, value.Text, value.Number, value.Date, value.OptionID).Scan(&same); err != nil {
			return false, fmt.Errorf("read field value: %w", err)
		}
		if same {
			continue
		}
		if field.archived {
			return false, &domain.FieldValueError{Message: field.name + " is archived: its value can only be cleared."}
		}
		if value.OptionID != nil && archivedOption(options[change.FieldID], *value.OptionID) {
			return false, &domain.FieldValueError{Message: field.name + ": that option is archived; pick one in use."}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO conversation_field_values(workspace_id,conversation_id,field_id,type,value_text,value_number,value_date,option_id,source,updated_by_agent_id)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
			ON CONFLICT (workspace_id,conversation_id,field_id) DO UPDATE SET value_text=EXCLUDED.value_text,value_number=EXCLUDED.value_number,
				value_date=EXCLUDED.value_date,option_id=EXCLUDED.option_id,source=EXCLUDED.source,updated_by_agent_id=EXCLUDED.updated_by_agent_id,updated_at=now()`,
			workspaceID, conversationID, change.FieldID, field.kind, value.Text, value.Number, value.Date, value.OptionID, source, optionalID(actor.AgentID)); err != nil {
			return false, fmt.Errorf("write field value: %w", err)
		}
		changed = true
	}
	return changed, nil
}

// unknownField answers the same for an id that names nothing and for another workspace's field.
func unknownField(id string) error {
	return &domain.FieldValueError{Message: "No field " + fmt.Sprintf("%q", id) + " in this workspace; list the fields with GET /api/v1/conversation-fields."}
}

func archivedOption(options []domain.FieldOption, id string) bool {
	for _, option := range options {
		if option.ID == id {
			return option.Archived
		}
	}
	return false
}

// missingToClose are the open or pending conversations among ids with a required field in use left
// empty, with those fields in their order. A resolved or closed one is not asked again.
func missingToClose(ctx context.Context, tx pgx.Tx, workspaceID string, ids []string) ([]domain.ConversationMissingFields, error) {
	rows, err := tx.Query(ctx, `SELECT c.id::text,COALESCE(c.display_ref,''),f.id::text,f.name,f.type
		FROM conversations c JOIN conversation_fields f ON f.workspace_id=c.workspace_id AND f.required_on_close AND f.archived_at IS NULL
		WHERE c.workspace_id=$1 AND c.id=ANY($2::uuid[]) AND c.status IN ('open','pending')
			AND NOT EXISTS (SELECT 1 FROM conversation_field_values v WHERE v.workspace_id=c.workspace_id AND v.conversation_id=c.id
				AND v.field_id=f.id AND `+fieldNotEmpty+`)
		ORDER BY c.number,c.id,f.position,f.created_at,f.id`, workspaceID, ids)
	if err != nil {
		return nil, fmt.Errorf("check required fields: %w", err)
	}
	var missing []domain.ConversationMissingFields
	var conversationID, ref string
	var field domain.NamedField
	if _, err := pgx.ForEachRow(rows, []any{&conversationID, &ref, &field.ID, &field.Name, &field.Type}, func() error {
		if len(missing) == 0 || missing[len(missing)-1].ConversationID != conversationID {
			missing = append(missing, domain.ConversationMissingFields{ConversationID: conversationID, Ref: ref})
		}
		last := &missing[len(missing)-1]
		last.Fields = append(last.Fields, field)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("check required fields: %w", err)
	}
	return missing, nil
}

// refuseMissingFields answers a *domain.RequiredFieldsError while closing status would leave a
// required field of one of the conversations empty. The caller holds their rows.
func refuseMissingFields(ctx context.Context, tx pgx.Tx, workspaceID string, ids []string, status string) error {
	if status != "resolved" && status != "closed" {
		return nil
	}
	missing, err := missingToClose(ctx, tx, workspaceID, ids)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return &domain.RequiredFieldsError{Status: status, Missing: missing}
	}
	return nil
}

// ConversationFields are the fields of one conversation: every field in use, with its value or nil,
// the archived fields that still hold one, and the required ones that stop it from being closed.
func (s *Store) ConversationFields(ctx context.Context, workspaceID, conversationID string) (domain.ConversationFieldValues, error) {
	if !savedReplyID.MatchString(conversationID) {
		return domain.ConversationFieldValues{}, ErrConversationNotFound
	}
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.ConversationFieldValues, error) {
		result := domain.ConversationFieldValues{Items: []domain.ConversationFieldValue{}, MissingToClose: []domain.NamedField{}}
		if _, err := conversationState(ctx, tx, workspaceID, conversationID); err != nil {
			return result, err
		}
		rows, err := tx.Query(ctx, `SELECT f.id::text,f.name,f.type,f.required_on_close,f.archived_at IS NOT NULL,
				COALESCE(v.value_text,v.value_number::text,to_char(v.value_date,'YYYY-MM-DD'),o.label),v.option_id::text,v.source,v.updated_at,
				(SELECT COALESCE(NULLIF(a.display_name,''),a.email) FROM agents a WHERE a.workspace_id=v.workspace_id AND a.id=v.updated_by_agent_id)
			FROM conversation_fields f
			LEFT JOIN conversation_field_values v ON v.workspace_id=f.workspace_id AND v.field_id=f.id AND v.conversation_id=$2
			LEFT JOIN conversation_field_options o ON o.workspace_id=v.workspace_id AND o.field_id=v.field_id AND o.id=v.option_id
			WHERE f.workspace_id=$1 AND (f.archived_at IS NULL OR `+fieldNotEmpty+`)
			ORDER BY f.archived_at IS NOT NULL,f.position,f.created_at,f.id`, workspaceID, conversationID)
		if err != nil {
			return result, fmt.Errorf("list field values: %w", err)
		}
		result.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.ConversationFieldValue, error) {
			var item domain.ConversationFieldValue
			err := row.Scan(&item.Field.ID, &item.Field.Name, &item.Field.Type, &item.Field.RequiredOnClose, &item.Field.Archived,
				&item.Value, &item.OptionID, &item.Source, &item.UpdatedAt, &item.UpdatedByName)
			if item.UpdatedAt != nil {
				at := domain.UTC(*item.UpdatedAt)
				item.UpdatedAt = &at
			}
			return item, err
		})
		if err != nil {
			return result, fmt.Errorf("list field values: %w", err)
		}
		missing, err := missingToClose(ctx, tx, workspaceID, []string{conversationID})
		if err != nil {
			return result, err
		}
		if len(missing) > 0 {
			result.MissingToClose = missing[0].Fields
		}
		return result, nil
	})
}
