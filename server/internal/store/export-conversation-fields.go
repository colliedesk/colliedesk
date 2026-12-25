package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/export"
)

// exportConversationFields writes every field, archived ones included, with all its choices.
func exportConversationFields(ctx context.Context, tx pgx.Tx, workspaceID string, sink export.Sink) error {
	options := map[string][]export.ConversationFieldOption{}
	rows, err := tx.Query(ctx, `SELECT field_id::text,id::text,label,position,archived_at FROM conversation_field_options
		WHERE workspace_id=$1 ORDER BY field_id,position,id`, workspaceID)
	if err != nil {
		return fmt.Errorf("export conversation field options: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var fieldID string
		var option export.ConversationFieldOption
		if err := rows.Scan(&fieldID, &option.ID, &option.Label, &option.Position, &option.ArchivedAt); err != nil {
			return fmt.Errorf("export conversation field options: %w", err)
		}
		option.ArchivedAt = domain.UTCOptional(option.ArchivedAt)
		options[fieldID] = append(options[fieldID], option)
	}
	if err := rowsError("export conversation field options", rows); err != nil {
		return err
	}
	// A workspace has at most 100 fields, so they are read at once before the first is written.
	rows, err = tx.Query(ctx, `SELECT id::text,name,type,required_on_close,position,created_by_agent_id::text,created_at,updated_at,
			archived_at,archived_by_agent_id::text
		FROM conversation_fields WHERE workspace_id=$1 ORDER BY position,created_at,id`, workspaceID)
	if err != nil {
		return fmt.Errorf("export conversation fields: %w", err)
	}
	records, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (export.ConversationField, error) {
		var record export.ConversationField
		err := row.Scan(&record.ID, &record.Name, &record.Type, &record.RequiredOnClose, &record.Position,
			&record.CreatedByAgentID, &record.CreatedAt, &record.UpdatedAt, &record.ArchivedAt, &record.ArchivedByAgentID)
		return record, err
	})
	if err != nil {
		return fmt.Errorf("export conversation fields: %w", err)
	}
	for _, record := range records {
		record.Options = options[record.ID]
		record.CreatedAt, record.UpdatedAt, record.ArchivedAt = domain.UTC(record.CreatedAt), domain.UTC(record.UpdatedAt), domain.UTCOptional(record.ArchivedAt)
		if err := sink.ConversationField(record); err != nil {
			return err
		}
	}
	return nil
}

// exportPageFieldValues reads the field values of one page of conversations, in the order of the
// fields.
func exportPageFieldValues(ctx context.Context, tx pgx.Tx, workspaceID string, ids []string, into map[string][]export.ConversationFieldValue) error {
	rows, err := tx.Query(ctx, `SELECT v.conversation_id::text,f.id::text,f.name,f.type,
			COALESCE(v.value_text,v.value_number::text,to_char(v.value_date,'YYYY-MM-DD'),o.label),v.option_id::text,v.source,
			v.updated_by_agent_id::text,v.updated_at
		FROM conversation_field_values v
		JOIN conversation_fields f ON f.workspace_id=v.workspace_id AND f.id=v.field_id
		LEFT JOIN conversation_field_options o ON o.workspace_id=v.workspace_id AND o.field_id=v.field_id AND o.id=v.option_id
		WHERE v.workspace_id=$1 AND v.conversation_id=ANY($2::text[]::uuid[])
		ORDER BY v.conversation_id,f.position,f.created_at,f.id`, workspaceID, ids)
	if err != nil {
		return fmt.Errorf("export field values: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var conversationID string
		var value export.ConversationFieldValue
		if err := rows.Scan(&conversationID, &value.FieldID, &value.Name, &value.Type, &value.Value, &value.OptionID, &value.Source,
			&value.UpdatedByAgentID, &value.UpdatedAt); err != nil {
			return fmt.Errorf("export field values: %w", err)
		}
		value.UpdatedAt = domain.UTC(value.UpdatedAt)
		into[conversationID] = append(into[conversationID], value)
	}
	return rowsError("export field values", rows)
}
