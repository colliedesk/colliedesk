package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/arrivalrules"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// CauseRule is the cause of a status an arrival rule set as the conversation opened.
const CauseRule = "rule"

// failingArrivalRules are rules a test makes fail inside their savepoint (FailArrivalRuleForTest).
var failingArrivalRules sync.Map

// FailArrivalRuleForTest makes the rule with this id fail with a real SQL error each time it would
// apply, as a rule whose write breaks would. Only tests call it; a rule id belongs to one test, so
// tests that run at once never see each other's.
func FailArrivalRuleForTest(ruleID string) { failingArrivalRules.Store(ruleID, true) }

// loadedArrivalRule is an enabled rule as the message path and the time rule worker read it.
type loadedArrivalRule struct {
	id, name, match string
	conditions      []domain.ArrivalRuleCondition
	assignee        *domain.ArrivalRuleAssignee
	tags            []domain.NamedRef
	priority        *string
	status          *string
	group           *domain.ConversationGroup
	// wait is set on a rule after a wait, with the run's wait once it is known; its conditions are
	// the shown ones, without the waited condition.
	wait        *domain.RuleRunWait
	activeSince *time.Time
}

// applyArrivalRules runs the workspace's arrival rules on a conversation a customer's message just
// opened, in the caller's transaction and on its connection only. The first enabled rule that matches
// applies; a rule that fails is rolled back to its savepoint, recorded as failed and logged, and the
// next one that matches is tried. Nothing a rule does can fail the message: an error reading the rules
// is logged and the conversation opens as it is. It returns the conversation's status afterwards.
func (s *Store) applyArrivalRules(ctx context.Context, tx pgx.Tx, workspaceID, conversationID, status string, message arrivalrules.Message) (string, error) {
	rules, err := loadArrivalRules(ctx, tx, workspaceID)
	if err != nil {
		slog.Warn("arrival rules: cannot read them; the conversation opens without", "workspace", workspaceID, "conversation", conversationID, "error", err)
		return status, nil
	}
	if len(rules) == 0 {
		return status, nil
	}
	prepared := arrivalrules.Prepare(message)
	for _, rule := range rules {
		if !arrivalrules.Matches(arrivalrules.Rule{Match: rule.match, Conditions: rule.conditions}, prepared) {
			continue
		}
		set, err := applyArrivalRule(ctx, tx, workspaceID, conversationID, rule)
		if err == nil {
			if set != "" {
				status = set
			}
			return status, nil
		}
		slog.Warn("arrival rules: a rule failed and was skipped", "workspace", workspaceID, "rule", rule.id, "conversation", conversationID, "error", err)
		if err := recordArrivalRuleRun(ctx, tx, workspaceID, conversationID, rule, "failed", nil, nil, err.Error()); err != nil {
			return status, err
		}
	}
	return status, nil
}

// arrivalRuleSavepoint names the savepoint a rule's read or write runs in.
const arrivalRuleSavepoint = "arrival_rule"

// inArrivalRuleSavepoint sends the statements queue adds between SAVEPOINT and RELEASE in one round
// trip, and read takes their results in order. On an error the statements are rolled back to the
// savepoint and the caller's transaction stays usable.
func inArrivalRuleSavepoint(ctx context.Context, tx pgx.Tx, queue func(*pgx.Batch), read func(pgx.BatchResults) error) error {
	batch := &pgx.Batch{}
	batch.Queue("SAVEPOINT " + arrivalRuleSavepoint)
	queue(batch)
	batch.Queue("RELEASE SAVEPOINT " + arrivalRuleSavepoint)
	results := tx.SendBatch(ctx, batch)
	_, err := results.Exec()
	if err == nil {
		err = read(results)
	}
	if err == nil {
		_, err = results.Exec()
	}
	if closed := results.Close(); err == nil {
		err = closed
	}
	if err != nil {
		if _, undo := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT "+arrivalRuleSavepoint); undo != nil {
			return errors.Join(err, undo)
		}
		if _, undo := tx.Exec(ctx, "RELEASE SAVEPOINT "+arrivalRuleSavepoint); undo != nil {
			return errors.Join(err, undo)
		}
	}
	return err
}

// loadArrivalRules reads the enabled arrival rules in order, inside a savepoint so a failure leaves
// the transaction usable. The conditions come as two arrays, which read faster than JSON.
func loadArrivalRules(ctx context.Context, tx pgx.Tx, workspaceID string) ([]loadedArrivalRule, error) {
	return loadRules(ctx, tx, workspaceID, `AND r.trigger='arrival'`)
}

