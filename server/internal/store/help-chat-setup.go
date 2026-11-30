package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// What Settings → Help chat reads and changes of the help center and the help chat channels, in the
// caller's transaction (GET /api/v1/help-chat, PUT /api/v1/help-chat/live).

// LockHelpChatsIn takes the help chat type's lock in the caller's transaction, the lock adding a channel
// takes: turning the chat on finds or adds the channel under it, so two at once add one channel. It
// comes before any help center row, as adding a channel takes them (lockChannelType, servedHelpCenter).
func LockHelpChatsIn(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	return lockChannelType(ctx, tx, workspaceID, channels.Type(domain.ChannelHelpChat))
}

// HelpChatChannel is a help chat channel as Settings → Help chat lists them to pick one.
type HelpChatChannel struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Enabled        bool   `json:"enabled"`
	IsDefault      bool   `json:"is_default"`
	HelpCenterName string `json:"help_center_name"`
}

// HelpChatChannelsIn lists the workspace's live help chat channels, oldest first, with the help center
// each answers on (the primary's for one that names none), by its name, else its title ("" for a
// primary that has neither: its pages show the workspace's name).
func HelpChatChannelsIn(ctx context.Context, tx pgx.Tx, workspaceID string) ([]HelpChatChannel, error) {
	rows, err := tx.Query(ctx, `SELECT c.id::text,c.name,c.enabled,c.is_default,COALESCE(NULLIF(h.name,''),h.title,'')
		FROM channels c LEFT JOIN help_centers h ON h.workspace_id=c.workspace_id
			AND (h.id=c.help_center_id OR (c.help_center_id IS NULL AND h.primary_help_center))
		WHERE c.workspace_id=$1 AND c.type=$2 AND c.deleted_at IS NULL ORDER BY c.created_at,c.id`, workspaceID, domain.ChannelHelpChat)
	if err != nil {
		return nil, fmt.Errorf("list help chats: %w", err)
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (HelpChatChannel, error) {
		var c HelpChatChannel
		err := row.Scan(&c.ID, &c.Name, &c.Enabled, &c.IsDefault, &c.HelpCenterName)
		return c, err
	})
	if list == nil {
		list = []HelpChatChannel{}
	}
	return list, err
}

// HelpChatChannelIn reads a live help chat channel of the workspace: id, else the default one; found is
// false when there is none (or id names a channel of another type, removed, or of no channel here).
func (s *Store) HelpChatChannelIn(ctx context.Context, tx pgx.Tx, workspaceID, id string) (channels.Channel, bool, error) {
	if id == "" {
		return s.defaultChannelOfType(ctx, tx, workspaceID, channels.Type(domain.ChannelHelpChat))
	}
	if !savedReplyID.MatchString(id) {
		return channels.Channel{}, false, nil
	}
	channel, err := s.channelByID(ctx, tx, workspaceID, id)
	if errors.Is(err, channels.ErrNotFound) {
		return channels.Channel{}, false, nil
	}
	if err != nil {
		return channels.Channel{}, false, err
	}
	return channel, channel.Type == channels.Type(domain.ChannelHelpChat) && channel.DeletedAt == nil, nil
}

// HelpChatHelpCenterIn reads the help center a help chat answers on: helpCenterID, "" the primary (made,
// off, when the workspace has none), with every language it shows, the primary first.
func HelpChatHelpCenterIn(ctx context.Context, tx pgx.Tx, workspaceID, helpCenterID string) (domain.HelpCenterSummary, []string, error) {
	id, err := resolveHelpCenter(ctx, tx, workspaceID, helpCenterID, true)
	if err != nil {
		return domain.HelpCenterSummary{}, nil, err
	}
	center, err := readHelpCenterSummary(ctx, tx, workspaceID, id)
	if err != nil {
		return domain.HelpCenterSummary{}, nil, err
	}
	rows, err := tx.Query(ctx, `SELECT locale FROM help_center_languages WHERE workspace_id=$1 AND help_center_id=$2 AND visible AND locale<>$3
		ORDER BY position,locale`, workspaceID, id, center.Locale)
	if err != nil {
		return domain.HelpCenterSummary{}, nil, err
	}
	others, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return center, append([]string{center.Locale}, others...), err
}

// SetHelpCenterEnabledIn turns a live help center of the workspace on or off; changed is false when it
// already was. Its pages show the change at once (bumpKB).
func SetHelpCenterEnabledIn(ctx context.Context, tx pgx.Tx, workspaceID, helpCenterID string, enabled bool) (changed bool, err error) {
	tag, err := tx.Exec(ctx, `UPDATE help_centers SET enabled=$3, updated_at=clock_timestamp()
		WHERE workspace_id=$1 AND id=$2 AND deleted_at IS NULL AND enabled<>$3`, workspaceID, helpCenterID, enabled)
	if err != nil {
		return false, fmt.Errorf("turn the help center on or off: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}
	return true, bumpKB(ctx, tx, workspaceID)
}

// MostReadKBArticlesIn orders the articles ids by how often the help center showed them in the 30 days
// before now, then the newest published first, and keeps limit of them.
func MostReadKBArticlesIn(ctx context.Context, tx pgx.Tx, workspaceID string, ids []string, now time.Time, limit int) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT a.id::text FROM kb_articles a
		LEFT JOIN (SELECT kb_article_id, sum(views) AS views FROM kb_article_views WHERE workspace_id=$1 AND day>=$3::date GROUP BY kb_article_id) v
			ON v.kb_article_id=a.id
		WHERE a.workspace_id=$1 AND a.id=ANY($2::uuid[])
		ORDER BY COALESCE(v.views,0) DESC, a.published_at DESC NULLS LAST, a.number LIMIT $4`,
		workspaceID, ids, now.UTC().AddDate(0, 0, -30), limit)
	if err != nil {
		return nil, fmt.Errorf("order the articles by views: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
