package freshdesk

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Report statuses. A partial import is FAILED: every missing item is listed.
const (
	StatusOK     = "OK"
	StatusFailed = "FAILED"
	StatusDryRun = "DRY_RUN"
	// StatusUnverified: nothing failed, but the expected totals could not be
	// confirmed from an independent source, so completeness is not proven.
	StatusUnverified = "UNVERIFIED"
	// StatusInterim is the report of a ModeRecent run in which nothing failed: a slice of recent
	// tickets, with the account-wide steps and checks left to the full run that follows. It never proves
	// completeness. A slice with a failure is FAILED, with Interim still true.
	StatusInterim = "INTERIM"
)

type EntityCount struct {
	Source   int `json:"source"`
	Imported int `json:"imported"`
	Failed   int `json:"failed"`
}

type TicketCount struct {
	EntityCount
	DeletedAtSource []string `json:"deleted_at_source"`
	Trashed         []string `json:"trashed"`
	Spam            []string `json:"spam"`
	AbsentIDs       int      `json:"absent_ids"`
	Archived        int      `json:"archived"`
	HighestID       int64    `json:"highest_existing_id"`
	HighestProbedID int64    `json:"highest_probed_id"`
	ProbedIDs       int      `json:"probed_ids"`
	// UnresolvedIDs are ids below the highest existing ticket that answered 404 while the
	// archive endpoint was refused: each may be deleted or archived, so the customer must
	// check them in Freshdesk. Empty when the archive could be checked.
	UnresolvedIDs []string `json:"unresolved_ids"`
}

// RateLimitStats counts the waits the importer made for Freshdesk rate limits.
type RateLimitStats struct {
	// Pauses are one-minute waits after a response with X-Ratelimit-Remaining 0 (or at the reserve
	// left to other integrations, Options.ReserveRateLimit).
	Pauses int `json:"pauses_remaining_zero"`
	// Throttled counts HTTP 429 responses.
	Throttled   int     `json:"http_429"`
	WaitSeconds float64 `json:"wait_seconds"`
}

// Verification says how an expected total was established independently of
// the list endpoints the importer reads.
type Verification struct {
	Verified bool   `json:"verified"`
	Method   string `json:"method"`
	Detail   string `json:"detail"`
	// Cause names the one reason a total is unverified when it is a limit of the Freshdesk plan and
	// nothing else is wrong (CauseArchiveRefused); empty otherwise.
	Cause string `json:"cause,omitempty"`
}

// CauseArchiveRefused: Freshdesk refused the archived-ticket endpoint, and the search total agrees
// with every ticket found outside the archive.
const CauseArchiveRefused = "archive_refused"

// UnverifiedCause is CauseArchiveRefused when the report is UNVERIFIED only because the plan refuses the
// archive API: every other total Freshdesk reports was confirmed. Empty otherwise.
func (r *Report) UnverifiedCause() string {
	v := r.Verification
	if r.Status == StatusUnverified && !r.ticketFieldsRefused && !r.ticketGroupsRefused && v.Tickets.Cause == CauseArchiveRefused && v.Contacts.Verified && v.SavedReplies.Verified && v.KnowledgeBase.Verified {
		return CauseArchiveRefused
	}
	return ""
}

type Verifications struct {
	Tickets       Verification `json:"tickets"`
	Contacts      Verification `json:"contacts"`
	SavedReplies  Verification `json:"saved_replies"`
	KnowledgeBase Verification `json:"knowledge_base"`
}

// SavedReplyCount counts canned responses. A response with no text is not counted in Source: it is
// listed in EmptySkipped, so the counts stay comparable.
type SavedReplyCount struct {
	EntityCount
	Folders int `json:"folders"`
	// NotAvailable is true when the Freshdesk account has no canned responses to read (the folder
	// list answered 403 or 404). That is a fact about the account, not a failure of the import.
	NotAvailable bool     `json:"not_available"`
	EmptySkipped []string `json:"empty_skipped"`
	// PersonalNotImported are canned responses in personal folders, left out unless asked for.
	PersonalNotImported []string `json:"personal_not_imported"`
	// AttachmentsNotImported counts files on canned responses; saved replies carry none.
	AttachmentsNotImported   int      `json:"attachments_not_imported"`
	ResponsesWithAttachments []string `json:"responses_with_attachments"`
	// UnmappedPlaceholders maps a Freshdesk placeholder with no Colliedesk equivalent to the canned
	// responses holding it; it stays in the text as written.
	UnmappedPlaceholders map[string][]string `json:"unmapped_placeholders"`
}

