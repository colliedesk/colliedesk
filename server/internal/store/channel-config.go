package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ChannelInput is a change of a channel: each field set is changed, the others kept.
type ChannelInput struct {
	Name    *string
	Enabled *bool
	// Config is the type's own configuration (its schema in contracts/openapi.yaml).
	Config json.RawMessage
	// Settings replace the rules the channel stores over its type's defaults.
	Settings json.RawMessage
	// IsDefault, true, makes the channel its type's default; the one that was loses it. A type keeps
	// a default while it has a channel, so false is refused: make another channel the default.
	IsDefault *bool
	// ProcessingPaused pauses (true) or resumes (false) the channel's processing; only a type whose
	// messages wait in the journal (Async) can be paused.
	ProcessingPaused *bool
	// HelpCenterID names the help center a help chat or web form serves: "" (or the primary's id)
	// serves the primary. Another type is refused.
	HelpCenterID *string
}

// servedHelpCenter checks the help center a channel of the type is to serve and returns what the
// channel stores: "" for the primary. It holds the help center's row (FOR SHARE) until the caller
// commits, so a delete of the help center waits for it, and then sees the channel.
func servedHelpCenter(ctx context.Context, tx pgx.Tx, workspaceID string, kind channels.Type, id string) (string, error) {
	field := func(message string) error {
		return &channels.FieldError{Fields: map[string]string{"help_center_id": message}, Message: "Check the help center."}
	}
	if kind == helpCenterRequestType {
		return "", field("A help center's request channel serves its own help center and cannot move: turn requests on for another help center with request_form on PATCH /api/v1/help-centers/{id}.")
	}
	if !servesHelpCenter(kind) {
		return "", field("Only a help chat or a web form serves a help center.")
	}
	if id == "" {
		return "", nil
	}
	if !savedReplyID.MatchString(id) {
		return "", field("No help center of this workspace has this id: GET /api/v1/help-centers lists them.")
	}
	var primary bool
	err := tx.QueryRow(ctx, `SELECT primary_help_center FROM help_centers WHERE workspace_id=$1 AND id=$2 AND deleted_at IS NULL FOR SHARE`,
		workspaceID, id).Scan(&primary)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", field("No help center of this workspace has this id: GET /api/v1/help-centers lists them.")
	}
	if err != nil {
		return "", fmt.Errorf("check the channel's help center: %w", err)
	}
	if primary {
		return "", nil
	}
	return id, nil
}

// nameTaken returns the live channel of the type that has the name (whatever its case), other than
// except; the caller holds lockChannelType, so the answer stays true until it commits.
func nameTaken(ctx context.Context, tx pgx.Tx, workspaceID string, kind channels.Type, name, except string) error {
	var taken channels.NameTakenError
	err := tx.QueryRow(ctx, `SELECT id::text,name FROM channels WHERE workspace_id=$1 AND type=$2 AND deleted_at IS NULL AND lower(name)=lower($3) AND id::text<>$4`,
		workspaceID, string(kind), name, except).Scan(&taken.ChannelID, &taken.ChannelName)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check channel name: %w", err)
	}
	return &taken
}

// freeName is base, or base with the first number from 2 that no live channel of the type has.
func freeName(ctx context.Context, tx pgx.Tx, workspaceID string, kind channels.Type, base string) (string, error) {
	for n := 1; ; n++ {
		name := base
		if n > 1 {
			suffix := fmt.Sprintf(" %d", n)
			name = string([]rune(base)[:min(len([]rune(base)), 80-len(suffix))]) + suffix
		}
		err := nameTaken(ctx, tx, workspaceID, kind, name, "")
		var taken *channels.NameTakenError
		if !errors.As(err, &taken) {
			return name, err
		}
	}
}

var channelNameControls = regexp.MustCompile(`[\x00-\x1f\x7f]`)

func validChannelName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 80 || channelNameControls.MatchString(name) {
		return "", &channels.FieldError{Fields: map[string]string{"name": "Use 1 to 80 characters, without line breaks."}, Message: "Check the channel name."}
	}
	return name, nil
}

func (s *Store) adapterOf(kind channels.Type) (channels.Adapter, error) {
	if s.channels == nil {
		return nil, channels.ErrNoRegistry
	}
	adapter, ok := s.channels.Adapter(kind)
	if !ok {
		return nil, channels.ErrUnknownType
	}
	return adapter, nil
}

