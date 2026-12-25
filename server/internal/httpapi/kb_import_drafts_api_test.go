package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

const importDraftsSource = "freshdesk:account:349"

// importDraftsDesk is a gap draft desk whose workspace A imported its resolved conversations from
// Freshdesk: the printer jams (a published article answers them) and three questions asked 6 times
// each by different customers.
type importDraftsDesk struct {
	gapDraftDesk
	topics map[string][]string // conversation ids by subject, of the three questions
}

var importDraftsQuestions = []string{"Reset my password", "Refund an order", "Change my email address"}

func newImportDraftsDesk(t *testing.T, configure ...func(*httpapi.Config)) importDraftsDesk {
	t.Helper()
	d := importDraftsDesk{gapDraftDesk: newGapDraftDesk(t, configure...), topics: map[string][]string{}}
	d.worker.Handle(ai.TaskKBImportDraft, d.service.KBImportDraftHandler())
	for _, subject := range importDraftsQuestions {
		for i := range 6 {
			contact := create(t, d.api, d.adminA, "/api/v1/contacts", map[string]any{"name": fmt.Sprintf("Asker %d", i),
				"email": fmt.Sprintf("asker%d-%d@customer-a.example", i, len(d.topics))})
			prefix := []string{"", "Re: ", "Fwd: "}[i%3]
			id := seedResolvedConversation(t, d.api, d.pool, d.adminA, d.workspaceA, contact, prefix+subject,
				subject+", please help. ORCHID", "internal note", "Here is how: open Settings and follow the steps.")
			d.topics[subject] = append(d.topics[subject], id)
		}
	}
	// Every resolved conversation of A came from the import.
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO import_items(workspace_id, source, entity, source_id, target_id, status)
		SELECT workspace_id, $2, 'ticket', id::text, id, 'done' FROM conversations WHERE workspace_id=$1 AND status='resolved'`, d.workspaceA, importDraftsSource); err != nil {
		t.Fatal(err)
	}
	// A published article answers the printer jams already.
	kbArticle(t, d.api, d.adminA, map[string]any{"collection_id": d.collection, "title": "Printer jam tray", "body_md": "Pull the paper out.", "status": "published"})
	buildAIRetrieval(t, d.pool)
	return d
}

// importFinished is the importer's end of a full run, in its transaction, then the gaps worker's pass.
func (d importDraftsDesk) importFinished(t *testing.T) {
	t.Helper()
	d.importEnded(t, importDraftsSource, "OK")
}

func (d importDraftsDesk) importEnded(t *testing.T, source, status string) {
	t.Helper()
	ctx := context.Background()
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := store.QueueKBImportDrafts(ctx, tx, d.workspaceA, source, status, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := store.New(d.pool).BuildKBGaps(ctx); err != nil {
		t.Fatal(err)
	}
}

func (d importDraftsDesk) offer(t *testing.T, token string) *domain.KBImportDrafts {
	t.Helper()
	var page struct {
		ImportDrafts *domain.KBImportDrafts `json:"import_drafts"`
	}
	kbCall(t, d.api, http.MethodGet, "/api/v1/kb/gaps", nil, token, http.StatusOK, &page)
	return page.ImportDrafts
}

func topicTitles(offer *domain.KBImportDrafts) []string {
	titles := []string{}
	for _, topic := range offer.Topics {
		titles = append(titles, topic.Title)
	}
	return titles
}

func (d importDraftsDesk) topic(t *testing.T, offer *domain.KBImportDrafts, title string) domain.KBImportDraftsTopic {
	t.Helper()
	for _, topic := range offer.Topics {
		if strings.EqualFold(topic.Title, title) {
			return topic
		}
	}
	t.Fatalf("no topic %q in %q", title, topicTitles(offer))
	return domain.KBImportDraftsTopic{}
}

func (d importDraftsDesk) startPath(offer *domain.KBImportDrafts) string {
	return "/api/v1/kb/gaps/import-drafts/" + offer.ID + "/start"
}

// runUntilIdle runs the AI worker until no import draft waits to be tried now.
func (d importDraftsDesk) runUntilIdle(t *testing.T) {
	t.Helper()
	for range 12 {
		d.run(t)
		if queryString(t, d.pool, `SELECT count(*)::text FROM ai_tasks WHERE workspace_id=$1 AND kind='kb_import_draft' AND state IN ('queued','running')
			AND next_run_at<=now()`, d.workspaceA) == "0" {
			return
		}
	}
}

func TestAnImportOffersDraftsForItsMostFrequentQuestionsAndWritesThemWhenStarted(t *testing.T) {
	d := newImportDraftsDesk(t)
	if offer := d.offer(t, d.adminA); offer != nil {
		t.Fatalf("offer before any import = %+v", offer)
	}
	d.importFinished(t)
	offer := d.offer(t, d.adminA)
	if offer == nil || offer.Status != domain.KBImportDraftsReady || offer.SourceName != "freshdesk" || !offer.AI.On || offer.ConversationsRead < 20 {
		t.Fatalf("offer = %+v, want ready from the Freshdesk import", offer)
	}
	titles := topicTitles(offer)
	for _, question := range importDraftsQuestions {
		if topic := d.topic(t, offer, question); topic.Conversations != 6 || topic.Askers != 6 || topic.Status != domain.KBImportTopicPending {
			t.Fatalf("topic %+v, want 6 conversations of 6 askers, pending", topic)
		}
	}
	// The printer jams are answered by the published "Printer jam tray": a covered topic gets no draft.
	for _, title := range titles {
		if strings.Contains(strings.ToLower(title), "printer") {
			t.Fatalf("topics %q offer one a published article covers", titles)
		}
	}
	if offer.Estimate.BilledTo != "workspace" || offer.Estimate.CostMicroUSD != nil || offer.Estimate.Drafts != len(offer.Topics) {
		t.Fatalf("estimate = %+v, want the workspace's own provider billing %d drafts", offer.Estimate, len(offer.Topics))
	}

	// Published after the offer was made, before its draft is written: skipped without a call.
	kbArticle(t, d.api, d.adminA, map[string]any{"collection_id": d.collection, "title": "Refund an order", "body_md": "Write to us.", "status": "published"})
	d.fake.Answer = func(request aiprovider.Request) (aiprovider.Response, error) {
		return articleAnswer("How to reset your password", "Open Settings, then Password.").Response, nil
	}
	password, refund := d.topic(t, offer, "Reset my password"), d.topic(t, offer, "Refund an order")
	var started domain.KBImportDrafts
	kbCall(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"gap_ids": []string{password.GapID, refund.GapID}, "cost_micro_usd": nil},
		d.adminA, http.StatusAccepted, &started)
	if started.Status != domain.KBImportDraftsRunning || started.Chosen != 2 || started.CollectionID == nil || *started.CollectionID != d.collection {
		t.Fatalf("started = %+v, want running 2 topics into the first collection", started)
	}
	wantResponse(t, request(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"cost_micro_usd": nil}, d.adminA, nil), http.StatusConflict, "already_running")
	d.runUntilIdle(t)

	offer = d.offer(t, d.adminA)
	password, refund = d.topic(t, offer, "Reset my password"), d.topic(t, offer, "Refund an order")
	if offer.Status != domain.KBImportDraftsDone || offer.Chosen != 2 || offer.Ended != 2 || password.Status != domain.KBImportTopicDrafted || password.Article == nil || password.Article.Status != "draft" ||
		refund.Status != domain.KBImportTopicCovered || refund.Article != nil {
		t.Fatalf("after the run: offer %s, password %+v, refund %+v", offer.Status, password, refund)
	}
	if calls := len(d.articleRequests()); calls != 1 {
		t.Fatalf("%d article calls, want 1: the covered topic is skipped without one", calls)
	}
	var draft gapDraftView
	kbCall(t, d.api, http.MethodGet, "/api/v1/kb/articles/"+password.Article.ID, nil, d.adminA, http.StatusOK, &draft)
	used := draft.conversationIDs()
	if draft.Status != "draft" || draft.GapSource == nil || draft.GapSource.GapID != password.GapID || len(used) == 0 {
		t.Fatalf("draft = %+v, want a draft naming the conversations it was written from", draft)
	}
	for _, id := range used {
		if queryString(t, d.pool, `SELECT count(*)::text FROM conversations WHERE workspace_id=$1 AND id=$2 AND status='resolved'`, d.workspaceA, id) != "1" {
			t.Fatalf("draft names %s, not a resolved conversation of this workspace", id)
		}
	}
	if !slices.ContainsFunc(used, func(id string) bool { return slices.Contains(d.topics["Reset my password"], id) }) {
		t.Fatalf("draft names %v, none of the topic's own conversations", used)
	}
	if published := queryString(t, d.pool, `SELECT count(*)::text FROM kb_articles WHERE workspace_id=$1 AND status='published' AND source_meta ? 'gap'`, d.workspaceA); published != "0" {
		t.Fatalf("%s drafted articles were published", published)
	}
	// What was drafted or offered is never offered again by a later import.
	d.importFinished(t)
	if again := d.offer(t, d.adminA); again == nil || again.ID != offer.ID {
		t.Fatalf("offer after the import ran again = %+v, want the first one kept", again)
	}
	// Undoing the import forgets the offer and its tasks; the draft and what its call cost stay.
	spent := queryString(t, d.pool, `SELECT count(*)::text FROM ai_usage u JOIN ai_tasks k ON k.id=u.task_id WHERE u.workspace_id=$1 AND k.kind='kb_import_draft'`, d.workspaceA)
	if spent != "1" {
		t.Fatalf("%s usage rows for the import's draft, want 1", spent)
	}
	usage := queryString(t, d.pool, `SELECT count(*)::text FROM ai_usage WHERE workspace_id=$1`, d.workspaceA)
	ctx := context.Background()
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ForgetKBImportDrafts(ctx, tx, d.workspaceA, importDraftsSource); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if d.offer(t, d.adminA) != nil || queryString(t, d.pool, `SELECT count(*)::text FROM ai_usage WHERE workspace_id=$1`, d.workspaceA) != usage ||
		queryString(t, d.pool, `SELECT count(*)::text FROM kb_articles WHERE workspace_id=$1 AND id=$2`, d.workspaceA, password.Article.ID) != "1" {
		t.Fatal("undoing the import lost the draft or the usage it cost, or kept the offer")
	}
}

func importServerDrafts(allowanceUSD float64) func(*httpapi.Config) {
	return func(config *httpapi.Config) {
		config.AI.Server = &ai.ServerProvider{Kind: aiprovider.KindAnthropic, Label: "Colliedesk AI", APIKey: "server-secret",
			Models: map[string][]string{ai.SlotDraft: {"claude-sonnet-5-5"}}, Prices: map[string]ai.Price{"claude-sonnet-5-5": {Input: 2, Output: 10}},
			Allowance: &ai.Allowance{PerWorkspace: allowanceUSD, Trial: allowanceUSD}}
	}
}

// One draft is held to at most 6,000 tokens in and 4,000 out: 6,000×2 + 4,000×10 = 52,000 micro-dollars.
const importDraftMicroUSD = 52_000

func TestImportDraftsShowTheirCostAndRefuseAStaleOrTooDearStart(t *testing.T) {
	d := newImportDraftsDesk(t, importServerDrafts(0.12))
	if response := request(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "server", "enabled": true}, d.adminA, nil); response.Code != http.StatusOK {
		t.Fatalf("server drafts: %d %s", response.Code, response.Body.String())
	}
	d.importFinished(t)
	offer := d.offer(t, d.adminA)
	n := len(offer.Topics)
	e := offer.Estimate
	if n != 3 || e.BilledTo != "server" || e.PerDraftMicroUSD == nil || *e.PerDraftMicroUSD != importDraftMicroUSD || e.CostMicroUSD == nil ||
		*e.CostMicroUSD != int64(n)*importDraftMicroUSD || e.Fits == nil || *e.Fits != 2 || e.AllowanceLeftMicroUSD == nil || *e.AllowanceLeftMicroUSD != 120_000 {
		t.Fatalf("estimate = %+v for %d topics, want 52,000 each, 2 of them fitting 120,000", e, n)
	}
	all := *e.CostMicroUSD
	// A cost that is not the estimate's: refused with the estimate as it is now.
	response := request(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"cost_micro_usd": all - 1}, d.adminA, nil)
	wantResponse(t, response, http.StatusConflict, "estimate_changed")
	if !strings.Contains(response.Body.String(), `"per_draft_micro_usd":52000`) {
		t.Fatalf("409 body %s carries no estimate", response.Body.String())
	}
	// Every topic costs more than what is left: refused with how many fit.
	response = request(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"cost_micro_usd": all}, d.adminA, nil)
	wantResponse(t, response, http.StatusPaymentRequired, "ai_allowance_reached")
	if !strings.Contains(response.Body.String(), `"fits":2`) {
		t.Fatalf("402 body %s does not say 2 fit", response.Body.String())
	}
	// With reply drafts off nothing writes them.
	if response := request(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "server", "enabled": false}, d.adminA, nil); response.Code != http.StatusOK {
		t.Fatalf("drafts off: %d %s", response.Code, response.Body.String())
	}
	if off := d.offer(t, d.adminA); off.AI.On || off.Estimate.CostMicroUSD != nil {
		t.Fatalf("offer with drafts off = %+v", off)
	}
	wantResponse(t, request(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"cost_micro_usd": nil}, d.adminA, nil), http.StatusConflict, "ai_feature_off")
	if response := request(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "server", "enabled": true}, d.adminA, nil); response.Code != http.StatusOK {
		t.Fatalf("drafts on: %d %s", response.Code, response.Body.String())
	}
	// Two topics fit: started at the estimate for two.
	two := []string{offer.Topics[0].GapID, offer.Topics[1].GapID}
	var started domain.KBImportDrafts
	kbCall(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"gap_ids": two, "cost_micro_usd": 2 * importDraftMicroUSD}, d.adminA, http.StatusAccepted, &started)
	if started.Status != domain.KBImportDraftsRunning || started.Chosen != 2 {
		t.Fatalf("started = %+v", started)
	}
	if len(d.articleRequests()) != 0 {
		t.Fatal("a refused start called the model")
	}
	// The allowance runs out before the drafts are written (the inbox spends it too): the topic fails,
	// the offer stops, and what was not tried waits for a start again.
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO ai_usage(workspace_id, feature, billed_to, provider_kind, provider_label, model, status,
			cost_micro_usd, started_at, finished_at) VALUES ($1, 'draft', 'server', 'anthropic', 'Colliedesk AI', 'claude-sonnet-5-5', 'ok', 100000, now(), now())`,
		d.workspaceA); err != nil {
		t.Fatal(err)
	}
	d.runUntilIdle(t)
	after := d.offer(t, d.adminA)
	if after.Status != domain.KBImportDraftsStopped || after.StopReason == nil || *after.StopReason != "ai_allowance_reached" || after.StoppedBy != nil {
		t.Fatalf("offer after the allowance ran out = %+v", after)
	}
	failed := 0
	for _, topic := range after.Topics {
		if topic.Status == domain.KBImportTopicFailed && topic.ErrorCode != nil && *topic.ErrorCode == ai.CodeAllowanceReached {
			failed++
		} else if topic.Status != domain.KBImportTopicPending {
			t.Fatalf("topic %+v, want pending or failed for the allowance", topic)
		}
	}
	if failed == 0 || after.Ended != failed || len(d.articleRequests()) != 0 || len(after.Draftable()) != 3 {
		t.Fatalf("failed=%d calls=%d draftable=%d, want the run stopped before any call with every topic to start again", failed, len(d.articleRequests()), len(after.Draftable()))
	}
	if usage := queryString(t, d.pool, `SELECT count(*)::text FROM ai_usage WHERE workspace_id=$1 AND feature='draft' AND task_id IS NOT NULL`, d.workspaceA); usage != "0" {
		t.Fatalf("%s usage rows for calls that were never sent", usage)
	}
}

