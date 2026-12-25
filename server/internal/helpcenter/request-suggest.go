package helpcenter

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/pageview"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// Articles before a request is sent (#344, docs/internals/help-center.md "Requests"): Submit a request
// and a web form show up to RequestSuggestions articles that may answer what the customer wrote, and
// "This answered my question" counts a request avoided for one of them. The words typed are never kept:
// each list shown carries a signed token (a random nonce, the articles listed and when it expires) that
// the button and the request sent afterwards send back, so one list counts at most once and a request
// sent after all takes its count back.
const (
	// RequestSuggestions is how many articles a request is shown at most.
	RequestSuggestions = 3
	// SuggestionTokenFor is how long a list's token counts.
	SuggestionTokenFor = 2 * time.Hour
	// suggestionExcerptChars is how much of an article's first lines a suggestion shows.
	suggestionExcerptChars = 120
	requestAvoidedPath     = "/requests/avoided"
)

// Suggestion is one article suggested for a request, as a page shows it.
type Suggestion struct {
	Number     int64  `json:"number"`
	Title      string `json:"title"`
	Collection string `json:"collection"`
	Excerpt    string `json:"excerpt"`
	URL        string `json:"url"`
}

// suggestionScope is what a token is signed for: one help center's request form, or one web form.
func suggestionScope(kind, workspaceID, id string) string {
	return "rs\x00" + kind + "\x00" + workspaceID + "\x00" + id
}

// signSuggestion is the token of a list of articles shown in scope, "" on a server that signs no search
// link (no key: nothing is counted).
func (s *Site) signSuggestion(scope string, numbers []int64) string {
	if len(s.config.SearchKey) == 0 || len(numbers) == 0 {
		return ""
	}
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)
	parts := make([]string, len(numbers))
	for i, number := range numbers {
		parts[i] = strconv.FormatInt(number, 10)
	}
	value := base64.RawURLEncoding.EncodeToString(nonce) + "." + strings.Join(parts, "-") + "." + strconv.FormatInt(s.now().Add(SuggestionTokenFor).Unix(), 10)
	return value + "." + s.suggestionSignature(scope, value)
}

func (s *Site) suggestionSignature(scope, value string) string {
	mac := hmac.New(sha256.New, s.config.SearchKey)
	mac.Write([]byte(scope + "\x00" + value))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))[:searchSignatureChars]
}

// readSuggestion checks a token signed for scope that has not expired, and returns the SHA-256 of its
// nonce (what kb_requests_avoided keeps) and the articles it listed. ok is false for a token of another
// help center, form or workspace, a forged or expired one, and on a server with no key.
func (s *Site) readSuggestion(scope, token string) (nonceHash []byte, numbers []int64, ok bool) {
	if len(s.config.SearchKey) == 0 || len(token) > 400 {
		return nil, nil, false
	}
	at := strings.LastIndexByte(token, '.')
	if at < 0 || !hmac.Equal([]byte(token[at+1:]), []byte(s.suggestionSignature(scope, token[:at]))) {
		return nil, nil, false
	}
	parts := strings.Split(token[:at], ".")
	if len(parts) != 3 {
		return nil, nil, false
	}
	nonce, err := base64.RawURLEncoding.DecodeString(parts[0])
	expires, expiresErr := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || len(nonce) != 16 || expiresErr != nil || expires < s.now().Unix() {
		return nil, nil, false
	}
	for _, part := range strings.Split(parts[1], "-") {
		number, err := strconv.ParseInt(part, 10, 64)
		if err != nil || number < 1 {
			return nil, nil, false
		}
		numbers = append(numbers, number)
	}
	sum := sha256.Sum256(nonce)
	return sum[:], numbers, true
}

// countsAvoided reports whether a press of "This answered my question" is a customer's: not a bot, a
// prefetch or a team member (the app's session, the help center's team mark).
func (s *Site) countsAvoided(request *http.Request, team bool) bool {
	team = team || teamBrowser(request) || s.config.Team != nil && s.config.Team(request)
	return pageview.IsReader(pageview.Visit{Method: http.MethodGet, Status: http.StatusOK, Header: request.Header, Preview: team})
}

