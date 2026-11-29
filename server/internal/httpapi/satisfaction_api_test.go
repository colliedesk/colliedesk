package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/emailoutbox"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Customer ratings after a resolve (#120, docs/user/satisfaction.md).

// ratingDesk is two workspaces with an email channel each, on a server with a public address and a clock
// the test moves.
type ratingDesk struct {
	api              http.Handler
	service          *auth.Service
	pool             *pgxpool.Pool
	mu               *sync.Mutex
	now              *time.Time
	adminA, adminB   string
	secretA, secretB string
	workspaceA       string
	mails            int
}

func newRatingDesk(t *testing.T, configure ...func(*httpapi.Config)) *ratingDesk {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	d := &ratingDesk{mu: &sync.Mutex{}, now: &now}
	d.api, d.service, d.pool, _ = testAPIWithConfig(t, func(config *httpapi.Config) {
		config.Now = func() time.Time {
			d.mu.Lock()
			defer d.mu.Unlock()
			return *d.now
		}
		for _, change := range configure {
			change(config)
		}
	})
	d.adminA = createSession(t, d.api, d.service, "Rating Desk A", "admin@rating-a.example.com")
	d.adminB = createSession(t, d.api, d.service, "Rating Desk B", "admin@rating-b.example.com")
	d.secretA = connectEmail(t, d.api, d.adminA, "support@rating-a.example.com")
	d.secretB = connectEmail(t, d.api, d.adminB, "support@rating-b.example.com")
	d.workspaceA = workspaceID(t, d.api, d.adminA)
	return d
}

func (d *ratingDesk) store() *store.Store { return d.api.(*httpapi.Server).Store() }

func (d *ratingDesk) clock() time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	return *d.now
}

func (d *ratingDesk) wait(by time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	*d.now = d.now.Add(by)
}

// answered is a conversation a customer of the workspace (secret) wrote and the team answered.
func (d *ratingDesk) answered(t *testing.T, admin, secret, subject string) string {
	t.Helper()
	d.mails++
	to := "support@rating-a.example.com"
	if secret == d.secretB {
		to = "support@rating-b.example.com"
	}
	result := inboundOK(t, d.api, secret, mail([]string{fmt.Sprintf("From: Ada Lovelace <ada%d@customer.example>", d.mails), "To: " + to,
		"Subject: " + subject, fmt.Sprintf("Message-ID: <rating-%d@customer.example>", d.mails), passingAuth}, "My order never arrived."))
	reply(t, d.api, admin, *result.ConversationID, "It is on its way, here is the tracking link.")
	return *result.ConversationID
}

func (d *ratingDesk) setStatus(t *testing.T, token, conversation string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	return request(t, d.api, http.MethodPatch, "/api/v1/conversations/"+conversation, body, token, nil)
}

func (d *ratingDesk) resolve(t *testing.T, conversation string) {
	t.Helper()
	if response := d.setStatus(t, d.adminA, conversation, map[string]any{"status": "resolved"}); response.Code != http.StatusOK {
		t.Fatalf("resolve: %d %s", response.Code, response.Body.String())
	}
}

// sendDue runs the rating request worker at the desk's clock.
func (d *ratingDesk) sendDue(t *testing.T) int {
	t.Helper()
	done, err := d.store().SendDueSatisfactionSurveys(context.Background(), d.clock(), 50)
	if err != nil {
		t.Fatal(err)
	}
	return done
}

type surveyRow struct {
	ID, State                   string
	CancelReason, Rating, Agent *string
	Comment, MessageID          *string
	Changed                     bool
}

func (d *ratingDesk) surveys(t *testing.T, conversation string) []surveyRow {
	t.Helper()
	rows, err := d.pool.Query(context.Background(), `SELECT id::text,state,cancel_reason,rating,agent_id::text,comment,message_id::text,changed
		FROM satisfaction_surveys WHERE conversation_id=$1 ORDER BY created_at,id`, conversation)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []surveyRow
	for rows.Next() {
		var row surveyRow
		if err := rows.Scan(&row.ID, &row.State, &row.CancelReason, &row.Rating, &row.Agent, &row.Comment, &row.MessageID, &row.Changed); err != nil {
			t.Fatal(err)
		}
		out = append(out, row)
	}
	return out
}

