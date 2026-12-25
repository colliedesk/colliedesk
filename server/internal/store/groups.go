package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Groups and who is in them (#442). A group that was ever used is archived, never removed, so no
// conversation loses it. Moving a conversation into one is conversation-group.go.

// GroupInput is a new group. Source says who adds its members: domain.GroupSourcePerson or Token.
type GroupInput struct {
	Name, Description string
	AgentIDs          []string
	Source            string
}

// GroupChange holds what a change sets; nil or empty leaves it as it is. Seen is the updated_at the
// caller read, needed with Name, Description and Archived: a group changed since is not changed
// (domain.ErrGroupChanged).
type GroupChange struct {
	Seen           *time.Time
	Name           *string
	Description    *string
	Archived       *bool
	Add, Remove    []string
	DismissWaiting []string
	Source         string
}

const groupSelect = `SELECT g.id::text,g.name,g.description,g.archived_at,g.updated_at,
		(SELECT count(*) FROM agent_group_members m WHERE m.workspace_id=g.workspace_id AND m.group_id=g.id AND m.removed_at IS NULL),
		EXISTS(SELECT 1 FROM agent_group_members m WHERE m.workspace_id=g.workspace_id AND m.group_id=g.id AND m.agent_id=$2::uuid AND m.removed_at IS NULL),
		EXISTS(SELECT 1 FROM import_items i WHERE i.workspace_id=g.workspace_id AND i.entity='ticket_group'
			AND i.target_id=g.id AND i.meta->>'created'='true')
	FROM agent_groups g WHERE g.workspace_id=$1`

// GroupQuery says which groups to read and what of them: Archived, when not nil, keeps only the
// archived or only the live ones; Counts adds how many conversations are in each; People adds who is in
// each and who is waiting to join, for a caller who may read the team. AgentID is the caller, for Mine.
type GroupQuery struct {
	AgentID        string
	Archived       *bool
	Counts, People bool
}

// ListGroups returns the workspace's groups, those in use first, each part by name.
func (s *Store) ListGroups(ctx context.Context, workspaceID string, query GroupQuery) ([]domain.Group, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]domain.Group, error) {
		sql, args := groupSelect, []any{workspaceID, optionalID(query.AgentID)}
		if query.Archived != nil {
			sql += ` AND (g.archived_at IS NOT NULL)=$3`
			args = append(args, *query.Archived)
		}
		return s.readGroups(ctx, tx, workspaceID, query, sql+` ORDER BY g.archived_at IS NOT NULL,lower(g.name),g.id`, args...)
	})
}

func (s *Store) readGroups(ctx context.Context, tx pgx.Tx, workspaceID string, query GroupQuery, sql string, args ...any) ([]domain.Group, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	groups, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Group, error) {
		var group domain.Group
		var imported bool
		if err := row.Scan(&group.ID, &group.Name, &group.Description, &group.ArchivedAt, &group.UpdatedAt, &group.MemberCount, &group.Mine, &imported); err != nil {
			return group, err
		}
		group.UpdatedAt = domain.UTC(group.UpdatedAt)
		if group.ArchivedAt != nil {
			at := domain.UTC(*group.ArchivedAt)
			group.ArchivedAt = &at
		}
		if imported {
			from := "freshdesk"
			group.ImportedFrom = &from
		}
		return group, nil
	})
	if err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	if len(groups) == 0 {
		return groups, nil
	}
	ids := make([]string, len(groups))
	at := make(map[string]int, len(groups))
	for i, group := range groups {
		ids[i], at[group.ID] = group.ID, i
	}
	if query.People {
		for i := range groups {
			groups[i].Members, groups[i].Waiting = []domain.GroupMember{}, []domain.GroupWaiting{}
		}
		if err := s.groupPeople(ctx, tx, workspaceID, ids, at, groups); err != nil {
			return nil, err
		}
	}
	if !query.Counts {
		return groups, nil
	}
	for i := range groups {
		groups[i].Conversations, groups[i].OpenConversations = new(int), new(int)
	}
	rows, err = tx.Query(ctx, `SELECT group_id::text,count(*),count(*) FILTER (WHERE `+openAssigned+`) FROM conversations
		WHERE workspace_id=$1 AND group_id=ANY($2::uuid[]) GROUP BY group_id`, workspaceID, ids)
	if err != nil {
		return nil, fmt.Errorf("count group conversations: %w", err)
	}
	var id string
	var total, open int
	if _, err := pgx.ForEachRow(rows, []any{&id, &total, &open}, func() error {
		*groups[at[id]].Conversations, *groups[at[id]].OpenConversations = total, open
		return nil
	}); err != nil {
		return nil, fmt.Errorf("count group conversations: %w", err)
	}
	return groups, nil
}

