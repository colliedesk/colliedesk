package freshdesk_test

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// solvedTicket is a resolved (4) or closed (5) Freshdesk ticket of a requester, asked and answered at
// at: what a team brings with years of history.
func solvedTicket(id int, subject string, requester int, status int, at time.Time) map[string]any {
	stamp := at.UTC().Format(time.RFC3339)
	return map[string]any{"id": id, "subject": subject, "status": status, "priority": 1, "source": 1, "spam": false, "deleted": false,
		"requester_id": requester, "responder_id": 101, "company_id": nil, "group_id": nil, "tags": []any{},
		"description": "<p>" + subject + "</p>", "description_text": subject, "attachments": []any{},
		"created_at": stamp, "updated_at": stamp, "cc_emails": []any{}, "fwd_emails": []any{}, "to_emails": []any{}}
}

// addHistory puts a real-shaped history in the fake account: three questions asked again and again in
// the last 90 days (12, 8 and 5 times, with reply and forward prefixes, Vietnamese, and an email address
// and an order number in some subjects), a vague "Help", 15 one-off questions, and an older question
// asked 10 times more than 90 days ago.
func addHistory(env *importEnv) {
	now := time.Now()
	requesters := []int{201, 202, 203}
	next := 100
	add := func(c *fakeChanges, subject string, at time.Time) {
		status := 4
		if next%3 == 0 {
			status = 5
		}
		c.newTickets = append(c.newTickets, solvedTicket(next, subject, requesters[next%len(requesters)], status, at.Add(time.Duration(next)*time.Minute)))
		next++
	}
	env.fake.change(func(c *fakeChanges) {
		password := []string{"Cannot reset my password", "Re: Cannot reset my password", "Fwd: cannot reset my password", "RE: Re: Cannot reset my password",
			"AW: Cannot reset my password", "Cannot reset my password for ana@customer.example"}
		for i := range 12 {
			add(c, password[i%len(password)], now.AddDate(0, 0, -5-i))
		}
		// A customer who writes their own name and company in the subject.
		c.newTickets = append(c.newTickets, solvedTicket(next, "Dan Doe: cannot reset my password", 202, 4, now.AddDate(0, 0, -4).Add(time.Duration(next)*time.Minute)))
		next++
		invoice := []string{"Hoá đơn không đúng số tiền", "Re: Hoá đơn không đúng số tiền", "Hoá đơn không đúng số tiền đơn 44551234"}
		for i := range 8 {
			add(c, invoice[i%len(invoice)], now.AddDate(0, 0, -10-i))
		}
		for i := range 5 {
			add(c, "Refund for a cancelled order", now.AddDate(0, 0, -20-i))
		}
		for i := range 3 {
			add(c, "Help", now.AddDate(0, 0, -30-i))
		}
		oneOff := []string{"Printer offline after update", "Change company logo", "Dark mode request", "API rate limit question", "Delete old workspace",
			"Wrong timezone shown", "Export contacts to spreadsheet", "Two factor codes late", "Mobile app crashes on launch", "Add a second admin",
			"Translate the widget", "Webhook signature mismatch", "Merge duplicate customers", "Holiday opening hours", "Survey email not sent"}
		for i, subject := range oneOff {
			add(c, subject, now.AddDate(0, 0, -40-i))
		}
		for i := range 10 {
			add(c, "Shipping to Canada takes long", now.AddDate(0, 0, -120-i))
		}
	})
}

type importOffer struct {
	status     string
	read       int
	topics     []string
	topicCount []int
}

func readOffer(t *testing.T, env *importEnv) importOffer {
	t.Helper()
	var offer importOffer
	if err := env.pool.QueryRow(context.Background(), `SELECT status, conversations_read FROM kb_import_drafts WHERE workspace_id=$1 ORDER BY created_at DESC LIMIT 1`,
		env.workspaceID).Scan(&offer.status, &offer.read); err != nil {
		t.Fatal(err)
	}
	rows, err := env.pool.Query(context.Background(), `SELECT g.title, t.conversations FROM kb_import_draft_topics t JOIN kb_gaps g ON g.id=t.gap_id
		JOIN kb_import_drafts r ON r.id=t.run_id WHERE r.workspace_id=$1 AND r.id=(SELECT id FROM kb_import_drafts WHERE workspace_id=$1 ORDER BY created_at DESC LIMIT 1)
		ORDER BY t.rank`, env.workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var title string
		var n int
		if err := rows.Scan(&title, &n); err != nil {
			t.Fatal(err)
		}
		offer.topics, offer.topicCount = append(offer.topics, title), append(offer.topicCount, n)
	}
	return offer
}

