package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// Setup step keys and states, as the API returns them.
const (
	SetupEmail        = "email"
	SetupImport       = "import"
	SetupAIDrafts     = "ai_drafts"
	SetupReplyTargets = "reply_targets"
	SetupAgent        = "agent"
	SetupInvite       = "invite"
	SetupSavedReplies = "saved_replies"
	SetupTags         = "tags"
	SetupFirstReply   = "first_reply"
)

// SetupKeys are every setup step, in the order of the plan and then the offers.
var SetupKeys = []string{SetupEmail, SetupImport, SetupInvite, SetupSavedReplies, SetupTags, SetupFirstReply, SetupAIDrafts, SetupReplyTargets, SetupAgent}

// IsSetupKey reports whether key names a setup step.
func IsSetupKey(key string) bool { return slices.Contains(SetupKeys, key) }

// Setup step statuses, the same for every step (#242).
const (
	StatusNotStarted     = "not_started"
	StatusRunning        = "running"
	StatusDone           = "done"
	StatusNeedsAttention = "needs_attention"
	StatusDismissed      = "dismissed"
)

// setupNames are the steps as the setup guide names them.
var setupNames = map[string]string{
	SetupEmail: "Receive customer email", SetupImport: "Import from Freshdesk", SetupAIDrafts: "Turn on AI drafts",
	SetupReplyTargets: "Set reply targets", SetupAgent: "Connect your AI agent", SetupInvite: "Invite your team",
	SetupFirstReply: "Answer your first email", SetupSavedReplies: "Add a saved reply", SetupTags: "Add reason tags",
}

// SetupStep is one step of getting started. Detail is a reason code for a step that needs attention.
type SetupStep struct {
	Key      string        `json:"key"`
	Name     string        `json:"name"`
	State    string        `json:"state"`
	Status   string        `json:"status"`
	Progress *StepProgress `json:"progress"`
	Detail   *string       `json:"detail"`
}

// StepProgress is how far a counted step is: Done of Total.
type StepProgress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// SetupMigrationRequest is the latest Move my data for me request.
type SetupMigrationRequest struct {
	Tool        string    `json:"tool"`
	ToolName    *string   `json:"tool_name"`
	RequestedAt time.Time `json:"requested_at"`
}

// SetupProgress is where a workspace stands on getting started, the goal's step first. Complete counts the
// four core steps only: AI drafts, reply targets and an AI agent are offers that never hold the setup back.
type SetupProgress struct {
	Steps []SetupStep `json:"steps"`
	// Plan is the core steps the answers call for, in order (setupPlan); Summary says the answers back.
	Plan             []string                 `json:"plan"`
	Summary          *string                  `json:"summary"`
	Answers          domain.OnboardingAnswers `json:"answers"`
	MigrationRequest *SetupMigrationRequest   `json:"migration_request"`
	Complete         bool                     `json:"complete"`
	Recommended      *string                  `json:"recommended"`
	// The reply targets the reply_targets step offers, the hours they apply with, and the one that fits the
	// team (nil when nobody would use it).
	ReplyTargetPresets    []ReplyTargetPreset    `json:"reply_target_presets"`
	ReplyTargetHours      ReplyTargetHours       `json:"reply_target_hours"`
	ReplyTargetSuggestion *ReplyTargetSuggestion `json:"reply_target_suggestion"`
}

// SetupOptions are what the server and the caller add to the workspace's own state: ServerDrafts, whether this
// server offers built-in AI for reply drafts; CanSetTargets, whether the caller may change the reply targets.
type SetupOptions struct {
	ServerDrafts  bool
	CanSetTargets bool
}

// setupOffers are the steps offered on the way, which complete does not wait for.
var setupOffers = map[string]bool{SetupAIDrafts: true, SetupReplyTargets: true, SetupAgent: true}

// setupFirstStep is the step each sign-up goal starts with; any other goal keeps the usual order.
var setupFirstStep = map[string]string{"leave_helpdesk": SetupImport, "shared_inbox": SetupEmail, "lower_cost": SetupInvite, "ai_agents": SetupAgent}

// agentConnected is true for a workspace ($1) with an AI agent that can work at $2: a live agent token, or an app
// connected with OAuth (a grant whose code an app exchanged; one still waiting for its code is no connection).
const agentConnected = `EXISTS (SELECT 1 FROM sessions WHERE workspace_id=$1 AND scope IS NOT NULL AND revoked_at IS NULL AND expires_at>$2
	AND (scope<>'oauth' OR oauth_connected_at IS NOT NULL))`

// importFinished is true for a workspace ($1) with an import that finished and was not undone.
var importFinished = importFinishedAfter("")

