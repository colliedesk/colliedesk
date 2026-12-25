package sandbox_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/sandbox"
	"github.com/jackc/pgx/v5/pgxpool"
)

func pooled(t *testing.T, connections int32) *database.DB {
	t.Helper()
	return database.New(databasetest.PoolWith(t, func(config *pgxpool.Config) { config.MaxConns = connections }))
}

// A fill holds no connection while it works: one is all it needs.
func TestFillingAndResettingFromAPoolOfOneFinishes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db := pooled(t, 1)
	admin, ref := addSandbox(t, db, "Acme", "admin@acme.test")
	service := &sandbox.Service{DB: db}

	if err := service.Seed(ctx, ref.ID, admin.Agent.Email); err != nil {
		t.Fatal(err)
	}
	if err := service.Reset(ctx, ref.ID, admin.Agent.Email); err != nil {
		t.Fatal(err)
	}
}

// Fills that start together never hold the whole pool while each waits for one more connection.
func TestAsManySandboxesAsTheServersPoolFilledAtOnceFinish(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	db := pooled(t, 20)
	var admins []auth.Principal
	var refs []auth.WorkspaceRef
	for i := range 20 {
		admin, ref := addSandbox(t, db, fmt.Sprintf("Desk %d", i), fmt.Sprintf("admin@%d.test", i))
		admins, refs = append(admins, admin), append(refs, ref)
	}
	service := &sandbox.Service{DB: db}

	var wait sync.WaitGroup
	for i := range refs {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if err := service.Seed(ctx, refs[i].ID, admins[i].Agent.Email); err != nil {
				t.Error(err)
			}
		}()
	}
	wait.Wait()
}

// The server's handlers fill on a context that never ends: the fill ends by itself.
func TestAFillThatGetsNoConnectionGivesUp(t *testing.T) {
	pool := databasetest.PoolWith(t, func(config *pgxpool.Config) { config.MaxConns = 1 })
	db := database.New(pool)
	admin, ref := addSandbox(t, db, "Acme", "admin@acme.test")
	held, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	service := &sandbox.Service{DB: db, Timeout: time.Second}
	done := make(chan error, 1)

	go func() { done <- service.Seed(context.Background(), ref.ID, admin.Agent.Email) }()

	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("seed = %v, want the deadline", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the fill never gave up")
	}
}

// One fill at a time per sandbox, across processes; a claim left by a process that died ends by itself.
func TestASandboxBeingFilledIsBusy(t *testing.T) {
	ctx := context.Background()
	db, admin, ref := newSandbox(t)
	service := &sandbox.Service{DB: db}
	run(t, db, ref.ID, `UPDATE workspaces SET sandbox_filling_until=now()+interval '1 minute' WHERE id=$1`, ref.ID)

	if err := service.Seed(ctx, ref.ID, admin.Agent.Email); !errors.Is(err, sandbox.ErrBusy) {
		t.Fatalf("seed while claimed = %v, want ErrBusy", err)
	}
	if err := service.Reset(ctx, ref.ID, admin.Agent.Email); !errors.Is(err, sandbox.ErrBusy) {
		t.Fatalf("reset while claimed = %v, want ErrBusy", err)
	}
	run(t, db, ref.ID, `UPDATE workspaces SET sandbox_filling_until=now()-interval '1 second' WHERE id=$1`, ref.ID)
	if err := service.Seed(ctx, ref.ID, admin.Agent.Email); err != nil {
		t.Fatal(err)
	}
	if !value[bool](t, db, ref.ID, `SELECT sandbox_filling_until IS NULL FROM workspaces WHERE id=$1`, ref.ID) {
		t.Error("the claim was not released")
	}
}