func groupGaps(t *testing.T, env *importEnv) {
	t.Helper()
	if _, err := store.New(env.pool).BuildKBGaps(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// A full import offers, within the gaps worker's next pass and with no AI, the questions its solved
// conversations of the last 90 days asked most, reply prefixes folded away and customer details masked;
// a question asked only before those 90 days is no topic (#349).
func TestAFreshdeskImportOffersDraftsForItsMostFrequentQuestionsTheSameDay(t *testing.T) {
	env := newImportEnv(t)
	addHistory(env)
	report := env.mustRun(t)
	if report.Status != freshdesk.StatusOK {
		t.Fatalf("import status %s, failures %+v", report.Status, report.Failures)
	}
	if !strings.Contains(report.Markdown(), "Knowledge → Gaps offers drafts") {
		t.Errorf("the report does not say where the drafts are offered:\n%s", report.Markdown())
	}
	if offer := readOffer(t, env); offer.status != "waiting" {
		t.Fatalf("offer after the import = %+v, want it waiting for its topics", offer)
	}
	groupGaps(t, env)
	offer := readOffer(t, env)
	if offer.status != "ready" || offer.read < 44 {
		t.Fatalf("offer = %+v, want ready after reading the 43 solved conversations of 90 days", offer)
	}
	if len(offer.topics) < 3 || !strings.EqualFold(offer.topics[0], "Cannot reset my password") || offer.topicCount[0] != 13 ||
		!strings.HasPrefix(offer.topics[1], "Hoá đơn không đúng số tiền") || offer.topicCount[1] != 8 ||
		offer.topics[2] != "Refund for a cancelled order" || offer.topicCount[2] != 5 {
		t.Fatalf("topics = %q %v, want password (13), invoice (8), refund (5) first", offer.topics, offer.topicCount)
	}
	var named int
	if err := env.pool.QueryRow(context.Background(), `SELECT count(*) FROM kb_gap_signals WHERE workspace_id=$1 AND (text ILIKE '%Dan%' OR text ILIKE '%Doe%')`,
		env.workspaceID).Scan(&named); err != nil || named != 0 {
		t.Errorf("%d signals keep a customer's name (%v)", named, err)
	}
	digits := regexp.MustCompile(`[0-9]{6,}`)
	for _, title := range offer.topics {
		if strings.Contains(title, "@") || digits.MatchString(title) || strings.HasPrefix(strings.ToLower(title), "re:") || strings.HasPrefix(strings.ToLower(title), "fwd:") {
			t.Errorf("topic %q keeps a reply prefix or a customer's detail", title)
		}
		if strings.Contains(title, "Canada") {
			t.Errorf("topic %q was asked only more than 90 days before the import", title)
		}
	}
}

// Running the full import again offers nothing it offered before; undoing the import takes its offers
// away and keeps the articles they drafted, which are the team's now.
func TestASecondFullImportDoesNotOfferTheSameTopicsAgainAndUndoKeepsTheDrafts(t *testing.T) {
	env := newImportEnv(t)
	ctx := context.Background()
	addHistory(env)
	env.mustRun(t)
	groupGaps(t, env)
	first := readOffer(t, env)
	if first.status != "ready" || len(first.topics) == 0 {
		t.Fatalf("first offer = %+v", first)
	}
	s := store.New(env.pool)
	collection, err := s.CreateKBCollection(ctx, env.workspaceID, store.Actor{}, store.KBCollectionInput{Name: "Help"})
	if err != nil {
		t.Fatal(err)
	}
	var gap string
	if err := env.pool.QueryRow(ctx, `SELECT t.gap_id::text FROM kb_import_draft_topics t WHERE t.workspace_id=$1 AND t.rank=1`, env.workspaceID).Scan(&gap); err != nil {
		t.Fatal(err)
	}
	article, err := s.CreateKBArticle(ctx, env.workspaceID, store.Actor{}, store.KBArticleInput{CollectionID: collection.ID, Title: "Reset your password",
		BodyMD: "Open Settings.", Status: "draft", GapID: gap})
	if err != nil {
		t.Fatal(err)
	}

	env.mustRun(t)
	groupGaps(t, env)
	var offers int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM kb_import_drafts WHERE workspace_id=$1`, env.workspaceID).Scan(&offers); err != nil {
		t.Fatal(err)
	}
	if offers != 1 {
		t.Fatalf("%d offers after the import ran again, want the first one only: nothing new to offer", offers)
	}

	if _, err := freshdesk.Undo(ctx, env.pool, env.storage, freshdesk.UndoOptions{WorkspaceSlug: "acme-support"}); err != nil {
		t.Fatal(err)
	}
	if left := env.count(t, "kb_import_drafts"); left != 0 {
		t.Errorf("%d offers outlive the undone import", left)
	}
	var kept int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM kb_articles WHERE workspace_id=$1 AND id=$2`, env.workspaceID, article.ID).Scan(&kept); err != nil || kept != 1 {
		t.Errorf("the drafted article is gone after the undo (%d, %v)", kept, err)
	}
}

// The read of an import's questions keeps what "In your history" counts from (#350): the window and how
// many tickets it read, and which ticket a published article's title already answers. A new read replaces
// it, and undoing the import forgets it.
func TestTheReadOfAnImportsQuestionsKeepsWhatAPublishedArticleAnswers(t *testing.T) {
	env := newImportEnv(t)
	ctx := context.Background()
	addHistory(env)
	s := store.New(env.pool)
	collection, err := s.CreateKBCollection(ctx, env.workspaceID, store.Actor{}, store.KBCollectionInput{Name: "Help"})
	if err != nil {
		t.Fatal(err)
	}
	article, err := s.CreateKBArticle(ctx, env.workspaceID, store.Actor{}, store.KBArticleInput{CollectionID: collection.ID, Title: "Cannot reset my password",
		BodyMD: "Open Settings.", Status: "published"})
	if err != nil {
		t.Fatal(err)
	}
	env.mustRun(t)
	groupGaps(t, env)

	var from, to time.Time
	var read int
	if err := env.pool.QueryRow(ctx, `SELECT window_from, window_to, conversations FROM kb_import_reads WHERE workspace_id=$1`, env.workspaceID).Scan(&from, &to, &read); err != nil {
		t.Fatalf("no read of the import was kept: %v", err)
	}
	offer := readOffer(t, env)
	if read != offer.read || to.Sub(from) != domain.KBImportDraftsDays*24*time.Hour {
		t.Fatalf("read %d tickets over %s, want the offer's %d over %d days", read, to.Sub(from), offer.read, domain.KBImportDraftsDays)
	}
	// The twelve reset tickets and the one with the customer's name in the subject, not the others.
	answered := func() (n int) {
		t.Helper()
		if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM kb_import_answered a JOIN conversations c ON c.workspace_id=a.workspace_id AND c.id=a.conversation_id
			WHERE a.workspace_id=$1 AND a.kb_article_id=$2 AND c.subject ILIKE '%reset my password%'`, env.workspaceID, article.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n, all := answered(), env.count(t, "kb_import_answered"); n != 13 || all != 13 {
		t.Fatalf("%d of %d answered tickets are the reset ones, want 13 of 13", n, all)
	}

	// The article is taken down: the next read keeps nothing of it.
	unpublished := "draft"
	if _, err := s.UpdateKBArticle(ctx, env.workspaceID, store.Actor{}, article.ID, article.UpdatedAt, store.KBArticleChange{Status: &unpublished}); err != nil {
		t.Fatal(err)
	}
	env.mustRun(t)
	groupGaps(t, env)
	if n := env.count(t, "kb_import_answered"); n != 0 {
		t.Fatalf("%d answered tickets are kept after their article was taken down and the import read again", n)
	}

	if _, err := freshdesk.Undo(ctx, env.pool, env.storage, freshdesk.UndoOptions{WorkspaceSlug: "acme-support"}); err != nil {
		t.Fatal(err)
	}
	if reads, left := env.count(t, "kb_import_reads"), env.count(t, "kb_import_answered"); reads != 0 || left != 0 {
		t.Errorf("%d reads and %d answered tickets outlive the undone import", reads, left)
	}
}

// Too few solved tickets to offer drafts is still a read: "In your history" says so instead of asking to
// import again.
func TestTooFewSolvedTicketsAreStillARecordedRead(t *testing.T) {
	env := newImportEnv(t)
	env.mustRun(t)
	groupGaps(t, env)
	offer := readOffer(t, env)
	var read int
	if err := env.pool.QueryRow(context.Background(), `SELECT conversations FROM kb_import_reads WHERE workspace_id=$1`, env.workspaceID).Scan(&read); err != nil {
		t.Fatalf("no read of the import was kept: %v", err)
	}
	if offer.status != "too_few" || read != offer.read {
		t.Fatalf("offer %+v, read %d tickets; want too_few and the same count", offer, read)
	}
}
