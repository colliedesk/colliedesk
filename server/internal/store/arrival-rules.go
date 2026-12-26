package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/arrivalrules"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ArrivalRuleActionsInput is what a rule does, as a create sends it, or the actions a change names
// (ArrivalRuleChange.ActionKeys).
type ArrivalRuleActionsInput struct {
	AssigneeID *string
	TagIDs     []string
	Priority   *string
	Status     *string
	// GroupID is left out of the create key when unset, so keys sent before groups keep their meaning.
	GroupID *string `json:",omitempty"`
}

func (a ArrivalRuleActionsInput) empty() bool {
	return a.AssigneeID == nil && len(a.TagIDs) == 0 && a.Priority == nil && a.Status == nil && a.GroupID == nil
}

// ArrivalRuleInput is a new rule, already checked for shape (arrivalrules.Check*). Position 0 puts it last.
type ArrivalRuleInput struct {
	Name    string
	Enabled bool
	// Trigger is arrival or time; a rule after a wait (time) has Wait and matches all.
	Trigger    string
	Wait       *domain.RuleWait
	Match      string
	Conditions []domain.ArrivalRuleCondition
	Actions    ArrivalRuleActionsInput
	Position   int
}

// ArrivalRuleChange holds what a PATCH sets; nil leaves it. Seen is the updated_at the caller read.
type ArrivalRuleChange struct {
	Seen       time.Time
	Name       *string
	Enabled    *bool
	Match      *string
	Conditions []domain.ArrivalRuleCondition
	// Wait replaces the wait of a rule after a wait; refused on an arrival rule.
	Wait    *domain.RuleWait
	Actions *ArrivalRuleActionsInput
	// ActionKeys are the actions the change names (assignee_id, tag_ids, priority, status, group_id): only
	// those change, a nil or empty value clears one, and the others stay.
	ActionKeys map[string]bool
	Position   *int
}

// arrivalRuleSelect reads rules with their assignee and tags by name and what they did in the stats
// window ($2): the conversations it acted on (a rule after a wait may act on one in each of its
// waits), the newest match, and the newest run when it failed.
const arrivalRuleSelect = `SELECT r.id::text,r.name,r.enabled,r.trigger,r.wait_state,r.wait_hours,r.active_since,r.position,r.match,r.conditions,
	r.assignee_id::text,COALESCE(NULLIF(a.display_name,''),a.email,''),a.deactivated_at IS NULL,r.priority,r.status,
	COALESCE((SELECT jsonb_agg(jsonb_build_object('id',t.id,'name',t.name) ORDER BY lower(t.name),t.id) FROM arrival_rule_tags rt
		JOIN tags t ON t.workspace_id=rt.workspace_id AND t.id=rt.tag_id WHERE rt.workspace_id=r.workspace_id AND rt.rule_id=r.id),'[]'),
	COALESCE(s.matched,0),s.last_matched,CASE WHEN e.outcome='failed' THEN e.error END,CASE WHEN e.outcome='failed' THEN e.ran_at END,
	r.created_at,r.updated_at,r.deleted_at,r.deleted_by_agent_id::text,COALESCE(NULLIF(d.display_name,''),d.email),
	(SELECT jsonb_build_object('id',g.id,'name',g.name,'archived',g.archived_at IS NOT NULL) FROM agent_groups g
		WHERE g.workspace_id=r.workspace_id AND g.id=r.group_id)
	FROM arrival_rules r
	LEFT JOIN agents a ON a.workspace_id=r.workspace_id AND a.id=r.assignee_id
	LEFT JOIN agents d ON d.workspace_id=r.workspace_id AND d.id=r.deleted_by_agent_id
	LEFT JOIN LATERAL (SELECT count(DISTINCT x.conversation_id) AS matched,max(x.ran_at) AS last_matched FROM conversation_rule_runs x
		WHERE x.workspace_id=r.workspace_id AND x.rule_id=r.id AND x.ran_at>$2 AND x.outcome='applied') s ON true
	LEFT JOIN LATERAL (SELECT x.outcome,x.error,x.ran_at FROM conversation_rule_runs x
		WHERE x.workspace_id=r.workspace_id AND x.rule_id=r.id AND x.ran_at>$2 ORDER BY x.ran_at DESC,x.id DESC LIMIT 1) e ON true
	WHERE r.workspace_id=$1 `

