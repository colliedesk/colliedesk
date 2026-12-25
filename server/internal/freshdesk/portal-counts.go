package freshdesk

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// A Freshdesk portal can show each folder's number of articles beside its name ("Getting Started 7")
// and end each home card with "View all 7". When the old home page did, the import turns on the help
// center's article counts (Knowledge base -> Settings -> Brand), where nobody set them yet. It reads
// only the page's HTML: a number a portal's own CSS hides still counts as shown, and one it adds with
// CSS is not seen. The numbers are never compared with Colliedesk's own: a portal counts what its
// visitor may read, and the visitor of the import is anonymous.

// maxFolderLead bounds the text of the element around a folder link that is read: more is a card or a
// list, not a folder's name and its number.
const maxFolderLead = 200

// portalFolderLink is a link of the old home page to a knowledge base folder (or a category) outside
// its header and footer.
type portalFolderLink struct {
	ID       int64
	Category bool   // /support/solutions/<id>, a category; else /support/solutions/folders/<id>
	Text     string // visible text, whitespace collapsed
	// CountText is the text of an element inside the link that holds a whole number alone
	// (<span class="item-count">7</span>), "" for none.
	CountText string
	// Lead is the text of the link's nearest parent element, whitespace collapsed, when it holds at
	// most maxFolderLead bytes: "Getting Started <span>7</span>" with the number outside the link.
	Lead string
}

// portalFolderPath matches a folder or category page of the old portal, with or without a language
// segment, and with or without the name Freshdesk adds after the id (/support/solutions/folders/12-faq).
var portalFolderPath = regexp.MustCompile(`^(?:/[A-Za-z]{2}(?:-[A-Za-z0-9]{2,8})?)?/support/solutions/(folders/)?([0-9]+)(?:-[^/]*)?/?$`)

// portalFolderOf is the folder or category an href of the old home page names. The host is not
// compared, as in portalPageOf.
func portalFolderOf(href string) (id int64, category, ok bool) {
	parsed, err := url.Parse(strings.TrimSpace(href))
	if err != nil || parsed.Scheme != "" && parsed.Scheme != "http" && parsed.Scheme != "https" {
		return 0, false, false
	}
	match := portalFolderPath.FindStringSubmatch(parsed.Path)
	if match == nil {
		return 0, false, false
	}
	id, err = strconv.ParseInt(match[2], 10, 64)
	if err != nil {
		return 0, false, false
	}
	return id, match[1] == "", true
}

// collapse joins the words of text with one space.
func collapse(text string) string { return strings.Join(strings.Fields(text), " ") }

// wholeNumber is true for digits alone, with a thousands separator allowed (1,234 or 1.234).
var wholeNumberPattern = regexp.MustCompile(`^[0-9]{1,3}(?:[,. ][0-9]{3})*$|^[0-9]+$`)

func wholeNumber(text string) bool { return wholeNumberPattern.MatchString(text) }

// bracketed takes off one pair of () or [] around text.
func bracketed(text string) string {
	if len(text) >= 2 && (text[0] == '(' && text[len(text)-1] == ')' || text[0] == '[' && text[len(text)-1] == ']') {
		return strings.TrimSpace(text[1 : len(text)-1])
	}
	return text
}

// numberBeside is true when text is the folder's name and a whole number beside it, before or after,
// maybe in () or [] ("Getting Started 7", "Getting Started (7)", "7 Getting Started").
func numberBeside(text, name string) bool {
	if name == "" {
		return false
	}
	lower, lowerName := strings.ToLower(text), strings.ToLower(name)
	at := strings.Index(lower, lowerName)
	if at < 0 {
		return false
	}
	rest := strings.TrimSpace(lower[:at] + " " + lower[at+len(lowerName):])
	return wholeNumber(bracketed(rest))
}

// viewAllWords are what a portal's link to a whole folder says beside its number.
var viewAllWords = []string{"view all", "see all", "show all"}

// viewAll is true for a link that says "View all 7": a number and a view-all phrase. Alone it never
// decides (the phrase is the portal's language), so it only counts a folder another link shows a number for.
func viewAll(text string) bool {
	lower := strings.ToLower(text)
	for _, words := range viewAllWords {
		if rest, found := strings.CutPrefix(lower, words); found {
			return wholeNumber(bracketed(strings.TrimSpace(rest)))
		}
	}
	return false
}

