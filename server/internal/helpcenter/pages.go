package helpcenter

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/pageview"
)

//go:embed templates/*.html static/site.css static/suggest.js static/fonts/*.woff2
var files embed.FS

// pages are the parsed templates, the style sheet and its fonts, each named by its hash. fingerprint
// changes with any template or style, so a page's ETag does too even on a build without a version.
type pages struct {
	templates map[string]*template.Template
	style     []byte
	styleName string
	// fonts are the heading fonts site.css names, by their address below stylePath, with its hash.
	fonts map[string][]byte
	// script is the search box's script and scriptName its address below stylePath, with its hash.
	script      []byte
	scriptName  string
	fingerprint string
}

// hashedFonts reads the fonts site.css names as url("fonts/<file>") and gives each a name that holds
// its hash, served next to the sheet, and the sheet that names them so.
func hashedFonts(style []byte) ([]byte, map[string][]byte) {
	entries, err := files.ReadDir("static/fonts")
	if err != nil {
		panic(err)
	}
	fonts := map[string][]byte{}
	for _, entry := range entries {
		font, err := files.ReadFile("static/fonts/" + entry.Name())
		if err != nil {
			panic(err)
		}
		sum := sha256.Sum256(font)
		name := strings.TrimSuffix(entry.Name(), ".woff2") + "-" + hex.EncodeToString(sum[:6]) + ".woff2"
		from := `url("fonts/` + entry.Name() + `")`
		if !bytes.Contains(style, []byte(from)) {
			panic("site.css does not use static/fonts/" + entry.Name())
		}
		style = bytes.ReplaceAll(style, []byte(from), []byte(`url("`+name+`")`))
		fonts[name] = font
	}
	return style, fonts
}

var pageNames = []string{"home", "solutions", "collection", "article", "print", "search", "missing", "busy",
	"request-form", "request-notice", "requests", "request", "request-before", "request-glad"}

func parsePages() pages {
	style, err := files.ReadFile("static/site.css")
	if err != nil {
		panic(err)
	}
	style, fonts := hashedFonts(style)
	sum := sha256.Sum256(style)
	parsed := pages{templates: map[string]*template.Template{}, style: style, styleName: "site-" + hex.EncodeToString(sum[:6]) + ".css", fonts: fonts}
	script, err := files.ReadFile("static/suggest.js")
	if err != nil {
		panic(err)
	}
	scriptSum := sha256.Sum256(script)
	parsed.script, parsed.scriptName = script, "suggest."+hex.EncodeToString(scriptSum[:6])+".js"
	all := sha256.New()
	for _, name := range append([]string{"layout"}, pageNames...) {
		source, err := files.ReadFile("templates/" + name + ".html")
		if err != nil {
			panic(err)
		}
		all.Write(source)
		if name != "layout" {
			parsed.templates[name] = template.Must(template.New("layout.html").Funcs(template.FuncMap{"requestIcon": requestIcon}).
				ParseFS(files, "templates/layout.html", "templates/"+name+".html"))
		}
	}
	all.Write(style)
	all.Write(script)
	parsed.fingerprint = hex.EncodeToString(all.Sum(nil)[:8])
	return parsed
}

func (p pages) render(name string, data page) []byte {
	var out bytes.Buffer
	if err := p.templates[name].Execute(&out, data); err != nil {
		log.Printf("help center: render %s: %v", name, err)
		return []byte("<!doctype html><title>Error</title><p>This page could not be shown.</p>")
	}
	return out.Bytes()
}

type link struct {
	Name, URL string
}

type articleLink struct {
	Title, URL string
	Current    bool
	// Badge marks an article only signed-in customers see (signed-in.go).
	Badge string
}

// chip is a section of a home card: its link and, while the help center shows counts, its number.
type chip struct {
	Name, URL  string
	Count      int
	CountLabel string
	ShowCount  bool
}

type collectionCard struct {
	Name, Description, URL string
	Count                  int
	Articles               []articleLink
	Children               []chip
	More                   bool
	// Sub is true for a collection inside another, on the Solutions page.
	Sub bool
	// The card's words in the page's language: how many articles, the link to all of them (or to the
	// collection) and the name of its list of sections.
	CountLabel, MoreLabel, SectionsLabel string
	// ShowCount shows Count beside the name, with CountLabel for a screen reader, while the theme
	// turns the article counts on (domain.HelpCenterTheme.ShowArticleCounts).
	ShowCount bool
}

