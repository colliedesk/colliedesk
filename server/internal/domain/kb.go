package domain

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Limits of the knowledge base. They count characters, not bytes. An article body is never cut: a
// longer one is refused, so nothing is lost silently. MaxKBArticles is the one place the article cap
// lives: a search reads every article of the workspace (no index under row-level security), and
// TestKnowledgeBaseSearchLatencyBudget holds it to 100 ms at this cap. Raise both together, and read
// docs/internals/knowledge-base.md first.
const (
	MaxKBArticles     = 2000
	MaxKBCollections  = 1000
	MaxKBArticleTitle = 300
	// MaxKBSEOTitle and MaxKBSEODescription bound an article's own title and description for search
	// engines (the database checks them too).
	MaxKBSEOTitle       = 120
	MaxKBSEODescription = 320
	MaxKBArticleBody    = 100000
	MaxKBCollectionName = 200
	MaxKBDescription    = 2000
	MaxKBSlug           = 120
	MaxKBPosition       = 1000000
	// MaxKBDepth is how deep collections nest. Six levels fit a product with areas, sub-areas and
	// guides; the help center folds the middle of a deep breadcrumb so it stays on one phone line.
	MaxKBDepth = 6
	// MaxKBImageBytes bounds one image.
	MaxKBImageBytes = 5 << 20
	// KBTrashRetention is how long a deleted article or collection stays restorable, and how old an
	// image no article links must be before the purge deletes it.
	KBTrashRetention   = 30 * 24 * time.Hour
	MaxHelpCenterTitle = 200
)

// Kinds of article versions.
const (
	KBArticleCreated   = "create"
	KBArticleEdited    = "edit"
	KBArticleDeleted   = "delete"
	KBArticleRestored  = "restore"
	KBArticleUndeleted = "undelete"
	KBArticleImported  = "import"
	// KBArticleMediaReplaced: a library item was replaced in the text, or the replacement undone.
	KBArticleMediaReplaced = "media_replace"
	// KBArticleAIExcluded, KBArticleAIIncluded: AI was kept away from the article, or let read it again.
	KBArticleAIExcluded = "ai_exclude"
	KBArticleAIIncluded = "ai_include"
	// KBArticleAuthorChanged: the article was credited to another team member (the text did not change).
	KBArticleAuthorChanged = "author_change"
)

// Article statuses.
const (
	KBDraft     = "draft"
	KBPublished = "published"
)

// KBArticleChange is who made one version of an article, and how; it has the shape of a saved reply change.
type KBArticleChange = SavedReplyChange

// KBCollection groups articles; ParentID nests it, at most MaxKBDepth levels deep.
type KBCollection struct {
	ID           string  `json:"id"`
	ParentID     *string `json:"parent_id"`
	Name         string  `json:"name"`
	Slug         string  `json:"slug"`
	Description  string  `json:"description"`
	Position     int     `json:"position"`
	ArticleCount int     `json:"article_count"`
	// DefaultTemplateID is the template every new article in it starts from; trashing that template
	// clears it.
	DefaultTemplateID *string `json:"default_template_id"`
	// RequireApproval is whether an article in it needs an approved version before it is published:
	// inherit (the workspace setting), on or off.
	RequireApproval string `json:"require_approval"`
	// ArticleOrder is how it lists its articles (KBArticleOrders): by the position set by hand, by
	// title, newest first or most recently updated first.
	ArticleOrder string `json:"article_order"`
	// Visibility is who can see the collection and its articles (KBVisibilities); EffectiveVisibility
	// also counts its live parents.
	Visibility          string `json:"visibility"`
	EffectiveVisibility string `json:"effective_visibility"`
	// VisibilityWarning says why nobody outside the team can read what is in it although it is not
	// agents only, with the next step (KBNobodySignsIn); nil otherwise. VisibilityWarningHelpCenterID is
	// the one help center it is shown on, whose settings turn Customer requests on; nil for several.
	VisibilityWarning             *string   `json:"visibility_warning"`
	VisibilityWarningHelpCenterID *string   `json:"visibility_warning_help_center_id"`
	CreatedAt                     time.Time `json:"created_at"`
	UpdatedAt                     time.Time `json:"updated_at"`
	// Translations are its name and description in the help center's other languages.
	Translations []KBCollectionTranslation `json:"translations"`
	// HelpCenterIDs are the live help centers it is shown on, the primary first; a nested collection
	// has those of its top-level collection.
	HelpCenterIDs []string `json:"help_center_ids"`
}

