// Package helpcenter serves the public help center of every workspace: plain HTML rendered on the
// server from the published knowledge base articles, with no script but the search box's own. A self-hosted server answers on
// <origin>/help/<slug>; a server with a help center domain answers on <slug>.<domain>/help, whose root
// leads to the workspace's desk, and redirects the path there. docs/internals/help-center.md records the decisions.
package helpcenter

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/kbhtml"
	"github.com/colliedesk/colliedesk/server/internal/pageview"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

const (
	// pathPrefix is where a server without a help center domain serves each help center.
	pathPrefix = "/help/"
	// stylePath holds the style sheet below every help center and below /help/. "_" is never a slug.
	stylePath = "/_/"
	// blankIconName, below stylePath, is the tab icon of a help center with no favicon of its own
	// (blankIcon). A browser that is named no icon takes /favicon.ico of the address, which on the app's own
	// address is the product's logo; img-src 'self' refuses a data: address, so it is the server's own.
	blankIconName = "blank-icon.png"
	// collectionPageSize is how many articles a collection page lists.
	collectionPageSize = 50
	// homeArticles is how many articles of each collection the home page lists.
	homeArticles = 6
	// articleNeighbours is how many articles of its collection an article page lists beside it.
	articleNeighbours = 40
	// relatedArticles is how many articles close to it an article page lists below its text.
	relatedArticles = 5
	// searchResults is how many matches a search shows; maxSearchChars bounds the query.
	searchResults  = 25
	maxSearchChars = 200
	excerptChars   = 220
	// descriptionChars bounds an article page's meta description.
	descriptionChars = 160
)

// contentSecurityPolicy lets a page load its own style sheet, heading font, images and media, and frame the video
// players of kbhtml's allowlist, and nothing else; no script of the page may run, and no other site
// may frame it. A help center on the app's own origin therefore cannot reach a signed-in person's
// session.
var contentSecurityPolicy = "default-src 'none'; img-src 'self'; style-src 'self'; font-src 'self'; frame-src " + strings.Join(kbhtml.FrameSources(), " ") +
	"; media-src 'self'; script-src 'none'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

// ScriptPolicy is contentSecurityPolicy for a page that runs one script of the help center's own
// (a channel type's, such as the chat): that script by its full address and nothing else, calls to the
// help center's own origin, Trusted Types so the script cannot write HTML, and the pages allowed to frame
// it (frameAncestors, 'none' when empty).
func ScriptPolicy(script, frameAncestors string) string {
	if frameAncestors == "" {
		frameAncestors = "'none'"
	}
	return "default-src 'none'; img-src 'self'; style-src 'self'; font-src 'self'; frame-src " + strings.Join(kbhtml.FrameSources(), " ") +
		"; media-src 'self'; script-src " + script + "; connect-src 'self'; require-trusted-types-for 'script'; form-action 'self'; frame-ancestors " +
		frameAncestors + "; base-uri 'none'"
}

// SearchPolicy is contentSecurityPolicy for a page with a search box, which runs the help center's
// own search script (and the chat's on an article that has it): exactly those scripts by their full
// address, hash-pinned in the search script's name, calls to the help center's own origin, Trusted
// Types so the script cannot write HTML, and nothing else of the page's policy changes.
func SearchPolicy(scripts ...string) string {
	return ScriptPolicy(strings.Join(scripts, " "), "")
}

// BlankIconPath is blankIcon below /help/, for the pages the app renders: a page that names no home screen
// icon gets /apple-touch-icon.png of the address, the product's logo, when saved to an iPhone's home screen.
const BlankIconPath = pathPrefix + "_/" + blankIconName

// blankIcon is a transparent 1x1 PNG.
var blankIcon = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89" +
	"\x00\x00\x00\x0bIDATx\xdac`\x00\x02\x00\x00\x05\x00\x01\xe9\xfa\xdc\xd8\x00\x00\x00\x00IEND\xaeB`\x82")

// slugShape is the shape the workspaces table enforces; anything else cannot be a workspace.
var slugShape = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// articleAddress is <number> or <number>-<slug>.
var articleAddress = regexp.MustCompile(`^([1-9][0-9]{0,17})(?:-(.*))?$`)