// validSettings checks stored settings decode over the type's defaults.
// numberSeriesExists refuses settings that number a channel's conversations in a series the workspace
// does not have.
func numberSeriesExists(ctx context.Context, tx pgx.Tx, workspaceID string, definition channels.Definition, settings json.RawMessage) error {
	merged, err := definition.Defaults.Merge(settings)
	if err != nil || merged.NumberSeries == "" || merged.NumberSeries == DefaultNumberSeries {
		return nil
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM conversation_number_series WHERE workspace_id=$1 AND series=$2)`, workspaceID, merged.NumberSeries).Scan(&exists); err != nil {
		return fmt.Errorf("find number series: %w", err)
	}
	if !exists {
		return &channels.FieldError{Fields: map[string]string{"settings.number_series": "This workspace has no such number series: add it first."},
			Message: "Check the channel settings."}
	}
	return nil
}

// autoCloseHours is the auto_close_hours of settings over the type's defaults (0: never), which
// validSettings checked.
func autoCloseHours(definition channels.Definition, settings json.RawMessage) int {
	merged, err := definition.Defaults.Merge(settings)
	if err != nil || merged.AutoCloseHours == nil {
		return 0
	}
	return *merged.AutoCloseHours
}

func validSettings(definition channels.Definition, settings json.RawMessage) (json.RawMessage, error) {
	if len(settings) == 0 {
		return json.RawMessage(`{}`), nil
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(settings, &object); err != nil {
		return nil, &channels.FieldError{Fields: map[string]string{"settings": "Settings must be a JSON object."}, Message: "Check the channel settings."}
	}
	merged, err := definition.Defaults.Merge(settings)
	if err != nil {
		return nil, &channels.FieldError{Fields: map[string]string{"settings": err.Error()}, Message: "Check the channel settings."}
	}
	if every := merged.Notices.UnmatchedEverySeconds; every != nil && (*every < 0 || *every > 86400) {
		return nil, &channels.FieldError{Fields: map[string]string{"settings.notices.unmatched_every_seconds": "Use 0 to 86400 seconds."},
			Message: "Check the channel settings."}
	}
	if hours := merged.AutoCloseHours; hours != nil && (*hours < 0 || *hours > 720) {
		return nil, &channels.FieldError{Fields: map[string]string{"settings.auto_close_hours": "Use 0 (never) to 720 hours."},
			Message: "Check the channel settings."}
	}
	if every := merged.Notices.HelpEverySeconds; every != nil && (*every < 0 || *every > 86400) {
		return nil, &channels.FieldError{Fields: map[string]string{"settings.notices.help_every_seconds": "Use 0 to 86400 seconds."},
			Message: "Check the channel settings."}
	}
	for kind, text := range map[string]string{channels.NoticeReceived: merged.Notices.Received, channels.NoticeUnmatched: merged.Notices.Unmatched,
		channels.NoticeAskConfirm: merged.Notices.AskConfirm, channels.NoticeCancelled: merged.Notices.Cancelled, channels.NoticeExpired: merged.Notices.Expired,
		channels.NoticeReopenNotFound: merged.Notices.ReopenNotFound, channels.NoticeReopenLegacy: merged.Notices.ReopenLegacy,
		channels.NoticeReopened: merged.Notices.Reopened, channels.NoticeReopenNoted: merged.Notices.ReopenNoted, channels.NoticeHelp: merged.Notices.Help,
		channels.NoticeStatusPending: merged.Notices.StatusPending, channels.NoticeStatusResolved: merged.Notices.StatusResolved,
		channels.NoticeStatusClosed: merged.Notices.StatusClosed} {
		if placeholder := channels.UnknownPlaceholder(kind, text); placeholder != "" {
			return nil, &channels.FieldError{Fields: map[string]string{"settings.notices." + kind: "This notice cannot fill " + placeholder + "."},
				Message: "Check the channel settings."}
		}
	}
	for key, command := range merged.Commands {
		if command.Action != "" && command.Action != channels.ActionOpen && command.Action != channels.ActionCancel && command.Action != channels.ActionReopen &&
			command.Action != channels.ActionConfirm && command.Action != channels.ActionHelp {
			return nil, &channels.FieldError{Fields: map[string]string{"settings.commands." + key + ".action": "Use open, cancel, reopen, confirm or help."},
				Message: "Check the channel settings."}
		}
		if placeholder := channels.UnknownPlaceholder(channels.NoticeAskDescription, command.AskDescription); placeholder != "" {
			return nil, &channels.FieldError{Fields: map[string]string{"settings.commands." + key + ".ask_description": "This notice cannot fill " + placeholder + "."},
				Message: "Check the channel settings."}
		}
		if command.Match != "" && command.Match != channels.MatchFuzzy && command.Match != channels.MatchWords && command.Match != channels.MatchExact {
			return nil, &channels.FieldError{Fields: map[string]string{"settings.commands." + key + ".match": "Use fuzzy, words or exact, or leave it out."},
				Message: "Check the channel settings."}
		}
	}
	for key, scope := range merged.Scopes {
		known := false
		for _, declared := range definition.Scopes {
			known = known || declared == key
		}
		if !known {
			return nil, &channels.FieldError{Fields: map[string]string{"settings.scopes." + key: "This channel has no such kind of conversation."},
				Message: "Check the channel settings."}
		}
		if scope.Mode != "" && scope.Mode != channels.ModeAll && scope.Mode != channels.ModeCommands {
			return nil, &channels.FieldError{Fields: map[string]string{"settings.scopes." + key + ".mode": "Use all or commands."},
				Message: "Check the channel settings."}
		}
		if scope.Unmatched != "" && scope.Unmatched != channels.UnmatchedJoinOpen && scope.Unmatched != channels.UnmatchedNotice {
			return nil, &channels.FieldError{Fields: map[string]string{"settings.scopes." + key + ".unmatched": "Use join_open or notice, or leave it out."},
				Message: "Check the channel settings."}
		}
		// Where several customers write (a group), a notice would answer everyone's chatter.
		if scope.Unmatched == channels.UnmatchedNotice && slices.Contains(definition.SharedScopes, key) {
			return nil, &channels.FieldError{Fields: map[string]string{"settings.scopes." + key + ".unmatched": "A notice answers one customer: use join_open here, or leave it out."},
				Message: "Check the channel settings."}
		}
		if scope.Gather != nil && (scope.Gather.PreCommandSeconds < 0 || scope.Gather.PreCommandSeconds > 3600) {
			return nil, &channels.FieldError{Fields: map[string]string{"settings.scopes." + key + ".gather.pre_command_seconds": "Use 0 to 3600 seconds."},
				Message: "Check the channel settings."}
		}
		if scope.Gather != nil && (scope.Gather.ConfirmSeconds < 0 || scope.Gather.ConfirmSeconds > 3600) {
			return nil, &channels.FieldError{Fields: map[string]string{"settings.scopes." + key + ".gather.confirm_seconds": "Use 0 to 3600 seconds."},
				Message: "Check the channel settings."}
		}
		if limits := scope.RateLimits; limits != nil && (limits.PerSender < 0 || limits.PerSender > 10000 || limits.WindowSeconds < 0 || limits.WindowSeconds > 86400) {
			return nil, &channels.FieldError{Fields: map[string]string{"settings.scopes." + key + ".rate_limits": "Use 0 to 10000 messages in 0 to 86400 seconds."},
				Message: "Check the channel settings."}
		}
		if scope.Gather != nil && (scope.Gather.ExpireSeconds < 0 || scope.Gather.ExpireSeconds > 86400) {
			return nil, &channels.FieldError{Fields: map[string]string{"settings.scopes." + key + ".gather.expire_seconds": "Use 0 to 86400 seconds."},
				Message: "Check the channel settings."}
		}
	}
	return settings, nil
}

// CreateChannel adds a channel of a type with its configuration; the type's Validate and Save run in
// the same transaction, so a refused configuration leaves no channel.
func (s *Store) CreateChannel(ctx context.Context, workspaceID string, kind channels.Type, input ChannelInput, actor ChannelActor) (channels.Channel, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (channels.Channel, error) {
		return s.CreateChannelTx(ctx, tx, workspaceID, kind, input, actor)
	})
}

// CreateChannelPublic is CreateChannel answering the channel as GetChannelPublic shows it, read in the same
// transaction: once the channel is committed nothing is left to fail, so a client that goes away right
// after the commit still leaves an answer for its Idempotency-Key.
func (s *Store) CreateChannelPublic(ctx context.Context, workspaceID string, kind channels.Type, input ChannelInput, actor ChannelActor) (ChannelPublic, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (ChannelPublic, error) {
		channel, err := s.CreateChannelTx(ctx, tx, workspaceID, kind, input, actor)
		if err != nil {
			return ChannelPublic{}, err
		}
		return s.DescribeChannel(ctx, tx, channel)
	})
}

// CreateChannelTx is CreateChannel inside tx.
func (s *Store) CreateChannelTx(ctx context.Context, tx pgx.Tx, workspaceID string, kind channels.Type, input ChannelInput, actor ChannelActor) (channels.Channel, error) {
	adapter, err := s.adapterOf(kind)
	if err != nil {
		return channels.Channel{}, err
	}
	definition := adapter.Definition()
	if kind == helpCenterRequestType {
		return channels.Channel{}, &channels.FieldError{Fields: map[string]string{"type": "A help center's request channel is added by turning requests on for the help center."},
			Message: "Turn requests on with request_form on PATCH /api/v1/help-centers/{id} (Settings → Help center); it adds the help center's request channel."}
	}
	if err := lockChannelType(ctx, tx, workspaceID, kind); err != nil {
		return channels.Channel{}, err
	}
	var name string
	if input.Name != nil {
		if name, err = validChannelName(*input.Name); err != nil {
			return channels.Channel{}, err
		}
		if err := nameTaken(ctx, tx, workspaceID, kind, name, ""); err != nil {
			return channels.Channel{}, err
		}
	}
	if input.IsDefault != nil && !*input.IsDefault {
		return channels.Channel{}, notDefaultError()
	}
	settings, err := validSettings(definition, input.Settings)
	if err != nil {
		return channels.Channel{}, err
	}
	if err := numberSeriesExists(ctx, tx, workspaceID, definition, settings); err != nil {
		return channels.Channel{}, err
	}
	change, err := adapter.Config().Validate(ctx, tx, workspaceID, nil, input.Config)
	if err != nil {
		return channels.Channel{}, err
	}
	var helpCenterID string
	if input.HelpCenterID != nil {
		if helpCenterID, err = servedHelpCenter(ctx, tx, workspaceID, kind, *input.HelpCenterID); err != nil {
			return channels.Channel{}, err
		}
	}
	// The first live channel of a type is its default; asked for, a later one takes it over.
	current, hasDefault, err := s.defaultChannelOfType(ctx, tx, workspaceID, kind)
	if err != nil {
		return channels.Channel{}, err
	}
	if name == "" {
		// The first is called as its type; the next ones as the type proposes (an address), or with a number.
		base := definition.Name
		if hasDefault && change.Name != "" {
			base = change.Name
		}
		if name, err = validChannelName(base); err != nil {
			return channels.Channel{}, err
		}
		if name, err = freeName(ctx, tx, workspaceID, kind, name); err != nil {
			return channels.Channel{}, err
		}
	}
	makeDefault := !hasDefault || (input.IsDefault != nil && *input.IsDefault)
	if makeDefault && hasDefault {
		if _, err := tx.Exec(ctx, `UPDATE channels SET is_default=false,updated_at=now() WHERE workspace_id=$1 AND id=$2`, workspaceID, current.ID); err != nil {
			return channels.Channel{}, channelWriteError(err)
		}
	}
	enabled := input.Enabled == nil || *input.Enabled
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO channels(workspace_id,type,name,enabled,settings,external_account,created_by_agent_id,disabled_at,disabled_by_agent_id,is_default,auto_close_since,help_center_id)
		VALUES($1,$2,$3,$4,$5,$6,NULLIF($7,'')::uuid,CASE WHEN NOT $4 THEN now() END,CASE WHEN NOT $4 THEN NULLIF($7,'')::uuid END,$8,CASE WHEN $9 > 0 THEN now() END,NULLIF($10,'')::uuid) RETURNING id::text`,
		workspaceID, string(kind), name, enabled, settings, change.ExternalAccount, actor.AgentID, makeDefault, autoCloseHours(definition, settings), helpCenterID).Scan(&id)
	if err != nil {
		return channels.Channel{}, channelWriteError(err)
	}
	channel, err := s.channelByID(ctx, tx, workspaceID, id)
	if err != nil {
		return channels.Channel{}, err
	}
	event, err := adapter.Config().Save(ctx, tx, channel, change)
	if err != nil {
		return channels.Channel{}, err
	}
	detail := change.Detail
	if detail == nil {
		detail = event.Detail
	}
	if err := insertChannelEvent(ctx, tx, channel, "added", actor, detail); err != nil {
		return channels.Channel{}, err
	}
	if makeDefault && hasDefault {
		if err := insertChannelEvent(ctx, tx, channel, "default_changed", actor, map[string]any{"from": current.ID, "to": channel.ID}); err != nil {
			return channels.Channel{}, err
		}
	}
	return channel, nil
}