// TrashedKBCollection is a deleted collection, restorable until PurgesAt.
type TrashedKBCollection struct {
	KBCollection
	DeletedAt time.Time         `json:"deleted_at"`
	DeletedBy *SavedReplyPerson `json:"deleted_by"`
	PurgesAt  time.Time         `json:"purges_at"`
}

// KBArticleLink is an article's address on one help center, or the reason a customer cannot open it there.
type KBArticleLink struct {
	URL    *string `json:"url"`
	Reason *string `json:"reason"`
}

// Reasons an article has no link on a help center (KBArticleLink), the first that holds.
const (
	KBNoLinkRestricted    = "restricted"
	KBNoLinkNotPublished  = "not_published"
	KBNoLinkHelpCenterOff = "help_center_off"
	KBNoLinkNotShown      = "not_shown"
	KBNoLinkNoSignIn      = "no_sign_in"
)

// KBArticleSummary is an article without its text, as lists show it.
type KBArticleSummary struct {
	ID           string `json:"id"`
	Number       int64  `json:"number"`
	CollectionID string `json:"collection_id"`
	// CollectionIDs are the collections the help center lists it in: CollectionID, its home, first, then
	// the others outside the trash by name.
	CollectionIDs []string   `json:"collection_ids"`
	Position      int        `json:"position"`
	Title         string     `json:"title"`
	Slug          string     `json:"slug"`
	Status        string     `json:"status"`
	PublishedAt   *time.Time `json:"published_at"`
	AuthorAgentID *string    `json:"author_agent_id"`
	// Author is the team member AuthorAgentID names; nil when it names nobody.
	Author     *KBArticleAuthor `json:"author"`
	CreatedAt  time.Time        `json:"created_at"`
	UpdatedAt  time.Time        `json:"updated_at"`
	LastChange *KBArticleChange `json:"last_change"`
	// URL is the public address on the help center; the API fills it in, the store does not know it.
	URL string `json:"url"`
	// Link is how a reply points a customer of one help center to the article; only on a list asked for it.
	Link *KBArticleLink `json:"link,omitempty"`
	// HasDraft is set while a published article has unpublished changes (KBArticle.Draft).
	HasDraft bool `json:"has_draft"`
	// Visibility is who the article itself is for (KBVisibilities); EffectiveVisibility is the most
	// restrictive of it and of every live collection the article is in, which is what applies.
	Visibility          string `json:"visibility"`
	EffectiveVisibility string `json:"effective_visibility"`
	// VisibilityWarning says why nobody outside the team can read it although it is not agents only,
	// with the next step (KBNobodySignsIn); nil otherwise. WarningHelpCenterID is the one help center it
	// is on then (KBArticle.VisibilityWarningHelpCenterID).
	VisibilityWarning   *string `json:"visibility_warning"`
	WarningHelpCenterID *string `json:"-"`
	// Tags are the published tags, sorted (CleanKBTags); a published article's draft has its own.
	Tags []string `json:"tags"`
	// Languages are its translations outside the trash, by locale.
	Languages []KBArticleLanguage `json:"languages"`
	// ReviewState is "in_review" while its own unpublished text waits for a reviewer and "approved" once
	// a reviewer approved that text as it is now; nil otherwise.
	ReviewState *string `json:"review_state"`
	// Votes are its readers' answers, imported ones included; only the article list fills them in.
	Votes *KBVoteTally `json:"votes,omitempty"`
	// OpenConflicts counts the sent replies the small model found to contradict it that no editor
	// cleared yet (KBArticleConflicts); above 0 the article may be out of date.
	OpenConflicts int `json:"open_conflicts"`
}

