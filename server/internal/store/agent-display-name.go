package store

import (
	"context"
	"fmt"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// UpdateAgentDisplayName sets the display name (nil keeps it, "" clears it) and the public name (when
// Set; a nil Value clears it) of an agent of the workspace, both already trimmed and checked.
func (s *Store) UpdateAgentDisplayName(ctx context.Context, workspaceID, agentID string, name *string, publicName Optional[string]) (domain.Agent, error) {
	var agent domain.Agent
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := renameAgent(ctx, tx, workspaceID, agentID, name, publicName); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT a.id::text,a.email,a.display_name,a.timezone_override,`+AgentRolesColumn+`,a.public_name
			FROM agents a WHERE a.workspace_id=$1 AND a.id=$2`, workspaceID, agentID).
			Scan(&agent.ID, &agent.Email, &agent.DisplayName, &agent.TimezoneOverride, &agent.Roles, &agent.PublicName)
	})
	if err != nil {
		return domain.Agent{}, fmt.Errorf("update agent display name: %w", err)
	}
	return agent, nil
}

// renameAgent writes the display name (nil keeps it) and the public name (when Set) of an agent. Either
// name may be the one a help center shows on the articles the agent wrote, so a change that is a change
// bumps the knowledge base version when the agent wrote an article: the pages' ETags change with it.
func renameAgent(ctx context.Context, tx pgx.Tx, workspaceID, agentID string, name *string, publicName Optional[string]) error {
	tag, err := tx.Exec(ctx, `UPDATE agents SET display_name=COALESCE($3,display_name),
			public_name=CASE WHEN $4 THEN $5 ELSE public_name END
		WHERE workspace_id=$1 AND id=$2 AND (display_name IS DISTINCT FROM COALESCE($3,display_name)
			OR ($4 AND public_name IS DISTINCT FROM $5))`,
		workspaceID, agentID, name, publicName.Set, publicName.Value)
	if err != nil {
		return fmt.Errorf("rename agent: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	return bumpKBForAuthor(ctx, tx, workspaceID, agentID)
}