// languageLink is one language of the page in the language menu, or a hreflang alternate.
type languageLink struct {
	Lang, Name, URL string
	Current         bool
}

type searchResult struct {
	URL, Collection string
	// Badge marks an article only signed-in customers see (signed-in.go).
	Badge string
	// Title and Excerpt hold the words the search matched apart (mark.go); the template makes the <mark>.
	Title, Excerpt []Segment
}

// page is what a template shows; each page fills its own part.
type page struct {
	Lang, Title, SiteTitle, Home, SearchURL, Style string
	// SolutionsURL is the page of every collection and its articles, linked from the header beside Home;
	// Tab is the header link of the page the reader is on: tabHome, tabSolutions or none.
	SolutionsURL, Tab string
	// TabsRow puts Home and Solutions in a row of their own under the header's first, for the room a
	// label the admin wrote may need: set on the pages that show one.
	TabsRow bool
	// T are the help center's own words in the page's language (ui-text.go).
	T uiText
	// Languages are the page in every language it exists in, for the menu; Alternates the same for
	// hreflang, with XDefault the primary language's address. Both are empty with one language.
	Languages, Alternates []languageLink
	XDefault              string
	// The page's sentences in its language: a collection's page counter, a search's result line, an
	// article's rail heading.
	PageLabel, ResultsLabel, RailLabel string
	// PrimaryHome and PrimaryName lead from a language with nothing published to the primary one.
	PrimaryHome, PrimaryName, PrimaryLang string
	// Canonical (and Description, which a collection also shows) describe the page to search engines
	// and link previews.
	Canonical string
	// Markdown is the address of an article's Markdown, for AI assistants.
	Markdown            string
	NoIndex, HeroSearch bool
	// Private: the page is a signed-in visitor's (signed-in.go). It leaves out what is for search
	// engines and link previews: structured data and the Open Graph tags.
	Private bool
	// Badge marks an article only signed-in customers see, AudienceNote says why its address opens for
	// no one else; SignIn is the sign-in box of a missing page (signed-in.go).
	Badge, AudienceNote string
	SignIn              *signInBox
	// GoogleVerification and BingVerification are the workspace's Search Console tokens.
	GoogleVerification, BingVerification string
	Query                                string
	Crumbs                               []link

	Collections []collectionCard

	Heading, Description string
	Children             []collectionCard
	Articles             []articleLink
	PageNumber, Pages    int
	Previous, Next       string

	Body                       template.HTML
	Updated, UpdatedISO        string
	CollectionName, Collection string
	Neighbours                 []articleLink
	// Related are the articles closest to the article, listed below its text.
	Related []articleLink
	// Contents are the article's headings, listed above its text and in the rail.
	Contents []contentsItem
	// Votes is the article's "Was this article helpful?" box (votes.go).
	Votes *voteBox
	// Files are the files the article lists for download under its text (files.go).
	Files []fileLink
	// Tags are the article's tags, when the help center shows them.
	Tags []string
	// PrintURL is the address of the article's print page (print.go); Print are that page's words.
	PrintURL string
	Print    printText
	// Article is the article's own address, on its print page.
	Article string
	// StillHelp is the article's "Still need help?" block (still-help.go).
	StillHelp *stillHelp
	// ByAuthor is the meta line's "By <author>" of an article, "" when the help center shows no
	// author (author.go).
	ByAuthor string

	// SuggestScript is the address of the search box's script, SuggestURL where it asks for suggestions;
	// "" on a page that has no search box (or runs no script).
	SuggestScript, SuggestURL string

	Searched bool
	Results  []searchResult
	// SearchContact is the team's contact link under a search that found nothing (search-contact.go).
	SearchContact *searchContact

	// StructuredData are the page's JSON-LD blocks (structured-data.go).
	StructuredData []template.JS

	// The brand (theme.go): its style sheet, the light-only color scheme, the logo in place of the
	// title, the favicon, the website link in the masthead and the contact links in the footer.
	BrandStyle, Favicon string
	LightOnly           bool
	Logo                *pageImage
	Website, Contact    *link
	Phone               *phoneLink
	// The admin's own links (theme-links.go): after Home and Solutions in the header, in the footer row,
	// and the social icons in the footer.
	HeaderLinks, FooterLinks []link
	Social                   []socialLink

	// RequestURL and RequestsURL are the help center's Submit a request and My requests pages, linked
	// from the header and Still need help? while it takes requests ("" otherwise); R is their words.
	RequestURL, RequestsURL string
	R                       requestText
	// Request is what a request page shows (requests.go).
	Request *requestPage
	// BeforeText is Before you send's and Glad it helped's words (request-suggest.go).
	BeforeText beforeSendText

	// What a channel type adds (channels.HelpCenterAdditions): the header's link on every page, and on an
	// article its style sheet, its script and its box, with the article it is about.
	AskLink, AskLabel  string
	ExtraStyle, Script string
	ChatBox            bool
	BoxConfig          string
	// ChatText is the chat's words in the page's language (ChatWordsJSON), for the article's box.
	ChatText      string
	ArticleNumber int64
	ArticleTitle  string
}

