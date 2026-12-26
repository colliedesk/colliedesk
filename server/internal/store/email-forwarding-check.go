package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// ForwardingCheckCodeTx is the code the channel's forwarding checks carry; empty when none was made for its
// current support address.
func ForwardingCheckCodeTx(ctx context.Context, tx pgx.Tx, workspaceID, channelID string) (string, error) {
	var code string
	err := tx.QueryRow(ctx, `SELECT COALESCE(forwarding_check_code,'') FROM email_channels WHERE workspace_id=$1 AND channel_id=$2::uuid`, workspaceID, channelID).Scan(&code)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("read forwarding check: %w", err)
	}
	return code, nil
}

// StartForwardingCheck returns the code of the channel's checks, making it proposed when it has none. It is
// kept before the message leaves, so a message that comes back at once is known.
// ErrEmailChannelMissing when the channel is gone or its support address is no longer supportAddress.
func (s *Store) StartForwardingCheck(ctx context.Context, workspaceID, channelID, supportAddress, proposed string) (string, error) {
	code, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (string, error) {
		var code string
		err := tx.QueryRow(ctx, `UPDATE email_channels SET forwarding_check_code=COALESCE(forwarding_check_code,$4)
			WHERE workspace_id=$1 AND channel_id=$2::uuid AND support_address=$3 RETURNING forwarding_check_code`, workspaceID, channelID, supportAddress, proposed).Scan(&code)
		return code, err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrEmailChannelMissing
	}
	if err != nil {
		return "", fmt.Errorf("start forwarding check: %w", err)
	}
	return code, nil
}

// SaveForwardingCheckSent records when the latest check left; a check of an address changed meanwhile is not
// the channel's any more and is not recorded.
func (s *Store) SaveForwardingCheckSent(ctx context.Context, workspaceID, channelID, code string, at time.Time) error {
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		_, err := tx.Exec(ctx, `UPDATE email_channels SET forwarding_check_sent_at=$4 WHERE workspace_id=$1 AND channel_id=$2::uuid AND forwarding_check_code=$3`,
			workspaceID, channelID, code, at)
		return struct{}{}, err
	})
	if err != nil {
		return fmt.Errorf("save forwarding check: %w", err)
	}
	return nil
}
