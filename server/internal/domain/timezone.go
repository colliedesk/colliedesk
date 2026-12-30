package domain

import "time"

// ValidTimezone says whether value is an IANA timezone name. "Local" is the server's own, not a place.
func ValidTimezone(value string) bool {
	if value == "" || value == "Local" {
		return false
	}
	_, err := time.LoadLocation(value)
	return err == nil
}
