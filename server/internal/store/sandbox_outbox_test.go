package store_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/channels/registry"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/sandbox"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// A reply in a sandbox looks sent and reaches nobody, on a server with no outgoing email too; and were
// its row ever queued (the database trigger gone), no worker would claim it.
func TestASandboxReplyIsSimulatedAndNeverClaimed(t *testing.T) {
	ctx := context.Background()
	db := database.New(databasetest.Pool(t))
	service := auth.NewWithDB(db, "https://desk.example.com")
	_, link, err := service.CreateWorkspace(ctx, "Acme", "admin@acme.test")
	if err != nil {
		t.Fatal(err)
	}
	_, token, _ := strings.Cut(link, "?token=")
	redeemed, err := service.Redeem(ctx, token, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := service.Authenticate(ctx, redeemed.Token, true)
	if err != nil {
		t.Fatal(err)
	}
	ref, _, err := service.CreateSandbox(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	if err := (&sandbox.Service{DB: db}).Seed(ctx, ref.ID, admin.Agent.Email); err != nil {
		t.Fatal(err)
	}
	// The zero outbound policy: no SMTP server at all.
	desk := store.NewWithDB(db).WithChannels(registry.New(registry.Config{}))
	var conversationID, agentID string
	if err := db.InWorkspace(ctx, ref.ID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT c.id::text,a.id::text FROM conversations c, agents a
			WHERE c.workspace_id=$1 AND a.workspace_id=$1 ORDER BY c.updated_at DESC LIMIT 1`, ref.ID).Scan(&conversationID, &agentID)
	}); err != nil {
		t.Fatal(err)
	}

	reply, err := desk.CreateMessage(ctx, ref.ID, conversationID, store.Actor{AgentID: agentID}, "outgoing", "Hello from the sandbox")
	if err != nil {
		t.Fatal(err)
	}
	if reply.Delivery == nil || reply.Delivery.Status != "sent" || !reply.Delivery.Simulated || reply.Delivery.LastError != nil || reply.Delivery.SentAt == nil {
		t.Fatalf("delivery = %+v", reply.Delivery)
	}

	// Nor is it anybody's first reply: a sandbox records no milestone.
	var milestones int
	if err := db.InWorkspace(ctx, ref.ID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM workspace_events WHERE workspace_id=$1`, ref.ID).Scan(&milestones)
	}); err != nil || milestones != 0 {
		t.Fatalf("milestones = %d %v", milestones, err)
	}

	later := time.Now().Add(time.Hour)
	if err := db.Privileged(ctx, database.PrivilegeMigrate, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `ALTER TABLE channel_outbox DISABLE TRIGGER sandbox_outbox`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE channel_outbox SET status='queued',next_attempt_at=now(),sent_at=NULL,simulated=false,locked_until=NULL WHERE workspace_id=$1`, ref.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	claimed, err := desk.ClaimDueOutbox(ctx, later, 10, time.Minute)
	if err != nil || len(claimed) != 0 {
		t.Fatalf("claimed %+v %v, want nothing of a sandbox", claimed, err)
	}
}
