package helpcenter

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// The request pages (#290, docs/internals/help-center.md "Requests"): Submit a request and My requests,
// on every address of a help center while its request channel is on. Like every page of the help center
// they run no script: each state is a page the server renders, and each action is a form that posts and
// moves on with a 303. A request waits until its visitor confirms it from the email sent to the address
// they typed; My requests signs in with a one-time link sent the same way. None of these pages is
// counted as a page view, sent to the workspace's analytics, cached, indexed, or given to another site in a Referer.

// Paths of the request pages below a help center's root (in any language customers see).
const (
	requestsPath    = "/requests"
	requestFormPath = "/requests/new"
	requestSentPath = "/requests/sent"
	requestCheck    = "/requests/check"
	requestConfirm  = "/requests/confirm/"
	requestSignIn   = "/requests/sign-in/"
	requestSignOut  = "/requests/sign-out"
)

// requestPostPath matches the paths below a help center's root the request pages post to, in any language.
var requestPostPath = regexp.MustCompile(`^(?:/[^/]+)?/requests(?:/new|/avoided|/confirm/[^/]+|/sign-in/[^/]+|/sign-out)?$`)

// requestToken is a token as the emails carry it: 32 random bytes, base64url without padding.
var requestToken = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// Limits of the form a visitor posts.
const (
	// MaxRequestFileBytes and MaxRequestFilesBytes bound each file and all of a request's files. All of
	// them fit in one email the team forwards (25 MB, like the email an inbox takes in).
	MaxRequestFileBytes  = 10 << 20
	MaxRequestFilesBytes = 25 << 20
	// maxRequestForm bounds the whole post: the files, the text and the multipart framing.
	maxRequestForm = MaxRequestFilesBytes + 1<<20
	// maxRequestParts bounds the parts read, so a post of many empty parts cannot keep the server busy.
	maxRequestParts = 20
	// maxRequestText bounds one text field as it is read, before its own check.
	maxRequestText = 128 << 10
)

// requestPage is what a request page shows besides the help center's frame.
type requestPage struct {
	// The form: what the visitor typed (kept when it is refused), the errors by field and in order.
	Email, Subject, Description string
	Errors                      map[string]string
	ErrorList                   []requestError
	// FilesChosen: the refused post carried files, which the page cannot keep.
	FilesChosen bool
	// Limit: the email caps refused it (the summary says so, with the contact link when there is one).
	Limit                  bool
	LimitBefore, LimitLink string
	LimitAfter             string
	FilesHint              string
	// Notice pages: the icon, title, text, a quote of the request, the button and the fine print.
	Icon                  string
	Heading, Text, More   string
	MoreLinkURL, MoreLink string
	MoreAfter             string
	QuoteTitle, QuoteMeta string
	Action, ActionLabel   string
	Link, LinkLabel       string
	Secondary             bool
	Fine                  string
	// Note is a second line under Text; FineLink a link in a fine-print line, between FineBefore and
	// FineAfter.
	Note                              string
	FineBefore, FineLink, FineLinkURL string
	FineAfter                         string
	// My requests: the address signed in, the list and its pages, or one request.
	SignedIn                  string
	SignedBefore, SignedAfter string
	SignOutURL                string
	Requests                  []requestRow
	Newer, Older              string
	Confirmed                 string
	Detail                    *requestDetail
	SignInForm                bool
	MyRequestsAction          string
	// Suggested is the token of the articles shown before the request (Before you send); a request sent
	// with it skips them and takes back a request avoided they counted. Before is that page's state.
	Suggested string
	Before    *beforeSend
}

type requestError struct {
	Field, Message string
}

type requestRow struct {
	URL, Subject, Status, StatusLabel, Meta string
}

type requestDetail struct {
	Subject, Status, StatusLabel, Meta string
	Messages                           []requestMessage
}

type requestMessage struct {
	From, Author, At, AtISO, Body string
	Files                         []string
	FilesNote                     string
}

// requests answers a request page; rest is the path below /requests.
func (s *Site) requests(response http.ResponseWriter, request *http.Request, at address, v view, rest string) {
	if !v.site.RequestForm {
		s.writeRequestMissing(response, v)
		return
	}
	post := request.Method == http.MethodPost
	switch {
	case rest == "/new":
		if post {
			s.submitRequest(response, request, v)
			return
		}
		s.requestForm(response, request, v, &requestPage{}, http.StatusOK)
	case rest == "/avoided" && post:
		s.requestAvoided(response, request, v)
	case rest == "/sent" && !post:
		s.requestSent(response, request, v)
	case rest == "/check" && !post:
		s.requestSignInSent(response, request, v)
	case strings.HasPrefix(rest, "/confirm/"):
		s.confirmRequest(response, request, v, strings.TrimPrefix(rest, "/confirm/"))
	case strings.HasPrefix(rest, "/sign-in/"):
		s.useSignInLink(response, request, v, strings.TrimPrefix(rest, "/sign-in/"))
	case rest == "/sign-out" && post:
		s.signOut(response, request, v)
	case rest == "" || rest == "/":
		if post {
			s.askSignInLink(response, request, v)
			return
		}
		s.myRequests(response, request, v)
	case !post && strings.HasPrefix(rest, "/"):
		number, err := strconv.ParseInt(strings.TrimPrefix(rest, "/"), 10, 64)
		if err != nil || number < 1 || strconv.FormatInt(number, 10) != strings.TrimPrefix(rest, "/") {
			s.writeRequestMissing(response, v)
			return
		}
		s.myRequest(response, request, v, number)
	default:
		s.writeRequestMissing(response, v)
	}
}

