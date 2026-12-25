package sandbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// ErrBusy: the sandbox is being filled or reset by another request.
var ErrBusy = errors.New("the sandbox is being filled")

// trash is how a storage that keeps a directory per workspace removes one whole.
type trash interface {
	Trash(ctx context.Context, workspaceID string, now time.Time) (undo func() error, found bool, err error)
	ListTrash(ctx context.Context) ([]attachments.TrashEntry, error)
	RemoveTrash(ctx context.Context, entry attachments.TrashEntry) error
}

// claim keeps two requests from filling one sandbox at once and bounds the fill: the server's handlers
// run it on a context that does not end with their request. The work it covers uses one connection at a
// time, so fills that start together never take the whole pool while each waits for one more.
func (s *Service) claim(ctx context.Context, workspaceID string) (context.Context, func(), error) {
	timeout := s.Timeout
	if timeout == 0 {
		timeout = time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	// The claim outlives the fill, so it ends by itself only when this process died.
	release, err := store.NewWithDB(s.DB).ClaimSandboxFill(ctx, workspaceID, timeout+time.Minute)
	if errors.Is(err, store.ErrSandboxFilling) {
		err = ErrBusy
	}
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return ctx, func() { release(); cancel() }, nil
}

// Seed writes the sample work into a new, empty sandbox, some of it assigned to the member with email.
func (s *Service) Seed(ctx context.Context, workspaceID, email string) error {
	ctx, release, err := s.claim(ctx, workspaceID)
	if err != nil {
		return err
	}
	defer release()
	return s.seed(ctx, workspaceID, email)
}

// Reset empties a sandbox and writes the sample work again. Members, roles, tokens and settings stay.
// store.ErrNotSandbox for every other workspace.
func (s *Service) Reset(ctx context.Context, workspaceID, email string) error {
	ctx, release, err := s.claim(ctx, workspaceID)
	if err != nil {
		return err
	}
	defer release()
	keys, err := store.NewWithDB(s.DB).ResetSandbox(ctx, workspaceID)
	if err != nil {
		return err
	}
	if s.Storage != nil {
		for _, key := range keys {
			// The rows are gone already: a file that stays costs space, not the reset.
			if err := store.DiscardObject(ctx, s.DB, s.Storage, workspaceID, key); err != nil {
				slog.Warn("sandbox file not removed", "workspace_id", workspaceID, "error", err)
			}
		}
	}
	return s.seed(ctx, workspaceID, email)
}

// Delete removes the sandbox of parentID with its files. Nothing happens when sandboxID is no sandbox of
// parentID, one already deleted included.
func (s *Service) Delete(ctx context.Context, sandboxID, parentID string) error {
	files, hasTrash := s.Storage.(trash)
	var undo func() error
	deleted, err := store.NewWithDB(s.DB).DeleteSandbox(ctx, sandboxID, parentID, func() error {
		if !hasTrash {
			return nil
		}
		var err error
		undo, _, err = files.Trash(ctx, sandboxID, time.Now().UTC())
		return err
	})
	if err != nil {
		if undo != nil {
			err = errors.Join(err, undo())
		}
		return err
	}
	if !deleted || !hasTrash {
		return nil
	}
	// The sandbox held sample work: its files do not wait in the trash. What cannot be removed now, the
	// retention pass purges.
	if err := removeTrashed(ctx, files, sandboxID); err != nil {
		slog.Warn("sandbox files left in the trash", "workspace_id", sandboxID, "error", err)
	}
	return nil
}

func removeTrashed(ctx context.Context, files trash, workspaceID string) error {
	entries, err := files.ListTrash(ctx)
	if err != nil {
		return fmt.Errorf("list trash: %w", err)
	}
	for _, entry := range entries {
		if entry.WorkspaceID == workspaceID {
			if err := files.RemoveTrash(ctx, entry); err != nil {
				return err
			}
		}
	}
	return nil
}
