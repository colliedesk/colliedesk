package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/export"
)

// exportGroups writes every group, archived ones included, with its people and those waiting to join.
func exportGroups(ctx context.Context, tx pgx.Tx, workspaceID string, sink export.Sink) error {
	members := map[string][]export.GroupMember{}
	rows, err := tx.Query(ctx, `SELECT group_id::text,agent_id::text,source,added_at,removed_at FROM agent_group_members
		WHERE workspace_id=$1 ORDER BY group_id,added_at,agent_id`, workspaceID)
	if err != nil {
		return fmt.Errorf("export group members: %w", err)
	}
	var groupID string
	var member export.GroupMember
	if _, err := pgx.ForEachRow(rows, []any{&groupID, &member.AgentID, &member.Source, &member.AddedAt, &member.RemovedAt}, func() error {
		item := member
		item.AddedAt, item.RemovedAt = domain.UTC(item.AddedAt), domain.UTCOptional(item.RemovedAt)
		members[groupID] = append(members[groupID], item)
		return nil
	}); err != nil {
		return fmt.Errorf("export group members: %w", err)
	}
	waiting := map[string][]export.GroupWaiting{}
	rows, err = tx.Query(ctx, `SELECT group_id::text,source,external_id,name,email,inactive_at_source,agent_id::text,dismissed_at FROM agent_group_waiting
		WHERE workspace_id=$1 ORDER BY group_id,source,external_id`, workspaceID)
	if err != nil {
		return fmt.Errorf("export waiting group members: %w", err)
	}
	var person export.GroupWaiting
	if _, err := pgx.ForEachRow(rows, []any{&groupID, &person.Source, &person.ExternalID, &person.Name, &person.Email, &person.InactiveAtSource, &person.AgentID, &person.DismissedAt}, func() error {
		item := person
		item.DismissedAt = domain.UTCOptional(item.DismissedAt)
		waiting[groupID] = append(waiting[groupID], item)
		return nil
	}); err != nil {
		return fmt.Errorf("export waiting group members: %w", err)
	}
	// A workspace has at most 300 groups, so they are read at once before the first is written.
	rows, err = tx.Query(ctx, `SELECT id::text,name,description,created_by_agent_id::text,created_at,updated_at,archived_at,archived_by_agent_id::text
		FROM agent_groups WHERE workspace_id=$1 ORDER BY created_at,id`, workspaceID)
	if err != nil {
		return fmt.Errorf("export groups: %w", err)
	}
	groups, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (export.Group, error) {
		var group export.Group
		return group, row.Scan(&group.ID, &group.Name, &group.Description, &group.CreatedByAgentID, &group.CreatedAt, &group.UpdatedAt, &group.ArchivedAt, &group.ArchivedByAgentID)
	})
	if err != nil {
		return fmt.Errorf("export groups: %w", err)
	}
	for _, group := range groups {
		group.CreatedAt, group.UpdatedAt, group.ArchivedAt = domain.UTC(group.CreatedAt), domain.UTC(group.UpdatedAt), domain.UTCOptional(group.ArchivedAt)
		group.Members, group.Waiting = members[group.ID], waiting[group.ID]
		if err := sink.Group(group); err != nil {
			return err
		}
	}
	return nil
}