// suggestionsFor lists the articles of view v's help center that may answer subject and message, with
// their addresses below root (a path, or the help center's address for a page elsewhere).
func (s *Site) suggestionsFor(ctx context.Context, v view, root, subject, message string) ([]Suggestion, error) {
	articles, err := s.config.Store.HelpCenterRequestSuggestions(ctx, v.site.WorkspaceID, v.site.HelpCenterID, v.lang, v.locale(), subject, message, RequestSuggestions)
	if err != nil || len(articles) == 0 {
		return nil, err
	}
	t, err := s.loadTree(ctx, v)
	if err != nil {
		return nil, err
	}
	suggestions := make([]Suggestion, 0, len(articles))
	for _, article := range articles {
		item := Suggestion{Number: article.Number, Title: article.Title, URL: root + ArticlePath(article.Number, article.Slug),
			Excerpt: excerpt(article.Excerpt, suggestionExcerptChars)}
		if collection := t.byID[article.CollectionID]; collection != nil {
			item.Collection = collection.Name
		}
		suggestions = append(suggestions, item)
	}
	return suggestions, nil
}

// suggestionNumbers are the articles of a list, for its token.
func suggestionNumbers(suggestions []Suggestion) []int64 {
	numbers := make([]int64, len(suggestions))
	for i, suggestion := range suggestions {
		numbers[i] = suggestion.Number
	}
	return numbers
}

// beforeSend is what Before you send shows: the articles, each with its own form, and the request
// waiting under them.
type beforeSend struct {
	Articles []Suggestion
	Token    string
	// AskURL is the help chat's page while it answers on this help center.
	AskURL string
	// AvoidedURL is where "This answered my question" posts; SendURL where the request goes.
	AvoidedURL, SendURL string
	// Glad it helped: the article that answered and its address.
	Glad       *Suggestion
	ArticleURL string
}

// requestFormScope is what the tokens of a help center's request form are signed for.
func requestFormScope(v view) string {
	return suggestionScope("hc", v.site.WorkspaceID, v.site.HelpCenterID)
}

// showBeforeSend answers a request that passed every check with Before you send, when the help center
// suggests articles and some match; it reports whether it did. A request with files never gets it (a page
// without script cannot keep them), nor one sent from that page (suggested) or back from Edit request.
func (s *Site) showBeforeSend(response http.ResponseWriter, request *http.Request, v view, form *requestPage) (bool, error) {
	if !v.site.RequestSuggestions || form.FilesChosen || form.Suggested != "" {
		return false, nil
	}
	// A visitor signed in to My requests here is also shown the articles kept for signed-in customers.
	ctx, err := s.signedInContext(request, v)
	if err != nil {
		return false, err
	}
	articles, err := s.suggestionsFor(ctx, v, v.root, form.Subject, form.Description)
	if err != nil || len(articles) == 0 {
		return false, err
	}
	form.Before = &beforeSend{Articles: articles, Token: s.signSuggestion(requestFormScope(v), suggestionNumbers(articles)),
		AvoidedURL: v.root + requestAvoidedPath, SendURL: v.root + requestFormPath}
	if s.config.Additions != nil {
		additions, err := s.config.Additions(request.Context(), s.helpCenterAt(v, v.base))
		if err != nil {
			return false, err
		}
		if additions.Link != "" {
			form.Before.AskURL = v.base + additions.Link
		}
	}
	text := beforeSendTextFor(v.locale())
	data := s.requestData(v, text.Title, "request", form)
	data.BeforeText = text
	s.writeRequestPage(response, request, http.StatusOK, "request-before", data)
	return true, nil
}

// requestAvoided is "This answered my question": it counts a request avoided for the article, once per
// list shown, when the press is a customer's and the token this help center's, and shows Glad it helped
// with the request still there to send. Nothing the customer typed is kept.
func (s *Site) requestAvoided(response http.ResponseWriter, request *http.Request, v view) {
	if !sameOrigin(response, request, v) {
		return
	}
	// Past the client address's limit the press still shows Glad it helped (a customer behind a busy
	// office address did nothing wrong); it only counts nothing.
	allowed := s.config.AllowAvoided == nil
	if !allowed {
		allowed, _ = s.config.AllowAvoided(request)
	}
	form, ok := readSmallForm(response, request)
	if !ok {
		return
	}
	text := beforeSendTextFor(v.locale())
	page := &requestPage{Email: form["email"], Subject: form["subject"], Description: form["description"], Suggested: form["token"]}
	number, _ := strconv.ParseInt(form["article"], 10, 64)
	glad := &Suggestion{Number: number, Title: form["title"], Collection: form["collection"]}
	if nonceHash, numbers, valid := s.readSuggestion(requestFormScope(v), page.Suggested); valid && allowed && slices.Contains(numbers, number) && s.countsAvoided(request, false) {
		// An article kept for signed-in customers counts only while its visitor is signed in here.
		ctx, err := s.signedInContext(request, v)
		if err != nil {
			s.writeError(response, err)
			return
		}
		if _, err := s.config.Store.RecordKBRequestAvoided(ctx, v.site.WorkspaceID, v.site.HelpCenterID, nonceHash, number, store.AvoidedOnRequestForm); err != nil {
			s.writeError(response, err)
			return
		}
	}
	page.Before = &beforeSend{Glad: glad, SendURL: v.root + requestFormPath}
	if number > 0 {
		page.Before.ArticleURL = v.root + "/a/" + strconv.FormatInt(number, 10)
	}
	data := s.requestData(v, text.GladTitle, "request", page)
	data.BeforeText = text
	s.writeRequestPage(response, request, http.StatusOK, "request-glad", data)
}