func (s *Site) page(v view, title string, crumbs []link) page {
	siteTitle := v.title()
	full := siteTitle
	if title != "" {
		full = title + " · " + siteTitle
	}
	data := page{Lang: v.locale(), Title: full, SiteTitle: siteTitle, Home: v.home, SearchURL: v.root + "/search", SolutionsURL: v.root + CollectionPath(nil), T: v.text, TabsRow: v.tabsRow,
		Style: v.base + stylePath + s.pages.styleName, Favicon: v.base + stylePath + blankIconName, NoIndex: v.site.Trial, Crumbs: crumbs,
		GoogleVerification: v.site.SearchConsole.Google, BingVerification: v.site.SearchConsole.Bing}
	if v.signedIn {
		// A signed-in visitor's page is theirs: no search engine or link preview reads it.
		data.NoIndex, data.Private = true, true
	}
	data.SuggestScript, data.SuggestURL = v.base+stylePath+s.pages.scriptName, v.root+suggestPath
	data.R = requestTextFor(v.locale())
	if v.site.RequestForm {
		data.RequestURL, data.RequestsURL = v.root+requestFormPath, v.root+requestsPath
	}
	v.brand.fill(&data, v)
	if v.additions.Link != "" {
		data.AskLink, data.AskLabel = v.base+v.additions.Link, v.additions.LinkLabel
		if v.text.AskAI != "" {
			data.AskLabel = v.text.AskAI
		}
		// The chat answers in the page's language, from its translations (?lang).
		if v.lang != "" {
			separator := "?"
			if strings.Contains(data.AskLink, "?") {
				separator = "&"
			}
			data.AskLink += separator + url.Values{"lang": {v.lang}}.Encode()
		}
	}
	return data
}

// node is a collection in the tree; total counts the published articles in it and below it.
type node struct {
	domain.PublicKBCollection
	parent   *node
	children []*node
	total    int
}

type tree struct {
	byID  map[string]*node
	roots []*node
}

func buildTree(collections []domain.PublicKBCollection) tree {
	t := tree{byID: make(map[string]*node, len(collections))}
	for _, collection := range collections {
		t.byID[collection.ID] = &node{PublicKBCollection: collection}
	}
	for _, collection := range collections {
		current := t.byID[collection.ID]
		if parent, ok := t.byID[collection.ParentID]; ok {
			current.parent = parent
			parent.children = append(parent.children, current)
		} else {
			t.roots = append(t.roots, current)
		}
	}
	var count func(*node) int
	count = func(n *node) int {
		n.total = n.Published
		for _, child := range n.children {
			n.total += count(child)
		}
		return n.total
	}
	for _, root := range t.roots {
		count(root)
	}
	return t
}

// shownIn names the languages with a published article in or below the collections nodes ("" is
// the primary language).
func shownIn(nodes []*node) map[string]bool {
	shown := map[string]bool{}
	var walk func(*node)
	walk = func(n *node) {
		for lang, count := range n.PublishedIn {
			if count > 0 {
				shown[lang] = true
			}
		}
		for _, child := range n.children {
			walk(child)
		}
	}
	for _, n := range nodes {
		walk(n)
	}
	return shown
}

// visible keeps the collections with a published article in or below them; the others, and their
// names, stay private.
func visible(nodes []*node) []*node {
	shown := make([]*node, 0, len(nodes))
	for _, n := range nodes {
		if n.total > 0 {
			shown = append(shown, n)
		}
	}
	return shown
}

// find follows a path of slugs from the top; it returns nil unless every collection on it is visible.
func (t tree) find(slugs []string) *node {
	level := t.roots
	var found *node
	for _, slug := range slugs {
		found = nil
		for _, candidate := range visible(level) {
			if candidate.Slug == slug {
				found = candidate
				break
			}
		}
		if found == nil {
			return nil
		}
		level = found.children
	}
	return found
}

