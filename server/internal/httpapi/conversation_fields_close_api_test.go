package httpapi_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/colliedesk/colliedesk/server/internal/database"
)

// Required fields stop a person or an agent who resolves. What closes by itself, or gives back a
// status from before, goes through: nobody is there to fill the field in.
func TestAutomationClosesWithoutRequiredFields(t *testing.T) {
	rules := newTimeRuleDesk(t, "Close Desk")
	d := &fieldDesk{t: t, api: rules.api, pool: rules.pool, admin: rules.admin}

	// Before the field is required: one conversation resolved without it, for the macro's undo.
	done := d.conversation("Done before")
	d.set(done, "resolved", nil, http.StatusOK)
	d.field("Order number", "text", true)

	t.Run("a saved reply's undo", func(t *testing.T) {
		reopen := create(t, d.api, d.admin, "/api/v1/saved-replies", map[string]any{"title": "Reopen", "body": "Looking again.", "actions": map[string]any{"status": "open"}})
		application := applyReply(t, d.api, d.admin, done, reopen, map[string]any{})
		undoApplication(t, d.api, d.admin, application.ID)
		if status := d.status(done); status != "resolved" {
			t.Fatalf("status after undo = %s", status)
		}
	})
	t.Run("an arrival rule", func(t *testing.T) {
		rule := addRule(t, d.api, d.admin, map[string]any{"name": "Receipts", "conditions": []map[string]any{{"field": "subject", "value": "receipt"}},
			"actions": map[string]any{"status": "resolved"}})
		opened := rules.mail(t, "a-1", "Your receipt")
		if status := d.status(opened); status != "resolved" {
			t.Fatalf("status = %s", status)
		}
		changeRule(t, d.api, d.admin, rule.ID, map[string]any{"enabled": false})
	})
	t.Run("a rule after a wait", func(t *testing.T) {
		rules.addTimeRule(t, map[string]any{"name": "Stale", "wait": map[string]any{"state": "waiting_on_team", "hours": 4}, "actions": map[string]any{"status": "closed"}})
		opened := rules.mail(t, "t-1", "Stale question")
		rules.round(t, time.Now().Add(5*time.Hour))
		if status := d.status(opened); status != "closed" {
			t.Fatalf("status = %s", status)
		}
	})
	t.Run("a move that closes the source", func(t *testing.T) {
		from := rules.mail(t, "m-1", "Twice one")
		into := rules.mail(t, "m-2", "Twice two")
		message := queryString(t, d.pool, `SELECT id::text FROM messages WHERE conversation_id=$1 ORDER BY created_at LIMIT 1`, from)
		d.do(http.MethodPost, "/api/v1/conversations/"+from+"/messages/move",
			map[string]any{"message_ids": []string{message}, "to": map[string]any{"conversation_id": into}, "close_source": true}, http.StatusOK)
		if status := d.status(from); status != "closed" {
			t.Fatalf("status = %s", status)
		}
	})
}

// A resolve waits for a change to the conversation's values that is being written, and checks what is
// there once it commits: a value erased meanwhile does not slip past.
func TestTwoClosesAtOnceBothCheck(t *testing.T) {
	d := newFieldDesk(t)
	order := d.field("Order number", "text", true)
	conversation := d.conversation("Race")
	d.set(conversation, "", map[string]any{order.ID: "A-1"}, http.StatusOK)
	workspaceID := queryString(t, d.pool, `SELECT workspace_id::text FROM conversations WHERE id=$1`, conversation)
	erased, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- database.New(d.pool).InWorkspace(context.Background(), workspaceID, func(tx pgx.Tx) error {
			if _, err := tx.Exec(context.Background(), `SELECT 1 FROM conversations WHERE workspace_id=$1 AND id=$2 FOR NO KEY UPDATE`, workspaceID, conversation); err != nil {
				return err
			}
			if _, err := tx.Exec(context.Background(), `DELETE FROM conversation_field_values WHERE workspace_id=$1 AND conversation_id=$2`, workspaceID, conversation); err != nil {
				return err
			}
			erased <- struct{}{}
			<-release
			return nil
		})
	}()
	select {
	case <-erased:
	case err := <-done:
		t.Fatal(err)
	}
	resolved := make(chan int, 1)
	go func() {
		resolved <- request(t, d.api, http.MethodPatch, "/api/v1/conversations/"+conversation, map[string]any{"status": "resolved"}, d.admin, nil).Code
	}()
	waitForLockWait(t, d.pool)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if code := <-resolved; code != http.StatusConflict {
		t.Fatalf("resolve = %d, want 409 once the value is gone", code)
	}
}
