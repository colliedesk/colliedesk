package domain

import (
	"slices"
	"strings"
	"unicode"
)

// fillerReasons are words a model writes in a reason it was made to give and had none for.
var fillerReasons = []string{"placeholder", "reason", "string", "text", "none", "null", "nil", "undefined", "na", "tbd", "todo", "test", "unknown", "example", "lorem ipsum"}

// IsFillerReason says whether a reason a model gave says nothing: no words, a single letter, or a stand-in such
// as "placeholder" or "N/A", alone.
func IsFillerReason(reason string) bool {
	letters := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' {
			return unicode.ToLower(r)
		}
		return -1
	}, reason)
	letters = strings.Join(strings.Fields(letters), " ")
	return len([]rune(letters)) < 2 || slices.Contains(fillerReasons, letters)
}
