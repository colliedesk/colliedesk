package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// A help center takes requests while its request channel (type help_center_request) is on: the channel
// is the one truth of the switch, whether Settings → Help center, Settings → Channels, the API, MCP or
// a Freshdesk import turned it on (docs/internals/help-center.md, "Requests").

// What CarryOverHelpCenterRequestForm did.
const (
	// RequestFormTurnedOn: the primary help center had no request channel; one was added, on.
	RequestFormTurnedOn = "turned_on"
	// RequestFormAlreadySet: it had one, on or off, and it was kept as it is.
	RequestFormAlreadySet = "already_set"
	// RequestFormNeedsEmail: the server sends no email, so nothing was added.
	RequestFormNeedsEmail = "needs_email"
)

// helpCenterRequestType is the request channel's type.
const helpCenterRequestType = channels.Type(domain.ChannelHelpCenterRequest)

// helpCenterRequestChannel finds the live request channel of help center helpCenterID (an id, never ""),
// locking its row when lock is set.
func helpCenterRequestChannel(ctx context.Context, tx pgx.Tx, workspaceID, helpCenterID string, lock bool) (id string, enabled, found bool, err error) {
	query := `SELECT id::text,enabled FROM channels WHERE workspace_id=$1 AND type=$2 AND help_center_id=$3 AND deleted_at IS NULL`
	if lock {
		query += ` FOR UPDATE`
	}
	err = tx.QueryRow(ctx, query, workspaceID, string(helpCenterRequestType), helpCenterID).Scan(&id, &enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, false, nil
	}
	if err != nil {
		return "", false, false, fmt.Errorf("find the help center's request channel: %w", err)
	}
	return id, enabled, true, nil
}

// HelpCenterRequestFormOn reports, in tx, whether help center helpCenterID ("" the primary) takes
// requests now: its request channel is live and on.
func HelpCenterRequestFormOn(ctx context.Context, tx pgx.Tx, workspaceID, helpCenterID string) (bool, error) {
	target, err := resolveHelpCenter(ctx, tx, workspaceID, helpCenterID, false)
	if err != nil || target == "" {
		return false, err
	}
	_, enabled, found, err := helpCenterRequestChannel(ctx, tx, workspaceID, target, false)
	return found && enabled, err
}

// CarryOverHelpCenterRequestForm turns on the primary help center's request form for an import whose old
// portal had one, in tx: only where the primary has no request channel yet. One it has, on or off, is
// kept (an admin who turned it off decided). canMail says the server sends email: a form whose
// confirmation emails cannot go is never turned on.
func CarryOverHelpCenterRequestForm(ctx context.Context, tx pgx.Tx, workspaceID string, canMail bool) (string, error) {
	if err := lockChannelType(ctx, tx, workspaceID, helpCenterRequestType); err != nil {
		return "", err
	}
	primary, err := resolveHelpCenter(ctx, tx, workspaceID, "", true)
	if err != nil {
		return "", err
	}
	_, _, found, err := helpCenterRequestChannel(ctx, tx, workspaceID, primary, true)
	switch {
	case err != nil:
		return "", err
	case found:
		return RequestFormAlreadySet, nil
	case !canMail:
		return RequestFormNeedsEmail, nil
	}
	if _, err := setHelpCenterRequestForm(ctx, tx, workspaceID, primary, true, ChannelActor{}); err != nil {
		return "", err
	}
	return RequestFormTurnedOn, nil
}

// SetHelpCenterRequestForm turns help center helpCenterID's request form on or off, adding its request
// channel the first time. canMail says the server sends email: turning it on without is refused with
// domain.ErrRequestFormNeedsEmail. An unknown or deleted help center is domain.ErrHelpCenterNotFound.
func (s *Store) SetHelpCenterRequestForm(ctx context.Context, workspaceID, helpCenterID string, on, canMail bool, actor ChannelActor) error {
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (bool, error) {
		return s.SetHelpCenterRequestFormTx(ctx, tx, workspaceID, helpCenterID, on, canMail, actor)
	})
	return err
}

// SetHelpCenterRequestFormTx is SetHelpCenterRequestForm inside tx; it reports whether anything changed.
func (s *Store) SetHelpCenterRequestFormTx(ctx context.Context, tx pgx.Tx, workspaceID, helpCenterID string, on, canMail bool, actor ChannelActor) (bool, error) {
	if on && !canMail {
		return false, domain.ErrRequestFormNeedsEmail
	}
	// The type lock first, then the help center's row, as every channel write takes them.
	if err := lockChannelType(ctx, tx, workspaceID, helpCenterRequestType); err != nil {
		return false, err
	}
	target, err := resolveHelpCenter(ctx, tx, workspaceID, helpCenterID, helpCenterID == "")
	if err != nil {
		return false, err
	}
	if target == "" {
		return false, domain.ErrHelpCenterNotFound
	}
	// The help center's row is held until commit, so a delete waits and then sees the channel.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM help_centers WHERE workspace_id=$1 AND id=$2 FOR SHARE`, workspaceID, target); err != nil {
		return false, fmt.Errorf("hold the help center: %w", err)
	}
	return setHelpCenterRequestForm(ctx, tx, workspaceID, target, on, actor)
}

