package domain

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The types of a conversation field. A field keeps its type for good.
const (
	FieldText     = "text"
	FieldNumber   = "number"
	FieldDropdown = "dropdown"
	FieldDate     = "date"
)

// FieldTypes are the types in the order the app offers them.
var FieldTypes = []string{FieldText, FieldNumber, FieldDropdown, FieldDate}

// Limits of conversation fields.
const (
	MaxFieldsInUse      = 100
	MaxFieldsTotal      = 300
	MaxFieldOptions     = 1000
	MaxFieldName        = 80
	MaxFieldOptionLabel = 500
	MaxFieldText        = 10000
	// MaxFieldsPerCall bounds the values one call may set.
	MaxFieldsPerCall = 100
	// MaxFieldConditions bounds the conditions of the `field` filter.
	MaxFieldConditions = 20
)

// Who wrote a field value last. A cleared value keeps it, so an import does not fill it again.
const (
	FieldSourcePerson = "person"
	FieldSourceToken  = "token"
	FieldSourceImport = "import"
)

// FieldOption is one option of a dropdown field.
type FieldOption struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Archived bool   `json:"archived"`
}

// ConversationField is a field the team keeps on every conversation.
type ConversationField struct {
	ID              string        `json:"id"`
	Name            string        `json:"name"`
	Type            string        `json:"type"`
	RequiredOnClose bool          `json:"required_on_close"`
	Position        int           `json:"position"`
	ArchivedAt      *time.Time    `json:"archived_at"`
	Options         []FieldOption `json:"options"`
	// Conversations is how many conversations hold a value of it; nil unless asked for.
	Conversations *int `json:"conversations"`
	// ImportedFrom is "freshdesk" for a field an import created.
	ImportedFrom *string   `json:"imported_from"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// NamedField names a field: in a refusal to close, and on a value.
type NamedField struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

// FieldOfValue is the field a value belongs to.
type FieldOfValue struct {
	NamedField
	RequiredOnClose bool `json:"required_on_close"`
	Archived        bool `json:"archived"`
}

// ConversationFieldValue is one field of one conversation, with its value or nil.
type ConversationFieldValue struct {
	Field         FieldOfValue `json:"field"`
	Value         *string      `json:"value"`
	OptionID      *string      `json:"option_id"`
	Source        *string      `json:"source"`
	UpdatedAt     *time.Time   `json:"updated_at"`
	UpdatedByName *string      `json:"updated_by_name"`
}

// ConversationFieldValues is what a conversation's Fields block shows.
type ConversationFieldValues struct {
	Items []ConversationFieldValue `json:"items"`
	// MissingToClose are the required fields still empty that stop it from being resolved or closed.
	MissingToClose []NamedField `json:"missing_to_close"`
}

// ConversationMissingFields is one conversation that cannot be resolved or closed yet.
type ConversationMissingFields struct {
	ConversationID string       `json:"conversation_id"`
	Ref            string       `json:"ref"`
	Fields         []NamedField `json:"fields"`
}

// RequiredFieldsError refuses a resolve or close (Status) while required fields are empty.
type RequiredFieldsError struct {
	Status  string
	Missing []ConversationMissingFields
}

// Error names the fields in one sentence, as the person reads it.
func (e *RequiredFieldsError) Error() string {
	var names []string
	seen := map[string]bool{}
	for _, conversation := range e.Missing {
		for _, field := range conversation.Fields {
			if !seen[field.ID] {
				seen[field.ID] = true
				names = append(names, field.Name)
			}
		}
	}
	what := "this conversation"
	if len(e.Missing) > 1 {
		what = "these " + strconv.Itoa(len(e.Missing)) + " conversations"
	}
	verb := "resolve "
	if e.Status == "closed" {
		verb = "close "
	}
	return "Fill in " + joinWithAnd(names) + " before you " + verb + what + "."
}

func joinWithAnd(values []string) string {
	if len(values) < 2 {
		return strings.Join(values, "")
	}
	return strings.Join(values[:len(values)-1], ", ") + " and " + values[len(values)-1]
}

var (
	ErrFieldNotFound  = errors.New("field not found")
	ErrFieldNameTaken = errors.New("a field with this name already exists")
	ErrFieldLimit     = errors.New("a workspace keeps at most 100 fields in use and 300 with archived ones")
	ErrFieldInUse     = errors.New("the field holds values or a saved view uses it; archive it instead")
	ErrFieldChanged   = errors.New("the field changed since it was read")
)

// FieldValueError refuses a value, a field definition or a filter; Message says how to fix it.
type FieldValueError struct{ Message string }

func (e *FieldValueError) Error() string { return e.Message }

func fieldValueError(message string) error { return &FieldValueError{Message: message} }

// FieldValue is a checked value of one field: at most one of its parts is set, none for an empty value.
type FieldValue struct {
	Text, Number, Date, OptionID *string
}

// Empty reports whether it holds nothing: the value clears the field.
func (v FieldValue) Empty() bool {
	return v.Text == nil && v.Number == nil && v.Date == nil && v.OptionID == nil
}

// String is the value as it was checked: the option's id for a dropdown.
func (v FieldValue) String() string {
	for _, part := range []*string{v.Text, v.Number, v.Date, v.OptionID} {
		if part != nil {
			return *part
		}
	}
	return ""
}

// numberPattern is a decimal number with an optional exponent; NaN and Infinity are not numbers here.
var numberPattern = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d{1,2})?$`)