func TestStoppingImportDraftsKeepsWhatWasDraftedAndFoldingIsUndone(t *testing.T) {
	d := newImportDraftsDesk(t)
	d.importFinished(t)
	offer := d.offer(t, d.adminA)
	kbCall(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"cost_micro_usd": nil}, d.adminA, http.StatusAccepted, nil)
	path := "/api/v1/kb/gaps/import-drafts/" + offer.ID
	var stopped domain.KBImportDrafts
	kbCall(t, d.api, http.MethodPatch, path, map[string]any{"status": "stopped"}, d.adminA, http.StatusOK, &stopped)
	if stopped.Status != domain.KBImportDraftsStopped || stopped.StopReason == nil || *stopped.StopReason != "stopped" || stopped.StoppedBy == nil ||
		stopped.StoppedBy.Name == "" || stopped.Chosen != len(offer.Topics) || stopped.Ended != 0 || len(stopped.Draftable()) != len(offer.Topics) {
		t.Fatalf("stopped = %+v, want every topic pending again and who stopped it", stopped)
	}
	d.runUntilIdle(t)
	if len(d.articleRequests()) != 0 {
		t.Fatal("a stopped offer still called the model")
	}
	if cancelled := queryString(t, d.pool, `SELECT count(*)::text FROM ai_tasks WHERE workspace_id=$1 AND kind='kb_import_draft' AND state='cancelled'`, d.workspaceA); cancelled != fmt.Sprint(len(offer.Topics)) {
		t.Fatalf("%s tasks cancelled, want %d", cancelled, len(offer.Topics))
	}
	// Folded and shown again: the offer stays either way.
	var folded domain.KBImportDrafts
	kbCall(t, d.api, http.MethodPatch, path, map[string]any{"hidden": true}, d.adminA, http.StatusOK, &folded)
	if !folded.Hidden || !d.offer(t, d.adminA).Hidden {
		t.Fatalf("folded = %+v", folded)
	}
	kbCall(t, d.api, http.MethodPatch, path, map[string]any{"hidden": false}, d.adminA, http.StatusOK, &folded)
	if folded.Hidden {
		t.Fatal("the offer stayed folded")
	}
	wantResponse(t, request(t, d.api, http.MethodPatch, path, map[string]any{"status": "running"}, d.adminA, nil), http.StatusBadRequest, "invalid_request")
	// Started again, it drafts what is left.
	d.fake.Answer = func(aiprovider.Request) (aiprovider.Response, error) {
		return articleAnswer("An answer", "Open Settings.").Response, nil
	}
	kbCall(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"cost_micro_usd": nil}, d.adminA, http.StatusAccepted, nil)
	d.runUntilIdle(t)
	if done := d.offer(t, d.adminA); done.Status != domain.KBImportDraftsDone || len(d.articleRequests()) != len(offer.Topics) {
		t.Fatalf("after starting again: %s with %d calls", done.Status, len(d.articleRequests()))
	}
}