// setHelpCenterRequestForm adds help center helpCenterID's request channel, on or off, or turns the one
// it has on or off, recording each change in the channel's history. The caller holds the type lock.
func setHelpCenterRequestForm(ctx context.Context, tx pgx.Tx, workspaceID, helpCenterID string, on bool, actor ChannelActor) (bool, error) {
	id, enabled, found, err := helpCenterRequestChannel(ctx, tx, workspaceID, helpCenterID, true)
	if err != nil {
		return false, err
	}
	if found {
		if enabled == on {
			return false, nil
		}
		current := channels.Channel{ID: id, WorkspaceID: workspaceID, Type: helpCenterRequestType, HelpCenterID: helpCenterID, Enabled: enabled}
		return true, setChannelEnabled(ctx, tx, current, on, actor)
	}
	if !on {
		return false, nil
	}
	var title string
	var primary bool
	if err := tx.QueryRow(ctx, `SELECT COALESCE(NULLIF(btrim(name),''),NULLIF(btrim(title),''),''),primary_help_center FROM help_centers WHERE workspace_id=$1 AND id=$2`,
		workspaceID, helpCenterID).Scan(&title, &primary); err != nil {
		return false, fmt.Errorf("read the help center's name: %w", err)
	}
	base := "Help center requests"
	if !primary && title != "" {
		base = strings.Join(strings.Fields(channelNameControls.ReplaceAllString(title, " ")), " ")
		base = string([]rune(base)[:min(len([]rune(base)), 80-len(" requests"))]) + " requests"
	}
	name, err := freeName(ctx, tx, workspaceID, helpCenterRequestType, base)
	if err != nil {
		return false, err
	}
	channel := channels.Channel{WorkspaceID: workspaceID, Type: helpCenterRequestType, Name: name, HelpCenterID: helpCenterID, Enabled: true}
	if err := tx.QueryRow(ctx, `INSERT INTO channels(workspace_id,type,name,is_default,help_center_id,created_by_agent_id)
		VALUES($1,$2,$3,NOT EXISTS (SELECT 1 FROM channels WHERE workspace_id=$1 AND type=$2 AND is_default),$4,NULLIF($5,'')::uuid) RETURNING id::text`,
		workspaceID, string(helpCenterRequestType), name, helpCenterID, actor.AgentID).Scan(&channel.ID); err != nil {
		return false, channelWriteError(err)
	}
	if err := insertChannelEvent(ctx, tx, channel, "added", actor, map[string]any{"help_center_id": helpCenterID}); err != nil {
		return false, err
	}
	// Every page of the help center links the request pages now.
	return true, bumpKB(ctx, tx, workspaceID)
}

// setChannelEnabled turns a live channel on or off and records it. A help center's request channel
// changes the links every page of its help center shows, so it bumps the content version too.
func setChannelEnabled(ctx context.Context, tx pgx.Tx, current channels.Channel, enabled bool, actor ChannelActor) error {
	if _, err := tx.Exec(ctx, `UPDATE channels SET enabled=$3,disabled_at=CASE WHEN $3 THEN NULL ELSE now() END,
		disabled_by_agent_id=CASE WHEN $3 THEN NULL ELSE NULLIF($4,'')::uuid END,updated_at=now() WHERE workspace_id=$1 AND id=$2`,
		current.WorkspaceID, current.ID, enabled, actor.AgentID); err != nil {
		return fmt.Errorf("turn channel on or off: %w", err)
	}
	kind := "disabled"
	if enabled {
		kind = "enabled"
	}
	if err := insertChannelEvent(ctx, tx, current, kind, actor, nil); err != nil {
		return err
	}
	if current.Type == helpCenterRequestType {
		return bumpKB(ctx, tx, current.WorkspaceID)
	}
	return nil
}

// HelpCenterSiteIn reads, in tx, what the address of help center helpCenterID is made of: the
// workspace's slug, its handle and the active custom domains of it and of the primary.
func HelpCenterSiteIn(ctx context.Context, tx pgx.Tx, workspaceID, helpCenterID string) (domain.HelpCenterSite, bool, error) {
	site := domain.HelpCenterSite{WorkspaceID: workspaceID}
	err := tx.QueryRow(ctx, `SELECT w.slug, h.id::text, h.primary_help_center, COALESCE(h.handle,''), COALESCE(d.hostname,''), COALESCE(pd.hostname,'')
		FROM help_centers h JOIN workspaces w ON w.id=h.workspace_id
		JOIN help_centers p ON p.workspace_id=h.workspace_id AND p.primary_help_center
		LEFT JOIN help_center_domains d ON d.workspace_id=h.workspace_id AND d.help_center_id=h.id AND d.status='active'
		LEFT JOIN help_center_domains pd ON pd.workspace_id=h.workspace_id AND pd.help_center_id=p.id AND pd.status='active'
		WHERE h.workspace_id=$1 AND h.id=$2 AND h.deleted_at IS NULL`, workspaceID, helpCenterID).
		Scan(&site.Slug, &site.HelpCenterID, &site.Primary, &site.Handle, &site.CustomHost, &site.PrimaryHost)
	if errors.Is(err, pgx.ErrNoRows) {
		return site, false, nil
	}
	if err != nil {
		return site, false, fmt.Errorf("read the help center's address: %w", err)
	}
	return site, true, nil
}
