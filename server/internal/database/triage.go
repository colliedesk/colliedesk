package database

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// LatestMigration names the newest migration of this binary that the database has applied, "" for none,
// and counts the applied migrations this binary does not know: a database a newer release migrated.
// Only names the binary carries are returned.
func (d *DB) LatestMigration(ctx context.Context) (latest string, unknown int, err error) {
	names, err := upMigrationNames()
	if err != nil {
		return "", 0, err
	}
	var ledger bool
	if err := d.pool.QueryRow(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&ledger); err != nil {
		return "", 0, fmt.Errorf("find the migration ledger: %w", err)
	}
	if !ledger {
		return "", 0, nil
	}
	err = d.pool.QueryRow(ctx, `SELECT coalesce(max(name) FILTER (WHERE name = ANY($1::text[])), ''),
		count(*) FILTER (WHERE NOT name = ANY($1::text[])) FROM schema_migrations`, names).Scan(&latest, &unknown)
	if err != nil {
		return "", 0, fmt.Errorf("read the migration ledger: %w", err)
	}
	return latest, unknown, nil
}

// MailQueue counts the mail of one direction over every workspace.
type MailQueue struct {
	Waiting, Failed int
	Oldest          time.Duration // age of the oldest mail still waiting; 0 when none waits
}

// MailQueues counts the replies to send and the received mail to work through, for collie triage.
func (d *DB) MailQueues(ctx context.Context) (outgoing, incoming MailQueue, err error) {
	read := func(tx pgx.Tx, queue *MailQueue, query string) error {
		var seconds float64
		if err := tx.QueryRow(ctx, query).Scan(&queue.Waiting, &queue.Failed, &seconds); err != nil {
			return err
		}
		queue.Oldest = time.Duration(seconds) * time.Second
		return nil
	}
	err = d.Privileged(ctx, PrivilegeTriage, func(tx pgx.Tx) error {
		if err := read(tx, &outgoing, `SELECT count(*) FILTER (WHERE status = 'queued'), count(*) FILTER (WHERE status = 'failed'),
			coalesce(extract(epoch FROM now() - min(created_at) FILTER (WHERE status = 'queued')), 0)::float8
			FROM channel_outbox WHERE channel_type = 'email' AND status IN ('queued', 'failed')`); err != nil {
			return err
		}
		return read(tx, &incoming, `SELECT count(*) FILTER (WHERE e.state IN ('received', 'pending')),
			count(*) FILTER (WHERE e.state = 'failed'),
			coalesce(extract(epoch FROM now() - min(e.received_at) FILTER (WHERE e.state IN ('received', 'pending'))), 0)::float8
			FROM channel_inbound_events e JOIN channels c ON c.workspace_id = e.workspace_id AND c.id = e.channel_id
			WHERE c.type = 'email' AND e.state IN ('received', 'pending', 'failed')`)
	})
	if err != nil {
		return MailQueue{}, MailQueue{}, fmt.Errorf("count the mail queues: %w", err)
	}
	return outgoing, incoming, nil
}