func notDefaultError() error {
	message := "A type keeps a default channel: make another channel the default instead."
	return &channels.FieldError{Fields: map[string]string{"is_default": message}, Message: message}
}

// makeDefault moves the type's default to the channel, recording it; nothing when it is the default.
// The caller holds lockChannelType. Two statements: one swapping both rows would trip the unique
// index, which is not deferrable.
func makeDefault(ctx context.Context, tx pgx.Tx, channel channels.Channel, actor ChannelActor) error {
	if channel.IsDefault {
		return nil
	}
	var from *string
	if err := tx.QueryRow(ctx, `UPDATE channels SET is_default=false,updated_at=now() WHERE workspace_id=$1 AND type=$2 AND is_default RETURNING id::text`,
		channel.WorkspaceID, string(channel.Type)).Scan(&from); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return channelWriteError(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE channels SET is_default=true,updated_at=now() WHERE workspace_id=$1 AND id=$2`, channel.WorkspaceID, channel.ID); err != nil {
		return channelWriteError(err)
	}
	return insertChannelEvent(ctx, tx, channel, "default_changed", actor, map[string]any{"from": from, "to": channel.ID})
}

// UpdateChannel renames a channel, turns it on or off, or changes its configuration or settings.
// Every route that changes a channel, its type's own included, comes here, so each change is
// validated, saved and recorded the same way.
func (s *Store) UpdateChannel(ctx context.Context, workspaceID, id string, input ChannelInput, actor ChannelActor) (channels.Channel, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (channels.Channel, error) {
		return s.UpdateChannelTx(ctx, tx, workspaceID, id, input, actor)
	})
}

// UpdateChannelTx is UpdateChannel inside tx.
func (s *Store) UpdateChannelTx(ctx context.Context, tx pgx.Tx, workspaceID, id string, input ChannelInput, actor ChannelActor) (channels.Channel, error) {
	current, err := s.channelByID(ctx, tx, workspaceID, id)
	if err != nil {
		return channels.Channel{}, err
	}
	// The type lock first, then the row, for every change: a rename, a new default and a type's own
	// settings (an email address) all take the type lock, and taking it after the row would deadlock
	// with a change that took it first.
	if err := lockChannelType(ctx, tx, workspaceID, current.Type); err != nil {
		return channels.Channel{}, err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM channels WHERE workspace_id=$1 AND id=$2::uuid FOR UPDATE`, workspaceID, id); err != nil {
		return channels.Channel{}, fmt.Errorf("lock channel: %w", err)
	}
	if current, err = s.channelByID(ctx, tx, workspaceID, id); err != nil {
		return channels.Channel{}, err
	}
	if !current.Live() {
		return channels.Channel{}, channels.ErrNotFound
	}
	if input.IsDefault != nil && !*input.IsDefault {
		return channels.Channel{}, notDefaultError()
	}
	adapter, err := s.adapterOf(current.Type)
	if err != nil {
		return channels.Channel{}, err
	}
	definition := adapter.Definition()
	if input.Name != nil {
		name, err := validChannelName(*input.Name)
		if err != nil {
			return channels.Channel{}, err
		}
		if name != current.Name {
			if err := nameTaken(ctx, tx, workspaceID, current.Type, name, id); err != nil {
				return channels.Channel{}, err
			}
			if _, err := tx.Exec(ctx, `UPDATE channels SET name=$3,updated_at=now() WHERE workspace_id=$1 AND id=$2`, workspaceID, id, name); err != nil {
				return channels.Channel{}, channelWriteError(err)
			}
			renamed := current
			renamed.Name = name
			if err := insertChannelEvent(ctx, tx, renamed, "renamed", actor, map[string]any{"from": current.Name, "to": name}); err != nil {
				return channels.Channel{}, err
			}
		}
	}
	if input.IsDefault != nil {
		if err := makeDefault(ctx, tx, current, actor); err != nil {
			return channels.Channel{}, err
		}
	}
	if input.Settings != nil {
		settings, err := validSettings(definition, input.Settings)
		if err != nil {
			return channels.Channel{}, err
		}
		if err := numberSeriesExists(ctx, tx, workspaceID, definition, settings); err != nil {
			return channels.Channel{}, err
		}
		// Closing by itself applies to what is resolved after it was turned on; changing its hours keeps that
		// time, turning it off clears it.
		if _, err := tx.Exec(ctx, `UPDATE channels SET settings=$3,updated_at=now(),
			auto_close_since=CASE WHEN $4 <= 0 THEN NULL ELSE COALESCE(auto_close_since,now()) END
			WHERE workspace_id=$1 AND id=$2`, workspaceID, id, settings, autoCloseHours(definition, settings)); err != nil {
			return channels.Channel{}, fmt.Errorf("save channel settings: %w", err)
		}
		if err := insertChannelEvent(ctx, tx, current, "config_changed", actor, map[string]any{"settings": true}); err != nil {
			return channels.Channel{}, err
		}
	}
	if input.Enabled != nil && *input.Enabled != current.Enabled {
		if err := setChannelEnabled(ctx, tx, current, *input.Enabled, actor); err != nil {
			return channels.Channel{}, err
		}
	}
	if input.ProcessingPaused != nil && *input.ProcessingPaused != (current.ProcessingPausedAt != nil) {
		if *input.ProcessingPaused && adapter.Inbound().Mode() != channels.Async {
			return channels.Channel{}, &channels.FieldError{Fields: map[string]string{"processing_paused": "This channel takes each message as it comes: it cannot be paused."},
				Message: "Check the channel."}
		}
		if _, err := tx.Exec(ctx, `UPDATE channels SET processing_paused_at=CASE WHEN $3 THEN now() END,processing_paused_by_agent_id=CASE WHEN $3 THEN NULLIF($4,'')::uuid END,
			updated_at=now() WHERE workspace_id=$1 AND id=$2`, workspaceID, id, *input.ProcessingPaused, actor.AgentID); err != nil {
			return channels.Channel{}, fmt.Errorf("pause or resume channel: %w", err)
		}
		kind := "resumed"
		if *input.ProcessingPaused {
			kind = "paused"
		}
		if err := insertChannelEvent(ctx, tx, current, kind, actor, nil); err != nil {
			return channels.Channel{}, err
		}
	}
	if input.HelpCenterID != nil {
		helpCenterID, err := servedHelpCenter(ctx, tx, workspaceID, current.Type, *input.HelpCenterID)
		if err != nil {
			return channels.Channel{}, err
		}
		if helpCenterID != current.HelpCenterID {
			if _, err := tx.Exec(ctx, `UPDATE channels SET help_center_id=NULLIF($3,'')::uuid,updated_at=now() WHERE workspace_id=$1 AND id=$2`,
				workspaceID, id, helpCenterID); err != nil {
				return channels.Channel{}, channelWriteError(err)
			}
			var to any
			if helpCenterID != "" {
				to = helpCenterID
			}
			if err := insertChannelEvent(ctx, tx, current, "config_changed", actor, map[string]any{"help_center_id": to}); err != nil {
				return channels.Channel{}, err
			}
		}
	}
	var change channels.ConfigChange
	if input.Config != nil {
		if change, err = adapter.Config().Validate(ctx, tx, workspaceID, &current, input.Config); err != nil {
			return channels.Channel{}, err
		}
		if change.ExternalAccount != nil {
			if _, err := tx.Exec(ctx, `UPDATE channels SET external_account=NULLIF($3,''),updated_at=now() WHERE workspace_id=$1 AND id=$2`,
				workspaceID, id, *change.ExternalAccount); err != nil {
				return channels.Channel{}, channelWriteError(err)
			}
		}
	}
	updated, err := s.channelByID(ctx, tx, workspaceID, id)
	if err != nil {
		return channels.Channel{}, err
	}
	// Save runs on every change, with no value when the configuration itself did not change, so a
	// type that keeps the channel's state in its own table (for older images) stays in step.
	change.ActorAgentID, change.ActorTokenID = actor.AgentID, actor.TokenID
	event, err := adapter.Config().Save(ctx, tx, updated, change)
	if err != nil {
		return channels.Channel{}, err
	}
	if change.Value != nil {
		kind := event.Kind
		if kind == "" {
			kind = "config_changed"
		}
		detail := change.Detail
		if detail == nil {
			detail = event.Detail
		}
		if _, err := tx.Exec(ctx, `UPDATE channels SET updated_at=now() WHERE workspace_id=$1 AND id=$2`, workspaceID, id); err != nil {
			return channels.Channel{}, fmt.Errorf("touch channel: %w", err)
		}
		if err := insertChannelEvent(ctx, tx, updated, kind, actor, detail); err != nil {
			return channels.Channel{}, err
		}
	}
	return s.channelByID(ctx, tx, workspaceID, id)
}