func (v view) collectionURL(n *node) string {
	return v.root + n.path()
}

// path is the collection's path below the help center's address.
func (n *node) path() string {
	var slugs []string
	for current := n; current != nil; current = current.parent {
		slugs = append([]string{current.Slug}, slugs...)
	}
	return CollectionPath(slugs)
}

// PublicCollectionPaths gives every collection with a published article in or below it its path
// below the help center's address (CollectionPath); the others have none, as on the pages.
func PublicCollectionPaths(collections []domain.PublicKBCollection) map[string]string {
	t := buildTree(collections)
	paths := make(map[string]string, len(t.byID))
	for id, n := range t.byID {
		if n.total > 0 {
			paths[id] = n.path()
		}
	}
	return paths
}

func (v view) crumbs(n *node) []link {
	var trail []link
	for current := n; current != nil; current = current.parent {
		trail = append([]link{{Name: current.Name, URL: v.collectionURL(current)}}, trail...)
	}
	return append([]link{{Name: v.text.Home, URL: v.home}}, trail...)
}

func (v view) articleLinks(articles []domain.PublicKBArticle, current int64) []articleLink {
	links := make([]articleLink, 0, len(articles))
	for _, article := range articles {
		links = append(links, articleLink{Title: article.Title, URL: v.root + ArticlePath(article.Number, article.Slug), Current: article.Number == current,
			Badge: v.badge(article)})
	}
	return links
}

// badge is the mark of an article only signed-in customers see, "" for any other.
func (v view) badge(article domain.PublicKBArticle) string {
	if !article.SignedIn {
		return ""
	}
	return signedInTextFor(v.locale()).Badge
}

func (v view) card(n *node, articles []articleLink) collectionCard {
	card := collectionCard{Name: n.Name, Description: n.Description, URL: v.collectionURL(n), Count: n.total, Articles: articles}
	for _, child := range visible(n.children) {
		card.Children = append(card.Children, chip{Name: child.Name, URL: v.collectionURL(child), Count: child.total, CountLabel: v.count(child.total)})
	}
	card.More = n.total > len(articles)
	card.CountLabel = v.count(n.total)
	card.MoreLabel = fmt.Sprintf(v.text.Open, n.Name)
	if card.More {
		card.MoreLabel = fmt.Sprintf(v.text.AllN, card.CountLabel)
	}
	card.SectionsLabel = fmt.Sprintf(v.text.SectionsOf, n.Name)
	return card
}

// count says how many articles in the page's language.
func (v view) count(n int) string {
	if n == 1 {
		return v.text.ArticleOne
	}
	return fmt.Sprintf(v.text.ArticlesN, n)
}

func (s *Site) loadTree(ctx context.Context, v view) (tree, error) {
	collections, err := s.config.Store.HelpCenterCollectionsIn(ctx, v.site.WorkspaceID, v.site.HelpCenterID, v.lang)
	if err != nil {
		return tree{}, err
	}
	return buildTree(collections), nil
}

func (s *Site) home(response http.ResponseWriter, request *http.Request, v view) {
	if fresh(response, request, v.etag) {
		return
	}
	data, err := s.homePage(request.Context(), v)
	if err != nil {
		s.writeError(response, err)
		return
	}
	s.writePage(response, request, v, http.StatusOK, s.pages.render("home", data))
	s.viewed(request, v, pageview.Home, data, "", "")
}

// homePage is what the home page shows: the top collections with their first articles.
func (s *Site) homePage(ctx context.Context, v view) (page, error) {
	t, err := s.loadTree(ctx, v)
	if err != nil {
		return page{}, err
	}
	var articles []domain.PublicKBArticle
	if roots := visible(t.roots); len(roots) > 0 {
		ids := make([]string, len(roots))
		for index, root := range roots {
			ids[index] = root.ID
		}
		if articles, err = s.config.Store.HelpCenterArticlesIn(ctx, v.site.WorkspaceID, v.site.HelpCenterID, v.lang, ids, 0, homeArticles); err != nil {
			return page{}, err
		}
	}
	return s.homeOf(v, t, articles), nil
}