// requestHeaders are the headers of every request page: nothing cached, no Referer that could carry a
// token to another site, never indexed.
func requestHeaders(header http.Header) {
	securityHeaders(header)
	header.Del("ETag")
	header.Set("Cache-Control", "no-store")
	header.Set("Referrer-Policy", "same-origin")
	header.Set("X-Robots-Tag", "noindex")
}

// requestData is the frame of a request page: the help center's page with no search box script, never indexed.
func (s *Site) requestData(v view, title, tab string, form *requestPage) page {
	data := s.page(v, title, nil)
	if form != nil && form.SignedIn != "" {
		form.SignedBefore, form.SignedAfter, _ = strings.Cut(data.R.SignedInAs, "%s")
	}
	data.SuggestScript, data.SuggestURL = "", ""
	data.NoIndex, data.Tab, data.Request = true, tab, form
	return data
}

// writeRequestPage sends a request page: no script, no cache, no Referer to another site, no page view.
func (s *Site) writeRequestPage(response http.ResponseWriter, request *http.Request, status int, name string, data page) {
	body := s.pages.render(name, data)
	header := response.Header()
	requestHeaders(header)
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Content-Length", strconv.Itoa(len(body)))
	response.WriteHeader(status)
	if request.Method != http.MethodHead {
		_, _ = response.Write(body)
	}
}

// seeOther moves the browser to target with a GET after a post.
func seeOther(response http.ResponseWriter, request *http.Request, target string) {
	requestHeaders(response.Header())
	http.Redirect(response, request, target, http.StatusSeeOther)
}

// sameOrigin refuses a post from any other origin, before anything of its body is read: the browser
// sends Origin with every POST.
func sameOrigin(response http.ResponseWriter, request *http.Request, v view) bool {
	if origin := request.Header.Get("Origin"); origin == "" || !strings.EqualFold(origin, AddressOrigin(v.address)) {
		requestHeaders(response.Header())
		http.Error(response, "Forbidden", http.StatusForbidden)
		return false
	}
	return true
}

// allowPost charges a post to the client address's limit; it answers the busy page when refused.
func (s *Site) allowPost(response http.ResponseWriter, request *http.Request, v view) bool {
	if s.config.AllowRequest == nil {
		return true
	}
	if allowed, wait := s.config.AllowRequest(request); !allowed {
		s.writeBusy(response, wait, v.base)
		return false
	}
	return true
}

// emailsPerDay is how many emails of the request pages the help center's workspace may send a day.
func emailsPerDay(v view) int {
	if v.site.Trial {
		return store.HelpCenterRequestEmailsTrial
	}
	return store.HelpCenterRequestEmailsPaid
}

// requestPageOf is where a request page's email links: the help center's pages in the view's language.
func requestPageOf(v view) store.HelpCenterRequestPage {
	return store.HelpCenterRequestPage{Locale: v.locale(), Address: v.rootAddress, Title: v.title()}
}

func (s *Site) requestForm(response http.ResponseWriter, request *http.Request, v view, form *requestPage, status int) {
	text := requestTextFor(v.locale())
	form.FilesHint = fmt.Sprintf(text.FilesHint, store.MaxHelpCenterRequestFiles, MaxRequestFileBytes>>20)
	if form.FilesChosen {
		form.FilesHint = text.FilesAgain + " " + form.FilesHint
	}
	title := text.Submit
	if len(form.ErrorList) > 0 || form.Limit {
		title = text.ErrorPrefix + title
	}
	form.MyRequestsAction = v.root + requestsPath
	data := s.requestData(v, title, "request", form)
	s.writeRequestPage(response, request, status, "request-form", data)
}

// limitSentence fills the cap's sentence of a page, with the help center's contact link when it has one.
func limitSentence(form *requestPage, data page, withLink, plain string) {
	form.Limit = true
	if data.Contact == nil {
		form.LimitBefore = plain
		return
	}
	before, after, _ := strings.Cut(withLink, "%s")
	form.LimitBefore, form.LimitLink, form.LimitAfter = before, data.Contact.Name, after
}