// groupPeople reads who is in each group and who an import found in it that has no account yet.
func (s *Store) groupPeople(ctx context.Context, tx pgx.Tx, workspaceID string, ids []string, at map[string]int, groups []domain.Group) error {
	rows, err := tx.Query(ctx, `SELECT m.group_id::text,a.id::text,COALESCE(NULLIF(a.display_name,''),a.email),a.email,a.deactivated_at IS NULL
		FROM agent_group_members m JOIN agents a ON a.workspace_id=m.workspace_id AND a.id=m.agent_id
		WHERE m.workspace_id=$1 AND m.group_id=ANY($2::uuid[]) AND m.removed_at IS NULL
		ORDER BY lower(COALESCE(NULLIF(a.display_name,''),a.email)),a.id`, workspaceID, ids)
	if err != nil {
		return fmt.Errorf("list group members: %w", err)
	}
	var groupID string
	var member domain.GroupMember
	if _, err := pgx.ForEachRow(rows, []any{&groupID, &member.ID, &member.Name, &member.Email, &member.Active}, func() error {
		groups[at[groupID]].Members = append(groups[at[groupID]].Members, member)
		return nil
	}); err != nil {
		return fmt.Errorf("list group members: %w", err)
	}
	rows, err = tx.Query(ctx, `SELECT w.group_id::text,w.external_id,w.name,w.email,
			EXISTS(SELECT 1 FROM pairing_links p WHERE p.workspace_id=w.workspace_id AND p.kind='invite' AND p.used_at IS NULL
				AND p.revoked_at IS NULL AND p.expires_at>$3 AND p.email=lower(w.email)),w.inactive_at_source
		FROM agent_group_waiting w
		WHERE w.workspace_id=$1 AND w.group_id=ANY($2::uuid[]) AND w.agent_id IS NULL AND w.dismissed_at IS NULL
		ORDER BY lower(w.name),lower(w.email),w.external_id`, workspaceID, ids, s.now())
	if err != nil {
		return fmt.Errorf("list group waiting: %w", err)
	}
	var waiting domain.GroupWaiting
	if _, err := pgx.ForEachRow(rows, []any{&groupID, &waiting.ExternalID, &waiting.Name, &waiting.Email, &waiting.Invited, &waiting.InactiveAtSource}, func() error {
		groups[at[groupID]].Waiting = append(groups[at[groupID]].Waiting, waiting)
		return nil
	}); err != nil {
		return fmt.Errorf("list group waiting: %w", err)
	}
	return nil
}

func (s *Store) readGroup(ctx context.Context, tx pgx.Tx, workspaceID, agentID, id string) (domain.Group, error) {
	groups, err := s.readGroups(ctx, tx, workspaceID, GroupQuery{AgentID: agentID, People: true},
		groupSelect+` AND g.id=$3::uuid`, workspaceID, optionalID(agentID), id)
	if err != nil {
		return domain.Group{}, err
	}
	if len(groups) == 0 {
		return domain.Group{}, domain.ErrGroupNotFound
	}
	return groups[0], nil
}

