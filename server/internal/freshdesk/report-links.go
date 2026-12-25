package freshdesk

import (
	"fmt"
	"strings"
)

// LinksReport is the report's section on the old Freshdesk help center: the addresses visitors and
// search engines know, where each leads now, and the Freshdesk links inside imported articles and
// saved replies. Its status is its own (OK or UNVERIFIED); links are not data, so it never changes
// the import's status.
type LinksReport struct {
	Status string `json:"status"`
	// Detail says why the section is UNVERIFIED, one sentence each.
	Detail []string `json:"detail"`
	// HelpCenter is the primary help center's address: the old home and search lead there.
	HelpCenter string `json:"help_center"`
	// HelpCenters are the help centers an old address or link leads to, the primary first and then
	// by handle: each article or collection leads to a help center that shows it.
	HelpCenters  []LinkHelpCenter `json:"help_centers"`
	OldAddresses OldAddresses     `json:"old_addresses"`
	Rewritten    LinkRewrites     `json:"rewritten"`
	Left         []LeftLink       `json:"left"`
	// leads are HelpCenters by their place in linkSite.centers while the run builds the report;
	// blocked are those that show an item an old address or link names but do not serve their address.
	leads   map[int]*LinkHelpCenter
	blocked map[int]bool
}

// LinkHelpCenter is a help center old addresses or links lead to. Open says it serves its address
// now; Redirected counts the old addresses that lead to it (with their language copies, as
// OldAddresses.Redirected does).
type LinkHelpCenter struct {
	HelpCenterID string `json:"help_center_id"`
	Name         string `json:"name"`
	Address      string `json:"address"`
	Open         bool   `json:"open"`
	Redirected   int    `json:"redirected"`
}

// lead is the report's entry of help center index of site, made the first time it is named.
func (l *LinksReport) lead(site linkSite, index int) *LinkHelpCenter {
	if l.leads == nil {
		l.leads = map[int]*LinkHelpCenter{}
	}
	entry := l.leads[index]
	if entry == nil {
		center := site.centers[index]
		entry = &LinkHelpCenter{HelpCenterID: center.id, Name: center.name, Address: center.address, Open: center.serves}
		l.leads[index] = entry
	}
	return entry
}

// block records help centers that show an item a link names but do not serve their address.
func (l *LinksReport) block(site linkSite, indexes []int) {
	for _, index := range indexes {
		l.lead(site, index)
		if l.blocked == nil {
			l.blocked = map[int]bool{}
		}
		l.blocked[index] = true
	}
}

// OldAddresses counts the old portal's public addresses: its home and solutions pages, every category
// and folder every visitor could see and every public article, each also below the language prefix of
// each portal language (Languages). Redirected counts those that lead to a public page now (none while
// the help center is off); Unmapped lists, once per path without a language, those that do not: they
// go to the help center search.
type OldAddresses struct {
	Found      int               `json:"found"`
	Redirected int               `json:"redirected"`
	Languages  []string          `json:"languages"`
	Unmapped   []UnmappedAddress `json:"unmapped"`
}

// UnmappedAddress is an old address that leads to no public page, and why (a Link* reason).
type UnmappedAddress struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// LinkRewrites counts what this run pointed at the new help center: articles, translations and saved
// replies changed, and links in them. A rerun finds them already pointing there and counts nothing.
type LinkRewrites struct {
	Articles     int `json:"articles"`
	Translations int `json:"translations"`
	SavedReplies int `json:"saved_replies"`
	Links        int `json:"links"`
}

// LeftLink is a Freshdesk help center link left as written in an imported article (entity
// kb_article), translation (kb_translation, Freshdesk id "<article id>:<language>") or saved reply
// (saved_reply), by the item's Freshdesk id.
type LeftLink struct {
	Entity      string `json:"entity"`
	FreshdeskID string `json:"freshdesk_id"`
	URL         string `json:"url"`
	Reason      string `json:"reason"`
}

// Why an old address or link does not lead to a page.
const (
	// LinkNotImported: no article, folder or category of this account is in Colliedesk under that id
	// (never imported, failed, deleted for good, or the address names no item).
	LinkNotImported = "not_imported"
	// LinkNotPublic: it is a draft, in the trash, shown on no help center, or a collection with nothing
	// published in it.
	LinkNotPublic = "not_public"
	// LinkChangedInColliedesk: the article or saved reply holding the link was changed in Colliedesk
	// after the import, so the import leaves its text alone.
	LinkChangedInColliedesk = "changed_in_colliedesk"
	// LinkHelpCenterOff: every help center that shows the item (for the home and search, the primary)
	// is off, or is below the primary's address while the primary is off, so the link is not rewritten.
	LinkHelpCenterOff = "help_center_off"
	// LinkNoServerAddress: the run did not know the server's address (APP_ORIGIN), so no link is rewritten.
	LinkNoServerAddress = "no_server_address"
	// LinkNoNewPage: a page of the old portal the help center has no counterpart for (sign-in, a
	// ticket's other pages).
	LinkNoNewPage = "no_new_page"
	// LinkRequestFormOff: the old ticket form or ticket list, while the primary help center's request
	// form (Submit a request, My requests) is off.
	LinkRequestFormOff = "request_form_off"
	// LinkUnknownHost: an old help center path (/support/solutions/...) on a host this run does not
	// know as the account's: the old portal's own custom domain, unless it was named
	// (Options.OldHelpCenterDomain) or claimed for the help center.
	LinkUnknownHost = "unknown_host"
	// LinkWriteFailed: the new text could not be written (for example it would pass the length limit).
	LinkWriteFailed = "write_failed"
)