// Topics are named while new mail keeps arriving (it never waits for the whole inbox to be indexed);
// a topic's draft waits only until its own conversations are indexed.
func TestTopicsAreReadyWhileNewMailKeepsArriving(t *testing.T) {
	d := newImportDraftsDesk(t)
	ctx := context.Background()
	if _, err := d.pool.Exec(ctx, `INSERT INTO messages(workspace_id, conversation_id, kind, body) VALUES ($1, $2, 'incoming', 'Still jammed')`,
		d.workspaceA, d.conversationA); err != nil {
		t.Fatal(err)
	}
	d.importFinished(t)
	offer := d.offer(t, d.adminA)
	if offer.Status != domain.KBImportDraftsReady {
		t.Fatalf("offer = %s while mail waits to be indexed, want ready", offer.Status)
	}
	password := d.topic(t, offer, "Reset my password")
	// One of the topic's conversations changed and waits to be indexed again.
	if _, err := d.pool.Exec(ctx, `INSERT INTO ai_retrieval_pending(workspace_id, conversation_id) VALUES ($1, $2)`, d.workspaceA, d.topics["Reset my password"][0]); err != nil {
		t.Fatal(err)
	}
	d.fake.Answer = func(aiprovider.Request) (aiprovider.Response, error) {
		return articleAnswer("How to reset your password", "Open Settings.").Response, nil
	}
	kbCall(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"gap_ids": []string{password.GapID}, "cost_micro_usd": nil}, d.adminA, http.StatusAccepted, nil)
	d.run(t)
	if len(d.articleRequests()) != 0 || d.topic(t, d.offer(t, d.adminA), "Reset my password").Status != domain.KBImportTopicQueued {
		t.Fatal("the draft was written before its conversations were indexed")
	}
	if attempts := queryString(t, d.pool, `SELECT attempts::text FROM ai_tasks WHERE workspace_id=$1 AND kind='kb_import_draft'`, d.workspaceA); attempts != "0" {
		t.Fatalf("waiting for the index counted %s attempts", attempts)
	}
	buildAIRetrieval(t, d.pool)
	if _, err := d.pool.Exec(ctx, `UPDATE ai_tasks SET next_run_at=now() WHERE workspace_id=$1 AND kind='kb_import_draft'`, d.workspaceA); err != nil {
		t.Fatal(err)
	}
	d.runUntilIdle(t)
	if topic := d.topic(t, d.offer(t, d.adminA), "Reset my password"); topic.Status != domain.KBImportTopicDrafted {
		t.Fatalf("topic = %+v once indexed, want drafted", topic)
	}
}

