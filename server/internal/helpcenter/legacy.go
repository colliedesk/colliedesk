package helpcenter

import (
	"context"
	"errors"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// Old Freshdesk help center addresses (/support/...) keep working on every address of a help center:
// an item the import brought over moves to its new page, anything else to the search or the home
// page, never to a bare 404. docs/internals/help-center.md, "Old Freshdesk addresses".

// LegacyKind is what an old Freshdesk help center path points at.
type LegacyKind int

const (
	// LegacyOther is any other page of the old portal (sign-in, a malformed item): home, 302.
	LegacyOther LegacyKind = iota
	// LegacyHome is /support, /support/home and /support/solutions: home, 301.
	LegacyHome
	// LegacyCategory, LegacyFolder and LegacyArticle name a Freshdesk knowledge base item by id.
	LegacyCategory
	LegacyFolder
	LegacyArticle
	// LegacySearch is the old portal's search; its term goes to the help center search.
	LegacySearch
	// LegacyNewRequest is the old portal's ticket form (/support/tickets/new): the Submit a request
	// page while the help center takes requests, else home, 302.
	LegacyNewRequest
	// LegacyRequests is the old portal's ticket list or one ticket (/support/tickets[/<id>]): My
	// requests while the help center takes requests, else home, 302.
	LegacyRequests
)

// LegacyAddress is an old Freshdesk help center path, read.
type LegacyAddress struct {
	Kind LegacyKind
	// ID is the Freshdesk id of the category, folder or article.
	ID string
	// Words are the words of the item's slug ("7201-reset-password" gives "reset password"): the
	// search a visitor gets when the id leads to no public page.
	Words string
}

// Entity is the import ledger entity the address names an item of, or "" for the other kinds.
func (a LegacyAddress) Entity() string {
	switch a.Kind {
	case LegacyCategory:
		return "kb_category"
	case LegacyFolder:
		return "kb_folder"
	case LegacyArticle:
		return "kb_article"
	}
	return ""
}

// legacyLanguage is the language prefix of a multilingual Freshdesk portal (/de/, /pt-BR/), in any case.
var legacyLanguage = regexp.MustCompile(`^(?i:[a-z]{2,3}(?:-[a-z0-9]{2,8})?)$`)

// legacyTicket is a Freshdesk ticket number.
var legacyTicket = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)

// legacyItem is <id> or <id>-<slug>; Freshdesk ids never start with 0.
var legacyItem = regexp.MustCompile(`^([1-9][0-9]{0,18})(?:-(.*))?$`)

// ParseLegacyPath reads a request path (decoded, below the help center's address) as an old Freshdesk
// help center address. It reports false for any path outside /support (after an optional language).
// The fixed words of the path match in any case (/Support/Solutions/...); the slug keeps its own.
func ParseLegacyPath(path string) (LegacyAddress, bool) {
	segments := strings.Split(strings.TrimPrefix(path, "/"), "/")
	is := func(index int, word string) bool {
		return index < len(segments) && strings.EqualFold(segments[index], word)
	}
	if is(1, "support") && legacyLanguage.MatchString(segments[0]) {
		segments = segments[1:]
	}
	if !is(0, "support") {
		return LegacyAddress{}, false
	}
	segments = segments[1:]
	if len(segments) > 0 && segments[len(segments)-1] == "" {
		segments = segments[:len(segments)-1]
	}
	switch {
	case len(segments) == 0, len(segments) == 1 && (is(0, "home") || is(0, "solutions")):
		return LegacyAddress{Kind: LegacyHome}, true
	case is(0, "search"):
		return LegacyAddress{Kind: LegacySearch}, true
	case is(0, "tickets") && len(segments) == 1:
		return LegacyAddress{Kind: LegacyRequests}, true
	case is(0, "tickets") && len(segments) == 2 && is(1, "new"):
		return LegacyAddress{Kind: LegacyNewRequest}, true
	case is(0, "tickets") && len(segments) == 2 && legacyTicket.MatchString(segments[1]):
		return LegacyAddress{Kind: LegacyRequests}, true
	case !is(0, "solutions"):
	case len(segments) == 2:
		return legacyItemAddress(LegacyCategory, segments[1]), true
	case len(segments) == 3 && is(1, "folders"):
		return legacyItemAddress(LegacyFolder, segments[2]), true
	case len(segments) == 3 && is(1, "articles"):
		return legacyItemAddress(LegacyArticle, segments[2]), true
	}
	return LegacyAddress{Kind: LegacyOther}, true
}

func legacyItemAddress(kind LegacyKind, segment string) LegacyAddress {
	match := legacyItem.FindStringSubmatch(segment)
	if match == nil {
		return LegacyAddress{Kind: LegacyOther}
	}
	return LegacyAddress{Kind: kind, ID: match[1], Words: legacyWords(match[2])}
}

