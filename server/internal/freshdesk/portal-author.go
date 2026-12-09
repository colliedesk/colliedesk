package freshdesk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
	"golang.org/x/net/html"
)

// The old portal shows an article's author only on the article's own page, and only when the portal
// turns it on (a theme setting, not in the API). The home page does not tell, so the import reads one
// public article page more, without the API key, and turns on the help center's show_author when the
// page names the article's author outside the article's own text. Freshdesk's themes word and place
// the line differently in every language ("Created by", "Auteur", an avatar's caption), so the page is
// read for the author's name, which the API gives, not for a word or a class.

// portalArticlePath is an article's public page on the old portal.
const portalArticlePath = "/support/solutions/articles/"

// bodySnippetRunes is how much of the start and the end of an article's text finds the element holding
// it on the page.
const bodySnippetRunes = 40

// PortalAuthorReport is what the import did with the help center's show_author (PortalSettingReport,
// whose Detail is the report line's sentence after "Article author: "), and Unlinked, how many of the
// imported articles have a Freshdesk author who has no account here: they show no author until that
// person is invited and the import runs again.
type PortalAuthorReport struct {
	PortalSettingReport
	Unlinked int `json:"unlinked"`
}

// authorProbe is the article whose page is read, and its author's name in Freshdesk.
type authorProbe struct {
	article kbArticle
	name    string
}

// authorProbeArticle picks the article whose page tells whether the old portal shows authors: published,
// on the main portal, in folders everyone may read, written by a Freshdesk agent with a name, and whose
// title and text do not hold that name, so finding it on the page can only be the author's line. The
// lowest id is taken, so a re-run reads the same page.
func (r *run) authorProbeArticle() (authorProbe, bool) {
	kb, state := r.kb, r.kbState
	if kb == nil {
		return authorProbe{}, false
	}
	var best authorProbe
	found := false
	for _, article := range kb.articles {
		if article.AgentID == nil || article.folder == nil || kb.draftReason(article) != "" || (found && article.ID >= best.article.ID) {
			continue
		}
		agent, known := r.agents[*article.AgentID]
		name := strings.Join(strings.Fields(agent.Contact.Name), " ")
		if !known || name == "" || strings.Contains(agent.Contact.Name, "@") {
			continue
		}
		public := true
		for _, folder := range kb.path(article.folder) {
			public = public && folder.Visibility == 1
		}
		if !public || !r.onMainPortal(article, state) {
			continue
		}
		lower := strings.ToLower(name)
		if strings.Contains(strings.ToLower(article.Title), lower) || strings.Contains(strings.ToLower(htmlWords(article.Description)), lower) {
			continue
		}
		best, found = authorProbe{article: article, name: name}, true
	}
	return best, found
}

// onMainPortal says whether article's category is shown on the portal whose home page was read: the
// account has a single portal, or the category is on the portal the primary help center holds.
func (r *run) onMainPortal(article kbArticle, state *kbState) bool {
	if r.kb.portals() == nil {
		return true
	}
	category := r.kb.category(article.folder.categoryID)
	if category == nil || category.VisibleInPortals == nil || state == nil || state.primaryHelpCenter == "" {
		return false
	}
	for _, portal := range *category.VisibleInPortals {
		if state.portalHelpCenters[portal] == state.primaryHelpCenter {
			return true
		}
	}
	return false
}

// unlinkedAuthors counts the listed articles whose Freshdesk author has no account in the workspace.
func (r *run) unlinkedAuthors() int {
	if r.kb == nil {
		return 0
	}
	count := 0
	for _, article := range r.kb.articles {
		if article.AgentID == nil {
			continue
		}
		if _, linked := r.agentTargets[*article.AgentID]; !linked {
			count++
		}
	}
	return count
}