func (d *ratingDesk) token(t *testing.T, conversation string) string {
	t.Helper()
	rows := d.surveys(t, conversation)
	token, err := d.store().SatisfactionToken(context.Background(), d.workspaceA, rows[len(rows)-1].ID)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func ratingGet(t *testing.T, api http.Handler, token, query string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/r/"+token+query, nil)
	req.Header.Set("Accept-Language", "de-DE,de;q=0.9")
	return serve(api, req)
}

func ratingPost(t *testing.T, api http.Handler, token string, form url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/r/"+token, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return serve(api, req)
}

// R1: a resolve asks the customer an hour later, once; nothing goes before the hour.
func TestAResolveSchedulesOneRatingRequestSentAnHourLater(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Order 4521 never arrived")
	agent := queryString(t, d.pool, `SELECT id::text FROM agents WHERE workspace_id=$1 LIMIT 1`, d.workspaceA)
	if response := d.setStatus(t, d.adminA, conversation, map[string]any{"assignee_id": agent}); response.Code != http.StatusOK {
		t.Fatal(response.Body.String())
	}
	d.resolve(t, conversation)
	rows := d.surveys(t, conversation)
	if len(rows) != 1 || rows[0].State != "scheduled" || rows[0].Agent == nil || *rows[0].Agent != agent {
		t.Fatalf("surveys after resolve = %+v", rows)
	}
	var detail struct {
		Satisfaction *struct {
			State string    `json:"state"`
			DueAt time.Time `json:"due_at"`
			Agent *struct {
				Name string `json:"name"`
			} `json:"agent"`
		} `json:"satisfaction"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation, nil, d.adminA, nil), &detail)
	if detail.Satisfaction == nil || detail.Satisfaction.State != "scheduled" || !detail.Satisfaction.DueAt.Equal(d.clock().Add(time.Hour)) ||
		detail.Satisfaction.Agent == nil || detail.Satisfaction.Agent.Name == "" {
		t.Fatalf("conversation satisfaction = %+v", detail.Satisfaction)
	}
	d.wait(59 * time.Minute)
	if sent := d.sendDue(t); sent != 0 {
		t.Fatalf("sent %d before the hour", sent)
	}
	d.wait(2 * time.Minute)
	if sent := d.sendDue(t); sent != 1 {
		t.Fatalf("sent %d after the hour", sent)
	}
	if sent := d.sendDue(t); sent != 0 {
		t.Fatalf("sent %d again", sent)
	}
	rows = d.surveys(t, conversation)
	if len(rows) != 1 || rows[0].State != "sent" || rows[0].MessageID == nil {
		t.Fatalf("surveys after the hour = %+v", rows)
	}
	var messages struct {
		Items []struct {
			ID           string  `json:"id"`
			NoticeKind   *string `json:"notice_kind"`
			Satisfaction *struct {
				State string `json:"state"`
			} `json:"satisfaction"`
		} `json:"items"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation+"/messages", nil, d.adminA, nil), &messages)
	found := false
	for _, item := range messages.Items {
		if item.ID == *rows[0].MessageID {
			found = item.NoticeKind != nil && *item.NoticeKind == "satisfaction_survey" && item.Satisfaction != nil && item.Satisfaction.State == "sent"
		}
	}
	if !found {
		t.Fatalf("the timeline has no rating request: %+v", messages.Items)
	}
	var outbox int
	if err := d.pool.QueryRow(context.Background(), `SELECT count(*) FROM channel_outbox WHERE message_id=$1 AND status='queued'`, *rows[0].MessageID).Scan(&outbox); err != nil {
		t.Fatal(err)
	}
	if outbox != 1 {
		t.Fatalf("outbox rows = %d", outbox)
	}
	// The stored request holds no link: nobody on the team can rate for the customer.
	body := queryString(t, d.pool, `SELECT body FROM messages WHERE id=$1`, *rows[0].MessageID)
	if !strings.Contains(body, "Order 4521 never arrived") || strings.Contains(body, "/r/") || strings.Contains(body, d.token(t, conversation)) {
		t.Fatalf("stored request = %q", body)
	}
	if status := queryString(t, d.pool, `SELECT status FROM conversations WHERE id=$1`, conversation); status != "resolved" {
		t.Fatalf("the request changed the status to %s", status)
	}
}

// R1: reopening, Undo (back to open) or spam before the hour sends nothing; resolved→closed keeps it.
func TestAReopenOrUndoBeforeTheHourSendsNothing(t *testing.T) {
	d := newRatingDesk(t)
	reopened := d.answered(t, d.adminA, d.secretA, "Reopened")
	d.resolve(t, reopened)
	if response := d.setStatus(t, d.adminA, reopened, map[string]any{"status": "open"}); response.Code != http.StatusOK {
		t.Fatal(response.Body.String())
	}
	closed := d.answered(t, d.adminA, d.secretA, "Closed after")
	d.resolve(t, closed)
	if response := d.setStatus(t, d.adminA, closed, map[string]any{"status": "closed"}); response.Code != http.StatusOK {
		t.Fatal(response.Body.String())
	}
	// The customer writing again reopens it too.
	again := d.answered(t, d.adminA, d.secretA, "Customer wrote again")
	d.resolve(t, again)
	inboundOK(t, d.api, d.secretA, mail([]string{"From: Ada Lovelace <ada3@customer.example>", "To: support@rating-a.example.com",
		"Subject: Re: Customer wrote again", "Message-ID: <rating-again@customer.example>", "In-Reply-To: <rating-3@customer.example>", passingAuth}, "Still broken."))
	d.wait(2 * time.Hour)
	d.sendDue(t)
	if rows := d.surveys(t, reopened); len(rows) != 1 || rows[0].State != "cancelled" || *rows[0].CancelReason != "reopened" {
		t.Fatalf("reopened = %+v", rows)
	}
	if rows := d.surveys(t, closed); len(rows) != 1 || rows[0].State != "sent" {
		t.Fatalf("resolved then closed = %+v", rows)
	}
	if status := queryString(t, d.pool, `SELECT status FROM conversations WHERE id=$1`, again); status != "open" {
		t.Fatalf("the customer's mail left it %s", status)
	}
	if rows := d.surveys(t, again); len(rows) != 1 || rows[0].State != "cancelled" || *rows[0].CancelReason != "reopened" {
		t.Fatalf("customer wrote again = %+v", rows)
	}
	// Spam cancels it too.
	spam := d.answered(t, d.adminA, d.secretA, "Spam later")
	d.resolve(t, spam)
	wantResponse(t, request(t, d.api, http.MethodPut, "/api/v1/conversations/spam", map[string]any{"ids": []string{spam}, "spam": true}, d.adminA, nil), http.StatusOK, "")
	if rows := d.surveys(t, spam); len(rows) != 1 || rows[0].State != "cancelled" || *rows[0].CancelReason != "not_asked" {
		t.Fatalf("spam = %+v", rows)
	}
}

// R1 and P6: closing a resolved conversation asks no second rating.
func TestClosingAResolvedConversationAsksNoSecondRating(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Resolved then closed")
	d.resolve(t, conversation)
	d.setStatus(t, d.adminA, conversation, map[string]any{"status": "closed"})
	if rows := d.surveys(t, conversation); len(rows) != 1 || rows[0].State != "scheduled" {
		t.Fatalf("surveys = %+v", rows)
	}
}

// R1: a quiet resolve (notify false) asks nothing.
func TestAQuietResolveAsksNoRating(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Quiet")
	if response := d.setStatus(t, d.adminA, conversation, map[string]any{"status": "resolved", "notify": false}); response.Code != http.StatusOK {
		t.Fatal(response.Body.String())
	}
	if rows := d.surveys(t, conversation); len(rows) != 0 {
		t.Fatalf("surveys = %+v", rows)
	}
}