func scanArrivalRule(row pgx.Row) (domain.ArrivalRule, error) {
	var rule domain.ArrivalRule
	var conditions, tags []byte
	var assigneeID *string
	var assigneeName string
	var assigneeActive bool
	var deleterID, deleterName *string
	var waitState *string
	var waitHours *int
	if err := row.Scan(&rule.ID, &rule.Name, &rule.Enabled, &rule.Trigger, &waitState, &waitHours, &rule.ActiveSince, &rule.Position, &rule.Match, &conditions, &assigneeID, &assigneeName, &assigneeActive,
		&rule.Actions.Priority, &rule.Actions.Status, &tags, &rule.MatchedCount, &rule.LastMatchedAt, &rule.LastError, &rule.LastErrorAt,
		&rule.CreatedAt, &rule.UpdatedAt, &rule.DeletedAt, &deleterID, &deleterName, &rule.Actions.Group); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ArrivalRule{}, domain.ErrArrivalRuleNotFound
		}
		return domain.ArrivalRule{}, fmt.Errorf("scan arrival rule: %w", err)
	}
	if err := json.Unmarshal(conditions, &rule.Conditions); err != nil {
		return domain.ArrivalRule{}, fmt.Errorf("read arrival rule conditions: %w", err)
	}
	rule.Conditions = arrivalrules.ShownConditions(rule.Conditions)
	if waitState != nil && waitHours != nil {
		rule.Wait = &domain.RuleWait{State: *waitState, Hours: *waitHours}
	}
	if err := json.Unmarshal(tags, &rule.Actions.Tags); err != nil {
		return domain.ArrivalRule{}, fmt.Errorf("read arrival rule tags: %w", err)
	}
	if assigneeID != nil {
		rule.Actions.Assignee = &domain.ArrivalRuleAssignee{ID: *assigneeID, Name: assigneeName, Active: assigneeActive}
	}
	rule.Warnings = []string{}
	if rule.Actions.Assignee != nil && !rule.Actions.Assignee.Active {
		rule.Warnings = append(rule.Warnings, domain.RuleWarningAgentInactive)
	}
	if rule.Actions.Group != nil && rule.Actions.Group.Archived {
		rule.Warnings = append(rule.Warnings, domain.RuleWarningGroupArchived)
	}
	if rule.Actions.Assignee == nil && len(rule.Actions.Tags) == 0 && rule.Actions.Priority == nil && rule.Actions.Status == nil && rule.Actions.Group == nil {
		rule.Warnings = append(rule.Warnings, domain.RuleWarningNoActions)
	}
	rule.CreatedAt, rule.UpdatedAt = domain.UTC(rule.CreatedAt), domain.UTC(rule.UpdatedAt)
	for _, at := range []**time.Time{&rule.LastMatchedAt, &rule.LastErrorAt, &rule.ActiveSince} {
		if *at != nil {
			utc := domain.UTC(**at)
			*at = &utc
		}
	}
	if rule.DeletedAt != nil {
		deleted := domain.UTC(*rule.DeletedAt)
		purges := deleted.Add(domain.ArrivalRuleTrashRetention)
		rule.DeletedAt, rule.PurgesAt = &deleted, &purges
		rule.DeletedBy = savedReplyPerson(deleterID, deleterName)
	}
	return rule, nil
}

func (s *Store) readArrivalRules(ctx context.Context, tx pgx.Tx, workspaceID, where string, args ...any) ([]domain.ArrivalRule, error) {
	rows, err := tx.Query(ctx, arrivalRuleSelect+where, append([]any{workspaceID, s.now().Add(-domain.ArrivalRuleStatsWindow)}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("list arrival rules: %w", err)
	}
	defer rows.Close()
	rules := []domain.ArrivalRule{}
	for rows.Next() {
		rule, err := scanArrivalRule(rows)
		if err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate arrival rules: %w", err)
	}
	return rules, nil
}

func (s *Store) readArrivalRule(ctx context.Context, tx pgx.Tx, workspaceID, id string) (domain.ArrivalRule, error) {
	rules, err := s.readArrivalRules(ctx, tx, workspaceID, `AND r.id=$3::uuid`, id)
	if err != nil {
		return domain.ArrivalRule{}, err
	}
	if len(rules) == 0 {
		return domain.ArrivalRule{}, domain.ErrArrivalRuleNotFound
	}
	return rules[0], nil
}

// ListArrivalRules returns the rules not deleted, in the order they are tried.
func (s *Store) ListArrivalRules(ctx context.Context, workspaceID string) ([]domain.ArrivalRule, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]domain.ArrivalRule, error) {
		return s.readArrivalRules(ctx, tx, workspaceID, `AND r.deleted_at IS NULL ORDER BY r.position,r.id`)
	})
}