// RemoveChannel removes a channel: its type's rows and its secrets go, the row stays so its
// conversations keep its name. Adding the type again makes a new channel.
func (s *Store) RemoveChannel(ctx context.Context, workspaceID, id string, actor ChannelActor) error {
	after, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (func(context.Context), error) {
		return s.removeChannel(ctx, tx, workspaceID, id, actor)
	})
	if err == nil && after != nil {
		after(ctx)
	}
	return err
}

// RemoveChannelTx is RemoveChannel inside tx; what the type undoes outside (RemoveFollowUp) is the
// caller's to do.
func (s *Store) RemoveChannelTx(ctx context.Context, tx pgx.Tx, workspaceID, id string, actor ChannelActor) error {
	_, err := s.removeChannel(ctx, tx, workspaceID, id, actor)
	return err
}

func (s *Store) removeChannel(ctx context.Context, tx pgx.Tx, workspaceID, id string, actor ChannelActor) (func(context.Context), error) {
	channel, err := s.channelByID(ctx, tx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	if err := lockChannelType(ctx, tx, workspaceID, channel.Type); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM channels WHERE workspace_id=$1 AND id=$2::uuid FOR UPDATE`, workspaceID, id); err != nil {
		return nil, fmt.Errorf("lock channel: %w", err)
	}
	if channel, err = s.channelByID(ctx, tx, workspaceID, id); err != nil {
		return nil, err
	}
	if !channel.Live() {
		return nil, channels.ErrNotFound
	}
	// What it holds is opened or discarded first. The row lock above keeps a message from being held
	// between this count and the removal (IngestInbound locks the channel FOR SHARE).
	// Messages of cards of the intake queue are decided there, not opened or discarded one by one.
	var held, queued int
	if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE NOT `+inIntakeQueue+`('deciding','review')))
		FROM channel_inbound_events e WHERE workspace_id=$1 AND channel_id=$2 AND state='held'`,
		workspaceID, id).Scan(&held, &queued); err != nil {
		return nil, fmt.Errorf("count held messages: %w", err)
	}
	if held > 0 {
		return nil, &channels.HeldError{Count: held, Queued: queued}
	}
	adapter, err := s.adapterOf(channel.Type)
	if err != nil {
		return nil, err
	}
	// The row is marked removed first, so the type's own delete finds nothing left to do for it.
	if _, err := tx.Exec(ctx, `UPDATE channels SET enabled=false,disabled_at=COALESCE(disabled_at,now()),settings='{}',external_account=NULL,
		deleted_at=now(),deleted_by_agent_id=NULLIF($3,'')::uuid,is_default=false,updated_at=now() WHERE workspace_id=$1 AND id=$2`,
		workspaceID, id, actor.AgentID); err != nil {
		return nil, fmt.Errorf("remove channel: %w", err)
	}
	var after func(context.Context)
	if followUp, ok := adapter.Config().(channels.RemoveFollowUp); ok {
		if after, err = followUp.BeforeRemove(ctx, tx, channel); err != nil {
			return nil, err
		}
	}
	if err := adapter.Config().Remove(ctx, tx, channel); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM channel_credentials WHERE workspace_id=$1 AND channel_id=$2`, workspaceID, id); err != nil {
		return nil, fmt.Errorf("delete channel secrets: %w", err)
	}
	if err := insertChannelEvent(ctx, tx, channel, "removed", actor, nil); err != nil {
		return nil, err
	}
	// The default goes to the oldest live channel of the type; with none left the type has none.
	if channel.IsDefault {
		heir, err := s.scanChannelRow(tx.QueryRow(ctx, `SELECT `+channelRowColumns+` FROM channels
			WHERE workspace_id=$1 AND type=$2 AND deleted_at IS NULL ORDER BY created_at,id LIMIT 1`, workspaceID, string(channel.Type)))
		switch {
		case err == nil:
			if _, err := tx.Exec(ctx, `UPDATE channels SET is_default=true,updated_at=now() WHERE workspace_id=$1 AND id=$2`, workspaceID, heir.ID); err != nil {
				return nil, channelWriteError(err)
			}
			if err := insertChannelEvent(ctx, tx, heir, "default_changed", actor, map[string]any{"from": channel.ID, "to": heir.ID}); err != nil {
				return nil, err
			}
		case !errors.Is(err, pgx.ErrNoRows):
			return nil, fmt.Errorf("find the next default channel: %w", err)
		}
	}
	return after, nil
}

// channelWriteError names the conflicts of a channel write.
func channelWriteError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		switch pgErr.ConstraintName {
		case "channels_external_account_idx":
			return channels.ErrExternalAccount
		case "channels_default_idx", "channels_name_idx":
			// Every writer checks under lockChannelType; this is the net under it.
			return channels.ErrConflict
		}
	}
	return fmt.Errorf("save channel: %w", err)
}

// ChannelPublic is a channel as the API shows it.
type ChannelPublic struct {
	Channel channels.Channel
	Config  any
	// Settings are the rules the channel stores over its type's defaults (what a change of settings
	// replaces); nil for a removed channel. The channel's effective rules are Channel.Settings.
	Settings json.RawMessage
	Summary  string
	Status   channels.Status
	Held     int
	Unsent   int
	// Paused counts the messages kept while the channel's processing is paused (0 while it runs).
	Paused   int
	LastSeen *string
	// HelpCenterName names the help center a help chat or web form serves (the primary's when the
	// channel names none); nil for another type, or while the workspace has no help center.
	HelpCenterName *string
}

// servesHelpCenter is whether a channel of the type serves a help center: its articles, and the mark
// on the conversations it opens.
func servesHelpCenter(kind channels.Type) bool {
	return kind == channels.Type(domain.ChannelHelpChat) || kind == channels.Type(domain.ChannelWebForm) || kind == helpCenterRequestType
}

// DescribeChannel reads what the API shows of a channel: its configuration, state and counts.
func (s *Store) DescribeChannel(ctx context.Context, tx pgx.Tx, channel channels.Channel) (ChannelPublic, error) {
	public := ChannelPublic{Channel: channel}
	adapter, err := s.adapterOf(channel.Type)
	if err != nil {
		return public, err
	}
	if channel.Live() {
		if public.Config, err = adapter.Config().Public(ctx, tx, channel); err != nil {
			return public, err
		}
		if public.Summary, err = adapter.Config().Summary(ctx, tx, channel); err != nil {
			return public, err
		}
		if err := tx.QueryRow(ctx, `SELECT settings FROM channels WHERE workspace_id=$1 AND id=$2`, channel.WorkspaceID, channel.ID).Scan(&public.Settings); err != nil {
			return public, fmt.Errorf("read channel settings: %w", err)
		}
	}
	switch {
	case !channel.Live():
		public.Status = channels.Status{State: channels.StateNotConnected, ReasonCode: "removed"}
	case !channel.Enabled:
		public.Status = channels.Status{State: channels.StateOff}
	default:
		if public.Status, err = adapter.Config().Status(ctx, tx, channel); err != nil {
			return public, err
		}
	}
	if err := tx.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM channel_inbound_events WHERE workspace_id=$1 AND channel_id=$2 AND state='held' AND hold_reason=$3),
		(SELECT count(*) FROM channel_outbox WHERE workspace_id=$1 AND channel_id=$2 AND status='failed' AND last_error_code=$4),
		(SELECT to_char(max(received_at) AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') FROM channel_inbound_events
			WHERE workspace_id=$1 AND channel_id=$2 AND state NOT IN ('received','failed')),
		CASE WHEN $5 THEN (SELECT count(*) FROM channel_inbound_events WHERE workspace_id=$1 AND channel_id=$2 AND state IN ('received','failed','pending')) ELSE 0 END,
		CASE WHEN $6 THEN (SELECT name FROM help_centers WHERE workspace_id=$1 AND id=COALESCE(NULLIF($7,'')::uuid,primary_help_center_id($1))) END`,
		channel.WorkspaceID, channel.ID, channels.HoldChannelOff, DeliveryCodeChannelOff, channel.ProcessingPausedAt != nil,
		servesHelpCenter(channel.Type), channel.HelpCenterID).Scan(&public.Held, &public.Unsent, &public.LastSeen, &public.Paused, &public.HelpCenterName); err != nil {
		return public, fmt.Errorf("count channel messages: %w", err)
	}
	// Any event the channel received and decided on (made a message, held, dropped as the desk's own
	// address or an automatic reply, discarded) proves the path into Colliedesk works; one still waiting
	// for its first try or failing does not.
	if public.Status.State == channels.StateWorking && public.LastSeen == nil {
		var received bool
		if err := tx.QueryRow(ctx, channelReceivedBefore, channel.WorkspaceID, channel.ID).Scan(&received); err != nil {
			return public, fmt.Errorf("check first channel message: %w", err)
		}
		if !received {
			// The type's hint of what may keep the first message away stays.
			public.Status = channels.Status{State: channels.StateWaiting, ReasonCode: channels.ReasonNoMessageYet, Message: public.Status.Message}
		}
	}
	return public, nil
}

