package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// AgentNames is a change to the names of an agent, already trimmed and checked: a nil name stays as it
// is and "" clears it; Public, when Set, is the new public name and a nil Value clears it.
type AgentNames struct {
	First   *string
	Last    *string
	Display *string
	Public  Optional[string]
}

// Empty reports a change that changes nothing.
func (n AgentNames) Empty() bool {
	return n.First == nil && n.Last == nil && n.Display == nil && !n.Public.Set
}

// UpdateOwnNames changes the names of the agent who asks. ask, when given, says whether the web app may
// ask them for a name; giving any name answers that question.
func (s *Store) UpdateOwnNames(ctx context.Context, workspaceID, agentID string, names AgentNames, ask *bool) (domain.Agent, error) {
	if ask == nil && (names.First != nil || names.Last != nil || names.Display != nil) {
		answered := false
		ask = &answered
	}
	var agent domain.Agent
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := RenameAgent(ctx, tx, workspaceID, agentID, names); err != nil {
			return err
		}
		if ask != nil {
			if _, err := tx.Exec(ctx, `UPDATE agents SET name_asked_at=CASE WHEN $3 THEN NULL ELSE COALESCE(name_asked_at,$4) END
				WHERE workspace_id=$1 AND id=$2`, workspaceID, agentID, *ask, s.now()); err != nil {
				return fmt.Errorf("answer the name question: %w", err)
			}
		}
		return tx.QueryRow(ctx, `SELECT a.id::text,a.email,a.first_name,a.last_name,a.display_name,a.timezone_override,`+AgentRolesColumn+`,a.public_name
			FROM agents a WHERE a.workspace_id=$1 AND a.id=$2`, workspaceID, agentID).
			Scan(&agent.ID, &agent.Email, &agent.FirstName, &agent.LastName, &agent.DisplayName, &agent.TimezoneOverride, &agent.Roles, &agent.PublicName)
	})
	if err != nil {
		return domain.Agent{}, fmt.Errorf("update own names: %w", err)
	}
	return agent, nil
}

// RenameAgent changes the names of an agent. A display name left empty becomes the first and last name
// together (domain.FullName); one that is set stays when only the first or last name changes. The display
// or public name may be the one a help center shows on the articles the agent wrote, so a change of either
// bumps the knowledge base version when the agent wrote an article: the pages' ETags change with it.
func RenameAgent(ctx context.Context, tx pgx.Tx, workspaceID, agentID string, names AgentNames) error {
	if names.Empty() {
		return nil
	}
	var first, last, display string
	var public *string
	// The lock keeps two changes at once from each filling the display name from half of the other.
	err := tx.QueryRow(ctx, `SELECT first_name,last_name,display_name,public_name FROM agents WHERE workspace_id=$1 AND id=$2 FOR NO KEY UPDATE`,
		workspaceID, agentID).Scan(&first, &last, &display, &public)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("rename agent: agent not found")
	}
	if err != nil {
		return fmt.Errorf("load agent names: %w", err)
	}
	shownDisplay, shownPublic := display, public
	set := func(name *string, to *string) {
		if to != nil {
			*name = *to
		}
	}
	set(&first, names.First)
	set(&last, names.Last)
	set(&display, names.Display)
	if display == "" {
		display = domain.FullName(first, last)
	}
	if names.Public.Set {
		public = names.Public.Value
	}
	if _, err := tx.Exec(ctx, `UPDATE agents SET first_name=$3,last_name=$4,display_name=$5,public_name=$6 WHERE workspace_id=$1 AND id=$2`,
		workspaceID, agentID, first, last, display, public); err != nil {
		return fmt.Errorf("rename agent: %w", err)
	}
	samePublic := (public == nil) == (shownPublic == nil) && (public == nil || *public == *shownPublic)
	if display == shownDisplay && samePublic {
		return nil
	}
	return bumpKBForAuthor(ctx, tx, workspaceID, agentID)
}
