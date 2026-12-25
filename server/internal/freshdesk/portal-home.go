package freshdesk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// The old portal's public home page (/support/home) is read once, after the knowledge base, and every
// part of the import that carries something of the old help center's look reads the same page: the
// Search Console tokens of its head (search-console.go), its tabs (portal-tabs.go) and the links of its
// header and footer. Only the account's own portal (client.base) is read, so only the primary help
// center is written; a value the workspace already has is never replaced, and undo leaves them as they
// are, like the tokens (docs/internals/freshdesk-import.md, "Old help center home page").

const (
	// portalHomePath is the old portal's home page, public and the same for every visitor.
	portalHomePath = "/support/home"
	// maxPortalBytes bounds what is read of the page.
	maxPortalBytes = 1 << 20
	// maxPortalAnchors bounds the links kept of the header and footer.
	maxPortalAnchors = 200
)

// portalRegion is where on the old portal's page a link is.
type portalRegion string

const (
	portalHeader portalRegion = "header"
	portalFooter portalRegion = "footer"
)

// portalAnchor is one <a href> of the old portal's header or footer, in document order.
type portalAnchor struct {
	Region portalRegion
	Href   string // as written, trimmed
	Text   string // visible text, whitespace collapsed; else aria-label, title, then an <img alt>
	Image  bool   // holds an <img> or <svg> (a logo or an icon)
}

// portalPage is what the import reads of the old portal's home page.
type portalPage struct {
	Google, Bing string         // meta tags of <head> only
	Anchors      []portalAnchor // anchors outside the header and footer are left out
	// Folders are the links to a knowledge base folder or category outside the header and footer, in
	// document order (portal-counts.go).
	Folders []portalFolderLink
}

// voidElements have no end tag, so they never open a region.
var voidElements = map[string]bool{"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true,
	"input": true, "link": true, "meta": true, "param": true, "source": true, "track": true, "wbr": true}

// regionOf is the region an element opens: <header>, or the classes of Freshdesk's portal themes for
// the masthead (banner) and the tab bar (page-tabs), which sits outside <header>; <footer>, or the
// footer and copyright classes (the Freshdesk credit line follows the footer element).
func regionOf(tag, class string) portalRegion {
	if tag == "header" {
		return portalHeader
	}
	if tag == "footer" {
		return portalFooter
	}
	for _, word := range strings.Fields(strings.ToLower(class)) {
		switch word {
		case "banner", "page-tabs":
			return portalHeader
		case "footer", "copyright":
			return portalFooter
		}
	}
	return ""
}