// Config is what the help center needs from the server.
type Config struct {
	Store   *store.Store
	Objects attachments.Storage
	// Origin is APP_ORIGIN; Domain is HELP_CENTER_DOMAIN, empty for path addresses only.
	Origin, Domain string
	// Version is the server build; a new build changes every page's ETag.
	Version string
	// Allow reports whether the client of request may load one more page (or run one more search),
	// and how long to wait when not. Nil allows everything.
	Allow func(request *http.Request, search bool) (bool, time.Duration)
	// Now is the clock the search box's links expire by; nil is the system clock.
	Now func() time.Time
	// AllowSuggest reports whether the client of request may ask for one more list of suggestions, and
	// how long to wait when not: a limit of its own (a key typed is a request), charged besides the pages'.
	// Nil allows everything.
	AllowSuggest func(request *http.Request) (bool, time.Duration)
	// AllowVote reports whether the client of request may post one more vote, and how long to wait
	// when not. Nil allows everything.
	AllowVote func(request *http.Request) (bool, time.Duration)
	// VoteKey keys the hash of the address a vote keeps (votes.go).
	VoteKey []byte
	// SearchKey signs the search a result link carries (search-log.go); without it no search is kept.
	SearchKey []byte
	// AllowLookup reports whether the client of request may make the server look up one more host
	// name it does not know (a privileged query), and how long to wait when not. Nil allows everything.
	AllowLookup func(request *http.Request) (bool, time.Duration)
	// Client names the address a request comes from (behind trusted proxies), for the bound on videos
	// sent at once; nil uses the connection's address.
	Client func(request *http.Request) string
	// ChannelRoutes are the channel types' routes below every open help center (channels.HelpCenterRoute).
	ChannelRoutes []ChannelRoute
	// Additions says what the channel types add to the help center's pages now (an Ask AI link, an
	// article's chat box); nil adds nothing.
	Additions func(ctx context.Context, at channels.HelpCenter) (channels.HelpCenterAdditions, error)
	// PageViews receives an event for each page a reader is served (pageview.IsReader); nil sends none.
	PageViews pageview.Consumer
	// Team reports whether request comes from a team member previewing the help center, whose views
	// are not counted; nil means nobody does.
	Team func(request *http.Request) bool
	// AllowRequest reports whether the client of request may post one more time to the request pages (a
	// request, a sign-in link, a confirmation), and how long to wait when not. Nil allows everything.
	AllowRequest func(request *http.Request) (bool, time.Duration)
	// AllowAvoided reports whether the client of request may press "This answered my question" once more,
	// and how long to wait when not. Nil allows everything.
	AllowAvoided func(request *http.Request) (bool, time.Duration)
	// ReceiveRequest runs a request its visitor confirmed through its channel's pipeline and returns the
	// conversation it opened ("" when the channel's rules held or dropped it); nil confirms nothing.
	ReceiveRequest func(ctx context.Context, channel channels.Channel, request store.HelpCenterRequestConfirmation) (string, error)
}

// ChannelRoute is a channel type's help center route with the handler the API built for it.
type ChannelRoute struct {
	Method, Path string
	Handler      channels.HelpCenterHandler
}

// Site serves every workspace's help center.
type Site struct {
	config     Config
	originHost string
	pages      pages
	// renders renders article pages, at most once per text (render.go).
	renders *renders
	// related keeps the related articles of article pages per knowledge base version (related-lists.go).
	related *relatedLists
	// notFound and notFoundOnHost are the 404 page of an address that is no open help center.
	notFound, notFoundOnHost []byte
	// videos bounds the videos being sent at once (streams.go).
	videos *streams
	// hosts finds the workspaces of custom domains (custom-host.go).
	hosts *customHosts
	// routes matches the channel types' routes on the path below a help center's root.
	routes *http.ServeMux
}

// New builds the help center from its configuration. It panics when a template is broken, which the
// tests catch.
func New(config Config) *Site {
	config.Origin = strings.TrimRight(config.Origin, "/")
	config.Domain = strings.ToLower(strings.TrimSpace(config.Domain))
	site := &Site{config: config, pages: parsePages(), renders: defaultRenders(), related: newRelatedLists(relatedListsKept), videos: newStreams(), hosts: newCustomHosts(time.Now), routes: http.NewServeMux()}
	for _, route := range config.ChannelRoutes {
		handler := route.Handler
		// Two types claiming one route is a programming error: the mux panics.
		site.routes.HandleFunc(route.Method+" "+route.Path, func(response http.ResponseWriter, request *http.Request) {
			handler(response, request, request.Context().Value(helpCenterKey{}).(channels.HelpCenter))
		})
	}
	if parsed, err := url.Parse(config.Origin); err == nil {
		site.originHost = strings.ToLower(parsed.Hostname())
	}
	site.notFound = site.pages.render("missing", page{Lang: "en", T: uiTexts["en"], Title: "Page not found", Style: pathPrefix + strings.TrimPrefix(stylePath, "/") + site.pages.styleName,
		Favicon: pathPrefix + strings.TrimPrefix(stylePath, "/") + blankIconName})
	site.notFoundOnHost = site.pages.render("missing", page{Lang: "en", T: uiTexts["en"], Title: "Page not found", Style: stylePath + site.pages.styleName, Favicon: stylePath + blankIconName})
	return site
}

// Wrap answers help center requests and passes the others to next (the app, the API and MCP). next
// is reached on APP_ORIGIN's host, on loopback and IP address hosts (health checks, the reverse
// proxy's certificate question), and on a workspace's own host name below the help center domain:
// on the first ones the paths under /help/ are the help center and every other path goes on; a
// workspace's host serves its help center under /help and runs its desk on every other path, marked
// with the workspace (serveWorkspaceHost). Every other host name belongs to the help center: a claim's
// CNAME target or an active custom domain serve it, whatever the path, and
// any other name, such as a custom domain just removed, gets the help center's 404. So the app, its
// sign-in and its session never answer on a name the server does not own. Requests to APP_ORIGIN's
// host and below HELP_CENTER_DOMAIN never look a custom domain up.
func (s *Site) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		host := requestHost(request.Host)
		if slug, ok := hostSlug(host, s.config.Domain, s.originHost); ok {
			s.serveWorkspaceHost(response, request, slug, next)
			return
		}
		if _, ok := claimOfHost(host, s.config.Domain); ok {
			s.serveHost(response, request, host, true)
			return
		}
		if !s.appHost(host) {
			if candidate, ok := s.customHostCandidate(host); ok {
				s.serveHost(response, request, candidate, false)
				return
			}
			s.writeNotFound(response, true)
			return
		}
		if request.URL.Path == strings.TrimSuffix(pathPrefix, "/") {
			s.writeNotFound(response, false)
			return
		}
		if rest, ok := strings.CutPrefix(request.URL.Path, pathPrefix); ok {
			slug, sub, _ := strings.Cut(rest, "/")
			s.serve(response, request, address{slug: slug, base: pathPrefix + slug, sub: "/" + sub})
			return
		}
		next.ServeHTTP(response, request)
	})
}