// homeOf is the home page of the tree t, with articles the first ones of its top collections.
func (s *Site) homeOf(v view, t tree, articles []domain.PublicKBArticle) page {
	byCollection := map[string][]articleLink{}
	for _, article := range articles {
		byCollection[article.CollectionID] = append(byCollection[article.CollectionID], v.articleLinks([]domain.PublicKBArticle{article}, 0)...)
	}
	data := s.page(v, "", nil)
	data.HeroSearch, data.Canonical, data.Tab = true, v.homeURL(), tabHome
	data.StructuredData = []template.JS{v.breadcrumbs(nil, link{Name: v.text.Home, URL: v.home})}
	counts := v.site.Theme.ShowArticleCounts
	for _, root := range visible(t.roots) {
		card := v.card(root, byCollection[root.ID])
		if counts {
			// Every card ends with View all N, even when it lists all of them, as a Freshdesk portal's do.
			card.ShowCount, card.MoreLabel = true, fmt.Sprintf(v.text.ViewAllN, root.total)
			for index := range card.Children {
				card.Children[index].ShowCount = true
			}
		}
		data.Collections = append(data.Collections, card)
	}
	// The home of every language with something published in it; the primary one always.
	paths := pagePaths{"": ""}
	for lang := range shownIn(t.roots) {
		paths[lang] = ""
	}
	v.languages(&data, paths, true)
	// A language shown before anything is published in it says so, and leads to the primary language.
	if v.lang != "" && len(data.Collections) == 0 {
		// Nothing of its own for search engines either (it is not in hreflang or the sitemap).
		data.NoIndex = true
		primary := v.in("")
		data.PrimaryHome = strings.TrimSuffix(primary.home, "/") + "/?" + url.Values{"lang": {v.site.Locale}}.Encode()
		data.PrimaryName, data.PrimaryLang = languageName(v.site.Locale), v.site.Locale
	}
	return data
}

func (s *Site) collection(response http.ResponseWriter, request *http.Request, v view, path string) {
	pageNumber := 1
	if raw := request.URL.Query().Get("page"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > domain.MaxKBArticles {
			s.writeSiteNotFound(response, v)
			return
		}
		pageNumber = parsed
	}
	// One address per collection page: its slugs without empty parts, and no query but a page past the first.
	var slugs []string
	for _, part := range strings.Split(path, "/") {
		if part != "" {
			slugs = append(slugs, part)
		}
	}
	query := request.URL.Query()
	if canonical := v.root + CollectionPath(slugs); request.URL.EscapedPath() != canonical || len(query) > 1 ||
		len(query) == 1 && !query.Has("page") || pageNumber == 1 && query.Has("page") {
		if pageNumber > 1 {
			canonical += "?page=" + strconv.Itoa(pageNumber)
		}
		moveTo(response, request, canonical)
		return
	}
	if fresh(response, request, v.etag) {
		return
	}
	t, err := s.loadTree(request.Context(), v)
	if err != nil {
		s.writeError(response, err)
		return
	}
	if len(slugs) == 0 && pageNumber == 1 {
		s.solutions(response, request, v, t)
		return
	}
	current := t.find(slugs)
	if len(slugs) > domain.MaxKBDepth || current == nil {
		s.writeMissingPage(response, request, v)
		return
	}
	pages := max(1, (current.Published+collectionPageSize-1)/collectionPageSize)
	if pageNumber > pages {
		s.writeMissingPage(response, request, v)
		return
	}
	articles, err := s.config.Store.HelpCenterArticlesIn(request.Context(), v.site.WorkspaceID, v.site.HelpCenterID, v.lang, []string{current.ID}, (pageNumber-1)*collectionPageSize, collectionPageSize)
	if err != nil {
		s.writeError(response, err)
		return
	}
	crumbs := v.crumbs(current)
	data := s.page(v, current.Name, crumbs[:len(crumbs)-1])
	data.Tab = tabSolutions
	data.StructuredData = []template.JS{v.breadcrumbs(crumbs[:len(crumbs)-1], crumbs[len(crumbs)-1])}
	data.Heading, data.Description = current.Name, current.Description
	data.Canonical = v.rootAddress + strings.TrimPrefix(v.collectionURL(current), v.root)
	paths := pagePaths{}
	for lang := range shownIn([]*node{current}) {
		paths[lang] = current.path()
	}
	v.languages(&data, paths, pageNumber == 1)
	if pageNumber > 1 {
		data.Canonical += "?page=" + strconv.Itoa(pageNumber)
	}
	// Each section lists its first articles, as the home page's topics do, so a collection that only
	// holds sections still reaches an article in one click.
	children := visible(current.children)
	byChild := map[string][]articleLink{}
	if len(children) > 0 {
		ids := make([]string, len(children))
		for index, child := range children {
			ids[index] = child.ID
		}
		previews, err := s.config.Store.HelpCenterArticlesIn(request.Context(), v.site.WorkspaceID, v.site.HelpCenterID, v.lang, ids, 0, homeArticles)
		if err != nil {
			s.writeError(response, err)
			return
		}
		for _, article := range previews {
			byChild[article.CollectionID] = append(byChild[article.CollectionID], v.articleLinks([]domain.PublicKBArticle{article}, 0)...)
		}
	}
	for _, child := range children {
		data.Children = append(data.Children, v.card(child, byChild[child.ID]))
	}
	data.Articles = v.articleLinks(articles, 0)
	data.PageNumber, data.Pages = pageNumber, pages
	data.PageLabel = fmt.Sprintf(v.text.PageOf, pageNumber, pages)
	here := v.collectionURL(current)
	if pageNumber > 1 {
		data.Previous = here
		if pageNumber > 2 {
			data.Previous += "?page=" + strconv.Itoa(pageNumber-1)
		}
	}
	if pageNumber < pages {
		data.Next = here + "?page=" + strconv.Itoa(pageNumber+1)
	}
	s.writePage(response, request, v, http.StatusOK, s.pages.render("collection", data))
	s.viewed(request, v, pageview.Collection, data, "", "")
}

