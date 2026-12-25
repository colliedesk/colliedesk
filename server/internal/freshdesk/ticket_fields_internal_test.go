package freshdesk

import (
	"encoding/json"
	"testing"
)

// A value kept as imported text goes into jsonb, which holds neither NUL nor half a surrogate pair.
func TestStorableJSON(t *testing.T) {
	for raw, want := range map[string]string{
		`"a\u0000b"`:            `"ab"`,
		`"a\ud800b"`:            "\"a\uFFFDb\"",
		`{"k\u0000":["<&>",1]}`: `{"k":["<&>",1]}`,
		`12345678901234567890`:  `12345678901234567890`,
		`"plain \u00e9"`:        `"plain é"`,
		`"untouched"`:           `"untouched"`,
	} {
		if got := string(storableJSON(json.RawMessage(raw))); got != want {
			t.Errorf("storableJSON(%s) = %s, want %s", raw, got, want)
		}
	}
}