// appHost reports whether the app answers on a request's host name (requestHost): APP_ORIGIN's host,
// localhost, or an IP address.
func (s *Site) appHost(host string) bool {
	return host == s.originHost || host == "localhost" || net.ParseIP(strings.Trim(host, "[]")) != nil
}

// serveHost answers a request on a host name that belongs to a workspace's help center through the
// lookup (custom-host.go): an active custom domain, or a claim's CNAME target (claim), which moves to
// the help center's address. A name that belongs to none is the help center's 404.
func (s *Site) serveHost(response http.ResponseWriter, request *http.Request, host string, claim bool) {
	workspaceID, helpCenterID, found, wait, err := s.helpCenterOfHost(request, host)
	switch {
	case err != nil:
		s.writeError(response, err)
	case wait > 0:
		s.writeBusy(response, wait, "")
	case !found:
		s.writeNotFound(response, true)
	default:
		s.serve(response, request, address{workspaceID: workspaceID, helpCenterID: helpCenterID, host: host, claim: claim, sub: request.URL.Path})
	}
}

// requestHost is a request's host name in lower case, without port or trailing dot.
func requestHost(host string) string {
	host = strings.ToLower(host)
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	return strings.TrimSuffix(host, ".")
}

// address is where a request reached a help center: a slug (on the workspace's host name, workspaceHost,
// or below /help/), or the workspace, help center and host name of an active custom domain or of a
// claim's CNAME target (claim). base is the path prefix the help center's own links start with ("" on a custom
// domain, /help on a workspace's host name) and sub the path below it; atRoot marks a file of the
// workspace's host name served outside base (robots.txt).
type address struct {
	slug                            string
	workspaceID, helpCenterID, host string
	claim                           bool
	workspaceHost, atRoot           bool
	base, sub                       string
}

// movedTo is where an old address of a help center with an active custom domain moves: the same path
// (as the request escaped it) and query below the custom domain. Only the stored domain and the path
// are used, never a host name the request names, so it cannot point anywhere else.
func (s *Site) movedTo(request *http.Request, at address, site domain.HelpCenterSite) string {
	sub := request.URL.EscapedPath()
	if at.base != "" {
		rest, ok := strings.CutPrefix(sub, at.base)
		if !ok || rest != "" && rest[0] != '/' {
			rest = (&url.URL{Path: at.sub}).EscapedPath()
		}
		sub = rest
	}
	target := s.siteAddress(site)
	switch {
	// An address with a path (/help on a workspace's host name) is its home page without a slash.
	case (sub == "/" || sub == "") && strings.Count(target, "/") > 2:
		sub = ""
	case sub == "":
		sub = "/"
	}
	target += sub
	if request.URL.RawQuery != "" {
		target += "?" + request.URL.RawQuery
	}
	return target
}