func (s *Site) article(response http.ResponseWriter, request *http.Request, v view, address string) {
	address, asPrint := strings.CutSuffix(address, printSuffix)
	asMarkdown := false
	if !asPrint {
		address, asMarkdown = strings.CutSuffix(address, markdownSuffix)
	}
	suffix := ""
	switch {
	case asMarkdown:
		suffix = markdownSuffix
	case asPrint:
		suffix = printSuffix
	}
	match := articleAddress.FindStringSubmatch(address)
	if match == nil {
		s.writeMissingPage(response, request, v)
		return
	}
	number, err := strconv.ParseInt(match[1], 10, 64)
	if err != nil {
		s.writeMissingPage(response, request, v)
		return
	}
	// A query names no other article: the address without it is the canonical one, checked below.
	votes, err := s.config.Store.KBArticleVotesVersion(request.Context(), v.site.WorkspaceID, v.site.HelpCenterID, number)
	if err != nil {
		s.writeError(response, err)
		return
	}
	if request.URL.RawQuery == "" && fresh(response, request, v.articleTag(votes)) {
		return
	}
	article, err := s.config.Store.HelpCenterArticleIn(request.Context(), v.site.WorkspaceID, v.site.HelpCenterID, number, v.lang)
	if errors.Is(err, domain.ErrKBArticleNotFound) && v.lang != "" {
		// Not published in this language (yet): the article in the primary language, at its own address
		// in one step. 302, since a translation may come; none in the primary language is a 404 here.
		primary, err := s.config.Store.HelpCenterArticleIn(request.Context(), v.site.WorkspaceID, v.site.HelpCenterID, number, "")
		if errors.Is(err, domain.ErrKBArticleNotFound) {
			s.writeMissingPage(response, request, v)
			return
		}
		if err != nil {
			s.writeError(response, err)
			return
		}
		response.Header().Set("Cache-Control", "no-store")
		http.Redirect(response, request, v.base+ArticlePath(number, primary.Slug)+suffix, http.StatusFound)
		return
	}
	if errors.Is(err, domain.ErrKBArticleNotFound) {
		s.writeMissingPage(response, request, v)
		return
	}
	if err != nil {
		s.writeError(response, err)
		return
	}
	// The number finds the article; any other slug, an old one included, or a query moves to the
	// current address. ?voted= after a vote is the one query kept: it shows the box's next step.
	voted := ""
	if !asMarkdown && !asPrint {
		voted = voteState(request)
	}
	if value := request.URL.Query().Get(searchParam); value != "" && voted == "" && !asMarkdown && !asPrint {
		// Opened from a search: counted, then the canonical address. 302, since the address is not moved.
		s.openedFromSearch(request, v, value, article.ID)
		response.Header().Set("Cache-Control", "no-store")
		http.Redirect(response, request, v.root+ArticlePath(article.Number, article.Slug), http.StatusFound)
		return
	}
	if value := request.URL.Query().Get(suggestParam); value != "" && voted == "" && !asMarkdown && !asPrint {
		// Opened from the search box's list: counted, then the canonical address, as from a result.
		s.openedFromSuggestion(request, v, value, article.ID)
		response.Header().Set("Cache-Control", "no-store")
		http.Redirect(response, request, v.root+ArticlePath(article.Number, article.Slug), http.StatusFound)
		return
	}
	if match[2] != article.Slug || request.URL.RawQuery != "" && voted == "" {
		kept := ""
		if voted != "" {
			kept = "?voted=" + voted
		}
		moveTo(response, request, v.root+ArticlePath(article.Number, article.Slug)+suffix+kept)
		return
	}
	if asMarkdown {
		s.articleMarkdown(response, request, v, article)
		return
	}
	if asPrint {
		s.articlePrint(response, request, v, article)
		return
	}
	data, plain, err := s.articlePage(request.Context(), v, article)
	if err != nil {
		s.writeError(response, err)
		return
	}
	if voted != "" {
		data.Votes.State = voted
	}
	if plain || voted != "" {
		// The next visit may get the rendered page under the same ETag; a page after a vote is one
		// reader's.
		response.Header().Del("ETag")
		response.Header().Set("Cache-Control", "no-store")
	}
	s.writePage(response, request, v, http.StatusOK, s.pages.render("article", data))
	s.viewed(request, v, pageview.Article, data, article.ID, "")
}

