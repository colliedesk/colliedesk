package mcpserver

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

type fieldOptionOut struct {
	ID       string `json:"id,omitempty"`
	Label    string `json:"label"`
	Archived bool   `json:"archived"`
}

type restField struct {
	ID              string           `json:"id"`
	Name            string           `json:"name"`
	Type            string           `json:"type"`
	RequiredOnClose bool             `json:"required_on_close"`
	Position        int              `json:"position"`
	ArchivedAt      *string          `json:"archived_at"`
	Options         []fieldOptionOut `json:"options"`
	Conversations   *int             `json:"conversations"`
	ImportedFrom    *string          `json:"imported_from"`
	UpdatedAt       string           `json:"updated_at"`
}

type fieldOut struct {
	ID              string           `json:"id"`
	Name            string           `json:"name"`
	Type            string           `json:"type"`
	RequiredOnClose bool             `json:"required_on_close"`
	Position        int              `json:"position"`
	Archived        bool             `json:"archived"`
	Options         []fieldOptionOut `json:"options"`
	Conversations   *int             `json:"conversations,omitempty"`
	ImportedFrom    string           `json:"imported_from,omitempty"`
	UpdatedAt       string           `json:"updated_at"`
}

func (f restField) out() fieldOut {
	out := fieldOut{ID: f.ID, Name: f.Name, Type: f.Type, RequiredOnClose: f.RequiredOnClose, Position: f.Position, Archived: f.ArchivedAt != nil,
		Options: f.Options, Conversations: f.Conversations, UpdatedAt: f.UpdatedAt}
	if out.Options == nil {
		out.Options = []fieldOptionOut{}
	}
	if f.ImportedFrom != nil {
		out.ImportedFrom = *f.ImportedFrom
	}
	return out
}

// conversationFields are the field definitions, fields in use first.
func (c *call) conversationFields(query url.Values) ([]restField, error) {
	var list struct {
		Items []restField `json:"items"`
	}
	if err := c.get("/api/v1/conversation-fields", query, &list); err != nil {
		return nil, err
	}
	return list.Items, nil
}

// namedField finds a field by id or by name ignoring case, one in use before an archived one, or the
// other way round with archivedFirst.
func namedField(fields []restField, who string, archivedFirst bool) (restField, error) {
	who = strings.TrimSpace(who)
	var found *restField
	for i, field := range fields {
		if strings.EqualFold(field.ID, who) {
			return field, nil
		}
		if strings.EqualFold(field.Name, who) && (found == nil || (found.ArchivedAt != nil) != archivedFirst) {
			found = &fields[i]
		}
	}
	if found != nil {
		return *found, nil
	}
	names := make([]string, 0, len(fields))
	for _, field := range fields {
		if field.ArchivedAt == nil || archivedFirst {
			names = append(names, field.Name)
		}
	}
	if len(names) == 0 {
		return restField{}, &toolError{fmt.Sprintf("No field is named %q: this workspace has none yet (colliedesk_conversation_field_save creates one).", who)}
	}
	return restField{}, &toolError{fmt.Sprintf("No field is named %q. Fields: %s.", who, strings.Join(names, ", "))}
}