// importFinishedAfter is importFinished for an import that finished at or after the SQL timestamp since; empty
// is any time.
func importFinishedAfter(since string) string {
	when := ""
	if since != "" {
		when = ` AND ` + domain.ImportDoneAtSQL("i") + `>=` + since
	}
	return `EXISTS (SELECT 1 FROM import_jobs i WHERE i.workspace_id=$1 AND ` + domain.ImportDoneSQL("i") + when + `
	AND NOT EXISTS (SELECT 1 FROM import_jobs u WHERE u.workspace_id=$1 AND u.kind='undo' AND u.undo_of=i.id AND u.state='finished'))`
}

// SetupProgress reads the workspace's setup steps and its setup plan (#242). A reply counts once an outgoing
// message was delivered; a note, a queued reply and a failed one do not.
func (s *Store) SetupProgress(ctx context.Context, workspaceID string, now time.Time, options SetupOptions) (SetupProgress, error) {
	goal, err := s.OnboardingGoal(ctx, workspaceID)
	if err != nil {
		return SetupProgress{}, err
	}
	answers, err := s.OnboardingAnswers(ctx, workspaceID)
	if err != nil {
		return SetupProgress{}, err
	}
	emailState, emailDetail, err := s.EmailSetupState(ctx, workspaceID)
	if err != nil {
		return SetupProgress{}, err
	}
	var importState, invite, firstReply, aiDrafts, replyTargets, agent string
	var teammates, savedReplies, tags int
	var dismissed []string
	var migration *SetupMigrationRequest
	var hours ReplyTargetHours
	var suggestion *ReplyTargetSuggestion
	err = s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT
			CASE
				WHEN `+importFinished+` THEN 'done'
				WHEN EXISTS (SELECT 1 FROM import_jobs j WHERE j.workspace_id=$1 AND `+domain.ImportUnderwaySQL("j")+`) THEN 'running'
				ELSE 'none' END,
			CASE
				WHEN (SELECT count(*) FROM agents WHERE workspace_id=$1 AND deactivated_at IS NULL) > 1 THEN 'joined'
				WHEN EXISTS (SELECT 1 FROM pairing_links WHERE workspace_id=$1 AND kind='invite' AND used_at IS NULL AND revoked_at IS NULL AND expires_at>$2) THEN 'invited'
				ELSE 'alone' END,
			CASE WHEN EXISTS (SELECT 1 FROM messages m JOIN channel_outbox o ON o.workspace_id=m.workspace_id AND o.message_id=m.id
				WHERE m.workspace_id=$1 AND m.kind='outgoing' AND m.notice_kind IS NULL AND o.status='sent') THEN 'sent' ELSE 'none' END,
			CASE WHEN `+agentConnected+` THEN 'connected' ELSE 'none' END,
			(SELECT count(*) FROM agents WHERE workspace_id=$1 AND deactivated_at IS NULL) - 1,
			(SELECT count(*) FROM saved_replies WHERE workspace_id=$1 AND deleted_at IS NULL),
			(SELECT count(*) FROM tags WHERE workspace_id=$1)`,
			workspaceID, now).Scan(&importState, &invite, &firstReply, &agent, &teammates, &savedReplies, &tags)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT step FROM workspace_setup_dismissals WHERE workspace_id=$1`, workspaceID)
		if err != nil {
			return err
		}
		if dismissed, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		var found SetupMigrationRequest
		err = tx.QueryRow(ctx, `SELECT tool, tool_name, requested_at FROM workspace_migration_requests WHERE workspace_id=$1
			ORDER BY requested_at DESC LIMIT 1`, workspaceID).Scan(&found.Tool, &found.ToolName, &found.RequestedAt)
		switch {
		case err == nil:
			found.RequestedAt = found.RequestedAt.UTC()
			migration = &found
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		aiDrafts, replyTargets, hours, suggestion, err = setupAIAndTargets(ctx, tx, workspaceID, now, options, importState)
		return err
	})
	if err != nil {
		return SetupProgress{}, fmt.Errorf("read setup progress: %w", err)
	}
	counted := func(n int) string {
		if n > 0 {
			return "added"
		}
		return "none"
	}
	steps := map[string]SetupStep{
		SetupEmail:        {Key: SetupEmail, State: emailState, Detail: emailDetail},
		SetupImport:       {Key: SetupImport, State: importState},
		SetupAIDrafts:     {Key: SetupAIDrafts, State: aiDrafts},
		SetupReplyTargets: {Key: SetupReplyTargets, State: replyTargets},
		SetupAgent:        {Key: SetupAgent, State: agent},
		SetupInvite:       {Key: SetupInvite, State: invite},
		SetupSavedReplies: {Key: SetupSavedReplies, State: counted(savedReplies)},
		SetupTags:         {Key: SetupTags, State: counted(tags)},
		SetupFirstReply:   {Key: SetupFirstReply, State: firstReply},
	}
	// AI drafts read what the import brought; reply targets come before the invites, so teammates see due
	// times from their first day. An AI agent comes after the offers that shape the inbox it will work.
	base := []string{SetupEmail, SetupImport, SetupAIDrafts, SetupReplyTargets, SetupAgent, SetupInvite}
	order := base
	progress := SetupProgress{Steps: make([]SetupStep, 0, len(SetupKeys)), Plan: setupPlan(answers), Summary: SetupSummary(answers, now),
		Answers: answers, MigrationRequest: migration, ReplyTargetPresets: ReplyTargetPresets(hours.DayMinutes),
		ReplyTargetHours: hours, ReplyTargetSuggestion: suggestion}
	if goal != nil {
		if lead, ok := setupFirstStep[*goal]; ok {
			order = []string{lead}
			for _, key := range base {
				if key != lead {
					order = append(order, key)
				}
			}
			if !setupDone(steps[lead]) {
				progress.Recommended = &lead
			}
		}
	}
	counts := setupCounts{teammates: teammates, wanted: teammatesWanted(answers), tags: tags, migration: migration != nil}
	statuses := map[string]string{}
	for _, key := range append(order, SetupSavedReplies, SetupTags, SetupFirstReply) {
		step := steps[key]
		step.Name = setupName(key, answers, migration)
		step.Status, step.Progress = setupStatus(step, counts)
		if step.Status != StatusDone && slices.Contains(dismissed, key) {
			step.Status = StatusDismissed
		}
		statuses[key] = step.Status
		progress.Steps = append(progress.Steps, step)
	}
	progress.Complete = true
	for _, key := range progress.Plan {
		progress.Complete = progress.Complete && (statuses[key] == StatusDone || statuses[key] == StatusDismissed)
	}
	// A team that never answered About your team and finished the four steps of the setup before the plan
	// (email, import, invite, first reply) stays complete: the plan's saved replies and tags do not bring its
	// guide back (#242).
	if !progress.Complete && answers.AnsweredAt == nil {
		legacy := true
		for _, key := range []string{SetupEmail, SetupImport, SetupInvite, SetupFirstReply} {
			legacy = legacy && setupDone(steps[key])
		}
		progress.Complete = legacy
	}
	return progress, nil
}