func TestFewerThanTwentySolvedConversationsOfferNothing(t *testing.T) {
	d := newImportDraftsDesk(t)
	if _, err := d.pool.Exec(context.Background(), `DELETE FROM import_items WHERE workspace_id=$1 AND target_id IN (
		SELECT id FROM conversations WHERE workspace_id=$1 AND status='resolved' ORDER BY id LIMIT 10)`, d.workspaceA); err != nil {
		t.Fatal(err)
	}
	d.importFinished(t)
	offer := d.offer(t, d.adminA)
	if offer == nil || offer.Status != domain.KBImportDraftsTooFew || len(offer.Topics) != 0 || offer.MinConversations != 20 {
		t.Fatalf("offer = %+v, want too_few with no topic", offer)
	}
	wantResponse(t, request(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"cost_micro_usd": nil}, d.adminA, nil), http.StatusBadRequest, "invalid_request")
}

func TestImportDraftsStayInTheirWorkspace(t *testing.T) {
	d := newImportDraftsDesk(t)
	// Workspace B asked the same question, but did not import it.
	contactB := create(t, d.api, d.adminB, "/api/v1/contacts", map[string]any{"name": "Bea", "email": "bea@customer-b.example"})
	for range 3 {
		seedResolvedConversation(t, d.api, d.pool, d.adminB, d.workspaceB, contactB, "Reset my password", "Reset my password "+otherWorkspaceB, "note", "reply")
	}
	d.importFinished(t)
	offer := d.offer(t, d.adminA)
	if got := d.offer(t, d.adminB); got != nil {
		t.Fatalf("workspace B sees an offer %+v", got)
	}
	if topic := d.topic(t, offer, "Reset my password"); topic.Conversations != 6 {
		t.Fatalf("topic = %+v, want only A's 6 conversations", topic)
	}
	wantResponse(t, request(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"cost_micro_usd": nil}, d.adminB, nil), http.StatusNotFound, "not_found")
	wantResponse(t, request(t, d.api, http.MethodPatch, "/api/v1/kb/gaps/import-drafts/"+offer.ID, map[string]any{"status": "stopped"}, d.adminB, nil), http.StatusNotFound, "not_found")
	if after := d.offer(t, d.adminA); after.Status != domain.KBImportDraftsReady {
		t.Fatalf("A's offer = %s after B's calls, want unchanged", after.Status)
	}
	// A gap that is not one of the offer's topics is refused.
	wantResponse(t, request(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"gap_ids": []string{contractMissingGap}, "cost_micro_usd": nil}, d.adminA, nil),
		http.StatusBadRequest, "invalid_request")
}