// CleanFieldValue checks raw as a value of a field of kind and returns it as it is stored. It is the
// one place a value is checked, for the API, the web app, MCP and imports. A blank value is empty. A
// dropdown takes an option's id or label (exactly, else the only one that matches ignoring case); an
// archived option is returned too, and the caller decides whether it may be set.
func CleanFieldValue(kind, raw string, options []FieldOption) (FieldValue, error) {
	if strings.TrimSpace(raw) == "" {
		return FieldValue{}, nil
	}
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		return FieldValue{}, fieldValueError("A value holds characters that cannot be stored.")
	}
	switch kind {
	case FieldText:
		if utf8.RuneCountInString(raw) > MaxFieldText {
			return FieldValue{}, fieldValueError("A text value takes at most 10,000 characters.")
		}
		return FieldValue{Text: &raw}, nil
	case FieldNumber:
		value := strings.TrimSpace(raw)
		if len(value) > 64 || !numberPattern.MatchString(value) {
			return FieldValue{}, fieldValueError(strconv.Quote(truncateRunes(value, 40)) + " is not a number: write digits, such as 1024 or -12.50.")
		}
		return FieldValue{Number: &value}, nil
	case FieldDate:
		value := strings.TrimSpace(raw)
		if parsed, err := time.Parse(time.DateOnly, value); err != nil || parsed.Year() < 1 {
			return FieldValue{}, fieldValueError(strconv.Quote(truncateRunes(value, 40)) + " is not a date: write YYYY-MM-DD, such as 2026-12-31.")
		}
		return FieldValue{Date: &value}, nil
	case FieldDropdown:
		if id := matchOption(raw, options); id != "" {
			return FieldValue{OptionID: &id}, nil
		}
		return FieldValue{}, fieldValueError(strconv.Quote(truncateRunes(raw, 80)) + " is not one of its options: " + optionNames(options) + ".")
	}
	return FieldValue{}, fieldValueError("Unknown field type.")
}

// matchOption is the id of the option raw names: its id, its exact label, else the only label that
// matches ignoring case and surrounding spaces; "" for none.
func matchOption(raw string, options []FieldOption) string {
	for _, option := range options {
		if option.ID == raw || option.Label == raw {
			return option.ID
		}
	}
	found := ""
	for _, option := range options {
		if strings.EqualFold(strings.TrimSpace(option.Label), strings.TrimSpace(raw)) {
			if found != "" {
				return ""
			}
			found = option.ID
		}
	}
	return found
}

// optionNames lists the options a person may pick, at most 20 of them.
func optionNames(options []FieldOption) string {
	var names []string
	for _, option := range options {
		if !option.Archived {
			names = append(names, strconv.Quote(option.Label))
		}
	}
	if len(names) == 0 {
		return "it has none in use"
	}
	if len(names) > 20 {
		names = append(names[:20], "…")
	}
	return strings.Join(names, ", ")
}

func truncateRunes(value string, max int) string {
	if utf8.RuneCountInString(value) <= max {
		return value
	}
	return string([]rune(value)[:max]) + "…"
}