// KnowledgeBaseCount counts the Freshdesk knowledge base (solutions). It is always imported in full:
// --since applies to tickets only.
type KnowledgeBaseCount struct {
	// NotAvailable is true when the account has no knowledge base (the category list answered 404).
	NotAvailable bool `json:"not_available"`
	// Collections are the categories and folders.
	Collections  EntityCount `json:"collections"`
	Articles     EntityCount `json:"articles"`
	Translations EntityCount `json:"translations"`
	// CollectionNames are the categories' and folders' names in other languages.
	CollectionNames EntityCount  `json:"collection_names"`
	Images          KBImageCount `json:"images"`
	// Files are the files attached to articles and translations, one per file of each list.
	Files EntityCount `json:"files"`
	// Published lists the articles imported as published; Drafts the others, by reason.
	Published []string            `json:"published"`
	Drafts    map[string][]string `json:"drafts"`
	// Languages are the translation languages read from Freshdesk (the primary language excluded).
	Languages []string `json:"languages"`
	// Portals are the portal ids the categories name; empty when the account has one portal.
	Portals []int64 `json:"portals"`
	// HelpCenters says which help center each portal became, the primary one first.
	HelpCenters []KBPortalHelpCenter `json:"help_centers"`
	// TakenOffPrimary are the collections this run took off the primary help center (a dry run: would
	// take off) because Freshdesk shows their category only on other portals, whose help centers they
	// stay on. KeptOnPrimary are those it left there, with the reason: placed_by_person (a person chose
	// where it is shown) or help_center_off (turn on the help centers listed, then run the import again).
	// BackOnPrimary are those an earlier run took off and this one put back, as Freshdesk shows their
	// category on the primary portal again; KeptOffPrimary those it left off because a person chose where
	// they are shown since.
	TakenOffPrimary []KBPrimaryPlacement `json:"taken_off_primary"`
	KeptOnPrimary   []KBPrimaryPlacement `json:"kept_on_primary"`
	BackOnPrimary   []KBPrimaryPlacement `json:"back_on_primary"`
	KeptOffPrimary  []KBPrimaryPlacement `json:"kept_off_primary"`
	// Products is the number of Freshdesk products, nil when they could not be read.
	Products *int     `json:"products"`
	Notes    []string `json:"notes"`
	// ChangedInBoth are articles changed in Freshdesk and in Colliedesk since the import; Colliedesk's version was kept.
	ChangedInBoth []string `json:"changed_in_both"`
	// TranslationsChangedInBoth are translations ("<article>:<language>") changed in Freshdesk and in
	// Colliedesk since the import; Colliedesk's version was kept.
	TranslationsChangedInBoth []string `json:"translations_changed_in_both"`
	// LanguagesAdded are the languages this run added to the help center (shown when Freshdesk's portal shows them).
	LanguagesAdded []string `json:"languages_added"`
	// Unpublished are imported articles made drafts again because Freshdesk no longer shows them to everyone.
	Unpublished []string `json:"unpublished"`
	// DeletedInColliedesk are imported articles deleted for good in Colliedesk; an import does not bring them back.
	DeletedInColliedesk []string `json:"deleted_in_colliedesk"`
	// Refused lists the limits the import would pass; a dry run reports them, a real run stops before writing.
	Refused []string `json:"refused"`
}

// KBImageCount counts the Freshdesk-hosted images of articles and translations. Gone images (404, 410)
// are listed and are not failures; the article keeps their link.
type KBImageCount struct {
	EntityCount
	Gone       int           `json:"gone"`
	GoneImages []KBGoneImage `json:"gone_images"`
}

// KBGoneImage is an image Freshdesk answered 404 or 410 for.
type KBGoneImage struct {
	ArticleID string `json:"article_id"`
	Detail    string `json:"detail"`
}

func (c KBImageCount) recoverable() EntityCount {
	count := c.EntityCount
	count.Source -= c.Gone
	return count
}

type AttachmentCount struct {
	EntityCount
	SourceBytes        int64    `json:"source_bytes"`
	ImportedBytes      int64    `json:"imported_bytes"`
	ChecksumVerified   int      `json:"checksum_verified"`
	ChecksumMismatches []string `json:"checksum_mismatches"`
}

// InlineImageCount counts images in message HTML that Freshdesk hosts. Their size is unknown until they
// are downloaded, so there is no source byte total; Source is the number of distinct images found.
// Recoverable is the count a run is judged on: images Freshdesk still had, not the ones it removed.
func (c InlineImageCount) Recoverable() EntityCount {
	count := c.EntityCount
	count.Source -= c.Gone
	return count
}

