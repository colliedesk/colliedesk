package lifecycle

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// stepsFor is how long after sign-up the setup steps of a workspace still trial are tracked.
const stepsFor = 30 * 24 * time.Hour

// TrackSteps sends onboarding_step_started and onboarding_step_completed for each setup step of a cloud
// sign-up in its first 30 days, once per step and workspace (workspace_setup_steps), with the step and the
// sign-up answers (fixed lists only). It needs no mail and does not wait for the trial emails' switch.
// It says how many events went out.
func (s *Service) TrackSteps(ctx context.Context) (int, error) {
	if s.config.Funnel == nil {
		return 0, nil
	}
	now := s.config.Now().UTC()
	var ids []string
	err := s.config.DB.Privileged(ctx, database.PrivilegeLifecycleEmail, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT w.id::text FROM workspaces w JOIN workspace_onboarding o ON o.workspace_id=w.id AND o.cloud_signup
			WHERE w.created_at > $1 AND w.created_at >= COALESCE($2::timestamptz, (SELECT since FROM lifecycle_start))
			ORDER BY w.created_at`, now.Add(-stepsFor), s.config.Since)
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	}, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return 0, fmt.Errorf("list setup step workspaces: %w", err)
	}
	sent := 0
	for _, id := range ids {
		count, err := s.trackWorkspace(ctx, id, now)
		sent += count
		if err != nil {
			s.config.Logger.Error("setup step events", "workspace_id", id, "error", err)
		}
	}
	return sent, nil
}

func (s *Service) trackWorkspace(ctx context.Context, workspaceID string, now time.Time) (int, error) {
	progress, err := s.store.SetupProgress(ctx, workspaceID, now, store.SetupOptions{})
	if err != nil {
		return 0, err
	}
	properties := map[string]any{}
	err = s.config.DB.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var goal, role, source *string
		if err := tx.QueryRow(ctx, `SELECT goal, role, source FROM workspace_onboarding WHERE workspace_id=$1`, workspaceID).Scan(&goal, &role, &source); err != nil {
			return err
		}
		for name, value := range map[string]*string{"goal": goal, "role": role, "source": source} {
			if value != nil {
				properties[name] = *value
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	maps.Copy(properties, progress.Answers.Properties())
	var events []string
	var steps []string
	err = s.config.DB.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		for _, step := range progress.Steps {
			started := step.Status != store.StatusNotStarted && step.Status != store.StatusDismissed
			done := step.Status == store.StatusDone
			if !started {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO workspace_setup_steps(workspace_id,step) VALUES($1,$2) ON CONFLICT DO NOTHING`, workspaceID, step.Key); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `UPDATE workspace_setup_steps SET started_at=$3 WHERE workspace_id=$1 AND step=$2 AND started_at IS NULL`, workspaceID, step.Key, now)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 1 {
				events, steps = append(events, "onboarding_step_started"), append(steps, step.Key)
			}
			if done {
				tag, err := tx.Exec(ctx, `UPDATE workspace_setup_steps SET completed_at=$3 WHERE workspace_id=$1 AND step=$2 AND completed_at IS NULL`, workspaceID, step.Key, now)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 1 {
					events, steps = append(events, "onboarding_step_completed"), append(steps, step.Key)
				}
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	// Recorded after the commit: a failed transaction sends nothing, a sent event is never sent again.
	for i, event := range events {
		one := maps.Clone(properties)
		one["step"] = steps[i]
		s.config.Funnel.Record(event, workspaceID, one)
	}
	return len(events), nil
}
