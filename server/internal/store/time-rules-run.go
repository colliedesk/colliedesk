package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/arrivalrules"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// Rules after a wait (#867, docs/user/rules.md): the time rule worker (internal/timerules) lists the
// pairs of a rule and a conversation that are due across every workspace, then runs each in its own
// workspace. A rule runs at most once per conversation and wait: the unique index on its runs
// (migration 20261206011114-time-rules) claims the run, so two servers at once run it once.

// TimeRuleScanOverlap is how far before a rule's last scan the next one looks again, so a wait written
// by a transaction that committed after the scan began is not passed over. A run or a miss already
// recorded keeps a conversation looked at twice from being acted on twice.
const TimeRuleScanOverlap = 2 * time.Minute

// TimeRuleScan is an enabled rule after a wait as a round found it; the round moves its scan mark only
// while the rule stays as it was (updated_at).
type TimeRuleScan struct {
	WorkspaceID string
	RuleID      string
	UpdatedAt   time.Time
}

// TimeRuleCandidate is a conversation due for a rule after a wait, in the wait it was due in.
type TimeRuleCandidate struct {
	WorkspaceID    string
	RuleID         string
	ConversationID string
	WaitStartedAt  time.Time
}

// TimeRuleScans lists the enabled rules after a wait of every workspace, and the database's time as the
// round begins: what a complete round marks as scanned.
func (s *Store) TimeRuleScans(ctx context.Context) ([]TimeRuleScan, time.Time, error) {
	var scans []TimeRuleScan
	var began time.Time
	err := s.db.Privileged(ctx, database.PrivilegeTimeRuleClaim, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT now()`).Scan(&began); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT workspace_id::text,id::text,updated_at FROM arrival_rules
			WHERE deleted_at IS NULL AND enabled AND trigger='time'`)
		if err != nil {
			return err
		}
		scans, err = pgx.CollectRows(rows, pgx.RowToStructByPos[TimeRuleScan])
		return err
	})
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("list rules after a wait: %w", err)
	}
	return scans, began, nil
}

// timeRuleState is the SQL that says whether conversation c is in rule r's state.
const timeRuleState = `((r.wait_state='waiting_on_team' AND c.status='open' AND c.last_public_kind='incoming')
	OR (r.wait_state='pending' AND c.status='pending')
	OR (r.wait_state='open_unassigned' AND c.status='open' AND c.assignee_id IS NULL))`

// timeRuleDue is the SQL of when conversation c is due for rule r: hours after the latest of the wait's
// start, its unassignment (open_unassigned) and the rule's turning on.
const timeRuleDue = `(GREATEST(c.wait_started_at,CASE WHEN r.wait_state='open_unassigned' THEN c.unassigned_since END,r.active_since)
	+ make_interval(hours => r.wait_hours))`