// ListDeletedArrivalRules returns the rules deleted in the last 30 days, newest deletion first. Older
// ones are removed for good first.
func (s *Store) ListDeletedArrivalRules(ctx context.Context, workspaceID string) ([]domain.ArrivalRule, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]domain.ArrivalRule, error) {
		if err := s.purgeArrivalRules(ctx, tx, workspaceID); err != nil {
			return nil, err
		}
		return s.readArrivalRules(ctx, tx, workspaceID, `AND r.deleted_at IS NOT NULL ORDER BY r.deleted_at DESC,r.id`)
	})
}

func (s *Store) purgeArrivalRules(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM arrival_rules WHERE workspace_id=$1 AND deleted_at<$2`, workspaceID, s.now().Add(-domain.ArrivalRuleTrashRetention)); err != nil {
		return fmt.Errorf("purge arrival rules: %w", err)
	}
	return nil
}

// lockArrivalRules serializes every write of one workspace's rules, so two at once cannot both pass
// the limit or the name check, or leave the order with a gap or a position twice. A new conversation
// only reads rules and never takes it.
func lockArrivalRules(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('arrival_rules:'||$1::text,0))`, workspaceID); err != nil {
		return fmt.Errorf("lock arrival rules: %w", err)
	}
	return nil
}

func liveArrivalRules(ctx context.Context, tx pgx.Tx, workspaceID string) (int, error) {
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM arrival_rules WHERE workspace_id=$1 AND deleted_at IS NULL`, workspaceID).Scan(&count); err != nil {
		return 0, fmt.Errorf("count arrival rules: %w", err)
	}
	return count, nil
}

func arrivalRuleWriteError(err error) error {
	var database *pgconn.PgError
	if errors.As(err, &database) && database.Code == "23505" {
		return domain.ErrArrivalRuleNameTaken
	}
	return err
}

// checkArrivalRuleActions refuses an assignee, a tag or a group that is not the workspace's, an assignee
// who is deactivated and an archived group: a rule could not use them.
func checkArrivalRuleActions(ctx context.Context, tx pgx.Tx, workspaceID string, actions ArrivalRuleActionsInput) error {
	return checkArrivalRuleActionsNamed(ctx, tx, workspaceID, actions, actions)
}

// checkArrivalRuleActionsNamed checks the assignee, the tags and the group of named, and that whole, the rule's
// actions after the change, does something.
func checkArrivalRuleActionsNamed(ctx context.Context, tx pgx.Tx, workspaceID string, whole, named ArrivalRuleActionsInput) error {
	problems := map[string]string{}
	actions := named
	if whole.empty() {
		problems["actions"] = "Give the rule at least one action: an assignee, tags, a priority, a status or a group."
	}
	if actions.GroupID != nil {
		var archived bool
		err := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM agent_groups WHERE workspace_id=$1 AND id::text=$2`, workspaceID, *actions.GroupID).Scan(&archived)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			problems["actions.group_id"] = "No group with this id in the workspace; pick one from GET /api/v1/groups (colliedesk_groups_list)."
		case err != nil:
			return fmt.Errorf("read the rule's group: %w", err)
		case archived:
			problems["actions.group_id"] = "This group is archived; pick one in use."
		}
	}
	if actions.AssigneeID != nil {
		var active bool
		err := tx.QueryRow(ctx, `SELECT deactivated_at IS NULL FROM agents WHERE workspace_id=$1 AND id::text=$2`, workspaceID, *actions.AssigneeID).Scan(&active)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			problems["actions.assignee_id"] = "No team member with this id in the workspace; pick one from GET /api/v1/agents (colliedesk_agents_list)."
		case err != nil:
			return fmt.Errorf("read the rule's assignee: %w", err)
		case !active:
			problems["actions.assignee_id"] = "This team member is deactivated; pick an active one."
		}
	}
	if len(actions.TagIDs) > 0 {
		var found int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM tags WHERE workspace_id=$1 AND id::text=ANY($2)`, workspaceID, actions.TagIDs).Scan(&found); err != nil {
			return fmt.Errorf("read the rule's tags: %w", err)
		}
		if found != len(actions.TagIDs) {
			problems["actions.tag_ids"] = "A tag is not in the workspace; pick tags from GET /api/v1/tags (colliedesk_tags_list)."
		}
	}
	if len(problems) > 0 {
		return &domain.InvalidArrivalRuleError{Fields: problems}
	}
	return nil
}

func writeArrivalRuleTags(ctx context.Context, tx pgx.Tx, workspaceID, ruleID string, tagIDs []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM arrival_rule_tags WHERE workspace_id=$1 AND rule_id=$2`, workspaceID, ruleID); err != nil {
		return fmt.Errorf("clear arrival rule tags: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO arrival_rule_tags(workspace_id,rule_id,tag_id) SELECT $1,$2,t.id FROM tags t
		WHERE t.workspace_id=$1 AND t.id::text=ANY($3) ON CONFLICT DO NOTHING`, workspaceID, ruleID, tagIDs); err != nil {
		return fmt.Errorf("write arrival rule tags: %w", err)
	}
	return nil
}

// placeArrivalRule clamps a wanted position to 1..last; 0 is last.
func placeArrivalRule(wanted, last int) int {
	if wanted < 1 || wanted > last {
		return last
	}
	return wanted
}

// CreateArrivalRule adds a rule at input.Position (the rules from there move down one), or last.
func (s *Store) CreateArrivalRule(ctx context.Context, workspaceID, agentID string, input ArrivalRuleInput) (domain.ArrivalRule, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.ArrivalRule, error) {
		if err := lockArrivalRules(ctx, tx, workspaceID); err != nil {
			return domain.ArrivalRule{}, err
		}
		count, err := liveArrivalRules(ctx, tx, workspaceID)
		if err != nil {
			return domain.ArrivalRule{}, err
		}
		if count >= domain.MaxArrivalRules {
			return domain.ArrivalRule{}, domain.ErrArrivalRuleLimit
		}
		if err := checkArrivalRuleActions(ctx, tx, workspaceID, input.Actions); err != nil {
			return domain.ArrivalRule{}, err
		}
		position := placeArrivalRule(input.Position, count+1)
		if _, err := tx.Exec(ctx, `UPDATE arrival_rules SET position=position+1 WHERE workspace_id=$1 AND deleted_at IS NULL AND position>=$2`, workspaceID, position); err != nil {
			return domain.ArrivalRule{}, fmt.Errorf("make room for the arrival rule: %w", err)
		}
		now := s.now()
		trigger, stored, match := domain.RuleTriggerArrival, input.Conditions, input.Match
		var waitState *string
		var waitHours *int
		var activeSince *time.Time
		if input.Trigger == domain.RuleTriggerTime && input.Wait != nil {
			trigger, stored, match = domain.RuleTriggerTime, arrivalrules.StoredConditions(*input.Wait, input.Conditions), "all"
			waitState, waitHours = &input.Wait.State, &input.Wait.Hours
			if input.Enabled {
				activeSince = &now
			}
		}
		conditions, err := json.Marshal(stored)
		if err != nil {
			return domain.ArrivalRule{}, err
		}
		var id string
		err = tx.QueryRow(ctx, `INSERT INTO arrival_rules(workspace_id,name,enabled,position,match,conditions,assignee_id,priority,status,created_by_agent_id,created_at,updated_at,
				trigger,wait_state,wait_hours,active_since,group_id)
			VALUES($1,$2,$3,$4,$5,$6,$7::uuid,$8,$9,NULLIF($10,'')::uuid,$11,$11,$12,$13,$14,$15,$16::uuid) RETURNING id::text`,
			workspaceID, input.Name, input.Enabled, position, match, conditions, input.Actions.AssigneeID, input.Actions.Priority, input.Actions.Status,
			agentID, now, trigger, waitState, waitHours, activeSince, input.Actions.GroupID).Scan(&id)
		if err != nil {
			return domain.ArrivalRule{}, arrivalRuleWriteError(err)
		}
		if err := writeArrivalRuleTags(ctx, tx, workspaceID, id, input.Actions.TagIDs); err != nil {
			return domain.ArrivalRule{}, err
		}
		return s.readArrivalRule(ctx, tx, workspaceID, id)
	})
}

// moveArrivalRule moves a live rule from one position to another, shifting the rules between by one.
func moveArrivalRule(ctx context.Context, tx pgx.Tx, workspaceID, id string, from, to int) error {
	if from == to {
		return nil
	}
	query := `UPDATE arrival_rules SET position=position+1 WHERE workspace_id=$1 AND deleted_at IS NULL AND position>=$3 AND position<$2`
	if to > from {
		query = `UPDATE arrival_rules SET position=position-1 WHERE workspace_id=$1 AND deleted_at IS NULL AND position>$2 AND position<=$3`
	}
	if _, err := tx.Exec(ctx, query, workspaceID, from, to); err != nil {
		return fmt.Errorf("move arrival rules: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE arrival_rules SET position=$3 WHERE workspace_id=$1 AND id=$2::uuid`, workspaceID, id, to); err != nil {
		return fmt.Errorf("move arrival rule: %w", err)
	}
	return nil
}

