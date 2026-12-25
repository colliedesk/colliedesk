package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Definitions of the conversation fields a team keeps (#443). A field that was ever used is archived,
// never removed, so no value is lost.

// ConversationFieldInput is a new field.
type ConversationFieldInput struct {
	Name, Type      string
	RequiredOnClose bool
	Options         []string
}

// FieldOptionChange is one option of the whole list a change sends; no ID adds one.
type FieldOptionChange struct {
	ID, Label string
	Archived  *bool
}

// ConversationFieldChange holds what a change sets; nil leaves it as it is. Seen is the updated_at
// the caller read: a field changed since is not changed (domain.ErrFieldChanged). Options, when not
// nil, is every option of the field in the order wanted.
type ConversationFieldChange struct {
	Seen            time.Time
	Name            *string
	RequiredOnClose *bool
	Position        *int
	Archived        *bool
	Options         []FieldOptionChange
}

// fieldNotEmpty is true for a value row v that holds a value; one that holds none was cleared.
const fieldNotEmpty = `num_nonnulls(v.value_text,v.value_number,v.value_date,v.option_id)>0`

const conversationFieldSelect = `SELECT f.id::text,f.name,f.type,f.required_on_close,f.position,f.archived_at,f.updated_at,
		EXISTS(SELECT 1 FROM import_items i WHERE i.workspace_id=f.workspace_id AND i.entity='ticket_field'
			AND i.target_id=f.id AND i.meta->>'created'='true')
	FROM conversation_fields f WHERE f.workspace_id=$1`

// ListConversationFields returns the workspace's fields, those in use first, each in its place;
// archived, when not nil, keeps only the archived or only the live ones. counts adds how many
// conversations hold a value of each.
func (s *Store) ListConversationFields(ctx context.Context, workspaceID string, archived *bool, counts bool) ([]domain.ConversationField, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]domain.ConversationField, error) {
		query := conversationFieldSelect
		if archived != nil {
			query += ` AND (f.archived_at IS NOT NULL)=$2`
		}
		query += ` ORDER BY f.archived_at IS NOT NULL,f.position,f.created_at,f.id`
		args := []any{workspaceID}
		if archived != nil {
			args = append(args, *archived)
		}
		fields, err := readConversationFields(ctx, tx, workspaceID, query, args...)
		if err != nil || !counts {
			return fields, err
		}
		rows, err := tx.Query(ctx, `SELECT v.field_id::text,count(*) FROM conversation_field_values v
			WHERE v.workspace_id=$1 AND `+fieldNotEmpty+` GROUP BY v.field_id`, workspaceID)
		if err != nil {
			return nil, fmt.Errorf("count field values: %w", err)
		}
		held := map[string]int{}
		var id string
		var count int
		if _, err := pgx.ForEachRow(rows, []any{&id, &count}, func() error { held[id] = count; return nil }); err != nil {
			return nil, fmt.Errorf("count field values: %w", err)
		}
		for i := range fields {
			count := held[fields[i].ID]
			fields[i].Conversations = &count
		}
		return fields, nil
	})
}

func readConversationFields(ctx context.Context, tx pgx.Tx, workspaceID, query string, args ...any) ([]domain.ConversationField, error) {
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list conversation fields: %w", err)
	}
	fields, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.ConversationField, error) {
		var field domain.ConversationField
		var imported bool
		if err := row.Scan(&field.ID, &field.Name, &field.Type, &field.RequiredOnClose, &field.Position, &field.ArchivedAt, &field.UpdatedAt, &imported); err != nil {
			return field, err
		}
		field.UpdatedAt = domain.UTC(field.UpdatedAt)
		if field.ArchivedAt != nil {
			at := domain.UTC(*field.ArchivedAt)
			field.ArchivedAt = &at
		}
		if imported {
			from := "freshdesk"
			field.ImportedFrom = &from
		}
		field.Options = []domain.FieldOption{}
		return field, nil
	})
	if err != nil {
		return nil, fmt.Errorf("list conversation fields: %w", err)
	}
	ids := make([]string, len(fields))
	for i, field := range fields {
		ids[i] = field.ID
	}
	options, err := fieldOptions(ctx, tx, workspaceID, ids)
	if err != nil {
		return nil, err
	}
	for i := range fields {
		if list := options[fields[i].ID]; list != nil {
			fields[i].Options = list
		}
	}
	return fields, nil
}

