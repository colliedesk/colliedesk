package database

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

const groupsMigration = "20270101100000-groups.up.sql"

// Groups are the team's own queues, so a rollback never drops them: it is refused while any is left,
// and works on a database without them.
func TestGroupsDownRefusesToDropGroups(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("up: %v", err)
	}
	privileged := func(do func(tx pgx.Tx) error) {
		t.Helper()
		if err := New(pool).Privileged(ctx, PrivilegeMigrate, do); err != nil {
			t.Fatal(err)
		}
	}
	privileged(func(tx pgx.Tx) error {
		var workspaceID string
		if err := tx.QueryRow(ctx, `INSERT INTO workspaces(slug,name) VALUES('down-co','Down Co') RETURNING id::text`).Scan(&workspaceID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO agent_groups(workspace_id,name,archived_at) VALUES($1,'Billing',now())`, workspaceID)
		return err
	})
	err := rollbackThrough(ctx, pool, groupsMigration)
	if err == nil || !strings.Contains(err.Error(), "groups exist") {
		t.Fatalf("down with a group = %v, want a refusal that names groups", err)
	}
	privileged(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM agent_groups`)
		return err
	})
	if err := rollbackThrough(ctx, pool, groupsMigration); err != nil {
		t.Fatalf("down without groups: %v", err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// The database itself refuses a member, a conversation or a rule that points to another workspace's
// group, and removing a workspace takes its groups with everything in them.
func TestGroupsCannotCrossWorkspaces(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("up: %v", err)
	}
	var workspaceA, workspaceB, agentA, agentB, groupA, groupB, conversationA string
	err := New(pool).Privileged(ctx, PrivilegeMigrate, func(tx pgx.Tx) error {
		var contact string
		for slug, id := range map[string]*string{"groups-a": &workspaceA, "groups-b": &workspaceB} {
			if err := tx.QueryRow(ctx, `INSERT INTO workspaces(slug,name) VALUES($1,$1) RETURNING id::text`, slug).Scan(id); err != nil {
				return err
			}
		}
		agent := func(workspaceID, email string, id *string) error {
			return tx.QueryRow(ctx, `INSERT INTO agents(workspace_id,email,display_name,role) VALUES($1,$2,'A','admin') RETURNING id::text`, workspaceID, email).Scan(id)
		}
		if err := agent(workspaceA, "a@example.com", &agentA); err != nil {
			return err
		}
		if err := agent(workspaceB, "b@example.com", &agentB); err != nil {
			return err
		}
		for _, item := range []struct {
			workspace string
			id        *string
		}{{workspaceA, &groupA}, {workspaceB, &groupB}} {
			if err := tx.QueryRow(ctx, `INSERT INTO agent_groups(workspace_id,name) VALUES($1,'Billing') RETURNING id::text`, item.workspace).Scan(item.id); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `INSERT INTO contacts(workspace_id,name,email) VALUES($1,'C','c@example.com') RETURNING id::text`, workspaceA).Scan(&contact); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO conversations(workspace_id,contact_id,subject) VALUES($1,$2,'s') RETURNING id::text`, workspaceA, contact).Scan(&conversationA)
	})
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) error {
		return New(pool).Privileged(ctx, PrivilegeMigrate, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, query, args...)
			return err
		})
	}
	member := `INSERT INTO agent_group_members(workspace_id,group_id,agent_id,source) VALUES($1,$2,$3,'person')`
	for name, refused := range map[string]error{
		"another workspace's group on a member": exec(member, workspaceA, groupB, agentA),
		"another workspace's agent in a group":  exec(member, workspaceA, groupA, agentB),
		"another workspace's group on a conversation": exec(`UPDATE conversations SET group_id=$2,group_source='person' WHERE id=$1`,
			conversationA, groupB),
		"an unknown source": exec(`UPDATE conversations SET group_source='else' WHERE id=$1`, conversationA),
	} {
		if refused == nil {
			t.Errorf("%s was stored", name)
		}
	}
	if err := exec(member, workspaceA, groupA, agentA); err != nil {
		t.Fatalf("a member of the workspace's own group: %v", err)
	}
	if err := exec(`UPDATE conversations SET group_id=$2,group_source='person' WHERE id=$1`, conversationA, groupA); err != nil {
		t.Fatalf("the workspace's own group on a conversation: %v", err)
	}
	if err := exec(`DELETE FROM agent_groups WHERE id=$1`, groupA); err == nil {
		t.Error("a group with a conversation was removed")
	}
	if err := exec(`DELETE FROM workspaces WHERE id=$1`, workspaceA); err != nil {
		t.Fatalf("remove a workspace that holds groups: %v", err)
	}
}
