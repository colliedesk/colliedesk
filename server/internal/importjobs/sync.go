package importjobs

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// The sync of an import with Freshdesk (#98): an import started with Options.KeepInSync does not end
// after its full pass. It waits in state syncing with its key and runs a ModeSync pass every
// SyncInterval (phase sync), until the team chooses I have switched (Switch: phase switch, one last
// ModeFull with its reconcile), stops it (Cancel) or undoes it (Undo). docs/internals/freshdesk-import.md,
// "Sync until the team switches".

// SetSyncPaused pauses (no pass runs, the key and the refusal of replies stay) or resumes the sync of an
// import. Pausing while a pass runs takes its claim back: the pass stops at its next heartbeat. Resuming
// runs a pass now.
func (s *Service) SetSyncPaused(ctx context.Context, workspaceID, id string, paused bool) (Job, error) {
	if !paused {
		return s.SyncNow(ctx, workspaceID, id)
	}
	now := s.now().UTC()
	return s.transition(ctx, workspaceID, id, func(tx pgx.Tx) (pgx.Row, error) {
		return tx.QueryRow(ctx, `UPDATE import_jobs SET state='sync_paused', claim_token=NULL, lease_until=NULL, updated_at=$3
			WHERE workspace_id=$1 AND id=$2 AND kind='import' AND phase='sync' AND state IN ('queued','running','retry_wait','syncing','sync_paused')
			RETURNING `+jobColumns, workspaceID, id, now), nil
	})
}

// SyncNow runs a pass of the sync now (a paused sync resumes); a pass already running is left to end.
// A sync waiting for its key is refused: the key comes first.
func (s *Service) SyncNow(ctx context.Context, workspaceID, id string) (Job, error) {
	now := s.now().UTC()
	return s.waking(s.transition(ctx, workspaceID, id, func(tx pgx.Tx) (pgx.Row, error) {
		return tx.QueryRow(ctx, `UPDATE import_jobs SET state=CASE WHEN state IN ('syncing','sync_paused') THEN 'syncing' ELSE state END,
				next_run_at=CASE WHEN state IN ('syncing','sync_paused','retry_wait') THEN $3 ELSE next_run_at END, updated_at=$3
			WHERE workspace_id=$1 AND id=$2 AND kind='import' AND phase='sync' AND state IN ('queued','running','retry_wait','syncing','sync_paused')
			RETURNING `+jobColumns, workspaceID, id, now), nil
	}))
}

// Switch is I have switched. Replies on the synced conversations are allowed from this moment
// (switched_at); the sync stops and one last ModeFull runs with its reconcile (phase switch). A pass running
// now loses its claim and stops at its next heartbeat; the switch then waits for the workspace's import
// lock it still holds. A sync waiting for its key keeps waiting, as a switch. A switch whose reconcile
// found something missing (sync_paused, phase switch, error_code switch_incomplete) runs again, or with
// acceptIncomplete ends with that report: finished, key erased. One that stopped before its reconcile, or
// whose end could not be recorded (switch_paused), only runs again: no recorded check is there to accept.
func (s *Service) Switch(ctx context.Context, workspaceID, id string, acceptIncomplete bool) (Job, error) {
	now := s.now().UTC()
	if acceptIncomplete {
		job, err := s.transition(ctx, workspaceID, id, func(tx pgx.Tx) (pgx.Row, error) {
			return tx.QueryRow(ctx, `UPDATE import_jobs SET state='finished', switch_accepted_incomplete=true, sealed_key=NULL, sealed_key_id=NULL,
					claim_token=NULL, lease_until=NULL, error_code=NULL, error_message=NULL, finished_at=$3, updated_at=$3,
					imported_conversations=`+importedConversationsSQL+`
				WHERE workspace_id=$1 AND id=$2 AND kind='import' AND phase='switch' AND state='sync_paused' AND error_code='`+CodeSwitchIncomplete+`'
				RETURNING `+jobColumns, workspaceID, id, now), nil
		})
		if err == nil {
			s.keys.forget(id)
		}
		return job, err
	}
	return s.waking(s.transition(ctx, workspaceID, id, func(tx pgx.Tx) (pgx.Row, error) {
		return tx.QueryRow(ctx, `UPDATE import_jobs SET phase='switch', state=CASE WHEN state='waiting_key' THEN 'waiting_key' ELSE 'queued' END,
				switched_at=COALESCE(switched_at, $3), claim_token=NULL, lease_until=NULL, cancel_requested_at=NULL, next_run_at=$3,
				full_retries=0, attempts_without_progress=0, end_failures=0, retrying_since=NULL, error_code=NULL, error_message=NULL, updated_at=$3
			WHERE workspace_id=$1 AND id=$2 AND kind='import' AND (options->>'keep_in_sync')::boolean
				AND ((phase='sync' AND state IN `+syncActiveStates+`) OR (phase='switch' AND state='sync_paused'))
			RETURNING `+jobColumns, workspaceID, id, now), nil
	}))
}

// waking wakes the worker after a change that makes a pass due now, so it runs at once, not at the next tick.
func (s *Service) waking(job Job, err error) (Job, error) {
	if err == nil {
		s.keys.wake()
	}
	return job, err
}