// fieldOptions are the options of each of the fields, in their order.
func fieldOptions(ctx context.Context, tx pgx.Tx, workspaceID string, fieldIDs []string) (map[string][]domain.FieldOption, error) {
	rows, err := tx.Query(ctx, `SELECT field_id::text,id::text,label,archived_at IS NOT NULL FROM conversation_field_options
		WHERE workspace_id=$1 AND field_id=ANY($2::uuid[]) ORDER BY field_id,position,id`, workspaceID, fieldIDs)
	if err != nil {
		return nil, fmt.Errorf("list field options: %w", err)
	}
	options := map[string][]domain.FieldOption{}
	var fieldID string
	var option domain.FieldOption
	if _, err := pgx.ForEachRow(rows, []any{&fieldID, &option.ID, &option.Label, &option.Archived}, func() error {
		options[fieldID] = append(options[fieldID], option)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("list field options: %w", err)
	}
	return options, nil
}

// LockConversationFields serializes the writes that count, name or order the fields of a workspace.
func LockConversationFields(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('conversation_fields:'||$1::text,0))`, workspaceID); err != nil {
		return fmt.Errorf("lock conversation fields: %w", err)
	}
	return nil
}

// checkFieldRoom refuses a field that would be past the limit of fields in use, or of all of them.
func checkFieldRoom(ctx context.Context, tx pgx.Tx, workspaceID string, adding bool) (inUse int, err error) {
	var total int
	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE archived_at IS NULL),count(*) FROM conversation_fields WHERE workspace_id=$1`,
		workspaceID).Scan(&inUse, &total); err != nil {
		return 0, fmt.Errorf("count conversation fields: %w", err)
	}
	if inUse >= domain.MaxFieldsInUse || (adding && total >= domain.MaxFieldsTotal) {
		return inUse, domain.ErrFieldLimit
	}
	return inUse, nil
}

// fieldName is name trimmed, refused when empty or too long.
func fieldName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > domain.MaxFieldName {
		return "", &domain.FieldValueError{Message: "A field's name takes 1 to 80 characters."}
	}
	return name, nil
}

func optionLabel(label string) (string, error) {
	label = strings.TrimSpace(label)
	if label == "" || utf8.RuneCountInString(label) > domain.MaxFieldOptionLabel {
		return "", &domain.FieldValueError{Message: "An option takes 1 to 500 characters."}
	}
	return label, nil
}

func fieldWriteError(err error) error {
	var database *pgconn.PgError
	if errors.As(err, &database) && database.Code == "23505" {
		if database.ConstraintName == "conversation_fields_name" {
			return domain.ErrFieldNameTaken
		}
		return &domain.FieldValueError{Message: "Two options have the same label."}
	}
	return err
}

// CreateConversationField adds a field at the end of the fields in use.
func (s *Store) CreateConversationField(ctx context.Context, workspaceID, agentID string, input ConversationFieldInput) (domain.ConversationField, error) {
	name, err := fieldName(input.Name)
	if err != nil {
		return domain.ConversationField{}, err
	}
	if !slices.Contains(domain.FieldTypes, input.Type) {
		return domain.ConversationField{}, &domain.FieldValueError{Message: "type must be one of " + strings.Join(domain.FieldTypes, ", ") + "."}
	}
	if len(input.Options) > 0 && input.Type != domain.FieldDropdown {
		return domain.ConversationField{}, &domain.FieldValueError{Message: "Only a dropdown takes options."}
	}
	if len(input.Options) > domain.MaxFieldOptions {
		return domain.ConversationField{}, &domain.FieldValueError{Message: "A dropdown takes at most 1,000 options."}
	}
	labels := make([]string, len(input.Options))
	for i, label := range input.Options {
		if labels[i], err = optionLabel(label); err != nil {
			return domain.ConversationField{}, err
		}
	}
	input.Name, input.Options = name, labels
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.ConversationField, error) {
		id, err := AddConversationField(ctx, tx, workspaceID, agentID, input, s.now())
		if err != nil {
			return domain.ConversationField{}, err
		}
		return readConversationField(ctx, tx, workspaceID, id)
	})
}

