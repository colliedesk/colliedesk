package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// My requests shows a signed-in address only what went through that address (docs/user/help-center-requests.md
// "What My requests shows"): a conversation of the help center whose contact has the address and that holds
// a message the address proved it wrote, or a reply the team sent to it, and of those conversations only
// such messages. It never shows a note, a draft, a reply not sent or failed, a message moved in from
// another customer's conversation, nor a conversation whose only sign of the address is one typed into a
// form or a chat. It reads as the app role: the reader has no grant on the inbox.

// HelpCenterRequestStatus is a conversation's status as a customer reads it.
const (
	HelpCenterRequestOpen     = "open"
	HelpCenterRequestAwaiting = "awaiting"
	HelpCenterRequestResolved = "resolved"
	HelpCenterRequestClosed   = "closed"
)

// MyRequestsPage is how many requests a page of the My requests list shows, newest change first.
const MyRequestsPage = 20

// MaxMyRequestMessages is how many messages a request's page shows, oldest first.
const MaxMyRequestMessages = 500

// MyRequest is one request as My requests lists it.
type MyRequest struct {
	Number     int64
	DisplayRef string
	Subject    string
	Status     string
	CreatedAt  time.Time
	UpdatedAt  time.Time
	// Imported names the helpdesk it came over from (Freshdesk, Help Scout), "" for one that did not.
	Imported string
}

// MyRequestMessage is one message of a request as the customer sees it: theirs or the team's reply,
// text only, with the names of its files.
type MyRequestMessage struct {
	FromCustomer bool
	Author       string
	Body         string
	At           time.Time
	Files        []string
}

// MyRequestDetail is a request's page.
type MyRequestDetail struct {
	MyRequest
	Messages []MyRequestMessage
}

// customerStatus is the status a customer reads: pending waits for them.
func customerStatus(status string) string {
	switch status {
	case "pending":
		return HelpCenterRequestAwaiting
	case "resolved":
		return HelpCenterRequestResolved
	case "closed":
		return HelpCenterRequestClosed
	}
	return HelpCenterRequestOpen
}

// myRequestMessage is true for a message m of conversation c that went through address $2:
//   - one the address wrote and proved, wherever it is now: mail that did not fail its sender check, or a
//     request confirmed from its email; never an address typed into a web form, a chat, or a feedback line;
//   - otherwise a message of the conversation's own customer, which the address is: an imported one (the
//     old helpdesk's requester or its sent reply) or a reply the team queued or sent (never a note, never a
//     failed one), as long as it was not moved in from another conversation (message_moves, a message of
//     another contact) and was not written before a contact merge brought the conversation to the
//     address's contact: until then the conversation was someone else's, and so were its replies.
//
// An imported reply was sent by the old helpdesk.
const myRequestMessage = `((m.kind='incoming' AND lower(m.email_meta->>'from')=$2 AND COALESCE(m.email_meta->>'authentication','none') <> 'fail'
		AND COALESCE(m.email_meta->>'via','') <> 'web_form'
		AND NOT (m.email_meta->>'via'='help_center' AND COALESCE(m.email_meta->>'authentication','none') <> 'pass'))
	OR (m.other_contact_id IS NULL
		AND NOT EXISTS (SELECT 1 FROM message_moves v WHERE v.workspace_id=m.workspace_id AND v.to_conversation_id=m.conversation_id
			AND m.id = ANY (v.message_ids) AND v.undone_at IS NULL)
		AND NOT EXISTS (SELECT 1 FROM contact_merges g WHERE g.workspace_id=c.workspace_id AND g.contact_id=c.contact_id AND g.undone_at IS NULL
			AND c.id = ANY (g.conversation_ids) AND m.created_at < g.created_at)
		AND (m.kind='incoming' AND m.origin IS NOT NULL
			OR m.kind='outgoing' AND (m.origin IS NOT NULL OR EXISTS (SELECT 1 FROM channel_outbox o
				WHERE o.workspace_id=m.workspace_id AND o.message_id=m.id AND (o.status <> 'failed' OR o.sent_at IS NOT NULL))))))`

// myRequestConversation is true for a conversation c of help center $3 ($4: it is the primary, which
// also has the conversations that name no help center) whose contact has address $2 and that is not
// spam, merged or deleted, and that holds a message of myRequestMessage. A conversation with only an
// imported message counts when it was imported from the address's own requester (its contact).
const myRequestConversation = `c.workspace_id=$1 AND c.contact_id IN (SELECT k.id FROM contacts k WHERE k.workspace_id=$1 AND k.email=$2 AND k.merged_into_id IS NULL)
	AND c.status IN ('open','pending','resolved','closed') AND c.merged_into_id IS NULL
	AND (c.help_center_id=$3 OR $4 AND c.help_center_id IS NULL)
	AND EXISTS (SELECT 1 FROM messages m WHERE m.workspace_id=c.workspace_id AND m.conversation_id=c.id AND ` + myRequestMessage + `)`

// importedFrom names, for conversation c, the helpdesk it was imported from, "" for one that was not.
const importedFrom = `CASE WHEN c.origin IS NULL THEN '' WHEN lower(c.origin->>'system')='helpscout' THEN 'Help Scout'
	WHEN lower(c.origin->>'system')='freshdesk' THEN 'Freshdesk' ELSE COALESCE(c.origin->>'system','') END`