// KBArticleLanguage is one translation of an article as lists show it.
type KBArticleLanguage struct {
	Locale   string `json:"locale"`
	Outdated bool   `json:"outdated"`
}

// KBTranslationSummary is one language version of an article without its text, as the article and
// the lists of a language show it. Outdated is set when the article's own title or text changed after
// the translation was last brought up to date.
type KBTranslationSummary struct {
	ArticleID   string     `json:"article_id"`
	Locale      string     `json:"locale"`
	Title       string     `json:"title"`
	Slug        string     `json:"slug"`
	Status      string     `json:"status"`
	PublishedAt *time.Time `json:"published_at"`
	Outdated    bool       `json:"outdated"`
	OutdatedAt  *time.Time `json:"outdated_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	InTrash     bool       `json:"in_trash"`
	// HasDraft is set while a published translation has unpublished changes.
	HasDraft   bool             `json:"has_draft"`
	LastChange *KBArticleChange `json:"last_change"`
	// URL is the public address in its language; the API fills it in.
	URL string `json:"url"`
}

// KBTranslationOriginal is the article a translation translates, as it is now, so a translator (a
// person or an AI agent) reads both in one answer.
type KBTranslationOriginal struct {
	ID             string `json:"id"`
	Number         int64  `json:"number"`
	Locale         string `json:"locale"`
	Title          string `json:"title"`
	BodyMD         string `json:"body_md"`
	SEOTitle       string `json:"seo_title"`
	SEODescription string `json:"seo_description"`
	Status         string `json:"status"`
	CollectionID   string `json:"collection_id"`
	CollectionName string `json:"collection_name"`
	// Version is the article's newest version: the text a translation marked up to date matches.
	Version   int       `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
}

// KBArticleTranslation is one language version of an article with its text.
type KBArticleTranslation struct {
	KBTranslationSummary
	BodyMD         string     `json:"body_md"`
	SEOTitle       string     `json:"seo_title"`
	SEODescription string     `json:"seo_description"`
	HasSourceHTML  bool       `json:"has_source_html"`
	DeletedAt      *time.Time `json:"deleted_at"`
	// LanguageVisible tells whether the help center shows this language to customers.
	LanguageVisible bool                  `json:"language_visible"`
	Original        KBTranslationOriginal `json:"original"`
	// Attachments are the files the translation lists; empty shows the article's on its page.
	Attachments KBAttachments `json:"attachments"`
	// Draft is the unpublished changes of a published translation, nil without them.
	Draft *KBTranslationDraft `json:"draft"`
}

// TrashedKBTranslation is a deleted translation, restorable until PurgesAt.
type TrashedKBTranslation struct {
	KBTranslationSummary
	ArticleTitle  string            `json:"article_title"`
	ArticleNumber int64             `json:"article_number"`
	DeletedAt     time.Time         `json:"deleted_at"`
	DeletedBy     *SavedReplyPerson `json:"deleted_by"`
	PurgesAt      time.Time         `json:"purges_at"`
}

// KBTranslationVersion is one version of a translation with what it said after the change.
type KBTranslationVersion struct {
	KBArticleChange
	Title          string `json:"title"`
	Slug           string `json:"slug"`
	BodyMD         string `json:"body_md"`
	SEOTitle       string `json:"seo_title"`
	SEODescription string `json:"seo_description"`
	Status         string `json:"status"`
}

// KBLanguageItem is an article as the list of one language shows it: the article, and its translation
// in that language (nil while it has none outside the trash).
type KBLanguageItem struct {
	ArticleID      string                `json:"article_id"`
	Number         int64                 `json:"number"`
	Title          string                `json:"title"`
	Status         string                `json:"status"`
	CollectionID   string                `json:"collection_id"`
	CollectionName string                `json:"collection_name"`
	UpdatedAt      time.Time             `json:"updated_at"`
	Translation    *KBTranslationSummary `json:"translation"`
}

// Kinds of translation versions beyond the article's: marked up to date, or outdated, by hand.
const (
	KBTranslationMarkedCurrent  = "mark_current"
	KBTranslationMarkedOutdated = "mark_outdated"
)