type InlineImageCount struct {
	EntityCount
	// Gone counts images Freshdesk no longer has (HTTP 404 or 410). They are not recoverable, so they
	// are listed in GoneImages and are not failures; Source includes them.
	Gone               int         `json:"gone"`
	GoneImages         []GoneImage `json:"gone_images"`
	ImportedBytes      int64       `json:"imported_bytes"`
	ChecksumVerified   int         `json:"checksum_verified"`
	ChecksumMismatches []string    `json:"checksum_mismatches"`
}

// GoneImage is an image Freshdesk answered 404 or 410 for. Its original link stays in the message HTML.
type GoneImage struct {
	TicketID string `json:"ticket_id"`
	// Message names the message that shows the image: "description" or "reply <id>".
	Message string `json:"message"`
	Detail  string `json:"detail"`
}

type CompanyCount struct {
	Source     int      `json:"source"`
	Attached   int      `json:"attached_to_contacts"`
	Unattached []string `json:"unattached"`
}

type AgentCount struct {
	Source    int      `json:"source"`
	Matched   int      `json:"matched"`
	Unmatched []string `json:"unmatched"`
}

type Failure struct {
	Entity      string `json:"entity"`
	FreshdeskID string `json:"freshdesk_id"`
	TicketID    string `json:"ticket_id,omitempty"`
	Error       string `json:"error"`
}

type Warning struct {
	Code         string   `json:"code"`
	Message      string   `json:"message"`
	FreshdeskIDs []string `json:"freshdesk_ids"`
}

// Report is the reconcile report of one import run: source counts versus
// what Colliedesk holds, so a customer can prove nothing was lost.
type Report struct {
	Status    string `json:"status"`
	Domain    string `json:"domain"`
	Workspace string `json:"workspace"`
	DryRun    bool   `json:"dry_run"`
	// Interim is true for a ModeRecent or ModeSync run (status INTERIM, or FAILED when an item failed).
	Interim bool `json:"interim"`
	// ListedUpTo is the newest Freshdesk updated_at of the listed tickets the run went through (a
	// ModeSync pass that stopped early: up to where it stopped); nil when it listed none. It is
	// Freshdesk's clock, where the next sync pass lists from.
	ListedUpTo *time.Time `json:"listed_up_to,omitempty"`
	// Changed counts the tickets the run wrote (new or changed in Freshdesk since the last run).
	Changed int `json:"changed"`
	// More is set when a ModeSync pass stopped at its limits with tickets still to do.
	More         bool             `json:"more,omitempty"`
	Since        *time.Time       `json:"since"`
	StartedAt    time.Time        `json:"started_at"`
	FinishedAt   time.Time        `json:"finished_at"`
	Contacts     EntityCount      `json:"contacts"`
	Companies    CompanyCount     `json:"companies"`
	Agents       AgentCount       `json:"agents"`
	Tickets      TicketCount      `json:"tickets"`
	Messages     EntityCount      `json:"messages"`
	Attachments  AttachmentCount  `json:"attachments"`
	InlineImages InlineImageCount `json:"inline_images"`
	TimeEntries  EntityCount      `json:"time_entries"`
	SavedReplies SavedReplyCount  `json:"saved_replies"`
	// KnowledgeBase is the Freshdesk knowledge base (solutions).
	KnowledgeBase KnowledgeBaseCount `json:"knowledge_base"`
	Verification  Verifications      `json:"verification"`
	RateLimit     RateLimitStats     `json:"rate_limit"`
	Missing       []string           `json:"missing"`
	Failures      []Failure          `json:"failures"`
	Warnings      []Warning          `json:"warnings"`
	NotImported   []string           `json:"not_imported"`
	// TicketFields are the custom ticket fields and what became of them (ticket-fields.go).
	TicketFields TicketFieldsReport `json:"ticket_fields"`
	// ticketFieldsRefused: Freshdesk would not list the fields.
	ticketFieldsRefused bool
	// TicketGroups are the account's groups and what became of them (ticket-groups.go).
	TicketGroups TicketGroupsReport `json:"ticket_groups"`
	// ticketGroupsRefused: Freshdesk would not list the groups.
	ticketGroupsRefused bool
	// TrialExtendedTo is the new trial end when this run extended the workspace's trial.
	TrialExtendedTo *time.Time `json:"trial_extended_to,omitempty"`
	// TrialExtensionError is set when the import finished but the trial could not be extended;
	// running the same import again retries it.
	TrialExtensionError string `json:"trial_extension_error,omitempty"`
	// Links reports the old Freshdesk help center addresses and links (report-links.go); absent from a
	// dry run, a recent-tickets run and an account with no knowledge base and no such link.
	Links *LinksReport `json:"links,omitempty"`
	// SearchConsole reports the verification tokens of the old portal (search-console.go); absent from a
	// dry run and a recent-tickets run.
	SearchConsole *SearchConsoleReport `json:"search_console,omitempty"`
	// PortalHome reports what the import carried of the old portal's home page besides its tokens: its
	// tabs and the links of its header and footer (portal-home.go); absent like SearchConsole.
	PortalHome *PortalHomeReport `json:"portal_home,omitempty"`
	// StorageCap is set by a dry run on a workspace whose cap counts imports: whether the import would be refused.
	StorageCap *StorageCapCheck `json:"storage_cap,omitempty"`
}

