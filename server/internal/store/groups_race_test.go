package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// A conversation being moved into a group holds the group: archiving or removing it waits, then sees
// the conversation in it.
func TestArchivingAGroupWaitsForAConversationBeingMovedIn(t *testing.T) {
	ctx := context.Background()
	pool := databasetest.Pool(t)
	db := database.New(pool)
	desk := store.New(pool)
	workspace := testWorkspace(t, pool, "group-race")
	group, err := desk.CreateGroup(ctx, workspace, "", store.GroupInput{Name: "Billing", Source: domain.GroupSourcePerson})
	if err != nil {
		t.Fatal(err)
	}
	var conversation string
	if err := db.InWorkspace(ctx, workspace, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `WITH k AS (INSERT INTO contacts(workspace_id,name) VALUES($1,'Kim') RETURNING id)
			INSERT INTO conversations(workspace_id,contact_id,subject) SELECT $1,k.id,'Invoice' FROM k RETURNING id::text`, workspace).Scan(&conversation)
	}); err != nil {
		t.Fatal(err)
	}

	moved, commit, committed := make(chan error, 1), make(chan struct{}), make(chan error, 1)
	go func() {
		target := &group.ID
		committed <- db.InWorkspace(ctx, workspace, func(tx pgx.Tx) error {
			_, err := store.UpdateConversationIn(ctx, tx, workspace, conversation, store.ConversationUpdate{Group: &target})
			moved <- err
			<-commit
			return err
		})
	}()
	if err := <-moved; err != nil {
		close(commit)
		t.Fatal(err)
	}
	archived, deleted := make(chan error, 1), make(chan error, 1)
	yes := true
	go func() {
		_, err := desk.UpdateGroup(ctx, workspace, "", group.ID, store.GroupChange{Seen: &group.UpdatedAt, Archived: &yes})
		archived <- err
	}()
	go func() { deleted <- desk.DeleteGroup(ctx, workspace, group.ID) }()
	select {
	case err := <-archived:
		t.Fatalf("archived during a move: %v", err)
	case err := <-deleted:
		t.Fatalf("removed during a move: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	close(commit)
	if err := <-committed; err != nil {
		t.Fatal(err)
	}
	if err := <-archived; err != nil {
		t.Fatalf("archive: %v", err)
	}
	if err := <-deleted; !errors.Is(err, domain.ErrGroupInUse) {
		t.Fatalf("delete: %v", err)
	}
}
