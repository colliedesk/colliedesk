package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// Moving conversations between groups (#442, docs/internals/groups.md). The person, the API, MCP, bulk
// changes and rules all move through moveToGroupSQL, so all of them unassign the same people. Lock order
// of every writer: the agent row, then the group, then the conversations (by id), then tags.

// outsideGroup is true for a conversation c whose assignee does not work in the group $3: only open and
// pending work moves to the group's queue (openAssigned), and a group with no one active takes no one off.
const outsideGroup = `c.assignee_id IS NOT NULL AND c.` + openAssigned + `
	AND EXISTS(SELECT 1 FROM agent_group_members m JOIN agents a ON a.workspace_id=m.workspace_id AND a.id=m.agent_id AND a.deactivated_at IS NULL
		WHERE m.workspace_id=c.workspace_id AND m.group_id=$3::uuid AND m.removed_at IS NULL)
	AND NOT EXISTS(SELECT 1 FROM agent_group_members m
		WHERE m.workspace_id=c.workspace_id AND m.group_id=$3::uuid AND m.agent_id=c.assignee_id AND m.removed_at IS NULL)`

// moveToGroupSQL is the CTEs that move the conversations $2 of workspace $1 into the group $3 (null
// takes them out), by the source $5. A conversation already there is left as it is. Unless the caller
// names the assignee itself ($4), an assignee outside the group is removed; done returns who that was.
// $6 moves their updated_at. also narrows which conversations move.
func moveToGroupSQL(also string) string {
	return `moved AS (
		SELECT c.id,c.assignee_id AS was,(NOT $4::boolean AND ` + outsideGroup + `) AS out FROM conversations c
		WHERE c.workspace_id=$1 AND c.id=ANY($2::uuid[]) AND c.group_id IS DISTINCT FROM $3::uuid ` + also + `
		ORDER BY c.id FOR NO KEY UPDATE OF c
	), done AS (
		UPDATE conversations c SET group_id=$3::uuid,group_source=$5,updated_at=CASE WHEN $6::boolean THEN now() ELSE c.updated_at END,
			assignee_id=CASE WHEN m.out THEN NULL ELSE c.assignee_id END,
			assigned_at=CASE WHEN m.out THEN NULL ELSE c.assigned_at END,
			assigned_by_agent_id=CASE WHEN m.out THEN NULL ELSE c.assigned_by_agent_id END
		FROM moved m WHERE c.workspace_id=$1 AND c.id=m.id
		RETURNING m.was,m.out
	)`
}

// lockTargetGroup takes the share lock of the group conversations are about to move into, before any
// conversation row is touched, and refuses one they cannot move into: unknown, of another workspace, or
// archived (unless every one of them is in it already). An archive or a delete waits for the move.
func lockTargetGroup(ctx context.Context, tx pgx.Tx, workspaceID, groupID string, ids []string) error {
	if !savedReplyID.MatchString(groupID) {
		return domain.UnknownGroup()
	}
	var archived bool
	err := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM agent_groups WHERE workspace_id=$1 AND id=$2 FOR SHARE`,
		workspaceID, groupID).Scan(&archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.UnknownGroup()
	}
	if err != nil {
		return fmt.Errorf("lock group: %w", err)
	}
	if !archived {
		return nil
	}
	var elsewhere bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM conversations WHERE workspace_id=$1 AND id=ANY($2::uuid[]) AND group_id IS DISTINCT FROM $3::uuid)`,
		workspaceID, ids, groupID).Scan(&elsewhere); err != nil {
		return fmt.Errorf("read conversation groups: %w", err)
	}
	if elsewhere {
		return domain.UnknownGroup()
	}
	return nil
}

