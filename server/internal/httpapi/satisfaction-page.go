package httpapi

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/satisfaction"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// The customer's page behind the two links of a rating request (#120, docs/user/satisfaction.md):
// /r/<token>, on the server's own address and on the team's custom domains, in the frame of /f/. Opening it records nothing (a mail client's
// link checker opens links too); a button posts the rating and redirects back (post, redirect, get), so a
// reload never sends it again. After it, the customer may add a comment and change the rating until the
// link expires. A team member signed in to the workspace records nothing. A link that no longer works shows
// one page that names no workspace.

const satisfactionPagePath = "/r/{token}"

const satisfactionPageStyle = customerPageStyle + `:root { --danger: #b42318; }
@media (prefers-color-scheme: dark) { :root { --danger: #ff8a80; } }
.helpful-form button.choice { background: var(--text); border-color: var(--text); color: var(--card); font-weight: 600; }
.helpful-form button.choice:hover { opacity: .9; }
.comment { display: grid; gap: .5rem; margin: 1.5rem 0 0; }
.comment label { font-weight: 600; }
.comment textarea { width: 100%; min-height: 7rem; padding: .625rem .75rem; border: 1px solid var(--muted); border-radius: 8px; background: var(--card);
  color: var(--text); font: inherit; resize: vertical; }
.comment textarea:focus-visible, .secondary a:focus-visible, .secondary button:focus-visible { outline: 2px solid var(--text); outline-offset: 2px; }
.comment textarea[aria-invalid="true"] { border-color: var(--danger); border-width: 2px; }
.hint { color: var(--muted); font-size: .875rem; }
.error { color: var(--danger); font-size: .875rem; font-weight: 600; }
.comment button { justify-self: start; min-height: 2.75rem; padding: 0 1rem; border: 1px solid var(--text); border-radius: 8px; background: var(--text);
  color: var(--card); font: inherit; font-weight: 600; cursor: pointer; }
.quote { margin: 1.25rem 0 0; border-left: 3px solid var(--line); padding: 0 0 0 .875rem; white-space: pre-wrap; }
.secondary { display: flex; flex-wrap: wrap; align-items: center; gap: .25rem 1.25rem; margin: 1.5rem 0 0; border-top: 1px solid var(--line);
  padding-top: 1rem; color: var(--muted); font-size: .9375rem; }
.secondary form { display: contents; }
.secondary a, .secondary button { display: inline-flex; align-items: center; min-height: 2.75rem; padding: 0; border: 0; background: none; color: var(--text);
  font: inherit; text-decoration: underline; text-underline-offset: 3px; cursor: pointer; }
.secondary p { flex-basis: 100%; }
@media (max-width: 30rem) { .comment button { justify-self: stretch; } .notice { padding: 1.25rem 1rem; } }
`

var satisfactionPage = template.Must(template.New("satisfaction").Parse(`<!doctype html>
<html lang="{{.Lang}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex"><title>{{.Title}}{{if .Team}} · {{.Team}}{{end}}</title>
<style>
{{.Style}}</style></head>
<body><main class="wrap">{{if .Team}}<p class="team">{{.Team}}</p>{{end}}<section class="notice">
<h1 id="rating-title">{{.Title}}</h1><p{{if .Status}} role="status"{{end}}>{{.Body}}</p>
{{if .Buttons}}<form class="helpful-form" method="post" aria-labelledby="rating-title">{{range .Buttons}}<button type="submit" name="v" value="{{.Value}}"{{if .Choice}} class="choice"{{end}}{{if .First}} autofocus{{end}}>{{.Label}}</button>{{end}}</form>{{end}}
{{with .Quote}}<p class="quote">{{.}}</p>{{end}}
{{with .Comment}}<form class="comment" method="post" aria-labelledby="rating-title"><input type="hidden" name="v" value="{{.Rating}}">
<label for="rating-comment">{{.Label}}</label>
<textarea id="rating-comment" name="comment" rows="4" maxlength="1000" aria-describedby="{{if .Error}}rating-error {{end}}rating-hint"{{if .Error}} aria-invalid="true"{{end}}>{{.Text}}</textarea>
{{if .Error}}<p id="rating-error" class="error">{{.Error}}</p>{{end}}<p id="rating-hint" class="hint">{{.Hint}}</p>
<button type="submit">{{.Button}}</button></form>{{end}}
{{if .Secondary}}<div class="secondary">{{with .Edit}}<a href="{{.Href}}">{{.Label}}</a>{{end}}{{with .Keep}}<a href="{{.Href}}">{{.Label}}</a>{{end}}{{with .Change}}<form method="post"><button type="submit" name="v" value="{{.Value}}">{{.Label}}</button></form>{{end}}{{with .Open}}<a href="{{.Href}}">{{.Label}}</a>{{end}}{{with .Reply}}<p>{{.}}</p>{{end}}</div>{{end}}
</section></main></body></html>`))