func conversationFieldsList(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		IncludeArchived bool `json:"include_archived"`
		Counts          bool `json:"counts"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if !args.IncludeArchived {
		query.Set("archived", "false")
	}
	if args.Counts {
		query.Set("counts", "true")
	}
	fields, err := c.conversationFields(query)
	if err != nil {
		return nil, err
	}
	out := make([]fieldOut, 0, len(fields))
	for _, field := range fields {
		out = append(out, field.out())
	}
	return map[string]any{"fields": out}, nil
}

type fieldSaveArgs struct {
	Field           string            `json:"field"`
	Name            string            `json:"name"`
	Type            string            `json:"type"`
	RequiredOnClose *bool             `json:"required_on_close"`
	Position        *int              `json:"position"`
	Options         []string          `json:"options"`
	AddOptions      []string          `json:"add_options"`
	RenameOptions   map[string]string `json:"rename_options"`
	ArchiveOptions  []string          `json:"archive_options"`
	RestoreOptions  []string          `json:"restore_options"`
}

func (a fieldSaveArgs) editsOptions() bool {
	return len(a.AddOptions)+len(a.RenameOptions)+len(a.ArchiveOptions)+len(a.RestoreOptions) > 0
}

func conversationFieldCreate(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[fieldSaveArgs](arguments)
	if err != nil {
		return nil, err
	}
	if args.Name == "" || args.Type == "" || args.Field != "" || args.Position != nil || args.editsOptions() {
		return nil, &toolError{"create takes name, type and, optionally, required_on_close and, for a dropdown, options."}
	}
	body := map[string]any{"name": args.Name, "type": args.Type}
	if args.RequiredOnClose != nil {
		body["required_on_close"] = *args.RequiredOnClose
	}
	if args.Options != nil {
		body["options"] = args.Options
	}
	var field restField
	if err := c.send(http.MethodPost, "/api/v1/conversation-fields", body, &field); err != nil {
		return nil, err
	}
	return map[string]any{"field": field.out()}, nil
}

// existingField reads the field an action names.
func (c *call) existingField(arguments map[string]any, archivedFirst bool) (restField, fieldSaveArgs, error) {
	args, err := decodeArguments[fieldSaveArgs](arguments)
	if err != nil {
		return restField{}, args, err
	}
	if args.Field == "" {
		return restField{}, args, &toolError{"Name the field in field, by its name or id (colliedesk_conversation_fields_list)."}
	}
	fields, err := c.conversationFields(nil)
	if err != nil {
		return restField{}, args, err
	}
	field, err := namedField(fields, args.Field, archivedFirst)
	return field, args, err
}

func (c *call) changeField(field restField, change map[string]any) (any, error) {
	change["updated_at"] = field.UpdatedAt
	c.notFound = "No field with that id in this workspace. List them with colliedesk_conversation_fields_list."
	var changed restField
	if err := c.send(http.MethodPatch, "/api/v1/conversation-fields/"+url.PathEscape(field.ID), change, &changed); err != nil {
		return nil, err
	}
	return map[string]any{"field": changed.out()}, nil
}

func conversationFieldEdit(c *call, arguments map[string]any) (any, error) {
	field, args, err := c.existingField(arguments, false)
	if err != nil {
		return nil, err
	}
	if args.Type != "" || args.Options != nil {
		return nil, &toolError{"A field keeps its type, and edit changes options with add_options, rename_options, archive_options and restore_options."}
	}
	change := map[string]any{}
	if args.Name != "" {
		change["name"] = args.Name
	}
	if args.RequiredOnClose != nil {
		change["required_on_close"] = *args.RequiredOnClose
	}
	if args.Position != nil {
		change["position"] = *args.Position
	}
	if args.editsOptions() {
		options, err := changedOptions(field, args)
		if err != nil {
			return nil, err
		}
		change["options"] = options
	}
	if len(change) == 0 {
		return nil, &toolError{"Nothing to change. Give name, required_on_close, position or a change of options."}
	}
	return c.changeField(field, change)
}

// changedOptions is the field's whole list of options with the changes applied, as the API takes it.
func changedOptions(field restField, args fieldSaveArgs) ([]map[string]any, error) {
	labels := make([]string, len(field.Options))
	for i, option := range field.Options {
		labels[i] = option.Label
	}
	at := func(label string) (int, error) {
		if i := slices.Index(labels, label); i >= 0 {
			return i, nil
		}
		if i := slices.IndexFunc(labels, func(have string) bool { return strings.EqualFold(have, label) }); i >= 0 {
			return i, nil
		}
		return 0, &toolError{fmt.Sprintf("%s has no option %q. Options: %s.", field.Name, label, strings.Join(labels, ", "))}
	}
	options := make([]map[string]any, len(field.Options))
	for i, option := range field.Options {
		options[i] = map[string]any{"id": option.ID, "label": option.Label, "archived": option.Archived}
	}
	for from, to := range args.RenameOptions {
		i, err := at(from)
		if err != nil {
			return nil, err
		}
		options[i]["label"] = to
	}
	for archived, list := range map[bool][]string{true: args.ArchiveOptions, false: args.RestoreOptions} {
		for _, label := range list {
			i, err := at(label)
			if err != nil {
				return nil, err
			}
			options[i]["archived"] = archived
		}
	}
	for _, label := range args.AddOptions {
		options = append(options, map[string]any{"label": label})
	}
	return options, nil
}

func conversationFieldArchive(c *call, arguments map[string]any) (any, error) {
	field, _, err := c.existingField(arguments, false)
	if err != nil {
		return nil, err
	}
	return c.changeField(field, map[string]any{"archived": true})
}

func conversationFieldRestore(c *call, arguments map[string]any) (any, error) {
	field, _, err := c.existingField(arguments, true)
	if err != nil {
		return nil, err
	}
	return c.changeField(field, map[string]any{"archived": false})
}

func conversationFieldDelete(c *call, arguments map[string]any) (any, error) {
	field, _, err := c.existingField(arguments, false)
	if err != nil {
		return nil, err
	}
	if err := c.send(http.MethodDelete, "/api/v1/conversation-fields/"+url.PathEscape(field.ID), nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": field.Name}, nil
}

type restFieldValues struct {
	Items []struct {
		Field struct {
			ID              string `json:"id"`
			Name            string `json:"name"`
			Type            string `json:"type"`
			RequiredOnClose bool   `json:"required_on_close"`
			Archived        bool   `json:"archived"`
		} `json:"field"`
		Value *string `json:"value"`
	} `json:"items"`
	MissingToClose []domain.NamedField `json:"missing_to_close"`
}

func (values restFieldValues) missing() []string {
	names := make([]string, 0, len(values.MissingToClose))
	for _, field := range values.MissingToClose {
		names = append(names, field.Name)
	}
	return names
}

func (c *call) fieldValues(conversationID string) (restFieldValues, error) {
	var values restFieldValues
	err := c.get("/api/v1/conversations/"+url.PathEscape(conversationID)+"/fields", nil, &values)
	return values, err
}

// conversationFieldOut is a field of a conversation without its value, which is customer text.
type conversationFieldOut struct {
	Name            string `json:"name"`
	Type            string `json:"type"`
	RequiredOnClose bool   `json:"required_on_close"`
	Archived        bool   `json:"archived,omitempty"`
}

type fieldValueOut struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// fieldChanges turns values by field name into the changes of the API, refusing an unknown name
// before anything is written.
func (c *call) fieldChanges(conversationID string, values map[string]*string) ([]map[string]any, error) {
	if len(values) == 0 {
		return nil, nil
	}
	current, err := c.fieldValues(conversationID)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, item := range current.Items {
		names = append(names, item.Field.Name)
	}
	changes := []map[string]any{}
	for name, value := range values {
		id := ""
		for _, item := range current.Items {
			if strings.EqualFold(item.Field.Name, strings.TrimSpace(name)) && (id == "" || !item.Field.Archived) {
				id = item.Field.ID
			}
		}
		if id == "" {
			if len(names) == 0 {
				return nil, &toolError{fmt.Sprintf("No field is named %q: this workspace has none. Nothing was changed.", name)}
			}
			return nil, &toolError{fmt.Sprintf("No field is named %q. Fields: %s. Nothing was changed.", name, strings.Join(names, ", "))}
		}
		changes = append(changes, map[string]any{"id": id, "value": value})
	}
	return changes, nil
}

// fieldCondition is one condition of the fields argument of colliedesk_inbox_search.
type fieldCondition struct {
	Name string     `json:"name"`
	Is   stringList `json:"is"`
	None bool       `json:"none"`
	Any  bool       `json:"any"`
	Min  string     `json:"min"`
	Max  string     `json:"max"`
}

// fieldFilter is the `field` query of GET /conversations for conditions that name their fields.
func (c *call) fieldFilter(conditions []fieldCondition) (string, error) {
	fields, err := c.conversationFields(nil)
	if err != nil {
		return "", err
	}
	// A comma separates conditions and the server reads the text of one percent-decoded.
	escape := strings.NewReplacer("%", "%25", ",", "%2C")
	var parts []string
	for _, condition := range conditions {
		field, err := namedField(fields, condition.Name, false)
		if err != nil {
			return "", err
		}
		for _, text := range condition.Is {
			parts = append(parts, field.ID+".is."+escape.Replace(text))
		}
		if condition.None {
			parts = append(parts, field.ID+".none")
		}
		if condition.Any {
			parts = append(parts, field.ID+".any")
		}
		if condition.Min != "" {
			parts = append(parts, field.ID+".min."+escape.Replace(condition.Min))
		}
		if condition.Max != "" {
			parts = append(parts, field.ID+".max."+escape.Replace(condition.Max))
		}
	}
	return strings.Join(parts, ","), nil
}

// missingFieldsText says what stops a resolve and how to get past it in one call.
func (c *call) missingFieldsText(failure *restError) string {
	var body struct {
		Error struct {
			Missing []struct {
				ConversationID string              `json:"conversation_id"`
				Ref            string              `json:"ref"`
				Fields         []domain.NamedField `json:"fields"`
			} `json:"missing"`
		} `json:"error"`
	}
	_ = json.Unmarshal(failure.Body, &body)
	options := c.optionsByField()
	var each []string
	for i, conversation := range body.Error.Missing {
		if i == 10 {
			each = append(each, fmt.Sprintf("and %d more", len(body.Error.Missing)-i))
			break
		}
		each = append(each, conversation.Ref+" (conversation_id "+conversation.ConversationID+"): "+describeFields(conversation.Fields, options))
	}
	return "Nothing was changed. " + failure.Message + " Empty required fields: " + strings.Join(each, "; ") +
		". Set them together with the status in one call per conversation: colliedesk_conversation_update with fields {\"<field name>\": \"<value>\"} and status."
}

// optionsByField are each dropdown's offered options, the first 20, so a refusal can name what to set;
// without them the agent looks them up.
func (c *call) optionsByField() map[string][]string {
	options := map[string][]string{}
	if fields, err := c.conversationFields(url.Values{"archived": {"false"}}); err == nil {
		for _, field := range fields {
			for _, option := range field.Options {
				if !option.Archived && len(options[field.ID]) < 20 {
					options[field.ID] = append(options[field.ID], option.Label)
				}
			}
		}
	}
	return options
}

// describeFields names fields with what each takes: "Product (dropdown: Desk, Chair), Order (text)".
func describeFields(fields []domain.NamedField, options map[string][]string) string {
	names := make([]string, len(fields))
	for i, field := range fields {
		kind := field.Type
		if labels := options[field.ID]; len(labels) > 0 {
			kind += ": " + strings.Join(labels, ", ")
		}
		names[i] = field.Name + " (" + kind + ")"
	}
	return strings.Join(names, ", ")
}
