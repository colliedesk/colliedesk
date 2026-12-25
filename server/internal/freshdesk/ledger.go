package freshdesk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Ledger entities. A ledger row maps one Freshdesk id to one Colliedesk row
// and makes the import idempotent: a re-run skips every row marked done.
const (
	entityContact     = "contact"
	entityTicket      = "ticket"
	entityDescription = "description"
	entityMessage     = "conversation"
	entityAttachment  = "attachment"
	// entityInlineImage is an image in message HTML that Freshdesk hosts, stored as an attachment row.
	entityInlineImage = "inline_image"
	entityTimeEntry   = "time_entry"
	entityTag         = "tag"
	// entityTicketField maps a Freshdesk custom field (its name) to a conversation field.
	entityTicketField = "ticket_field"
	// entityTicketGroup maps a Freshdesk group to a team group.
	entityTicketGroup = "ticket_group"
	entitySavedReply  = "saved_reply"
	// entityCannedFolder marks a canned response folder that could not be read; a later run that reads it clears the mark.
	entityCannedFolder = "saved_reply_folder"

	ledgerDone    = "done"
	ledgerFailed  = "failed"
	ledgerSkipped = "skipped"
)

// Reasons stored in the error column of skipped tickets.
const (
	skipDeleted = "deleted_at_source"
	skipTrashed = "trashed"
	skipSpam    = "spam"
	skipAbsent  = "absent"
)

type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// ticketMeta records what Freshdesk held for a ticket when it was imported,
// so a re-run that skips the ticket can still report source counts.
type ticketMeta struct {
	// Created marks contacts and tags the import created (undo removes only those).
	Created  bool `json:"created,omitempty"`
	Archived bool `json:"archived"`
	// ArchiveChecked marks an absent verdict reached with a working archive
	// endpoint; only such a verdict is trusted by later runs.
	ArchiveChecked  bool  `json:"archive_checked,omitempty"`
	Messages        int   `json:"messages"`
	Attachments     int   `json:"attachments"`
	AttachmentBytes int64 `json:"attachment_bytes"`
	TimeEntries     int   `json:"time_entries"`
	// InlineImages counts the distinct Freshdesk-hosted images in the ticket's message HTML.
	InlineImages int `json:"inline_images,omitempty"`
	// Previous is the help center's primary language before the import made the source's its own
	// (entity kb_primary_language); undo gives it back.
	Previous string `json:"previous,omitempty"`
	// HelpCenters are the help centers the import showed a top-level collection on; a rerun adds each
	// one once, so a help center the team took the collection off stays that way.
	HelpCenters []string `json:"help_centers,omitempty"`
	// OffPrimary is the primary help center a run took a category's collection off, as Freshdesk showed
	// the category only on other portals; undo, or Freshdesk showing it on the primary portal again,
	// puts it back (placeOnPrimary, undoKBOffPrimary).
	OffPrimary string `json:"off_primary,omitempty"`
	// Fields are a ticket's custom fields with a value at Freshdesk that went to a conversation field;
	// nil: not read yet (imported before fields, or their list was refused).
	Fields *[]string `json:"fields,omitempty"`
	// FieldType, FieldLabel and FieldGroup are a ticket field's at Freshdesk (entity ticket_field).
	FieldType  string `json:"field_type,omitempty"`
	FieldLabel string `json:"field_label,omitempty"`
	FieldGroup string `json:"field_group,omitempty"`
	// Choices are the options a ticket field's Freshdesk choices went to, by choice: a later run keeps
	// to them, whatever the team renamed an option to.
	Choices map[string]string `json:"choices,omitempty"`
	// How a ticket field's name went, for the report of a later run: the suffixed name it was given,
	// that it is a field the team already had, or that it was cut to the length a name takes.
	Renamed   string `json:"renamed,omitempty"`
	Reused    bool   `json:"reused,omitempty"`
	Shortened bool   `json:"shortened,omitempty"`
	// Group is a ticket's Freshdesk group ("" none); nil: not read yet (imported before groups were).
	Group *string `json:"group,omitempty"`
	// GroupName is a group's name at Freshdesk (entity ticket_group).
	GroupName string `json:"group_name,omitempty"`
}

type ledgerEntry struct {
	Status          string
	TargetID        *string
	Error           string
	SourceUpdatedAt *time.Time
	Meta            ticketMeta
}

type ledger struct {
	db          *database.DB
	workspaceID string
	source      string
}

func (l ledger) get(ctx context.Context, entity, sourceID string) (ledgerEntry, bool, error) {
	var entry ledgerEntry
	var meta []byte
	err := l.db.InWorkspace(ctx, l.workspaceID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT status,target_id::text,error,source_updated_at,meta FROM import_items
			WHERE workspace_id=$1 AND source=$2 AND entity=$3 AND source_id=$4`, l.workspaceID, l.source, entity, sourceID).
			Scan(&entry.Status, &entry.TargetID, &entry.Error, &entry.SourceUpdatedAt, &meta)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ledgerEntry{}, false, nil
	}
	if err != nil {
		return ledgerEntry{}, false, fmt.Errorf("read import ledger: %w", err)
	}
	if err := json.Unmarshal(meta, &entry.Meta); err != nil {
		return ledgerEntry{}, false, fmt.Errorf("read import ledger meta: %w", err)
	}
	return entry, true, nil
}

func (l ledger) done(ctx context.Context, entity, sourceID string) (string, bool, error) {
	entry, found, err := l.get(ctx, entity, sourceID)
	if err != nil || !found || entry.Status != ledgerDone || entry.TargetID == nil {
		return "", false, err
	}
	return *entry.TargetID, true, nil
}

type ledgerMark struct {
	entity, sourceID, parentID string
	targetID                   *string
	status, errText            string
	sourceUpdatedAt            *time.Time
	meta                       *ticketMeta
}

// mark upserts a ledger row in q's transaction, or in its own when q is nil.
// A later mark never clears a known target id.
func (l ledger) mark(ctx context.Context, q execer, m ledgerMark) error {
	if q == nil {
		return l.db.InWorkspace(ctx, l.workspaceID, func(tx pgx.Tx) error { return l.mark(ctx, tx, m) })
	}
	meta := []byte(`{}`)
	if m.meta != nil {
		encoded, err := json.Marshal(m.meta)
		if err != nil {
			return fmt.Errorf("encode ledger meta: %w", err)
		}
		meta = encoded
	}
	var parent any
	if m.parentID != "" {
		parent = m.parentID
	}
	_, err := q.Exec(ctx, `INSERT INTO import_items(workspace_id,source,entity,source_id,parent_source_id,target_id,status,error,source_updated_at,meta)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (workspace_id,source,entity,source_id) DO UPDATE SET
		parent_source_id=COALESCE(EXCLUDED.parent_source_id,import_items.parent_source_id),
		target_id=COALESCE(EXCLUDED.target_id,import_items.target_id),
		status=EXCLUDED.status,error=EXCLUDED.error,
		source_updated_at=COALESCE(EXCLUDED.source_updated_at,import_items.source_updated_at),
		meta=CASE WHEN EXCLUDED.meta='{}'::jsonb THEN import_items.meta ELSE EXCLUDED.meta END,
		updated_at=now()`,
		l.workspaceID, l.source, m.entity, m.sourceID, parent, m.targetID, m.status, truncate(m.errText, 500), m.sourceUpdatedAt, meta)
	if err != nil {
		return fmt.Errorf("write import ledger: %w", err)
	}
	return nil
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}