// serve answers one request to the help center at address at.
func (s *Site) serve(response http.ResponseWriter, request *http.Request, at address) {
	slug, base, sub := at.slug, at.base, at.sub
	route := s.channelRoute(request, sub)
	// inner is the path below the root of the help center the request is for: another one of the
	// workspace is below /<handle>.
	inner := sub
	if _, rest, ok := handlePath(sub); ok {
		inner = rest
	}
	// The forms the help center's own pages post: a vote on an article, and the request pages'.
	vote := request.Method == http.MethodPost && votePath.MatchString(inner)
	requestPost := request.Method == http.MethodPost && requestPostPath.MatchString(inner)
	routed := route != nil || inner != sub && s.channelRoute(request, inner) != nil
	if !routed && !vote && !requestPost && request.Method != http.MethodGet && request.Method != http.MethodHead {
		notAllowed(response)
		return
	}
	if inner == stylePath+s.pages.styleName || base == pathPrefix+"_" && sub == "/"+s.pages.styleName {
		s.writeStyle(response, request, s.pages.style)
		return
	}
	// The fonts sit next to site.css, which names them relative to itself.
	fontName, belowStyle := strings.CutPrefix(inner, stylePath)
	if !belowStyle && base == pathPrefix+"_" {
		fontName, belowStyle = strings.TrimPrefix(sub, "/"), true
	}
	if font, ok := s.pages.fonts[fontName]; ok && belowStyle {
		s.writeAsset(response, request, "font/woff2", font)
		return
	}
	if inner == stylePath+s.pages.scriptName || base == pathPrefix+"_" && sub == "/"+s.pages.scriptName {
		s.writeScript(response, request, s.pages.script)
		return
	}
	if inner == stylePath+blankIconName || base == pathPrefix+"_" && sub == "/"+blankIconName {
		s.writeBlankIcon(response, request)
		return
	}
	if at.host == "" && !slugShape.MatchString(slug) {
		s.writeNotFound(response, base == "")
		return
	}
	if s.config.Allow != nil {
		// A vote is charged to its own limiter once its origin passes (votes.go).
		if allowed, wait := s.config.Allow(request, sub == "/search"); !allowed {
			s.writeBusy(response, wait, base)
			return
		}
	}
	if s.config.AllowSuggest != nil && isSuggestPath(sub) {
		if allowed, wait := s.config.AllowSuggest(request); !allowed {
			s.writeBusy(response, wait, base)
			return
		}
	}
	ctx := request.Context()
	var site domain.HelpCenterSite
	var open bool
	var err error
	if at.host != "" {
		site, open, err = s.config.Store.OpenHelpCenterAt(ctx, at.workspaceID, at.helpCenterID)
	} else {
		site, open, err = s.config.Store.OpenHelpCenter(ctx, slug)
	}
	if err != nil {
		s.writeError(response, err)
		return
	}
	switch {
	// A claim's CNAME target is only where the custom domain's DNS points: a visitor who opens it
	// moves to the help center's address, the custom domain once it is active.
	case at.claim && open:
		s.redirect(response, request, s.movedTo(request, at, site), base == "")
		return
	// A custom domain removed or replaced in another process may still be remembered here; the
	// workspace's own row decides.
	case at.host != "" && (at.claim || !open || site.CustomHost != at.host):
		s.writeNotFound(response, true)
		return
	// An open help center with an active custom domain serves only there; its other addresses move.
	case at.host == "" && open && site.CustomHost != "":
		s.redirect(response, request, s.movedTo(request, at, site), base == "")
		return
	// A server with a help center domain serves each help center on its own host; the path address
	// moves there, whether or not the workspace exists, so the redirect tells nothing about it.
	case !at.workspaceHost && base != "" && s.config.Domain != "" && email.ValidateHostedSlug(slug) == nil:
		s.redirect(response, request, s.movedTo(request, at, domain.HelpCenterSite{Slug: slug}), base == "")
		return
	// Unknown, off and locked are one answer, and none of them ever reaches the ETag.
	case !open:
		s.writeNotFound(response, base == "")
		return
	}
	// Another help center of the workspace is served below /<handle> of the primary's addresses until
	// its own custom domain is active; then it moves there. A first segment that names no open help
	// center is the primary's path, so it gets the primary's own answer (its 404 page).
	if handle, rest, ok := handlePath(sub); ok && site.Primary {
		other, otherOpen, err := s.config.Store.OpenHelpCenterHandle(ctx, site.WorkspaceID, handle)
		if err != nil {
			s.writeError(response, err)
			return
		}
		if otherOpen {
			onHost := base == ""
			site, base, sub = other, base+"/"+handle, rest
			at.base, at.sub = base, sub
			if site.CustomHost != "" {
				s.redirect(response, request, s.movedTo(request, at, site), onHost)
				return
			}
		}
	}
	// On its custom domain the help center says whose it is, for the custom domain check (CheckAddress).
	if at.host != "" {
		response.Header().Set(MarkerHeader, Marker(at.workspaceID, at.host))
	}
	view := s.newView(site, base, channels.HelpCenterAdditions{})
	reached := s.helpCenterAt(view, base)
	// Another help center's channel routes are below its /<handle>.
	route = s.channelRoute(request, sub)
	if route == nil && !vote && !requestPost && request.Method != http.MethodGet && request.Method != http.MethodHead {
		s.writeNotFound(response, base == "")
		return
	}
	if route != nil {
		route.ServeHTTP(response, request.WithContext(context.WithValue(request.Context(), helpCenterKey{}, reached)))
		return
	}
	pageSub := sub
	if _, rest, _, ok := view.splitLanguage(sub); ok && languagePage(rest) {
		pageSub = rest
	}
	if !vote && s.markTeam(response, request, at, view, pageSub) {
		return
	}
	if s.config.Additions != nil && !vote && (pageSub == "/" || pageSub == "" || pageSub == "/search" || strings.HasPrefix(pageSub, "/c/") || strings.HasPrefix(pageSub, "/a/")) {
		additions, err := s.config.Additions(ctx, reached)
		if err != nil {
			s.writeError(response, err)
			return
		}
		if additions.Version != "" {
			view = s.newView(site, base, additions)
		}
	}
	// A language customers see has the help center's pages below /<locale>; /<primary locale>/... is
	// the page without it. The segment counts only when it names one of them, so every path the help
	// center had before keeps its meaning.
	if lang, rest, segment, ok := view.splitLanguage(sub); ok && languagePage(rest) {
		if segment != lang {
			moveTo(response, request, base+"/"+lang+rest+query(request))
			return
		}
		view, sub = view.in(lang), rest
		if sub == "" {
			sub = "/"
		}
	} else if _, rest, segment, _ := view.splitLanguage(sub); len(view.site.Languages) > 0 && strings.EqualFold(segment, view.site.Locale) && rest != "" && languagePage(rest) {
		moveTo(response, request, base+rest+query(request))
		return
	} else if _, rest, segment, _ := view.splitLanguage(sub); len(view.site.Languages) > 0 && strings.EqualFold(segment, view.site.Locale) && rest == "" {
		moveTo(response, request, view.home+query(request))
		return
	}
	if sub == requestsPath || strings.HasPrefix(sub, requestsPath+"/") {
		s.requests(response, request, at, view, strings.TrimPrefix(sub, requestsPath))
		return
	}
	if requestPost {
		// requestPostPath lets in /<segment>/requests...; only a language customers see takes the post.
		notAllowed(response)
		return
	}
	if signedInPage(sub) && request.Header.Get("Cookie") != "" {
		signedIn, err := s.signedInVisitor(request, view)
		if err != nil {
			s.writeError(response, err)
			return
		}
		if signedIn {
			view.signedIn = true
			response, request = asSignedIn(response, request)
		}
	}
	if vote {
		// votePath lets in /<segment>/a/...; only an article of a language customers see takes the vote.
		if article, ok := strings.CutPrefix(sub, "/a/"); ok {
			s.vote(response, request, view, strings.TrimSuffix(article, votePathSuffix))
			return
		}
		notAllowed(response)
		return
	}
	switch {
	case sub == "/" || sub == "":
		keep := false
		if view.lang == "" && len(view.site.Languages) > 0 {
			response.Header().Add("Vary", "Accept-Language")
			chosen := request.URL.Query()
			keep = len(chosen) == 1 && strings.EqualFold(chosen.Get("lang"), view.site.Locale)
			if request.URL.RawQuery == "" {
				if lang := view.homeLanguage(request); lang != "" {
					response.Header().Set("Cache-Control", "no-store")
					http.Redirect(response, request, view.in(lang).home, http.StatusFound)
					return
				}
			}
		}
		// One address for the home page: no trailing slash below /help/ (or after the language), no query.
		if request.URL.RawQuery != "" && !keep || view.root != "" && request.URL.Path != view.root {
			moveTo(response, request, view.home)
			return
		}
		s.home(response, request, view)
	case sub == "/search":
		s.search(response, request, view)
	case sub == suggestPath:
		s.suggest(response, request, view)
	case sub == searchContactPath:
		s.searchContactClick(response, request, view)
	case strings.HasPrefix(sub, "/c/"):
		s.collection(response, request, view, strings.TrimPrefix(sub, "/c/"))
	case strings.HasPrefix(sub, "/a/"):
		s.article(response, request, view, strings.TrimPrefix(sub, "/a/"))
	case strings.HasPrefix(sub, "/images/"):
		s.image(response, request, view, strings.TrimPrefix(sub, "/images/"))
	case strings.HasPrefix(sub, "/media/"):
		s.video(response, request, view, strings.TrimPrefix(sub, "/media/"))
	case strings.HasPrefix(sub, filesPath):
		s.file(response, request, view, strings.TrimPrefix(sub, filesPath))
	case strings.HasPrefix(sub, stylePath):
		s.brandAsset(response, request, view, strings.TrimPrefix(sub, stylePath))
	case sub == "/robots.txt" && (base == "" || at.atRoot):
		s.robots(response, request, view)
	case sub == "/sitemap.xml":
		s.sitemap(response, request, view)
	case sub == "/llms.txt":
		s.llms(response, request, view)
	default:
		if old, ok := ParseLegacyPath(sub); ok {
			s.legacy(response, request, view, old)
			return
		}
		s.writeSiteNotFound(response, view)
	}
}