// TimeRulesDue lists, across every workspace, up to limit pairs of an enabled rule after a wait and a
// conversation of its workspace that is in the rule's state and due by now, with no run in this wait and
// not recorded as a miss for this wait and this version of the rule; the earliest due first, then in the
// rules' order. Each rule looks only past its scan mark (less the overlap), on the index of the waits
// (and of unassignments), so a round costs what changed since the last one, not every conversation.
// Other conditions are not read here: RunTimeRule reads them once.
func (s *Store) TimeRulesDue(ctx context.Context, now time.Time, limit int) ([]TimeRuleCandidate, error) {
	var due []TimeRuleCandidate
	err := s.db.Privileged(ctx, database.PrivilegeTimeRuleClaim, func(tx pgx.Tx) error {
		// A rule turned on less than its hours ago has nothing due yet. lo: a wait that began (or an
		// unassignment) after it may be due past the mark. A rule turned on less than its hours before the
		// mark is due for every older wait too.
		rows, err := tx.Query(ctx, `WITH rules AS (
				SELECT r.*,make_interval(hours => r.wait_hours) AS hours,
					CASE WHEN r.due_scanned_until IS NULL
						OR r.active_since + make_interval(hours => r.wait_hours) > r.due_scanned_until - $3::interval
						THEN '-infinity'::timestamptz
						ELSE r.due_scanned_until - $3::interval - make_interval(hours => r.wait_hours) END AS lo
				FROM arrival_rules r WHERE r.deleted_at IS NULL AND r.enabled AND r.trigger='time'
					AND r.active_since <= $1::timestamptz - make_interval(hours => r.wait_hours))
			SELECT r.workspace_id::text,r.id::text,d.id::text,d.wait_started_at FROM rules r
			CROSS JOIN LATERAL (
				SELECT c.id,c.wait_started_at,`+timeRuleDue+` AS due FROM conversations c
				WHERE c.workspace_id=r.workspace_id AND c.status IN ('open','pending')
					AND c.wait_started_at > r.lo AND c.wait_started_at <= $1::timestamptz - r.hours
					AND `+timeRuleState+` AND `+timeRuleDue+` <= $1
				UNION
				SELECT c.id,c.wait_started_at,`+timeRuleDue+` AS due FROM conversations c
				WHERE r.wait_state='open_unassigned' AND c.workspace_id=r.workspace_id AND c.status='open'
					AND c.unassigned_since > r.lo AND c.unassigned_since <= $1::timestamptz - r.hours
					AND c.wait_started_at <= $1::timestamptz - r.hours
					AND `+timeRuleState+` AND `+timeRuleDue+` <= $1) d
			WHERE NOT EXISTS(SELECT 1 FROM conversation_rule_runs x WHERE x.workspace_id=r.workspace_id AND x.rule_id=r.id
					AND x.conversation_id=d.id AND x.wait_started_at=d.wait_started_at)
				AND NOT EXISTS(SELECT 1 FROM time_rule_misses m WHERE m.workspace_id=r.workspace_id AND m.rule_id=r.id
					AND m.conversation_id=d.id AND m.wait_started_at=d.wait_started_at AND m.rule_updated_at=r.updated_at)
			ORDER BY d.due,r.position,r.id,d.id LIMIT $2`, now, limit, TimeRuleScanOverlap)
		if err != nil {
			return err
		}
		due, err = pgx.CollectRows(rows, pgx.RowToStructByPos[TimeRuleCandidate])
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list conversations due for rules after a wait: %w", err)
	}
	return due, nil
}

// MarkTimeRulesScanned records that a round went through everything due for these rules up to mark.
// A rule saved, turned off or deleted since the round listed it keeps its mark (none after a save).
func (s *Store) MarkTimeRulesScanned(ctx context.Context, scans []TimeRuleScan, mark time.Time) error {
	if len(scans) == 0 {
		return nil
	}
	workspaces, ids, versions := make([]string, len(scans)), make([]string, len(scans)), make([]time.Time, len(scans))
	for i, scan := range scans {
		workspaces[i], ids[i], versions[i] = scan.WorkspaceID, scan.RuleID, scan.UpdatedAt
	}
	err := s.db.Privileged(ctx, database.PrivilegeTimeRuleClaim, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE arrival_rules r SET due_scanned_until=$4
			FROM unnest($1::uuid[],$2::uuid[],$3::timestamptz[]) AS s(workspace_id,id,updated_at)
			WHERE r.workspace_id=s.workspace_id AND r.id=s.id AND r.updated_at=s.updated_at
				AND r.deleted_at IS NULL AND r.enabled AND r.trigger='time'`, workspaces, ids, versions, mark)
		return err
	})
	if err != nil {
		return fmt.Errorf("mark rules after a wait scanned: %w", err)
	}
	return nil
}

// insertTimeRuleRun claims the run of a rule after a wait before it acts: none when one exists for the
// wait. It is recorded applied with nothing applied, and filled in (or marked failed) after.
const insertTimeRuleRun = `INSERT INTO conversation_rule_runs(workspace_id,conversation_id,rule_id,rule_name,outcome,wait_state,wait_hours,wait_started_at)
	VALUES($1,$2,$3::uuid,$4,'applied',$5,$6,$7)
	ON CONFLICT (workspace_id,rule_id,conversation_id,wait_started_at) WHERE wait_started_at IS NOT NULL DO NOTHING
	RETURNING id::text`

// RunTimeRule runs one rule after a wait on one conversation while it is still due, in its workspace.
// With the conversation locked it reads the rule and the conversation again: a rule turned off, deleted
// or changed, or a conversation that started a new wait or left the state, is left alone. Conditions
// that do not match are recorded as a miss, so the conversation is not read again for this wait. A rule
// that fails is rolled back, recorded failed once for the wait and logged; it returns no error, so the
// round goes on. It says whether the rule ran.
func (s *Store) RunTimeRule(ctx context.Context, candidate TimeRuleCandidate, now time.Time) (bool, error) {
	return scoped(ctx, s, candidate.WorkspaceID, func(tx pgx.Tx) (bool, error) {
		var target ruleTarget
		var lastKind *string
		var waitStarted time.Time
		var unassignedSince *time.Time
		var assigneeID, priority, groupID *string
		var tagIDs []string
		err := tx.QueryRow(ctx, `SELECT c.status,c.last_public_kind,c.assignee_id::text,c.priority,c.wait_started_at,c.unassigned_since,c.group_id::text,
				ARRAY(SELECT t.tag_id::text FROM conversation_tags t WHERE t.workspace_id=c.workspace_id AND t.conversation_id=c.id)
			FROM conversations c WHERE c.workspace_id=$1 AND c.id::text=$2 FOR UPDATE`, candidate.WorkspaceID, candidate.ConversationID).
			Scan(&target.status, &lastKind, &assigneeID, &priority, &waitStarted, &unassignedSince, &groupID, &tagIDs)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("lock a conversation for a rule after a wait: %w", err)
		}
		if !waitStarted.Equal(candidate.WaitStartedAt) {
			return false, nil
		}
		if assigneeID != nil {
			target.assigneeID = *assigneeID
		}
		if priority != nil {
			target.priority = *priority
		}
		if groupID != nil {
			target.groupID = *groupID
		}
		target.tagIDs = make(map[string]bool, len(tagIDs))
		for _, id := range tagIDs {
			target.tagIDs[id] = true
		}
		rules, err := loadRules(ctx, tx, candidate.WorkspaceID, `AND r.trigger='time' AND r.id::text=$2`, candidate.RuleID)
		if err != nil || len(rules) == 0 || rules[0].wait == nil {
			return false, err
		}
		rule := rules[0]
		if !timeRuleIsDue(rule, target, lastKind, waitStarted, unassignedSince, now) {
			return false, nil
		}
		if len(rule.conditions) > 0 {
			message, err := timeRuleMessage(ctx, tx, candidate.WorkspaceID, candidate.ConversationID)
			if err != nil {
				return false, err
			}
			if !arrivalrules.Matches(arrivalrules.Rule{Match: "all", Conditions: rule.conditions}, arrivalrules.Prepare(message)) {
				if _, err := tx.Exec(ctx, `INSERT INTO time_rule_misses(workspace_id,rule_id,conversation_id,wait_started_at,rule_updated_at)
					SELECT $1,r.id,$3,$4,r.updated_at FROM arrival_rules r WHERE r.workspace_id=$1 AND r.id::text=$2
					ON CONFLICT (workspace_id,rule_id,conversation_id) DO UPDATE SET wait_started_at=EXCLUDED.wait_started_at,rule_updated_at=EXCLUDED.rule_updated_at`,
					candidate.WorkspaceID, candidate.RuleID, candidate.ConversationID, waitStarted); err != nil {
					return false, fmt.Errorf("record a rule after a wait that did not match: %w", err)
				}
				return false, nil
			}
		}
		rule.wait.Since = waitStarted
		var runID string
		err = tx.QueryRow(ctx, insertTimeRuleRun, candidate.WorkspaceID, candidate.ConversationID, rule.id, rule.name,
			rule.wait.State, rule.wait.Hours, waitStarted).Scan(&runID)
		if errors.Is(err, pgx.ErrNoRows) {
			// Another server ran it for this wait.
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("claim a rule after a wait: %w", err)
		}
		if err := applyTimeRule(ctx, tx, candidate, rule, target, runID); err != nil {
			slog.Warn("rules after a wait: a rule failed and was skipped", "workspace", candidate.WorkspaceID, "rule", rule.id,
				"conversation", candidate.ConversationID, "error", err)
			failure := err.Error()
			args, argsErr := arrivalRuleRunArgs(candidate.WorkspaceID, candidate.ConversationID, rule, "failed", nil, nil, failure)
			if argsErr != nil {
				return false, argsErr
			}
			if _, err := tx.Exec(ctx, `UPDATE conversation_rule_runs SET outcome='failed',applied='[]',skipped='[]',error=$3
				WHERE workspace_id=$1 AND id=$2::uuid`, candidate.WorkspaceID, runID, args[7]); err != nil {
				return false, fmt.Errorf("record a failed rule after a wait: %w", err)
			}
		}
		return true, nil
	})
}

// timeRuleIsDue says whether the conversation, as locked, is in the rule's state and due by now.
func timeRuleIsDue(rule loadedArrivalRule, has ruleTarget, lastKind *string, waitStarted time.Time, unassignedSince *time.Time, now time.Time) bool {
	from := waitStarted
	switch rule.wait.State {
	case domain.RuleWaitWaitingOnTeam:
		if has.status != "open" || lastKind == nil || *lastKind != "incoming" {
			return false
		}
	case domain.RuleWaitPending:
		if has.status != "pending" {
			return false
		}
	case domain.RuleWaitOpenUnassigned:
		if has.status != "open" || has.assigneeID != "" {
			return false
		}
		if unassignedSince != nil && unassignedSince.After(from) {
			from = *unassignedSince
		}
	default:
		return false
	}
	if rule.activeSince != nil && rule.activeSince.After(from) {
		from = *rule.activeSince
	}
	return !from.Add(time.Duration(rule.wait.Hours) * time.Hour).After(now)
}

// timeRuleMessage is what the conditions of a rule after a wait read: the contact's address, the
// conversation's subject and the customer's first message still on the timeline (its first 64 KB).
func timeRuleMessage(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string) (arrivalrules.Message, error) {
	var message arrivalrules.Message
	if err := tx.QueryRow(ctx, `SELECT c.subject,COALESCE(ct.email,''),
			COALESCE((SELECT left(m.body,$3) FROM messages m WHERE m.workspace_id=c.workspace_id AND m.conversation_id=c.id AND m.kind='incoming'
				AND m.detached_at IS NULL
				ORDER BY m.created_at,m.id LIMIT 1),'')
		FROM conversations c LEFT JOIN contacts ct ON ct.workspace_id=c.workspace_id AND ct.id=c.contact_id
		WHERE c.workspace_id=$1 AND c.id::text=$2`, workspaceID, conversationID, arrivalrules.MaxBody).Scan(&message.Subject, &message.From, &message.Body); err != nil {
		return message, fmt.Errorf("read a conversation for a rule after a wait: %w", err)
	}
	return message, nil
}

// applyTimeRule takes the actions of a rule after a wait that change something, and records them on
// the claimed run, in one savepoint sent in one round trip.
func applyTimeRule(ctx context.Context, tx pgx.Tx, candidate TimeRuleCandidate, rule loadedArrivalRule, has ruleTarget, runID string) error {
	steps, applied, skipped, _ := ruleSteps(candidate.WorkspaceID, candidate.ConversationID, rule, &has)
	args, err := arrivalRuleRunArgs(candidate.WorkspaceID, candidate.ConversationID, rule, "applied", applied, skipped, "")
	if err != nil {
		return err
	}
	steps = append(steps, func(b *pgx.Batch) {
		b.Queue(`UPDATE conversation_rule_runs SET applied=$3,skipped=$4 WHERE workspace_id=$1 AND id=$2::uuid`,
			candidate.WorkspaceID, runID, args[5], args[6])
	})
	if step := groupStep(candidate.WorkspaceID, candidate.ConversationID, rule, applied, ruleRun{"r.id=$7::uuid", runID}); step != nil {
		steps = append(steps, step)
	}
	return inArrivalRuleSavepoint(ctx, tx, func(batch *pgx.Batch) {
		for _, queue := range steps {
			queue(batch)
		}
	}, func(results pgx.BatchResults) error {
		for range steps {
			if _, err := results.Exec(); err != nil {
				return fmt.Errorf("apply a rule after a wait: %w", err)
			}
		}
		return nil
	})
}