// receivedRule is true for a channel (the SQL expression channel, of workspace $1) that received a customer
// message before its inbound journal existed: a conversation on it, not imported, holding an incoming
// message. A channel with a journal entry never asks.
func receivedRule(channel string) string {
	return `EXISTS(SELECT 1 FROM conversations v WHERE v.workspace_id=$1 AND v.channel_id=` + channel + ` AND v.origin IS NULL
	AND EXISTS(SELECT 1 FROM messages m WHERE m.workspace_id=v.workspace_id AND m.conversation_id=v.id AND m.kind='incoming'))`
}

// channelReceivedBefore is receivedRule for the channel $2.
var channelReceivedBefore = `SELECT ` + receivedRule("$2")

// AddChannelRow adds a channel of a type with its history entry, for a writer that
// fills the type's own table itself in the same transaction (a new workspace's hosted email). Every
// other channel is added with CreateChannel.
func AddChannelRow(ctx context.Context, tx pgx.Tx, workspaceID string, kind channels.Type, name string, detail map[string]any) (string, error) {
	if err := lockChannelType(ctx, tx, workspaceID, kind); err != nil {
		return "", err
	}
	var channel channels.Channel
	if err := tx.QueryRow(ctx, `INSERT INTO channels(workspace_id,type,name,is_default)
		VALUES($1,$2,$3,NOT EXISTS (SELECT 1 FROM channels WHERE workspace_id=$1 AND type=$2 AND is_default)) RETURNING id::text,workspace_id::text,type,name`,
		workspaceID, string(kind), name).Scan(&channel.ID, &channel.WorkspaceID, &channel.Type, &channel.Name); err != nil {
		return "", channelWriteError(err)
	}
	return channel.ID, insertChannelEvent(ctx, tx, channel, "added", ChannelActor{}, detail)
}

