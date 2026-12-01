package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// LiveVisitorName names the contact of a visitor who gave neither a name nor an email.
const LiveVisitorName = "Website visitor"

// ErrLiveEmailSet refuses an address for a chat whose contact has another one already: only the team
// changes a customer's address.
var ErrLiveEmailSet = errors.New("this chat already has an email address")

// ErrNotLive refuses a live chat write from a browser whose chat has no live chat going.
var ErrNotLive = errors.New("this chat has no live chat")

// SetLiveChatEmail gives a live chat's visitor the address replies reach after they leave. A chat
// whose contact has an address already refuses another one (ErrLiveEmailSet): that contact is neither
// rewritten nor merged away. A contact without one takes the address while no other contact has it;
// otherwise it is merged into the one that has it, by the help chat channel (a person can undo it on
// the contact), as a hand-off with that address would have joined it. The address was typed, and
// nothing checks it. It returns the address.
func (s *Store) SetLiveChatEmail(ctx context.Context, workspaceID, sessionID, address, name string) (string, error) {
	address = strings.ToLower(strings.TrimSpace(address))
	var contactID, other, channelID, conversationID string
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT c.contact_id::text,l.channel_id::text,l.conversation_id::text FROM live_chats l
			JOIN conversations c ON c.workspace_id=l.workspace_id AND c.id=l.conversation_id
			WHERE l.workspace_id=$1 AND l.session_id=$2 AND l.ended_at IS NULL`, workspaceID, sessionID).Scan(&contactID, &channelID, &conversationID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotLive
		}
		if err != nil {
			return fmt.Errorf("read the live chat: %w", err)
		}
		// The contact the conversation belongs to now (a person may have merged it meanwhile).
		if err := tx.QueryRow(ctx, `SELECT COALESCE(merged_into_id,id)::text FROM contacts WHERE workspace_id=$1 AND id=$2`, workspaceID, contactID).Scan(&contactID); err != nil {
			return fmt.Errorf("read the chat's contact: %w", err)
		}
		err = tx.QueryRow(ctx, `SELECT COALESCE(merged_into_id,id)::text FROM contacts WHERE workspace_id=$1 AND lower(email)=$2 ORDER BY merged_into_id IS NOT NULL,created_at LIMIT 1`,
			workspaceID, address).Scan(&other)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			other = ""
		case err != nil:
			return fmt.Errorf("find the address: %w", err)
		}
		// A contact that has an address keeps it, and is never merged into the contact of the typed one:
		// a visitor never rewrites where a customer's replies go.
		var current string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(email,'') FROM contacts WHERE workspace_id=$1 AND id=$2`, workspaceID, contactID).Scan(&current); err != nil {
			return fmt.Errorf("read the chat's contact: %w", err)
		}
		if current != "" && other != contactID {
			return ErrLiveEmailSet
		}
		if other != "" {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE contacts SET email=$3,name=CASE WHEN NULLIF($4,'') IS NOT NULL AND name IN ($5,$6) THEN $4 ELSE name END,updated_at=now()
			WHERE workspace_id=$1 AND id=$2`, workspaceID, contactID, address, strings.TrimSpace(name), sessionID, LiveVisitorName); err != nil {
			return fmt.Errorf("give the contact its address: %w", err)
		}
		return notifyLive(ctx, tx, workspaceID, conversationID)
	})
	if err != nil {
		return "", err
	}
	if other != "" && other != contactID {
		if _, err := s.MergeContacts(ctx, workspaceID, other, contactID, Actor{ChannelID: channelID}); err != nil {
			return "", err
		}
		if err := s.NotifyLive(ctx, workspaceID, conversationID); err != nil {
			return "", err
		}
	}
	return address, nil
}

// NotifyLive tells a conversation's live chat waiters, and the workspace's agents, now.
func (s *Store) NotifyLive(ctx context.Context, workspaceID, conversationID string) error {
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		return struct{}{}, notifyLive(ctx, tx, workspaceID, conversationID)
	})
	return err
}
