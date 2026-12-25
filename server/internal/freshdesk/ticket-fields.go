package freshdesk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// The custom ticket fields of Freshdesk become conversation fields (#443, docs/internals/freshdesk-import.md).
// A value no field can hold stays on its conversation in origin.custom_fields, so none is lost.

const ticketFieldsPath = "/api/v2/ticket_fields"

// Freshdesk's types of a custom ticket field; another one is imported as text when its value is a
// single one.
const (
	fdCheckbox = "custom_checkbox"
	fdNested   = "nested_field"
)

var fieldTypes = map[string]string{
	"custom_text": domain.FieldText, "custom_paragraph": domain.FieldText, "custom_number": domain.FieldNumber,
	"custom_decimal": domain.FieldNumber, "custom_dropdown": domain.FieldDropdown, "custom_date": domain.FieldDate,
	fdCheckbox: domain.FieldDropdown, fdNested: domain.FieldDropdown,
}

const (
	checkboxYes = "Yes"
	checkboxNo  = "No"
)

type fdTicketField struct {
	Name               string          `json:"name"`
	Label              string          `json:"label"`
	Type               string          `json:"type"`
	Default            bool            `json:"default"`
	RequiredForClosure bool            `json:"required_for_closure"`
	Choices            json.RawMessage `json:"choices"`
	// Nested are the further levels of a dependent field (nested_field), each its own value.
	Nested []struct {
		Name  string `json:"name"`
		Label string `json:"label"`
		Level int    `json:"level"`
	} `json:"nested_ticket_fields"`
}

// ticketField is one value a ticket holds in its custom_fields: a field of the account, or one level
// of a dependent field, with the conversation field it goes to.
type ticketField struct {
	name, label, kind string
	// group is the first level's label for a level of a dependent field, else empty.
	group string
	// becomes is the conversation field's type; asText marks a Freshdesk type read as text, whose field
	// is made only once a ticket has a single value of it.
	becomes  string
	asText   bool
	required bool
	choices  []string
	// fieldID is the conversation field, empty while there is none; created: this source made it; gone:
	// the team deleted it, so it comes back only for a value.
	fieldID string
	created bool
	gone    bool
	// full: the workspace has no room for one more field.
	full bool
	// options are the field's options by label; choices are the options Freshdesk's choices went to
	// before (ticketMeta.Choices), and unsaved those the ledger does not hold yet.
	options, choiceOptions, unsaved map[string]string
	// renamed, shortened and reused say how the field's name went, for the report.
	renamed, reused string
	shortened       bool
}

// listedFields turns Freshdesk's field list into the values a ticket can hold, in its order.
func listedFields(list []fdTicketField) []*ticketField {
	var out []*ticketField
	for _, item := range list {
		if item.Default || item.Name == "" {
			continue
		}
		item.Name, item.Label = storable(item.Name), storable(item.Label)
		field := &ticketField{name: item.Name, label: item.Label, kind: item.Type, becomes: fieldTypes[item.Type], required: item.RequiredForClosure}
		if field.becomes == "" {
			field.becomes, field.asText = domain.FieldText, true
		}
		switch item.Type {
		case fdCheckbox:
			field.choices = []string{checkboxYes, checkboxNo}
		case "custom_dropdown":
			levels, _ := choiceLevels(item.Choices)
			if len(levels) > 0 {
				field.choices = levels[0]
			}
		case fdNested:
			levels, leaf := choiceLevels(item.Choices)
			level := func(n int) []string {
				if n < len(levels) {
					return levels[n]
				}
				return nil
			}
			field.choices, field.group = level(0), item.Label
			out = append(out, field)
			required := item.RequiredForClosure
			slices.SortStableFunc(item.Nested, func(a, b struct {
				Name  string `json:"name"`
				Label string `json:"label"`
				Level int    `json:"level"`
			}) int {
				return a.Level - b.Level
			})
			for i, nested := range item.Nested {
				// A level cannot be required when some choice above it leads to nothing to pick.
				required = required && !(i < len(leaf) && leaf[i])
				out = append(out, &ticketField{name: storable(nested.Name), label: storable(nested.Label), kind: fdNested, becomes: domain.FieldDropdown,
					required: required, choices: level(i + 1), group: item.Label})
			}
			continue
		}
		out = append(out, field)
	}
	return out
}

// choiceLevels reads the choices of a dropdown (a list) or of a dependent field (objects holding the
// next level's), in Freshdesk's order, one list per level; leaf[n] tells that some choice of level n
// has nothing under it.
func choiceLevels(raw json.RawMessage) (levels [][]string, leaf []bool) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	seen := map[string]bool{}
	add := func(depth int, choice string) {
		for len(levels) <= depth {
			levels, leaf = append(levels, nil), append(leaf, false)
		}
		if key := strconv.Itoa(depth) + "\x00" + choice; !seen[key] {
			seen[key] = true
			levels[depth] = append(levels[depth], choice)
		}
	}
	// walk reads one value at depth and returns how many choices it holds there.
	var walk func(depth int) int
	walk = func(depth int) int {
		token, err := decoder.Token()
		if err != nil {
			return 0
		}
		delim, _ := token.(json.Delim)
		if delim != '[' && delim != '{' {
			if choice, ok := token.(string); ok {
				add(depth, choice)
				for len(leaf) <= depth {
					leaf = append(leaf, false)
				}
				leaf[depth] = true
				return 1
			}
			return 0
		}
		count := 0
		for decoder.More() {
			if delim == '[' {
				count += walk(depth)
				continue
			}
			key, err := decoder.Token()
			if err != nil {
				return count
			}
			choice, _ := key.(string)
			add(depth, choice)
			count++
			if walk(depth+1) == 0 {
				leaf[depth] = true
			}
		}
		_, _ = decoder.Token()
		return count
	}
	walk(0)
	return levels, leaf
}

