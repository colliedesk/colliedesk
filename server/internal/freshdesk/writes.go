package freshdesk

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// writeConversation creates (or, for a ticket changed since the last run,
// updates) the Colliedesk conversation with Freshdesk's own timestamps, and puts its custom fields in.
// It returns the conversation and the fields that took a value (ticketMeta.Fields).
func (r *run) writeConversation(ctx context.Context, ticket fdTicket, mailboxes []string, contactID string, existing *string, archived bool) (string, *[]string, error) {
	key := strconv.FormatInt(ticket.ID, 10)
	status, ok := mapStatus(ticket.Status)
	if !ok {
		r.warn("custom_status_mapped", "Ticket has a custom Freshdesk status; it was imported as pending.", key)
	}
	priority, ok := mapPriority(ticket.Priority)
	if !ok {
		r.warn("unknown_priority_mapped", "Ticket has an unknown Freshdesk priority; it was imported as normal.", key)
	}
	var assignee *string
	// keepAssignee leaves the assignee of an existing conversation alone: a deactivated agent keeps
	// the resolved and closed work they did, and an import must not erase that.
	keepAssignee := false
	if ticket.ResponderID != nil {
		if id, matched := r.agentTargets[*ticket.ResponderID]; matched {
			if r.deactivatedAgents[*ticket.ResponderID] {
				keepAssignee = true
				r.warn("assignee_deactivated", "Ticket's Freshdesk responder is a deactivated Colliedesk agent, so the conversation was not assigned to them. Reactivate the agent and re-run to assign it.", key)
			} else {
				assignee = &id
			}
		}
	}
	// The fields and options a value needs are made before the ticket's own transaction.
	var placed placement
	if ticket.CustomFields != nil {
		var err error
		if placed, err = r.placeFields(ctx, ticket.CustomFields); err != nil {
			return "", nil, err
		}
	}
	current := ""
	if existing != nil {
		current = *existing
	}
	group, err := r.resolveGroup(ctx, ticket.GroupID, current)
	if err != nil {
		return "", nil, err
	}
	origin := ticketOrigin(ticket, mailboxes)
	origin.CustomFields = placed.kept
	tx, err := r.begin(ctx)
	if err != nil {
		return "", nil, fmt.Errorf("begin conversation import: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var id string
	if existing != nil {
		err = tx.QueryRow(ctx, `UPDATE conversations SET subject=$3,status=$4,priority=$5,
			assigned_at=CASE WHEN NOT $9 AND assignee_id IS DISTINCT FROM $6::uuid THEN NULL ELSE assigned_at END,
			assigned_by_agent_id=CASE WHEN NOT $9 AND assignee_id IS DISTINCT FROM $6::uuid THEN NULL ELSE assigned_by_agent_id END,
			assignee_id=CASE WHEN $9 THEN assignee_id ELSE $6::uuid END,updated_at=$7,
			origin=CASE WHEN origin ? 'stats' AND ($10 OR NOT $8::jsonb ? 'stats') THEN $8::jsonb || jsonb_build_object('stats',origin->'stats') ELSE $8::jsonb END
				|| CASE WHEN $11 AND origin ? 'custom_fields' THEN jsonb_build_object('custom_fields',origin->'custom_fields') ELSE '{}'::jsonb END
			WHERE workspace_id=$1 AND id=$2 RETURNING id::text`, r.workspaceID, *existing,
			subjectOrDefault(ticket.Subject), status, priority, assignee, ticket.UpdatedAt.UTC(), origin, keepAssignee, r.statsFrozen, ticket.CustomFields == nil).Scan(&id)
	}
	if existing == nil || errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `INSERT INTO conversations(workspace_id,contact_id,subject,status,priority,assignee_id,created_at,updated_at,origin,channel)
			SELECT $1,c.id,$3,$4,$5,$6,$7,$8,$9,$10 FROM contacts c WHERE c.workspace_id=$1 AND c.id=$2 RETURNING id::text`,
			r.workspaceID, contactID, subjectOrDefault(ticket.Subject), status, priority, assignee,
			ticket.CreatedAt.UTC(), ticket.UpdatedAt.UTC(), origin, domain.ChannelImported).Scan(&id)
		if err == nil {
			err = r.ledger.mark(ctx, tx, ledgerMark{entity: entityTicket, sourceID: key, targetID: &id, status: ledgerFailed,
				errText: "incomplete: the import stopped before this ticket finished", meta: &ticketMeta{Archived: archived}})
		}
	}
	if err != nil {
		return "", nil, fmt.Errorf("write conversation: %w", err)
	}
	if err := r.writeGroup(ctx, tx, id, group); err != nil {
		return "", nil, err
	}
	if err := r.writeFieldValues(ctx, tx, id, placed.values); err != nil {
		return "", nil, err
	}
	for _, name := range ticket.Tags {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		if err := r.tagConversation(ctx, tx, id, name); err != nil {
			return "", nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return "", nil, fmt.Errorf("commit conversation import: %w", err)
	}
	return id, placed.names, nil
}

// importMessage writes one timeline message and its attachments; it returns
// the number of items that failed (already recorded in the ledger).
func (r *run) importMessage(ctx context.Context, ticketKey, conversationID, entity, sourceID string, message newMessage, files []fdAttachment, refresh func(context.Context, int64) (fdAttachment, error)) int {
	messageID, ok, err := r.ledger.done(ctx, entity, sourceID)
	if err == nil && !ok {
		messageID, err = r.insertMessage(ctx, ticketKey, conversationID, entity, sourceID, message)
	}
	if err != nil {
		r.itemFailed(ctx, entity, sourceID, ticketKey, err)
		return 1 + len(files)
	}
	failed := 0
	for _, file := range files {
		if err := r.importAttachment(ctx, ticketKey, messageID, file, refresh); err != nil {
			if errors.Is(err, errDiskFull) {
				// Every later download would fail too: stop the run.
				if r.internalErr == nil {
					r.internalErr = err
				}
				return failed + 1
			}
			r.itemFailed(ctx, entityAttachment, strconv.FormatInt(file.ID, 10), ticketKey, err)
			failed++
		}
	}
	return failed + r.importInlineImages(ctx, ticketKey, messageID, entity, sourceID, message.html)
}

func (r *run) insertMessage(ctx context.Context, ticketKey, conversationID, entity, sourceID string, m newMessage) (string, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin message import: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO messages(workspace_id,conversation_id,author_agent_id,author_name,kind,body,body_html,origin,created_at)
		SELECT $1,c.id,$3,$4,$5,$6,$7,$8,$9 FROM conversations c WHERE c.workspace_id=$1 AND c.id=$2 RETURNING id::text`,
		r.workspaceID, conversationID, m.authorAgentID, m.authorName, m.kind, m.body, m.html, m.origin, m.createdAt).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("write message: %w", err)
	}
	if err := r.ledger.mark(ctx, tx, ledgerMark{entity: entity, sourceID: sourceID, parentID: ticketKey, targetID: &id, status: ledgerDone}); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit message import: %w", err)
	}
	return id, nil
}

func (r *run) importTimeEntry(ctx context.Context, ticketKey, conversationID string, entry fdTimeEntry) int {
	key := strconv.FormatInt(entry.ID, 10)
	if err := r.writeTimeEntry(ctx, ticketKey, conversationID, key, entry); err != nil {
		r.itemFailed(ctx, entityTimeEntry, key, ticketKey, err)
		return 1
	}
	return 0
}

func (r *run) writeTimeEntry(ctx context.Context, ticketKey, conversationID, key string, entry fdTimeEntry) error {
	if _, ok, err := r.ledger.done(ctx, entityTimeEntry, key); err != nil || ok {
		return err
	}
	minutes, err := parseTimeSpent(entry.TimeSpent)
	if err != nil {
		return err
	}
	var agentID *string
	agentName := ""
	if entry.AgentID != nil {
		agentID, agentName = r.author(*entry.AgentID)
	}
	executed := entry.CreatedAt.UTC()
	if entry.ExecutedAt != nil {
		executed = entry.ExecutedAt.UTC()
	}
	tx, err := r.begin(ctx)
	if err != nil {
		return fmt.Errorf("begin time entry import: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO time_entries(workspace_id,conversation_id,agent_id,agent_name,minutes,note,billable,executed_at,created_at)
		SELECT $1,c.id,$3,$4,$5,$6,$7,$8,$9 FROM conversations c WHERE c.workspace_id=$1 AND c.id=$2 RETURNING id::text`,
		r.workspaceID, conversationID, agentID, agentName, minutes, entry.Note, entry.Billable, executed, orNow(entry.CreatedAt)).Scan(&id)
	if err != nil {
		return fmt.Errorf("write time entry: %w", err)
	}
	if err := r.ledger.mark(ctx, tx, ledgerMark{entity: entityTimeEntry, sourceID: key, parentID: ticketKey, targetID: &id, status: ledgerDone}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit time entry import: %w", err)
	}
	return nil
}

// tagConversation adds a tag by name, creating it when needed; a tag the
// import created is recorded so an undo can remove it again.
func (r *run) tagConversation(ctx context.Context, tx pgx.Tx, conversationID, name string) error {
	var tagID string
	var inserted bool
	err := tx.QueryRow(ctx, `INSERT INTO tags(workspace_id,name) VALUES($1,$2)
		ON CONFLICT (workspace_id,name) DO UPDATE SET name=EXCLUDED.name RETURNING id::text,(xmax=0)`, r.workspaceID, name).Scan(&tagID, &inserted)
	if err != nil {
		return fmt.Errorf("tag conversation: %w", err)
	}
	if inserted {
		if err := r.ledger.mark(ctx, tx, ledgerMark{entity: entityTag, sourceID: name, targetID: &tagID, status: ledgerDone, meta: &ticketMeta{Created: true}}); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO conversation_tags(workspace_id,conversation_id,tag_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`,
		r.workspaceID, conversationID, tagID); err != nil {
		return fmt.Errorf("tag conversation: %w", err)
	}
	return nil
}