// MyRequests lists a page of the requests address may see on help center helpCenterID (an id; primary
// says it is the workspace's primary), newest change first, from offset; more says another page follows.
func (s *Store) MyRequests(ctx context.Context, workspaceID, helpCenterID string, primary bool, address string, offset int) (list []MyRequest, more bool, err error) {
	list, err = scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]MyRequest, error) {
		rows, err := tx.Query(ctx, `SELECT COALESCE(c.number,0),COALESCE(c.display_ref,''),c.subject,c.status,c.created_at,c.updated_at,`+importedFrom+` FROM conversations c
			WHERE `+myRequestConversation+` ORDER BY c.updated_at DESC, c.id OFFSET $5 LIMIT $6`,
			workspaceID, strings.ToLower(address), helpCenterID, primary, max(offset, 0), MyRequestsPage+1)
		if err != nil {
			return nil, fmt.Errorf("list my requests: %w", err)
		}
		list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (MyRequest, error) {
			var item MyRequest
			var status string
			err := row.Scan(&item.Number, &item.DisplayRef, &item.Subject, &status, &item.CreatedAt, &item.UpdatedAt, &item.Imported)
			item.Status = customerStatus(status)
			return item, err
		})
		if err != nil {
			return nil, fmt.Errorf("list my requests: %w", err)
		}
		return list, nil
	})
	if len(list) > MyRequestsPage {
		return list[:MyRequestsPage], true, err
	}
	return list, false, err
}

// HasMyRequests reports whether address has a request it may see on the help center: a sign-in link is
// emailed only then.
func (s *Store) HasMyRequests(ctx context.Context, workspaceID, helpCenterID string, primary bool, address string) (bool, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (bool, error) {
		var found bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM conversations c WHERE `+myRequestConversation+`)`,
			workspaceID, strings.ToLower(address), helpCenterID, primary).Scan(&found)
		if err != nil {
			return false, fmt.Errorf("find my requests: %w", err)
		}
		return found, nil
	})
}

// MyRequestByNumber is the request numbered number that address may see on the help center, with the
// messages it may see; found is false for any other number, so a number of someone else's request answers
// exactly as one that does not exist. Two requests of the address with one number (in two number
// series) show the newest.
func (s *Store) MyRequestByNumber(ctx context.Context, workspaceID, helpCenterID string, primary bool, address string, number int64) (MyRequestDetail, bool, error) {
	type read struct {
		detail MyRequestDetail
		found  bool
	}
	address = strings.ToLower(address)
	result, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (read, error) {
		var out read
		var id, status string
		err := tx.QueryRow(ctx, `SELECT c.id::text,COALESCE(c.number,0),COALESCE(c.display_ref,''),c.subject,c.status,c.created_at,c.updated_at,`+importedFrom+` FROM conversations c
			WHERE `+myRequestConversation+` AND c.number=$5 ORDER BY c.created_at DESC, c.id LIMIT 1`,
			workspaceID, address, helpCenterID, primary, number).
			Scan(&id, &out.detail.Number, &out.detail.DisplayRef, &out.detail.Subject, &status, &out.detail.CreatedAt, &out.detail.UpdatedAt, &out.detail.Imported)
		if errors.Is(err, pgx.ErrNoRows) {
			return out, nil
		}
		if err != nil {
			return out, fmt.Errorf("read my request: %w", err)
		}
		out.found = true
		out.detail.Status = customerStatus(status)
		rows, err := tx.Query(ctx, `SELECT m.kind='incoming',
				CASE WHEN m.kind='incoming' THEN '' ELSE COALESCE(NULLIF(a.public_name,''),NULLIF(a.display_name,''),NULLIF(m.author_name,''),'') END,
				m.body,m.created_at,
				COALESCE((SELECT array_agg(f.filename ORDER BY f.created_at,f.id) FROM attachments f
					WHERE f.workspace_id=m.workspace_id AND f.message_id=m.id AND NOT f.inline
						AND f.id::text IS DISTINCT FROM m.email_meta->>'original_attachment_id'),'{}')
			FROM messages m JOIN conversations c ON c.workspace_id=m.workspace_id AND c.id=m.conversation_id
			LEFT JOIN agents a ON a.workspace_id=m.workspace_id AND a.id=m.author_agent_id
			WHERE m.workspace_id=$1 AND m.conversation_id=$3::uuid AND `+myRequestMessage+`
			ORDER BY m.created_at, m.id LIMIT $4`,
			workspaceID, address, id, MaxMyRequestMessages)
		if err != nil {
			return out, fmt.Errorf("read my request's messages: %w", err)
		}
		out.detail.Messages, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (MyRequestMessage, error) {
			var message MyRequestMessage
			err := row.Scan(&message.FromCustomer, &message.Author, &message.Body, &message.At, &message.Files)
			return message, err
		})
		if err != nil {
			return out, fmt.Errorf("read my request's messages: %w", err)
		}
		return out, nil
	})
	return result.detail, result.found, err
}