func (d importDraftsDesk) offers(t *testing.T) string {
	t.Helper()
	return queryString(t, d.pool, `SELECT count(*)::text FROM kb_import_drafts WHERE workspace_id=$1`, d.workspaceA)
}

// A run of the import again before anyone started its offer weighs the same questions again: one offer,
// with the same topics, and none of them lost. A failed run offers nothing, and a run again while the
// drafts are written changes nothing.
func TestAnImportRunAgainBeforeItsOfferStartedKeepsItsTopics(t *testing.T) {
	d := newImportDraftsDesk(t)
	d.importEnded(t, importDraftsSource, "FAILED")
	if d.offers(t) != "0" {
		t.Fatal("a failed import made an offer")
	}
	d.importFinished(t)
	first := d.offer(t, d.adminA)
	// The run again brought a new question too.
	for i := range 6 {
		contact := create(t, d.api, d.adminA, "/api/v1/contacts", map[string]any{"name": fmt.Sprintf("Leaver %d", i), "email": fmt.Sprintf("leaver%d@customer-a.example", i)})
		id := seedResolvedConversation(t, d.api, d.pool, d.adminA, d.workspaceA, contact, "Cancel my subscription", "Cancel my subscription please", "note", "Done.")
		if _, err := d.pool.Exec(context.Background(), `INSERT INTO import_items(workspace_id, source, entity, source_id, target_id, status) VALUES ($1, $2, 'ticket', $3::text, $3::text::uuid, 'done')`,
			d.workspaceA, importDraftsSource, id); err != nil {
			t.Fatal(err)
		}
	}
	d.importFinished(t)
	again := d.offer(t, d.adminA)
	titles := topicTitles(again)
	if d.offers(t) != "1" || again.Status != domain.KBImportDraftsReady || !slices.Contains(titles, "Cancel my subscription") {
		t.Fatalf("after running the import again: %s offers, topics %q, want one with the new question", d.offers(t), titles)
	}
	for _, title := range topicTitles(first) {
		if !slices.Contains(titles, title) {
			t.Fatalf("topics %q lost %q, which nobody had started", titles, title)
		}
	}
	kbCall(t, d.api, http.MethodPost, d.startPath(again), map[string]any{"cost_micro_usd": nil}, d.adminA, http.StatusAccepted, nil)
	ctx := context.Background()
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.QueueKBImportDrafts(ctx, tx, d.workspaceA, importDraftsSource, "OK", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if d.offers(t) != "1" || d.offer(t, d.adminA).Status != domain.KBImportDraftsRunning {
		t.Fatal("a run of the import while its drafts are written made another offer")
	}
}

// While an offer's drafts are written, it stays the one shown, with its Stop, even when another import
// makes a newer offer.
func TestARunningOfferStaysShownWhenAnotherImportFinishes(t *testing.T) {
	d := newImportDraftsDesk(t)
	d.importFinished(t)
	offer := d.offer(t, d.adminA)
	kbCall(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"cost_micro_usd": nil}, d.adminA, http.StatusAccepted, nil)
	// A Help Scout import finished later and is reading its topics.
	d.importEnded(t, "helpscout:mailbox:7", "OK")
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO kb_import_drafts(workspace_id, source, import_finished_at, status, created_at)
		VALUES ($1, 'helpscout:mailbox:8', now(), 'ready', now() + interval '1 minute')`, d.workspaceA); err != nil {
		t.Fatal(err)
	}
	if d.offers(t) != "3" {
		t.Fatalf("%s offers, want the two newer ones too", d.offers(t))
	}
	if shown := d.offer(t, d.adminA); shown.ID != offer.ID || shown.Status != domain.KBImportDraftsRunning {
		t.Fatalf("shown %+v, want the running offer", shown)
	}
}

// A topic whose gap was dismissed no longer needs its article: it is not drafted or priced.
func TestADismissedTopicIsNotDraftedAndDuplicatesAreRefused(t *testing.T) {
	d := newImportDraftsDesk(t)
	d.importFinished(t)
	offer := d.offer(t, d.adminA)
	password := d.topic(t, offer, "Reset my password")
	kbCall(t, d.api, http.MethodPatch, "/api/v1/kb/gaps/"+password.GapID, map[string]any{"status": "dismissed"}, d.adminA, http.StatusOK, nil)
	offer = d.offer(t, d.adminA)
	if topic := d.topic(t, offer, "Reset my password"); topic.Status != domain.KBImportTopicClosed || slices.Contains(offer.Draftable(), password.GapID) ||
		offer.Estimate.Drafts != len(offer.Topics)-1 {
		t.Fatalf("dismissed topic %+v, estimate %+v", topic, offer.Estimate)
	}
	wantResponse(t, request(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"gap_ids": []string{password.GapID}, "cost_micro_usd": nil}, d.adminA, nil),
		http.StatusBadRequest, "invalid_request")
	refund := d.topic(t, offer, "Refund an order").GapID
	wantResponse(t, request(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"gap_ids": []string{refund, refund}, "cost_micro_usd": nil}, d.adminA, nil),
		http.StatusBadRequest, "invalid_request")
	// Dismissed after the start, before its draft is written: skipped for that reason, without a call.
	kbCall(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"gap_ids": []string{refund}, "cost_micro_usd": nil}, d.adminA, http.StatusAccepted, nil)
	kbCall(t, d.api, http.MethodPatch, "/api/v1/kb/gaps/"+refund, map[string]any{"status": "dismissed"}, d.adminA, http.StatusOK, nil)
	d.runUntilIdle(t)
	if topic := d.topic(t, d.offer(t, d.adminA), "Refund an order"); topic.Status != domain.KBImportTopicClosed || len(d.articleRequests()) != 0 {
		t.Fatalf("topic dismissed while queued = %+v after %d calls, want skipped_closed without a call", topic, len(d.articleRequests()))
	}
	if stored := queryString(t, d.pool, `SELECT status FROM kb_import_draft_topics WHERE workspace_id=$1 AND gap_id=$2`, d.workspaceA, refund); stored != domain.KBImportTopicClosed {
		t.Fatalf("stored status %s", stored)
	}
}

// An import's drafts are written one at a time per workspace: a Stop loses at most the call under way.
func TestAnImportsDraftsAreWrittenOneAtATime(t *testing.T) {
	d := newImportDraftsDesk(t)
	d.importFinished(t)
	offer := d.offer(t, d.adminA)
	release := make(chan struct{})
	entered := make(chan struct{}, 10)
	d.fake.Answer = func(aiprovider.Request) (aiprovider.Response, error) {
		entered <- struct{}{}
		<-release
		return articleAnswer("An answer", "Open Settings.").Response, nil
	}
	kbCall(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"cost_micro_usd": nil}, d.adminA, http.StatusAccepted, nil)
	if err := d.worker.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-entered
	running := queryString(t, d.pool, `SELECT count(*)::text FROM ai_tasks WHERE workspace_id=$1 AND kind='kb_import_draft' AND state='running'`, d.workspaceA)
	if err := d.worker.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	again := queryString(t, d.pool, `SELECT count(*)::text FROM ai_tasks WHERE workspace_id=$1 AND kind='kb_import_draft' AND state='running'`, d.workspaceA)
	close(release)
	d.worker.Wait()
	if running != "1" || again != "1" {
		t.Fatalf("%s then %s import drafts ran at once, want 1", running, again)
	}
}

// A collection put in the trash while the drafts are written fails their topics without a call.
func TestATrashedCollectionFailsTheDraftsWithoutACall(t *testing.T) {
	d := newImportDraftsDesk(t)
	d.importFinished(t)
	offer := d.offer(t, d.adminA)
	kbCall(t, d.api, http.MethodPost, d.startPath(offer), map[string]any{"cost_micro_usd": nil}, d.adminA, http.StatusAccepted, nil)
	if _, err := d.pool.Exec(context.Background(), `UPDATE kb_collections SET deleted_at=now() WHERE workspace_id=$1`, d.workspaceA); err != nil {
		t.Fatal(err)
	}
	d.runUntilIdle(t)
	after := d.offer(t, d.adminA)
	for _, topic := range after.Topics {
		if topic.Status != domain.KBImportTopicFailed || topic.ErrorCode == nil || *topic.ErrorCode != "no_collection" {
			t.Fatalf("topic %+v, want failed no_collection", topic)
		}
	}
	if len(d.articleRequests()) != 0 || after.Status != domain.KBImportDraftsDone {
		t.Fatalf("%d calls, offer %s", len(d.articleRequests()), after.Status)
	}
}

// A provider whose key cannot be opened any more does not take the gaps list down.
func TestTheGapsListStaysWhenTheDraftProviderCannotBeOpened(t *testing.T) {
	d := newImportDraftsDesk(t)
	d.importFinished(t)
	if _, err := d.pool.Exec(context.Background(), `UPDATE ai_providers SET sealed_key='\x00'::bytea WHERE workspace_id=$1`, d.workspaceA); err != nil {
		t.Fatal(err)
	}
	offer := d.offer(t, d.adminA)
	if offer == nil || offer.AI.On || offer.Estimate.CostMicroUSD != nil || len(offer.Topics) == 0 {
		t.Fatalf("offer = %+v, want its topics shown with AI off", offer)
	}
}
