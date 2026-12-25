package helpcenter

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"log"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/pageview"
)

const (
	// searchParam carries a kept search on its result links: <id>.<signature>. The canonical address
	// of an article never has it; an article opened with it moves there.
	searchParam = "s"
	// searchSignatureChars is how much of the signature a link carries: 96 bits, base64url.
	searchSignatureChars = 16
	// loggedSearchCache keeps a logged search page in the reader's own browser only, so Back shows the
	// same results with the same links instead of searching again; a shared cache never stores it.
	loggedSearchCache = "private, max-age=300"
)

// reader reports whether request comes from a reader (pageview.IsReader): not a bot, a prefetch, a
// HEAD or a team member previewing the help center.
func (s *Site) reader(request *http.Request) bool {
	team := teamBrowser(request) || s.config.Team != nil && s.config.Team(request)
	return pageview.IsReader(pageview.Visit{Method: request.Method, Status: http.StatusOK, Header: request.Header, Preview: team})
}

// logsSearch reports whether the search of request is kept: a reader's, with words, on a server that
// signs search links.
func (s *Site) logsSearch(request *http.Request, query string) bool {
	return query != "" && len(s.config.SearchKey) > 0 && s.reader(request)
}

// logSearch keeps a reader's search and returns what its result links carry, or "" when it was not
// kept (the workspace's searches of the minute are kept already, or the write failed): the page is the
// same, its links without the search.
func (s *Site) logSearch(request *http.Request, v view, query string, results int) string {
	id, err := s.config.Store.LogKBSearch(request.Context(), v.site.WorkspaceID, v.site.HelpCenterID, query, results)
	if err != nil {
		log.Printf("help center: keep a search of workspace %s: %v", v.site.WorkspaceID, err)
		return ""
	}
	if id == 0 {
		return ""
	}
	value := strconv.FormatInt(id, 36)
	return "?" + searchParam + "=" + value + "." + s.searchSignature(v.site.WorkspaceID, value)
}

// openedFromSearch records that a reader opened articleID from the search a result link carried. A
// value of another workspace or help center, a forged one and a request that is not a reader's change
// nothing.
func (s *Site) openedFromSearch(request *http.Request, v view, value, articleID string) {
	searchID, ok := s.readersSearch(request, v, value)
	if !ok {
		return
	}
	if err := s.config.Store.OpenKBSearch(request.Context(), v.site.WorkspaceID, v.site.HelpCenterID, searchID, articleID); err != nil {
		log.Printf("help center: record an article opened from a search of workspace %s: %v", v.site.WorkspaceID, err)
	}
}

// readersSearch is the id of the kept search a link's value (<id>.<signature>) names, when request is a
// reader's and the signature is this workspace's; false for a value of another workspace, a forged one
// or a request that is not a reader's.
func (s *Site) readersSearch(request *http.Request, v view, value string) (int64, bool) {
	if len(s.config.SearchKey) == 0 || !s.reader(request) {
		return 0, false
	}
	id, signature, ok := strings.Cut(value, ".")
	if !ok || !hmac.Equal([]byte(signature), []byte(s.searchSignature(v.site.WorkspaceID, id))) {
		return 0, false
	}
	searchID, err := strconv.ParseInt(id, 36, 64)
	if err != nil || searchID <= 0 {
		return 0, false
	}
	return searchID, true
}

// searchSignature signs a search id together with its workspace, so a link opens nothing elsewhere.
func (s *Site) searchSignature(workspaceID, id string) string {
	mac := hmac.New(sha256.New, s.config.SearchKey)
	mac.Write([]byte(workspaceID + "\x00" + id))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))[:searchSignatureChars]
}

// suggestParam carries the search a suggestion's link stands for: <query>.<results>.<expires>.<signature>.
// The suggestions write nothing, so a search is kept when a reader opens one of them, never for a key
// typed. The canonical address of an article never has it; an article opened with it moves there.
const suggestParam = "sq"

// suggestToken is the query string of a suggestion's link, "" on a server that signs no search link.
// The signature has its own domain, so a value of a result link (searchParam) is no token and the
// other way round; it names the help center, so a token opens nothing on another one. It is the same
// for every visitor (the answer is cached), so a reader is told from a bot only when the link opens.
func (s *Site) suggestToken(v view, query string, results int, bucket int64) string {
	if len(s.config.SearchKey) == 0 {
		return ""
	}
	value := base64.RawURLEncoding.EncodeToString([]byte(query)) + "." + strconv.Itoa(results) + "." + strconv.FormatInt((bucket+2)*3600, 10)
	return "?" + suggestParam + "=" + value + "." + s.suggestSignature(v, value)
}

func (s *Site) suggestSignature(v view, value string) string {
	mac := hmac.New(sha256.New, s.config.SearchKey)
	mac.Write([]byte("sq\x00" + v.site.WorkspaceID + "\x00" + v.site.HelpCenterID + "\x00" + value))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))[:searchSignatureChars]
}

// openedFromSuggestion keeps the search a suggestion's token stands for, and that the reader opened
// articleID from it, as a result link does (openedFromSearch). A token that expired, was signed for
// another workspace or help center, or is forged, and a request that is not a reader's, change nothing.
func (s *Site) openedFromSuggestion(request *http.Request, v view, value, articleID string) {
	if len(s.config.SearchKey) == 0 || !s.reader(request) {
		return
	}
	at := strings.LastIndexByte(value, '.')
	if at < 0 || !hmac.Equal([]byte(value[at+1:]), []byte(s.suggestSignature(v, value[:at]))) {
		return
	}
	parts := strings.Split(value[:at], ".")
	if len(parts) != 3 {
		return
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	results, resultsErr := strconv.Atoi(parts[1])
	expires, expiresErr := strconv.ParseInt(parts[2], 10, 64)
	query := string(raw)
	if err != nil || resultsErr != nil || expiresErr != nil || results < 0 || results > suggestResults || expires < s.now().Unix() ||
		query == "" || !utf8.ValidString(query) || utf8.RuneCountInString(query) > maxSearchChars {
		return
	}
	id, err := s.config.Store.LogKBSearch(request.Context(), v.site.WorkspaceID, v.site.HelpCenterID, query, results)
	if err != nil {
		log.Printf("help center: keep a search of workspace %s: %v", v.site.WorkspaceID, err)
		return
	}
	if id == 0 {
		return
	}
	if err := s.config.Store.OpenKBSearch(request.Context(), v.site.WorkspaceID, v.site.HelpCenterID, id, articleID); err != nil {
		log.Printf("help center: record an article opened from a search of workspace %s: %v", v.site.WorkspaceID, err)
	}
}
