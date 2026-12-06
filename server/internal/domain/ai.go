package domain

import (
	"errors"
	"time"
)

// ErrAIDraftNotReady refuses a reply that names an AI draft which is not this conversation's, not
// written yet, or already sent, discarded or replaced.
var ErrAIDraftNotReady = errors.New("that AI draft is not ready to send from this conversation")

// ErrSyncedFromFreshdesk refuses a message to the customer on a conversation an import keeps in sync with
// Freshdesk (#98), until the team switches: Freshdesk is still where they answer, and a reply from here
// would start a thread Freshdesk never sees. Notes and drafts are not refused.
var ErrSyncedFromFreshdesk = errors.New("the conversation is kept in sync with Freshdesk until the team switches")

// SyncedFromFreshdeskError is ErrSyncedFromFreshdesk naming the import that keeps the conversation in
// sync, so the refusal says which import to switch.
type SyncedFromFreshdeskError struct{ ImportID string }

func (e *SyncedFromFreshdeskError) Error() string { return ErrSyncedFromFreshdesk.Error() }

// Is makes errors.Is(err, ErrSyncedFromFreshdesk) true.
func (e *SyncedFromFreshdeskError) Is(target error) bool { return target == ErrSyncedFromFreshdesk }

// SyncedFromFreshdeskMessage is what a person or an AI agent reads when ErrSyncedFromFreshdesk refuses a
// reply; importID is the import that keeps it in sync.
func SyncedFromFreshdeskMessage(importID string) string {
	return "This conversation is kept in sync with Freshdesk, which is still where you answer customers. " +
		"Reply in Freshdesk (a note here works); once your support email reaches Colliedesk, an admin selects I have switched " +
		"(Settings > Data, or POST /api/v1/imports/" + importID + "/switch) and you can reply here."
}

// AIDraftFile is a file left with a written reply draft: only the team sees it until a person sends
// the draft with it.
type AIDraftFile struct {
	ID          string    `json:"id"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"content_type"`
	Size        int64     `json:"size"`
	CreatedAt   time.Time `json:"created_at"`
}