// mergeArrivalRuleActions is the rule's actions with the ones keys names replaced by named's.
func mergeArrivalRuleActions(ctx context.Context, tx pgx.Tx, workspaceID, id string, named ArrivalRuleActionsInput, keys map[string]bool) (ArrivalRuleActionsInput, error) {
	var current ArrivalRuleActionsInput
	if err := tx.QueryRow(ctx, `SELECT assignee_id::text,priority,status,group_id::text,
		ARRAY(SELECT tag_id::text FROM arrival_rule_tags WHERE workspace_id=r.workspace_id AND rule_id=r.id ORDER BY tag_id)
		FROM arrival_rules r WHERE workspace_id=$1 AND id=$2::uuid`, workspaceID, id).Scan(&current.AssigneeID, &current.Priority, &current.Status, &current.GroupID, &current.TagIDs); err != nil {
		return ArrivalRuleActionsInput{}, fmt.Errorf("read arrival rule actions: %w", err)
	}
	if keys["assignee_id"] {
		current.AssigneeID = named.AssigneeID
	}
	if keys["tag_ids"] {
		current.TagIDs = named.TagIDs
	}
	if keys["priority"] {
		current.Priority = named.Priority
	}
	if keys["status"] {
		current.Status = named.Status
	}
	if keys["group_id"] {
		current.GroupID = named.GroupID
	}
	return current, nil
}

