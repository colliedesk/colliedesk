package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
)

// The sorting pass of a backtest (#99 comment 1, docs/user/ai-backtest.md "What came in"): the latest
// conversations of the inbox, with a reply or not, each sorted once by the draft model from its subject
// and first customer message: automated mail or what a person needed, and the ticket type from the
// workspace's own list, compared with the type the team set.

const (
	automatedCanary = "AUTOMATED-NOTICE-4410"
	otherTypeCanary = "B-SECRET-TYPE-7731"
)

// typeConversations sets the ticket type a Freshdesk import gives (origin.type) on conversations.
func (d backtestDesk) typeConversations(t *testing.T, kind string, ids ...string) {
	t.Helper()
	if _, err := d.pool.Exec(context.Background(), `UPDATE conversations SET origin=jsonb_build_object('system','freshdesk','external_id',id::text,'type',$2::text)
		WHERE id=ANY($1::uuid[])`, ids, kind); err != nil {
		t.Fatal(err)
	}
}

// customerOnly writes a conversation with a customer message and no reply, in status.
func (d backtestDesk) customerOnly(t *testing.T, token, workspace, subject, body, status string) string {
	t.Helper()
	contact := create(t, d.api, token, "/api/v1/contacts", map[string]any{"name": "Cy " + subject,
		"email": strings.ReplaceAll(strings.ToLower(subject), " ", "-") + "@sort.example"})
	conversation := create(t, d.api, token, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": subject})
	d.message(t, workspace, conversation, "incoming", body, time.Now().UTC().Add(-time.Hour))
	if status != "open" {
		if _, err := d.pool.Exec(context.Background(), `UPDATE conversations SET status=$2 WHERE id=$1`, conversation, status); err != nil {
			t.Fatal(err)
		}
	}
	return conversation
}

// sortAnswers answers like answer, and sorts: a message holding automatedCanary is automated mail, one
// holding "toner" needs a lookup, any other needs knowledge and is guessed Printer when the list offers it.
// fail refuses the sorts it says.
func (d backtestDesk) sortAnswers(fail func(prompt string) bool) {
	d.answer()
	answer := d.fake.Answer
	d.fake.Answer = func(request aiprovider.Request) (aiprovider.Response, error) {
		if !strings.HasPrefix(request.System, sortSystemPrefix) {
			return answer(request)
		}
		prompt := request.Messages[0].Text
		if fail != nil && fail(prompt) {
			return aiprovider.Response{Stop: aiprovider.StopRefused, Model: "claude-sonnet-5-5"}, nil
		}
		need, kind := "knowledge", "none"
		if strings.Contains(strings.ToLower(prompt), "toner") {
			need = "lookup"
		}
		if strings.Contains(request.System, `"Printer"`) {
			kind = "Printer"
		}
		text := fmt.Sprintf(`{"automated":false,"need":%q,"type":%q,"reason":"The customer asks how to clear a jam."}`, need, kind)
		if strings.Contains(prompt, automatedCanary) {
			text = `{"automated":true,"need":"knowledge","type":"none","reason":"A notice sent by a system."}`
		}
		// A sort reads less than the typical call the estimate prices.
		response := fakeResponse(text)
		response.Usage = aiprovider.Usage{Reported: true, InputTokens: 300, OutputTokens: 40}
		response.Hops = []aiprovider.Hop{{Model: "claude-sonnet-5-5", Usage: response.Usage}}
		return response, nil
	}
}

type sortedPage struct {
	Items []ai.BacktestSortedItem `json:"items"`
	Total int                     `json:"total"`
}

func TestABacktestSortsTheInboxIncludingTicketsWithoutAReply(t *testing.T) {
	d := newBacktestDesk(t)
	d.sortAnswers(nil)
	notice := d.customerOnly(t, d.adminA, d.workspaceA, "Invoice notice", "Your invoice is ready. "+automatedCanary, "open")
	waiting := d.customerOnly(t, d.adminA, d.workspaceA, "Toner question", "Which toner fits tray two?", "pending")
	run := d.start(t, d.adminA, nil)
	d.finish(t, d.workspaceA, run.ID)
	report := d.report(t, d.adminA, run.ID)
	s := report.Sorting
	// 22 replayed, the one resolved yesterday without a reply, the notice and the pending one.
	if s == nil || s.State != "done" || s.SortSize != 25 || s.Sorted != 25 || s.Failed != 0 || s.Automated != 1 || report.Counts.Sorted != 25 ||
		report.Counts.SortSize != 25 || report.Counts.SortPending != 0 {
		t.Fatalf("sorting = %+v counts = %+v", s, report.Counts)
	}
	if report.State != "finished" || report.Counts.Scored != 22 {
		t.Fatalf("the replies were not replayed after the sorting: %+v", report)
	}
	var page sortedPage
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/sorted?automated=true", nil, d.adminA, nil), &page)
	if page.Total != 1 || page.Items[0].ConversationID != notice || page.Items[0].Subject != "Invoice notice" || page.Items[0].Number == nil ||
		page.Items[0].Need != nil || page.Items[0].Automated == nil || !*page.Items[0].Automated {
		t.Fatalf("automated = %+v", page)
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/sorted?need=lookup", nil, d.adminA, nil), &page)
	if page.Total != 1 || page.Items[0].ConversationID != waiting {
		t.Fatalf("lookup = %+v", page)
	}
	// The export carries the sorting with the run.
	exported := request(t, d.api, http.MethodGet, "/api/v1/export", nil, d.adminA, nil)
	runs := ndjsonLines(t, unzip(t, exported.Body.Bytes())["ai-backtests.ndjson"])
	sorted, _ := runs[0]["sorted"].([]any)
	if len(sorted) != 25 || runs[0]["sort_size"] != float64(25) {
		t.Fatalf("exported sorting = %d rows, sort_size %v", len(sorted), runs[0]["sort_size"])
	}
}

func TestTheSortPromptHoldsOnlyTheSubjectAndFirstCustomerMessage(t *testing.T) {
	d := newBacktestDesk(t)
	d.sortAnswers(nil)
	run := d.start(t, d.adminA, nil)
	d.finish(t, d.workspaceA, run.ID)
	sorts := d.requests(sortSystemPrefix)
	if len(sorts) != 23 {
		t.Fatalf("sort calls = %d, want one per conversation", len(sorts))
	}
	for _, request := range sorts {
		prompt := request.System + request.Messages[0].Text
		// Never a reply, a note, a later message or another workspace's text.
		for _, canary := range []string{"Pull the paper out of tray two.", lateCustomerCanary, lateReplyCanary, backtestNoteCanary, otherDeskCanary} {
			if strings.Contains(prompt, canary) {
				t.Fatalf("a sort prompt holds %q:\n%s", canary, prompt)
			}
		}
		if !strings.Contains(request.Messages[0].Text, "Subject: ") || strings.Count(request.Messages[0].Text, "Customer: ") != 1 {
			t.Fatalf("a sort prompt is not a subject and one customer message:\n%s", request.Messages[0].Text)
		}
	}
}

func TestSortingSplitsWhatEachRequestNeeded(t *testing.T) {
	d := newBacktestDesk(t)
	d.sortAnswers(nil)
	d.customerOnly(t, d.adminA, d.workspaceA, "Toner question", "Which toner fits tray two?", "pending")
	d.customerOnly(t, d.adminA, d.workspaceA, "Invoice notice", "Your invoice is ready. "+automatedCanary, "open")
	run := d.start(t, d.adminA, nil)
	d.finish(t, d.workspaceA, run.ID)
	s := d.report(t, d.adminA, run.ID).Sorting
	// Automated mail has no need; the rest split by what answering needed.
	if s.Automated != 1 || s.Needs.Lookup != 1 || s.Needs.Knowledge != 23 || s.Needs.CodeChange != 0 || s.Needs.Operation != 0 {
		t.Fatalf("needs = %+v automated = %d", s.Needs, s.Automated)
	}
}

// R16: the model's type is compared only on conversations the team typed, automated mail left out.
func TestTriageMatchCountsOnlyTicketsWithATypeLabel(t *testing.T) {
	d := newBacktestDesk(t)
	d.sortAnswers(nil)
	d.typeConversations(t, "Printer", d.replayed[:10]...)
	d.typeConversations(t, "Billing", d.replayed[10:12]...)
	notice := d.customerOnly(t, d.adminA, d.workspaceA, "Invoice notice", "Your invoice is ready. "+automatedCanary, "open")
	d.typeConversations(t, "Billing", notice)
	run := d.start(t, d.adminA, nil)
	d.finish(t, d.workspaceA, run.ID)
	report := d.report(t, d.adminA, run.ID)
	types := report.Sorting.Types
	if types == nil || types.Labelled != 12 || types.Matched != 10 || len(types.ByType) != 2 || types.ByType[0].Type != "Printer" || types.ByType[0].Matched != 10 ||
		types.ByType[1].Type != "Billing" || types.ByType[1].Matched != 0 {
		t.Fatalf("types = %+v", types)
	}
	var page sortedPage
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/sorted?match=missed", nil, d.adminA, nil), &page)
	if page.Total != 2 || *page.Items[0].TypeExpected != "Billing" || page.Items[0].TypeGuess == nil || *page.Items[0].TypeGuess != "Printer" {
		t.Fatalf("missed = %+v", page)
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/sorted?match=unlabelled", nil, d.adminA, nil), &page)
	if page.Total != 11 { // 10 replayed untyped and the one resolved yesterday
		t.Fatalf("unlabelled = %d, want 11", page.Total)
	}
	// R6 (PR2): the replays' scores per ticket type, so a workspace with few tags still has groups.
	byType := map[string]ai.BacktestTypeTally{}
	for _, tally := range report.ByType {
		key := "<none>"
		if tally.Type != nil {
			key = *tally.Type
		}
		byType[key] = tally
	}
	if byType["Printer"].Replayed != 10 || byType["Billing"].Replayed != 2 || byType["<none>"].Replayed != 10 || byType["Printer"].Partly != 10 {
		t.Fatalf("by_type = %+v", report.ByType)
	}
	// Without ticket types, the report says there is nothing to compare with.
	b := d.start(t, d.adminB, nil)
	d.finish(t, d.workspaceB, b.ID)
	if sorting := d.report(t, d.adminB, b.ID).Sorting; sorting == nil || sorting.Types != nil {
		t.Fatalf("B's sorting without types = %+v", sorting)
	}
}

func TestTicketTypesOfAnotherWorkspaceAreNeverOffered(t *testing.T) {
	d := newBacktestDesk(t)
	d.sortAnswers(nil)
	d.typeConversations(t, "Printer", d.replayed[0])
	var other string
	if err := d.pool.QueryRow(context.Background(), `SELECT id::text FROM conversations WHERE workspace_id=$1 LIMIT 1`, d.workspaceB).Scan(&other); err != nil {
		t.Fatal(err)
	}
	d.typeConversations(t, otherTypeCanary, other)
	run := d.start(t, d.adminA, map[string]any{"sample_size": 3})
	d.finish(t, d.workspaceA, run.ID)
	for _, request := range d.requests(sortSystemPrefix) {
		if strings.Contains(request.System, otherTypeCanary) || !strings.Contains(request.System, `"Printer"`) {
			t.Fatalf("the types offered:\n%s", request.System)
		}
	}
	// B's /sorted of A's run is the same 404 as a run that never existed.
	if response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/sorted", nil, d.adminB, nil); response.Code != http.StatusNotFound {
		t.Fatalf("B reads A's sorted: %d", response.Code)
	}
	if response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/sorted?match=bad", nil, d.adminA, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("match=bad: %d", response.Code)
	}
}

func TestSpamIsLeftOutOfSortingAndCountedApart(t *testing.T) {
	d := newBacktestDesk(t)
	d.sortAnswers(nil)
	spam := d.customerOnly(t, d.adminA, d.workspaceA, "Win a prize", "Click here", "spam")
	run := d.start(t, d.adminA, nil)
	d.finish(t, d.workspaceA, run.ID)
	s := d.report(t, d.adminA, run.ID).Sorting
	if s.MarkedSpam != 1 || s.SortSize != 23 {
		t.Fatalf("sorting = %+v", s)
	}
	if n := d.count(t, `SELECT count(*) FROM ai_backtest_sorted WHERE conversation_id=$1`, spam); n != 0 {
		t.Fatal("a spam conversation was sorted")
	}
}

// A conversation is both sorted and replayed: a sort that fails fails the sorting only, and its reply is
// still scored.
func TestASortThatFailsLeavesItsConversationsReplyToBeScored(t *testing.T) {
	d := newBacktestDesk(t)
	d.sortAnswers(func(prompt string) bool { return strings.Contains(prompt, "Printer jam 21") })
	run := d.start(t, d.adminA, map[string]any{"sample_size": 2})
	d.finish(t, d.workspaceA, run.ID)
	report := d.report(t, d.adminA, run.ID)
	if report.State != "finished" || report.Counts.Scored != 2 || report.Sorting.Failed != 1 || report.Sorting.Sorted != 1 || report.Counts.Sorted != 1 {
		t.Fatalf("report = %+v sorting = %+v", report.Counts, report.Sorting)
	}
	var page sortedPage
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/sorted", nil, d.adminA, nil), &page)
	failed := 0
	for _, item := range page.Items {
		if item.State == "failed" {
			failed++
			if item.ConversationID != d.replayed[0] || item.ErrorCode == nil || *item.ErrorCode != "refused" || item.Automated != nil {
				t.Fatalf("the failed sort = %+v", item)
			}
		}
	}
	if failed != 1 {
		t.Fatalf("failed sorts = %d", failed)
	}
}

// R30 (sort): a run stopped while it sorted says so, counts what it sorted, and never "0 of 0"; the
// email says the same.
func TestARunStoppedWhileSortingSaysSoInTheReportAndTheEmail(t *testing.T) {
	mail := &backtestMailbox{}
	d := newBacktestDesk(t, withBacktestMail(mail))
	d.sortAnswers(nil)
	run := d.start(t, d.adminA, nil)
	d.tick(t)
	if response := request(t, d.api, http.MethodPatch, "/api/v1/ai/backtests/"+run.ID, map[string]any{"state": "cancelled"}, d.adminA, nil); response.Code != http.StatusOK {
		t.Fatalf("stop: %d", response.Code)
	}
	d.tick(t)
	d.tick(t)
	report := d.report(t, d.adminA, run.ID)
	stop, ok := ai.BacktestStopSentence(report)
	want := ai.BacktestStop{Head: "Stopped by " + report.StoppedBy.Name + " while sorting, at 1 of 23 sorted.",
		Tail: "Nothing was replayed. The sorting numbers count that one."}
	if !ok || stop != want || report.Sorting.State != "failed" || report.Counts.SortPending != 22 {
		t.Fatalf("stop = %+v (%v), counts %+v", stop, ok, report.Counts)
	}
	if len(mail.sent) != 1 || !strings.Contains(mail.sent[0], want.Head+" "+want.Tail) || strings.Contains(mail.sent[0], "0 of 0") ||
		!strings.Contains(mail.sent[0], "Subject: AI backtest stopped while it sorted your inbox") {
		t.Fatalf("email:\n%v", mail.sent)
	}
}

// Q4: with fewer than 20 replies, the allowance needs to pay for the sorting only, cut to what is left;
// with none left for one sort, nothing runs and the refusal says so.
func TestAWorkspaceWithFewRepliesStillSortsWithinASmallAllowance(t *testing.T) {
	d := pricedBacktestDesk(t, 0.01)
	d.sortAnswers(nil)
	for i := range 6 {
		d.customerOnly(t, d.adminB, d.workspaceB, fmt.Sprintf("Question %d", i), "How do I print?", "open")
	}
	estimate := d.estimate(t, d.adminB, nil)
	if estimate.EnoughReplies || estimate.AllowanceShort != nil || estimate.SampleSize != 0 || estimate.Sorting == nil || estimate.Sorting.Considered != 9 ||
		estimate.Sorting.SortSize < 1 {
		t.Fatalf("estimate = %+v sorting = %+v", estimate, estimate.Sorting)
	}
	run := d.start(t, d.adminB, nil)
	d.finish(t, d.workspaceB, run.ID)
	if report := d.report(t, d.adminB, run.ID); report.State != "not_enough_replies" || report.Counts.Sorted != estimate.Sorting.SortSize {
		t.Fatalf("report = %+v", report)
	}
	broke := pricedBacktestDesk(t, 0.000001)
	short := broke.estimate(t, broke.adminB, nil)
	if short.AllowanceShort == nil || short.AllowanceShort.Replays != 0 {
		t.Fatalf("an empty allowance = %+v", short)
	}
	response := request(t, broke.api, http.MethodPost, "/api/v1/ai/backtests", map[string]any{"confirm": true, "estimate_micro_usd": short.EstimateMicroUSD}, broke.adminB, nil)
	if response.Code != http.StatusPaymentRequired || !strings.Contains(response.Body.String(), "sorting your inbox") {
		t.Fatalf("start: %d %s", response.Code, response.Body.String())
	}
}

// A typed conversation whose sort picked no type ("none") missed the team's type: match=missed lists it.
func TestASortThatPicksNoTypeMissesTheTeamsType(t *testing.T) {
	d := newBacktestDesk(t)
	d.sortAnswers(nil)
	// Billing is the only type: the fake picks Printer only when offered, so every sort answers none.
	d.typeConversations(t, "Billing", d.replayed[:3]...)
	run := d.start(t, d.adminA, nil)
	d.finish(t, d.workspaceA, run.ID)
	types := d.report(t, d.adminA, run.ID).Sorting.Types
	if types == nil || types.Labelled != 3 || types.Matched != 0 {
		t.Fatalf("types = %+v", types)
	}
	var page sortedPage
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/sorted?match=missed", nil, d.adminA, nil), &page)
	if page.Total != 3 || page.Items[0].TypeGuess != nil || *page.Items[0].TypeExpected != "Billing" {
		t.Fatalf("missed = %+v", page)
	}
}
