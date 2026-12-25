package freshdesk

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
)

func (r *run) importTickets(ctx context.Context) error {
	for index, ref := range r.refs {
		if err := r.importTicket(ctx, ref); err != nil {
			return err
		}
		r.progress.tick("importing tickets", index+1, len(r.refs))
	}
	if err := r.flushGroups(ctx); err != nil {
		return err
	}
	if err := r.flushFields(ctx); err != nil {
		return err
	}
	return r.flushStats(ctx)
}

// importTicket brings one ticket over with its messages, attachments and time
// entries. Every child is idempotent by Freshdesk id, so an interrupted ticket
// resumes where it stopped. Only cancellation and ledger errors are returned.
func (r *run) importTicket(ctx context.Context, ref ticketRef) error {
	key := strconv.FormatInt(ref.id, 10)
	entry, found, err := r.ledger.get(ctx, entityTicket, key)
	if err != nil {
		return err
	}
	if found && entry.Status == ledgerDone && entry.SourceUpdatedAt != nil && !ref.updatedAt.After(*entry.SourceUpdatedAt) {
		if ref.stats != nil && entry.TargetID != nil {
			if err := r.fillStats(ctx, *entry.TargetID, ref.stats, ref.status); err != nil {
				return err
			}
		}
		if entry.TargetID != nil {
			return r.fillSkipped(ctx, ref, *entry.TargetID, entry.Meta)
		}
		return nil
	}
	r.changed++
	ticket, err := r.fetchTicket(ctx, ref)
	if errors.Is(err, errNotFound) {
		r.deleted = append(r.deleted, key)
		return r.ledger.mark(ctx, nil, ledgerMark{entity: entityTicket, sourceID: key, status: ledgerSkipped, errText: skipDeleted})
	}
	if err != nil {
		return r.ticketFailed(ctx, key, fmt.Errorf("read ticket: %w", err))
	}
	conversations, err := r.fetchConversations(ctx, ref)
	if err != nil {
		return r.ticketFailed(ctx, key, fmt.Errorf("read conversations: %w", err))
	}
	var entries []fdTimeEntry
	if ref.archived {
		r.warn("archived_time_entries_unavailable", "Freshdesk documents no time entry endpoint for archived tickets; check them in Freshdesk before closing the account.", key)
	} else if entries, err = r.ticketTimeEntries(ctx, ref.id); err != nil {
		return r.ticketFailed(ctx, key, fmt.Errorf("read time entries: %w", err))
	}
	contactID, err := r.requesterContact(ctx, ticket.RequesterID)
	if err != nil {
		return r.ticketFailed(ctx, key, fmt.Errorf("import requester %d: %w", ticket.RequesterID, err))
	}
	var existing *string
	if found {
		existing = entry.TargetID
	}
	ticket.Stats = ref.stats
	conversationID, fields, err := r.writeConversation(ctx, ticket, r.ticketMailboxes(ctx, ticket, conversations), contactID, existing, ref.archived)
	if err != nil {
		return r.ticketFailed(ctx, key, err)
	}
	if ticket.CustomFields == nil {
		// A read without custom fields says nothing about them.
		fields = entry.Meta.Fields
	}

	meta := ticketMeta{Archived: ref.archived, Messages: 1 + len(conversations), TimeEntries: len(entries), Fields: fields, Group: groupKey(ticket.GroupID)}
	refresh := r.refresher(ref)
	failed := r.importMessage(ctx, key, conversationID, entityDescription, key, r.descriptionMessage(ticket), ticket.Attachments, refresh)
	countFiles(&meta, ticket.Attachments)
	meta.InlineImages += len(r.inlineImages(ticket.Description))
	for _, conversation := range conversations {
		id := strconv.FormatInt(conversation.ID, 10)
		failed += r.importMessage(ctx, key, conversationID, entityMessage, id, r.conversationMessage(conversation), conversation.Attachments, refresh)
		countFiles(&meta, conversation.Attachments)
		meta.InlineImages += len(r.inlineImages(conversation.Body))
	}
	for _, timeEntry := range entries {
		failed += r.importTimeEntry(ctx, key, conversationID, timeEntry)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.internalErr != nil {
		return r.internalErr
	}
	status, errText := ledgerDone, ""
	if failed > 0 {
		status, errText = ledgerFailed, fmt.Sprintf("%d item(s) of this ticket failed; see their entries", failed)
	}
	updated := ticket.UpdatedAt.UTC()
	return r.ledger.mark(ctx, nil, ledgerMark{entity: entityTicket, sourceID: key, targetID: &conversationID,
		status: status, errText: errText, sourceUpdatedAt: &updated, meta: &meta})
}

// fillSkipped brings what a ticket the run skips is missing because it was imported before custom
// fields or groups were: both share one read of a ticket the list did not give.
func (r *run) fillSkipped(ctx context.Context, ref ticketRef, conversationID string, meta ticketMeta) error {
	read := sync.OnceValues(func() (fdTicket, error) { return r.fetchTicket(ctx, ref) })
	if r.hasTicketFields() {
		switch {
		case meta.Fields == nil:
			if err := r.fillTicketFields(ctx, ref, conversationID, read); err != nil {
				return err
			}
		// Not on a sync pass: a name still without a field would list the fields on every idle one.
		case r.opts.Mode != ModeSync:
			if err := r.placeKeptFields(ctx, ref.id, conversationID); err != nil {
				return err
			}
		}
	}
	switch {
	case !r.hasGroups():
	case meta.Group == nil:
		return r.fillTicketGroup(ctx, ref, conversationID, read)
	case *meta.Group != "" && r.opts.Mode != ModeSync:
		return r.placeKnownGroup(ctx, ref.id, conversationID, *meta.Group)
	}
	return nil
}

func groupKey(sourceID *int64) *string {
	key := ""
	if sourceID != nil {
		key = strconv.FormatInt(*sourceID, 10)
	}
	return &key
}

func (r *run) ticketFailed(ctx context.Context, key string, cause error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := r.client.fatalErr(); err != nil {
		return err
	}
	r.itemFailed(ctx, entityTicket, key, "", cause)
	return r.internalErr
}

func (r *run) fetchTicket(ctx context.Context, ref ticketRef) (fdTicket, error) {
	path := "/api/v2/tickets/" + strconv.FormatInt(ref.id, 10)
	if ref.archived {
		path = "/api/v2/tickets/archived/" + strconv.FormatInt(ref.id, 10)
	}
	var ticket fdTicket
	_, err := r.client.getJSON(ctx, r.endpoint(path, nil), &ticket)
	return ticket, err
}

func (r *run) fetchConversations(ctx context.Context, ref ticketRef) ([]fdConversation, error) {
	path := "/api/v2/tickets/" + strconv.FormatInt(ref.id, 10) + "/conversations"
	if ref.archived {
		path = "/api/v2/tickets/archived/" + strconv.FormatInt(ref.id, 10) + "/conversations"
	}
	var items []fdConversation
	err := listAll(ctx, r.client, r.endpoint(path, pageQuery()), func(c fdConversation) error {
		items = append(items, c)
		return nil
	})
	return items, err
}

// refresher re-reads a ticket to get a fresh pre-signed URL for an attachment
// whose URL expired before it could be downloaded.
func (r *run) refresher(ref ticketRef) func(context.Context, int64) (fdAttachment, error) {
	return func(ctx context.Context, attachmentID int64) (fdAttachment, error) {
		ticket, err := r.fetchTicket(ctx, ref)
		if err != nil {
			return fdAttachment{}, err
		}
		for _, file := range ticket.Attachments {
			if file.ID == attachmentID {
				return file, nil
			}
		}
		conversations, err := r.fetchConversations(ctx, ref)
		if err != nil {
			return fdAttachment{}, err
		}
		for _, conversation := range conversations {
			for _, file := range conversation.Attachments {
				if file.ID == attachmentID {
					return file, nil
				}
			}
		}
		return fdAttachment{}, fmt.Errorf("attachment %d no longer listed on the ticket: %w", attachmentID, errNotFound)
	}
}

func countFiles(meta *ticketMeta, files []fdAttachment) {
	for _, file := range files {
		meta.Attachments++
		meta.AttachmentBytes += file.reportedSize()
	}
}

func subjectOrDefault(subject string) string {
	if strings.TrimSpace(subject) == "" {
		return "(no subject)"
	}
	return subject
}

// outboundTicket is Freshdesk's source of a ticket the team started by email: its recipients are customers.
const outboundTicket = 10

// ticketMailboxes are the addresses the ticket was sent to at Freshdesk, most trusted first: its email
// configuration, the support address a reply left from, then its recipients (not for a ticket the team
// started, whose recipients are customers). Replies leave from the email channel of the first one the
// workspace has.
func (r *run) ticketMailboxes(ctx context.Context, ticket fdTicket, conversations []fdConversation) []string {
	var mailboxes []string
	add := func(address string) {
		address = strings.ToLower(strings.TrimSpace(address))
		if address != "" && !slices.Contains(mailboxes, address) {
			mailboxes = append(mailboxes, address)
		}
	}
	if ticket.EmailConfigID != nil {
		for _, address := range r.emailConfig(ctx, *ticket.EmailConfigID) {
			add(address)
		}
	}
	for _, conversation := range conversations {
		if !conversation.Incoming && !conversation.Private && conversation.SupportEmail != nil {
			add(*conversation.SupportEmail)
			break
		}
	}
	if ticket.Source != outboundTicket {
		for _, address := range ticket.ToEmails {
			add(address)
		}
	}
	return mailboxes
}

// emailConfig returns the addresses of one of the account's mailboxes, reading them all on first use.
// An account that refuses them imports on without: the report says so, the import does not fail.
func (r *run) emailConfig(ctx context.Context, id int64) []string {
	if r.emailConfigs == nil {
		r.emailConfigs = map[int64][]string{}
		if err := listAll(ctx, r.client, r.endpoint("/api/v2/email_configs", pageQuery()), func(config fdEmailConfig) error {
			r.emailConfigs[config.ID] = []string{config.ReplyEmail, config.ToEmail}
			return nil
		}); err != nil {
			r.warn("email_configs_unavailable", "Freshdesk did not list its email mailboxes ("+err.Error()+"); replies of imported tickets leave from the mailbox their other addresses name, or the default one.", "")
		}
	}
	return r.emailConfigs[id]
}