// articlePage is what an article's page shows. plain is true when it shows the text as written because
// rendering took too long.
func (s *Site) articlePage(ctx context.Context, v view, article domain.PublicKBArticle) (data page, plain bool, err error) {
	t, err := s.loadTree(ctx, v)
	if err != nil {
		return page{}, false, err
	}
	neighbours, err := s.config.Store.HelpCenterArticlesIn(ctx, v.site.WorkspaceID, v.site.HelpCenterID, v.lang, []string{article.CollectionID}, 0, articleNeighbours)
	if err != nil {
		return page{}, false, err
	}
	key := relatedKey{workspaceID: v.site.WorkspaceID, helpCenterID: v.site.HelpCenterID, version: v.site.ContentVersion, lang: v.lang, number: article.Number, signedIn: v.signedIn}
	related, ok := s.related.get(key)
	if !ok {
		if related, err = s.config.Store.HelpCenterRelatedArticlesIn(ctx, v.site.WorkspaceID, v.site.HelpCenterID, v.lang, article.Number, relatedArticles); err != nil {
			return page{}, false, err
		}
		s.related.keep(key, related)
	}
	data, plain = s.articleOf(v, t, article, neighbours)
	data.Related = v.articleLinks(related, article.Number)
	return data, plain, nil
}

// articleOf is the page of article in the tree t, beside neighbours, the first articles of its
// collection. plain is true when it shows the text as written because rendering took too long.
func (s *Site) articleOf(v view, t tree, article domain.PublicKBArticle, neighbours []domain.PublicKBArticle) (data page, plain bool) {
	rendered := s.renders.article(v.site.WorkspaceID, article.Number, v.base, textKey(v.locale()), article.BodyMD, article.Videos...)
	collection := t.byID[article.CollectionID]
	data = s.page(v, article.Title, v.crumbs(collection))
	data.Heading, data.Body, data.Tab = article.Title, rendered.body, tabSolutions
	if article.ShowContents {
		data.Contents = rendered.contents
	}
	data.Description, data.Canonical = rendered.description, v.rootAddress+ArticlePath(article.Number, article.Slug)
	if !article.SignedIn {
		data.Markdown = data.Canonical + markdownSuffix
	}
	if data.Badge = v.badge(article); data.Badge != "" {
		data.AudienceNote = signedInTextFor(v.locale()).Only
	}
	data.PrintURL, data.Print = v.root+ArticlePath(article.Number, article.Slug)+printSuffix, printTextFor(v.locale())
	// The article's own search title and description replace the defaults.
	if article.SEOTitle != "" {
		data.Title = article.SEOTitle
	}
	if article.SEODescription != "" {
		data.Description = article.SEODescription
	}
	data.StructuredData = []template.JS{
		v.breadcrumbs(data.Crumbs, link{Name: article.Title, URL: v.root + ArticlePath(article.Number, article.Slug)}),
		v.articleData(article, data.Canonical, data.Description)}
	if len(rendered.faq) > 0 {
		data.StructuredData = append(data.StructuredData, faqData(rendered.faq))
	}
	updated := article.UpdatedAt
	data.Updated, data.UpdatedISO = updated.Format(v.text.DateFormat), updated.Format(time.RFC3339)
	data.RailLabel = v.text.RelatedArticles
	if collection != nil {
		data.CollectionName, data.Collection = collection.Name, v.collectionURL(collection)
		data.RailLabel = fmt.Sprintf(v.text.InCollection, collection.Name)
	}
	data.Neighbours = v.articleLinks(neighbours, article.Number)
	data.Votes = voteBoxOf(v, article)
	data.StillHelp = stillHelpOf(data, article.Number, article.Title, data.Canonical, v.locale())
	if len(article.Attachments) > 0 {
		data.Files = v.fileLinks(article.Attachments)
	}
	data.Tags = article.Tags
	data.ByAuthor = v.byAuthor(article)
	paths := pagePaths{}
	for lang, slug := range article.Alternates {
		paths[lang] = ArticlePath(article.Number, slug)
	}
	v.languages(&data, paths, true)
	if a := v.additions; a.ArticleBox && a.ArticleScript != "" {
		data.ExtraStyle, data.Script, data.ChatBox, data.BoxConfig = v.base+a.ArticleStyle, v.base+a.ArticleScript, true, a.BoxConfig
		data.ChatText = ChatWordsJSON(v.locale())
		data.ArticleNumber, data.ArticleTitle = article.Number, article.Title
	}
	return data, rendered.plain
}