// R1: a bulk resolve asks each conversation once and counts them as told.
func TestABulkResolveAsksEachConversationOnce(t *testing.T) {
	d := newRatingDesk(t)
	first, second := d.answered(t, d.adminA, d.secretA, "Bulk one"), d.answered(t, d.adminA, d.secretA, "Bulk two")
	var result struct {
		Updated int `json:"updated"`
		Told    int `json:"told"`
	}
	response := request(t, d.api, http.MethodPatch, "/api/v1/conversations", map[string]any{"ids": []string{first, second}, "changes": map[string]any{"status": "resolved"}}, d.adminA, nil)
	decode(t, response, &result)
	if response.Code != http.StatusOK || result.Updated != 2 || result.Told != 2 {
		t.Fatalf("bulk = %d %s", response.Code, response.Body.String())
	}
	request(t, d.api, http.MethodPatch, "/api/v1/conversations", map[string]any{"ids": []string{first, second}, "changes": map[string]any{"status": "resolved"}}, d.adminA, nil)
	for _, id := range []string{first, second} {
		if rows := d.surveys(t, id); len(rows) != 1 {
			t.Fatalf("%s surveys = %+v", id, rows)
		}
	}
}

// Two workers running at once send a request once.
func TestTwoWorkersSendARatingRequestOnce(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Two workers")
	d.resolve(t, conversation)
	d.wait(2 * time.Hour)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = d.store().SendDueSatisfactionSurveys(context.Background(), d.clock(), 50)
		}()
	}
	wg.Wait()
	var notices int
	if err := d.pool.QueryRow(context.Background(), `SELECT count(*) FROM messages WHERE conversation_id=$1 AND notice_kind='satisfaction_survey'`, conversation).Scan(&notices); err != nil {
		t.Fatal(err)
	}
	if notices != 1 {
		t.Fatalf("%d requests sent", notices)
	}
}

// R3: who is never asked.
func TestARatingIsAskedOnlyWhen(t *testing.T) {
	d := newRatingDesk(t)
	cases := map[string]func(t *testing.T) string{
		"team started": func(t *testing.T) string {
			contact := create(t, d.api, d.adminA, "/api/v1/contacts", map[string]any{"name": "Jonas", "email": "jonas@customer.example"})
			id := create(t, d.api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "We wrote first"})
			reply(t, d.api, d.adminA, id, "Hello from us.")
			return id
		},
		"no reply": func(t *testing.T) string {
			result := inboundOK(t, d.api, d.secretA, mail([]string{"From: Bo <bo@customer.example>", "To: support@rating-a.example.com",
				"Subject: Unanswered", "Message-ID: <unanswered@customer.example>", passingAuth}, "Hello?"))
			return *result.ConversationID
		},
		"no email": func(t *testing.T) string {
			id := d.answered(t, d.adminA, d.secretA, "No email")
			if _, err := d.pool.Exec(context.Background(), `UPDATE contacts SET email=NULL WHERE id=(SELECT contact_id FROM conversations WHERE id=$1)`, id); err != nil {
				t.Fatal(err)
			}
			return id
		},
		"asked in the last 7 days": func(t *testing.T) string {
			id := d.answered(t, d.adminA, d.secretA, "Asked lately")
			d.resolve(t, id)
			d.wait(2 * time.Hour)
			d.sendDue(t)
			d.setStatus(t, d.adminA, id, map[string]any{"status": "open"})
			return id
		},
		"imported": func(t *testing.T) string {
			id := d.answered(t, d.adminA, d.secretA, "Imported")
			if _, err := d.pool.Exec(context.Background(), `UPDATE conversations SET channel='imported' WHERE id=$1`, id); err != nil {
				t.Fatal(err)
			}
			return id
		},
		"email channel off": func(t *testing.T) string {
			id := d.answered(t, d.adminA, d.secretA, "Channel off")
			if _, err := d.pool.Exec(context.Background(), `UPDATE channels SET enabled=false,disabled_at=now() WHERE workspace_id=$1 AND type='email'`, d.workspaceA); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_, _ = d.pool.Exec(context.Background(), `UPDATE channels SET enabled=true,disabled_at=NULL WHERE workspace_id=$1 AND type='email'`, d.workspaceA)
			})
			return id
		},
		"switched off": func(t *testing.T) string {
			id := d.answered(t, d.adminA, d.secretA, "Switched off")
			wantResponse(t, request(t, d.api, http.MethodPatch, "/api/v1/workspace/satisfaction", map[string]any{"enabled": false}, d.adminA, nil), http.StatusOK, "")
			return id
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			wantResponse(t, request(t, d.api, http.MethodPatch, "/api/v1/workspace/satisfaction", map[string]any{"enabled": true}, d.adminA, nil), http.StatusOK, "")
			id := setup(t)
			before := len(d.surveys(t, id))
			d.resolve(t, id)
			if rows := d.surveys(t, id); len(rows) != before {
				t.Fatalf("asked: %+v", rows)
			}
			var detail struct {
				StatusNotices []string `json:"status_notices"`
				RatingOn      []string `json:"rating_on"`
			}
			d.setStatus(t, d.adminA, id, map[string]any{"status": "open", "notify": false})
			decode(t, request(t, d.api, http.MethodGet, "/api/v1/conversations/"+id, nil, d.adminA, nil), &detail)
			if len(detail.RatingOn) != 0 {
				t.Fatalf("rating_on = %v", detail.RatingOn)
			}
		})
	}
	// An imported conversation, and a server whose address no customer can open.
	t.Run("private origin", func(t *testing.T) {
		local := newRatingDesk(t, func(config *httpapi.Config) { config.Origin = "http://localhost:8080" })
		id := local.answered(t, local.adminA, local.secretA, "Local server")
		local.resolve(t, id)
		if rows := local.surveys(t, id); len(rows) != 0 {
			t.Fatalf("asked on a local server: %+v", rows)
		}
		var me struct {
			Satisfaction struct {
				Enabled       bool    `json:"enabled"`
				Sends         bool    `json:"sends"`
				BlockedReason *string `json:"blocked_reason"`
			} `json:"satisfaction"`
		}
		decode(t, request(t, local.api, http.MethodGet, "/api/v1/auth/me", nil, local.adminA, nil), &me)
		if !me.Satisfaction.Enabled || me.Satisfaction.Sends || me.Satisfaction.BlockedReason == nil || *me.Satisfaction.BlockedReason != "no_public_address" {
			t.Fatalf("me.satisfaction = %+v", me.Satisfaction)
		}
	})
}

