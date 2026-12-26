package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/autoanswer"
	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// The customer's page behind the two links under a reply AI sent by itself (#281, docs/user/ai.md "AI sends
// by itself"): /f/<token>, on the server's own address and on the team's custom domains. Opening it records nothing (a mail client's link
// checker opens links too); a button posts the answer, and the answer redirects back (post, redirect, get),
// so a reload never sends it again. No script, no other origin; the team's name in the primary help
// center's language. A link that no longer works shows one page that names no workspace.

const feedbackPagePath = "/f/{token}"

// customerPageStyle is the look of the customer's pages the server renders (/f/ and /r/): the system font, light
// and dark, no brand, the scrollbars styled.
const customerPageStyle = `:root { color-scheme: light dark; --bg: #f7f7f5; --card: #ffffff; --text: #1d1d1b; --muted: #5d5d58; --line: #d9d9d4;
  --thumb: rgba(29,29,27,.22); --thumb-hover: rgba(29,29,27,.4); }
@media (prefers-color-scheme: dark) { :root { --bg: #161615; --card: #1f1f1d; --text: #f1f1ee; --muted: #b0b0aa; --line: #3a3a37;
  --thumb: rgba(241,241,238,.2); --thumb-hover: rgba(241,241,238,.38); } }
* { box-sizing: border-box; }
::-webkit-scrollbar { width: 8px; height: 8px; } ::-webkit-scrollbar-track { background: transparent; }
::-webkit-scrollbar-thumb { background: var(--thumb); border-radius: 999px; } ::-webkit-scrollbar-thumb:hover { background: var(--thumb-hover); }
::-webkit-scrollbar-corner { background: transparent; } ::-webkit-scrollbar-button { display: none; }
@supports not selector(::-webkit-scrollbar) { html { scrollbar-width: thin; scrollbar-color: var(--thumb) transparent; } }
body { margin: 0; min-height: 100vh; background: var(--bg); color: var(--text); font: 16px/1.5 system-ui, -apple-system, "Segoe UI", sans-serif; }
.wrap { max-width: 72rem; margin: 0 auto; padding: 3rem 1rem; }
.team { margin: 0 0 1.5rem; color: var(--muted); font-size: .875rem; font-weight: 600; }
.notice { max-width: 40rem; background: var(--card); border: 1px solid var(--line); border-radius: 12px; padding: 1.5rem; overflow-wrap: anywhere; }
h1 { margin: 0 0 .5rem; font-size: 1.375rem; font-weight: 600; line-height: 1.3; }
p { margin: 0; }
.helpful-form { display: flex; flex-wrap: wrap; gap: .75rem; margin: 1.5rem 0 0; }
.helpful-form button { min-height: 2.75rem; padding: 0 1rem; border: 1px solid var(--line); border-radius: 8px; background: var(--card);
  color: var(--text); font: inherit; cursor: pointer; }
.helpful-form button:hover { border-color: var(--muted); }
.helpful-form button:focus-visible { outline: 2px solid var(--text); outline-offset: 2px; }
@media (max-width: 30rem) { .helpful-form button { flex: 1 1 100%; } }
`

var feedbackPage = template.Must(template.New("feedback").Parse(`<!doctype html>
<html lang="{{.Lang}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex"><title>{{.Title}}{{if .Team}} · {{.Team}}{{end}}</title>
<style>
{{.Style}}</style></head>
<body><main class="wrap">{{if .Team}}<p class="team">{{.Team}}</p>{{end}}<section class="notice">
<h1 id="feedback-title">{{.Title}}</h1><p{{if .Status}} role="status"{{end}}>{{.Body}}</p>
{{if .Buttons}}<form class="helpful-form" method="post" aria-labelledby="feedback-title">{{range .Buttons}}<button type="submit" name="v" value="{{.Value}}"{{if .First}} autofocus{{end}}>{{.Label}}</button>{{end}}</form>{{end}}
</section></main></body></html>`))

type feedbackButton struct {
	Value, Label string
	First        bool
}

type feedbackView struct {
	Style                   template.CSS
	Lang, Team, Title, Body string
	Status                  bool
	Buttons                 []feedbackButton
}

// subjectShown cuts a long subject at 80 characters with "…".
func subjectShown(subject string) string {
	if utf8.RuneCountInString(subject) <= 80 {
		return subject
	}
	return string([]rune(subject)[:80]) + "…"
}

// movedCustomerLink sends a link opened on a team's custom domain to the server's address when it is another
// team's (workspaceOf its token), and reports whether it answered. A link that no longer works stays: its
// page names no workspace.
func (a *API) movedCustomerLink(response http.ResponseWriter, request *http.Request, workspaceOf func(ctx context.Context, token string) (string, error)) bool {
	host, onDomain := helpcenter.CustomerLinkWorkspace(request.Context())
	if !onDomain {
		return false
	}
	workspaceID, err := workspaceOf(request.Context(), request.PathValue("token"))
	if err != nil || workspaceID == host {
		return false // the handler answers a gone link and a failed read itself
	}
	helpcenter.MoveCustomerLink(response, request, a.config.Origin)
	return true
}

