package domain

import (
	"errors"
	"time"
)

// What a time entry holds: whole minutes, a day at most, and a note of at most this many characters.
// An entry may be dated back to 1970 (a year typed as "26" is a slip, and the entry would leave every
// report), and ahead by no more than MaxTimeEntryAhead.
const (
	MaxTimeEntryMinutes = 1440
	MaxTimeEntryNote    = 2000
	MaxTimeEntryAhead   = 24 * time.Hour
	MaxTimeExportRows   = 50_000
	MaxTimeCompanies    = 500
)

var (
	ErrNotYourTimeEntry = errors.New("not your time entry")
	ErrTimeEntryDeleted = errors.New("time entry deleted")
	// ErrTooManyTimeEntries: the period has more entries than one file holds.
	ErrTooManyTimeEntries = errors.New("too many time entries for one file")
)

// LoggedTime is a time entry as the person reading it sees it: whether an import brought it, and
// whether they may change it.
type LoggedTime struct {
	TimeEntry
	Imported bool `json:"imported"`
	Editable bool `json:"editable"`
}

// TimeTotals adds up time entries. Conversations counts the ones that have any.
type TimeTotals struct {
	Minutes         int `json:"minutes"`
	BillableMinutes int `json:"billable_minutes"`
	Entries         int `json:"entries"`
	Conversations   int `json:"conversations"`
}

// TimeCompany is the time of the customers of one company; Company is nil for customers without one.
type TimeCompany struct {
	Company *string `json:"company"`
	TimeTotals
}

// TimeReport is the time logged over the days From to To of the workspace's Timezone.
type TimeReport struct {
	From           string        `json:"from"`
	To             string        `json:"to"`
	Timezone       string        `json:"timezone"`
	Total          TimeTotals    `json:"total"`
	Companies      []TimeCompany `json:"companies"`
	CompaniesTotal int           `json:"companies_total"`
}

// TimeRow is one entry of the CSV file of a time report.
type TimeRow struct {
	EntryID      string
	ExecutedAt   time.Time
	Company      string
	Contact      string
	Conversation string
	Subject      string
	Agent        string
	ViaToken     string
	Minutes      int
	Billable     bool
	Note         string
}
