package freshdesk

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// The old portal's header and footer link the rest of the team's site (pricing, blog, status page)
// and its social accounts. The help center has a place for each (Help center settings -> Brand): up to
// 5 header links, up to 10 footer links, one account per social network, and the website link the
// logo opens. Each group is filled only while the help center has nothing in it; a link with no place
// is listed in the report with the reason.

// PortalLinksReport says what the help center took of the old header's and footer's links: how many
// header, footer and social links were carried over, the website link the logo opened when it became
// the help center's, and the groups left as they were because the help center already had some.
type PortalLinksReport struct {
	Header   int    `json:"header"`
	Footer   int    `json:"footer"`
	Social   int    `json:"social"`
	Linkback string `json:"linkback,omitempty"`
	// AlreadySet names the groups the help center already had (header_links, footer_links,
	// social_links, linkback_url): their links from the old portal are listed as not copied.
	AlreadySet []string `json:"already_set"`
}

// portalLinks is what the old portal's header and footer offer the help center, in document order.
type portalLinks struct {
	header, footer []domain.ThemeLink
	social         domain.ThemeSocial
	linkback       *string
	// labels keep each candidate's text, to list it when its group is already set.
	labels map[string]string
}

// sortPortalLinks puts each link of the old header and footer in its place, or in the report's not
// copied list with the reason. Links to the old portal's own pages (/support/…), mailto: links and the
// link the contact link was taken from are left to the tabs and the contact link, which report them.
func (r *run) sortPortalLinks(page portalPage, section *PortalHomeReport) portalLinks {
	links := portalLinks{labels: map[string]string{}}
	// A portal that repeats its menu (one for wide screens, one for phones) names a link twice: it is
	// placed once.
	placed := map[string]bool{}
	for _, anchor := range page.Anchors {
		lower := strings.ToLower(anchor.Href)
		// A menu button (#, javascript:) is not a link to keep or list.
		if anchor.Href == "" || strings.HasPrefix(anchor.Href, "#") || strings.HasPrefix(lower, "javascript:") || r.client.portalPageOf(anchor.Href) != "" ||
			section.contactHref != "" && anchor.Href == section.contactHref {
			continue
		}
		key := string(anchor.Region) + " " + anchor.Href
		if placed[key] {
			continue
		}
		placed[key] = true
		parsed, err := url.Parse(anchor.Href)
		if err != nil {
			section.notCopied(anchor.Text, anchor.Href, "not a web address")
			continue
		}
		scheme, host := strings.ToLower(parsed.Scheme), strings.ToLower(parsed.Hostname())
		switch {
		case scheme == "mailto":
			continue
		case scheme == "" && host == "" || host == strings.ToLower(r.client.base.Hostname()):
			section.notCopied(anchor.Text, anchor.Href, "a page of the old help center, which Colliedesk has no copy of")
			continue
		case host == "freshdesk.com" || strings.HasSuffix(host, ".freshdesk.com"):
			section.notCopied(anchor.Text, anchor.Href, "Freshdesk's own link")
			continue
		case scheme == "http":
			section.notCopied(anchor.Text, anchor.Href, "not https; the help center links only https addresses")
			continue
		case scheme != "https" || domain.CheckThemeLinkURL(anchor.Href) != "":
			section.notCopied(anchor.Text, anchor.Href, "not an https address")
			continue
		}
		if network, ok := domain.SocialNetworkOf(anchor.Href); ok {
			field := links.social.Field(network.Key)
			if *field != nil {
				section.notCopied(anchor.Text, anchor.Href, "the help center links one "+network.Name+" account; the first one was taken")
				continue
			}
			address := anchor.Href
			*field = &address
			links.labels[anchor.Href] = anchor.Text
			continue
		}
		if anchor.Image && anchor.Region == portalHeader && links.linkback == nil {
			// The logo's link: the help center's website link, which its header shows.
			address := anchor.Href
			links.linkback = &address
			links.labels[anchor.Href] = anchor.Text
			continue
		}
		if reason := portalLinkLabel(anchor.Text); reason != "" {
			section.notCopied(anchor.Text, anchor.Href, reason)
			continue
		}
		link := domain.ThemeLink{Label: anchor.Text, URL: anchor.Href}
		list, most, name := &links.footer, domain.MaxThemeFooterLinks, "footer"
		if anchor.Region == portalHeader {
			list, most, name = &links.header, domain.MaxThemeHeaderLinks, "header"
		}
		if len(*list) >= most {
			section.notCopied(anchor.Text, anchor.Href, fmt.Sprintf("more than %d %s links", most, name))
			continue
		}
		*list = append(*list, link)
	}
	return links
}

