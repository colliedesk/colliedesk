package domain

import (
	"errors"
	"time"
)

// MaxHelpCenters bounds the help centers of one workspace, the primary included. It is a safety cap
// on rows and pages, not a plan limit.
const MaxHelpCenters = 20

// MaxHelpCenterName bounds the name the app tells help centers apart by.
const MaxHelpCenterName = 100

var (
	// ErrHelpCenterNotFound is a help center id that is not a live help center of the workspace.
	ErrHelpCenterNotFound = errors.New("no help center with this id")
	// ErrHelpCenterLimit refuses a help center beyond MaxHelpCenters.
	ErrHelpCenterLimit = errors.New("a workspace has at most 20 help centers, the primary one included")
	// ErrPrimaryHelpCenter refuses deleting the primary help center, or giving it a handle.
	ErrPrimaryHelpCenter = errors.New("the primary help center cannot be deleted and has no handle")
	// ErrHelpCenterHandleTaken refuses a handle another live help center of the workspace has.
	ErrHelpCenterHandleTaken = errors.New("another help center of this workspace has this handle")
	// ErrRequestFormNeedsEmail refuses turning a help center's request form on while the server sends no
	// email: every request waits for the confirmation email sent to its address.
	ErrRequestFormNeedsEmail = errors.New("the request form needs a server that sends email")
)

// HelpCenterInUseError refuses deleting a help center that live channels serve; Channels names them.
type HelpCenterInUseError struct {
	Channels []ChannelName
}

func (e *HelpCenterInUseError) Error() string {
	return "live channels serve this help center"
}

// HelpCenterSummary is one help center of a workspace as the list shows it. Handle is nil for the
// primary, which is served at the root of the workspace's address.
type HelpCenterSummary struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Handle          *string    `json:"handle"`
	Primary         bool       `json:"primary"`
	Enabled         bool       `json:"enabled"`
	Title           string     `json:"title"`
	Locale          string     `json:"locale"`
	RequireApproval bool       `json:"require_approval"`
	ShowTags        bool       `json:"show_tags"`
	ContentVersion  int64      `json:"content_version"`
	UpdatedAt       *time.Time `json:"updated_at"`
	// URL is the public address; the API sets it. Hostname is the active custom domain, if any.
	URL      string `json:"url"`
	Hostname string `json:"-"`
	// ShowAuthor: an article's page shows its author's public name (null in the table reads false).
	ShowAuthor bool `json:"show_author"`
	// RequestForm: the help center takes requests (its request channel is live and on).
	RequestForm bool `json:"request_form"`
	// RequestSuggestions: a request first shows the articles that may answer it (on by default).
	RequestSuggestions bool `json:"request_suggestions"`
}

// NewHelpCenter is a new help center: Name, Handle and Locale are required, Title defaults to empty
// (the pages show the workspace name), Enabled, ShowTags and ShowAuthor to false (ShowAuthor false
// is stored as not set, so a Freshdesk import may still turn it on).
type NewHelpCenter struct {
	Name, Handle, Title, Locale string
	Enabled, ShowTags           bool
	ShowAuthor                  bool
}

// HelpCenterPatch changes the fields that are not nil.
type HelpCenterPatch struct {
	Name, Handle, Title, Locale *string
	Enabled, ShowTags           *bool
	// ShowAuthor is written only when it differs from what the help center shows (ShowAuthorSQL).
	ShowAuthor *bool
	// RequestForm turns the help center's request form on or off (its request channel); MailReady says
	// the server sends email, without which it is never turned on.
	RequestForm *bool
	MailReady   bool
	// RequestSuggestions turns the articles shown before a request is sent on or off.
	RequestSuggestions *bool
	// Actor is who changes it, for the channel's history.
	ActorAgentID, ActorTokenID string
}

// CleanHelpCenterName trims a help center's name and bounds it.
func CleanHelpCenterName(name string) (string, error) {
	if name == "" {
		return "", nil
	}
	return CleanKBText("name", name, MaxHelpCenterName)
}

// CleanHelpCenterTitle trims a help center's title and bounds it; "" stays "".
func CleanHelpCenterTitle(title string) (string, error) {
	if title == "" {
		return "", nil
	}
	return CleanKBText("title", title, MaxHelpCenterTitle)
}

// HelpCenterPendingRequests are the requests of a help center that wait for their visitor to confirm them.
type HelpCenterPendingRequests struct {
	Count    int                        `json:"count"`
	Requests []HelpCenterPendingRequest `json:"requests"`
}

// HelpCenterPendingRequest is a request waiting for its confirmation, as the team sees it.
type HelpCenterPendingRequest struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Subject   string    `json:"subject"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	FileCount int       `json:"file_count"`
}