// StorageCapCheck compares the attachment bytes an import needs with the room the workspace has under its plan.
type StorageCapCheck struct {
	// Plan is the plan whose cap is checked: solo, small, founding, team or team25.
	Plan        string `json:"plan"`
	LimitBytes  int64  `json:"limit_bytes"`
	UsedBytes   int64  `json:"used_bytes"`
	NeededBytes int64  `json:"needed_bytes"`
	FreeBytes   int64  `json:"free_bytes"`
	WouldRefuse bool   `json:"would_refuse"`
	// SkippedTickets are tickets the sizing could not read (deleted or forbidden) and so did not count.
	SkippedTickets []string `json:"skipped_tickets,omitempty"`
}

// notImported lists Freshdesk data this importer does not carry over, so the
// report never implies more than it delivers.
var notImported = []string{
	"Custom contact fields, and which choice of a dependent ticket field goes with which (each level is imported as its own dropdown)",
	"Group settings: automatic assignment, business hours and escalation",
	"Ticket product, company link, escalation flags, watchers, parent/child and merge links (the ticket's mailbox, from email_config_id, is kept to choose the email channel of its replies)",
	"Contact phone numbers, other emails, addresses, job titles and social handles",
	"Companies other than their name (domains, notes, custom fields)",
	"Message structured_body, notified_to and edit history (last_edited_*)",
	"Satisfaction ratings, SLA policies",
	"Automations (dispatch'r, observer and supervisor rules): recreate the ones that route new tickets in Settings → Rules",
	"Files attached to canned responses (saved replies hold text only; the report lists the canned responses that had files)",
	"Knowledge base: article translations are stored and exported but not shown in Colliedesk yet; translated category and folder names are not imported; tags, SEO data, views and votes are kept only in the article's source_meta",
	"Files attached to knowledge base articles (the Freshdesk docs list none; if the API sends them, the report lists the articles)",
	"Knowledge base markup Markdown cannot hold (iframes and video other than YouTube and Vimeo players, forms, scripts): left out of the article and listed; the original HTML is kept with the article and in the export",
	"Images in message HTML that are not hosted by Freshdesk (other sites, tracking pixels) stay links; the original HTML is kept",
	"Tickets in Freshdesk Trash or Spam (listed by id in this report)",
	"Time entries of archived tickets (the Freshdesk API documents no endpoint for them)",
	"A re-run takes subject, status, priority and assignee from Freshdesk again and only adds tags; tags removed in Freshdesk stay",
}

func (r *Report) JSON() ([]byte, error) {
	return json.MarshalIndent(r, "", "  ")
}

// WriteFiles writes <prefix>.json and <prefix>.md into dir.
func (r *Report) WriteFiles(dir string) (string, string, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", "", fmt.Errorf("create report directory: %w", err)
	}
	prefix := filepath.Join(dir, fmt.Sprintf("freshdesk-import-%s-%s", r.Workspace, r.StartedAt.UTC().Format("20060102T150405Z")))
	data, err := r.JSON()
	if err != nil {
		return "", "", fmt.Errorf("encode report: %w", err)
	}
	if err := os.WriteFile(prefix+".json", append(data, '\n'), 0o640); err != nil {
		return "", "", fmt.Errorf("write report: %w", err)
	}
	if err := os.WriteFile(prefix+".md", []byte(r.Markdown()), 0o640); err != nil {
		return "", "", fmt.Errorf("write report: %w", err)
	}
	return prefix + ".json", prefix + ".md", nil
}