// UpdateArrivalRule changes a live rule that nobody saved since change.Seen.
func (s *Store) UpdateArrivalRule(ctx context.Context, workspaceID, id string, change ArrivalRuleChange) (domain.ArrivalRule, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.ArrivalRule, error) {
		if err := lockArrivalRules(ctx, tx, workspaceID); err != nil {
			return domain.ArrivalRule{}, err
		}
		var position int
		var updatedAt time.Time
		var trigger string
		var enabled bool
		var waitState *string
		var waitHours *int
		var storedJSON []byte
		err := tx.QueryRow(ctx, `SELECT position,updated_at,trigger,enabled,wait_state,wait_hours,conditions FROM arrival_rules
			WHERE workspace_id=$1 AND id::text=$2 AND deleted_at IS NULL FOR UPDATE`,
			workspaceID, id).Scan(&position, &updatedAt, &trigger, &enabled, &waitState, &waitHours, &storedJSON)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ArrivalRule{}, domain.ErrArrivalRuleNotFound
		}
		if err != nil {
			return domain.ArrivalRule{}, fmt.Errorf("read arrival rule: %w", err)
		}
		if !updatedAt.Equal(change.Seen) {
			return domain.ArrivalRule{}, domain.ErrArrivalRuleChanged
		}
		// What each kind takes: the handler checked the shape before it knew the rule's trigger.
		problems := map[string]string{}
		if change.Conditions != nil {
			change.Conditions = arrivalrules.CheckConditions(change.Conditions, trigger, problems)
		}
		var wait *domain.RuleWait
		if trigger == domain.RuleTriggerTime && waitState != nil && waitHours != nil {
			wait = &domain.RuleWait{State: *waitState, Hours: *waitHours}
			if change.Wait != nil {
				wait = change.Wait
			}
			match := ""
			if change.Match != nil {
				match = *change.Match
			}
			arrivalrules.CheckTimeShape(trigger, wait, match, problems)
		} else if change.Wait != nil {
			arrivalrules.CheckTimeShape(trigger, change.Wait, "", problems)
		}
		if len(problems) > 0 {
			return domain.ArrivalRule{}, &domain.InvalidArrivalRuleError{Fields: problems}
		}
		if wait != nil && (change.Conditions != nil || change.Wait != nil) {
			shown := change.Conditions
			if shown == nil {
				var stored []domain.ArrivalRuleCondition
				if err := json.Unmarshal(storedJSON, &stored); err != nil {
					return domain.ArrivalRule{}, fmt.Errorf("read arrival rule conditions: %w", err)
				}
				shown = arrivalrules.ShownConditions(stored)
			}
			change.Conditions = arrivalrules.StoredConditions(*wait, shown)
		}
		var setWaitState *string
		var setWaitHours *int
		if wait != nil && change.Wait != nil {
			setWaitState, setWaitHours = &wait.State, &wait.Hours
		}
		// A rule after a wait turned on again counts its hours from now.
		activate := trigger == domain.RuleTriggerTime && !enabled && change.Enabled != nil && *change.Enabled
		if change.Actions != nil {
			merged, err := mergeArrivalRuleActions(ctx, tx, workspaceID, id, *change.Actions, change.ActionKeys)
			if err != nil {
				return domain.ArrivalRule{}, err
			}
			if err := checkArrivalRuleActionsNamed(ctx, tx, workspaceID, merged, *change.Actions); err != nil {
				return domain.ArrivalRule{}, err
			}
			change.Actions = &merged
		}
		if change.Position != nil {
			count, err := liveArrivalRules(ctx, tx, workspaceID)
			if err != nil {
				return domain.ArrivalRule{}, err
			}
			if err := moveArrivalRule(ctx, tx, workspaceID, id, position, placeArrivalRule(*change.Position, count)); err != nil {
				return domain.ArrivalRule{}, err
			}
		}
		var conditions []byte
		if change.Conditions != nil {
			if conditions, err = json.Marshal(change.Conditions); err != nil {
				return domain.ArrivalRule{}, err
			}
		}
		var assignee, priority, status, group *string
		if change.Actions != nil {
			assignee, priority, status, group = change.Actions.AssigneeID, change.Actions.Priority, change.Actions.Status, change.Actions.GroupID
		}
		if _, err := tx.Exec(ctx, `UPDATE arrival_rules SET name=COALESCE($3,name),enabled=COALESCE($4,enabled),match=COALESCE($5,match),
			conditions=COALESCE($6,conditions),
			assignee_id=CASE WHEN $7 THEN $8::uuid ELSE assignee_id END,priority=CASE WHEN $7 THEN $9 ELSE priority END,
			status=CASE WHEN $7 THEN $10 ELSE status END,updated_at=$11,
			wait_state=COALESCE($12,wait_state),wait_hours=COALESCE($13,wait_hours),
			active_since=CASE WHEN $14 THEN $11 ELSE active_since END,due_scanned_until=NULL,
			group_id=CASE WHEN $7 THEN $15::uuid ELSE group_id END
			WHERE workspace_id=$1 AND id=$2::uuid`, workspaceID, id, change.Name, change.Enabled, change.Match, conditions,
			change.Actions != nil, assignee, priority, status, s.now(), setWaitState, setWaitHours, activate, group); err != nil {
			return domain.ArrivalRule{}, arrivalRuleWriteError(err)
		}
		if change.Actions != nil {
			if err := writeArrivalRuleTags(ctx, tx, workspaceID, id, change.Actions.TagIDs); err != nil {
				return domain.ArrivalRule{}, err
			}
		}
		return s.readArrivalRule(ctx, tx, workspaceID, id)
	})
}