// searchWords are the words of a request's q: valid UTF-8, without NUL (Postgres refuses both in text,
// and neither can be part of a word), spaces folded, at most maxSearchChars.
func searchWords(request *http.Request) string {
	query := strings.ReplaceAll(strings.ToValidUTF8(request.URL.Query().Get("q"), ""), "\x00", "")
	query = strings.Join(strings.Fields(query), " ")
	if utf8.RuneCountInString(query) > maxSearchChars {
		query = string([]rune(query)[:maxSearchChars])
	}
	return query
}

func (s *Site) search(response http.ResponseWriter, request *http.Request, v view) {
	query := searchWords(request)
	// A kept search is a new row each time: its page is never answered 304 from an ETag.
	logged := s.logsSearch(request, query)
	if !logged && fresh(response, request, v.etag) {
		return
	}
	title := v.text.Search
	if query != "" {
		title = fmt.Sprintf(v.text.SearchFor, query)
	}
	data := s.page(v, title, []link{{Name: v.text.Home, URL: v.home}})
	data.StructuredData = []template.JS{v.breadcrumbs(data.Crumbs, link{Name: v.text.Search, URL: v.root + "/search"})}
	// Result pages are for visitors, not for search engines.
	data.Query, data.Searched, data.HeroSearch, data.NoIndex = query, query != "", true, true
	search := "/search"
	if query != "" {
		search += "?" + url.Values{"q": {query}}.Encode()
	}
	paths := pagePaths{"": search}
	for _, lang := range v.site.Languages {
		paths[lang] = search
	}
	v.languages(&data, paths, false)
	if query != "" {
		articles, err := s.config.Store.SearchHelpCenterIn(request.Context(), v.site.WorkspaceID, v.site.HelpCenterID, v.lang, query, searchResults)
		if err != nil {
			s.writeError(response, err)
			return
		}
		var t tree
		if len(articles) > 0 {
			if t, err = s.loadTree(request.Context(), v); err != nil {
				s.writeError(response, err)
				return
			}
		}
		opened := ""
		if logged {
			opened = s.logSearch(request, v, query, len(articles))
			response.Header().Set("Cache-Control", loggedSearchCache)
		}
		for _, article := range articles {
			result := searchResult{Title: markWords(article.Title, query, true), URL: v.root + ArticlePath(article.Number, article.Slug) + opened,
				Excerpt: markWords(excerpt(article.Excerpt, excerptChars), query, false), Badge: v.badge(article)}
			if collection := t.byID[article.CollectionID]; collection != nil {
				result.Collection = collection.Name
			}
			data.Results = append(data.Results, result)
		}
		switch len(data.Results) {
		case 0:
			data.ResultsLabel = fmt.Sprintf(v.text.NoResults, query)
			data.SearchContact = searchContactOf(data, query, v.locale(), v.root, opened)
		case 1:
			data.ResultsLabel = fmt.Sprintf(v.text.ResultOne, 1, query)
		default:
			data.ResultsLabel = fmt.Sprintf(v.text.ResultsN, len(data.Results), query)
		}
	}
	s.writePage(response, request, v, http.StatusOK, s.pages.render("search", data))
	s.viewed(request, v, pageview.Search, data, "", query)
}