// carryOverAuthor reads one public article page of the old portal and turns show_author on on the
// primary help center when the page names the article's author and the setting was never set. It runs
// with the home page's other carry-overs, after the knowledge base, so it knows the articles and their
// authors; an account without a knowledge base gets no line.
func (r *run) carryOverAuthor(ctx context.Context) error {
	if r.kb == nil || len(r.kb.articles) == 0 {
		return nil
	}
	report := &PortalAuthorReport{Unlinked: r.unlinkedAuthors()}
	report.State = PortalSettingUnverified
	r.portalHome.Author = report
	probe, ok := r.authorProbeArticle()
	if !ok {
		report.Detail = "not checked; no public article with a named author to check."
		return nil
	}
	path := portalArticlePath + strconv.FormatInt(probe.article.ID, 10)
	var shown bool
	err := r.client.readPortalPage(ctx, path, "article page", func(body io.Reader) {
		shown = pageNamesAuthor(body, probe.name, htmlWords(probe.article.Description))
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		report.Detail = "not checked; the article page could not be read (" + err.Error() + ")."
		return nil
	}
	if !shown {
		report.State = PortalSettingNotShown
		report.Detail = "left off; the old article page showed no author (read " + path + ")."
		return nil
	}
	var set bool
	if err := r.db.InWorkspace(ctx, r.workspaceID, func(tx pgx.Tx) error {
		var err error
		set, err = store.CarryOverHelpCenterShowAuthor(ctx, tx, r.workspaceID)
		return err
	}); err != nil {
		return fmt.Errorf("carry over show author: %w", err)
	}
	if !set {
		report.State = PortalSettingAlreadySet
		report.Detail = "help center settings already had this set, so it was kept."
		return nil
	}
	report.State = PortalSettingTurnedOn
	report.Detail = "turned on, as on the old article page (read " + path + "). Change it in Knowledge base -> Settings -> Show the author on articles."
	return nil
}

// writePortalAuthor writes the article author's line and, when some articles have a Freshdesk author
// with no account here, the line that says so.
func writePortalAuthor(b *strings.Builder, s *PortalAuthorReport) {
	if s == nil {
		return
	}
	writePortalSetting(b, "Article author", &s.PortalSettingReport)
	switch {
	case s.Unlinked == 1:
		b.WriteString("- 1 article has no author here: its Freshdesk author has no account. Invite them, then run the import again.\n")
	case s.Unlinked > 1:
		fmt.Fprintf(b, "- %d articles have no author here: their Freshdesk authors have no account. Invite them, then run the import again.\n", s.Unlinked)
	}
}

// htmlWords is the text of an HTML fragment, whitespace collapsed.
func htmlWords(fragment string) string {
	var words []string
	tokenizer := html.NewTokenizer(strings.NewReader(fragment))
	for {
		switch tokenizer.Next() {
		case html.ErrorToken:
			return strings.Join(strings.Fields(strings.Join(words, " ")), " ")
		case html.TextToken:
			words = append(words, string(tokenizer.Text()))
		}
	}
}

// pageNamesAuthor reports whether an article page names its author, name, outside the article's own
// text (whose words are body): in the page's body, not in its header or footer (regionOf), not in a
// script, a style or a template, and not in the element that holds the article's text. That element is
// the smallest one whose words hold both the start and the end of body, or one whose class names the
// article body, as Freshdesk's themes write it. Names compare without case, whitespace collapsed.
func pageNamesAuthor(page io.Reader, name, body string) bool {
	root, err := html.Parse(page)
	if err != nil {
		return false
	}
	runes := []rune(strings.ToLower(body))
	head, tail := runes, runes
	if len(runes) > bodySnippetRunes {
		head, tail = runes[:bodySnippetRunes], runes[len(runes)-bodySnippetRunes:]
	}
	start, end := string(head), string(tail)
	// words of every element, worked out once from the leaves up.
	words := map[*html.Node]string{}
	var collect func(*html.Node) string
	collect = func(node *html.Node) string {
		if node.Type == html.TextNode {
			return node.Data
		}
		if node.Type == html.ElementNode && skippedElement(node.Data) {
			return ""
		}
		var parts []string
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			parts = append(parts, collect(child))
		}
		text := strings.ToLower(strings.Join(strings.Fields(strings.Join(parts, " ")), " "))
		words[node] = text
		return text
	}
	collect(root)
	holdsBody := func(node *html.Node) bool {
		if strings.Contains(strings.ToLower(attribute(node, "class")), "article-body") {
			return true
		}
		if start == "" {
			return false
		}
		text := words[node]
		if !strings.Contains(text, start) || !strings.Contains(text, end) {
			return false
		}
		// The smallest such element: no child holds both.
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == html.ElementNode && strings.Contains(words[child], start) && strings.Contains(words[child], end) {
				return false
			}
		}
		return true
	}
	want := strings.ToLower(strings.Join(strings.Fields(name), " "))
	var visit func(*html.Node, bool) bool
	visit = func(node *html.Node, inBody bool) bool {
		if node.Type == html.ElementNode {
			if node.Data == "head" || skippedElement(node.Data) || regionOf(node.Data, attribute(node, "class")) != "" || holdsBody(node) {
				return false
			}
			if node.Data == "body" {
				inBody = true
			}
		}
		if node.Type == html.ElementNode && inBody {
			// The element's own text, its children's elements read on their own.
			var own []string
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				if child.Type == html.TextNode {
					own = append(own, child.Data)
				}
			}
			if strings.Contains(strings.ToLower(strings.Join(strings.Fields(strings.Join(own, " ")), " ")), want) {
				return true
			}
			// Or the element's whole text, when the name is split over inline elements ("Jane <b>Doe</b>").
			if node.FirstChild != nil && words[node] != "" && !hasBlockChild(node) && strings.Contains(words[node], want) {
				return true
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if visit(child, inBody) {
				return true
			}
		}
		return false
	}
	return visit(root, false)
}

// skippedElement holds no text a reader sees.
func skippedElement(tag string) bool {
	return tag == "script" || tag == "style" || tag == "template" || tag == "noscript"
}

// hasBlockChild says whether node holds an element other than inline text, so its whole text may mix
// lines a reader sees apart (the body excluded by holdsBody would then count again).
func hasBlockChild(node *html.Node) bool {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode {
			continue
		}
		switch child.Data {
		case "a", "b", "strong", "em", "i", "span", "small", "abbr", "time", "bdi", "bdo", "u", "mark":
			if hasBlockChild(child) {
				return true
			}
		default:
			return true
		}
	}
	return false
}

func attribute(node *html.Node, key string) string {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}