// Group returns one group with its people, as the caller sees it.
func (s *Store) Group(ctx context.Context, workspaceID, agentID, id string) (domain.Group, error) {
	if !savedReplyID.MatchString(id) {
		return domain.Group{}, domain.ErrGroupNotFound
	}
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.Group, error) {
		return s.readGroup(ctx, tx, workspaceID, agentID, id)
	})
}

// LockGroups serializes the writes that count or name the groups of a workspace.
func LockGroups(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('agent_groups:'||$1::text,0))`, workspaceID); err != nil {
		return fmt.Errorf("lock groups: %w", err)
	}
	return nil
}

// checkGroupRoom refuses a group past the limit of groups in use, or of all of them.
func checkGroupRoom(ctx context.Context, tx pgx.Tx, workspaceID string, adding bool) error {
	var inUse, total int
	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE archived_at IS NULL),count(*) FROM agent_groups WHERE workspace_id=$1`,
		workspaceID).Scan(&inUse, &total); err != nil {
		return fmt.Errorf("count groups: %w", err)
	}
	if inUse >= domain.MaxGroupsInUse || (adding && total >= domain.MaxGroupsTotal) {
		return domain.ErrGroupLimit
	}
	return nil
}

func groupName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > domain.MaxGroupName {
		return "", &domain.GroupError{Message: "A group's name takes 1 to 80 characters."}
	}
	return name, nil
}

func groupDescription(description string) (string, error) {
	description = strings.TrimSpace(description)
	if utf8.RuneCountInString(description) > domain.MaxGroupDescription {
		return "", &domain.GroupError{Message: "A group's description takes at most 500 characters."}
	}
	return description, nil
}

func groupWriteError(err error) error {
	var database *pgconn.PgError
	if errors.As(err, &database) && database.Code == "23505" && database.ConstraintName == "agent_groups_name" {
		return domain.ErrGroupNameTaken
	}
	return err
}

// AddGroup adds a group with no members in the caller's transaction (domain.ErrGroupLimit,
// domain.ErrGroupNameTaken). An import adds its groups with it too.
func AddGroup(ctx context.Context, tx pgx.Tx, workspaceID, agentID, name, description string, now time.Time) (string, error) {
	if err := LockGroups(ctx, tx, workspaceID); err != nil {
		return "", err
	}
	if err := checkGroupRoom(ctx, tx, workspaceID, true); err != nil {
		return "", err
	}
	var id string
	if err := tx.QueryRow(ctx, `INSERT INTO agent_groups(workspace_id,name,description,created_by_agent_id,created_at,updated_at)
		VALUES($1,$2,$3,$4,$5,$5) RETURNING id::text`, workspaceID, name, description, optionalID(agentID), now).Scan(&id); err != nil {
		return "", groupWriteError(err)
	}
	return id, nil
}