// notAllowed answers a write the help center does not take.
func notAllowed(response http.ResponseWriter) {
	response.Header().Set("Allow", "GET, HEAD")
	securityHeaders(response.Header())
	response.Header().Set("Cache-Control", "no-store")
	http.Error(response, "Method not allowed", http.StatusMethodNotAllowed)
}

// query is the request's query with its "?", or "".
func query(request *http.Request) string {
	if request.URL.RawQuery == "" {
		return ""
	}
	return "?" + request.URL.RawQuery
}

// helpCenterKey holds the channels.HelpCenter of a request to a channel type's route.
type helpCenterKey struct{}

// channelRoute is the channel types' route that answers a request at sub, the path below the help
// center's root, or nil. The built-in pages never move: a type cannot claim one of their paths.
func (s *Site) channelRoute(request *http.Request, sub string) http.Handler {
	if sub == "" || sub == "/" || sub == "/search" || sub == suggestPath || sub == searchContactPath || sub == "/robots.txt" || sub == requestsPath ||
		strings.HasPrefix(sub, requestsPath+"/") {
		return nil
	}
	for _, prefix := range []string{"/c/", "/a/", "/images/", "/media/", filesPath, stylePath} {
		if strings.HasPrefix(sub, prefix) {
			return nil
		}
	}
	probe := request.Clone(request.Context())
	probe.URL.Path, probe.URL.RawPath = sub, ""
	if _, pattern := s.routes.Handler(probe); pattern == "" {
		return nil
	}
	// The mux serves the probe's path, so the route reads its wildcards (PathValue).
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		routed := request.Clone(request.Context())
		routed.URL.Path, routed.URL.RawPath = sub, ""
		s.routes.ServeHTTP(response, routed)
	})
}