// ruleGroupStep is the statement of a rule that puts a conversation in a group, sent in the rule's own
// batch: the group still in use is locked, the conversation moves, and a removed assignee is added to the
// applied actions of the run that run names (a condition on conversation_rule_runs r, its value $7). A
// rule that assigns someone ($4) removes no one.
func ruleGroupStep(run string) string {
	return `WITH g AS (SELECT id FROM agent_groups WHERE workspace_id=$1 AND id=$3::uuid AND archived_at IS NULL FOR SHARE), ` +
		moveToGroupSQL(`AND EXISTS(SELECT 1 FROM g)`) + `
		UPDATE conversation_rule_runs r SET applied=jsonb_insert(r.applied,'{0}',
			jsonb_build_object('action','` + domain.RuleActionUnassign + `','agent',jsonb_build_object('id',a.id,'name',COALESCE(NULLIF(a.display_name,''),a.email))),true)
		FROM done d JOIN agents a ON a.workspace_id=$1 AND a.id=d.was
		WHERE d.out AND r.workspace_id=$1 AND ` + run
}

// groupMove is a change of group a call asks for. ID nil takes the conversations out of their group.
// AssigneeNamed says the same call chose the assignee, who is then kept.
type groupMove struct {
	ID            *string
	AssigneeNamed bool
	Source        string
}

// moveToGroup moves the conversations and reports how many lost an assignee outside the group. The
// caller holds lockTargetGroup.
func moveToGroup(ctx context.Context, tx pgx.Tx, workspaceID string, ids []string, move groupMove) (int, error) {
	var unassigned int
	if err := tx.QueryRow(ctx, `WITH `+moveToGroupSQL("")+` SELECT count(*) FILTER (WHERE out) FROM done`,
		workspaceID, ids, move.ID, move.AssigneeNamed, move.Source, true).Scan(&unassigned); err != nil {
		return 0, fmt.Errorf("move to group: %w", err)
	}
	return unassigned, nil
}

// groupSourceOf says who a call by a person or by a token is.
func groupSourceOf(tokenID string) string {
	if tokenID != "" {
		return domain.GroupSourceToken
	}
	return domain.GroupSourcePerson
}

// resolveGroupFilter turns the values of the `group` filter into the ids it matches and whether it
// matches no group. An id this workspace has no group for is refused; an archived group still filters.
func resolveGroupFilter(ctx context.Context, tx pgx.Tx, workspaceID, agentID string, values []string) ([]string, bool, error) {
	if len(values) == 0 {
		return nil, false, nil
	}
	named, mine, none := []string{}, false, false
	for _, value := range values {
		switch value {
		case domain.GroupFilterMine:
			mine = true
		case domain.GroupFilterNone:
			none = true
		default:
			named = append(named, value)
		}
	}
	ids := []string{}
	if len(named) > 0 {
		var known int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM agent_groups WHERE workspace_id=$1 AND id=ANY($2::uuid[])`, workspaceID, named).Scan(&known); err != nil {
			return nil, false, fmt.Errorf("read filtered groups: %w", err)
		}
		if known != len(uniqueFold(named)) {
			return nil, false, &domain.GroupError{Message: "group names a group this workspace does not have. List them with GET /api/v1/groups."}
		}
		ids = named
	}
	if mine {
		rows, err := tx.Query(ctx, `SELECT group_id::text FROM agent_group_members WHERE workspace_id=$1 AND agent_id=$2::uuid AND removed_at IS NULL`,
			workspaceID, optionalID(agentID))
		if err != nil {
			return nil, false, fmt.Errorf("read the caller's groups: %w", err)
		}
		own, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, false, fmt.Errorf("read the caller's groups: %w", err)
		}
		ids = append(ids, own...)
	}
	return ids, none, nil
}

// CheckGroupFilter refuses a `group` filter naming a group the workspace does not have, so a saved view
// always opens.
func (s *Store) CheckGroupFilter(ctx context.Context, workspaceID string, values []string) error {
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		_, _, err := resolveGroupFilter(ctx, tx, workspaceID, "", values)
		return struct{}{}, err
	})
	return err
}