// R4: a resolve that asks for a rating writes to the customer: a token without messages:send is refused
// with the way to change it quietly; the conversation says which statuses ask.
func TestResolvingWithARatingNeedsMessagesSend(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Token resolve")
	var detail struct {
		StatusNotices   []string `json:"status_notices"`
		RatingOn        []string `json:"rating_on"`
		MayTellCustomer bool     `json:"may_tell_customer"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation, nil, d.adminA, nil), &detail)
	if strings.Join(detail.RatingOn, ",") != "resolved,closed" || !detail.MayTellCustomer || !strings.Contains(strings.Join(detail.StatusNotices, ","), "resolved") {
		t.Fatalf("detail = %+v", detail)
	}
	var list struct {
		Items []struct {
			ID              string `json:"id"`
			MayTellCustomer bool   `json:"may_tell_customer"`
		} `json:"items"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/conversations", nil, d.adminA, nil), &list)
	for _, item := range list.Items {
		if item.ID == conversation && !item.MayTellCustomer {
			t.Fatal("the list says resolving tells nobody")
		}
	}
	draft := customToken(t, d.api, d.adminA, "Drafter", "conversations:read", "conversations:update")
	response := d.setStatus(t, draft, conversation, map[string]any{"status": "resolved"})
	if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), "permission_missing") || !strings.Contains(response.Body.String(), "notify: false") ||
		!strings.Contains(response.Body.String(), "rating request") {
		t.Fatalf("draft token resolve = %d %s", response.Code, response.Body.String())
	}
	if rows := d.surveys(t, conversation); len(rows) != 0 {
		t.Fatalf("refused resolve asked: %+v", rows)
	}
	if response := d.setStatus(t, draft, conversation, map[string]any{"status": "resolved", "notify": false}); response.Code != http.StatusOK {
		t.Fatalf("quiet resolve = %d %s", response.Code, response.Body.String())
	}
	if rows := d.surveys(t, conversation); len(rows) != 0 {
		t.Fatalf("quiet resolve asked: %+v", rows)
	}
	d.setStatus(t, d.adminA, conversation, map[string]any{"status": "open", "notify": false})
	sender := customToken(t, d.api, d.adminA, "Sender", "conversations:read", "conversations:update", "messages:send")
	if response := d.setStatus(t, sender, conversation, map[string]any{"status": "resolved"}); response.Code != http.StatusOK {
		t.Fatalf("send token resolve = %d %s", response.Code, response.Body.String())
	}
	if rows := d.surveys(t, conversation); len(rows) != 1 {
		t.Fatalf("send token resolve asked %+v", rows)
	}
	// Another workspace cannot reach it.
	if response := d.setStatus(t, d.adminB, conversation, map[string]any{"status": "open"}); response.Code != http.StatusNotFound {
		t.Fatalf("other workspace = %d", response.Code)
	}
}