// redirect moves a request to target with a 301, which a browser follows with a GET. A write to a
// channel type's route (a chat's question) is never turned into a GET: on an address that moves it
// gets the 404 of a help center that is not there, and the page it came from posts to the help
// center's current address.
func (s *Site) redirect(response http.ResponseWriter, request *http.Request, target string, onHost bool) {
	if request.Method != http.MethodGet && request.Method != http.MethodHead {
		s.writeNotFound(response, onHost)
		return
	}
	response.Header().Set("Cache-Control", "no-store")
	http.Redirect(response, request, target, http.StatusMovedPermanently)
}

// view is one help center as its pages show it, in one language. base and address are the help
// center's own (its assets live there, in every language); root and rootAddress are where the pages of
// the view's language are: base itself for the primary language, base/<locale> for another.
type view struct {
	site domain.HelpCenterSite
	base string
	home string
	etag string
	// address is the help center's public address, for canonical links.
	address string
	brand   brand
	// additions are what the channel types add to its pages now.
	additions channels.HelpCenterAdditions
	// lang is the language of the pages, "" for the primary one (site.Locale).
	lang              string
	root, rootAddress string
	text              uiText
	// tabsRow: the pages show a tab label the admin wrote (page.TabsRow).
	tabsRow bool
	// tag is the part of the ETag every language shares.
	tag string
	// signedIn: the visitor signed in to My requests and reads the articles kept for signed-in customers
	// (signed-in.go); the request's context says so to the store.
	signedIn bool
}

// locale is the language tag of the view's pages.
func (v view) locale() string {
	if v.lang == "" {
		return v.site.Locale
	}
	return v.lang
}

// in is the view of the same help center in language lang ("" the primary one).
func (v view) in(lang string) view {
	v.lang, v.root, v.rootAddress = lang, v.base, v.address
	if lang != "" {
		v.root, v.rootAddress = v.base+"/"+lang, v.address+"/"+lang
	}
	v.home = v.root
	if v.home == "" {
		v.home = "/"
	}
	v.text = textFor(v.locale())
	// The header's labels are written in the primary language, so its pages alone show them; every
	// other language keeps its translation.
	v.tabsRow = false
	if lang == "" {
		v.tabsRow = v.site.Theme.HomeLabel != nil || v.site.Theme.SolutionsLabel != nil
		if label := v.site.Theme.HomeLabel; label != nil {
			v.text.Home = *label
		}
		if label := v.site.Theme.SolutionsLabel; label != nil {
			v.text.Solutions = *label
		}
	}
	// The admin's header links show in every language and share the tab row; so do the request pages'
	// two tabs, which do not fit beside the search on a phone.
	v.tabsRow = v.tabsRow || len(v.site.Theme.HeaderLinks) > 0 || v.site.RequestForm
	sum := sha256.Sum256([]byte(v.tag + "\x00" + lang))
	v.etag = `"` + hex.EncodeToString(sum[:12]) + `"`
	return v
}

// language finds the shown language a path segment names, ignoring case: the language as the help
// center lists it, and whether it is one.
func (v view) language(segment string) (string, bool) {
	for _, lang := range v.site.Languages {
		if strings.EqualFold(lang, segment) {
			return lang, true
		}
	}
	return "", false
}

// helpCenterAt is the help center as a channel type's route sees it.
func (s *Site) helpCenterAt(v view, base string) channels.HelpCenter {
	data := s.page(v, "", nil)
	look := channels.HelpCenterLook{Lang: data.Lang, SiteTitle: data.SiteTitle, Home: data.Home, SearchURL: data.SearchURL, Style: data.Style,
		BrandStyle: data.BrandStyle, Favicon: data.Favicon, LightOnly: data.LightOnly, NoIndex: data.NoIndex}
	if data.Logo != nil {
		look.LogoURL, look.LogoAlt, look.LogoWidth, look.LogoHeight = data.Logo.URL, data.Logo.Alt, data.Logo.Width, data.Logo.Height
	}
	if colorsSet(v.site.Theme.Colors) {
		palette := domain.ThemeBrandPalette(v.site.Theme.Colors)
		look.Accent, look.AccentInk = palette.Accent.Hex(), palette.AccentInk.Hex()
	}
	site := v.site
	return channels.HelpCenter{WorkspaceID: site.WorkspaceID, Slug: site.Slug, Name: site.Name, HelpCenterID: site.HelpCenterID, Primary: site.Primary, Trial: site.Trial, Address: v.address, Base: base,
		NotFound: func(response http.ResponseWriter) { s.writeNotFound(response, base == "") }, Look: look, Languages: site.Languages}
}

