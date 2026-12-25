package mailgate_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/mailgate"
)

type relay struct{ to []string }

func (r *relay) Send(_ context.Context, _ string, to []string, _ []byte) error {
	r.to = append(r.to, to...)
	return nil
}

// workspaces creates a workspace and its sandbox and returns both ids.
func workspaces(t *testing.T, db *database.DB) (real, sandbox string) {
	t.Helper()
	ctx := context.Background()
	err := db.Privileged(ctx, database.PrivilegeMigrate, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO workspaces(slug,name) VALUES('gate-co','Gate Co') RETURNING id::text`).Scan(&real); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO workspaces(slug,name,sandbox_of) VALUES('gate-co-sandbox','Gate Co',$1) RETURNING id::text`, real).Scan(&sandbox)
	})
	if err != nil {
		t.Fatal(err)
	}
	return real, sandbox
}

// newGate is a gate over a database of its own, on a pool of at most connections.
func newGate(t *testing.T, connections int32) (mailgate.Gate, *relay) {
	t.Helper()
	pool := databasetest.PoolWith(t, func(config *pgxpool.Config) { config.MaxConns = connections })
	sent := &relay{}
	return mailgate.Gate{DB: database.New(pool), SMTP: sent}, sent
}

// A sandbox sends no mail, and says nothing went wrong, so a queue does not try it again; a real
// workspace's mail and the operator's own go out.
func TestGateSendsForAWorkspaceAndNeverForItsSandbox(t *testing.T) {
	gate, sent := newGate(t, 4)
	real, sandbox := workspaces(t, gate.DB)
	ctx := context.Background()
	for _, id := range []string{real, sandbox, mailgate.Platform} {
		if err := gate.Send(ctx, id, "noreply@desk.example", []string{id}, []byte("x")); err != nil {
			t.Fatalf("send for %s: %v", id, err)
		}
	}
	if len(sent.to) != 2 || sent.to[0] != real || sent.to[1] != mailgate.Platform {
		t.Fatalf("relay got %q, want the workspace's and the operator's mail only", sent.to)
	}
}

// When the workspace cannot be read, nothing is sent: a mail that may belong to a sandbox never goes.
func TestGateSendsNothingWhenTheWorkspaceCannotBeRead(t *testing.T) {
	gate, sent := newGate(t, 4)
	for _, id := range []string{"00000000-0000-0000-0000-000000000001", "", "not-a-workspace"} {
		if err := gate.Send(context.Background(), id, "noreply@desk.example", []string{"a@example.com"}, []byte("x")); err == nil {
			t.Errorf("send for %q succeeded, want an error", id)
		}
	}
	if len(sent.to) != 0 {
		t.Fatalf("relay got %q, want nothing", sent.to)
	}
}

// A caller holding a transaction passes it on: taking a second connection would wait for itself when
// the pool is used up.
func TestSendInUsesTheCallersConnection(t *testing.T) {
	gate, sent := newGate(t, 1)
	real, sandbox := workspaces(t, gate.DB)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := gate.DB.Privileged(ctx, database.PrivilegeRetention, func(tx pgx.Tx) error {
		if err := gate.SendIn(ctx, tx, real, "noreply@desk.example", []string{"real"}, []byte("x")); err != nil {
			return err
		}
		return gate.SendIn(ctx, tx, sandbox, "noreply@desk.example", []string{"sandbox"}, []byte("x"))
	})
	if err != nil || len(sent.to) != 1 || sent.to[0] != "real" {
		t.Fatalf("err=%v relay=%q, want only the real workspace's mail", err, sent.to)
	}
}