func (a *API) getAutoAnswerFeedback(response http.ResponseWriter, request *http.Request) {
	if a.movedCustomerLink(response, request, a.store.FeedbackLinkWorkspace) {
		return
	}
	feedback, err := a.store.AutoAnswerFeedbackOf(request.Context(), request.PathValue("token"), a.now())
	a.writeFeedbackPage(response, request, feedback, err, request.URL.Query().Get("v"), request.URL.Query().Get("done") != "")
}

func (a *API) postAutoAnswerFeedback(response http.ResponseWriter, request *http.Request) {
	if a.movedCustomerLink(response, request, a.store.FeedbackLinkWorkspace) {
		return
	}
	request.Body = http.MaxBytesReader(response, request.Body, 1024)
	verdict := request.PostFormValue("v")
	if verdict != store.FeedbackHelped && verdict != store.FeedbackDidnt {
		http.Error(response, "Send v=helped or v=didnt.", http.StatusBadRequest)
		return
	}
	if _, err := a.store.RecordAutoAnswerFeedback(request.Context(), request.PathValue("token"), verdict, a.now()); err != nil {
		a.writeFeedbackPage(response, request, store.AutoAnswerFeedback{}, err, "", false)
		return
	}
	http.Redirect(response, request, request.URL.Path+"?done=1", http.StatusSeeOther)
}

func (a *API) writeFeedbackPage(response http.ResponseWriter, request *http.Request, f store.AutoAnswerFeedback, err error, asked string, done bool) {
	setCustomerPageHeaders(response.Header())
	status := http.StatusOK
	lang := autoanswer.KeyFor(f.Locale)
	words := autoanswer.TextFor(lang)
	view := feedbackView{Style: customerPageStyle, Lang: lang, Team: f.WorkspaceName}
	switch {
	case errors.Is(err, store.ErrFeedbackLinkGone):
		// Unknown, expired or rotated: one page, in the reader's language, naming no workspace.
		status, lang = http.StatusNotFound, autoanswer.FromAcceptLanguage(request.Header.Get("Accept-Language"))
		words = autoanswer.TextFor(lang)
		view = feedbackView{Style: customerPageStyle, Lang: lang, Title: words.ExpiredTitle, Body: words.ExpiredBody}
	case err != nil:
		writeInternalError(response, err)
		return
	case f.Verdict == store.FeedbackDidnt && !done:
		view.Title, view.Body = words.PersonTitle, fmt.Sprintf(words.Already, f.WorkspaceName)
	case f.Verdict == store.FeedbackDidnt:
		view.Title, view.Body, view.Status = words.PersonTitle, fmt.Sprintf(words.Passed, f.WorkspaceName), true
	case f.Verdict == store.FeedbackHelped:
		view.Title, view.Body, view.Status = words.ThanksTitle, words.ThanksBody, true
		view.Buttons = []feedbackButton{{Value: store.FeedbackDidnt, Label: words.StillNeed}}
	default:
		view.Title, view.Body = words.AskTitle, fmt.Sprintf(words.About, subjectShown(f.Subject))
		yes, no := feedbackButton{Value: store.FeedbackHelped, Label: words.Yes}, feedbackButton{Value: store.FeedbackDidnt, Label: words.No}
		// The answer the customer's link named comes first, with the focus.
		if asked == store.FeedbackDidnt {
			no.First = true
			view.Buttons = []feedbackButton{no, yes}
		} else {
			yes.First = true
			view.Buttons = []feedbackButton{yes, no}
		}
	}
	var page bytes.Buffer
	if err := feedbackPage.Execute(&page, view); err != nil {
		writeInternalError(response, err)
		return
	}
	response.WriteHeader(status)
	_, _ = response.Write(page.Bytes())
}

// setCustomerPageHeaders keeps a customer's page (/f/, /r/) to itself: no script, no other origin, no
// referrer, never cached or indexed.
func setCustomerPageHeaders(header http.Header) {
	header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Cache-Control", "no-store")
	header.Set("X-Robots-Tag", "noindex")
	header.Set("Content-Type", "text/html; charset=utf-8")
}

// listAutoAnswerFeedback answers GET /api/v1/ai/auto-answer/feedback: what customers answered under replies
// AI sent by itself, newest first.
func (a *API) listAutoAnswerFeedback(response http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	verdict := query.Get("verdict")
	if verdict != "" && verdict != store.FeedbackHelped && verdict != store.FeedbackDidnt {
		writeError(response, http.StatusBadRequest, "invalid_request", "verdict is helped or didnt, or left out for both.")
		return
	}
	limit, ok := optionalLimit(response, query.Get("limit"), store.MaxAutoAnswerFeedback)
	if !ok {
		return
	}
	items, err := a.store.AutoAnswerFeedbackList(request.Context(), principal(request).Workspace.ID, verdict, limit)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": items})
}

// optionalLimit reads a limit query value from 1 to most; empty is 0 (the caller's default).
func optionalLimit(response http.ResponseWriter, raw string, most int) (int, bool) {
	if raw == "" {
		return 0, true
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 || limit > most {
		writeError(response, http.StatusBadRequest, "invalid_request", fmt.Sprintf("limit is a whole number from 1 to %d.", most))
		return 0, false
	}
	return limit, true
}