// submitRequest keeps a visitor's request waiting for its confirmation and emails the link. The form is
// read as a stream: each file goes to storage as it arrives, within its bounds, and nothing is read before
// the post's origin and its client address's limit passed. A refused form comes back with its text.
func (s *Site) submitRequest(response http.ResponseWriter, request *http.Request, v view) {
	if !sameOrigin(response, request, v) || !s.allowPost(response, request, v) {
		return
	}
	ctx := request.Context()
	text := requestTextFor(v.locale())
	request.Body = http.MaxBytesReader(response, request.Body, maxRequestForm)
	reader, err := request.MultipartReader()
	if err != nil {
		requestHeaders(response.Header())
		http.Error(response, "Bad request", http.StatusBadRequest)
		return
	}
	form := &requestPage{Errors: map[string]string{}}
	var trap, step string
	var files []store.HelpCenterRequestFile
	var stored []string
	var total int64
	tooMany, tooLarge, totalLarge := 0, "", false
	// What was stored for a post that is refused goes again, unless another row uses the same bytes.
	discard := func() {
		for _, key := range stored {
			_ = s.config.Store.DiscardObject(ctx, v.site.WorkspaceID, key)
		}
	}
	for parts := 0; ; parts++ {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || parts >= maxRequestParts {
			discard()
			requestHeaders(response.Header())
			http.Error(response, "Bad request", http.StatusBadRequest)
			return
		}
		name := part.FormName()
		if name != "files" {
			value, err := io.ReadAll(io.LimitReader(part, maxRequestText))
			if err != nil {
				discard()
				requestHeaders(response.Header())
				http.Error(response, "Bad request", http.StatusBadRequest)
				return
			}
			switch name {
			case "email":
				form.Email = strings.TrimSpace(string(value))
			case "subject":
				form.Subject = strings.Join(strings.Fields(strings.ToValidUTF8(string(value), "")), " ")
			case "description":
				form.Description = strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(string(value), ""), "\x00", ""))
			case "website":
				trap = string(value)
			case "suggested":
				form.Suggested = strings.ToValidUTF8(string(value), "")
			case "step":
				step = string(value)
			}
			continue
		}
		filename := cleanFileName(part.FileName())
		if filename == "" {
			// An empty file input sends one part with no name and no bytes.
			_, _ = io.Copy(io.Discard, part)
			continue
		}
		form.FilesChosen = true
		if len(files)+tooMany >= store.MaxHelpCenterRequestFiles || tooLarge != "" || totalLarge || s.config.Objects == nil {
			tooMany++
			_, _ = io.Copy(io.Discard, part)
			continue
		}
		object, err := s.config.Objects.Put(ctx, v.site.WorkspaceID, io.LimitReader(part, MaxRequestFileBytes+1), -1)
		if err != nil {
			discard()
			s.writeError(response, err)
			return
		}
		stored = append(stored, object.Key)
		if object.Size > MaxRequestFileBytes {
			tooLarge = filename
			_, _ = io.Copy(io.Discard, part)
			continue
		}
		if total += object.Size; total > MaxRequestFilesBytes {
			totalLarge = true
			continue
		}
		files = append(files, store.HelpCenterRequestFile{Name: filename, ContentType: fileType(part, filename), Object: object})
	}
	// A robot filled the hidden field: it gets the page a person gets, and nothing is kept.
	if trap != "" {
		discard()
		seeOther(response, request, v.root+requestSentPath)
		return
	}
	// Edit request, from Before you send: the form again with the text, and the list's token so the
	// articles are not shown twice.
	if step == "edit" {
		discard()
		s.requestForm(response, request, v, form, http.StatusOK)
		return
	}
	add := func(field, message string) {
		if _, taken := form.Errors[field]; !taken {
			form.Errors[field] = message
			form.ErrorList = append(form.ErrorList, requestError{Field: field, Message: message})
		}
	}
	if !requestAddress(form.Email) {
		add("email", text.ErrEmail)
	}
	switch length := utf8.RuneCountInString(form.Subject); {
	case length == 0:
		add("subject", text.ErrSubject)
	case length > store.MaxHelpCenterRequestSubject:
		add("subject", text.ErrSubjectLong)
	}
	switch length := utf8.RuneCountInString(form.Description); {
	case length == 0:
		add("description", text.ErrDescription)
	case length > store.MaxHelpCenterRequestDescription:
		add("description", text.ErrDescriptionLong)
	}
	switch {
	case tooMany > 0:
		add("files", fmt.Sprintf(text.ErrFiles, len(files)+tooMany+len(stored)-len(files)))
	case tooLarge != "":
		add("files", fmt.Sprintf(text.ErrFileSize, tooLarge, MaxRequestFileBytes>>20))
	case totalLarge:
		add("files", fmt.Sprintf(text.ErrFilesTotal, MaxRequestFilesBytes>>20))
	}
	if len(form.ErrorList) > 0 {
		discard()
		s.requestForm(response, request, v, form, http.StatusUnprocessableEntity)
		return
	}
	if shown, err := s.showBeforeSend(response, request, v, form); shown || err != nil {
		if err != nil {
			discard()
			s.writeError(response, err)
		}
		return
	}
	channelID, err := s.config.Store.HelpCenterRequestChannel(ctx, v.site.WorkspaceID, v.site.HelpCenterID)
	if err != nil {
		discard()
		s.writeError(response, err)
		return
	}
	if channelID == "" {
		discard()
		s.writeRequestMissing(response, v)
		return
	}
	room := s.config.Store.HelpCenterRequestRoom(ctx, v.site.WorkspaceID, form.Email, emailsPerDay(v), total)
	switch {
	case errors.Is(room, store.ErrHelpCenterRequestEmailCap), errors.Is(room, store.ErrHelpCenterPendingFull):
		discard()
		limitSentence(form, s.page(v, "", nil), text.LimitRequest, text.LimitRequestPlain)
		s.requestForm(response, request, v, form, http.StatusTooManyRequests)
		return
	case room != nil:
		discard()
		s.writeError(response, room)
		return
	}
	_, err = s.config.Store.SubmitHelpCenterRequest(ctx, v.site.WorkspaceID, v.site.HelpCenterID, store.NewHelpCenterRequest{
		ChannelID: channelID, Email: form.Email, Subject: form.Subject, Description: form.Description, Page: requestPageOf(v), Files: files})
	switch {
	case errors.Is(err, store.ErrHelpCenterRequestsWaiting):
		discard()
		add("email", text.ErrWaiting)
		s.requestForm(response, request, v, form, http.StatusUnprocessableEntity)
		return
	case err != nil:
		discard()
		s.writeError(response, err)
		return
	}
	// Sent after all: a request avoided the articles shown counted is taken back.
	if nonceHash, _, ok := s.readSuggestion(requestFormScope(v), form.Suggested); ok {
		if err := s.config.Store.TakeBackKBRequestAvoided(ctx, v.site.WorkspaceID, v.site.HelpCenterID, nonceHash); err != nil {
			log.Printf("help center: take back a request avoided of workspace %s: %v", v.site.WorkspaceID, err)
		}
	}
	seeOther(response, request, v.root+requestSentPath)
}

