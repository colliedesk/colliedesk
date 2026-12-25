package helpcenter

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/database"
)

// Articles kept for signed-in customers (#343, docs/internals/help-center.md "Signed-in customers"): a
// visitor signed in to My requests on this help center reads them too, on every page a person reads.
// The help center decides it before any ETag: a visitor with no session cookie of this help center costs
// nothing more and gets the very same answer as before. A signed-in visitor's answers are theirs alone:
// never kept by a cache (private, no-store), never answered 304 from a version a cache may hold, never
// indexed. sitemap.xml, robots.txt, llms.txt, the .md copies and structured data never read as a
// signed-in visitor.

// signedInPage reports whether the page at sub, below the help center's root (after the language), is
// one a signed-in visitor reads with the articles kept for them: every page but the files for bots.
func signedInPage(sub string) bool {
	switch {
	case sub == "/robots.txt", sub == "/sitemap.xml", sub == "/llms.txt", strings.HasSuffix(sub, markdownSuffix),
		strings.HasPrefix(sub, stylePath), sub == requestsPath, strings.HasPrefix(sub, requestsPath+"/"):
		return false
	}
	return true
}

// signedInVisitor reports whether the request carries a session of My requests that lets its visitor
// read what is kept for signed-in customers: the help center takes requests, the session is a live one
// of this help center, and its address is still a customer's (store.HelpCenterSignedInVisitor).
func (s *Site) signedInVisitor(request *http.Request, v view) (bool, error) {
	if !v.site.RequestForm {
		return false, nil
	}
	for _, token := range s.requestSessions(request, v) {
		found, err := s.config.Store.HelpCenterSignedInVisitor(request.Context(), v.site.WorkspaceID, v.site.HelpCenterID, token)
		if err != nil || found {
			return found, err
		}
	}
	return false, nil
}

// signedInContext is the request's context, marked database.WithSignedInVisitor when its visitor is
// signed in (signedInVisitor): for a request page (no-store already, not in signedInPage) that reads
// articles, such as the suggestions of Submit a request, so they follow what the visitor may read.
func (s *Site) signedInContext(request *http.Request, v view) (context.Context, error) {
	signedIn, err := s.signedInVisitor(request, v)
	if err != nil || !signedIn {
		return request.Context(), err
	}
	return database.WithSignedInVisitor(request.Context()), nil
}

// asSignedIn is the request and response of a signed-in visitor: its context reads the articles kept
// for them (database.WithSignedInVisitor), it asks for no stored version (a 304 would show what a cache
// holds), and every answer is private, never stored and never indexed.
func asSignedIn(response http.ResponseWriter, request *http.Request) (http.ResponseWriter, *http.Request) {
	request = request.Clone(database.WithSignedInVisitor(request.Context()))
	for _, name := range []string{"If-None-Match", "If-Modified-Since", "If-Match", "If-Unmodified-Since", "If-Range"} {
		request.Header.Del(name)
	}
	return &privateResponse{ResponseWriter: response}, request
}

// privateResponse sends every answer of a signed-in visitor with Cache-Control: private, no-store, no
// ETag and X-Robots-Tag: noindex, whatever the page set before.
type privateResponse struct {
	http.ResponseWriter
	wrote bool
}

func (p *privateResponse) WriteHeader(status int) {
	if !p.wrote {
		p.wrote = true
		header := p.Header()
		header.Del("ETag")
		header.Del("Last-Modified")
		header.Set("Cache-Control", "private, no-store")
		header.Set("X-Robots-Tag", "noindex")
	}
	p.ResponseWriter.WriteHeader(status)
}

func (p *privateResponse) Write(body []byte) (int, error) {
	if !p.wrote {
		p.WriteHeader(http.StatusOK)
	}
	return p.ResponseWriter.Write(body)
}

// Unwrap lets http.ResponseController reach the connection.
func (p *privateResponse) Unwrap() http.ResponseWriter { return p.ResponseWriter }

// maxReturnPath bounds where a sign-in link leads back to, as the database does.
const maxReturnPath = 500

// returnPathShape is a path below a help center's root: it starts with one slash, holds only the
// characters of a path, and no query or fragment.
var returnPathShape = regexp.MustCompile(`^/[A-Za-z0-9._~!$&'()*+,;=:@%/-]*$`)

// returnPath is the page a missing page's sign-in box was on, below the help center's base, when it is
// one a sign-in link may lead back to: an article or a collection (/a/, /c/, after a language the help
// center shows) or an old helpdesk address (ParseLegacyPath); "" otherwise. Escapes are read before the
// check, so no "." or ".." segment and no "//" reaches the browser; a path of another help center
// (/<handle>/...), of another site or of a request page leads to My requests instead.
func returnPath(v view, value string) string {
	value = strings.TrimSpace(value)
	if v.base != "" {
		rest, ok := strings.CutPrefix(value, v.base)
		if !ok || rest != "" && !strings.HasPrefix(rest, "/") {
			return ""
		}
		value = rest
	}
	if len(value) > maxReturnPath || !returnPathShape.MatchString(value) {
		return ""
	}
	plain, err := url.PathUnescape(value)
	if err != nil || strings.Contains(plain, "//") || strings.ContainsAny(plain, "\\?#") {
		return ""
	}
	for _, segment := range strings.Split(plain, "/") {
		if segment == "." || segment == ".." {
			return ""
		}
	}
	if _, ok := ParseLegacyPath(plain); ok {
		return value
	}
	page := plain
	if lang, rest, found := strings.Cut(strings.TrimPrefix(plain, "/"), "/"); found {
		if _, shown := v.language(lang); shown {
			page = "/" + rest
		}
	}
	if (strings.HasPrefix(page, "/a/") || strings.HasPrefix(page, "/c/")) && signedInPage(page) {
		return value
	}
	return ""
}

// signInBox is the sign-in box of a missing page: shown while the help center takes requests to a
// visitor who did not sign in, on every missing article, collection and old helpdesk address alike, so
// it tells nobody whether something is kept there.
type signInBox struct {
	Action, ReturnPath string
	Title, Text        string
	// Value and Error: the address refused and why.
	Value, Error string
}

// signInBoxOf is the box of a missing page at path (the request's path), or nil when it has none.
func (s *Site) signInBoxOf(v view, path string) *signInBox {
	if !v.site.RequestForm || v.signedIn {
		return nil
	}
	words := signedInTextFor(v.locale())
	return &signInBox{Action: v.root + requestsPath, ReturnPath: path, Title: words.Title, Text: words.Text}
}

// writeMissingPage is writeSiteNotFound for an article, a collection or an old helpdesk address: the
// same 404, with the sign-in box (signInBoxOf).
func (s *Site) writeMissingPage(response http.ResponseWriter, request *http.Request, v view) {
	s.writeNotFoundPage(response, v, s.signInBoxOf(v, request.URL.EscapedPath()), http.StatusNotFound)
}