// DeleteArrivalRule moves a rule to the trash; the rules after it move up one, and it keeps its place to
// come back to. A rule already there is returned as it is, so a retried delete answers the same; one
// past the trash period is gone.
func (s *Store) DeleteArrivalRule(ctx context.Context, workspaceID, id, agentID string) (domain.ArrivalRule, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.ArrivalRule, error) {
		if err := lockArrivalRules(ctx, tx, workspaceID); err != nil {
			return domain.ArrivalRule{}, err
		}
		if err := s.purgeArrivalRules(ctx, tx, workspaceID); err != nil {
			return domain.ArrivalRule{}, err
		}
		position, deleted, err := lockedArrivalRule(ctx, tx, workspaceID, id)
		if err != nil {
			return domain.ArrivalRule{}, err
		}
		if !deleted {
			if _, err := tx.Exec(ctx, `UPDATE arrival_rules SET deleted_at=$3,deleted_by_agent_id=NULLIF($4,'')::uuid WHERE workspace_id=$1 AND id=$2::uuid`, workspaceID, id, s.now(), agentID); err != nil {
				return domain.ArrivalRule{}, fmt.Errorf("delete arrival rule: %w", err)
			}
			if _, err := tx.Exec(ctx, `UPDATE arrival_rules SET position=position-1 WHERE workspace_id=$1 AND deleted_at IS NULL AND position>$2`, workspaceID, position); err != nil {
				return domain.ArrivalRule{}, fmt.Errorf("close the gap of a deleted arrival rule: %w", err)
			}
		}
		return s.readArrivalRule(ctx, tx, workspaceID, id)
	})
}

