package domain

import (
	"strings"
	"unicode"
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

// PublicNameInvalid is why a public_name that is no name is refused.
const PublicNameInvalid = "public_name must be a string of at most 80 characters without control characters; send null or an empty string to clear it."

// PersonNameInvalid is why a first, last or display name that is no name is refused.
func PersonNameInvalid(field string) string {
	return field + " must be a string of at most 80 characters without control characters; send an empty string to clear it."
}

// PersonName trims a first, last or display name; a refusal names the field and says why the value may not be
// stored. An empty result is valid: it clears the name.
func PersonName(field, raw string) (name, refusal string) {
	name, ok := normalizeName(raw)
	if !ok {
		return "", PersonNameInvalid(field)
	}
	return name, ""
}

// PublicName is PersonName for the name customers see on the help center, which is never an email address.
func PublicName(raw string) (name, refusal string) {
	name, ok := normalizeName(raw)
	if !ok {
		return "", PublicNameInvalid
	}
	if strings.Contains(name, "@") {
		return "", "A public name is shown to customers; write a name, not an email address."
	}
	return name, ""
}

// normalizeName refuses control characters and the text-direction overrides, so a name cannot break a line or
// reorder the text around it.
func normalizeName(raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > MaxPersonNameRunes {
		return "", false
	}
	for _, r := range name {
		if unicode.IsControl(r) || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) {
			return "", false
		}
	}
	return name, true
}
