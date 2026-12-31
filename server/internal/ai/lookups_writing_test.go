package ai_test

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/lookup/lookuptest"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// watch replaces the tool with one that runs during while each call is out, as a person waiting for the draft
// does.
func (l *lookupEnv) watch(t *testing.T, during func()) {
	t.Helper()
	l.stand.Add(lookuptest.Tool{Name: "get_subscription", ReadOnly: true, Schema: lookuptest.Object("email", "n"),
		Answer: func(map[string]any) (*mcp.CallToolResult, error) {
			during()
			return lookuptest.Text("Plan Pro")
		}})
	checked, err := l.service.CheckLookupServer(context.Background(), l.a.id, l.actor(l.a), l.server.ID)
	if err != nil {
		t.Fatal(err)
	}
	l.allow(t, l.a, checked, map[string]string{"get_subscription": "email"})
}

func TestADraftShowsItsLookupsWhileItIsWritten(t *testing.T) {
	l := newLookupEnv(t)
	conversation := l.conversation(t, l.a)
	var id string
	var single, listed [][]string
	l.watch(t, func() {
		draft, err := l.service.GetDraft(context.Background(), l.a.id, conversation, id)
		if err != nil || draft.Status != ai.DraftRunning {
			t.Errorf("draft = %s, %v", draft.Status, err)
		}
		single = append(single, errorCodes(draft))
		drafts, _, err := l.service.ListDrafts(context.Background(), l.a.id, conversation, "", 5)
		if err != nil || len(drafts) != 1 {
			t.Errorf("drafts = %+v, %v", drafts, err)
			return
		}
		listed = append(listed, errorCodes(drafts[0]))
	})
	l.fake.Script(asks(lookupTool, `{"n":"1"}`), asks(lookupTool, `{"n":"2"}`), writes("Hello."))
	id = l.draftOn(t, l.a, conversation)
	l.tick(t)
	want := [][]string{{"started"}, {"ok", "started"}}
	if !reflect.DeepEqual(single, want) || !reflect.DeepEqual(listed, want) {
		t.Fatalf("while it was written: read %v, listed %v, want %v", single, listed, want)
	}
	if draft := l.read(t, l.a, conversation, id); draft.Status != ai.DraftReady || !reflect.DeepEqual(errorCodes(draft), []string{"ok", "ok"}) {
		t.Fatalf("%s, %v", draft.Status, errorCodes(draft))
	}
}

func TestADraftWaitingForItsNextTryShowsWhatItLookedUp(t *testing.T) {
	l := newLookupEnv(t)
	busy := aiprovider.FakeReply{Err: &aiprovider.Error{Code: aiprovider.ErrorOverloaded, Status: 529}}
	l.fake.Script(asks(lookupTool, `{}`), busy, writes("Hello."))
	conversation := l.conversation(t, l.a)
	id := l.draftOn(t, l.a, conversation)
	l.tick(t)
	if draft := l.read(t, l.a, conversation, id); draft.Status != ai.DraftQueued || !reflect.DeepEqual(errorCodes(draft), []string{"ok"}) {
		t.Fatalf("%s, %v", draft.Status, errorCodes(draft))
	}
	// Written without it after all: the ready draft names only what it used.
	l.clock.Add(10 * time.Minute)
	l.tick(t)
	if draft := l.read(t, l.a, conversation, id); draft.Status != ai.DraftReady || len(draft.Lookups) != 0 {
		t.Fatalf("%s, %v", draft.Status, errorCodes(draft))
	}
}

// A server that stopped mid-call leaves the call open in the log. Nothing is asking then, and the next
// try asks again: the open one must not stand beside it as a second lookup that never ends.
func TestALookupLeftOpenByAStopIsNotShownAsRunning(t *testing.T) {
	l := newLookupEnv(t)
	conversation := l.conversation(t, l.a)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	release := make(chan struct{})
	defer close(release)
	var once sync.Once
	var id string
	var again []string
	l.watch(t, func() {
		first := false
		once.Do(func() { first = true })
		if first {
			stop()
			select {
			case <-release:
			case <-time.After(time.Second):
			}
			return
		}
		draft, err := l.service.GetDraft(context.Background(), l.a.id, conversation, id)
		if err != nil {
			t.Error(err)
		}
		again = errorCodes(draft)
	})
	l.fake.Script(asks(lookupTool, `{}`), asks(lookupTool, `{}`), writes("Hello."))
	id = l.draftOn(t, l.a, conversation)
	if err := l.worker.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	l.worker.Wait()
	if draft := l.read(t, l.a, conversation, id); draft.Status != ai.DraftQueued || len(draft.Lookups) != 0 {
		t.Fatalf("%s shows %v", draft.Status, errorCodes(draft))
	}
	l.tick(t)
	if !reflect.DeepEqual(again, []string{"started"}) {
		t.Fatalf("the second try shows %v", again)
	}
}
