package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// CreateMigrationRequest records that an admin asked Colliedesk to move the workspace's Freshdesk data.
func (s *Store) CreateMigrationRequest(ctx context.Context, workspaceID, agentID string, request MigrationRequest, requestedAt time.Time) error {
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		_, err := tx.Exec(ctx, `INSERT INTO workspace_migration_requests(workspace_id,requested_by,tool,tool_name,freshdesk_address,times,requested_at)
			VALUES($1,$2,$3,NULLIF($4,''),NULLIF($5,''),$6,$7)`, workspaceID, agentID, request.Tool, request.ToolName, request.FreshdeskAddress, request.Times, requestedAt)
		return struct{}{}, err
	})
	if err != nil {
		return fmt.Errorf("create migration request: %w", err)
	}
	return nil
}

// MigrationRequest is what a Move my data for me request names (#242): the tool (freshdesk, helpscout,
// zendesk or other), the name of another tool, the Freshdesk host name (Freshdesk only) and the times
// that suit the admin. Empty strings are stored as NULL.
type MigrationRequest struct {
	Tool, ToolName, FreshdeskAddress, Times string
}
