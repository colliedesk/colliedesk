package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrNotSandbox: only a sandbox is ever reset.
var ErrNotSandbox = errors.New("the workspace is not a sandbox")

// ErrSandboxFilling: another request is writing the samples of this sandbox.
var ErrSandboxFilling = errors.New("the sandbox is being filled")

// ClaimSandboxFill marks a sandbox as being filled for at most lease and returns the release. The claim
// is a value in its row, not a lock, so it holds no connection while the samples are written, and one
// left by a process that died ends by itself. ErrSandboxFilling while another claim holds,
// ErrNotSandbox for every other workspace.
func (s *Store) ClaimSandboxFill(ctx context.Context, workspaceID string, lease time.Duration) (func(), error) {
	var until time.Time
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `UPDATE workspaces SET sandbox_filling_until=now()+$2::interval WHERE id=$1 AND sandbox_of IS NOT NULL
			AND (sandbox_filling_until IS NULL OR sandbox_filling_until<now()) RETURNING sandbox_filling_until`, workspaceID, lease).Scan(&until)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var sandbox bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workspaces WHERE id=$1 AND sandbox_of IS NOT NULL)`, workspaceID).Scan(&sandbox); err != nil {
			return err
		}
		if !sandbox {
			return ErrNotSandbox
		}
		return ErrSandboxFilling
	})
	if err != nil {
		return nil, err
	}
	return func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE workspaces SET sandbox_filling_until=NULL WHERE id=$1 AND sandbox_filling_until=$2`, workspaceID, until)
			return err
		}); err != nil {
			slog.Warn("sandbox fill claim not released", "workspace_id", workspaceID, "error", err)
		}
	}, nil
}

// RevokeInSandbox ends every session, token and unused link a deactivated person of the workspace holds
// in its sandbox, so none of them works again when they are back. An active person keeps all of theirs.
// The two workspaces are read and written one after the other, never from one transaction.
func (s *Store) RevokeInSandbox(ctx context.Context, workspaceID, sandboxID, agentID string) error {
	email, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (string, error) {
		var email string
		err := tx.QueryRow(ctx, `SELECT email FROM agents WHERE workspace_id=$1 AND id::text=$2 AND deactivated_at IS NOT NULL`, workspaceID, agentID).Scan(&email)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return email, err
	})
	if err != nil || email == "" {
		return err
	}
	return s.db.InWorkspace(ctx, sandboxID, func(tx pgx.Tx) error {
		var copied string
		err := tx.QueryRow(ctx, `SELECT id::text FROM agents WHERE workspace_id=$1 AND email=$2`, sandboxID, email).Scan(&copied)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := s.revokeUnusedLinks(ctx, tx, sandboxID, copied, email); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE sessions SET revoked_at=$3 WHERE workspace_id=$1 AND agent_id=$2 AND revoked_at IS NULL`+onlyASandbox,
			sandboxID, copied, s.now())
		return err
	})
}

// onlyASandbox is part of every statement that destroys sandbox content, so no caller and no mistake can
// run one on a real workspace ($1).
const onlyASandbox = ` AND EXISTS(SELECT 1 FROM workspaces w WHERE w.id=$1 AND w.sandbox_of IS NOT NULL)`

// sandboxContent are the tables a reset empties, parents after what points at them without a cascade.
// Members, roles, tokens, channels and settings are not content and stay.
var sandboxContent = []string{
	"conversations", "contacts", "tags", "saved_replies", "arrival_rules", "agent_groups",
	"kb_articles", "kb_collections", "kb_media", "kb_media_batches", "kb_media_uploads", "kb_bulk_operations",
	"kb_import_drafts", "kb_import_reads", "kb_email_drops", "kb_searches", "kb_gaps", "kb_gap_signals", "kb_gap_pending",
	"ai_backtest_runs", "mail_image_cache", "import_items",
}

// ResetSandbox empties a sandbox of its content and marks it not seeded, in one transaction, and returns
// the keys of the stored files that content used. ErrNotSandbox for every other workspace.
func (s *Store) ResetSandbox(ctx context.Context, workspaceID string) ([]string, error) {
	var keys []string
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE workspaces SET sandbox_seeded_at=NULL WHERE id=$1 AND sandbox_of IS NOT NULL`, workspaceID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotSandbox
		}
		rows, err := tx.Query(ctx, `SELECT key FROM (
			SELECT storage_key AS key FROM attachments WHERE workspace_id=$1
			UNION SELECT thumb_storage_key FROM attachments WHERE workspace_id=$1
			UNION SELECT storage_key FROM kb_media WHERE workspace_id=$1
			UNION SELECT thumb_storage_key FROM kb_media WHERE workspace_id=$1
			UNION SELECT poster_storage_key FROM kb_media WHERE workspace_id=$1
			UNION SELECT storage_key FROM ai_draft_files WHERE workspace_id=$1
			UNION SELECT storage_key FROM mail_image_cache WHERE workspace_id=$1) used
			WHERE key IS NOT NULL AND key<>''`, workspaceID)
		if err != nil {
			return err
		}
		if keys, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		for _, table := range sandboxContent {
			if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE workspace_id=$1`+onlyASandbox, workspaceID); err != nil {
				return fmt.Errorf("empty %s: %w", table, err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reset sandbox: %w", err)
	}
	return keys, nil
}

// DeleteSandbox deletes the sandbox of parentID and everything in it; false, and nothing is touched, when
// sandboxID is no sandbox of parentID. beforeCommit runs once the row is deleted and before that is
// final: its error keeps the sandbox.
func (s *Store) DeleteSandbox(ctx context.Context, sandboxID, parentID string, beforeCommit func() error) (bool, error) {
	var deleted bool
	err := s.db.InWorkspace(ctx, sandboxID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM workspaces WHERE id=$1 AND sandbox_of=$2`, sandboxID, parentID)
		if err != nil {
			return err
		}
		if deleted = tag.RowsAffected() > 0; !deleted {
			return nil
		}
		return beforeCommit()
	})
	if err != nil {
		return false, fmt.Errorf("delete sandbox: %w", err)
	}
	return deleted, nil
}

// SandboxInfo is what a sandbox's status shows of it.
type SandboxInfo struct {
	Slug, Name    string
	CreatedAt     time.Time
	SeededAt      *time.Time
	Conversations int
}

// SandboxInfo reads a sandbox; ErrNotSandbox when workspaceID is none.
func (s *Store) SandboxInfo(ctx context.Context, workspaceID string) (SandboxInfo, error) {
	var info SandboxInfo
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT slug,name,created_at,sandbox_seeded_at,
			(SELECT count(*) FROM conversations WHERE workspace_id=$1)
			FROM workspaces WHERE id=$1 AND sandbox_of IS NOT NULL`, workspaceID).
			Scan(&info.Slug, &info.Name, &info.CreatedAt, &info.SeededAt, &info.Conversations)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return SandboxInfo{}, ErrNotSandbox
	}
	if err != nil {
		return SandboxInfo{}, fmt.Errorf("read sandbox: %w", err)
	}
	return info, nil
}
