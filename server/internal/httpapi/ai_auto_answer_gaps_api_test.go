package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// The daily gap loop of auto-answer (#281 Must 3): what AI could not answer becomes a knowledge gap.

func (d draftDesk) buildGaps(t *testing.T) {
	t.Helper()
	if _, err := store.New(d.pool).BuildKBGaps(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (d draftDesk) gapOfKind(t *testing.T, kind string) domain.KBGapDetail {
	t.Helper()
	var list struct {
		Items []domain.KBGap `json:"items"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/kb/gaps?kind="+kind, nil, d.adminA, nil), &list)
	if len(list.Items) != 1 {
		t.Fatalf("gaps of %s = %+v", kind, list.Items)
	}
	var detail domain.KBGapDetail
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/kb/gaps/"+list.Items[0].ID, nil, d.adminA, nil), &detail)
	return detail
}

// An automatic draft that found information missing, answered by a person in their own words, is a gap that
// says what was missing, with the person's reply by name, and lists the conversation.
func TestADraftThatNeededInfoBecomesAKnowledgeGapWithTheReplyThatAnsweredIt(t *testing.T) {
	d := newDraftDesk(t)
	d.autoDraftsOn(t)
	conversation := create(t, d.api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": d.contactA, "subject": "Warranty"})
	yes := true
	d.alignedEmail(t, d.workspaceA, conversation, "How long is the warranty on the X200?", &yes)
	d.writeAutomaticDraft(t, conversation, shadowAnswer("Hi Ada, the warranty depends on the model.", []string{"kb1"}, "The warranty period of the X200", true))
	kbCall(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/messages", map[string]any{"kind": "outgoing", "body": "The X200 has a two year warranty from the day you bought it."},
		d.adminA, http.StatusCreated, nil)
	d.buildGaps(t)
	gap := d.gapOfKind(t, "draft_missing_info")
	if gap.Title != "The warranty period of the X200" || gap.ConversationCount != 1 || len(gap.Conversations) != 1 || gap.Conversations[0].ConversationID != conversation {
		t.Fatalf("gap = %+v", gap)
	}
	if len(gap.Signals) != 1 || gap.Signals[0].Note == nil || !strings.Contains(*gap.Signals[0].Note, ": The X200 has a two year warranty") || strings.HasPrefix(*gap.Signals[0].Note, ":") {
		t.Fatalf("signals = %+v", gap.Signals)
	}
	// Another reply queues nothing more; workspace B sees none of it.
	kbCall(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/messages", map[string]any{"kind": "outgoing", "body": "Anything else?"}, d.adminA, http.StatusCreated, nil)
	d.buildGaps(t)
	if again := d.gapOfKind(t, "draft_missing_info"); len(again.Signals) != 1 {
		t.Fatalf("signals after a second reply = %+v", again.Signals)
	}
	var b struct {
		Items []domain.KBGap `json:"items"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/kb/gaps?kind=draft_missing_info", nil, d.adminB, nil), &b)
	if len(b.Items) != 0 {
		t.Fatalf("B sees A's gap: %+v", b.Items)
	}
}

// "It didn't" is a gap named by what the customer asked, with the article AI cited.
func TestItDidntBecomesAKnowledgeGap(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	conversation, _, token := d.sentByAI(t)
	feedbackPost(t, d.api, token, "didnt")
	d.buildGaps(t)
	gap := d.gapOfKind(t, "auto_answer_handoff")
	if gap.Title != "Printer jam" || len(gap.Conversations) != 1 || gap.Conversations[0].ConversationID != conversation ||
		len(gap.Signals) != 1 || gap.Signals[0].Note == nil || *gap.Signals[0].Note != "Printer paper jams" {
		t.Fatalf("gap = %+v", gap)
	}
}

// An article made from a gap drafts the next question at once, and AI sends from it only once 10 drafts from
// it are sent as written (#281 Q18).
func TestAnArticleFromAGapDraftsTheNextQuestionButSendsOnlyAfterItsGate(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	collection := kbCollection(t, d.api, d.adminA, map[string]any{"name": "Warranty"}).ID
	article := kbArticle(t, d.api, d.adminA, map[string]any{"collection_id": collection, "title": "Warranty of the X200", "body_md": "Two years.", "status": "published"})
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO kb_gaps(workspace_id,title,query_key,status,fixed_by_article_id,first_seen,last_seen,status_changed_at)
		VALUES($1,'warranty x200','warranty x200','fixed',$2,now(),now(),now())`, d.workspaceA, article.ID); err != nil {
		t.Fatal(err)
	}
	buildAIRetrieval(t, d.pool)
	conversation := create(t, d.api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": d.contactA, "subject": "Warranty"})
	yes := true
	d.alignedEmail(t, d.workspaceA, conversation, "How long is the warranty?", &yes)
	draft := d.writeAutomaticDraft(t, conversation, shadowAnswer("Hi Ada, the X200 has two years.", []string{"kb1"}, "", true))
	if draft.Text == nil {
		t.Fatal("no draft was written from the new article")
	}
	if row := d.autoSendOf(t, draft.ID); row.At != nil {
		t.Fatalf("a draft citing a new article is held to be sent: %+v", row)
	}
	var readiness store.AutoAnswerReadiness
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, d.adminA, nil), &readiness)
	from := articleGate(readiness, article.ID)
	if jam := articleGate(readiness, d.articleA); jam == nil || jam.FromGap {
		t.Fatalf("jam article = %+v", jam)
	}
	if from != nil && (!from.FromGap || from.Gate != store.GateClosed) {
		t.Fatalf("article from the gap = %+v", from)
	}
}

// The first 7 days count from the workspace's creation, or from its newest finished import that was not
// undone (#281 Q13), and the agent reads them on Results.
func TestCoverageByDaySinceStartShowsTheTargetAndImportCountsFromTheImport(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	d.sentByAI(t)
	type since struct {
		Day      int    `json:"day"`
		From     string `json:"from"`
		Target   float64
		Days     []struct{ Questions int }
		Awaiting int `json:"awaiting"`
	}
	read := func() *since {
		runResultsWorker(t, d.pool)
		var page struct {
			Current struct {
				Windows map[string]struct {
					AI struct {
						AutoAnswer struct {
							SinceStart *since `json:"since_start"`
						} `json:"auto_answer"`
					} `json:"ai"`
				} `json:"windows"`
			} `json:"current"`
		}
		decode(t, request(t, d.api, http.MethodGet, "/api/v1/results", nil, d.adminA, nil), &page)
		return page.Current.Windows["7d"].AI.AutoAnswer.SinceStart
	}
	s := read()
	if s == nil || s.Day != 1 || s.From != "workspace" || s.Target != 0.8 || len(s.Days) != 1 || s.Days[0].Questions != 1 || s.Awaiting != 1 {
		t.Fatalf("since the workspace started = %+v", s)
	}
	// An import that finished two days ago moves the start to it.
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO import_jobs(workspace_id,kind,source,domain,state,phase,status,finished_at)
		VALUES($1,'import','freshdesk','acme.freshdesk.com','finished','full','OK',now()-interval '2 days')`, d.workspaceA); err != nil {
		t.Fatal(err)
	}
	if _, err := d.pool.Exec(context.Background(), `UPDATE workspaces SET created_at=now()-interval '20 days' WHERE id=$1`, d.workspaceA); err != nil {
		t.Fatal(err)
	}
	if _, err := d.pool.Exec(context.Background(), `UPDATE results_state SET computed_at=NULL WHERE workspace_id=$1`, d.workspaceA); err != nil {
		t.Fatal(err)
	}
	if s := read(); s == nil || s.From != "import" || s.Day < 2 || s.Day > 3 {
		t.Fatalf("since the import = %+v", s)
	}
}