// portalLinkLabel is why the text of an old header or footer link cannot be the label of a help center
// link, or "".
func portalLinkLabel(label string) string {
	if label == "" {
		return "no text to show (an icon of no social network the help center knows)"
	}
	if utf8.RuneCountInString(label) > domain.MaxThemeLabel {
		return fmt.Sprintf("label longer than %d characters", domain.MaxThemeLabel)
	}
	if domain.CheckThemeLabel(label) != "" {
		return "label with a control character"
	}
	return ""
}

// carryOverLinks sets the help center's header, footer and social links and its website link from the
// old portal's header and footer, each group only while the help center has nothing in it.
func (r *run) carryOverLinks(ctx context.Context, page portalPage, readErr error) error {
	section := r.portalHome
	if readErr != nil {
		return nil
	}
	report := &PortalLinksReport{AlreadySet: []string{}}
	section.Links = report
	links := r.sortPortalLinks(page, section)
	if len(links.header) == 0 && len(links.footer) == 0 && links.social.Empty() && links.linkback == nil {
		return nil
	}
	var set store.CarriedHelpCenterLinks
	err := r.db.InWorkspace(ctx, r.workspaceID, func(tx pgx.Tx) error {
		var err error
		set, err = store.CarryOverHelpCenterLinks(ctx, tx, r.workspaceID, links.header, links.footer, links.social, links.linkback)
		return err
	})
	if err != nil {
		return fmt.Errorf("carry over help center links: %w", err)
	}
	kept := func(group string, items []domain.ThemeLink) {
		report.AlreadySet = append(report.AlreadySet, group)
		for _, link := range items {
			section.notCopied(link.Label, link.URL, "the help center already has "+strings.ReplaceAll(group, "_", " ")+" of its own")
		}
	}
	switch {
	case set.Header:
		report.Header = len(links.header)
	case len(links.header) > 0:
		kept("header_links", links.header)
	}
	switch {
	case set.Footer:
		report.Footer = len(links.footer)
	case len(links.footer) > 0:
		kept("footer_links", links.footer)
	}
	var social []domain.ThemeLink
	for _, network := range domain.SocialNetworks {
		if address := *links.social.Field(network.Key); address != nil {
			social = append(social, domain.ThemeLink{Label: links.labels[*address], URL: *address})
		}
	}
	switch {
	case set.Social:
		report.Social = len(social)
	case len(social) > 0:
		kept("social_links", social)
	}
	switch {
	case set.Linkback:
		report.Linkback = *links.linkback
	case links.linkback != nil:
		report.AlreadySet = append(report.AlreadySet, "linkback_url")
	}
	return nil
}

func writePortalLinks(b *strings.Builder, links *PortalLinksReport) {
	if links == nil {
		return
	}
	fmt.Fprintf(b, "- Links carried over to the help center: %d in the header, %d in the footer, %d social accounts.\n", links.Header, links.Footer, links.Social)
	if links.Linkback != "" {
		fmt.Fprintf(b, "- The logo's link %s became the help center's website link.\n", links.Linkback)
	}
	if len(links.AlreadySet) > 0 {
		fmt.Fprintf(b, "- Kept what the help center already had: %s.\n", strings.Join(links.AlreadySet, ", "))
	}
}