// ListChannels describes the workspace's live channels, oldest first.
func (s *Store) ListChannels(ctx context.Context, workspaceID string, includeRemoved bool) ([]ChannelPublic, error) {
	return s.listChannels(ctx, workspaceID, includeRemoved, "")
}

// listChannels is ListChannels of one type only; empty is every type.
func (s *Store) listChannels(ctx context.Context, workspaceID string, includeRemoved bool, kind string) ([]ChannelPublic, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]ChannelPublic, error) {
		rows, err := tx.Query(ctx, `SELECT `+channelRowColumns+` FROM channels WHERE workspace_id=$1 AND ($2 OR deleted_at IS NULL) AND ($3='' OR type=$3)
			ORDER BY deleted_at IS NOT NULL,created_at,id`, workspaceID, includeRemoved, kind)
		if err != nil {
			return nil, fmt.Errorf("list channels: %w", err)
		}
		var list []channels.Channel
		for rows.Next() {
			channel, err := s.scanChannelRow(rows)
			if err != nil {
				rows.Close()
				return nil, err
			}
			list = append(list, channel)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		described := make([]ChannelPublic, 0, len(list))
		for _, channel := range list {
			if _, ok := s.channels.Adapter(channel.Type); !ok {
				continue // a type this server no longer runs is kept, not shown
			}
			if !channel.Live() {
				// A removed channel keeps its name for the conversations it carried, and nothing else.
				described = append(described, ChannelPublic{Channel: channel, Status: channels.Status{State: channels.StateRemoved}})
				continue
			}
			public, err := s.DescribeChannel(ctx, tx, channel)
			if err != nil {
				return nil, err
			}
			described = append(described, public)
		}
		return described, nil
	})
}

