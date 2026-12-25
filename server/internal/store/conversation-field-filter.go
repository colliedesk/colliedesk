package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// The `field` filter of the inbox list: conditions on the values of conversation fields.

// The operators of a FieldCondition.
const (
	FieldIsOption = "option"
	FieldIsNone   = "none"
	FieldIsAny    = "any"
	FieldIs       = "is"
	FieldMin      = "min"
	FieldMax      = "max"
)

// FieldCondition is one condition of the `field` filter. Value is an option's id (FieldIsOption), the
// text (FieldIs) or the bound (FieldMin, FieldMax).
type FieldCondition struct {
	FieldID, Op, Value string
}

// fieldGroup are the conditions of one field, checked against its type: a conversation matches any of
// them, and a min and a max together make one range.
type fieldGroup struct {
	fieldID, kind string
	none, any     bool
	options       []string
	texts         []string
	min, max      []string
}

// resolveFieldConditions checks every condition against its field. A field or option the workspace
// does not have is refused alike, whoever's it is; an archived one still filters.
func resolveFieldConditions(ctx context.Context, tx pgx.Tx, workspaceID string, conditions []FieldCondition) ([]fieldGroup, error) {
	if len(conditions) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(conditions))
	for _, condition := range conditions {
		ids = append(ids, condition.FieldID)
	}
	rows, err := tx.Query(ctx, `SELECT id::text,name,type FROM conversation_fields WHERE workspace_id=$1 AND id=ANY($2::uuid[])`, workspaceID, ids)
	if err != nil {
		return nil, fmt.Errorf("read filtered fields: %w", err)
	}
	type definition struct{ name, kind string }
	fields := map[string]definition{}
	var id string
	var field definition
	if _, err := pgx.ForEachRow(rows, []any{&id, &field.name, &field.kind}, func() error { fields[id] = field; return nil }); err != nil {
		return nil, fmt.Errorf("read filtered fields: %w", err)
	}
	options, err := fieldOptions(ctx, tx, workspaceID, ids)
	if err != nil {
		return nil, err
	}
	var groups []fieldGroup
	at := map[string]int{}
	for _, condition := range conditions {
		field, ok := fields[condition.FieldID]
		if !ok {
			return nil, unknownField(condition.FieldID)
		}
		index, ok := at[condition.FieldID]
		if !ok {
			index = len(groups)
			at[condition.FieldID] = index
			groups = append(groups, fieldGroup{fieldID: condition.FieldID, kind: field.kind})
		}
		group := &groups[index]
		switch condition.Op {
		case FieldIsNone:
			group.none = true
		case FieldIsAny:
			group.any = true
		case FieldIsOption:
			known := false
			for _, option := range options[condition.FieldID] {
				known = known || option.ID == condition.Value
			}
			if !known {
				return nil, &domain.FieldValueError{Message: field.name + ": no option " + fmt.Sprintf("%q", condition.Value) + " in this field; list them with GET /api/v1/conversation-fields."}
			}
			group.options = append(group.options, condition.Value)
		case FieldIs:
			switch field.kind {
			case domain.FieldDropdown:
				// The label, ignoring case: every option that reads that way.
				found := false
				for _, option := range options[condition.FieldID] {
					if strings.EqualFold(strings.TrimSpace(option.Label), strings.TrimSpace(condition.Value)) {
						group.options, found = append(group.options, option.ID), true
					}
				}
				if !found {
					return nil, &domain.FieldValueError{Message: field.name + ": no option is " + fmt.Sprintf("%q", condition.Value) + ". Its options: " + optionNames(options[condition.FieldID]) + "."}
				}
			case domain.FieldText:
				group.texts = append(group.texts, strings.TrimSpace(condition.Value))
			default:
				value, err := checkedBound(field.name, field.kind, condition.Value)
				if err != nil {
					return nil, err
				}
				group.texts = append(group.texts, value)
			}
		case FieldMin, FieldMax:
			if field.kind != domain.FieldNumber && field.kind != domain.FieldDate {
				return nil, &domain.FieldValueError{Message: field.name + " is a " + field.kind + " field: min and max work on numbers and dates."}
			}
			value, err := checkedBound(field.name, field.kind, condition.Value)
			if err != nil {
				return nil, err
			}
			if condition.Op == FieldMin {
				group.min = append(group.min, value)
			} else {
				group.max = append(group.max, value)
			}
		default:
			return nil, &domain.FieldValueError{Message: "A field condition is <field id>.<option id>, .none, .any, .is.<text>, .min.<value> or .max.<value>."}
		}
	}
	return groups, nil
}

// checkedBound is a number or date a filter compares with.
func checkedBound(name, kind, raw string) (string, error) {
	value, err := domain.CleanFieldValue(kind, raw, nil)
	var refused *domain.FieldValueError
	if errors.As(err, &refused) {
		return "", &domain.FieldValueError{Message: name + ": " + refused.Message}
	}
	if err != nil {
		return "", err
	}
	if value.Empty() {
		return "", &domain.FieldValueError{Message: name + " needs a value to compare with."}
	}
	return value.String(), nil
}

// condition is the SQL of one field's conditions on the conversation c.
func (g fieldGroup) condition(q *conversationQuery) string {
	held := `EXISTS(SELECT 1 FROM conversation_field_values v WHERE v.workspace_id=c.workspace_id AND v.conversation_id=c.id AND v.field_id=` +
		q.arg(g.fieldID) + `::uuid AND ` + fieldNotEmpty
	var anyOf []string
	if g.none {
		anyOf = append(anyOf, "NOT "+held+")")
	}
	if g.any {
		anyOf = append(anyOf, held+")")
	}
	if len(g.options) > 0 {
		anyOf = append(anyOf, held+` AND v.option_id=ANY(`+q.arg(g.options)+`::uuid[]))`)
	}
	column, cast := "v.value_number", "::numeric"
	if g.kind == domain.FieldDate {
		column, cast = "v.value_date", "::date"
	}
	for _, text := range g.texts {
		if g.kind == domain.FieldText {
			anyOf = append(anyOf, held+` AND lower(btrim(v.value_text,E' \t\r\n'))=lower(`+q.arg(text)+`::text))`)
		} else {
			anyOf = append(anyOf, held+` AND `+column+`=`+q.arg(text)+`::text`+cast+`)`)
		}
	}
	if len(g.min)+len(g.max) > 0 {
		bounds := ""
		for _, value := range g.min {
			bounds += ` AND ` + column + `>=` + q.arg(value) + `::text` + cast
		}
		for _, value := range g.max {
			bounds += ` AND ` + column + `<=` + q.arg(value) + `::text` + cast
		}
		anyOf = append(anyOf, held+bounds+")")
	}
	return "(" + strings.Join(anyOf, " OR ") + ")"
}

// CheckFieldConditions refuses conditions on fields or options the workspace does not have, so a
// saved view always opens.
func (s *Store) CheckFieldConditions(ctx context.Context, workspaceID string, conditions []FieldCondition) error {
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		_, err := resolveFieldConditions(ctx, tx, workspaceID, conditions)
		return struct{}{}, err
	})
	return err
}

// optionNames are a dropdown's options as a refusal names them, the first 20.
func optionNames(options []domain.FieldOption) string {
	names := make([]string, 0, min(len(options), 20))
	for _, option := range options[:min(len(options), 20)] {
		names = append(names, option.Label)
	}
	if more := len(options) - len(names); more > 0 {
		return strings.Join(names, ", ") + " and " + strconv.Itoa(more) + " more"
	}
	return strings.Join(names, ", ")
}
