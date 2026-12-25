package domain

import (
	"strings"
	"testing"
)

func TestCleanFieldValueByType(t *testing.T) {
	options := []FieldOption{{ID: "11111111-1111-1111-1111-111111111111", Label: "Pro"},
		{ID: "22222222-2222-2222-2222-222222222222", Label: "pro"},
		{ID: "33333333-3333-3333-3333-333333333333", Label: "Desk", Archived: true}}
	for name, test := range map[string]struct {
		kind, raw, want string
		refused         bool
	}{
		"text keeps its spaces":        {kind: FieldText, raw: "  A-1\nsecond line ", want: "  A-1\nsecond line "},
		"blank text clears":            {kind: FieldText, raw: " \n ", want: ""},
		"text too long":                {kind: FieldText, raw: strings.Repeat("é", MaxFieldText+1), refused: true},
		"text at the limit":            {kind: FieldText, raw: strings.Repeat("é", MaxFieldText), want: strings.Repeat("é", MaxFieldText)},
		"text with a NUL":              {kind: FieldText, raw: "a\x00", refused: true},
		"a long number keeps digits":   {kind: FieldNumber, raw: "123456789012345678", want: "123456789012345678"},
		"a decimal":                    {kind: FieldNumber, raw: " -12.50 ", want: "-12.50"},
		"an exponent":                  {kind: FieldNumber, raw: "1.2e5", want: "1.2e5"},
		"not a number":                 {kind: FieldNumber, raw: "12,5", refused: true},
		"NaN is not a number":          {kind: FieldNumber, raw: "NaN", refused: true},
		"a huge exponent":              {kind: FieldNumber, raw: "1e999999", refused: true},
		"a date":                       {kind: FieldDate, raw: "2026-12-31", want: "2026-12-31"},
		"not a date":                   {kind: FieldDate, raw: "31/12/2026", refused: true},
		"a day that does not exist":    {kind: FieldDate, raw: "2026-02-30", refused: true},
		"an option by label":           {kind: FieldDropdown, raw: "Pro", want: options[0].ID},
		"the exact label wins":         {kind: FieldDropdown, raw: "pro", want: options[1].ID},
		"an option by id":              {kind: FieldDropdown, raw: options[2].ID, want: options[2].ID},
		"a label in another case":      {kind: FieldDropdown, raw: "DESK", want: options[2].ID},
		"two labels match ignoring it": {kind: FieldDropdown, raw: "PRO", refused: true},
		"no such option":               {kind: FieldDropdown, raw: "Chair", refused: true},
	} {
		value, err := CleanFieldValue(test.kind, test.raw, options)
		if test.refused {
			if err == nil {
				t.Errorf("%s: stored %q", name, value.String())
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if value.String() != test.want {
			t.Errorf("%s: got %q, want %q", name, value.String(), test.want)
		}
	}
}

// The refusal of a value says what would be accepted, so an agent can fix its call.
func TestCleanFieldValueNamesTheOptions(t *testing.T) {
	_, err := CleanFieldValue(FieldDropdown, "Chair", []FieldOption{{ID: "a", Label: "Desk"}, {ID: "b", Label: "Old", Archived: true}})
	if err == nil || !strings.Contains(err.Error(), "Desk") || strings.Contains(err.Error(), "Old") {
		t.Fatalf("err = %v, want the options in use named", err)
	}
}