type ratingButton struct {
	Value, Label  string
	First, Choice bool
}

type ratingLink struct{ Href, Label string }

type ratingComment struct {
	Rating, Label, Text, Error, Hint, Button string
}

type ratingView struct {
	Style                   template.CSS
	Lang, Team, Title, Body string
	Status                  bool
	Buttons                 []ratingButton
	Quote                   string
	Comment                 *ratingComment
	Secondary               bool
	Edit, Keep, Open        *ratingLink
	Change                  *ratingButton
	Reply                   string
}

// ratingAsk is what the page is asked to show: the rating the link named (v), right after a rating (done) or
// a comment (saved), the comment form to edit (edit), and a comment refused as too long (typed, length).
type ratingAsk struct {
	v                   string
	done, saved, edit   bool
	typed               string
	tooLong, teamMember bool
}

func (a *API) getSatisfactionPage(response http.ResponseWriter, request *http.Request) {
	if a.movedCustomerLink(response, request, a.store.SatisfactionLinkWorkspace) {
		return
	}
	page, err := a.store.SatisfactionPageOf(request.Context(), request.PathValue("token"), a.now())
	query := request.URL.Query()
	a.writeSatisfactionPage(response, request, page, err, ratingAsk{v: query.Get("v"), done: query.Get("done") != "", saved: query.Get("saved") != "",
		edit: query.Get("edit") != ""})
}

func (a *API) postSatisfactionPage(response http.ResponseWriter, request *http.Request) {
	if a.movedCustomerLink(response, request, a.store.SatisfactionLinkWorkspace) {
		return
	}
	request.Body = http.MaxBytesReader(response, request.Body, 16<<10)
	if err := request.ParseForm(); err != nil {
		http.Error(response, "Send v=good or v=bad, and a comment of at most 1000 characters.", http.StatusBadRequest)
		return
	}
	in := store.RatingInput{Rating: request.PostForm.Get("v")}
	if in.Rating != store.RatingGood && in.Rating != store.RatingBad {
		http.Error(response, "Send v=good or v=bad.", http.StatusBadRequest)
		return
	}
	if values, ok := request.PostForm["comment"]; ok && len(values) > 0 {
		in.Comment = &values[0]
	}
	// A team member signed in to the workspace is not its customer (a rating request quoted in a customer's
	// reply shows them the links).
	if cookie, err := request.Cookie(sessionCookie); err == nil {
		if who, err := a.auth.Authenticate(request.Context(), cookie.Value, true); err == nil {
			in.SignedInTo = who.Workspace.ID
		}
	}
	token := request.PathValue("token")
	page, err := a.store.RecordSatisfaction(request.Context(), token, in, a.now())
	switch {
	case errors.Is(err, store.ErrSatisfactionCommentTooLong):
		page, err = a.store.SatisfactionPageOf(request.Context(), token, a.now())
		a.writeSatisfactionPage(response, request, page, err, ratingAsk{typed: *in.Comment, tooLong: true})
		return
	case errors.Is(err, store.ErrSatisfactionTeamMember):
		// Nothing was recorded: the page is read again for the team's name and the conversation.
		page, err = a.store.SatisfactionPageOf(request.Context(), token, a.now())
		a.writeSatisfactionPage(response, request, page, err, ratingAsk{teamMember: true})
		return
	case err != nil:
		a.writeSatisfactionPage(response, request, page, err, ratingAsk{})
		return
	}
	next := "?done=1"
	if in.Comment != nil {
		next = "?saved=1"
	}
	http.Redirect(response, request, request.URL.Path+next, http.StatusSeeOther)
}