// AddConversationField adds a checked field in the caller's transaction, at the end of the fields in
// use (domain.ErrFieldLimit, domain.ErrFieldNameTaken). An import adds its fields with it too.
func AddConversationField(ctx context.Context, tx pgx.Tx, workspaceID, agentID string, input ConversationFieldInput, now time.Time) (string, error) {
	if err := LockConversationFields(ctx, tx, workspaceID); err != nil {
		return "", err
	}
	inUse, err := checkFieldRoom(ctx, tx, workspaceID, true)
	if err != nil {
		return "", err
	}
	var id string
	if err := tx.QueryRow(ctx, `INSERT INTO conversation_fields(workspace_id,name,type,required_on_close,position,created_by_agent_id,created_at,updated_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$7) RETURNING id::text`,
		workspaceID, input.Name, input.Type, input.RequiredOnClose, inUse, optionalID(agentID), now).Scan(&id); err != nil {
		return "", fieldWriteError(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO conversation_field_options(workspace_id,field_id,label,position)
		SELECT $1,$2,label,position-1 FROM unnest($3::text[]) WITH ORDINALITY AS o(label,position)`, workspaceID, id, input.Options); err != nil {
		return "", fieldWriteError(err)
	}
	return id, nil
}

// AddFieldOption adds one option to a dropdown, the label as it is given, and returns its id; an
// option with that label is returned as it is. The field's updated_at does not move: an import that
// adds a choice did not change what the team set. domain.ErrFieldLimit past 1,000 options.
func AddFieldOption(ctx context.Context, tx pgx.Tx, workspaceID, fieldID, label string, archived bool, now time.Time) (string, error) {
	if err := LockConversationFields(ctx, tx, workspaceID); err != nil {
		return "", err
	}
	var id string
	var count, next int
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT id::text FROM conversation_field_options WHERE workspace_id=$1 AND field_id=$2 AND label=$3),''),
		count(*),COALESCE(max(position)+1,0) FROM conversation_field_options WHERE workspace_id=$1 AND field_id=$2`,
		workspaceID, fieldID, label).Scan(&id, &count, &next); err != nil {
		return "", fmt.Errorf("read field options: %w", err)
	}
	if id != "" {
		return id, nil
	}
	if count >= domain.MaxFieldOptions {
		return "", domain.ErrFieldLimit
	}
	var archivedAt *time.Time
	if archived {
		archivedAt = &now
	}
	if err := tx.QueryRow(ctx, `INSERT INTO conversation_field_options(workspace_id,field_id,label,position,archived_at)
		VALUES($1,$2,$3,$4,$5) RETURNING id::text`, workspaceID, fieldID, label, next, archivedAt).Scan(&id); err != nil {
		return "", fmt.Errorf("add field option: %w", err)
	}
	return id, nil
}

// ConversationFieldUsed reports whether a field holds a value row (a cleared one included) or a saved
// view filters by it: it is then archived, never removed.
func ConversationFieldUsed(ctx context.Context, tx pgx.Tx, workspaceID, id string) (bool, error) {
	var used bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM conversation_field_values WHERE workspace_id=$1 AND field_id=$2)
		OR EXISTS(SELECT 1 FROM saved_views s, jsonb_array_elements_text(CASE WHEN jsonb_typeof(s.filters->'field')='array' THEN s.filters->'field' ELSE '[]'::jsonb END) c
			WHERE s.workspace_id=$1 AND s.area='inbox' AND lower(c) LIKE $3||'.%')`, workspaceID, id, strings.ToLower(id)).Scan(&used); err != nil {
		return false, fmt.Errorf("check conversation field use: %w", err)
	}
	return used, nil
}

func readConversationField(ctx context.Context, tx pgx.Tx, workspaceID, id string) (domain.ConversationField, error) {
	fields, err := readConversationFields(ctx, tx, workspaceID, conversationFieldSelect+` AND f.id=$2`, workspaceID, id)
	if err != nil {
		return domain.ConversationField{}, err
	}
	if len(fields) == 0 {
		return domain.ConversationField{}, domain.ErrFieldNotFound
	}
	return fields[0], nil
}

// UpdateConversationField changes a field. Its type cannot change, and no option is removed.
func (s *Store) UpdateConversationField(ctx context.Context, workspaceID, agentID, id string, change ConversationFieldChange) (domain.ConversationField, error) {
	if !savedReplyID.MatchString(id) {
		return domain.ConversationField{}, domain.ErrFieldNotFound
	}
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.ConversationField, error) {
		if err := LockConversationFields(ctx, tx, workspaceID); err != nil {
			return domain.ConversationField{}, err
		}
		var kind, name string
		var required, archived bool
		var updatedAt time.Time
		err := tx.QueryRow(ctx, `SELECT type,name,required_on_close,archived_at IS NOT NULL,updated_at FROM conversation_fields
			WHERE workspace_id=$1 AND id=$2 FOR NO KEY UPDATE`, workspaceID, id).Scan(&kind, &name, &required, &archived, &updatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ConversationField{}, domain.ErrFieldNotFound
		}
		if err != nil {
			return domain.ConversationField{}, fmt.Errorf("read conversation field: %w", err)
		}
		if !updatedAt.Equal(change.Seen) {
			return domain.ConversationField{}, domain.ErrFieldChanged
		}
		if change.Name != nil {
			if name, err = fieldName(*change.Name); err != nil {
				return domain.ConversationField{}, err
			}
		}
		if change.RequiredOnClose != nil {
			required = *change.RequiredOnClose
		}
		wasArchived := archived
		if change.Archived != nil {
			archived = *change.Archived
		}
		if archived && change.Position != nil {
			return domain.ConversationField{}, &domain.FieldValueError{Message: "An archived field has no place among the fields; bring it back first."}
		}
		if wasArchived && !archived {
			if _, err := checkFieldRoom(ctx, tx, workspaceID, false); err != nil {
				return domain.ConversationField{}, err
			}
		}
		now := s.now()
		// A field brought back goes to the end; one already in use keeps its place.
		if _, err := tx.Exec(ctx, `UPDATE conversation_fields SET name=$3,required_on_close=$4,updated_at=$5,
			position=CASE WHEN $6 AND archived_at IS NOT NULL THEN
				(SELECT count(*) FROM conversation_fields o WHERE o.workspace_id=$1 AND o.archived_at IS NULL) ELSE position END,
			archived_at=CASE WHEN $6 THEN NULL ELSE COALESCE(archived_at,$5) END,
			archived_by_agent_id=CASE WHEN $6 THEN NULL WHEN archived_at IS NULL THEN $7::uuid ELSE archived_by_agent_id END
			WHERE workspace_id=$1 AND id=$2`, workspaceID, id, name, required, now, !archived, optionalID(agentID)); err != nil {
			return domain.ConversationField{}, fieldWriteError(err)
		}
		if change.Options != nil {
			if kind != domain.FieldDropdown {
				return domain.ConversationField{}, &domain.FieldValueError{Message: "Only a dropdown takes options."}
			}
			if err := replaceFieldOptions(ctx, tx, workspaceID, id, change.Options, now); err != nil {
				return domain.ConversationField{}, err
			}
		}
		if change.Position != nil || wasArchived != archived {
			to := -1
			if change.Position != nil {
				to = *change.Position
			}
			if err := orderConversationFields(ctx, tx, workspaceID, id, to); err != nil {
				return domain.ConversationField{}, err
			}
		}
		return readConversationField(ctx, tx, workspaceID, id)
	})
}

// orderConversationFields numbers the fields in use from 0, putting moved at place to (-1 leaves it
// where it is). The others keep their updated_at: their definition did not change.
func orderConversationFields(ctx context.Context, tx pgx.Tx, workspaceID, moved string, to int) error {
	rows, err := tx.Query(ctx, `SELECT id::text FROM conversation_fields WHERE workspace_id=$1 AND archived_at IS NULL
		ORDER BY position,created_at,id`, workspaceID)
	if err != nil {
		return fmt.Errorf("order conversation fields: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("order conversation fields: %w", err)
	}
	if from := slices.Index(ids, moved); from >= 0 && to >= 0 {
		ids = slices.Delete(ids, from, from+1)
		ids = slices.Insert(ids, min(to, len(ids)), moved)
	}
	if _, err := tx.Exec(ctx, `UPDATE conversation_fields f SET position=o.position-1
		FROM unnest($2::uuid[]) WITH ORDINALITY AS o(id,position)
		WHERE f.workspace_id=$1 AND f.id=o.id AND f.position<>o.position-1`, workspaceID, ids); err != nil {
		return fmt.Errorf("order conversation fields: %w", err)
	}
	return nil
}

// replaceFieldOptions writes the whole option list: every option of the field must be in it.
func replaceFieldOptions(ctx context.Context, tx pgx.Tx, workspaceID, fieldID string, list []FieldOptionChange, now time.Time) error {
	if len(list) > domain.MaxFieldOptions {
		return &domain.FieldValueError{Message: "A dropdown takes at most 1,000 options."}
	}
	current, err := fieldOptions(ctx, tx, workspaceID, []string{fieldID})
	if err != nil {
		return err
	}
	known := map[string]domain.FieldOption{}
	for _, option := range current[fieldID] {
		known[option.ID] = option
	}
	labels := map[string]bool{}
	sent := map[string]bool{}
	for i := range list {
		option, exists := known[list[i].ID]
		if list[i].ID != "" {
			if !exists || sent[list[i].ID] {
				return &domain.FieldValueError{Message: "An option id is not one of this field's options, or is listed twice."}
			}
			sent[list[i].ID] = true
		}
		// A label that did not change stays exactly as it was, however it was written.
		if !exists || list[i].Label != option.Label {
			if list[i].Label, err = optionLabel(list[i].Label); err != nil {
				return err
			}
		}
		if labels[list[i].Label] {
			return &domain.FieldValueError{Message: "Two options have the same label."}
		}
		labels[list[i].Label] = true
	}
	for _, option := range current[fieldID] {
		if !sent[option.ID] {
			return &domain.FieldValueError{Message: "options must list every option: archive " + fmt.Sprintf("%q", option.Label) + " instead of leaving it out."}
		}
	}
	// One statement each for all of them: a list of 1,000 written option by option takes most of a
	// second. Two options may swap labels, so the renamed ones get a passing label first.
	var renamed, ids, idLabels, newLabels []string
	var positions, newPositions []int
	var archived, newArchived []bool
	for position, item := range list {
		if item.ID == "" {
			newLabels, newPositions = append(newLabels, item.Label), append(newPositions, position)
			newArchived = append(newArchived, item.Archived != nil && *item.Archived)
			continue
		}
		if item.Label != known[item.ID].Label {
			renamed = append(renamed, item.ID)
		}
		archive := known[item.ID].Archived
		if item.Archived != nil {
			archive = *item.Archived
		}
		ids, idLabels = append(ids, item.ID), append(idLabels, item.Label)
		positions, archived = append(positions, position), append(archived, archive)
	}
	if len(renamed) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE conversation_field_options SET label=gen_random_uuid()::text WHERE workspace_id=$1 AND field_id=$2 AND id=ANY($3::uuid[])`,
			workspaceID, fieldID, renamed); err != nil {
			return fmt.Errorf("rename field options: %w", err)
		}
	}
	// Only a row that differs is written.
	if _, err := tx.Exec(ctx, `UPDATE conversation_field_options o SET label=c.label,position=c.position,
		archived_at=CASE WHEN c.archived THEN COALESCE(o.archived_at,$7) END
		FROM unnest($3::uuid[],$4::text[],$5::int[],$6::boolean[]) AS c(id,label,position,archived)
		WHERE o.workspace_id=$1 AND o.field_id=$2 AND o.id=c.id
			AND (o.label,o.position,o.archived_at IS NOT NULL) IS DISTINCT FROM (c.label,c.position,c.archived)`,
		workspaceID, fieldID, ids, idLabels, positions, archived, now); err != nil {
		return fieldWriteError(err)
	}
	if len(newLabels) > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO conversation_field_options(workspace_id,field_id,label,position,archived_at)
			SELECT $1,$2,c.label,c.position,CASE WHEN c.archived THEN $6::timestamptz END
			FROM unnest($3::text[],$4::int[],$5::boolean[]) AS c(label,position,archived)`,
			workspaceID, fieldID, newLabels, newPositions, newArchived, now); err != nil {
			return fieldWriteError(err)
		}
	}
	return nil
}

// DeleteConversationField removes a field nothing ever used: no value row (a cleared one included)
// and no saved view filtering by it. The field's row is locked first, so a value being written is
// seen (domain.ErrFieldInUse).
func (s *Store) DeleteConversationField(ctx context.Context, workspaceID, id string) error {
	if !savedReplyID.MatchString(id) {
		return domain.ErrFieldNotFound
	}
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		if err := LockConversationFields(ctx, tx, workspaceID); err != nil {
			return struct{}{}, err
		}
		var found string
		err := tx.QueryRow(ctx, `SELECT id::text FROM conversation_fields WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, workspaceID, id).Scan(&found)
		if errors.Is(err, pgx.ErrNoRows) {
			return struct{}{}, domain.ErrFieldNotFound
		}
		if err != nil {
			return struct{}{}, fmt.Errorf("lock conversation field: %w", err)
		}
		used, err := ConversationFieldUsed(ctx, tx, workspaceID, id)
		if err != nil {
			return struct{}{}, err
		}
		if used {
			return struct{}{}, domain.ErrFieldInUse
		}
		if _, err := tx.Exec(ctx, `DELETE FROM conversation_fields WHERE workspace_id=$1 AND id=$2`, workspaceID, id); err != nil {
			return struct{}{}, fmt.Errorf("delete conversation field: %w", err)
		}
		return struct{}{}, orderConversationFields(ctx, tx, workspaceID, "", -1)
	})
	return err
}
