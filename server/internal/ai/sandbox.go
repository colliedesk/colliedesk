package ai

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// The AI a cloud plan includes is one allowance per team, and a sandbox is part of the team it was made
// for, so it gets none of its own: it uses a key the workspace adds. A self-hosted server's provider is
// its operator's own and serves a sandbox like any workspace.

// includedAIOff reports whether this workspace may not use the server's provider.
func (s *Service) includedAIOff(ctx context.Context, tx pgx.Tx, workspaceID string) (bool, error) {
	if !s.config.PlanLimits {
		return false, nil
	}
	var sandbox bool
	err := tx.QueryRow(ctx, `SELECT sandbox_of IS NOT NULL FROM workspaces WHERE id=$1`, workspaceID).Scan(&sandbox)
	return sandbox, err
}