// loadRules reads the enabled rules that filter (on r, from $2 on) keeps, in order.
func loadRules(ctx context.Context, tx pgx.Tx, workspaceID, filter string, args ...any) ([]loadedArrivalRule, error) {
	var rules []loadedArrivalRule
	err := inArrivalRuleSavepoint(ctx, tx, func(batch *pgx.Batch) {
		batch.Queue(`SELECT r.id::text,r.name,r.match,r.wait_state,r.wait_hours,r.active_since,
				ARRAY(SELECT c->>'field' FROM jsonb_array_elements(r.conditions) WITH ORDINALITY e(c,n) ORDER BY n),
				ARRAY(SELECT c->>'value' FROM jsonb_array_elements(r.conditions) WITH ORDINALITY e(c,n) ORDER BY n),
				r.assignee_id::text,COALESCE(NULLIF(a.display_name,''),a.email,''),a.deactivated_at IS NULL,r.priority,r.status,
				ARRAY(SELECT t.id::text FROM arrival_rule_tags rt JOIN tags t ON t.workspace_id=rt.workspace_id AND t.id=rt.tag_id
					WHERE rt.workspace_id=r.workspace_id AND rt.rule_id=r.id ORDER BY lower(t.name),t.id),
				ARRAY(SELECT t.name FROM arrival_rule_tags rt JOIN tags t ON t.workspace_id=rt.workspace_id AND t.id=rt.tag_id
					WHERE rt.workspace_id=r.workspace_id AND rt.rule_id=r.id ORDER BY lower(t.name),t.id),
				(SELECT jsonb_build_object('id',g.id,'name',g.name,'archived',g.archived_at IS NOT NULL) FROM agent_groups g
					WHERE g.workspace_id=r.workspace_id AND g.id=r.group_id)
			FROM arrival_rules r LEFT JOIN agents a ON a.workspace_id=r.workspace_id AND a.id=r.assignee_id
			WHERE r.workspace_id=$1 AND r.deleted_at IS NULL AND r.enabled `+filter+` ORDER BY r.position,r.id`, append([]any{workspaceID}, args...)...)
	}, func(results pgx.BatchResults) error {
		rows, err := results.Query()
		if err != nil {
			return fmt.Errorf("read arrival rules: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var rule loadedArrivalRule
			var fields, values, tagIDs, tagNames []string
			var assigneeID *string
			var assigneeName string
			var active bool
			var waitState *string
			var waitHours *int
			if err := rows.Scan(&rule.id, &rule.name, &rule.match, &waitState, &waitHours, &rule.activeSince, &fields, &values, &assigneeID, &assigneeName, &active, &rule.priority, &rule.status,
				&tagIDs, &tagNames, &rule.group); err != nil {
				return fmt.Errorf("scan arrival rule: %w", err)
			}
			if len(fields) != len(values) || len(tagIDs) != len(tagNames) {
				return fmt.Errorf("read arrival rule %s: conditions or tags do not pair up", rule.id)
			}
			rule.conditions = make([]domain.ArrivalRuleCondition, len(fields))
			for i := range fields {
				rule.conditions[i] = domain.ArrivalRuleCondition{Field: fields[i], Value: values[i]}
			}
			if waitState != nil && waitHours != nil {
				rule.conditions = arrivalrules.ShownConditions(rule.conditions)
				rule.wait = &domain.RuleRunWait{State: *waitState, Hours: *waitHours}
			}
			for i := range tagIDs {
				rule.tags = append(rule.tags, domain.NamedRef{ID: tagIDs[i], Name: tagNames[i]})
			}
			if assigneeID != nil {
				rule.assignee = &domain.ArrivalRuleAssignee{ID: *assigneeID, Name: assigneeName, Active: active}
			}
			rules = append(rules, rule)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterate arrival rules: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rules, nil
}

// ruleTarget is what a conversation has now, so a rule after a wait leaves alone what it already has.
type ruleTarget struct {
	assigneeID, priority, status, groupID string
	tagIDs                                map[string]bool
}

// ruleRun names the run a rule's steps belong to: a condition on conversation_rule_runs r whose value is
// $7 of ruleGroupStep, for the step that adds a removed assignee to what the run applied.
type ruleRun struct{ where, value string }

// ruleSteps are the statements that take a rule's actions, with what they apply and skip and the status
// they set. Given what the conversation has (a rule after a wait), an action that changes nothing is
// left out, and a change also moves the conversation's updated_at.
func ruleSteps(workspaceID, conversationID string, rule loadedArrivalRule, has *ruleTarget) ([]func(*pgx.Batch), []domain.ArrivalRuleApplied, []domain.ArrivalRuleSkipped, string) {
	applied, skipped := []domain.ArrivalRuleApplied{}, []domain.ArrivalRuleSkipped{}
	// The group comes first in what was applied: it is where the conversation goes, the rest follows.
	if rule.group != nil && (has == nil || has.groupID != rule.group.ID) {
		named := &domain.NamedRef{ID: rule.group.ID, Name: rule.group.Name}
		if rule.group.Archived {
			skipped = append(skipped, domain.ArrivalRuleSkipped{Action: domain.RuleActionGroup, Reason: domain.RuleWarningGroupArchived, Group: named})
		} else {
			applied = append(applied, domain.ArrivalRuleApplied{Action: domain.RuleActionGroup, Group: named})
		}
	}
	var steps []func(*pgx.Batch)
	step := func(sql string, args ...any) { steps = append(steps, func(b *pgx.Batch) { b.Queue(sql, args...) }) }
	if _, failing := failingArrivalRules.Load(rule.id); failing {
		step(`SELECT 1/0`)
	}
	if rule.assignee != nil && (has == nil || has.assigneeID != rule.assignee.ID) {
		agent := &domain.NamedRef{ID: rule.assignee.ID, Name: rule.assignee.Name}
		if rule.assignee.Active {
			// Like AI's assignment, by no person: the assignee sees it under "assigned to you".
			step(`UPDATE conversations SET assignee_id=$3::uuid,assigned_at=now(),assigned_by_agent_id=NULL
				WHERE workspace_id=$1 AND id=$2`, workspaceID, conversationID, rule.assignee.ID)
			applied = append(applied, domain.ArrivalRuleApplied{Action: domain.RuleActionAssign, Agent: agent})
		} else {
			skipped = append(skipped, domain.ArrivalRuleSkipped{Action: domain.RuleActionAssign, Reason: domain.RuleWarningAgentInactive, Agent: agent})
		}
	}
	tags := rule.tags
	if has != nil {
		tags = nil
		for _, tag := range rule.tags {
			if !has.tagIDs[tag.ID] {
				tags = append(tags, tag)
			}
		}
	}
	if len(tags) > 0 {
		ids := make([]string, len(tags))
		for i, tag := range tags {
			ids[i] = tag.ID
		}
		step(`INSERT INTO conversation_tags(workspace_id,conversation_id,tag_id) SELECT $1,$2,t.id FROM tags t
			WHERE t.workspace_id=$1 AND t.id::text=ANY($3) ON CONFLICT DO NOTHING`, workspaceID, conversationID, ids)
		applied = append(applied, domain.ArrivalRuleApplied{Action: domain.RuleActionAddTags, Tags: tags})
	}
	if rule.priority != nil && (has == nil || has.priority != *rule.priority) {
		step(`UPDATE conversations SET priority=$3 WHERE workspace_id=$1 AND id=$2`, workspaceID, conversationID, *rule.priority)
		applied = append(applied, domain.ArrivalRuleApplied{Action: domain.RuleActionPriority, Priority: *rule.priority})
	}
	set := ""
	if rule.status != nil && (has == nil || has.status != *rule.status) {
		// Quiet: a status a rule sets tells the customer nothing and asks no rating. The cause is set
		// for this one change and cleared after it (setStatusCause).
		step(statusCauseSQL, "", "", CauseRule, "on")
		step(`UPDATE conversations SET status=$3 WHERE workspace_id=$1 AND id=$2`, workspaceID, conversationID, *rule.status)
		step(statusCauseSQL, "", "", "", "")
		applied = append(applied, domain.ArrivalRuleApplied{Action: domain.RuleActionStatus, Status: *rule.status})
		set = *rule.status
	}
	if has != nil && len(applied) > 0 {
		step(`UPDATE conversations SET updated_at=now() WHERE workspace_id=$1 AND id=$2`, workspaceID, conversationID)
	}
	return steps, applied, skipped, set
}

// groupStep moves the conversation into the group of the rule, after its other steps and the write of
// its run: a status the rule sets is in place by then, and a removed assignee goes onto the run. It is
// nil when the rule moves it nowhere.
func groupStep(workspaceID, conversationID string, rule loadedArrivalRule, applied []domain.ArrivalRuleApplied, run ruleRun) func(*pgx.Batch) {
	if len(applied) == 0 || applied[0].Action != domain.RuleActionGroup {
		return nil
	}
	return func(b *pgx.Batch) {
		b.Queue(ruleGroupStep(run.where), workspaceID, []string{conversationID}, rule.group.ID, rule.assignee != nil && rule.assignee.Active, domain.GroupSourceRule, false, run.value)
	}
}

// applyArrivalRule takes a rule's actions and records its run in one savepoint, sent in one round
// trip. It returns the status it set, if any. On an error everything it did is rolled back.
func applyArrivalRule(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string, rule loadedArrivalRule) (string, error) {
	steps, applied, skipped, set := ruleSteps(workspaceID, conversationID, rule, nil)
	run, err := arrivalRuleRunArgs(workspaceID, conversationID, rule, "applied", applied, skipped, "")
	if err != nil {
		return "", err
	}
	steps = append(steps, func(b *pgx.Batch) { b.Queue(insertArrivalRuleRun, run...) })
	// An arrival rule runs once on a conversation: its run is the one of this rule without a wait.
	if step := groupStep(workspaceID, conversationID, rule, applied, ruleRun{"r.conversation_id=($2::uuid[])[1] AND r.wait_started_at IS NULL AND r.rule_id=$7::uuid", rule.id}); step != nil {
		steps = append(steps, step)
	}
	err = inArrivalRuleSavepoint(ctx, tx, func(batch *pgx.Batch) {
		for _, queue := range steps {
			queue(batch)
		}
	}, func(results pgx.BatchResults) error {
		for range steps {
			if _, err := results.Exec(); err != nil {
				return fmt.Errorf("apply arrival rule: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return set, nil
}

const insertArrivalRuleRun = `INSERT INTO conversation_rule_runs(workspace_id,conversation_id,rule_id,rule_name,outcome,applied,skipped,error)
	VALUES($1,$2,$3::uuid,$4,$5,$6,$7,$8)`

// arrivalRuleRunArgs are the arguments of insertArrivalRuleRun.
func arrivalRuleRunArgs(workspaceID, conversationID string, rule loadedArrivalRule, outcome string,
	applied []domain.ArrivalRuleApplied, skipped []domain.ArrivalRuleSkipped, failure string) ([]any, error) {
	if applied == nil {
		applied = []domain.ArrivalRuleApplied{}
	}
	if skipped == nil {
		skipped = []domain.ArrivalRuleSkipped{}
	}
	appliedJSON, err := json.Marshal(applied)
	if err != nil {
		return nil, err
	}
	skippedJSON, err := json.Marshal(skipped)
	if err != nil {
		return nil, err
	}
	var reason *string
	if outcome == "failed" {
		if utf8.RuneCountInString(failure) > 1000 {
			failure = string([]rune(failure)[:1000])
		}
		reason = &failure
	}
	return []any{workspaceID, conversationID, rule.id, rule.name, outcome, appliedJSON, skippedJSON, reason}, nil
}

// recordArrivalRuleRun records a run outside a rule's savepoint: a failed one stays recorded after its
// rule's writes are rolled back.
func recordArrivalRuleRun(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string, rule loadedArrivalRule, outcome string,
	applied []domain.ArrivalRuleApplied, skipped []domain.ArrivalRuleSkipped, failure string) error {
	args, err := arrivalRuleRunArgs(workspaceID, conversationID, rule, outcome, applied, skipped, failure)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, insertArrivalRuleRun, args...); err != nil {
		return fmt.Errorf("record arrival rule run: %w", err)
	}
	return nil
}

// arrivalRuleRuns reads the rules that ran on a conversation, oldest first: as it opened, and after a
// wait (with their wait).
func arrivalRuleRuns(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string) (arrival, waited []domain.ArrivalRuleRun, err error) {
	rows, err := tx.Query(ctx, `SELECT rule_id::text,rule_name,ran_at,outcome,applied,skipped,wait_state,wait_hours,wait_started_at FROM conversation_rule_runs
		WHERE workspace_id=$1 AND conversation_id=$2 ORDER BY ran_at,id`, workspaceID, conversationID)
	if err != nil {
		return nil, nil, fmt.Errorf("read arrival rule runs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var run domain.ArrivalRuleRun
		var applied, skipped []byte
		var waitState *string
		var waitHours *int
		var waitSince *time.Time
		if err := rows.Scan(&run.RuleID, &run.Name, &run.At, &run.Outcome, &applied, &skipped, &waitState, &waitHours, &waitSince); err != nil {
			return nil, nil, fmt.Errorf("scan arrival rule run: %w", err)
		}
		if err := json.Unmarshal(applied, &run.Applied); err != nil {
			return nil, nil, err
		}
		if err := json.Unmarshal(skipped, &run.Skipped); err != nil {
			return nil, nil, err
		}
		run.At = domain.UTC(run.At)
		if waitState != nil && waitHours != nil && waitSince != nil {
			run.Wait = &domain.RuleRunWait{State: *waitState, Hours: *waitHours, Since: domain.UTC(*waitSince)}
			waited = append(waited, run)
		} else {
			arrival = append(arrival, run)
		}
	}
	return arrival, waited, rows.Err()
}