// States the list of one language selects.
const (
	KBLanguageMissing    = "missing"
	KBLanguageOutdated   = "outdated"
	KBLanguageTranslated = "translated"
)

// HelpCenterLanguage is a language of the help center besides its primary one, with what the
// knowledge base holds in it. Visible is whether customers see it.
type HelpCenterLanguage struct {
	Locale    string `json:"locale"`
	Visible   bool   `json:"visible"`
	Position  int    `json:"position"`
	Published int    `json:"published"`
	Drafts    int    `json:"drafts"`
	Outdated  int    `json:"outdated"`
	Missing   int    `json:"missing"`
}

// HelpCenterLanguages are the help center's languages. Unlisted are the locales translations or
// collection names exist in that are neither the primary language nor listed (an import from an
// account with another primary language): they are kept and editable but never shown.
type HelpCenterLanguages struct {
	Primary   string               `json:"primary"`
	Languages []HelpCenterLanguage `json:"languages"`
	Unlisted  []string             `json:"unlisted"`
}

// HelpCenterLanguageInput is one language as an admin sets it.
type HelpCenterLanguageInput struct {
	Locale  string `json:"locale"`
	Visible bool   `json:"visible"`
}

// KBCollectionTranslation is a collection's name and description in another language.
type KBCollectionTranslation struct {
	Locale      string    `json:"locale"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Imported    bool      `json:"imported"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// MaxHelpCenterLanguages bounds the languages of one help center besides the primary one.
const MaxHelpCenterLanguages = 40

// KBArticle is an article with its Markdown text.
type KBArticle struct {
	KBArticleSummary
	// VisibilityWarningHelpCenterID is the one help center the article is on while VisibilityWarning
	// says nobody can sign in to read it: its settings turn Customer requests on. nil otherwise.
	VisibilityWarningHelpCenterID *string `json:"visibility_warning_help_center_id"`
	BodyMD                        string  `json:"body_md"`
	// SEOTitle and SEODescription are what search engines show; empty uses the title and the start
	// of the text.
	SEOTitle       string `json:"seo_title"`
	SEODescription string `json:"seo_description"`
	// ShowContents lists the article's headings ("On this page") on its help center page, in every
	// language, when it has three or more.
	ShowContents  bool `json:"show_contents"`
	HasSourceHTML bool `json:"has_source_html"`
	// Draft is the unpublished changes of a published article; nil without them.
	Draft        *KBArticleDraft        `json:"draft"`
	Translations []KBTranslationSummary `json:"translations"`
	// Attachments are the files the help center lists under the published text.
	Attachments KBAttachments `json:"attachments"`
	DeletedAt   *time.Time    `json:"deleted_at"`
	// AIExclusion is set while AI may not read the article, in any language.
	AIExclusion *KBAIExclusion `json:"ai_exclusion"`
	// VisibilityFrom is the collection that makes EffectiveVisibility more restrictive than the
	// article's own Visibility; nil when the article's own setting applies.
	VisibilityFrom *KBVisibilityCollection `json:"visibility_from"`
	// VisibilityFromAlso is set when no one collection makes it as restricted as it is and two do
	// together: VisibilityFrom the signed_in one, this the help_chat one (agents only).
	VisibilityFromAlso *KBVisibilityCollection `json:"visibility_from_also"`
	// MissingMedia is set only in the answer to a save: media ids the text names that the library
	// does not have.
	MissingMedia []string `json:"missing_media,omitempty"`
	// AIDraftsThisMonth is set only when one article is read: the AI reply drafts this UTC month that
	// used it as a source.
	AIDraftsThisMonth *int `json:"ai_drafts_this_month,omitempty"`
	// Views30d and Uses30d are set only when one article is read: its help center views and the sent
	// replies that used it in the last KBArticleStatsDefaultDays days, today included.
	Views30d *int64 `json:"views_30d,omitempty"`
	Uses30d  *int64 `json:"uses_30d,omitempty"`
	// Requests30d is set with them: the conversations opened from it in the same days.
	Requests30d *int64 `json:"requests_30d,omitempty"`
	// GapSource is set on an article AI drafted from a knowledge gap: the gap and the resolved
	// conversations it was written from.
	GapSource *KBArticleGapSource `json:"gap_source,omitempty"`
	// ReplySource is set on an article made from a reply the team sent: the conversation and the
	// customer question the reply answered, masked.
	ReplySource *KBArticleReplySource `json:"reply_source,omitempty"`
	// EmailSource is set on an article made from mail forwarded to the knowledge base address: the
	// original sender and date the forwarded-header block named.
	EmailSource *KBArticleEmailSource `json:"email_source,omitempty"`
}

// MaxKBEmailSourceDate is the most characters of a forwarded mail's date an article keeps.
const MaxKBEmailSourceDate = 100

// KBArticleEmailSource is the original mail a forward to the knowledge base address carried, from
// the forwarded-header block the draft body leaves out. Date is as the mail program wrote it: it
// often has no time zone, so it is quoted, not converted. Each is empty when the block had none.
type KBArticleEmailSource struct {
	FromName    string `json:"from_name"`
	FromAddress string `json:"from_address"`
	Date        string `json:"date"`
}

// KBArticleGapSource is the knowledge gap an article was drafted from and the conversations the draft
// used, in the order the draft read them. Conversations is empty for a reader who may not read
// conversations, and leaves out one since deleted.
type KBArticleGapSource struct {
	GapID string `json:"gap_id"`
	// Requested is true when a person started the draft from conversations that asked for it.
	Requested     bool                       `json:"requested"`
	Conversations []KBArticleGapConversation `json:"conversations"`
}

// KBArticleGapConversation is one conversation a gap draft was written from.
type KBArticleGapConversation struct {
	ConversationID string `json:"conversation_id"`
	DisplayRef     string `json:"display_ref"`
	Subject        string `json:"subject"`
}

// KBAIExclusion is since when, and by whom, an article is kept away from AI.
type KBAIExclusion struct {
	At time.Time         `json:"at"`
	By *SavedReplyPerson `json:"by"`
}

// TrashedKBArticle is a deleted article, restorable until PurgesAt.
type TrashedKBArticle struct {
	KBArticleSummary
	DeletedAt time.Time         `json:"deleted_at"`
	DeletedBy *SavedReplyPerson `json:"deleted_by"`
	PurgesAt  time.Time         `json:"purges_at"`
}

// KBArticleAuthor is the team member an article is credited to. Left is set once they left the team;
// the article still names them.
type KBArticleAuthor struct {
	AgentID string `json:"agent_id"`
	Name    string `json:"name"`
	Left    bool   `json:"left"`
}

// KBAuthorChange is whom a version of kind author_change credited the article to before and after;
// either is nil when it named nobody, or a person since removed.
type KBAuthorChange struct {
	From *KBArticleAuthor `json:"from"`
	To   *KBArticleAuthor `json:"to"`
}

// KBArticleVersion is one version of an article with what it said after the change.
type KBArticleVersion struct {
	KBArticleChange
	// AuthorChange is set on a version of kind author_change only.
	AuthorChange   *KBAuthorChange `json:"author_change,omitempty"`
	Title          string          `json:"title"`
	Slug           string          `json:"slug"`
	BodyMD         string          `json:"body_md"`
	SEOTitle       string          `json:"seo_title"`
	SEODescription string          `json:"seo_description"`
	ShowContents   bool            `json:"show_contents"`
	Status         string          `json:"status"`
	CollectionID   *string         `json:"collection_id"`
}

// HelpCenter is the public help center's settings. UpdatedAt is nil until the first write.
type HelpCenter struct {
	Enabled bool   `json:"enabled"`
	Title   string `json:"title"`
	Locale  string `json:"locale"`
	// RequireApproval makes an article need an approved version to be published, in every
	// collection that inherits the setting.
	RequireApproval bool `json:"require_approval"`
	// ShowTags shows readers each article's tags on its page.
	ShowTags bool `json:"show_tags"`
	// FeedbackConversations opens a conversation from a "No" that leaves a line and an email address.
	FeedbackConversations bool       `json:"feedback_conversations"`
	ContentVersion        int64      `json:"content_version"`
	UpdatedAt             *time.Time `json:"updated_at"`
	// URL is the public address; the API sets it, the store leaves it empty.
	URL string `json:"url"`
	// ShowAuthor shows readers each article's author by their public name, never an email address.
	ShowAuthor bool `json:"show_author"`
	// RequestForm: the primary help center takes requests (its request channel is live and on).
	RequestForm bool `json:"request_form"`
	// RequestSuggestions: a request first shows the articles that may answer it (on by default).
	RequestSuggestions bool `json:"request_suggestions"`
}

// KBImagePath is the API path of an image; articles link images by it.
const KBImagePath = "/api/v1/kb/images/"

var (
	ErrKBArticleNotFound        = errors.New("knowledge base article not found")
	ErrKBArticleVersionNotFound = errors.New("knowledge base article version not found")
	ErrKBCollectionNotFound     = errors.New("knowledge base collection not found")
	ErrKBImageNotFound          = errors.New("knowledge base image not found")
	ErrKBTranslationNotFound    = errors.New("knowledge base translation not found")
	// ErrKBTranslationExists means the article has a translation in that language, perhaps in the trash.
	ErrKBTranslationExists          = errors.New("the article already has a translation in this language")
	ErrKBTranslationVersionNotFound = errors.New("knowledge base translation version not found")
	// ErrKBLanguageNotListed means the language is not one of the help center's (or is its primary one).
	ErrKBLanguageNotListed = errors.New("this language is not a language of the help center")
	// ErrKBChanged means the row was saved by someone else after the client read it.
	ErrKBChanged = errors.New("this was changed by someone else; reload to see their version")
	// ErrKBDuplicateSlug means a sibling collection outside the trash has the slug.
	ErrKBDuplicateSlug = errors.New("another collection in the same place has this slug")
	// ErrKBCollectionNotEmpty means the collection still holds articles or collections outside the trash.
	ErrKBCollectionNotEmpty = errors.New("this collection still holds articles or collections; move or delete them first")
	// ErrKBParentInTrash means the parent collection is in the trash.
	ErrKBParentInTrash = errors.New("the parent collection is in the trash; restore it first")
	// ErrKBCollectionInTrash means the article's collection is in the trash.
	ErrKBCollectionInTrash = errors.New("the article's collection is in the trash; restore it first")
	ErrKBArticleLimit      = fmt.Errorf("a workspace holds at most %d knowledge base articles, counting the trash; delete one first", MaxKBArticles)
	ErrKBCollectionLimit   = fmt.Errorf("a workspace holds at most %d knowledge base collections, counting the trash; delete one first", MaxKBCollections)
)

// InvalidKBError says which part of a knowledge base write the API refuses.
type InvalidKBError struct{ Message string }

func (e *InvalidKBError) Error() string { return e.Message }

func invalidKB(format string, args ...any) error {
	return &InvalidKBError{fmt.Sprintf(format, args...)}
}

// CleanKBText trims a required name or title and checks its length.
func CleanKBText(what, value string, limit int) (string, error) {
	value = strings.TrimSpace(value)
	switch {
	case value == "":
		return "", invalidKB("The %s is empty.", what)
	case utf8.RuneCountInString(value) > limit:
		return "", invalidKB("The %s holds at most %d characters.", what, limit)
	}
	return value, nil
}

// CleanKBSEO is a search title or description as stored: on one line, runs of white space as one
// space, trimmed; empty is allowed (the default is used) and a longer one is refused, never cut.
func CleanKBSEO(what, value string, limit int) (string, error) {
	value = strings.Join(strings.Fields(value), " ")
	if utf8.RuneCountInString(value) > limit {
		return "", invalidKB("The %s holds at most %d characters.", what, limit)
	}
	return value, nil
}

// CheckKBBody refuses a text longer than MaxKBArticleBody. It is never cut; only its formatting tags
// are respelled first (kbformat.Normalize).
func CheckKBBody(body string) error {
	if utf8.RuneCountInString(body) > MaxKBArticleBody {
		return invalidKB("The text holds at most %d characters; it was not cut, split it into several articles.", MaxKBArticleBody)
	}
	return nil
}

// CheckKBDescription refuses a description longer than MaxKBDescription.
func CheckKBDescription(description string) error {
	if utf8.RuneCountInString(description) > MaxKBDescription {
		return invalidKB("The description holds at most %d characters.", MaxKBDescription)
	}
	return nil
}

// CheckKBPosition refuses a position outside 0..MaxKBPosition.
func CheckKBPosition(position int) error {
	if position < 0 || position > MaxKBPosition {
		return invalidKB("position is a whole number from 0 to %d.", MaxKBPosition)
	}
	return nil
}

// CheckKBStatus refuses anything but draft and published.
func CheckKBStatus(status string) error {
	if status != KBDraft && status != KBPublished {
		return invalidKB("status is draft or published.")
	}
	return nil
}

// Slugify makes a slug from a name in NFC: lowercase letters, digits and combining marks of any
// script, other runs as one hyphen, at most MaxKBSlug characters. A name with no letter or digit gives fallback.
func Slugify(name, fallback string) string {
	var out strings.Builder
	hyphen := false
	count := 0
	for _, char := range strings.ToLower(norm.NFC.String(name)) {
		if count >= MaxKBSlug {
			break
		}
		// A combining mark (a vowel sign in Hindi or Thai, an accent typed apart) belongs to its word.
		if unicode.IsLetter(char) || unicode.IsNumber(char) || (unicode.IsMark(char) && out.Len() > 0 && !hyphen) {
			if hyphen && out.Len() > 0 {
				out.WriteByte('-')
				count++
			}
			out.WriteRune(char)
			count++
			hyphen = false
			continue
		}
		hyphen = true
	}
	slug := strings.Trim(out.String(), "-")
	if slug == "" {
		return fallback
	}
	return slug
}

// CheckKBSlug refuses a slug that Slugify would change: only lowercase letters and digits of any
// script joined by single hyphens.
func CheckKBSlug(slug string) error {
	if slug == "" || utf8.RuneCountInString(slug) > MaxKBSlug || Slugify(slug, "") != slug {
		return invalidKB("A slug is 1 to %d lowercase letters or digits joined by single hyphens, such as reset-your-password.", MaxKBSlug)
	}
	return nil
}

var localePattern = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8})*$`)

// CheckLocale refuses what is not shaped like a BCP 47 language tag.
func CheckLocale(locale string) error {
	if len(locale) < 2 || len(locale) > 35 || !localePattern.MatchString(locale) {
		return invalidKB("locale is a BCP 47 language tag such as en or pt-BR.")
	}
	return nil
}

// HelpCenterSite is what every public help center page needs to know about its workspace. Trial is
// true while the workspace is on a trial: its pages ask search engines not to index them.
type HelpCenterSite struct {
	WorkspaceID string
	// HelpCenterID is the help center the pages are of; Primary says it is the workspace's first one,
	// the one its own address, help chat and channel pages belong to.
	HelpCenterID string
	Primary      bool
	// Handle names a help center other than the primary at /<handle> below the primary's
	// addresses (CheckHelpCenterHandle); "" on the primary.
	Handle         string
	Slug           string
	Name           string
	Title          string
	Locale         string
	ContentVersion int64
	Trial          bool
	// Timezone is the workspace's IANA timezone: the day an article view is counted on.
	Timezone string
	// Theme is the brand the pages show. A logo or favicon that is no longer an image of the library
	// outside its trash is left out (nil), so a page never links an image it cannot serve.
	Theme HelpCenterTheme
	// LogoWidth and LogoHeight are the logo's size in pixels, 0 when unknown.
	LogoWidth, LogoHeight int
	// SearchConsole are the verification tokens the pages carry as <meta> tags.
	SearchConsole SearchConsole
	// CustomHost is the workspace's active custom domain, "" when it has none or is on its trial: the
	// help center serves there and its other addresses redirect there.
	CustomHost string
	// PrimaryHost is the active custom domain of the workspace's primary help center, "" as
	// CustomHost is: a help center without a custom domain of its own is served below its handle there.
	PrimaryHost string
	// Languages are the languages besides Locale that customers see, in menu order: each has its pages
	// under /<locale>/.
	Languages []string
	// FeedbackConversations: a "No" on an article asks for an email address, and one left opens a
	// conversation (HelpCenter.FeedbackConversations of the primary help center).
	FeedbackConversations bool
	// ContactDefault is the support address of the workspace's default email channel, on and not
	// removed, that the pages link while the theme sets no contact_url and the contact link is on; "" when
	// there is none.
	ContactDefault string
	// ShowAuthor: an article's page and its JSON-LD name the article's author (HelpCenter.ShowAuthor).
	ShowAuthor bool
	// RequestForm: the help center takes requests (its request channel is live and on): every page links
	// Submit a request and My requests.
	RequestForm bool
	// RequestSuggestions: a request with no files whose words match articles first shows them ("Before
	// you send", HelpCenter.RequestSuggestions).
	RequestSuggestions bool
}

// PublicKBCollection is a live collection as the help center lists it; Published counts its own
// published articles, not those of the collections inside it.
type PublicKBCollection struct {
	ID          string
	ParentID    string
	Name        string
	Slug        string
	Description string
	Published   int
	// PublishedIn counts the published articles it holds itself in each language shown ("" is the
	// primary language).
	PublishedIn map[string]int
	// SignedIn is set for a collection the visitor sees only because they signed in to My requests.
	SignedIn bool
}

// PublicKBArticle is a published article as the help center shows it. BodyMD is empty in lists;
// Excerpt is the start of the text, set only by a search.
type PublicKBArticle struct {
	// ID is set with the article page only: the article a view of the page counts for.
	ID           string
	Number       int64
	Slug         string
	Title        string
	CollectionID string
	BodyMD       string
	Excerpt      string
	// SEOTitle and SEODescription are read with the article page only; empty uses the defaults.
	SEOTitle, SEODescription string
	// ShowContents is the article's switch for listing its headings, read with the article page only.
	ShowContents bool
	// SignedIn is set for an article the visitor reads only because they signed in to My requests: it
	// is kept for signed-in customers, so its page is theirs alone.
	SignedIn    bool
	PublishedAt *time.Time
	UpdatedAt   time.Time
	// Videos are the library videos the text may show, read with the article page only.
	Videos []PublicKBVideo
	// Locale is the language read ("" the primary one); Alternates, read with the article page only,
	// are its slug in every language it is published and shown in, "" the primary one.
	Locale     string
	Alternates map[string]string
	// Votes are what the page counts of "Was this article helpful?", read with the article page only.
	Votes KBVoteCount
	// Attachments are the files the page lists for download under the text, read with the article
	// page and the help center index only; URL is left empty, the help center gives each its own address.
	Attachments KBAttachments
	// Tags are the article's published tags, read with the article page only and only when the help
	// center shows tags (HelpCenter.ShowTags).
	Tags []string
	// Author is the public name of the article's author, read with the article page only and only
	// when the help center shows authors (HelpCenter.ShowAuthor); "" when it shows none. Never an
	// email address (helpCenterAuthorName).
	Author string
}

// PublicKBTranslation is a published translation the help center shows, for sitemap.xml.
type PublicKBTranslation struct {
	Number    int64
	Locale    string
	Slug      string
	UpdatedAt time.Time
}

// PublicKBVideo is a library video a published article's current text links, as its page shows it.
// PosterVersion is the end of the poster's content address ("" for none).
type PublicKBVideo struct {
	ID            string
	Width, Height int
	PosterVersion string
}

// KBTagCount is a tag the workspace's articles have, with how many articles outside the trash have it.
type KBTagCount struct {
	Tag          string `json:"tag"`
	ArticleCount int    `json:"article_count"`
}
