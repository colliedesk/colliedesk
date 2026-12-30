package domain

import (
	"strings"
	"unicode/utf8"
)

// MaxPersonNameRunes bounds a person's first, last and display name after trimming; each is a label in
// lists, not a signature.
const MaxPersonNameRunes = 80

// FullName is the display name a person starts with: their first and last name together. Without a first
// name there is none, and when both do not fit a display name it is the first name alone, never a cut one.
func FullName(first, last string) string {
	if first == "" {
		return ""
	}
	full := strings.TrimSpace(first + " " + last)
	if utf8.RuneCountInString(full) > MaxPersonNameRunes {
		return first
	}
	return full
}
