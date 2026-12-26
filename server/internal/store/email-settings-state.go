package store

import (
	"context"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// EmailChannelForwarding is one email channel of the workspace and whether customer mail has arrived
// through its support mailbox (the rule Delivery.Forwarded follows). OldHelpDesk is set for a channel added
// before an import that finished and was not undone: its mail was the old help desk's.
type EmailChannelForwarding struct {
	ChannelID, Name, SupportAddress, HostedLocal string
	Enabled, Forwarded, OldHelpDesk              bool
	// Check is the channel's latest forwarding check.
	Check domain.ForwardingCheck
}

// EmailSettingsState is what an email channel's settings read besides the channel: the workspace's
// sending pause, whether it finished an import, every email channel with its forwarding, the default
// channel first, and the mail to the knowledge base address dropped over a cap lately.
type EmailSettingsState struct {
	Pause    *domain.EmailPause
	Imported bool
	Channels []EmailChannelForwarding
	// KBDrops is never nil.
	KBDrops []domain.KBEmailDrop
}

// EmailSettingsState reads it in one query, so the settings cost no extra round trip per channel.
func (s *Store) EmailSettingsState(ctx context.Context, workspaceID string) (EmailSettingsState, error) {
	state, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (EmailSettingsState, error) {
		rows, err := tx.Query(ctx, `SELECT w.email_paused_at,w.email_pause_reason,`+importFinished+`,`+kbEmailDropsJSON+`,
				ch.id::text,ch.name,ec.support_address,ec.hosted_local,ch.enabled,`+forwardedRule("ch.id")+`,`+importFinishedAfter("ch.created_at")+`,ec.forwarding_check_sent_at,
				(SELECT e.received_at FROM channel_inbound_events e WHERE e.workspace_id=$1 AND e.channel_id=ch.id
					AND (e.drop_reason='forwarding_check' OR e.message_id IS NOT NULL AND NOT COALESCE((e.raw->>'direct')::boolean,false))
					AND e.raw->>'support_address'=ec.support_address AND e.received_at>=ec.forwarding_check_sent_at ORDER BY e.received_at LIMIT 1)
			FROM workspaces w
			LEFT JOIN (channels ch JOIN email_channels ec ON ec.workspace_id=ch.workspace_id AND ec.channel_id=ch.id)
				ON ch.workspace_id=w.id AND ch.type='email' AND ch.deleted_at IS NULL
			WHERE w.id=$1
			ORDER BY ch.is_default DESC,ch.created_at,ch.id`, workspaceID)
		if err != nil {
			return EmailSettingsState{}, err
		}
		defer rows.Close()
		var state EmailSettingsState
		for rows.Next() {
			var pausedAt *time.Time
			var reason, id, name, address, hostedLocal *string
			var enabled *bool
			var forwarded, oldHelpDesk bool
			var check domain.ForwardingCheck
			if err := rows.Scan(&pausedAt, &reason, &state.Imported, &state.KBDrops, &id, &name, &address, &hostedLocal, &enabled, &forwarded, &oldHelpDesk, &check.SentAt, &check.ArrivedAt); err != nil {
				return EmailSettingsState{}, err
			}
			if pausedAt != nil && reason != nil {
				state.Pause = &domain.EmailPause{PausedAt: pausedAt.UTC(), Reason: *reason}
			}
			if id != nil {
				state.Channels = append(state.Channels, EmailChannelForwarding{ChannelID: *id, Name: *name, SupportAddress: *address, HostedLocal: deref(hostedLocal), Enabled: *enabled, Forwarded: forwarded, OldHelpDesk: oldHelpDesk,
					Check: domain.ForwardingCheck{SentAt: domain.UTCOptional(check.SentAt), ArrivedAt: domain.UTCOptional(check.ArrivedAt)}})
			}
		}
		for index := range state.KBDrops {
			drop := &state.KBDrops[index]
			drop.FirstAt, drop.LastAt = drop.FirstAt.UTC(), drop.LastAt.UTC()
		}
		if state.KBDrops == nil {
			state.KBDrops = []domain.KBEmailDrop{}
		}
		return state, rows.Err()
	})
	if err != nil {
		return EmailSettingsState{}, fmt.Errorf("read email settings state: %w", err)
	}
	return state, nil
}