func (a *API) writeSatisfactionPage(response http.ResponseWriter, request *http.Request, page store.SatisfactionPage, err error, ask ratingAsk) {
	setCustomerPageHeaders(response.Header())
	status := http.StatusOK
	lang := satisfaction.KeyFor(page.Locale)
	words := satisfaction.TextFor(lang)
	view := ratingView{Style: satisfactionPageStyle, Lang: lang, Team: page.WorkspaceName}
	good, bad := page.Rating == store.RatingGood, page.Rating == store.RatingBad
	ratedBody := words.RatedGood
	if bad {
		ratedBody = words.RatedBad
	}
	other := ratingButton{Value: store.RatingBad, Label: words.ChangeBad}
	if bad {
		other = ratingButton{Value: store.RatingGood, Label: words.ChangeGood}
	}
	commentForm := func(text, button string) *ratingComment {
		form := &ratingComment{Rating: page.Rating, Label: words.LabelGood, Text: text, Hint: words.Hint, Button: button}
		if bad {
			form.Label = words.LabelBad
		}
		return form
	}
	thanks := words.ThanksGood
	if bad {
		thanks = words.ThanksBad
	}
	switch {
	case errors.Is(err, store.ErrSatisfactionLinkGone):
		// Unknown, expired or rotated: one page, in the reader's language, naming no workspace.
		status, lang = http.StatusNotFound, satisfaction.FromAcceptLanguage(request.Header.Get("Accept-Language"))
		words = satisfaction.TextFor(lang)
		view = ratingView{Style: satisfactionPageStyle, Lang: lang, Title: words.ExpiredTitle, Body: words.ExpiredBody}
	case err != nil:
		writeInternalError(response, err)
		return
	case ask.teamMember:
		status = http.StatusForbidden
		view.Title, view.Body = fmt.Sprintf(words.TeamTitle, page.WorkspaceName), words.TeamBody
		view.Secondary, view.Open = true, &ratingLink{Href: "/conversations/" + url.PathEscape(page.ConversationID), Label: words.OpenConversation}
	case !good && !bad:
		view.Title, view.Body = words.AskTitle, fmt.Sprintf(words.About, subjectShown(page.Subject))
		yes, no := ratingButton{Value: store.RatingGood, Label: words.Good}, ratingButton{Value: store.RatingBad, Label: words.Bad}
		// The rating the customer's link named comes first, filled, with the focus.
		switch ask.v {
		case store.RatingBad:
			no.First, no.Choice = true, true
			view.Buttons = []ratingButton{no, yes}
		case store.RatingGood:
			yes.First, yes.Choice = true, true
			view.Buttons = []ratingButton{yes, no}
		default:
			yes.First = true
			view.Buttons = []ratingButton{yes, no}
		}
	case ask.tooLong:
		status = http.StatusBadRequest
		view.Title, view.Body = thanks, ratedBody
		form := commentForm(ask.typed, words.SendComment)
		form.Error = fmt.Sprintf(words.TooLong, utf8.RuneCountInString(strings.TrimSpace(store.SatisfactionCommentText(ask.typed))))
		view.Comment = form
		view.Secondary, view.Change, view.Reply = true, &other, words.ReplyLine
	case (ask.v == store.RatingGood && bad || ask.v == store.RatingBad && good) && !ask.done && !ask.saved:
		// The link names the other rating than the one given: offer to change it, never change it by opening.
		named := ratingButton{Value: ask.v, Label: words.ChangeGood, First: true, Choice: true}
		keep := &ratingLink{Href: request.URL.Path, Label: words.KeepBad}
		view.Title, view.Body = words.YouRatedBad, words.AskChangeGood
		if good {
			named.Label, keep.Label = words.ChangeBad, words.KeepGood
			view.Title, view.Body = words.YouRatedGood, words.AskChangeBad
		}
		view.Buttons = []ratingButton{named}
		view.Secondary, view.Keep = true, keep
	case page.Comment != "" && !ask.edit:
		view.Title, view.Body, view.Status = thanks, ratedBody+" "+fmt.Sprintf(words.CanRead, page.WorkspaceName), ask.saved
		view.Quote = page.Comment
		view.Secondary, view.Edit, view.Change, view.Reply = true, &ratingLink{Href: request.URL.Path + "?edit=1", Label: words.EditComment}, &other, words.ReplyLine
	default:
		view.Title, view.Body, view.Status = thanks, ratedBody, ask.done
		button := words.SendComment
		if page.Comment != "" {
			button = words.SaveComment
		}
		view.Comment = commentForm(page.Comment, button)
		view.Secondary, view.Change, view.Reply = true, &other, words.ReplyLine
	}
	var body bytes.Buffer
	if err := satisfactionPage.Execute(&body, view); err != nil {
		writeInternalError(response, err)
		return
	}
	response.WriteHeader(status)
	_, _ = response.Write(body.Bytes())
}
