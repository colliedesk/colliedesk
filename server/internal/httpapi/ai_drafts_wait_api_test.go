package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/livechat"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// waitDesk is a draft desk whose waits are woken only by a notification: the server's own reads of a
// waiting draft are far apart, so an answer that comes at once came from the hub.
func waitDesk(t *testing.T) (draftDesk, *livechat.Hub) {
	t.Helper()
	d := newDraftDesk(t)
	runLive(t, d.api)
	d.service.SetDraftWaitRecheck(20 * time.Second)
	d.autoDraftsOn(t)
	return d, d.api.(*httpapi.Server).LiveHub()
}

func (d draftDesk) waiting(t *testing.T, subject string) (conversation, draft string) {
	t.Helper()
	conversation = create(t, d.api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": d.contactA, "subject": subject})
	d.customerWrites(t, d.workspaceA, conversation, "The printer is down.", nil)
	return conversation, d.automaticDraft(t, d.adminA, conversation).ID
}

type waited struct {
	response *httptest.ResponseRecorder
	at       time.Time
}

// hold starts GET ?wait=20 for the draft and returns once the server holds it.
func (d draftDesk) hold(t *testing.T, hub *livechat.Hub, token, conversation, draft string) <-chan waited {
	t.Helper()
	before := hub.Waiting()
	answered := make(chan waited, 1)
	go func() {
		response := request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation+"/ai-drafts/"+draft+"?wait=20", nil, token, nil)
		answered <- waited{response, time.Now()}
	}()
	for deadline := time.Now().Add(5 * time.Second); hub.Waiting() == before; {
		if time.Now().After(deadline) {
			t.Fatal("the request was never held")
		}
		time.Sleep(time.Millisecond)
	}
	// Past its first read, so only a wake-up can answer it.
	time.Sleep(50 * time.Millisecond)
	return answered
}

func within(t *testing.T, answered <-chan waited, since time.Time) ai.Draft {
	t.Helper()
	select {
	case got := <-answered:
		if got.response.Code != http.StatusOK {
			t.Fatalf("wait: %d %s", got.response.Code, got.response.Body.String())
		}
		if took := got.at.Sub(since); took > time.Second {
			t.Fatalf("the wait answered %s after the change", took)
		}
		var draft ai.Draft
		decode(t, got.response, &draft)
		return draft
	case <-time.After(5 * time.Second):
		t.Fatal("the wait did not answer when the draft ended")
		return ai.Draft{}
	}
}

func TestAIDraftWaitAnswersWhenTheDraftIsReady(t *testing.T) {
	d, hub := waitDesk(t)
	conversation, draft := d.waiting(t, "Ready")
	answered := d.hold(t, hub, d.adminA, conversation, draft)
	d.fake.Script(draftAnswer("Open tray two.", nil, ""))
	d.due(t, conversation)
	since := time.Now()
	d.run(t)
	if got := within(t, answered, since); got.Status != ai.DraftReady || got.Text == nil || *got.Text != "Open tray two." {
		t.Fatalf("draft = %+v", got)
	}
}

func TestAIDraftWaitAnswersWhenItFails(t *testing.T) {
	d, hub := waitDesk(t)
	conversation, draft := d.waiting(t, "Failed")
	answered := d.hold(t, hub, d.adminA, conversation, draft)
	d.fake.Script(aiprovider.FakeReply{Err: &aiprovider.Error{Code: aiprovider.ErrorAuth}})
	d.due(t, conversation)
	since := time.Now()
	d.run(t)
	if got := within(t, answered, since); got.Status != ai.DraftFailed {
		t.Fatalf("draft = %+v", got)
	}
}

// Past the hub's cap a wait is served by reading again, as before: no 503.
func TestAIDraftWaitReadsAgainWhenTheHubIsFull(t *testing.T) {
	d, hub := waitDesk(t)
	hub.WithMax(0)
	conversation, draft := d.waiting(t, "Full")
	answered := make(chan waited, 1)
	go func() {
		response := request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation+"/ai-drafts/"+draft+"?wait=20", nil, d.adminA, nil)
		answered <- waited{response, time.Now()}
	}()
	time.Sleep(50 * time.Millisecond)
	d.fake.Script(draftAnswer("Open tray two.", nil, ""))
	d.due(t, conversation)
	since := time.Now()
	d.run(t)
	if got := within(t, answered, since); got.Status != ai.DraftReady {
		t.Fatalf("draft = %+v", got)
	}
}