// readSmallForm reads a form of text fields only (multipart or urlencoded), at most 128 KB.
func readSmallForm(response http.ResponseWriter, request *http.Request) (map[string]string, bool) {
	request.Body = http.MaxBytesReader(response, request.Body, maxRequestText)
	if err := request.ParseMultipartForm(maxRequestText); err != nil && err != http.ErrNotMultipart {
		requestHeaders(response.Header())
		http.Error(response, "Bad request", http.StatusBadRequest)
		return nil, false
	}
	if request.MultipartForm != nil && len(request.MultipartForm.File) > 0 {
		requestHeaders(response.Header())
		http.Error(response, "Bad request", http.StatusBadRequest)
		return nil, false
	}
	fields := map[string]string{}
	for _, name := range []string{"email", "subject", "description", "token", "article", "title", "collection"} {
		fields[name] = strings.ToValidUTF8(request.PostFormValue(name), "")
	}
	return fields, true
}

// WebSuggestions is a web form's answer: the articles, the token its page sends back, and the help
// chat's page while it answers on the primary help center.
type WebSuggestions struct {
	Articles    []Suggestion `json:"articles"`
	Token       *string      `json:"token"`
	HelpChatURL *string      `json:"help_chat_url"`
}

// webFormScope is what the tokens of one web form are signed for.
func webFormScope(workspaceID, channelID string) string {
	return suggestionScope("wf", workspaceID, channelID)
}

// WebFormSuggestions lists the articles of the workspace's primary help center that may answer what a
// visitor of web form channelID writes, with their addresses on it, in language locale when the help
// center shows it. They are the articles everyone may read there: a web form's visitor is never signed
// in. Empty while the help center is off.
func (s *Site) WebFormSuggestions(ctx context.Context, workspaceID, channelID, locale, subject, message string) (WebSuggestions, error) {
	answer := WebSuggestions{Articles: []Suggestion{}}
	site, open, err := s.config.Store.OpenHelpCenterAt(ctx, workspaceID, "")
	if err != nil || !open {
		return answer, err
	}
	v := s.newView(site, "", channels.HelpCenterAdditions{})
	for _, lang := range site.Languages {
		if strings.EqualFold(lang, locale) {
			v = v.in(lang)
		}
	}
	articles, err := s.suggestionsFor(ctx, v, v.rootAddress, subject, message)
	if err != nil {
		return answer, err
	}
	if len(articles) == 0 {
		return answer, nil
	}
	answer.Articles = articles
	if token := s.signSuggestion(webFormScope(workspaceID, channelID), suggestionNumbers(articles)); token != "" {
		answer.Token = &token
	}
	if s.config.Additions != nil {
		additions, err := s.config.Additions(ctx, s.helpCenterAt(v, v.base))
		if err != nil {
			return answer, err
		}
		if additions.Link != "" {
			chat := v.address + additions.Link
			answer.HelpChatURL = &chat
		}
	}
	return answer, nil
}

// WebFormAvoided counts a request avoided for article number of a web form's list (token), when request
// is a customer's and not the team's (team: the press came from the app). valid is false for a token
// that is not this form's, has expired or did not list the article; nothing is counted then.
func (s *Site) WebFormAvoided(ctx context.Context, request *http.Request, workspaceID, channelID, token string, number int64, team bool) (bool, error) {
	nonceHash, numbers, ok := s.readSuggestion(webFormScope(workspaceID, channelID), token)
	if !ok || !slices.Contains(numbers, number) {
		return false, nil
	}
	if !s.countsAvoided(request, team) {
		return true, nil
	}
	_, err := s.config.Store.RecordKBRequestAvoided(ctx, workspaceID, "", nonceHash, number, store.AvoidedOnWebForm)
	return true, err
}

// WebFormTakeBack takes back the request avoided a web form's list (token) counted: the visitor sent the
// request after all. A token that is not this form's, or expired, changes nothing.
func (s *Site) WebFormTakeBack(ctx context.Context, workspaceID, channelID, token string) error {
	nonceHash, _, ok := s.readSuggestion(webFormScope(workspaceID, channelID), token)
	if !ok {
		return nil
	}
	return s.config.Store.TakeBackKBRequestAvoided(ctx, workspaceID, "", nonceHash)
}