// R2: opening a link records nothing; one press records, a reload does not post again; the customer adds a
// comment, changes the rating; a team member signed in records nothing; a gone link names no workspace.
func TestTheCustomerRatesFromTheLinkAndCanChangeIt(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Refund for order #4521 was charged twice on my card")
	d.resolve(t, conversation)
	d.wait(2 * time.Hour)
	d.sendDue(t)
	token := d.token(t, conversation)

	page := ratingGet(t, d.api, token, "?v=bad")
	body := page.Body.String()
	if page.Code != http.StatusOK || !strings.Contains(body, "How did we do?") || !strings.Contains(body, "Refund for order #4521") ||
		!strings.Contains(body, `value="bad" class="choice" autofocus`) || strings.Index(body, `value="bad"`) > strings.Index(body, `value="good"`) {
		t.Fatalf("page = %d %s", page.Code, body)
	}
	if got := page.Header().Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'none'") {
		t.Fatalf("CSP = %q", got)
	}
	if rows := d.surveys(t, conversation); rows[0].Rating != nil {
		t.Fatalf("opening rated: %+v", rows[0])
	}
	response := ratingPost(t, d.api, token, url.Values{"v": {"bad"}}, nil)
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/r/"+token+"?done=1" {
		t.Fatalf("post = %d %s", response.Code, response.Header().Get("Location"))
	}
	if done := ratingGet(t, d.api, token, "?done=1").Body.String(); !strings.Contains(done, "Thanks for telling us") || !strings.Contains(done, `name="comment"`) ||
		!strings.Contains(done, "What could we do better?") {
		t.Fatalf("after bad = %s", done)
	}
	// A comment of 1000 characters over several lines is kept; 1001 is refused with the reason, and kept typed.
	comment := strings.Repeat("Line one of the comment.\n", 39) + strings.Repeat("x", 1000-25*39)
	if response := ratingPost(t, d.api, token, url.Values{"v": {"bad"}, "comment": {comment + "y"}}, nil); response.Code != http.StatusBadRequest ||
		!strings.Contains(response.Body.String(), "1001") || !strings.Contains(response.Body.String(), `aria-invalid="true"`) {
		t.Fatalf("too long = %d %s", response.Code, response.Body.String())
	}
	if response := ratingPost(t, d.api, token, url.Values{"v": {"bad"}, "comment": {comment}}, nil); response.Code != http.StatusSeeOther ||
		!strings.HasSuffix(response.Header().Get("Location"), "?saved=1") {
		t.Fatalf("comment = %d %s", response.Code, response.Body.String())
	}
	saved := ratingGet(t, d.api, token, "?saved=1").Body.String()
	if !strings.Contains(saved, `class="quote"`) || !strings.Contains(saved, "Line one of the comment.\nLine one") || !strings.Contains(saved, "Rating Desk A can read your comment") {
		t.Fatalf("saved = %s", saved)
	}
	// A link naming the other rating only offers to change it.
	if offer := ratingGet(t, d.api, token, "?v=good").Body.String(); !strings.Contains(offer, "You rated our help Bad") || !strings.Contains(offer, "Keep Bad") {
		t.Fatalf("offer = %s", offer)
	}
	if rows := d.surveys(t, conversation); *rows[0].Rating != "bad" || rows[0].Changed {
		t.Fatalf("opening changed it: %+v", rows[0])
	}
	ratingPost(t, d.api, token, url.Values{"v": {"good"}}, nil)
	if rows := d.surveys(t, conversation); *rows[0].Rating != "good" || !rows[0].Changed || rows[0].Comment == nil || *rows[0].Comment != strings.TrimSpace(comment) {
		t.Fatalf("changed = %+v", rows[0])
	}
	// A team member signed in to the workspace records nothing.
	cookie := &http.Cookie{Name: "colliedesk_session", Value: d.adminA}
	if response := ratingPost(t, d.api, token, url.Values{"v": {"bad"}}, cookie); response.Code != http.StatusForbidden ||
		!strings.Contains(response.Body.String(), "Ratings come from your customers") || !strings.Contains(response.Body.String(), "<h1 id=\"rating-title\">You are signed in to Rating Desk A</h1>") ||
		!strings.Contains(response.Body.String(), `href="/conversations/`+conversation+`"`) {
		t.Fatalf("team member = %d %s", response.Code, response.Body.String())
	}
	if rows := d.surveys(t, conversation); *rows[0].Rating != "good" {
		t.Fatalf("a team member rated: %+v", rows[0])
	}
	// The conversation and its timeline show it; another workspace sees none of it.
	var detail struct {
		Satisfaction struct {
			State   string  `json:"state"`
			Rating  string  `json:"rating"`
			Comment string  `json:"comment"`
			Changed bool    `json:"changed"`
			Message *string `json:"message_id"`
		} `json:"satisfaction"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation, nil, d.adminA, nil), &detail)
	if detail.Satisfaction.State != "rated" || detail.Satisfaction.Rating != "good" || !detail.Satisfaction.Changed || detail.Satisfaction.Message == nil {
		t.Fatalf("conversation = %+v", detail.Satisfaction)
	}
	messages := request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation+"/messages", nil, d.adminA, nil).Body.String()
	if !strings.Contains(messages, `"satisfaction":{`) || !strings.Contains(messages, `"rating":"good"`) {
		t.Fatalf("timeline has no rating: %s", messages)
	}
	if response := request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation, nil, d.adminB, nil); response.Code != http.StatusNotFound {
		t.Fatalf("other workspace reads it: %d", response.Code)
	}
	// Expired: one page, in the reader's language, naming no workspace, the same as an unknown link.
	d.wait(31 * 24 * time.Hour)
	expired, unknown := ratingGet(t, d.api, token, ""), ratingGet(t, d.api, "unknown-token", "")
	if expired.Code != http.StatusNotFound || expired.Body.String() != unknown.Body.String() || strings.Contains(expired.Body.String(), "Rating Desk") ||
		!strings.Contains(expired.Body.String(), "Dieser Link funktioniert nicht mehr") {
		t.Fatalf("expired = %d %s", expired.Code, expired.Body.String())
	}
}

// R2, R11: a token is the request's: the hash of another workspace's request finds nothing here, and a
// feedback link's token is no rating link.
func TestARatingLinkOfAnotherWorkspaceCannotRateThisOne(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Mine")
	d.resolve(t, conversation)
	d.wait(2 * time.Hour)
	d.sendDue(t)
	survey := d.surveys(t, conversation)[0].ID
	workspaceB := workspaceID(t, d.api, d.adminB)
	forged, err := d.store().SatisfactionToken(context.Background(), workspaceB, survey)
	if err != nil {
		t.Fatal(err)
	}
	if response := ratingPost(t, d.api, forged, url.Values{"v": {"bad"}}, nil); response.Code != http.StatusNotFound {
		t.Fatalf("forged = %d", response.Code)
	}
	feedback, err := d.store().AutoAnswerFeedbackToken(context.Background(), d.workspaceA, survey)
	if err != nil {
		t.Fatal(err)
	}
	if response := ratingPost(t, d.api, feedback, url.Values{"v": {"bad"}}, nil); response.Code != http.StatusNotFound {
		t.Fatalf("feedback token = %d", response.Code)
	}
}

// R2: the email carries the two links, the stored message none; a server with no address can send none.
func TestTheRatingEmailCarriesTwoLinksTheTimelineNone(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Email links")
	d.resolve(t, conversation)
	d.wait(2 * time.Hour)
	d.sendDue(t)
	token := d.token(t, conversation)
	relay := &relayStandIn{}
	worker := emailoutbox.New(d.store(), relay, emailoutbox.Options{FromPolicy: email.FromPolicyAny, AppOrigin: testOrigin, Now: d.clock})
	if _, err := worker.ProcessDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	var survey string
	for _, message := range relay.messages {
		if strings.Contains(message, "How did we do?") {
			survey = message
		}
	}
	survey = strings.NewReplacer("=\r\n", "", "=\n", "", "=3D", "=").Replace(survey)
	link := testOrigin + "/r/" + token
	if !strings.Contains(survey, link+"?v=good") || !strings.Contains(survey, link+"?v=bad") || !strings.Contains(survey, "Subject: Re: Email links") ||
		!strings.Contains(survey, "In-Reply-To: <rating-") {
		t.Fatalf("email = %s", survey)
	}
}

// R7: only a workspace updater turns ratings on or off; off cancels the waiting requests and says how many.
func TestTurningRatingsOffCancelsWaitingRequests(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Turned off")
	d.resolve(t, conversation)
	reader := customToken(t, d.api, d.adminA, "Reader", "conversations:read")
	if response := request(t, d.api, http.MethodPatch, "/api/v1/workspace/satisfaction", map[string]any{"enabled": false}, reader, nil); response.Code != http.StatusForbidden ||
		!strings.Contains(response.Body.String(), "workspace:update") {
		t.Fatalf("reader = %d %s", response.Code, response.Body.String())
	}
	wantResponse(t, request(t, d.api, http.MethodPatch, "/api/v1/workspace/satisfaction", map[string]any{}, d.adminA, nil), http.StatusBadRequest, "invalid_request")
	var settings struct {
		Enabled   bool `json:"enabled"`
		Sends     bool `json:"sends"`
		Cancelled int  `json:"cancelled"`
	}
	decode(t, request(t, d.api, http.MethodPatch, "/api/v1/workspace/satisfaction", map[string]any{"enabled": false}, d.adminA, nil), &settings)
	if settings.Enabled || settings.Sends || settings.Cancelled != 1 {
		t.Fatalf("off = %+v", settings)
	}
	if rows := d.surveys(t, conversation); rows[0].State != "cancelled" || *rows[0].CancelReason != "turned_off" {
		t.Fatalf("surveys = %+v", rows)
	}
	// Another workspace keeps its own setting.
	var me struct {
		Satisfaction struct {
			Enabled bool `json:"enabled"`
			Sends   bool `json:"sends"`
		} `json:"satisfaction"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/auth/me", nil, d.adminB, nil), &me)
	if !me.Satisfaction.Enabled || !me.Satisfaction.Sends {
		t.Fatalf("workspace B = %+v", me.Satisfaction)
	}
}

// R9: the inbox lists conversations by their last rating; another workspace's ratings never match.
func TestConversationsFilterByRating(t *testing.T) {
	d := newRatingDesk(t)
	bad, good, asked := d.answered(t, d.adminA, d.secretA, "Bad one"), d.answered(t, d.adminA, d.secretA, "Good one"), d.answered(t, d.adminA, d.secretA, "Unrated one")
	for _, id := range []string{bad, good, asked} {
		d.resolve(t, id)
	}
	d.wait(2 * time.Hour)
	d.sendDue(t)
	ratingPost(t, d.api, d.token(t, bad), url.Values{"v": {"bad"}}, nil)
	ratingPost(t, d.api, d.token(t, good), url.Values{"v": {"good"}}, nil)
	ids := func(token, query string) string {
		var page struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		}
		response := request(t, d.api, http.MethodGet, "/api/v1/conversations?"+query, nil, token, nil)
		if response.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", query, response.Code, response.Body.String())
		}
		decode(t, response, &page)
		var out []string
		for _, item := range page.Items {
			out = append(out, item.ID)
		}
		return strings.Join(out, ",")
	}
	if got := ids(d.adminA, "satisfaction=bad"); got != bad {
		t.Fatalf("bad = %s", got)
	}
	if got := ids(d.adminA, "satisfaction=unrated"); got != asked {
		t.Fatalf("unrated = %s", got)
	}
	if got := ids(d.adminA, "satisfaction=good,bad&rated_after="+url.QueryEscape(d.clock().Add(-time.Minute).Format(time.RFC3339))); len(strings.Split(got, ",")) != 2 {
		t.Fatalf("rated = %s", got)
	}
	if got := ids(d.adminB, "satisfaction=asked"); got != "" {
		t.Fatalf("another workspace = %s", got)
	}
	wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/conversations?satisfaction=meh", nil, d.adminA, nil), http.StatusBadRequest, "invalid_request")
	// A saved view keeps the filter.
	view := request(t, d.api, http.MethodPost, "/api/v1/saved-views", map[string]any{"name": "Bad ratings", "scope": "shared",
		"filters": map[string]any{"satisfaction": []string{"bad"}}}, d.adminA, nil)
	if view.Code != http.StatusCreated || !strings.Contains(view.Body.String(), `"satisfaction":["bad"]`) {
		t.Fatalf("saved view = %d %s", view.Code, view.Body.String())
	}
}