func lockedArrivalRule(ctx context.Context, tx pgx.Tx, workspaceID, id string) (int, bool, error) {
	var position int
	var deleted bool
	err := tx.QueryRow(ctx, `SELECT position,deleted_at IS NOT NULL FROM arrival_rules WHERE workspace_id=$1 AND id::text=$2 FOR UPDATE`, workspaceID, id).Scan(&position, &deleted)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, domain.ErrArrivalRuleNotFound
	}
	if err != nil {
		return 0, false, fmt.Errorf("read arrival rule: %w", err)
	}
	return position, deleted, nil
}

// RestoreArrivalRule brings a rule back from the trash to the place it had (past the end: last); the
// rules from there move down one. Its name or the room for it may have been taken meanwhile; then it
// stays in the trash.
func (s *Store) RestoreArrivalRule(ctx context.Context, workspaceID, id string) (domain.ArrivalRule, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.ArrivalRule, error) {
		if err := lockArrivalRules(ctx, tx, workspaceID); err != nil {
			return domain.ArrivalRule{}, err
		}
		if err := s.purgeArrivalRules(ctx, tx, workspaceID); err != nil {
			return domain.ArrivalRule{}, err
		}
		position, deleted, err := lockedArrivalRule(ctx, tx, workspaceID, id)
		if err != nil {
			return domain.ArrivalRule{}, err
		}
		if deleted {
			count, err := liveArrivalRules(ctx, tx, workspaceID)
			if err != nil {
				return domain.ArrivalRule{}, err
			}
			if count >= domain.MaxArrivalRules {
				return domain.ArrivalRule{}, domain.ErrArrivalRuleLimit
			}
			position = placeArrivalRule(position, count+1)
			// A rule after a wait counts its hours from the restore.
			if _, err := tx.Exec(ctx, `UPDATE arrival_rules SET deleted_at=NULL,deleted_by_agent_id=NULL,position=$3,updated_at=$4,due_scanned_until=NULL,
					active_since=CASE WHEN trigger='time' AND enabled THEN $4 ELSE active_since END
				WHERE workspace_id=$1 AND id=$2::uuid`,
				workspaceID, id, position, s.now()); err != nil {
				return domain.ArrivalRule{}, arrivalRuleWriteError(err)
			}
			if _, err := tx.Exec(ctx, `UPDATE arrival_rules SET position=position+1 WHERE workspace_id=$1 AND deleted_at IS NULL AND position>=$2 AND id<>$3::uuid`,
				workspaceID, position, id); err != nil {
				return domain.ArrivalRule{}, fmt.Errorf("make room for the restored arrival rule: %w", err)
			}
		}
		return s.readArrivalRule(ctx, tx, workspaceID, id)
	})
}