// parsePortalHome reads the old portal's home page: the verification tokens of the meta tags in its
// head (a tag in the body, a script or a comment does not count; only the first of each name is read),
// and the links of its header and footer. Text inside <script> and <style> is not markup, so a link
// written there is not read; nor is one inside <template>.
func parsePortalHome(page io.Reader) portalPage {
	var got portalPage
	tokenizer := html.NewTokenizer(io.LimitReader(page, maxPortalBytes))
	type frame struct {
		tag    string
		region portalRegion
		// text is the element's own visible text so far, up to maxFolderLead bytes and one more
		// (more is too long to be a folder's name and number); folders are the Folders it is the
		// nearest parent of, whose Lead it becomes when it ends.
		text    []byte
		folders []int
	}
	var stack []frame
	inHead, template := true, 0
	var open *portalAnchor
	var text []string
	var label, alt string
	// folder is the folder link being read: its text, and the text of the element inside it being
	// read (depth deep), which is its CountText when it holds a whole number alone.
	var folder *portalFolderLink
	var folderText, childText []string
	depth := 0
	raw := func() bool {
		return len(stack) > 0 && (stack[len(stack)-1].tag == "script" || stack[len(stack)-1].tag == "style")
	}
	finishFolder := func() {
		if folder == nil {
			return
		}
		folder.Text = collapse(strings.Join(folderText, " "))
		if len(got.Folders) < maxPortalAnchors {
			got.Folders = append(got.Folders, *folder)
			if len(stack) > 0 {
				stack[len(stack)-1].folders = append(stack[len(stack)-1].folders, len(got.Folders)-1)
			}
		}
		folder, folderText, childText, depth = nil, nil, nil, 0
	}
	region := func() portalRegion {
		for i := len(stack) - 1; i >= 0; i-- {
			if stack[i].region != "" {
				return stack[i].region
			}
		}
		return ""
	}
	finish := func() {
		if open == nil {
			return
		}
		open.Text = strings.Join(strings.Fields(strings.Join(text, " ")), " ")
		for _, fallback := range []string{label, alt} {
			if open.Text == "" {
				open.Text = strings.Join(strings.Fields(fallback), " ")
			}
		}
		if len(got.Anchors) < maxPortalAnchors {
			got.Anchors = append(got.Anchors, *open)
		}
		open, text, label, alt = nil, nil, "", ""
	}
	for {
		kind := tokenizer.Next()
		switch kind {
		case html.ErrorToken:
			finish()
			finishFolder()
			return got
		case html.TextToken:
			if raw() || template > 0 {
				continue
			}
			chunk := string(tokenizer.Text())
			if open != nil {
				text = append(text, chunk)
			}
			if folder != nil {
				folderText = append(folderText, chunk)
				if depth > 0 {
					childText = append(childText, chunk)
				}
			}
			for i := range stack {
				if len(stack[i].text) <= maxFolderLead {
					stack[i].text = append(stack[i].text, ' ')
					stack[i].text = append(stack[i].text, chunk...)
				}
			}
		case html.EndTagToken:
			name, _ := tokenizer.TagName()
			tag := string(name)
			switch tag {
			case "head":
				inHead = false
			case "a":
				finish()
				finishFolder()
			case "template":
				if template > 0 {
					template--
				}
			}
			if folder != nil && tag != "a" && depth > 0 {
				if depth--; depth == 0 {
					if number := collapse(strings.Join(childText, " ")); folder.CountText == "" && wholeNumber(number) {
						folder.CountText = number
					}
					childText = nil
				}
			}
			for i := len(stack) - 1; i >= 0; i-- {
				if stack[i].tag == tag {
					for _, closed := range stack[i:] {
						if lead := collapse(string(closed.text)); len(lead) <= maxFolderLead {
							for _, index := range closed.folders {
								got.Folders[index].Lead = lead
							}
						}
					}
					stack = stack[:i]
					break
				}
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := tokenizer.TagName()
			tag := string(name)
			attrs := map[string]string{}
			for hasAttr {
				var key, value []byte
				key, value, hasAttr = tokenizer.TagAttr()
				if _, seen := attrs[string(key)]; !seen {
					attrs[string(key)] = string(value)
				}
			}
			switch tag {
			case "body":
				inHead = false
			case "meta":
				if inHead {
					content := strings.TrimSpace(attrs["content"])
					switch strings.ToLower(strings.TrimSpace(attrs["name"])) {
					case "google-site-verification":
						if got.Google == "" {
							got.Google = content
						}
					case "msvalidate.01":
						if got.Bing == "" {
							got.Bing = content
						}
					}
				}
			case "template":
				if kind == html.StartTagToken {
					template++
				}
			case "a":
				finish()
				finishFolder()
				if href, ok := attrs["href"]; ok && template == 0 && region() == "" {
					if id, category, ok := portalFolderOf(href); ok {
						folder = &portalFolderLink{ID: id, Category: category}
					}
				}
				if href, ok := attrs["href"]; ok && template == 0 {
					if where := region(); where != "" {
						open = &portalAnchor{Region: where, Href: strings.TrimSpace(href)}
						label = attrs["aria-label"]
						if label == "" {
							label = attrs["title"]
						}
					}
				}
			case "img", "svg":
				if open != nil {
					open.Image = true
					if tag == "img" && alt == "" {
						alt = attrs["alt"]
					}
				}
			}
			if kind == html.StartTagToken && !voidElements[tag] && tag != "a" {
				if folder != nil {
					depth++
				}
				stack = append(stack, frame{tag: tag, region: regionOf(tag, attrs["class"])})
			}
		}
	}
}

// readPortal opens the old portal's home page without the API key and reads it once.
func (c *client) readPortal(ctx context.Context) (portalPage, error) {
	var page portalPage
	err := c.readPortalPage(ctx, portalHomePath, "home page", func(body io.Reader) { page = parsePortalHome(body) })
	return page, err
}

// readPortalPage opens a public page of the old portal (path, which the error calls what) without the
// API key and hands its body to read once, at most maxPortalBytes of it.
func (c *client) readPortalPage(ctx context.Context, path, what string, read func(io.Reader)) error {
	target := (&url.URL{Scheme: "https", Host: c.base.Host, Path: path}).String()
	// Redirects may stay on the account host only: the page names nobody else's.
	ctx = withRedirectGuard(ctx, func(next *url.URL) bool { return strings.EqualFold(next.Host, c.base.Host) })
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "text/html")
	request.Header.Set("User-Agent", "Colliedesk-Importer/0.2")
	response, err := c.files.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("the old help center's %s could not be reached (%s)", what, networkReason(err))
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("the old help center's %s answered HTTP %d", what, response.StatusCode)
	}
	read(io.LimitReader(response.Body, maxPortalBytes))
	return nil
}

// portalSupportPath matches a path of the old portal's own pages, with or without a language segment
// (/fr/support/home), and names the page: home, solutions, tickets, discussions, login…
var portalSupportPath = regexp.MustCompile(`^(?:/[A-Za-z]{2}(?:-[A-Za-z0-9]{2,8})?)?/support/([A-Za-z_-]+)`)

// portalPageOf is the page of the old portal an href of its header or footer names ("home",
// "solutions", "tickets", …), or "" for a link to anywhere else. The host is not compared: a portal on
// a custom domain writes its own links absolute, on that domain, while the import reads it at the
// account's host.
func (c *client) portalPageOf(href string) string {
	parsed, err := url.Parse(href)
	if err != nil || parsed.Scheme != "" && parsed.Scheme != "http" && parsed.Scheme != "https" {
		return ""
	}
	match := portalSupportPath.FindStringSubmatch(parsed.Path)
	if match == nil {
		return ""
	}
	return strings.ToLower(match[1])
}