// R10: the export carries the requests and ratings, never the link's token.
func TestExportCarriesRatings(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Exported")
	d.resolve(t, conversation)
	d.wait(2 * time.Hour)
	d.sendDue(t)
	token := d.token(t, conversation)
	ratingPost(t, d.api, token, url.Values{"v": {"bad"}, "comment": {"Too slow.\nSecond line."}}, nil)
	files := unzip(t, request(t, d.api, http.MethodGet, "/api/v1/export", nil, d.adminA, nil).Body.Bytes())
	lines := ndjsonLines(t, files["satisfaction-surveys.ndjson"])
	if len(lines) != 1 || lines[0]["rating"] != "bad" || lines[0]["comment"] != "Too slow.\nSecond line." || lines[0]["conversation_id"] != conversation ||
		lines[0]["token_hash"] != nil {
		t.Fatalf("export = %v", lines)
	}
	if strings.Contains(string(files["satisfaction-surveys.ndjson"]), token) {
		t.Fatal("the export holds the link's token")
	}
	other := unzip(t, request(t, d.api, http.MethodGet, "/api/v1/export", nil, d.adminB, nil).Body.Bytes())
	if lines := ndjsonLines(t, other["satisfaction-surveys.ndjson"]); len(lines) != 0 {
		t.Fatalf("workspace B exports %v", lines)
	}
}