// GetChannelPublic describes one live channel of the workspace.
func (s *Store) GetChannelPublic(ctx context.Context, workspaceID, id string) (ChannelPublic, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (ChannelPublic, error) {
		channel, err := s.channelByID(ctx, tx, workspaceID, id)
		if err != nil {
			return ChannelPublic{}, err
		}
		if !channel.Live() {
			return ChannelPublic{}, channels.ErrNotFound
		}
		return s.DescribeChannel(ctx, tx, channel)
	})
}

// ChannelEventPage is a page of channel history and the cursor of the next ("" on the last).
type ChannelEventPage struct {
	Items []ChannelEvent
	Next  string
}

// ListChannelEvents reads the workspace's channel history, newest first: of one channel, or of all.
func (s *Store) ListChannelEvents(ctx context.Context, workspaceID, channelID, cursor string, limit int) (ChannelEventPage, error) {
	var before *time.Time
	var beforeSeq int64
	if cursor != "" {
		at, seq, ok := decodeEventCursor(cursor)
		if !ok {
			return ChannelEventPage{}, ErrBadCursor
		}
		before, beforeSeq = &at, seq
	}
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (ChannelEventPage, error) {
		rows, err := tx.Query(ctx, `SELECT e.id::text,e.channel_id::text,e.channel_type,e.channel_name,e.kind,e.actor_agent_id::text,
				COALESCE(NULLIF(a.display_name,''),a.email),t.label,e.detail,e.created_at,e.seq
			FROM channel_events e LEFT JOIN agents a ON a.workspace_id=e.workspace_id AND a.id=e.actor_agent_id
			LEFT JOIN sessions t ON t.workspace_id=e.workspace_id AND t.id=e.actor_token_id
			WHERE e.workspace_id=$1 AND ($2='' OR e.channel_id::text=$2) AND ($3::timestamptz IS NULL OR (e.created_at,e.seq)<($3,$4))
			ORDER BY e.created_at DESC,e.seq DESC LIMIT $5`, workspaceID, channelID, before, beforeSeq, limit+1)
		if err != nil {
			return ChannelEventPage{}, fmt.Errorf("list channel history: %w", err)
		}
		defer rows.Close()
		var page ChannelEventPage
		var lastSeq int64
		for rows.Next() {
			var event ChannelEvent
			var seq int64
			if err := rows.Scan(&event.ID, &event.ChannelID, &event.ChannelType, &event.ChannelName, &event.Kind, &event.ActorAgentID,
				&event.ActorName, &event.ActorTokenLabel, &event.Detail, &event.CreatedAt, &seq); err != nil {
				return ChannelEventPage{}, err
			}
			event.CreatedAt = event.CreatedAt.UTC()
			if len(page.Items) == limit {
				last := page.Items[len(page.Items)-1]
				page.Next = encodeEventCursor(last.CreatedAt, lastSeq)
				break
			}
			page.Items = append(page.Items, event)
			lastSeq = seq
		}
		return page, rows.Err()
	})
}