func TestAIDraftWaitNeverCrossesWorkspaces(t *testing.T) {
	d, hub := waitDesk(t)
	conversation, draft := d.waiting(t, "Mine")
	// The other workspace knows both ids and still gets nothing, at once, and holds no waiter.
	since := time.Now()
	response := request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation+"/ai-drafts/"+draft+"?wait=20", nil, d.adminB, nil)
	if response.Code != http.StatusNotFound || time.Since(since) > time.Second {
		t.Fatalf("workspace B waiting for A's draft: %d after %s %s", response.Code, time.Since(since), response.Body.String())
	}
	if held := hub.Waiting(); held != 0 {
		t.Fatalf("%d waiters left", held)
	}
	// B waits for a draft of its own, not yet due: A's draft becoming ready says nothing to it.
	mine := d.ask(t, d.adminB, d.convoB, "")
	if _, err := d.pool.Exec(context.Background(), `UPDATE ai_tasks SET next_run_at=now()+interval '1 hour' WHERE workspace_id=$1`, d.workspaceB); err != nil {
		t.Fatal(err)
	}
	answered := d.hold(t, hub, d.adminB, d.convoB, mine.ID)
	d.fake.Script(draftAnswer("Open tray two.", nil, ""))
	d.due(t, conversation)
	d.run(t)
	select {
	case got := <-answered:
		t.Fatalf("workspace B's wait answered for A's draft: %d %s", got.response.Code, got.response.Body.String())
	case <-time.After(500 * time.Millisecond):
	}
	// B's own change answers it.
	since = time.Now()
	kbCall(t, d.api, http.MethodPost, "/api/v1/conversations/"+d.convoB+"/ai-drafts/"+mine.ID+"/discard", nil, d.adminB, http.StatusOK, nil)
	if got := within(t, answered, since); got.Status != ai.DraftCancelled {
		t.Fatalf("B's draft = %+v", got)
	}
}

// A server closing wakes its waits: a draft still being written is answered at once, so the request does
// not hold the shutdown (10 s) until its 20 s are up.
func TestAIDraftWaitAnswersWhenTheServerCloses(t *testing.T) {
	d := newDraftDesk(t)
	server := d.api.(*httpapi.Server)
	ctx, stop := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { server.RunLive(ctx); close(stopped) }()
	t.Cleanup(func() { stop(); <-stopped })
	select {
	case <-server.LiveHub().Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("the hub never listened")
	}
	d.autoDraftsOn(t)
	conversation, draft := d.waiting(t, "Closing")
	answered := d.hold(t, server.LiveHub(), d.adminA, conversation, draft)
	since := time.Now()
	stop()
	if got := within(t, answered, since); got.Status != ai.DraftQueued {
		t.Fatalf("draft = %+v", got)
	}
}

const draftWakeBudget = 100 * time.Millisecond

// TestAIDraftWakeLatencyBudget holds commit of a written draft to the held request's answer at most
// 100 ms p95: 100 rounds of GET ?wait=20, through the whole handler.
func TestAIDraftWakeLatencyBudget(t *testing.T) {
	d, hub := waitDesk(t)
	conversation, draft := d.waiting(t, "Budget")
	ctx := context.Background()
	durations := make([]time.Duration, 0, 100)
	for round := range 100 {
		if _, err := d.pool.Exec(ctx, `UPDATE ai_drafts SET status='pending',text=NULL,ready_at=NULL WHERE id=$1`, draft); err != nil {
			t.Fatal(err)
		}
		answered := d.hold(t, hub, d.adminA, conversation, draft)
		tx, err := d.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE ai_drafts SET status='ready',text='Open tray two.',ready_at=now() WHERE id=$1`, draft); err != nil {
			t.Fatal(err)
		}
		if err := store.NotifyDraftIn(ctx, tx, d.workspaceA, draft); err != nil {
			t.Fatal(err)
		}
		committed := time.Now()
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-answered:
			var written ai.Draft
			decode(t, got.response, &written)
			if written.Status != ai.DraftReady {
				t.Fatalf("round %d: %+v", round, written)
			}
			durations = append(durations, got.at.Sub(committed))
		case <-time.After(5 * time.Second):
			t.Fatalf("round %d: the wait did not answer", round)
		}
	}
	got := p95(durations)
	t.Logf("AI draft wake p95=%s", got)
	if got > draftWakeBudget {
		t.Fatalf("commit to answer p95 %s exceeds %s", got, draftWakeBudget)
	}
}
