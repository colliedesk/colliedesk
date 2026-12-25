package httpapi_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// draftEnds listens for what the server says about drafts.
func draftEnds(t *testing.T, d draftDesk) func(t *testing.T, draft string) {
	t.Helper()
	conn, err := d.pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Release)
	if _, err := conn.Exec(context.Background(), `LISTEN `+store.LiveNotifyChannel); err != nil {
		t.Fatal(err)
	}
	return func(t *testing.T, draft string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		for {
			notification, err := conn.Conn().WaitForNotification(ctx)
			if err != nil {
				t.Fatalf("no notification that draft %s ended: %v", draft, err)
			}
			if notification.Payload == d.workspaceA+":draft:"+draft {
				return
			}
		}
	}
}

// Every way a pending draft stops being written tells the request waiting for it.
func TestEveryEndOfADraftNotifiesItsWaiter(t *testing.T) {
	d := newDraftDesk(t)
	d.autoDraftsOn(t)
	ended := draftEnds(t, d)
	conversation := func(subject string) string {
		return create(t, d.api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": d.contactA, "subject": subject})
	}
	automatic := func(subject string) (string, string) {
		id := conversation(subject)
		d.customerWrites(t, d.workspaceA, id, "The printer is down.", nil)
		return id, d.automaticDraft(t, d.adminA, id).ID
	}

	t.Run("ready", func(t *testing.T) {
		id, draft := automatic("Ready")
		d.fake.Script(draftAnswer("Open tray two.", nil, ""))
		d.due(t, id)
		d.run(t)
		ended(t, draft)
	})
	t.Run("the provider failed", func(t *testing.T) {
		id, draft := automatic("Failed")
		d.fake.Script(aiprovider.FakeReply{Err: &aiprovider.Error{Code: aiprovider.ErrorAuth}})
		d.due(t, id)
		d.run(t)
		ended(t, draft)
	})
	t.Run("overtaken by a reply while written", func(t *testing.T) {
		id, draft := automatic("Overtaken")
		d.fake.Answer = func(aiprovider.Request) (aiprovider.Response, error) {
			if _, err := d.pool.Exec(context.Background(), `INSERT INTO messages(workspace_id,conversation_id,kind,body) VALUES($1,$2,'outgoing','On it.')`, d.workspaceA, id); err != nil {
				return aiprovider.Response{}, err
			}
			return draftAnswer("Open tray two.", nil, "").Response, nil
		}
		defer func() { d.fake.Answer = nil }()
		d.due(t, id)
		d.run(t)
		ended(t, draft)
	})
	t.Run("replaced by a newer one while the provider was busy", func(t *testing.T) {
		id, draft := automatic("Replaced")
		d.fake.Answer = func(aiprovider.Request) (aiprovider.Response, error) {
			d.customerWrites(t, d.workspaceA, id, "And the scanner?", nil)
			return aiprovider.Response{}, &aiprovider.Error{Code: aiprovider.ErrorUnavailable}
		}
		defer func() { d.fake.Answer = nil }()
		d.due(t, id)
		d.run(t)
		if got := d.automaticTasks(t, id); got != "2:cancelled/superseded,queued/-" {
			t.Fatalf("automatic drafts = %s", got)
		}
		ended(t, draft)
	})
	t.Run("stopped by a limit when its turn came", func(t *testing.T) {
		id, draft := automatic("Limit")
		draftsPerDay := 0
		if _, err := d.service.SetAutomaticLimits(context.Background(), d.workspaceA, ai.Actor{}, 300, 30, &draftsPerDay, nil, nil); err != nil {
			t.Fatal(err)
		}
		d.due(t, id)
		d.run(t)
		ended(t, draft)
		draftsPerDay = 300
		if _, err := d.service.SetAutomaticLimits(context.Background(), d.workspaceA, ai.Actor{}, 300, 30, &draftsPerDay, nil, nil); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a person asked for their own", func(t *testing.T) {
		id, draft := automatic("Asked")
		d.ask(t, d.adminA, id, "")
		ended(t, draft)
	})
	t.Run("a person asked again", func(t *testing.T) {
		id := conversation("Asked again")
		first := d.ask(t, d.adminA, id, "")
		d.ask(t, d.adminA, id, "Shorter")
		ended(t, first.ID)
	})
	t.Run("discarded while written", func(t *testing.T) {
		id := conversation("Discarded")
		draft := d.ask(t, d.adminA, id, "")
		kbCall(t, d.api, http.MethodPost, "/api/v1/conversations/"+id+"/ai-drafts/"+draft.ID+"/discard", nil, d.adminA, http.StatusOK, nil)
		ended(t, draft.ID)
	})
}