func (s *Site) newView(site domain.HelpCenterSite, base string, additions channels.HelpCenterAdditions) view {
	home := base
	if home == "" {
		home = "/"
	}
	// Everything a page shows besides the knowledge base itself: which help center of the workspace it
	// is, the build (its templates and the chat's words count too, for a build whose version stays
	// "dev"), the trial (noindex), the title, language and name the header uses, the address and the
	// brand. The brand counts what is shown, not only the
	// saved theme: a logo moved to the trash changes no content version.
	brand := newBrand(site)
	address := s.siteAddress(site)
	sum := sha256.Sum256([]byte(strings.Join([]string{site.Slug, site.HelpCenterID, strconv.FormatInt(site.ContentVersion, 10), strconv.FormatBool(site.Trial),
		site.Title, site.Locale, site.Name, base, address, s.config.Version, s.pages.fingerprint, chatVersion, brand.key, additions.Version, strings.Join(site.Languages, ","),
		strconv.FormatBool(site.ShowAuthor)}, "\x00")))
	v := view{site: site, base: base, home: home, address: address, brand: brand, additions: additions, tag: hex.EncodeToString(sum[:12])}
	return v.in("")
}

func (v view) title() string {
	if v.site.Title != "" {
		return v.site.Title
	}
	return v.site.Name
}

// fresh answers 304 and reports true when the client already holds this version of the page.
func fresh(response http.ResponseWriter, request *http.Request, etag string) bool {
	header := response.Header()
	header.Set("ETag", etag)
	header.Set("Cache-Control", "public, max-age=0, must-revalidate")
	for _, candidate := range strings.Split(request.Header.Get("If-None-Match"), ",") {
		candidate = strings.TrimPrefix(strings.TrimSpace(candidate), "W/")
		if candidate == etag || candidate == "*" {
			response.WriteHeader(http.StatusNotModified)
			return true
		}
	}
	return false
}

func securityHeaders(header http.Header) {
	header.Set("Content-Security-Policy", contentSecurityPolicy)
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("X-Frame-Options", "DENY")
	header.Set("Referrer-Policy", "strict-origin-when-cross-origin")
}

// writePage sends a rendered page with its cache and robots headers.
func (s *Site) writePage(response http.ResponseWriter, request *http.Request, v view, status int, body []byte) {
	header := response.Header()
	securityHeaders(header)
	// A page runs the scripts its own markup names and no other: the chat's on an article that has its
	// box, the search box's on a page that has one. Each is allowed by its full address.
	var scripts []string
	if v.additions.ArticleScript != "" && v.additions.ArticleBox && bytes.Contains(body, []byte(`<script src="`+v.base+v.additions.ArticleScript)) {
		script, _, _ := strings.Cut(v.additions.ArticleScript, "?")
		scripts = append(scripts, v.address+script)
	}
	if bytes.Contains(body, []byte(`<script src="`+v.base+stylePath+s.pages.scriptName+`"`)) {
		scripts = append(scripts, v.address+stylePath+s.pages.scriptName)
	}
	if len(scripts) > 0 {
		header.Set("Content-Security-Policy", SearchPolicy(scripts...))
	}
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Content-Length", strconv.Itoa(len(body)))
	if v.site.Trial {
		header.Set("X-Robots-Tag", "noindex")
	}
	if status != http.StatusOK {
		header.Del("ETag")
		header.Set("Cache-Control", "no-store")
	}
	response.WriteHeader(status)
	if request.Method != http.MethodHead {
		_, _ = response.Write(body)
	}
}

// writeNotFound is the one answer for a help center that does not exist, is off or is locked, and
// for a malformed address: the same status, headers and bytes (one copy for help center hosts, one
// for paths, which differ only in where the style sheet is).
func (s *Site) writeNotFound(response http.ResponseWriter, onHost bool) {
	body := s.notFound
	if onHost {
		body = s.notFoundOnHost
	}
	header := response.Header()
	securityHeaders(header)
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Content-Length", strconv.Itoa(len(body)))
	header.Set("Cache-Control", "no-store")
	header.Set("X-Robots-Tag", "noindex")
	response.WriteHeader(http.StatusNotFound)
	_, _ = response.Write(body)
}

func (s *Site) writeSiteNotFound(response http.ResponseWriter, v view) {
	s.writeNotFoundPage(response, v, nil, http.StatusNotFound)
}

// writeNotFoundPage is the help center's 404 page, with signIn, the sign-in box of a page kept for
// signed-in customers, when it has one.
func (s *Site) writeNotFoundPage(response http.ResponseWriter, v view, signIn *signInBox, status int) {
	missing := s.page(v, "Page not found", nil)
	missing.SuggestScript, missing.SuggestURL = "", ""
	missing.SignIn = signIn
	body := s.pages.render("missing", missing)
	header := response.Header()
	header.Del("ETag")
	securityHeaders(header)
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	header.Set("X-Robots-Tag", "noindex")
	response.WriteHeader(status)
	_, _ = response.Write(body)
}

func (s *Site) writeBusy(response http.ResponseWriter, wait time.Duration, base string) {
	body := s.pages.render("busy", page{Lang: "en", T: uiTexts["en"], Title: "Too many requests", Style: base + stylePath + s.pages.styleName,
		Favicon: base + stylePath + blankIconName})
	header := response.Header()
	securityHeaders(header)
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	header.Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
	response.WriteHeader(http.StatusTooManyRequests)
	_, _ = response.Write(body)
}

func (s *Site) writeError(response http.ResponseWriter, err error) {
	if !errors.Is(err, context.Canceled) {
		log.Printf("help center: %v", err)
	}
	header := response.Header()
	header.Del("ETag")
	securityHeaders(header)
	header.Set("Cache-Control", "no-store")
	http.Error(response, "Something went wrong. Try again in a moment.", http.StatusInternalServerError)
}

