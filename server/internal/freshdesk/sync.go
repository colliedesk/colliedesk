package freshdesk

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// importSync is one ModeSync pass: the agents (for authors and assignees), the tickets updated since
// Options.Since oldest first, then the account's tickets that failed before (so a ticket is never left
// behind once the watermark passed it). It stops after SyncMaxTickets changed tickets or
// SyncMaxDuration; ListedUpTo is then the updated_at of the last listed ticket it went through, so
// the next pass goes on from there. Nothing account-wide is listed: a contact's company and a
// ticket's time entries are read by id, so an idle pass costs about two requests.
func (r *run) importSync(ctx context.Context) error {
	r.companiesByID, r.companyRead = true, map[int64]bool{}
	// The account's time entries are not listed: each changed ticket asks for its own.
	r.timeEntriesTried = true
	for _, step := range []struct {
		name string
		run  func(context.Context) error
	}{{"loading agents", r.loadAgents}, {"reading imported fields", r.loadTicketFields}, {"reading imported groups", r.loadTicketGroups}, {"listing tickets", r.listTickets}} {
		r.progress.phase(step.name)
		if err := step.run(ctx); err != nil {
			return err
		}
		if err := r.client.fatalErr(); err != nil {
			return err
		}
	}
	listed := len(r.refs)
	failed, err := r.failedTickets(ctx)
	if err != nil {
		return err
	}
	r.refs = append(r.refs, failed...)
	if err := r.guardSliceStorage(ctx); err != nil {
		return err
	}
	r.progress.phase("importing tickets")
	deadline := time.Now().Add(r.opts.SyncMaxDuration)
	done := 0
	var lastListed *time.Time
	for index, ref := range r.refs {
		if r.changed >= r.opts.SyncMaxTickets || time.Now().After(deadline) {
			r.more = true
			break
		}
		if err := r.importTicket(ctx, ref); err != nil {
			return err
		}
		done = index + 1
		if index < listed {
			at := ref.updatedAt
			lastListed = &at
		}
		r.progress.tick("importing tickets", done, len(r.refs))
	}
	if r.more {
		// What the pass did not reach is not part of its report: the next pass lists it again.
		r.refs, r.listedUpTo = r.refs[:done], lastListed
	}
	if err := r.flushGroups(ctx); err != nil {
		return err
	}
	if err := r.flushFields(ctx); err != nil {
		return err
	}
	return r.flushStats(ctx)
}

// failedTickets are the account's tickets whose last import failed, oldest failure first, that the
// list of this pass did not return: each pass tries them again.
func (r *run) failedTickets(ctx context.Context) ([]ticketRef, error) {
	seen := map[int64]bool{}
	for _, ref := range r.refs {
		seen[ref.id] = true
	}
	var out []ticketRef
	err := r.db.InWorkspace(ctx, r.workspaceID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT source_id, COALESCE((meta->>'archived')::boolean, false) FROM import_items
			WHERE workspace_id=$1 AND source=$2 AND entity='ticket' AND status='failed' ORDER BY updated_at, source_id LIMIT $3`,
			r.workspaceID, r.ledger.source, syncFailedRetries)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var key string
			var archived bool
			if err := rows.Scan(&key, &archived); err != nil {
				return err
			}
			id, err := strconv.ParseInt(key, 10, 64)
			if err != nil || seen[id] {
				continue
			}
			out = append(out, ticketRef{id: id, archived: archived})
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("list failed tickets: %w", err)
	}
	return out, nil
}

// companyName returns the name of a Freshdesk company: from the account's list when the run read it,
// else (ModeSync) read by id once per run. An unreadable company is left out, as an unlisted one is.
func (r *run) companyName(ctx context.Context, id int64) (string, bool) {
	if name, ok := r.companies[id]; ok || !r.companiesByID || r.companyRead[id] {
		return name, ok
	}
	r.companyRead[id] = true
	var company fdCompany
	if _, err := r.client.getJSON(ctx, r.endpoint("/api/v2/companies/"+strconv.FormatInt(id, 10), nil), &company); err != nil {
		if !errors.Is(err, errNotFound) && ctx.Err() == nil {
			r.warn("company_unreadable", "Freshdesk did not answer for the company of a new contact; the contact was imported without it.", strconv.FormatInt(id, 10))
		}
		return "", false
	}
	r.companies[id] = company.Name
	r.usedCompanies[id] = true
	return company.Name, true
}