// portalCounts is what the old home page says about folder counts: the folders it links whose name the
// import knows, and those it shows a number beside. Categories are left out: Freshdesk shows the count
// beside folders only, so a portal with more categories than folders would otherwise never count. A view-all link counts a
// folder only when some folder's name shows a number (strong).
type portalCounts struct {
	seen, withCount int
	strong          bool
}

// countsShown reads the old home page's folder links against the knowledge base's folder names. A
// category link, or a link to a folder the import does not know (another account's, a private one),
// is left out.
func countsShown(links []portalFolderLink, names func(id int64) string) portalCounts {
	var order []int64
	byFolder := map[int64]int{} // 0 seen, 1 view-all only, 2 a number beside its name
	for _, link := range links {
		if link.Category {
			continue
		}
		name := names(link.ID)
		if name == "" {
			continue
		}
		k := link.ID
		if _, ok := byFolder[k]; !ok {
			order = append(order, k)
			byFolder[k] = 0
		}
		switch {
		case wholeNumber(link.CountText), numberBeside(link.Text, name), numberBeside(link.Lead, name):
			byFolder[k] = 2
		case viewAll(link.Text) && byFolder[k] == 0:
			byFolder[k] = 1
		}
	}
	var got portalCounts
	for _, k := range order {
		got.seen++
		if byFolder[k] > 0 {
			got.withCount++
		}
		got.strong = got.strong || byFolder[k] == 2
	}
	if !got.strong {
		// View-all links alone show no count: none of the folders did.
		got.withCount = 0
	}
	return got
}

// shown is true when the old portal showed counts: a folder's name with a number beside it, and a
// number for at least half the folders it links (categories never count, either way).
func (c portalCounts) shown() bool {
	return c.strong && c.withCount*2 >= c.seen
}

// articleCountsPath is where an admin turns the counts on in the web app.
const articleCountsPath = "Knowledge base -> Settings -> Brand -> Topics"

// carryOverArticleCounts turns on the primary help center's article counts when the old home page
// showed them and nobody set them yet, and reports what it did.
func (r *run) carryOverArticleCounts(ctx context.Context, page portalPage, readErr error) error {
	section := r.portalHome
	report := &PortalSettingReport{State: PortalSettingUnverified}
	section.ArticleCounts = report
	if readErr != nil {
		report.Detail = "not checked; the old home page could not be read. Turn them on in " + articleCountsPath + " if it showed them."
		return nil
	}
	names := func(id int64) string {
		if r.kb == nil {
			return ""
		}
		if folder := r.kb.folders[id]; folder != nil {
			return collapse(folder.Name)
		}
		return ""
	}
	counts := countsShown(page.Folders, names)
	report.FoldersSeen, report.FoldersWithCount = counts.seen, counts.withCount
	switch {
	case counts.seen == 0:
		report.State = PortalSettingNotShown
		report.Detail = "left off; the old home page lists no folder. Turn them on in " + articleCountsPath + " if your old portal showed them."
		return nil
	case !counts.shown():
		report.State = PortalSettingNotShown
		report.Detail = fmt.Sprintf("left off; the old home page showed a number beside %d of %d folders. Turn them on in %s if you want them.",
			counts.withCount, counts.seen, articleCountsPath)
		return nil
	}
	var set bool
	err := r.db.InWorkspace(ctx, r.workspaceID, func(tx pgx.Tx) error {
		var err error
		set, err = store.CarryOverHelpCenterArticleCounts(ctx, tx, r.workspaceID)
		return err
	})
	if err != nil {
		return fmt.Errorf("carry over help center article counts: %w", err)
	}
	report.State, report.Detail = PortalSettingAlreadySet, "Brand already had this set, so it was kept."
	if set {
		report.State = PortalSettingTurnedOn
		report.Detail = fmt.Sprintf("turned on, as on the old home page (%d of %d folders).", counts.withCount, counts.seen)
	}
	return nil
}