var linkReasons = map[string]string{
	LinkNotImported:         "nothing of this account is in Colliedesk under that id",
	LinkNotPublic:           "a draft, in the trash, shown on no help center, or a collection with nothing published",
	LinkChangedInColliedesk: "changed in Colliedesk after the import, so left as it is",
	LinkHelpCenterOff:       "no help center that shows it is on (one below the primary's address needs the primary on)",
	LinkNoServerAddress:     "the server's address (APP_ORIGIN) was not set for this run",
	LinkWriteFailed:         "the new text could not be saved",
	LinkNoNewPage:           "a page of the old portal the help center has no counterpart for",
	LinkRequestFormOff:      "the old ticket form, while the help center's request form is off",
	LinkUnknownHost:         "a host this import does not know as the old help center's",
}

// finish sets the status and its reasons, and lists the help centers the links lead to.
func (l *LinksReport) finish(site linkSite) {
	l.Status, l.Detail, l.HelpCenters = StatusOK, []string{}, []LinkHelpCenter{}
	for index := range site.centers {
		if entry := l.leads[index]; entry != nil {
			l.HelpCenters = append(l.HelpCenters, *entry)
		}
	}
	switch {
	case !site.origin:
		l.Detail = append(l.Detail, "The server's address (APP_ORIGIN) was not set for this run, so no link was rewritten: set APP_ORIGIN as the server has it, then run the import again.")
	case !site.open && len(site.centers) < 2:
		l.Detail = append(l.Detail, "The help center is off, so no old address redirects and no link was rewritten: turn the help center on, then run the import again.")
	case !site.open:
		l.Detail = append(l.Detail, "The primary help center is off, so its old addresses do not redirect and no link to it was rewritten: turn the help center on, then run the import again.")
	}
	var off []string
	for index, center := range site.centers {
		// One that is on but below the off primary needs the primary on, which the sentence above says.
		if l.blocked[index] && !center.primary && !center.enabled {
			off = append(off, center.name)
		}
	}
	if site.origin && len(off) > 0 {
		names := strings.Join(off, ", ")
		l.Detail = append(l.Detail, fmt.Sprintf("Some old addresses and links lead to what only %s show(s), which is off: turn on %s, then run the import again (a help center below the primary's address needs the primary on too).", names, names))
	}
	if n := len(l.OldAddresses.Unmapped); n > 0 {
		l.Detail = append(l.Detail, fmt.Sprintf("%d old address(es) lead to no public page; visitors get the help center search with the old address's words.", n))
	}
	if n := len(l.Left); n > 0 {
		l.Detail = append(l.Detail, fmt.Sprintf("%d link(s) were left as written; a Freshdesk one stops working when the Freshdesk account closes.", n))
	}
	unknown := 0
	for _, link := range l.Left {
		if link.Reason == LinkUnknownHost {
			unknown++
		}
	}
	if unknown > 0 {
		l.Detail = append(l.Detail, fmt.Sprintf("%d of them point at /support/solutions/ on another host: if that host was your old help center, give it as the old help center address and run the import again.", unknown))
	}
	if len(l.Detail) > 0 {
		l.Status = StatusUnverified
	}
}

func writeLinks(b *strings.Builder, l *LinksReport) {
	if l == nil {
		return
	}
	fmt.Fprintf(b, "\n## Old help center links: %s\n\n", l.Status)
	if l.HelpCenter != "" {
		fmt.Fprintf(b, "Help center: %s\n", l.HelpCenter)
	}
	languages := ""
	if len(l.OldAddresses.Languages) > 0 {
		languages = ", each also below /" + strings.Join(l.OldAddresses.Languages, "/, /") + "/"
	}
	fmt.Fprintf(b, "%d old addresses of the Freshdesk help center%s: %d redirect to a public page.\n", l.OldAddresses.Found, languages, l.OldAddresses.Redirected)
	fmt.Fprintf(b, "Links pointed at the help center by this run: %d, in %d article(s), %d translation(s) and %d saved reply(ies). Left as written: %d.\n",
		l.Rewritten.Links, l.Rewritten.Articles, l.Rewritten.Translations, l.Rewritten.SavedReplies, len(l.Left))
	for _, detail := range l.Detail {
		fmt.Fprintf(b, "- %s\n", detail)
	}
	if len(l.HelpCenters) > 1 || len(l.HelpCenters) == 1 && l.HelpCenters[0].Address != l.HelpCenter {
		centers := make([]string, 0, len(l.HelpCenters))
		for _, center := range l.HelpCenters {
			state := "on"
			if !center.Open {
				state = "off"
			}
			centers = append(centers, fmt.Sprintf("%s (%s): %s, %d old address(es) redirect there", center.Name, state, center.Address, center.Redirected))
		}
		writeList(b, "Help centers the old addresses and links lead to", centers)
	}
	unmapped := make([]string, 0, len(l.OldAddresses.Unmapped))
	for _, address := range l.OldAddresses.Unmapped {
		unmapped = append(unmapped, fmt.Sprintf("%s: %s", address.Path, linkReasons[address.Reason]))
	}
	writeList(b, "Old help center addresses that lead to no public page (they go to the search)", unmapped)
	left := make([]string, 0, len(l.Left))
	for _, link := range l.Left {
		left = append(left, fmt.Sprintf("%s %s: %s (%s)", link.Entity, link.FreshdeskID, link.URL, linkReasons[link.Reason]))
	}
	writeList(b, "Freshdesk links left as written", left)
}
