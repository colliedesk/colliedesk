package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// WaitingFilter narrows the waiting rows PlaceGroupMembers looks at; an empty field does not narrow.
type WaitingFilter struct {
	Source, ExternalID, Email string
}

// PlaceGroupMembers makes the people an import found in groups (agent_group_waiting) members of them,
// once they have an account here: the agent a person linked them to in the import page, else the one
// with their email. Someone removed from a group stays removed.
func PlaceGroupMembers(ctx context.Context, tx pgx.Tx, workspaceID string, filter WaitingFilter) error {
	if _, err := tx.Exec(ctx, `WITH placed AS (
			UPDATE agent_group_waiting w SET agent_id=m.agent_id FROM (
				SELECT w.group_id,w.source,w.external_id,a.id AS agent_id FROM agent_group_waiting w
				LEFT JOIN import_people p ON p.workspace_id=w.workspace_id AND p.source=w.source AND p.external_id=w.external_id
				JOIN LATERAL (SELECT a.id FROM agents a WHERE a.workspace_id=w.workspace_id
					AND CASE WHEN p.chosen_by_person OR p.linked_agent_id IS NOT NULL THEN a.id=p.linked_agent_id ELSE lower(a.email)=lower(w.email) END
					ORDER BY a.deactivated_at IS NOT NULL, a.created_at, a.id LIMIT 1) a ON true
				WHERE w.workspace_id=$1 AND w.agent_id IS NULL AND w.dismissed_at IS NULL
					AND ($2='' OR w.source=$2) AND ($3='' OR w.external_id=$3) AND ($4='' OR lower(w.email)=lower($4))
			) m WHERE w.workspace_id=$1 AND w.group_id=m.group_id AND w.source=m.source AND w.external_id=m.external_id
			RETURNING w.group_id,w.agent_id)
		INSERT INTO agent_group_members(workspace_id,group_id,agent_id,source)
		SELECT DISTINCT $1::uuid,group_id,agent_id,'import' FROM placed
		ON CONFLICT (workspace_id,group_id,agent_id) DO NOTHING`,
		workspaceID, filter.Source, filter.ExternalID, filter.Email); err != nil {
		return fmt.Errorf("place group members: %w", err)
	}
	return nil
}

// PlaceGroupMembersByEmail puts someone who just joined in the groups an import found them in.
func (s *Store) PlaceGroupMembersByEmail(ctx context.Context, workspaceID, email string) error {
	if email == "" {
		return nil
	}
	return s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		return PlaceGroupMembers(ctx, tx, workspaceID, WaitingFilter{Email: email})
	})
}

// MoveImportedMembers follows a new or removed link of an imported person: the memberships the import
// gave the agent they were linked to go, and the agent they are linked to now takes their place. What a
// person added stays.
func MoveImportedMembers(ctx context.Context, tx pgx.Tx, workspaceID, source, externalID string) error {
	// The other imported person of the same agent keeps that agent's membership.
	const moved = `WITH moved AS (
			SELECT w.group_id,w.agent_id FROM agent_group_waiting w
			JOIN import_people p ON p.workspace_id=w.workspace_id AND p.source=w.source AND p.external_id=w.external_id
			WHERE w.workspace_id=$1 AND w.source=$2 AND w.external_id=$3 AND w.agent_id IS NOT NULL AND w.agent_id IS DISTINCT FROM p.linked_agent_id)`
	if _, err := tx.Exec(ctx, moved+`
		DELETE FROM agent_group_members g USING moved m WHERE g.workspace_id=$1 AND g.group_id=m.group_id AND g.agent_id=m.agent_id
			AND g.source='import' AND g.removed_at IS NULL AND NOT EXISTS (SELECT 1 FROM agent_group_waiting o
				WHERE o.workspace_id=$1 AND o.group_id=g.group_id AND o.agent_id=g.agent_id AND (o.source,o.external_id)<>($2,$3))`,
		workspaceID, source, externalID); err != nil {
		return fmt.Errorf("move group members: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE agent_group_waiting w SET agent_id=NULL FROM import_people p
		WHERE w.workspace_id=$1 AND w.source=$2 AND w.external_id=$3 AND p.workspace_id=w.workspace_id AND p.source=w.source
			AND p.external_id=w.external_id AND w.agent_id IS DISTINCT FROM p.linked_agent_id`, workspaceID, source, externalID); err != nil {
		return fmt.Errorf("move group members: %w", err)
	}
	return PlaceGroupMembers(ctx, tx, workspaceID, WaitingFilter{Source: source, ExternalID: externalID})
}