// writeStyle sends a style sheet: site.css or a brand sheet.
func (s *Site) writeStyle(response http.ResponseWriter, request *http.Request, style []byte) {
	s.writeAsset(response, request, "text/css; charset=utf-8", style)
}

// writeAsset sends a style sheet or a font whose name holds its hash.
func (s *Site) writeAsset(response http.ResponseWriter, request *http.Request, contentType string, body []byte) {
	header := response.Header()
	header.Set("Content-Type", contentType)
	header.Set("X-Content-Type-Options", "nosniff")
	// The name holds the content's hash, so it never changes under the same address.
	header.Set("Cache-Control", "public, max-age=31536000, immutable")
	header.Set("Content-Length", strconv.Itoa(len(body)))
	response.WriteHeader(http.StatusOK)
	if request.Method != http.MethodHead {
		_, _ = response.Write(body)
	}
}

// writeBlankIcon sends blankIcon. A day in caches, as its address does not name its content.
func (s *Site) writeBlankIcon(response http.ResponseWriter, request *http.Request) {
	header := response.Header()
	header.Set("Content-Type", "image/png")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Cache-Control", "public, max-age=86400")
	header.Set("Content-Length", strconv.Itoa(len(blankIcon)))
	response.WriteHeader(http.StatusOK)
	if request.Method != http.MethodHead {
		_, _ = response.Write(blankIcon)
	}
}

// writeScript sends the search box's script. Its name holds the content's hash, so it never changes
// under the same address.
func (s *Site) writeScript(response http.ResponseWriter, request *http.Request, script []byte) {
	header := response.Header()
	header.Set("Content-Type", "text/javascript; charset=utf-8")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Cache-Control", "public, max-age=31536000, immutable")
	header.Set("Content-Length", strconv.Itoa(len(script)))
	response.WriteHeader(http.StatusOK)
	if request.Method != http.MethodHead {
		_, _ = response.Write(script)
	}
}

// video plays a library video that a published article shows (<id>), with ranges, or its poster
// (<id>/poster/<version>), by the rule of image. A poster's address holds the end of its content
// address, so an older version is a 404, never another picture a cache would keep.
func (s *Site) video(response http.ResponseWriter, request *http.Request, v view, address string) {
	site := v.site
	id, version, poster := strings.Cut(address, "/poster/")
	if s.config.Objects == nil || strings.Contains(id, "/") {
		s.writeSiteNotFound(response, v)
		return
	}
	video, err := s.config.Store.HelpCenterVideo(request.Context(), site.WorkspaceID, site.HelpCenterID, id)
	if errors.Is(err, domain.ErrKBMediaNotFound) || err == nil && !strings.HasPrefix(video.StorageKey, site.WorkspaceID+"/") {
		s.writeSiteNotFound(response, v)
		return
	}
	if err != nil {
		s.writeError(response, err)
		return
	}
	served := attachments.Served{Key: video.StorageKey, ContentType: video.ContentType, Size: video.Size, ETag: video.SHA256,
		Cache: "public, max-age=31536000, immutable"}
	if poster {
		if video.PosterKey == "" || !strings.HasPrefix(video.PosterKey, site.WorkspaceID+"/") || len(version) != 8 || !strings.HasSuffix(video.PosterKey, version) {
			s.writeSiteNotFound(response, v)
			return
		}
		served = attachments.Served{Key: video.PosterKey, ContentType: video.PosterContentType, ETag: video.PosterKey[strings.LastIndex(video.PosterKey, "/")+1:],
			Cache: "public, max-age=31536000, immutable"}
	}
	if !poster {
		client := s.client(request)
		if !s.videos.enter(client) {
			securityHeaders(response.Header())
			response.Header().Set("Cache-Control", "no-store")
			response.Header().Set("Retry-After", "5")
			http.Error(response, "Too many videos are playing; try again in a moment.", http.StatusServiceUnavailable)
			return
		}
		defer s.videos.leave(client)
	}
	if !attachments.Serve(response, request, s.config.Objects, served) {
		s.writeSiteNotFound(response, v)
	}
}

func (s *Site) client(request *http.Request) string {
	if s.config.Client != nil {
		return s.config.Client(request)
	}
	host, _, err := net.SplitHostPort(request.RemoteAddr)
	if err != nil {
		return request.RemoteAddr
	}
	return host
}

// image streams an image that a published article shows. It never changes under its id, so any cache
// may keep it; an image no published article shows any more is the help center's 404.
func (s *Site) image(response http.ResponseWriter, request *http.Request, v view, id string) {
	site := v.site
	if s.config.Objects == nil {
		s.writeSiteNotFound(response, v)
		return
	}
	image, err := s.config.Store.HelpCenterImage(request.Context(), site.WorkspaceID, site.HelpCenterID, id)
	// Storage keys start with the owning workspace id; a row pointing at another workspace's bytes is never served.
	if errors.Is(err, domain.ErrKBImageNotFound) || err == nil && !strings.HasPrefix(image.StorageKey, site.WorkspaceID+"/") {
		s.writeSiteNotFound(response, v)
		return
	}
	if err != nil {
		s.writeError(response, err)
		return
	}
	s.streamImage(response, request, v, image)
}
