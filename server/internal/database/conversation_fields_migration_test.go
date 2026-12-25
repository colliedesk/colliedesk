package database

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

const conversationFieldsMigration = "20261228100000-conversation-fields.up.sql"

// Field values are what people typed on their conversations, so a rollback never drops them: it is
// refused while any field or value is left, and works on a database without them.
func TestConversationFieldsDownRefusesToDropFields(t *testing.T) {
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
		_, err := tx.Exec(ctx, `INSERT INTO conversation_fields(workspace_id,name,type,position) VALUES($1,'Order number','text',0)`, workspaceID)
		return err
	})
	err := rollbackThrough(ctx, pool, conversationFieldsMigration)
	if err == nil || !strings.Contains(err.Error(), "conversation fields") {
		t.Fatalf("down with a field = %v, want a refusal that names conversation fields", err)
	}
	privileged(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM conversation_fields`)
		return err
	})
	if err := rollbackThrough(ctx, pool, conversationFieldsMigration); err != nil {
		t.Fatalf("down without fields: %v", err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// The database itself refuses a value that points to another workspace's field or option, or that
// does not fit its field's type.
func TestConversationFieldValuesCannotCrossWorkspacesOrTypes(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("up: %v", err)
	}
	var conversationA, workspaceA, textA, textB, dropdownA, dropdownA2, optionA2 string
	err := New(pool).Privileged(ctx, PrivilegeMigrate, func(tx pgx.Tx) error {
		var workspaceB, contact string
		for slug, id := range map[string]*string{"fields-a": &workspaceA, "fields-b": &workspaceB} {
			if err := tx.QueryRow(ctx, `INSERT INTO workspaces(slug,name) VALUES($1,$1) RETURNING id::text`, slug).Scan(id); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `INSERT INTO contacts(workspace_id,name,email) VALUES($1,'C','c@example.com') RETURNING id::text`, workspaceA).Scan(&contact); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO conversations(workspace_id,contact_id,subject) VALUES($1,$2,'s') RETURNING id::text`, workspaceA, contact).Scan(&conversationA); err != nil {
			return err
		}
		field := func(workspaceID, name, kind string, id *string) error {
			return tx.QueryRow(ctx, `INSERT INTO conversation_fields(workspace_id,name,type,position) VALUES($1,$2,$3,0) RETURNING id::text`, workspaceID, name, kind).Scan(id)
		}
		if err := field(workspaceA, "Order", "text", &textA); err != nil {
			return err
		}
		if err := field(workspaceB, "Order", "text", &textB); err != nil {
			return err
		}
		if err := field(workspaceA, "Product", "dropdown", &dropdownA); err != nil {
			return err
		}
		if err := field(workspaceA, "Plan", "dropdown", &dropdownA2); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO conversation_field_options(workspace_id,field_id,label,position) VALUES($1,$2,'Pro',0) RETURNING id::text`,
			workspaceA, dropdownA2).Scan(&optionA2)
	})
	if err != nil {
		t.Fatal(err)
	}
	insert := func(fieldID, kind, column string, value any) error {
		return New(pool).Privileged(ctx, PrivilegeMigrate, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO conversation_field_values(workspace_id,conversation_id,field_id,type,`+column+`,source)
				VALUES($1,$2,$3,$4,$5,'person')`, workspaceA, conversationA, fieldID, kind, value)
			return err
		})
	}
	for name, refused := range map[string]func() error{
		"another workspace's field": func() error { return insert(textB, "text", "value_text", "x") },
		"another field's option":    func() error { return insert(dropdownA, "dropdown", "option_id", optionA2) },
		"a type that is not the field's": func() error {
			return insert(textA, "number", "value_number", 1)
		},
		"a number on a text field": func() error { return insert(textA, "text", "value_number", 1) },
		"an empty text":            func() error { return insert(textA, "text", "value_text", "") },
	} {
		if err := refused(); err == nil {
			t.Errorf("%s was stored", name)
		}
	}
	if err := insert(textA, "text", "value_text", "A-1"); err != nil {
		t.Fatalf("a value of the workspace's own field: %v", err)
	}
	// restore-workspace.sh and the operator remove a workspace in one statement: its fields, options and
	// values go together, although a value points at its option.
	if err := insert(dropdownA2, "dropdown", "option_id", optionA2); err != nil {
		t.Fatalf("a dropdown value: %v", err)
	}
	if err := New(pool).Privileged(ctx, PrivilegeMigrate, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM workspaces WHERE id=$1`, workspaceA)
		return err
	}); err != nil {
		t.Fatalf("remove a workspace that holds field values: %v", err)
	}
}