// SetGroupMembers adds and removes people. Adding someone removed before brings them back, and adding
// someone an import put there makes them added by source. Removing keeps a mark, so a later import does
// not add them again. Only active team members of the workspace are added.
func SetGroupMembers(ctx context.Context, tx pgx.Tx, workspaceID, groupID string, add, remove []string, source string, now time.Time) error {
	if len(add) > domain.MaxGroupMembersPerCall || len(remove) > domain.MaxGroupMembersPerCall {
		return &domain.GroupError{Message: "One call adds or removes at most 200 people."}
	}
	for _, id := range slices.Concat(add, remove) {
		if !savedReplyID.MatchString(id) {
			return &domain.GroupError{Message: "An agent id is not one of this workspace's. List the team with GET /api/v1/agents."}
		}
	}
	for _, id := range add {
		if slices.ContainsFunc(remove, func(other string) bool { return strings.EqualFold(other, id) }) {
			return &domain.GroupError{Message: "A person cannot be added and removed in one call."}
		}
	}
	if len(add) > 0 {
		var active int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM agents WHERE workspace_id=$1 AND id=ANY($2::uuid[]) AND deactivated_at IS NULL`,
			workspaceID, add).Scan(&active); err != nil {
			return fmt.Errorf("check group members: %w", err)
		}
		if active != len(uniqueFold(add)) {
			return &domain.GroupError{Message: "Every person added must be an active team member of this workspace. List the team with GET /api/v1/agents."}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO agent_group_members(workspace_id,group_id,agent_id,source,added_at)
			SELECT $1,$2,a.id,$4,$5 FROM agents a WHERE a.workspace_id=$1 AND a.id=ANY($3::uuid[])
			ON CONFLICT (workspace_id,group_id,agent_id) DO UPDATE SET source=EXCLUDED.source,removed_at=NULL,
				added_at=CASE WHEN agent_group_members.removed_at IS NULL THEN agent_group_members.added_at ELSE EXCLUDED.added_at END`,
			workspaceID, groupID, add, source, now); err != nil {
			return fmt.Errorf("add group members: %w", err)
		}
	}
	if len(remove) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE agent_group_members SET removed_at=$4
			WHERE workspace_id=$1 AND group_id=$2 AND agent_id=ANY($3::uuid[]) AND removed_at IS NULL`, workspaceID, groupID, remove, now); err != nil {
			return fmt.Errorf("remove group members: %w", err)
		}
	}
	return nil
}

func uniqueFold(ids []string) map[string]bool {
	unique := make(map[string]bool, len(ids))
	for _, id := range ids {
		unique[strings.ToLower(id)] = true
	}
	return unique
}

// CreateGroup adds a group and its members in one call.
func (s *Store) CreateGroup(ctx context.Context, workspaceID, agentID string, input GroupInput) (domain.Group, error) {
	name, err := groupName(input.Name)
	if err != nil {
		return domain.Group{}, err
	}
	description, err := groupDescription(input.Description)
	if err != nil {
		return domain.Group{}, err
	}
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.Group, error) {
		now := s.now()
		id, err := AddGroup(ctx, tx, workspaceID, agentID, name, description, now)
		if err != nil {
			return domain.Group{}, err
		}
		if err := SetGroupMembers(ctx, tx, workspaceID, id, input.AgentIDs, nil, input.Source, now); err != nil {
			return domain.Group{}, err
		}
		return s.readGroup(ctx, tx, workspaceID, agentID, id)
	})
}

// UpdateGroup changes a group, its members included.
func (s *Store) UpdateGroup(ctx context.Context, workspaceID, agentID, id string, change GroupChange) (domain.Group, error) {
	if !savedReplyID.MatchString(id) {
		return domain.Group{}, domain.ErrGroupNotFound
	}
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.Group, error) {
		if err := LockGroups(ctx, tx, workspaceID); err != nil {
			return domain.Group{}, err
		}
		var name, description string
		var archived bool
		var updatedAt time.Time
		// FOR NO KEY UPDATE waits for a conversation being moved in, which holds FOR SHARE.
		err := tx.QueryRow(ctx, `SELECT name,description,archived_at IS NOT NULL,updated_at FROM agent_groups
			WHERE workspace_id=$1 AND id=$2 FOR NO KEY UPDATE`, workspaceID, id).Scan(&name, &description, &archived, &updatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Group{}, domain.ErrGroupNotFound
		}
		if err != nil {
			return domain.Group{}, fmt.Errorf("read group: %w", err)
		}
		now := s.now()
		if change.Name != nil || change.Description != nil || change.Archived != nil {
			if change.Seen == nil {
				return domain.Group{}, &domain.GroupError{Message: "Send the group's updated_at as you last read it to change name, description or archived."}
			}
			if !updatedAt.Equal(*change.Seen) {
				return domain.Group{}, domain.ErrGroupChanged
			}
			if change.Name != nil {
				if name, err = groupName(*change.Name); err != nil {
					return domain.Group{}, err
				}
			}
			if change.Description != nil {
				if description, err = groupDescription(*change.Description); err != nil {
					return domain.Group{}, err
				}
			}
			if change.Archived != nil {
				if archived && !*change.Archived {
					if err := checkGroupRoom(ctx, tx, workspaceID, false); err != nil {
						return domain.Group{}, err
					}
				}
				archived = *change.Archived
			}
			if _, err := tx.Exec(ctx, `UPDATE agent_groups SET name=$3,description=$4,updated_at=$5,
				archived_at=CASE WHEN $6 THEN COALESCE(archived_at,$5) END,
				archived_by_agent_id=CASE WHEN NOT $6 THEN NULL WHEN archived_at IS NULL THEN $7::uuid ELSE archived_by_agent_id END
				WHERE workspace_id=$1 AND id=$2`, workspaceID, id, name, description, now, archived, optionalID(agentID)); err != nil {
				return domain.Group{}, groupWriteError(err)
			}
		}
		if err := SetGroupMembers(ctx, tx, workspaceID, id, change.Add, change.Remove, change.Source, now); err != nil {
			return domain.Group{}, err
		}
		if len(change.DismissWaiting) > 0 {
			if _, err := tx.Exec(ctx, `UPDATE agent_group_waiting SET dismissed_at=COALESCE(dismissed_at,$4)
				WHERE workspace_id=$1 AND group_id=$2 AND external_id=ANY($3)`, workspaceID, id, change.DismissWaiting, now); err != nil {
				return domain.Group{}, fmt.Errorf("dismiss waiting people: %w", err)
			}
		}
		return s.readGroup(ctx, tx, workspaceID, agentID, id)
	})
}

// GroupUsed reports whether a conversation is in a group, or a saved view or a rule names it (those in
// the trash included): it is then archived, never removed.
func GroupUsed(ctx context.Context, tx pgx.Tx, workspaceID, id string) (bool, error) {
	var used bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM conversations WHERE workspace_id=$1 AND group_id=$2)
		OR EXISTS(SELECT 1 FROM arrival_rules WHERE workspace_id=$1 AND group_id=$2)
		OR EXISTS(SELECT 1 FROM saved_views s, jsonb_array_elements_text(CASE WHEN jsonb_typeof(s.filters->'group')='array' THEN s.filters->'group' ELSE '[]'::jsonb END) c
			WHERE s.workspace_id=$1 AND s.area='inbox' AND lower(c)=$3)`, workspaceID, id, strings.ToLower(id)).Scan(&used); err != nil {
		return false, fmt.Errorf("check group use: %w", err)
	}
	return used, nil
}