// R6: Reports count the requests sent in each window and the last rating of each, in total and per team
// member assigned when it was resolved (unassigned last); a rate needs 5 ratings; every number opens its
// conversations, a team member's too; another workspace's ratings never count.
func TestResultsSumRatingsPerAgentAndWindow(t *testing.T) {
	d := newRatingDesk(t)
	agent := queryString(t, d.pool, `SELECT id::text FROM agents WHERE workspace_id=$1 LIMIT 1`, d.workspaceA)
	var assigned, unassigned []string
	for i := range 8 {
		id := d.answered(t, d.adminA, d.secretA, fmt.Sprintf("Results %d", i))
		if i < 6 {
			d.setStatus(t, d.adminA, id, map[string]any{"assignee_id": agent})
			assigned = append(assigned, id)
		} else {
			unassigned = append(unassigned, id)
		}
		d.resolve(t, id)
	}
	d.wait(2 * time.Hour)
	d.sendDue(t)
	for i, id := range append(append([]string{}, assigned...), unassigned...) {
		rating := "good"
		if i == 5 || i >= 6 {
			rating = "bad"
		}
		// A first answer the customer changed counts as the last one.
		if i == 0 {
			ratingPost(t, d.api, d.token(t, id), url.Values{"v": {"bad"}}, nil)
		}
		ratingPost(t, d.api, d.token(t, id), url.Values{"v": {rating}}, nil)
	}
	// The worker measures at the real time: the requests were sent before it, the first ten days ago.
	if _, err := d.pool.Exec(context.Background(), `UPDATE satisfaction_surveys SET sent_at=now()-interval '1 hour',rated_at=now()-interval '30 minutes' WHERE workspace_id=$1`, d.workspaceA); err != nil {
		t.Fatal(err)
	}
	if _, err := d.pool.Exec(context.Background(), `UPDATE satisfaction_surveys SET sent_at=now()-interval '10 days' WHERE conversation_id=$1`, assigned[1]); err != nil {
		t.Fatal(err)
	}
	other := d.answered(t, d.adminB, d.secretB, "Other workspace")
	request(t, d.api, http.MethodPatch, "/api/v1/conversations/"+other, map[string]any{"status": "resolved"}, d.adminB, nil)
	runResultsWorker(t, d.pool)
	type agentRow struct {
		Agent *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"agent"`
		Asked, Rated, Good, Bad int
		Rate                    *float64 `json:"rate"`
	}
	var page struct {
		Current struct {
			ID      string `json:"id"`
			Windows map[string]struct {
				Satisfaction *struct {
					Asked, Rated, Good, Bad int
					Rate                    *float64   `json:"rate"`
					ResponseRate            *float64   `json:"response_rate"`
					ByAgent                 []agentRow `json:"by_agent"`
				} `json:"satisfaction"`
			} `json:"windows"`
		} `json:"current"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/results", nil, d.adminA, nil), &page)
	month, week := page.Current.Windows["30d"].Satisfaction, page.Current.Windows["7d"].Satisfaction
	if month == nil || month.Asked != 8 || month.Good != 5 || month.Bad != 3 || month.Rate == nil || *month.Rate != 5.0/8 || month.ResponseRate == nil || *month.ResponseRate != 1 {
		t.Fatalf("30d = %+v", month)
	}
	if week == nil || week.Asked != 7 || week.Good != 4 {
		t.Fatalf("7d = %+v", week)
	}
	if len(month.ByAgent) != 2 || month.ByAgent[0].Agent == nil || month.ByAgent[0].Agent.ID != agent || month.ByAgent[0].Asked != 6 ||
		month.ByAgent[0].Rate == nil || month.ByAgent[1].Agent != nil || month.ByAgent[1].Bad != 2 || month.ByAgent[1].Rate != nil {
		t.Fatalf("by agent = %+v", month.ByAgent)
	}
	list := func(token, metric string) []string {
		var result struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		}
		response := request(t, d.api, http.MethodGet, "/api/v1/conversations?result="+page.Current.ID+":"+metric, nil, token, nil)
		if response.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", metric, response.Code, response.Body.String())
		}
		decode(t, response, &result)
		var ids []string
		for _, item := range result.Items {
			ids = append(ids, item.ID)
		}
		return ids
	}
	if got := list(d.adminA, "30d.satisfaction_bad"); len(got) != 3 {
		t.Fatalf("bad = %v", got)
	}
	if got := list(d.adminA, "30d.satisfaction_bad.unassigned"); len(got) != 2 {
		t.Fatalf("bad unassigned = %v", got)
	}
	if got := list(d.adminA, "30d.satisfaction_good."+agent); len(got) != 5 {
		t.Fatalf("good of the agent = %v", got)
	}
	if got := list(d.adminA, "7d.satisfaction_rated"); len(got) != 7 {
		t.Fatalf("rated 7d = %v", got)
	}
	wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/conversations?result="+page.Current.ID+":30d.satisfaction_bad.someone", nil, d.adminA, nil),
		http.StatusBadRequest, "invalid_request")
	if response := request(t, d.api, http.MethodGet, "/api/v1/conversations?result="+page.Current.ID+":30d.satisfaction_bad", nil, d.adminB, nil); response.Code == http.StatusOK &&
		strings.Contains(response.Body.String(), assigned[5]) {
		t.Fatal("another workspace opens the number")
	}
	var otherPage struct {
		Current struct {
			Windows map[string]struct {
				Satisfaction *struct{ Asked int } `json:"satisfaction"`
			} `json:"windows"`
		} `json:"current"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/results", nil, d.adminB, nil), &otherPage)
	if s := otherPage.Current.Windows["30d"].Satisfaction; s == nil || s.Asked != 0 {
		t.Fatalf("workspace B = %+v", s)
	}
}

// R2: a browser sends the line breaks of the comment as CRLF; 1000 characters as the text area counts
// them (one each) are kept.
func TestACommentOfAThousandCharactersWithLineBreaksIsKept(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "CRLF")
	d.resolve(t, conversation)
	d.wait(2 * time.Hour)
	d.sendDue(t)
	token := d.token(t, conversation)
	ratingPost(t, d.api, token, url.Values{"v": {"bad"}}, nil)
	line := strings.Repeat("x", 24)
	comment := strings.Repeat(line+"\r\n", 39) + strings.Repeat("y", 1000-25*39)
	if response := ratingPost(t, d.api, token, url.Values{"v": {"bad"}, "comment": {comment}}, nil); response.Code != http.StatusSeeOther {
		t.Fatalf("comment = %d %s", response.Code, response.Body.String())
	}
	if rows := d.surveys(t, conversation); rows[0].Comment == nil || len([]rune(*rows[0].Comment)) != 1000 || strings.Contains(*rows[0].Comment, "\r") {
		t.Fatalf("kept = %+v", rows[0])
	}
}

// R1: a request that fails to send waits longer each round and is given up after 5; it never holds up
// the others.
func TestARatingRequestThatFailsDoesNotHoldUpTheOthers(t *testing.T) {
	d := newRatingDesk(t)
	broken, good := d.answered(t, d.adminA, d.secretA, "Broken one"), d.answered(t, d.adminA, d.secretA, "Good one")
	d.resolve(t, broken)
	d.resolve(t, good)
	if _, err := d.pool.Exec(context.Background(), `CREATE FUNCTION test_fail_survey() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.notice_kind='satisfaction_survey' AND NEW.body LIKE '%Broken one%' THEN RAISE EXCEPTION 'broken'; END IF;
			RETURN NEW;
		END $$;
		CREATE TRIGGER test_fail_survey BEFORE INSERT ON messages FOR EACH ROW EXECUTE FUNCTION test_fail_survey()`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = d.pool.Exec(context.Background(), `DROP TRIGGER IF EXISTS test_fail_survey ON messages; DROP FUNCTION IF EXISTS test_fail_survey()`)
	})
	d.wait(2 * time.Hour)
	if _, err := d.store().SendDueSatisfactionSurveys(context.Background(), d.clock(), 50); err == nil {
		t.Fatal("the failure was not reported")
	}
	if rows := d.surveys(t, good); rows[0].State != "sent" {
		t.Fatalf("good = %+v", rows)
	}
	for range 6 {
		d.wait(24 * time.Hour)
		_, _ = d.store().SendDueSatisfactionSurveys(context.Background(), d.clock(), 50)
	}
	if rows := d.surveys(t, broken); rows[0].State != "cancelled" || *rows[0].CancelReason != "not_asked" {
		t.Fatalf("broken = %+v", rows)
	}
}

// R5, P2: a conversation asked twice keeps each answer on its own request; the conversation shows the newest.
func TestAConversationAskedTwiceKeepsBothRatings(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Asked twice")
	d.resolve(t, conversation)
	d.wait(2 * time.Hour)
	d.sendDue(t)
	ratingPost(t, d.api, d.token(t, conversation), url.Values{"v": {"bad"}}, nil)
	d.setStatus(t, d.adminA, conversation, map[string]any{"status": "open"})
	d.wait(8 * 24 * time.Hour)
	reply(t, d.api, d.adminA, conversation, "Fixed it for real this time.")
	d.resolve(t, conversation)
	d.wait(2 * time.Hour)
	d.sendDue(t)
	ratingPost(t, d.api, d.token(t, conversation), url.Values{"v": {"good"}}, nil)
	var messages struct {
		Items []struct {
			Satisfaction *struct {
				Rating string `json:"rating"`
			} `json:"satisfaction"`
		} `json:"items"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation+"/messages", nil, d.adminA, nil), &messages)
	var ratings []string
	for _, item := range messages.Items {
		if item.Satisfaction != nil {
			ratings = append(ratings, item.Satisfaction.Rating)
		}
	}
	if strings.Join(ratings, ",") != "bad,good" {
		t.Fatalf("ratings on the timeline = %v", ratings)
	}
	var detail struct {
		Satisfaction struct {
			Rating string `json:"rating"`
		} `json:"satisfaction"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation, nil, d.adminA, nil), &detail)
	if detail.Satisfaction.Rating != "good" {
		t.Fatalf("conversation = %+v", detail.Satisfaction)
	}
}

// The rating link's token is a secret: the request log keeps the route without it.
func TestTheRequestLogLeavesOutTheRatingToken(t *testing.T) {
	logs := captureLogs(t)
	api, _ := testAPI(t)
	ratingGet(t, api, "SecretRatingToken123", "")
	if strings.Contains(logs.String(), "SecretRatingToken123") {
		t.Fatalf("the log holds the token: %s", logs.String())
	}
}

// A comment with a NUL or bytes that are not UTF-8 (a crafted form) is kept cleaned, never a 500.
func TestACommentWithBytesTheDatabaseRefusesIsKeptCleaned(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Odd bytes")
	d.resolve(t, conversation)
	d.wait(2 * time.Hour)
	d.sendDue(t)
	token := d.token(t, conversation)
	ratingPost(t, d.api, token, url.Values{"v": {"bad"}}, nil)
	for _, comment := range []string{"hi\x00there", "hi\xffthere"} {
		if response := ratingPost(t, d.api, token, url.Values{"v": {"bad"}, "comment": {comment}}, nil); response.Code != http.StatusSeeOther {
			t.Fatalf("%q = %d %s", comment, response.Code, response.Body.String())
		}
		if rows := d.surveys(t, conversation); rows[0].Comment == nil || !strings.HasPrefix(*rows[0].Comment, "hi") || strings.Contains(*rows[0].Comment, "\x00") {
			t.Fatalf("%q kept as %+v", comment, rows[0].Comment)
		}
	}
}

// A request whose email failed asked nobody: Reports leave it out and it does not hold off the next one.
func TestARatingRequestWhoseEmailFailedAskedNobody(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Failed email")
	d.resolve(t, conversation)
	d.wait(2 * time.Hour)
	d.sendDue(t)
	if _, err := d.pool.Exec(context.Background(), `UPDATE channel_outbox SET status='failed',last_error='The email channel is not connected.'
		WHERE message_id=(SELECT message_id FROM satisfaction_surveys WHERE conversation_id=$1)`, conversation); err != nil {
		t.Fatal(err)
	}
	if _, err := d.pool.Exec(context.Background(), `UPDATE satisfaction_surveys SET sent_at=now()-interval '1 hour' WHERE conversation_id=$1`, conversation); err != nil {
		t.Fatal(err)
	}
	runResultsWorker(t, d.pool)
	var page struct {
		Current struct {
			Windows map[string]struct {
				Satisfaction *struct{ Asked int } `json:"satisfaction"`
			} `json:"windows"`
		} `json:"current"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/results", nil, d.adminA, nil), &page)
	if s := page.Current.Windows["30d"].Satisfaction; s == nil || s.Asked != 0 {
		t.Fatalf("asked = %+v", s)
	}
	d.setStatus(t, d.adminA, conversation, map[string]any{"status": "open"})
	d.resolve(t, conversation)
	if rows := d.surveys(t, conversation); len(rows) != 2 || rows[1].State != "scheduled" {
		t.Fatalf("not asked again: %+v", rows)
	}
}
