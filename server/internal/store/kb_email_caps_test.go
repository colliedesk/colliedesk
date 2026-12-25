package store_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// Drafts of mail delivered at once, all past the read before the transaction, never go over the cap:
// it is counted again under the knowledge base's lock, and the rest are dropped, counted on one row.
func TestKBEmailDraftsAtOnceStopAtTheCap(t *testing.T) {
	pool := databasetest.Pool(t)
	ctx := context.Background()
	s := store.New(pool)
	workspace := testWorkspace(t, pool, "kb-email-caps")
	collection, err := s.CreateKBCollection(ctx, workspace, store.Actor{}, store.KBCollectionInput{Name: "Guides", Slug: "guides"})
	if err != nil {
		t.Fatal(err)
	}
	var member string
	if err := pool.QueryRow(ctx, `INSERT INTO agents(workspace_id,email,role) VALUES($1,'ann@kb-email-caps.example.com','admin') RETURNING id::text`, workspace).Scan(&member); err != nil {
		t.Fatal(err)
	}
	const mails = 6
	errs := make([]error, mails)
	atOnce(mails, func(i int) {
		_, errs[i] = s.CreateKBEmailDraft(ctx, workspace, store.Actor{AgentID: member}, store.KBEmailDraft{
			MessageID: fmt.Sprintf("at-once-%d@example.com", i), Caps: domain.KBEmailCaps{PerSender: 2, PerWorkspace: 100},
			Article: store.KBArticleInput{CollectionID: collection.ID, Title: fmt.Sprint("Mail ", i), BodyMD: "Text.", Status: domain.KBDraft},
		})
	})
	created := 0
	for i, err := range errs {
		var capped *domain.KBEmailCapError
		switch {
		case err == nil:
			created++
		case errors.As(err, &capped) && capped.Reason == domain.KBEmailSenderHourlyCap:
		default:
			t.Fatalf("mail %d: %v, want a draft or sender_hourly_cap", i, err)
		}
	}
	if created != 2 {
		t.Fatalf("drafts = %d, want the cap of 2", created)
	}
	var rows, count, limit int
	if err := pool.QueryRow(ctx, `SELECT count(*), COALESCE(sum(count),0), COALESCE(max("limit"),0) FROM kb_email_drops WHERE workspace_id=$1 AND sender_agent_id=$2`,
		workspace, member).Scan(&rows, &count, &limit); err != nil {
		t.Fatal(err)
	}
	if rows != 1 || count != mails-2 || limit != 2 {
		t.Fatalf("drop rows %d, count %d, limit %d; want 1 row counting %d at limit 2", rows, count, limit, mails-2)
	}
	// The read before the transaction counts the same drafts.
	sender, err := s.KBEmailSenderOf(ctx, workspace, "ANN@kb-email-caps.example.com", "new@example.com", "")
	if err != nil || sender.SenderRecent != 2 || sender.WorkspaceRecent != 2 {
		t.Fatalf("sender = %+v, %v; want 2 recent drafts of the member and of the workspace", sender, err)
	}
}

// Members whose mail was dropped in the same hour, and their workspace, can still be deleted: the
// rows of members whose accounts go meet on no unique key.
func TestAWorkspaceWithKBEmailDropsCanBeDeleted(t *testing.T) {
	pool := databasetest.Pool(t)
	ctx := context.Background()
	workspace := testWorkspace(t, pool, "kb-email-drops-delete")
	if _, err := pool.Exec(ctx, `WITH a AS (INSERT INTO agents(workspace_id,email,role) VALUES($1,'a@drops.example.com','admin'),($1,'b@drops.example.com','agent') RETURNING id)
		INSERT INTO kb_email_drops(workspace_id,reason,sender_agent_id,hour,"limit",count,first_at,last_at)
		SELECT $1,'workspace_hourly_cap',id,date_trunc('hour',now(),'UTC'),100,1,now(),now() FROM a`, workspace); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM agents WHERE workspace_id=$1`, workspace); err != nil {
		t.Fatalf("delete the members: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM workspaces WHERE id=$1`, workspace); err != nil {
		t.Fatalf("delete the workspace: %v", err)
	}
}