// DeleteGroup removes a group nothing uses (domain.ErrGroupInUse). Its row is locked first, so a
// conversation being moved in is seen.
func (s *Store) DeleteGroup(ctx context.Context, workspaceID, id string) error {
	if !savedReplyID.MatchString(id) {
		return domain.ErrGroupNotFound
	}
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		if err := LockGroups(ctx, tx, workspaceID); err != nil {
			return struct{}{}, err
		}
		var found string
		err := tx.QueryRow(ctx, `SELECT id::text FROM agent_groups WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, workspaceID, id).Scan(&found)
		if errors.Is(err, pgx.ErrNoRows) {
			return struct{}{}, domain.ErrGroupNotFound
		}
		if err != nil {
			return struct{}{}, fmt.Errorf("lock group: %w", err)
		}
		used, err := GroupUsed(ctx, tx, workspaceID, id)
		if err != nil {
			return struct{}{}, err
		}
		if used {
			return struct{}{}, domain.ErrGroupInUse
		}
		if _, err := tx.Exec(ctx, `DELETE FROM agent_groups WHERE workspace_id=$1 AND id=$2`, workspaceID, id); err != nil {
			return struct{}{}, fmt.Errorf("delete group: %w", err)
		}
		return struct{}{}, nil
	})
	return err
}