func setupDone(step SetupStep) bool {
	switch step.Key {
	case SetupEmail:
		return step.State == channels.StateWorking
	case SetupImport:
		return step.State == "done"
	case SetupInvite:
		return step.State == "joined"
	case SetupAIDrafts, SetupReplyTargets:
		return step.State == "on"
	case SetupAgent:
		return step.State == "connected"
	}
	return step.State == "sent"
}

// EmailSetupState is the setup guide's email step: the workspace's live email channels summarized by their
// best state: working, then waiting for the first customer email, then needing attention (off or broken, with
// its reason code); none without a channel. A channel that works but received only mail that did not pass its
// support mailbox (the person's own test message, Gmail's forwarding confirmation) is still waiting: the rule is
// the settings' mail_through_mailbox. The trial emails and the daily workspace snapshot read the same state.
func (s *Store) EmailSetupState(ctx context.Context, workspaceID string) (string, *string, error) {
	list, err := s.listChannels(ctx, workspaceID, false, domain.ChannelEmail)
	if err != nil {
		return "", nil, fmt.Errorf("read email channels: %w", err)
	}
	var arrived map[string]bool
	if slices.ContainsFunc(list, func(c ChannelPublic) bool { return c.Status.State == channels.StateWorking }) {
		if arrived, err = s.customerMailArrived(ctx, workspaceID); err != nil {
			return "", nil, err
		}
	}
	state, rank := "none", 0
	var detail *string
	for _, channel := range list {
		next, nextRank := channels.StateNeedsAttention, 1
		switch channel.Status.State {
		case channels.StateWorking:
			next, nextRank = channels.StateWaiting, 2
			if arrived[channel.Channel.ID] {
				next, nextRank = channels.StateWorking, 3
			}
		case channels.StateWaiting:
			next, nextRank = channels.StateWaiting, 2
		}
		if nextRank > rank {
			state, rank, detail = next, nextRank, nil
			if next == channels.StateNeedsAttention {
				code := channel.Status.ReasonCode
				if code == "" {
					code = channel.Status.State
				}
				detail = &code
			}
		}
	}
	return state, detail, nil
}

// customerMailArrived are the ids of the workspace's live email channels that customer mail reached through their
// support mailbox (forwardedRule). A sandbox's sample channel counts: no mailbox forwards to it.
func (s *Store) customerMailArrived(ctx context.Context, workspaceID string) (map[string]bool, error) {
	ids, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]string, error) {
		rows, err := tx.Query(ctx, `SELECT ch.id::text FROM channels ch JOIN workspaces w ON w.id=ch.workspace_id
			WHERE ch.workspace_id=$1 AND ch.type='email' AND ch.deleted_at IS NULL AND (w.sandbox_of IS NOT NULL OR `+forwardedRule("ch.id")+`)`, workspaceID)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowTo[string])
	})
	if err != nil {
		return nil, fmt.Errorf("read which mailboxes receive customer mail: %w", err)
	}
	arrived := make(map[string]bool, len(ids))
	for _, id := range ids {
		arrived[id] = true
	}
	return arrived, nil
}
