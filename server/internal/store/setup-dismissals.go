package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// DismissSetupStep sets a setup step aside for the whole workspace (#242); dismissed again, it keeps the
// first time. The caller checks the key (IsSetupKey).
func (s *Store) DismissSetupStep(ctx context.Context, workspaceID, agentID, step string, now time.Time) error {
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO workspace_setup_dismissals(workspace_id,step,dismissed_by,dismissed_at) VALUES($1,$2,$3,$4)
			ON CONFLICT (workspace_id, step) DO NOTHING`, workspaceID, step, nullableID(agentID), now)
		return err
	})
	if err != nil {
		return fmt.Errorf("dismiss setup step: %w", err)
	}
	return nil
}

// RestoreSetupStep brings a dismissed setup step back; a step that was not dismissed stays as it is.
func (s *Store) RestoreSetupStep(ctx context.Context, workspaceID, step string) error {
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM workspace_setup_dismissals WHERE workspace_id=$1 AND step=$2`, workspaceID, step)
		return err
	})
	if err != nil {
		return fmt.Errorf("restore setup step: %w", err)
	}
	return nil
}

// SetTrialEmails turns the trial emails (#242) on or off for one agent.
func (s *Store) SetTrialEmails(ctx context.Context, workspaceID, agentID string, subscribed bool) error {
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE agents SET trial_emails_off=$3 WHERE workspace_id=$1 AND id=$2`, workspaceID, agentID, !subscribed)
		return err
	})
	if err != nil {
		return fmt.Errorf("set trial emails: %w", err)
	}
	return nil
}