// legacyWords turns a slug into search words: letters and digits only, at most maxSearchChars.
func legacyWords(slug string) string {
	words := strings.Join(strings.FieldsFunc(slug, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
	if runes := []rune(words); len(runes) > maxSearchChars {
		words = strings.TrimSpace(string(runes[:maxSearchChars]))
	}
	return words
}

// legacy answers an old Freshdesk address of an open help center. Every target is built from the
// help center's own address (SiteURL), never from the request's host or path, so no old address can
// send a visitor anywhere else. A redirect is never cached: an item published later takes over.
func (s *Site) legacy(response http.ResponseWriter, request *http.Request, v view, old LegacyAddress) {
	target, status, err := s.legacyTarget(request.Context(), v, old, request.URL.Query().Get("term"))
	if err != nil {
		s.writeError(response, err)
		return
	}
	// The old address of an article or a collection kept for signed-in customers, for a visitor who did
	// not sign in: the missing page with its sign-in box, whose link leads back to this address.
	if status == http.StatusNotFound {
		s.writeMissingPage(response, request, v)
		return
	}
	// A signed-in visitor may be led to a page kept for signed-in customers: never a permanent move.
	if v.signedIn && status == http.StatusMovedPermanently {
		status = http.StatusFound
	}
	response.Header().Set("Cache-Control", "no-store")
	http.Redirect(response, request, target, status)
}

// legacyTarget is where an old address goes and with which status: 301 to a page that is public now,
// 302 to the search with the old address's words (or home without words) otherwise.
func (s *Site) legacyTarget(ctx context.Context, v view, old LegacyAddress, term string) (string, int, error) {
	switch old.Kind {
	case LegacyHome:
		return v.rootAddress, http.StatusMovedPermanently, nil
	case LegacySearch:
		return v.searchAddress(term), http.StatusFound, nil
	// The old ticket form and ticket list lead to the request pages while the help center takes
	// requests (a ticket's own number means nothing here: My requests lists them), home otherwise.
	case LegacyNewRequest, LegacyRequests:
		switch {
		case !v.site.RequestForm:
			return v.rootAddress, http.StatusFound, nil
		case old.Kind == LegacyNewRequest:
			return v.rootAddress + requestFormPath, http.StatusFound, nil
		}
		return v.rootAddress + requestsPath, http.StatusFound, nil
	case LegacyOther:
		return v.rootAddress, http.StatusFound, nil
	}
	found, err := s.config.Store.HelpCenterLegacyTarget(ctx, v.site.WorkspaceID, v.site.HelpCenterID, old.Entity(), old.ID)
	if err != nil {
		return "", 0, err
	}
	switch {
	// An old address in a language (/fr/support/...) whose page is published and shown in it goes to
	// that language's page, else to the primary language's, as it always did.
	case found.Number > 0 && v.lang != "":
		translated, err := s.config.Store.HelpCenterArticleIn(ctx, v.site.WorkspaceID, v.site.HelpCenterID, found.Number, v.lang)
		if err == nil {
			return v.rootAddress + ArticlePath(found.Number, translated.Slug), http.StatusMovedPermanently, nil
		}
		if !errors.Is(err, domain.ErrKBArticleNotFound) {
			return "", 0, err
		}
		return v.address + ArticlePath(found.Number, found.Slug), http.StatusMovedPermanently, nil
	case found.Number > 0:
		return v.address + ArticlePath(found.Number, found.Slug), http.StatusMovedPermanently, nil
	case found.CollectionID != "":
		for _, lang := range []string{v.lang, ""} {
			in := v.in(lang)
			t, err := s.loadTree(ctx, in)
			if err != nil {
				return "", 0, err
			}
			if n := t.byID[found.CollectionID]; n != nil && n.total > 0 {
				return in.rootAddress + n.path(), http.StatusMovedPermanently, nil
			}
			if lang == "" {
				break
			}
		}
	}
	kept, err := s.keptForSignedIn(ctx, v, old)
	if err != nil {
		return "", 0, err
	}
	if kept {
		return "", http.StatusNotFound, nil
	}
	return v.searchAddress(old.Words), http.StatusFound, nil
}

// keptForSignedIn reports whether an old address leads to an article or a collection a visitor who did
// not sign in may not read, but a signed-in customer would: the migration case of a Freshdesk folder for
// logged-in users. Only while the help center takes requests, so a visitor can sign in.
func (s *Site) keptForSignedIn(ctx context.Context, v view, old LegacyAddress) (bool, error) {
	if v.signedIn || !v.site.RequestForm || old.Entity() == "" {
		return false, nil
	}
	ctx = database.WithSignedInVisitor(ctx)
	found, err := s.config.Store.HelpCenterLegacyTarget(ctx, v.site.WorkspaceID, v.site.HelpCenterID, old.Entity(), old.ID)
	if err != nil || found.Number > 0 {
		return found.Number > 0, err
	}
	if found.CollectionID == "" {
		return false, nil
	}
	t, err := s.loadTree(ctx, v.in(""))
	if err != nil {
		return false, err
	}
	n := t.byID[found.CollectionID]
	return n != nil && n.total > 0, nil
}

// searchAddress is the help center's search for words, or its home page without any, in the view's language.
func (v view) searchAddress(words string) string {
	return v.rootAddress + SearchPath(words)
}

// SearchPath is the path, below a help center's address, of its search for words (cleaned and
// bounded as the search page reads them), or "" (the home page) without any words.
func SearchPath(words string) string {
	words = strings.Join(strings.Fields(strings.ToValidUTF8(words, "")), " ")
	if runes := []rune(words); len(runes) > maxSearchChars {
		words = string(runes[:maxSearchChars])
	}
	if words == "" {
		return ""
	}
	return "/search?q=" + url.QueryEscape(words)
}