// requestAddress is whether an address can be emailed: valid, of a domain with a dot (as the web form
// asks), at most 254 characters.
func requestAddress(address string) bool {
	at := strings.LastIndex(address, "@")
	return len(address) <= maxFeedbackAddress && email.ValidAddress(address) && at > 0 && strings.Contains(address[at+1:], ".")
}

// cleanFileName is the name a file is kept under: its last path element, no control characters, at most
// 255 characters; "" for none.
func cleanFileName(name string) string {
	name = strings.ToValidUTF8(strings.TrimSpace(path.Base(strings.ReplaceAll(name, `\`, "/"))), "")
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if name == "." || name == "/" {
		return ""
	}
	if runes := []rune(name); len(runes) > 255 {
		name = string(runes[len(runes)-255:])
	}
	return name
}

// fileType is the type a file is kept with: the browser's, else what its name says, else bytes.
func fileType(part *multipart.Part, name string) string {
	if kind, _, err := mime.ParseMediaType(part.Header.Get("Content-Type")); err == nil && kind != "" && len(kind) <= 255 {
		return kind
	}
	if kind := mime.TypeByExtension(path.Ext(name)); kind != "" {
		if parsed, _, err := mime.ParseMediaType(kind); err == nil {
			return parsed
		}
	}
	return "application/octet-stream"
}

// notice renders a notice page of the request pages.
func (s *Site) notice(response http.ResponseWriter, request *http.Request, v view, status int, form *requestPage) {
	data := s.requestData(v, form.Heading, "", form)
	s.writeRequestPage(response, request, status, "request-notice", data)
}

// requestSent is Check your inbox after a request: the same for every address, the trap's included.
func (s *Site) requestSent(response http.ResponseWriter, request *http.Request, v view) {
	text := requestTextFor(v.locale())
	before, after, _ := strings.Cut(text.SentAgain, "%s")
	s.notice(response, request, v, http.StatusOK, &requestPage{Icon: "mail", Heading: text.SentTitle, Text: text.SentText,
		More: before, MoreLinkURL: v.root + requestFormPath, MoreLink: text.SentAgainLink, MoreAfter: after,
		Link: v.home, LinkLabel: text.BackHome, Secondary: true})
}

// requestSignInSent is Check your inbox after asking for a sign-in link: the same for every address.
// Asked from a missing page's sign-in box, it says the link opens that page, and leads back to the box.
func (s *Site) requestSignInSent(response http.ResponseWriter, request *http.Request, v view) {
	text := requestTextFor(v.locale())
	sent := &requestPage{Icon: "mail", Heading: text.SentTitle, Text: text.SignInSent, Link: v.home, LinkLabel: text.BackHome, Secondary: true}
	if back := returnPath(v, v.base+request.URL.Query().Get("page")); back != "" {
		words := signedInTextFor(v.locale())
		sent.Note = words.Opens
		sent.FineBefore, sent.FineAfter, _ = strings.Cut(words.Wrong, "%s")
		sent.FineLink, sent.FineLinkURL = words.Again, v.base+back
	}
	s.notice(response, request, v, http.StatusOK, sent)
}

// confirmRequest shows a request's confirmation link (GET: it confirms nothing, so a mail scanner that
// opens it changes nothing) and confirms it (POST): the request opens its conversation, the visitor is
// signed in to My requests, and moves there without the token in the address.
func (s *Site) confirmRequest(response http.ResponseWriter, request *http.Request, v view, token string) {
	text := requestTextFor(v.locale())
	if !requestToken.MatchString(token) {
		s.writeRequestMissing(response, v)
		return
	}
	ctx := request.Context()
	if request.Method == http.MethodPost {
		if !sameOrigin(response, request, v) || !s.allowPost(response, request, v) {
			return
		}
		if s.config.ReceiveRequest == nil {
			s.writeRequestMissing(response, v)
			return
		}
		confirmed, err := s.config.Store.ConfirmHelpCenterRequest(ctx, v.site.WorkspaceID, v.site.HelpCenterID, token, s.config.ReceiveRequest)
		if err != nil {
			s.writeError(response, err)
			return
		}
		switch confirmed.State {
		case "confirmed":
			session, err := s.config.Store.OpenHelpCenterRequestSession(ctx, v.site.WorkspaceID, v.site.HelpCenterID, confirmed.Email, requestPageOf(v))
			if err != nil {
				s.writeError(response, err)
				return
			}
			http.SetCookie(response, s.requestCookie(v, session))
			target := v.root + requestsPath
			if confirmed.Number > 0 {
				target += "/" + strconv.FormatInt(confirmed.Number, 10) + "?confirmed=1"
			}
			seeOther(response, request, target)
		case "already":
			// A link confirmed before signs nobody in: My requests takes a fresh sign-in link.
			s.notice(response, request, v, http.StatusOK, &requestPage{Icon: "check", Heading: text.ConfirmedTitle, Text: text.ConfirmedText,
				Link: v.root + requestsPath, LinkLabel: text.OpenMyRequests})
		case "expired":
			s.notice(response, request, v, http.StatusGone, s.expiredNotice(v, text))
		default:
			s.writeRequestMissing(response, v)
		}
		return
	}
	found, err := s.config.Store.HelpCenterRequestByToken(ctx, v.site.WorkspaceID, v.site.HelpCenterID, token)
	if err != nil {
		s.writeError(response, err)
		return
	}
	switch found.State {
	case "waiting":
		form := &requestPage{Icon: "check", Heading: text.ConfirmTitle, Text: fmt.Sprintf(text.ConfirmText, v.title()), QuoteTitle: found.Subject,
			Action: v.root + requestConfirm + token, ActionLabel: text.ConfirmButton, Fine: text.ConfirmFine}
		form.QuoteMeta = fmt.Sprintf(text.SentOn, found.CreatedAt.UTC().Format(v.text.DateFormat))
		switch found.Files {
		case 0:
		case 1:
			form.QuoteMeta += " · " + text.FileOne
		default:
			form.QuoteMeta += " · " + fmt.Sprintf(text.FilesN, found.Files)
		}
		s.notice(response, request, v, http.StatusOK, form)
	case "confirmed":
		s.notice(response, request, v, http.StatusOK, &requestPage{Icon: "check", Heading: text.ConfirmedTitle, Text: text.ConfirmedText,
			Link: v.root + requestsPath, LinkLabel: text.OpenMyRequests})
	case "expired":
		s.notice(response, request, v, http.StatusGone, s.expiredNotice(v, text))
	default:
		s.writeRequestMissing(response, v)
	}
}

func (s *Site) expiredNotice(v view, text requestText) *requestPage {
	return &requestPage{Icon: "clock", Heading: text.ExpiredTitle, Text: text.ExpiredText, Link: v.root + requestFormPath, LinkLabel: text.Submit}
}

// writeRequestMissing is a link that names nothing of this help center: its 404, with the request pages'
// headers (no Referer carries the token to another site).
func (s *Site) writeRequestMissing(response http.ResponseWriter, v view) {
	missing := s.page(v, "Page not found", nil)
	missing.SuggestScript, missing.SuggestURL, missing.NoIndex = "", "", true
	body := s.pages.render("missing", missing)
	header := response.Header()
	requestHeaders(header)
	header.Set("Content-Type", "text/html; charset=utf-8")
	response.WriteHeader(http.StatusNotFound)
	_, _ = response.Write(body)
}

// askSignInLink queues a sign-in link of My requests for the address typed, when it has a request to
// see; the visitor gets the same page either way.
func (s *Site) askSignInLink(response http.ResponseWriter, request *http.Request, v view) {
	if !sameOrigin(response, request, v) || !s.allowPost(response, request, v) {
		return
	}
	ctx := request.Context()
	text := requestTextFor(v.locale())
	request.Body = http.MaxBytesReader(response, request.Body, maxFeedbackAddress*4+1024)
	if err := request.ParseForm(); err != nil {
		requestHeaders(response.Header())
		http.Error(response, "Bad request", http.StatusBadRequest)
		return
	}
	form := &requestPage{SignInForm: true, Errors: map[string]string{}, Email: strings.TrimSpace(request.PostForm.Get("email"))}
	// Asked from a missing page's sign-in box (signed-in.go): the link leads back to that page.
	back := returnPath(v, request.PostForm.Get("return_path"))
	if !requestAddress(form.Email) && back != "" {
		box := s.signInBoxOf(v, v.base+back)
		box.Value, box.Error = form.Email, text.ErrEmail
		s.writeNotFoundPage(response, v, box, http.StatusUnprocessableEntity)
		return
	}
	if !requestAddress(form.Email) {
		form.Errors["email"] = text.ErrEmail
		form.ErrorList = []requestError{{Field: "email", Message: text.ErrEmail}}
		s.signInPage(response, request, v, form, http.StatusUnprocessableEntity)
		return
	}
	address := strings.ToLower(form.Email)
	// Every address gets the same page and status, whether it has requests or not and whether a cap held
	// its email back: only an address with something to see is ever emailed, so a cap reached tells which
	// address that is, and the page never says it.
	has, err := s.config.Store.HasMyRequests(ctx, v.site.WorkspaceID, v.site.HelpCenterID, v.site.Primary, address)
	if err != nil {
		s.writeError(response, err)
		return
	}
	if has {
		switch err := s.config.Store.HelpCenterRequestRoom(ctx, v.site.WorkspaceID, address, emailsPerDay(v), 0); {
		case errors.Is(err, store.ErrHelpCenterRequestEmailCap):
			has = false
		case err != nil:
			s.writeError(response, err)
			return
		}
	}
	if has {
		// Asked from a missing page's sign-in box (signed-in.go), the link leads back to that page.
		page := requestPageOf(v)
		page.ReturnPath = back
		if err := s.config.Store.StartHelpCenterRequestSignIn(ctx, v.site.WorkspaceID, v.site.HelpCenterID, address, page); err != nil {
			s.writeError(response, err)
			return
		}
	}
	if back != "" {
		seeOther(response, request, v.root+requestCheck+"?"+url.Values{"page": {back}}.Encode())
		return
	}
	seeOther(response, request, v.root+requestCheck)
}

// useSignInLink shows a sign-in link (GET: it signs nobody in) and spends it (POST): the visitor is signed
// in to My requests and moves there without the token in the address.
func (s *Site) useSignInLink(response http.ResponseWriter, request *http.Request, v view, token string) {
	text := requestTextFor(v.locale())
	if !requestToken.MatchString(token) {
		s.writeRequestMissing(response, v)
		return
	}
	ctx := request.Context()
	dead := &requestPage{Icon: "link", Heading: text.LinkDeadTitle, Text: text.LinkDeadText, Link: v.root + requestsPath, LinkLabel: text.NewLink}
	if request.Method == http.MethodPost {
		if !sameOrigin(response, request, v) || !s.allowPost(response, request, v) {
			return
		}
		session, back, ok, err := s.config.Store.UseHelpCenterRequestLink(ctx, v.site.WorkspaceID, v.site.HelpCenterID, token)
		if err != nil {
			s.writeError(response, err)
			return
		}
		if !ok {
			s.notice(response, request, v, http.StatusGone, dead)
			return
		}
		http.SetCookie(response, s.requestCookie(v, session))
		// Back to the page the link was asked from, checked again as it was kept; else My requests.
		if back = returnPath(v, v.base+back); back != "" {
			seeOther(response, request, v.base+back)
			return
		}
		seeOther(response, request, v.root+requestsPath)
		return
	}
	state, address, err := s.config.Store.HelpCenterRequestLinkState(ctx, v.site.WorkspaceID, v.site.HelpCenterID, token)
	if err != nil {
		s.writeError(response, err)
		return
	}
	switch state {
	case "valid":
		s.notice(response, request, v, http.StatusOK, &requestPage{Icon: "link", Heading: text.SignInTitle, Text: fmt.Sprintf(text.SignInText, address),
			Action: v.root + requestSignIn + token, ActionLabel: text.SignInButton, Fine: text.SignInFine})
	case "used", "expired":
		s.notice(response, request, v, http.StatusGone, dead)
	default:
		s.writeRequestMissing(response, v)
	}
}

// signOut ends the session of My requests: its row goes, and the cookie with it.
func (s *Site) signOut(response http.ResponseWriter, request *http.Request, v view) {
	if !sameOrigin(response, request, v) {
		return
	}
	for _, token := range s.requestSessions(request, v) {
		if err := s.config.Store.EndHelpCenterRequestSession(request.Context(), v.site.WorkspaceID, v.site.HelpCenterID, token); err != nil {
			s.writeError(response, err)
			return
		}
	}
	gone := s.requestCookie(v, "")
	gone.MaxAge = -1
	http.SetCookie(response, gone)
	seeOther(response, request, v.root+requestsPath)
}

// requestCookieName is the session cookie of My requests of the view's help center: one per help center,
// so two of them on one origin (/help/<slug>, /help/<slug>/<handle>) never read each other's.
func (s *Site) requestCookieName(v view) (name, cookiePath string, secure bool) {
	sum := sha256.Sum256([]byte(v.site.HelpCenterID))
	name, cookiePath = "cd_requests_"+hex.EncodeToString(sum[:4]), "/"
	if v.base != "" {
		cookiePath = v.base
	}
	secure = !strings.HasPrefix(v.address, "http://")
	if secure {
		if v.base == "" {
			name = "__Host-" + name
		} else {
			name = "__Secure-" + name
		}
	}
	return name, cookiePath, secure
}

// requestCookie is the session cookie of My requests with token: first party, never Domain=, HttpOnly,
// SameSite=Lax, on the help center's own path. The session row is checked on every request: the cookie
// only carries the token.
func (s *Site) requestCookie(v view, token string) *http.Cookie {
	name, cookiePath, secure := s.requestCookieName(v)
	return &http.Cookie{Name: name, Value: token, Path: cookiePath, Secure: secure, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		MaxAge: int(store.HelpCenterRequestSessionFor.Seconds())}
}

// requestSessions are the session tokens the request carries for the view's help center.
func (s *Site) requestSessions(request *http.Request, v view) []string {
	name, _, _ := s.requestCookieName(v)
	var tokens []string
	for _, cookie := range request.Cookies() {
		if cookie.Name == name && requestToken.MatchString(cookie.Value) {
			tokens = append(tokens, cookie.Value)
		}
	}
	return tokens
}

// signedInAs is the address a request's session of My requests is signed in as, "" for none: the session
// must be a live one of this help center, whatever cookie the browser sent.
func (s *Site) signedInAs(request *http.Request, v view) (string, error) {
	for _, token := range s.requestSessions(request, v) {
		address, found, err := s.config.Store.HelpCenterRequestSession(request.Context(), v.site.WorkspaceID, v.site.HelpCenterID, token)
		if err != nil || found {
			return address, err
		}
	}
	return "", nil
}

func (s *Site) signInPage(response http.ResponseWriter, request *http.Request, v view, form *requestPage, status int) {
	text := requestTextFor(v.locale())
	form.SignInForm, form.MyRequestsAction = true, v.root+requestsPath
	title := text.MyRequests
	if len(form.ErrorList) > 0 || form.Limit {
		title = text.ErrorPrefix + title
	}
	s.writeRequestPage(response, request, status, "requests", s.requestData(v, title, "requests", form))
}

// myRequests is My requests: the sign-in form, or the list of the address signed in.
func (s *Site) myRequests(response http.ResponseWriter, request *http.Request, v view) {
	address, err := s.signedInAs(request, v)
	if err != nil {
		s.writeError(response, err)
		return
	}
	if address == "" {
		s.signInPage(response, request, v, &requestPage{}, http.StatusOK)
		return
	}
	text := requestTextFor(v.locale())
	pageNumber := 1
	if raw := request.URL.Query().Get("page"); raw != "" {
		if pageNumber, err = strconv.Atoi(raw); err != nil || pageNumber < 1 || pageNumber > 10000 {
			pageNumber = 1
		}
	}
	list, more, err := s.config.Store.MyRequests(request.Context(), v.site.WorkspaceID, v.site.HelpCenterID, v.site.Primary, address, (pageNumber-1)*store.MyRequestsPage)
	if err != nil {
		s.writeError(response, err)
		return
	}
	form := &requestPage{SignedIn: address, SignOutURL: v.root + requestSignOut}
	for _, item := range list {
		status, label := requestStatus(text, item.Status)
		meta := requestRef(item.Number, item.DisplayRef) + " · " + fmt.Sprintf(text.Updated, item.UpdatedAt.UTC().Format(v.text.DateFormat))
		if item.Imported != "" {
			meta += " · " + fmt.Sprintf(text.Imported, item.Imported)
		}
		form.Requests = append(form.Requests, requestRow{URL: v.root + requestsPath + "/" + strconv.FormatInt(item.Number, 10), Subject: item.Subject,
			Status: status, StatusLabel: label, Meta: meta})
	}
	if pageNumber > 1 {
		form.Newer = v.root + requestsPath + pageQuery(pageNumber-1)
	}
	if more {
		form.Older = v.root + requestsPath + pageQuery(pageNumber+1)
	}
	s.writeRequestPage(response, request, http.StatusOK, "requests", s.requestData(v, text.MyRequests, "requests", form))
}

func pageQuery(number int) string {
	if number <= 1 {
		return ""
	}
	return "?" + url.Values{"page": {strconv.Itoa(number)}}.Encode()
}

// requestRef is how a request is named to its customer: its code, else #number.
func requestRef(number int64, ref string) string {
	if ref != "" {
		return ref
	}
	return "#" + strconv.FormatInt(number, 10)
}

// requestStatus is a status's data-status value and its words.
func requestStatus(text requestText, status string) (string, string) {
	switch status {
	case store.HelpCenterRequestAwaiting:
		return "awaiting", text.StatusAwaiting
	case store.HelpCenterRequestResolved:
		return "resolved", text.StatusResolved
	case store.HelpCenterRequestClosed:
		return "closed", text.StatusClosed
	}
	return "open", text.StatusOpen
}

// myRequest is one request of the address signed in: a number of anyone else's is the same 404 as one
// that does not exist.
func (s *Site) myRequest(response http.ResponseWriter, request *http.Request, v view, number int64) {
	address, err := s.signedInAs(request, v)
	if err != nil {
		s.writeError(response, err)
		return
	}
	if address == "" {
		seeOther(response, request, v.root+requestsPath)
		return
	}
	detail, found, err := s.config.Store.MyRequestByNumber(request.Context(), v.site.WorkspaceID, v.site.HelpCenterID, v.site.Primary, address, number)
	if err != nil {
		s.writeError(response, err)
		return
	}
	if !found {
		s.writeRequestMissing(response, v)
		return
	}
	text := requestTextFor(v.locale())
	status, label := requestStatus(text, detail.Status)
	shown := &requestDetail{Subject: detail.Subject, Status: status, StatusLabel: label,
		Meta: requestRef(detail.Number, detail.DisplayRef) + " · " + fmt.Sprintf(text.Opened, detail.CreatedAt.UTC().Format(v.text.DateFormat))}
	for _, message := range detail.Messages {
		shownMessage := requestMessage{From: "team", Author: message.Author, Body: message.Body, Files: message.Files,
			At: message.At.UTC().Format(v.text.DateFormat) + ", " + message.At.UTC().Format("15:04") + " UTC", AtISO: message.At.UTC().Format(time.RFC3339)}
		if message.FromCustomer {
			shownMessage.From, shownMessage.Author = "you", text.You
		}
		if shownMessage.Author == "" {
			shownMessage.Author = v.title()
		}
		if len(message.Files) > 0 {
			shownMessage.FilesNote = text.FilesTeam
			if message.FromCustomer {
				shownMessage.FilesNote = text.FilesYou
			}
		}
		shown.Messages = append(shown.Messages, shownMessage)
	}
	form := &requestPage{SignedIn: address, SignOutURL: v.root + requestSignOut, Detail: shown}
	if request.URL.Query().Get("confirmed") == "1" {
		form.Confirmed = fmt.Sprintf(text.ConfirmedTeam, v.title())
	}
	data := s.requestData(v, detail.Subject, "requests", form)
	data.Crumbs = []link{{Name: v.text.Home, URL: v.home}, {Name: text.MyRequests, URL: v.root + requestsPath}}
	s.writeRequestPage(response, request, http.StatusOK, "request", data)
}

// requestIcon is the outline of a notice page's icon.
func requestIcon(name string) template.HTML {
	switch name {
	case "mail":
		return `<rect x="2" y="4" width="20" height="16" rx="2"/><path d="m22 7-10 6L2 7"/>`
	case "check":
		return `<path d="M20 6 9 17l-5-5"/>`
	case "clock":
		return `<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>`
	case "link":
		return `<path d="M10 13a5 5 0 0 0 7.5.5l3-3a5 5 0 0 0-7-7l-1.7 1.7"/><path d="M14 11a5 5 0 0 0-7.5-.5l-3 3a5 5 0 0 0 7 7l1.7-1.7"/>`
	}
	return ""
}