// PortalHomeReport is the report's section on the old portal's home page. Its status is its own (OK,
// or UNVERIFIED when the page could not be read): what it carries is the help center's look, not the
// account's data, so it never changes the import's status.
type PortalHomeReport struct {
	Status string `json:"status"`
	// Source is the host whose home page was read.
	Source string `json:"source"`
	// Tabs is what became of the old portal's Home and Solutions tabs (portal-tabs.go).
	Tabs *PortalTabsReport `json:"tabs,omitempty"`
	// Contact is what became of the old portal's contact link (portal-contact.go).
	Contact *PortalContactReport `json:"contact,omitempty"`
	// Links is what became of the old header's and footer's links (portal-links.go).
	Links *PortalLinksReport `json:"links,omitempty"`
	// NotCopied lists the links of the old header and footer the help center has no place for.
	NotCopied []PortalNotCopied `json:"not_copied"`
	Detail    []string          `json:"detail"`
	// contactHref is the address of the anchor the contact link was taken from (carryOverContact), ""
	// for none: Contact reports it, so it is no footer link too (sortPortalLinks).
	contactHref string
	// ArticleCounts is whether the help center now shows each topic's number of articles (portal-counts.go).
	ArticleCounts *PortalSettingReport `json:"article_counts,omitempty"`
	// Author is what became of show_author, read off one article page of the old portal (portal-author.go).
	Author *PortalAuthorReport `json:"author,omitempty"`
	// RequestForm is whether the help center now takes requests (Submit a request and My requests),
	// read off the old header's and footer's ticket links (portal-request-form.go).
	RequestForm *PortalSettingReport `json:"request_form,omitempty"`
}

// PortalNotCopied is a link of the old portal's header or footer that was not carried over, and why.
type PortalNotCopied struct {
	Label  string `json:"label"`
	URL    string `json:"url"`
	Reason string `json:"reason"`
}

// notCopied lists a link once, with the first reason given for it.
func (s *PortalHomeReport) notCopied(label, address, reason string) {
	for _, listed := range s.NotCopied {
		if listed.URL == address && listed.Label == label {
			return
		}
	}
	s.NotCopied = append(s.NotCopied, PortalNotCopied{Label: label, URL: address, Reason: reason})
}

// carryOverPortal reads the old portal's home page once and hands it to each part that carries
// something of it. A page that cannot be read is a section with the reason, never an error of the
// import; a cancelled import stops here.
func (r *run) carryOverPortal(ctx context.Context) error {
	page, readErr := r.client.readPortal(ctx)
	if readErr != nil && (errors.Is(readErr, context.Canceled) || errors.Is(readErr, context.DeadlineExceeded)) {
		return readErr
	}
	section := &PortalHomeReport{Status: StatusOK, Source: r.client.base.Host, NotCopied: []PortalNotCopied{}, Detail: []string{}}
	r.portalHome = section
	if readErr != nil {
		section.Status = StatusUnverified
		section.Detail = append(section.Detail, readErr.Error()+", so nothing of its look was carried over. Set the help center's labels and links in Knowledge base -> Settings -> Brand.")
	} else if r.kb != nil && len(r.kb.portalNames) > 1 {
		section.Detail = append(section.Detail, "Only the main portal's home page ("+r.client.base.Host+") was read; its look went to the main help center. Set the others in Knowledge base -> Settings -> Brand.")
	}
	if err := r.carryOverSearchConsole(ctx, page, readErr); err != nil {
		return err
	}
	if err := r.carryOverTabs(ctx, page, readErr); err != nil {
		return err
	}
	if err := r.carryOverContact(ctx, page, readErr); err != nil {
		return err
	}
	if err := r.carryOverLinks(ctx, page, readErr); err != nil {
		return err
	}
	if err := r.carryOverRequestForm(ctx, page, readErr); err != nil {
		return err
	}
	if err := r.carryOverArticleCounts(ctx, page, readErr); err != nil {
		return err
	}
	if err := r.carryOverAuthor(ctx); err != nil {
		return err
	}
	return nil
}

func writePortalHome(b *strings.Builder, s *PortalHomeReport) {
	if s == nil {
		return
	}
	fmt.Fprintf(b, "\n## Old help center home page: %s\n\n", s.Status)
	fmt.Fprintf(b, "Read from %s.\n", s.Source)
	writePortalTabs(b, s.Tabs)
	writePortalContact(b, s.Contact)
	writePortalLinks(b, s.Links)
	writePortalSetting(b, "Request form", s.RequestForm)
	writePortalSetting(b, "Article counts", s.ArticleCounts)
	writePortalAuthor(b, s.Author)
	for _, detail := range s.Detail {
		fmt.Fprintf(b, "- %s\n", detail)
	}
	if len(s.NotCopied) > 0 {
		b.WriteString("\nNot copied:\n")
		for _, link := range s.NotCopied {
			label := link.Label
			if label == "" {
				label = "(no text)"
			}
			fmt.Fprintf(b, "- %s (%s): %s\n", label, link.URL, link.Reason)
		}
	}
}