func encodeEventCursor(at time.Time, seq int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "|" + strconv.FormatInt(seq, 10)))
}

func decodeEventCursor(cursor string) (time.Time, int64, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, 0, false
	}
	at, seq, found := strings.Cut(string(raw), "|")
	if !found {
		return time.Time{}, 0, false
	}
	when, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return time.Time{}, 0, false
	}
	number, err := strconv.ParseInt(seq, 10, 64)
	return when, number, err == nil
}

// CountChannelsOfType counts the workspace's live channels of each type.
func (s *Store) CountChannelsOfType(ctx context.Context, workspaceID string) (map[channels.Type]int, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (map[channels.Type]int, error) {
		rows, err := tx.Query(ctx, `SELECT type,count(*) FROM channels WHERE workspace_id=$1 AND deleted_at IS NULL GROUP BY type`, workspaceID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		counts := map[channels.Type]int{}
		for rows.Next() {
			var kind string
			var n int
			if err := rows.Scan(&kind, &n); err != nil {
				return nil, err
			}
			counts[channels.Type(kind)] = n
		}
		return counts, rows.Err()
	})
}

// ChannelConfigOf reads a channel's own configuration as its type shows it (ConfigPart.Public), and
// nothing else: what a type's own route needs on every request.
func (s *Store) ChannelConfigOf(ctx context.Context, channel channels.Channel) (any, error) {
	adapter, err := s.adapterOf(channel.Type)
	if err != nil {
		return nil, err
	}
	return scoped(ctx, s, channel.WorkspaceID, func(tx pgx.Tx) (any, error) {
		return adapter.Config().Public(ctx, tx, channel)
	})
}