// loadTicketFields reads which conversation field each Freshdesk field went to and, except in a sync
// pass (which asks only for a name or a choice it does not know), the account's field list.
func (r *run) loadTicketFields(ctx context.Context) error {
	if err := r.readFieldMappings(ctx); err != nil {
		return err
	}
	if r.opts.Mode == ModeSync {
		return nil
	}
	return r.listTicketFields(ctx)
}

// readFieldMappings reads the ledger's fields of this source: a later run keeps to them, whatever the
// team renamed them to.
func (r *run) readFieldMappings(ctx context.Context) error {
	r.fields, r.fieldOrder = map[string]*ticketField{}, nil
	tx, err := r.begin(ctx)
	if err != nil {
		return fmt.Errorf("read imported fields: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // read only
	rows, err := tx.Query(ctx, `SELECT i.source_id,i.target_id::text,i.meta,f.type,f.name FROM import_items i
		LEFT JOIN conversation_fields f ON f.workspace_id=i.workspace_id AND f.id=i.target_id
		WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity=$3 ORDER BY f.position,i.source_id`, r.workspaceID, r.ledger.source, entityTicketField)
	if err != nil {
		return fmt.Errorf("read imported fields: %w", err)
	}
	var name, target string
	var meta []byte
	var becomes, current *string
	if _, err := pgx.ForEachRow(rows, []any{&name, &target, &meta, &becomes, &current}, func() error {
		var recorded ticketMeta
		if err := json.Unmarshal(meta, &recorded); err != nil {
			return err
		}
		field := &ticketField{name: name, label: recorded.FieldLabel, kind: recorded.FieldType, group: recorded.FieldGroup, created: recorded.Created,
			becomes: fieldTypes[recorded.FieldType], choiceOptions: recorded.Choices}
		if field.becomes == "" {
			field.becomes, field.asText = domain.FieldText, true
		}
		if becomes == nil {
			field.gone = true
		} else {
			field.fieldID, field.becomes = target, *becomes
			// Both said only while they are still true: the team may have renamed the field since.
			field.shortened = recorded.Shortened && strings.EqualFold(*current, cutName(recorded.FieldLabel, ""))
			if recorded.Renamed == *current {
				field.renamed = *current
			}
			if recorded.Reused {
				field.reused = *current
			}
		}
		r.fields[name] = field
		r.fieldOrder = append(r.fieldOrder, name)
		return nil
	}); err != nil {
		return fmt.Errorf("read imported fields: %w", err)
	}
	for _, field := range r.fields {
		if err := readOptions(ctx, tx, r.workspaceID, field); err != nil {
			return err
		}
	}
	return nil
}

// readOptions reads the field's options and forgets the choices that went to one it no longer has.
func readOptions(ctx context.Context, tx pgx.Tx, workspaceID string, field *ticketField) error {
	before := field.choiceOptions
	field.options, field.choiceOptions, field.unsaved = map[string]string{}, map[string]string{}, map[string]string{}
	if field.fieldID == "" {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT label,id::text FROM conversation_field_options WHERE workspace_id=$1 AND field_id=$2`, workspaceID, field.fieldID)
	if err != nil {
		return fmt.Errorf("read field options: %w", err)
	}
	var label, id string
	ids := map[string]bool{}
	if _, err := pgx.ForEachRow(rows, []any{&label, &id}, func() error { field.options[label], ids[id] = id, true; return nil }); err != nil {
		return fmt.Errorf("read field options: %w", err)
	}
	for choice, option := range before {
		if ids[option] {
			field.choiceOptions[choice] = option
		}
	}
	return nil
}

// listTicketFields reads the account's fields once a run, makes the conversation fields of the new
// ones and adds new choices to the others. Their names, order, required and archived stay as the team
// has them. A refused list leaves the run with the fields the ledger knows.
func (r *run) listTicketFields(ctx context.Context) error {
	if r.fieldsListed {
		return nil
	}
	r.fieldsListed = true
	var list []fdTicketField
	err := listAll(ctx, r.client, r.endpoint(ticketFieldsPath, pageQuery()), func(field fdTicketField) error {
		list = append(list, field)
		return nil
	})
	if errors.Is(err, errForbidden) || errors.Is(err, errNotFound) {
		r.fieldsRefused = true
		r.warn("ticket_fields_unavailable", "Freshdesk did not list the ticket fields ("+err.Error()+"). Values of fields not imported before stay on their tickets as imported text; run the import again with an admin's API key to put them in fields.", "")
		return nil
	}
	if err != nil {
		return fmt.Errorf("list ticket fields: %w", err)
	}
	var order []string
	for _, listed := range listedFields(list) {
		field := r.fields[listed.name]
		if field == nil {
			field = listed
			r.fields[field.name] = field
		} else {
			field.label, field.kind, field.group, field.asText, field.required, field.choices = listed.label, listed.kind, listed.group, listed.asText, listed.required, listed.choices
		}
		order = append(order, field.name)
	}
	for _, name := range r.fieldOrder {
		if !slices.Contains(order, name) {
			order = append(order, name)
		}
	}
	r.fieldOrder = order
	if r.opts.DryRun {
		return nil
	}
	for _, name := range r.fieldOrder {
		field := r.fields[name]
		switch {
		case field.fieldID != "" && field.becomes == domain.FieldDropdown:
			for _, choice := range field.choices {
				if _, err := r.fieldOption(ctx, field, choice); err != nil {
					return err
				}
			}
		case field.fieldID == "" && !field.gone && !field.asText:
			if err := r.ensureField(ctx, field); err != nil {
				return err
			}
		}
	}
	return nil
}

// ensureField makes the conversation field of field: the team's field of the same name and type that
// no other Freshdesk field goes to, else a new one, named "<name> (Freshdesk)" when the name is taken.
// A workspace with no room for one more marks it full.
func (r *run) ensureField(ctx context.Context, field *ticketField) error {
	if field.fieldID != "" || field.full {
		return nil
	}
	tx, err := r.begin(ctx)
	if err != nil {
		return fmt.Errorf("import field: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := store.LockConversationFields(ctx, tx, r.workspaceID); err != nil {
		return err
	}
	label := strings.TrimSpace(field.label)
	if label == "" {
		label = field.name
	}
	id, name, created, suffixed := "", "", false, false
	for attempt := 0; id == ""; attempt++ {
		suffix := ""
		switch {
		case attempt == 1:
			suffix = " (Freshdesk)"
		case attempt > 1:
			suffix = " (Freshdesk " + strconv.Itoa(attempt) + ")"
		}
		name = cutName(label, suffix)
		suffixed = suffix != ""
		var found, kind string
		var claimed bool
		err := tx.QueryRow(ctx, `SELECT f.id::text,f.type,EXISTS(SELECT 1 FROM import_items i WHERE i.workspace_id=f.workspace_id AND i.source=$3
				AND i.entity=$4 AND i.target_id=f.id AND i.source_id<>$5)
			FROM conversation_fields f WHERE f.workspace_id=$1 AND f.archived_at IS NULL AND lower(f.name)=lower($2)`,
			r.workspaceID, name, r.ledger.source, entityTicketField, field.name).Scan(&found, &kind, &claimed)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			id, err = store.AddConversationField(ctx, tx, r.workspaceID, "", store.ConversationFieldInput{
				Name: name, Type: field.becomes, RequiredOnClose: field.required, Options: []string{}}, r.now())
			if errors.Is(err, domain.ErrFieldLimit) {
				field.full = true
				r.warn("ticket_field_limit", "A workspace keeps at most 100 conversation fields in use and 300 with archived ones. These Freshdesk fields have no room, so their values stay on their tickets as imported text; archive fields you do not use and run the import again.", field.name)
				return nil
			}
			if err != nil {
				return fmt.Errorf("import field %s: %w", field.name, err)
			}
			created = true
		case err != nil:
			return fmt.Errorf("import field %s: %w", field.name, err)
		case kind == field.becomes && !claimed:
			id = found
		}
	}
	named := ticketMeta{Created: created, FieldType: field.kind, FieldLabel: field.label, FieldGroup: field.group, Reused: !created}
	switch {
	case suffixed:
		named.Renamed = name
	case utf8.RuneCountInString(label) > domain.MaxFieldName:
		named.Shortened = true
	}
	if err := r.ledger.mark(ctx, tx, ledgerMark{entity: entityTicketField, sourceID: field.name, targetID: &id, status: ledgerDone, meta: &named}); err != nil {
		return err
	}
	field.fieldID, field.created, field.gone = id, created, false
	if err := readOptions(ctx, tx, r.workspaceID, field); err != nil {
		return err
	}
	if field.becomes == domain.FieldDropdown {
		for _, choice := range field.choices {
			if _, err := r.addOption(ctx, tx, field, choice); err != nil {
				return err
			}
		}
		if err := r.saveChoices(ctx, tx, field); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("import field %s: %w", field.name, err)
	}
	field.renamed, field.shortened = named.Renamed, named.Shortened
	if named.Reused {
		field.reused = name
	}
	return nil
}

// cutName is the name a field of that label gets: the label, cut so it fits with the suffix.
func cutName(label, suffix string) string {
	runes := []rune(strings.TrimSpace(label))
	return strings.TrimSpace(string(runes[:min(len(runes), domain.MaxFieldName-len(suffix))])) + suffix
}

func validOption(label string) bool {
	return strings.TrimSpace(label) != "" && utf8.RuneCountInString(label) <= domain.MaxFieldOptionLabel && !strings.ContainsRune(label, 0)
}

// addOption returns the option a choice of a dropdown goes to, "" for one it cannot hold: the one it
// went to before, else the one with its label, else a new one added in tx. A choice Freshdesk no longer
// offers is added archived, so the value stays right (and is not offered here). saveChoices records it.
func (r *run) addOption(ctx context.Context, tx pgx.Tx, field *ticketField, choice string) (string, error) {
	if id, ok := field.choiceOptions[choice]; ok {
		return id, nil
	}
	id, ok := field.options[choice]
	if !ok {
		if !validOption(choice) {
			return "", nil
		}
		gone := !r.fieldsRefused && !slices.Contains(field.choices, choice)
		var err error
		id, err = store.AddFieldOption(ctx, tx, r.workspaceID, field.fieldID, choice, gone, r.now())
		if errors.Is(err, domain.ErrFieldLimit) {
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("import choice of %s: %w", field.name, err)
		}
		field.options[choice] = id
	}
	field.choiceOptions[choice], field.unsaved[choice] = id, id
	return id, nil
}

// saveChoices records in the field's ledger entry the options new choices went to.
func (r *run) saveChoices(ctx context.Context, tx pgx.Tx, field *ticketField) error {
	if len(field.unsaved) == 0 {
		return nil
	}
	added, err := json.Marshal(field.unsaved)
	if err != nil {
		return fmt.Errorf("encode choices of %s: %w", field.name, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE import_items SET meta=jsonb_set(meta,'{choices}',COALESCE(meta->'choices','{}'::jsonb)||$5::jsonb),updated_at=now()
		WHERE workspace_id=$1 AND source=$2 AND entity=$3 AND source_id=$4`, r.workspaceID, r.ledger.source, entityTicketField, field.name, added); err != nil {
		return fmt.Errorf("record choices of %s: %w", field.name, err)
	}
	clear(field.unsaved)
	return nil
}

// fieldOption is addOption and saveChoices in a transaction of their own.
func (r *run) fieldOption(ctx context.Context, field *ticketField, choice string) (string, error) {
	if id, ok := field.choiceOptions[choice]; ok {
		return id, nil
	}
	tx, err := r.begin(ctx)
	if err != nil {
		return "", fmt.Errorf("import choice: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	id, err := r.addOption(ctx, tx, field, choice)
	if err != nil {
		return "", err
	}
	if err := r.saveChoices(ctx, tx, field); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("import choice: %w", err)
	}
	return id, nil
}

// storable drops the NUL characters, which PostgreSQL stores nowhere.
func storable(text string) string { return strings.ReplaceAll(text, "\x00", "") }

// storableJSON is raw as jsonb takes it: no NUL in a string or a key, and U+FFFD for half a surrogate
// pair. A number is kept as it is written.
func storableJSON(raw json.RawMessage) json.RawMessage {
	if !bytes.Contains(raw, []byte(`\u`)) {
		return raw
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) != nil {
		return raw
	}
	var clean func(any) any
	clean = func(value any) any {
		switch typed := value.(type) {
		case string:
			return storable(typed)
		case []any:
			for i := range typed {
				typed[i] = clean(typed[i])
			}
		case map[string]any:
			out := make(map[string]any, len(typed))
			for key, item := range typed {
				out[storable(key)] = clean(item)
			}
			return out
		}
		return value
	}
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(clean(value)) != nil {
		return raw
	}
	return bytes.TrimRight(buffer.Bytes(), "\n")
}

// placedValue is one value on its way into a conversation field; an empty value clears what an import
// wrote.
type placedValue struct {
	field *ticketField
	value domain.FieldValue
}

// placement is where the custom_fields of one ticket go.
type placement struct {
	values []placedValue
	// kept stays on the conversation as imported text.
	kept []domain.OriginCustomField
	// names are the fields with a value at Freshdesk that went to a field; nil while a value waits for
	// a field list that was refused, so a later run reads the ticket again.
	names *[]string
}

func emptyValue(raw json.RawMessage) bool {
	switch strings.TrimSpace(string(raw)) {
	case "", "null", `""`, "[]", "{}":
		return true
	}
	return false
}

// scalarText is raw as text when it is a single value: a string, a number as it is written, true or false.
func scalarText(raw json.RawMessage) (string, bool) {
	value := strings.TrimSpace(string(raw))
	switch {
	case strings.HasPrefix(value, `"`):
		var text string
		err := json.Unmarshal(raw, &text)
		return text, err == nil
	case value == "" || value == "null" || strings.HasPrefix(value, "[") || strings.HasPrefix(value, "{"):
		return "", false
	}
	return value, true
}

// placeFields decides where each value of a ticket goes, making the field or the option it needs.
func (r *run) placeFields(ctx context.Context, values map[string]json.RawMessage) (placement, error) {
	var out placement
	clean := make(map[string]json.RawMessage, len(values))
	for name, raw := range values {
		clean[storable(name)] = storableJSON(raw)
	}
	values = clean
	names := []string{}
	waiting := false
	order := slices.Clone(r.fieldOrder)
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if !slices.Contains(order, name) {
			order = append(order, name)
		}
	}
	keep := func(name, label string, raw json.RawMessage) {
		if label == "" {
			label = name
		}
		out.kept = append(out.kept, domain.OriginCustomField{Name: name, Label: label, Value: raw})
	}
	for _, name := range order {
		raw, present := values[name]
		if !present {
			continue
		}
		field := r.fields[name]
		empty := emptyValue(raw)
		if field == nil && !empty && !r.fieldsListed {
			if err := r.listTicketFields(ctx); err != nil {
				return out, err
			}
			field = r.fields[name]
		}
		if field == nil {
			if !empty {
				keep(name, "", raw)
				waiting = waiting || r.fieldsRefused
			}
			continue
		}
		if empty {
			if field.fieldID != "" {
				out.values = append(out.values, placedValue{field: field})
			}
			continue
		}
		value, ok, err := r.fieldValue(ctx, field, raw)
		if err != nil {
			return out, err
		}
		if !ok {
			// An imported value left in the field would read as the current one.
			if field.fieldID != "" {
				out.values = append(out.values, placedValue{field: field})
			}
			keep(name, field.label, raw)
			continue
		}
		if value.Empty() {
			if field.fieldID != "" {
				out.values = append(out.values, placedValue{field: field})
			}
			continue
		}
		out.values = append(out.values, placedValue{field: field, value: value})
		names = append(names, name)
	}
	if !waiting {
		out.names = &names
	}
	return out, nil
}

// fieldValue is raw as a value of the field's conversation field; false when it cannot hold it.
func (r *run) fieldValue(ctx context.Context, field *ticketField, raw json.RawMessage) (domain.FieldValue, bool, error) {
	text, scalar := scalarText(raw)
	if !scalar {
		return domain.FieldValue{}, false, nil
	}
	if field.kind == fdCheckbox {
		switch text {
		case "true":
			text = checkboxYes
		case "false":
			text = checkboxNo
		}
	}
	if strings.TrimSpace(text) == "" {
		return domain.FieldValue{}, true, nil
	}
	var value domain.FieldValue
	if field.becomes != domain.FieldDropdown {
		checked, err := domain.CleanFieldValue(field.becomes, text, nil)
		if err != nil {
			return domain.FieldValue{}, false, nil
		}
		value = checked
	} else if !validOption(text) {
		return domain.FieldValue{}, false, nil
	}
	if err := r.ensureField(ctx, field); err != nil || field.fieldID == "" {
		return domain.FieldValue{}, false, err
	}
	if field.becomes == domain.FieldDropdown {
		// Matched letter for letter. A choice not seen yet may be new at Freshdesk: a sync pass asks
		// for the list before it decides.
		_, mapped := field.choiceOptions[text]
		if _, labelled := field.options[text]; !mapped && !labelled && !r.fieldsListed {
			if err := r.listTicketFields(ctx); err != nil {
				return domain.FieldValue{}, false, err
			}
		}
		id, err := r.fieldOption(ctx, field, text)
		if err != nil || id == "" {
			return domain.FieldValue{}, false, err
		}
		value.OptionID = &id
	}
	return value, true, nil
}

// writeFieldValues puts placed values on a conversation. What a person or an agent set or cleared here
// is left as it is and counted.
func (r *run) writeFieldValues(ctx context.Context, tx pgx.Tx, conversationID string, values []placedValue) error {
	for _, item := range values {
		if item.value.Empty() {
			if _, err := tx.Exec(ctx, `DELETE FROM conversation_field_values WHERE workspace_id=$1 AND conversation_id=$2 AND field_id=$3 AND source='import'`,
				r.workspaceID, conversationID, item.field.fieldID); err != nil {
				return fmt.Errorf("clear imported field value: %w", err)
			}
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO conversation_field_values AS v(workspace_id,conversation_id,field_id,type,value_text,value_number,value_date,option_id,source)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,'import')
			ON CONFLICT (workspace_id,conversation_id,field_id) DO UPDATE SET value_text=EXCLUDED.value_text,value_number=EXCLUDED.value_number,
				value_date=EXCLUDED.value_date,option_id=EXCLUDED.option_id,updated_at=now()
			WHERE v.source='import' AND (v.value_text,v.value_number,v.value_date,v.option_id)
				IS DISTINCT FROM (EXCLUDED.value_text,EXCLUDED.value_number,EXCLUDED.value_date,EXCLUDED.option_id)`,
			r.workspaceID, conversationID, item.field.fieldID, item.field.becomes, item.value.Text, item.value.Number, item.value.Date, item.value.OptionID); err != nil {
			return fmt.Errorf("write field value: %w", err)
		}
	}
	return nil
}

type pendingFields struct {
	ticketID, conversationID string
	placement                placement
}

// hasTicketFields: the account has custom fields, or could not say.
func (r *run) hasTicketFields() bool { return len(r.fields) > 0 || r.fieldsRefused }

// fillTicketFields queues the field values of a ticket the run skips because it did not change, when
// it was imported before fields were (or while their list was refused). A listed ticket brought its
// values with the list; an archived one is read again. It never touches updated_at.
func (r *run) fillTicketFields(ctx context.Context, ref ticketRef, conversationID string, read func() (fdTicket, error)) error {
	key := strconv.FormatInt(ref.id, 10)
	values := ref.customFields
	if values == nil {
		ticket, err := read()
		if errors.Is(err, errNotFound) {
			return nil
		}
		if err != nil {
			return r.ticketFailed(ctx, key, fmt.Errorf("read ticket fields: %w", err))
		}
		values = ticket.CustomFields
	}
	return r.queueFields(ctx, key, conversationID, values)
}

// placeKeptFields queues the values a ticket the run skips still keeps as imported text, so they go
// into their fields once those can take them (room made, a field or a choice listed since). They are
// read from the conversation, not from Freshdesk.
func (r *run) placeKeptFields(ctx context.Context, ticketID int64, conversationID string) error {
	if r.keptValues == nil {
		if err := r.readKeptValues(ctx); err != nil {
			return err
		}
	}
	values := r.keptValues[conversationID]
	if len(values) == 0 {
		return nil
	}
	return r.queueFields(ctx, strconv.FormatInt(ticketID, 10), conversationID, values)
}

// readKeptValues reads the values kept as imported text on this source's conversations; a ticket whose
// fields were never read is filled from Freshdesk instead.
func (r *run) readKeptValues(ctx context.Context) error {
	r.keptValues = map[string]map[string]json.RawMessage{}
	tx, err := r.begin(ctx)
	if err != nil {
		return fmt.Errorf("read kept fields: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // read only
	rows, err := tx.Query(ctx, `SELECT c.id::text,c.origin->'custom_fields' FROM import_items i
		JOIN conversations c ON c.workspace_id=i.workspace_id AND c.id=i.target_id
		WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='ticket' AND i.meta ? 'fields' AND c.origin ? 'custom_fields'`, r.workspaceID, r.ledger.source)
	if err != nil {
		return fmt.Errorf("read kept fields: %w", err)
	}
	var conversationID string
	var raw []byte
	if _, err := pgx.ForEachRow(rows, []any{&conversationID, &raw}, func() error {
		var kept []domain.OriginCustomField
		if err := json.Unmarshal(raw, &kept); err != nil {
			return err
		}
		values := map[string]json.RawMessage{}
		for _, item := range kept {
			values[item.Name] = item.Value
		}
		r.keptValues[conversationID] = values
		return nil
	}); err != nil {
		return fmt.Errorf("read kept fields: %w", err)
	}
	return nil
}

func (r *run) queueFields(ctx context.Context, key, conversationID string, values map[string]json.RawMessage) error {
	placed, err := r.placeFields(ctx, values)
	if err != nil {
		return err
	}
	r.pendingFields = append(r.pendingFields, pendingFields{ticketID: key, conversationID: conversationID, placement: placed})
	if len(r.pendingFields) >= statsBatch {
		return r.flushFields(ctx)
	}
	return nil
}

func (r *run) flushFields(ctx context.Context) error {
	if len(r.pendingFields) == 0 {
		return nil
	}
	tx, err := r.begin(ctx)
	if err != nil {
		return fmt.Errorf("fill ticket fields: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	for _, pending := range r.pendingFields {
		if err := r.writeFieldValues(ctx, tx, pending.conversationID, pending.placement.values); err != nil {
			return err
		}
		var kept []byte
		if len(pending.placement.kept) > 0 {
			if kept, err = json.Marshal(pending.placement.kept); err != nil {
				return fmt.Errorf("encode ticket fields: %w", err)
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE conversations SET origin=CASE WHEN $3::jsonb IS NULL THEN origin-'custom_fields'
				ELSE jsonb_set(origin,'{custom_fields}',$3::jsonb) END
			WHERE workspace_id=$1 AND id=$2 AND origin IS NOT NULL AND origin->'custom_fields' IS DISTINCT FROM $3::jsonb`,
			r.workspaceID, pending.conversationID, kept); err != nil {
			return fmt.Errorf("fill ticket fields: %w", err)
		}
		if pending.placement.names == nil {
			continue
		}
		names, err := json.Marshal(*pending.placement.names)
		if err != nil {
			return fmt.Errorf("encode ticket fields: %w", err)
		}
		// Added to what the entry holds: values placed from the kept ones are some of the ticket's.
		if _, err := tx.Exec(ctx, `UPDATE import_items SET meta=meta||jsonb_build_object('fields',(SELECT COALESCE(jsonb_agg(DISTINCT n),'[]'::jsonb)
				FROM jsonb_array_elements(CASE WHEN jsonb_typeof(meta->'fields')='array' THEN meta->'fields' ELSE '[]'::jsonb END || $4::jsonb) AS n)),updated_at=now()
			WHERE workspace_id=$1 AND source=$2 AND entity='ticket' AND source_id=$3 AND NOT COALESCE(meta->'fields' @> $4::jsonb,false)`, r.workspaceID, r.ledger.source, pending.ticketID, names); err != nil {
			return fmt.Errorf("fill ticket fields: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("fill ticket fields: %w", err)
	}
	r.pendingFields = r.pendingFields[:0]
	return nil
}

// TicketFieldsReport says what became of the account's custom ticket fields.
type TicketFieldsReport struct {
	Fields    []TicketFieldReport   `json:"fields"`
	NotMapped []UnmappedTicketField `json:"not_mapped"`
}

type TicketFieldReport struct {
	Name    string  `json:"name"`
	Label   string  `json:"label"`
	Type    string  `json:"type"`
	Group   string  `json:"group"`
	FieldID *string `json:"field_id"`
	Becomes string  `json:"becomes"`
	// Created: the import made the conversation field (else it shares one the team had).
	Created         bool `json:"created"`
	RequiredOnClose bool `json:"required_on_close"`
	// Source counts the tickets with a value at Freshdesk, Imported those whose value is in (one
	// changed or cleared here included); fewer fails the report.
	Source          int    `json:"source"`
	Imported        int    `json:"imported"`
	KeptChangedHere int    `json:"kept_changed_here"`
	Note            string `json:"note"`
}

// UnmappedTicketField is a field with values no conversation field holds: they stay on their tickets.
type UnmappedTicketField struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	Type    string `json:"type"`
	Tickets int    `json:"tickets"`
	// Reason is why no field holds it, in a few words; empty when not known.
	Reason string `json:"reason"`
}

// whyKept says why the value raw of field (nil when Freshdesk's list has no such field) stayed on a
// ticket.
func (r *run) whyKept(field *ticketField, raw json.RawMessage) string {
	text, scalar := scalarText(raw)
	switch {
	case !scalar:
		return "not a single value"
	case field == nil && r.fieldsRefused:
		return "Freshdesk did not list the fields"
	case field == nil:
		return ""
	case field.full:
		return "no room for more fields"
	case field.becomes == domain.FieldNumber:
		if _, err := domain.CleanFieldValue(field.becomes, text, nil); err != nil {
			return "not a number"
		}
	case field.becomes == domain.FieldDate:
		if _, err := domain.CleanFieldValue(field.becomes, text, nil); err != nil {
			return "not a date"
		}
	case field.becomes == domain.FieldText && utf8.RuneCountInString(text) > domain.MaxFieldText,
		field.becomes == domain.FieldDropdown && utf8.RuneCountInString(text) > domain.MaxFieldOptionLabel:
		return "longer than a field holds"
	case field.becomes == domain.FieldDropdown && len(field.options) >= domain.MaxFieldOptions:
		return "more choices than a dropdown holds"
	}
	return ""
}

// fieldNote says what differs from Freshdesk.
func fieldNote(field *ticketField) string {
	var notes []string
	switch {
	case field.kind == fdNested:
		notes = append(notes, "One dropdown per level; the dependency between levels is not kept.")
	case field.kind == fdCheckbox && field.required:
		notes = append(notes, `A checkbox becomes Yes or No. Freshdesk required it ticked; here "No" also fills it.`)
	case field.kind == fdCheckbox:
		notes = append(notes, "A checkbox becomes Yes or No.")
	case field.asText:
		notes = append(notes, "Imported as text.")
	}
	if field.renamed != "" {
		notes = append(notes, fmt.Sprintf("Named %q: the name was taken by another field.", field.renamed))
	}
	if field.shortened {
		notes = append(notes, "The name was shortened to 80 characters.")
	}
	if field.reused != "" {
		notes = append(notes, fmt.Sprintf("Uses your field %q.", field.reused))
	}
	return strings.Join(notes, " ")
}

// countTicketFields reconciles each field: the tickets that had a value at Freshdesk against those
// whose conversation holds it, and names the values no field holds.
func (r *run) countTicketFields(ctx context.Context, report *Report, ticketIDs, _ []string) error {
	report.TicketFields = TicketFieldsReport{Fields: []TicketFieldReport{}, NotMapped: []UnmappedTicketField{}}
	tx, err := r.begin(ctx)
	if err != nil {
		return fmt.Errorf("reconcile ticket fields: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // read only
	type counted struct{ source, imported int }
	counts := map[string]counted{}
	rows, err := tx.Query(ctx, `SELECT n.name,count(*),count(*) FILTER (WHERE EXISTS(
			SELECT 1 FROM import_items f JOIN conversation_field_values v ON v.workspace_id=f.workspace_id AND v.field_id=f.target_id
			WHERE f.workspace_id=i.workspace_id AND f.source=i.source AND f.entity=$4 AND f.source_id=n.name AND v.conversation_id=i.target_id
				AND (v.source<>'import' OR num_nonnulls(v.value_text,v.value_number,v.value_date,v.option_id)>0)))
		FROM import_items i JOIN conversations c ON c.workspace_id=i.workspace_id AND c.id=i.target_id
		CROSS JOIN LATERAL jsonb_array_elements_text(CASE WHEN jsonb_typeof(i.meta->'fields')='array' THEN i.meta->'fields' ELSE '[]'::jsonb END) AS n(name)
		WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='ticket' AND i.source_id=ANY($3)
		GROUP BY n.name`, r.workspaceID, r.ledger.source, ticketIDs, entityTicketField)
	if err != nil {
		return fmt.Errorf("reconcile ticket fields: %w", err)
	}
	var name string
	var count counted
	if _, err := pgx.ForEachRow(rows, []any{&name, &count.source, &count.imported}, func() error { counts[name] = count; return nil }); err != nil {
		return fmt.Errorf("reconcile ticket fields: %w", err)
	}
	// Counted from the values themselves, not from what this run wrote: a ticket it skips keeps a
	// person's value too.
	changed := map[string]int{}
	rows, err = tx.Query(ctx, `SELECT f.source_id,count(*) FROM import_items i
		JOIN conversation_field_values v ON v.workspace_id=i.workspace_id AND v.conversation_id=i.target_id AND v.source<>'import'
		JOIN import_items f ON f.workspace_id=i.workspace_id AND f.source=i.source AND f.entity=$4 AND f.target_id=v.field_id
		WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='ticket' AND i.source_id=ANY($3)
		GROUP BY f.source_id`, r.workspaceID, r.ledger.source, ticketIDs, entityTicketField)
	if err != nil {
		return fmt.Errorf("reconcile ticket fields: %w", err)
	}
	var kept int
	if _, err := pgx.ForEachRow(rows, []any{&name, &kept}, func() error { changed[name] = kept; return nil }); err != nil {
		return fmt.Errorf("reconcile ticket fields: %w", err)
	}
	for _, name := range r.fieldOrder {
		field := r.fields[name]
		planned := r.opts.DryRun && !field.asText
		if field.full || (field.fieldID == "" && !field.gone && !planned) {
			continue
		}
		item := TicketFieldReport{Name: name, Label: field.label, Type: field.kind, Group: field.group, Becomes: field.becomes, Created: field.created,
			RequiredOnClose: field.required && (field.created || planned), Source: counts[name].source, Imported: counts[name].imported,
			KeptChangedHere: changed[name], Note: fieldNote(field)}
		if field.fieldID != "" {
			item.FieldID = &field.fieldID
		}
		report.TicketFields.Fields = append(report.TicketFields.Fields, item)
	}
	rows, err = tx.Query(ctx, `SELECT e->>'name',max(e->>'label'),count(*),(array_agg(e->'value'))[1] FROM import_items i
		JOIN conversations c ON c.workspace_id=i.workspace_id AND c.id=i.target_id
		CROSS JOIN LATERAL jsonb_array_elements(c.origin->'custom_fields') AS e
		WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='ticket' AND i.source_id=ANY($3)
		GROUP BY 1 ORDER BY 1`, r.workspaceID, r.ledger.source, ticketIDs)
	if err != nil {
		return fmt.Errorf("reconcile ticket fields: %w", err)
	}
	var missed UnmappedTicketField
	var sample []byte
	if _, err := pgx.ForEachRow(rows, []any{&missed.Name, &missed.Label, &missed.Tickets, &sample}, func() error {
		field := r.fields[missed.Name]
		missed.Type, missed.Reason = "", r.whyKept(field, sample)
		if field != nil {
			missed.Type = field.kind
		}
		report.TicketFields.NotMapped = append(report.TicketFields.NotMapped, missed)
		return nil
	}); err != nil {
		return fmt.Errorf("reconcile ticket fields: %w", err)
	}
	return nil
}

// writeTicketFields is the "Custom ticket fields" section of the report.
func writeTicketFields(b *strings.Builder, fields TicketFieldsReport, dryRun bool) {
	if len(fields.Fields) == 0 && len(fields.NotMapped) == 0 {
		return
	}
	b.WriteString("\n## Custom ticket fields\n\n")
	cell := func(value string) string { return strings.ReplaceAll(strings.ReplaceAll(value, "|", "/"), "\n", " ") }
	var required []string
	if len(fields.Fields) > 0 {
		b.WriteString("| Field | Freshdesk type | Becomes | Tickets with a value | Imported | Changed here, kept | Note |\n|---|---|---|---:|---:|---:|---|\n")
		for _, field := range fields.Fields {
			fmt.Fprintf(b, "| %s | %s | %s | %d | %d | %d | %s |\n", cell(field.Label), cell(field.Type), field.Becomes, field.Source, field.Imported, field.KeptChangedHere, cell(field.Note))
			if field.RequiredOnClose {
				required = append(required, cell(field.Label))
			}
		}
	}
	if len(required) > 0 {
		verb := "Required"
		if dryRun {
			verb = "Will be required"
		}
		fmt.Fprintf(b, "\n%s to resolve or close, as in Freshdesk: %s. Change it in Settings, Conversation fields.\n", verb, strings.Join(required, ", "))
	}
	if len(fields.NotMapped) > 0 {
		b.WriteString("\nValues no field can hold stay on their tickets (Imported ticket) and in the export:\n\n")
		for _, field := range fields.NotMapped {
			why := ""
			if field.Reason != "" {
				why = ", " + field.Reason
			}
			fmt.Fprintf(b, "- %s (%s): %d ticket(s)%s\n", cell(field.Label), cell(field.Type), field.Tickets, why)
		}
	}
}

// PreviewTicketField is a custom ticket field and what an import would make of it.
type PreviewTicketField struct {
	Label           string  `json:"label"`
	Group           string  `json:"group"`
	Type            string  `json:"type"`
	Becomes         *string `json:"becomes"`
	RequiredOnClose bool    `json:"required_on_close"`
}

// previewTicketFields lists what each custom field would become.
func (r *run) previewTicketFields(ctx context.Context) (Access, []PreviewTicketField, error) {
	var list []fdTicketField
	err := listAll(ctx, r.client, r.endpoint(ticketFieldsPath, pageQuery()), func(field fdTicketField) error {
		list = append(list, field)
		return nil
	})
	if ctx.Err() != nil {
		return "", nil, ctx.Err()
	}
	out := []PreviewTicketField{}
	if access := accessOf(err, false); access != AccessReadable {
		return access, out, nil
	}
	for _, field := range listedFields(list) {
		out = append(out, PreviewTicketField{Label: field.label, Group: field.group, Type: field.kind, Becomes: &field.becomes, RequiredOnClose: field.required})
	}
	return AccessReadable, out, nil
}
