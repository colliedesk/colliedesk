package database

import (
	"context"
	"os"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type statementCount struct{ n atomic.Int64 }

func (c *statementCount) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.n.Add(1)
	return ctx
}

func (c *statementCount) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Every server start and almost every API test migrates a database that is already current. One
// statement per migration made that 226 round trips and growing.
func TestMigrateReadsTheLedgerOnceWhenNothingIsPending(t *testing.T) {
	ctx := context.Background()
	migrated := testPool(t)
	if err := Migrate(ctx, migrated); err != nil {
		t.Fatal(err)
	}
	config, err := pgxpool.ParseConfig(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = migrated.Config().ConnConfig.RuntimeParams["search_path"]
	count := &statementCount{}
	config.ConnConfig.Tracer = count
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if got := count.n.Load(); got > 3 {
		t.Fatalf("Migrate on a current database ran %d statements, want at most 3", got)
	}
}
