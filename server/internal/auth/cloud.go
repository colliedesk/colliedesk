package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

var ErrCloudAgentNotFound = errors.New("cloud identity is not an existing agent")

// WorkspaceChoice is one workspace a verified email can open. Host is filled in by the HTTP layer, which
// knows where each desk runs; Roles are the person's role names there, Admin first.
type WorkspaceChoice struct {
	Slug  string   `json:"slug"`
	Name  string   `json:"name"`
	Host  *string  `json:"host"`
	Roles []string `json:"roles"`
	// Sandbox marks the sandbox of another workspace.
	Sandbox bool `json:"sandbox"`
}

type cloudAgent struct {
	WorkspaceID   string
	WorkspaceSlug string
	WorkspaceName string
	AgentID       string
	Email         string
	Roles         []string
	Sandbox       bool
}

func (s *Service) ExchangeCloud(ctx context.Context, email, workspaceSlug, label string) (Redeemed, []WorkspaceChoice, error) {
	agents, err := s.cloudAgents(ctx, email)
	if err != nil {
		return Redeemed{}, nil, err
	}
	if len(agents) == 0 {
		return Redeemed{}, nil, ErrCloudAgentNotFound
	}
	// A sandbox adds no step to signing in: with one real workspace the person goes straight to it.
	real := slices.DeleteFunc(slices.Clone(agents), func(agent cloudAgent) bool { return agent.Sandbox })
	if workspaceSlug == "" && len(real) > 1 {
		return Redeemed{}, workspaceChoices(agents), nil
	}
	selected := agents[0]
	if len(real) > 0 {
		selected = real[0]
	}
	if workspaceSlug != "" {
		found := false
		for _, agent := range agents {
			if agent.WorkspaceSlug == workspaceSlug {
				selected, found = agent, true
				break
			}
		}
		if !found {
			return Redeemed{}, nil, ErrCloudAgentNotFound
		}
	}
	var link createdLink
	err = s.db.InWorkspace(ctx, selected.WorkspaceID, func(tx pgx.Tx) error {
		var err error
		link, err = s.createLinkTx(ctx, tx, selected.WorkspaceID, selected.AgentID, selected.Email, "pairing", "admin", nil)
		return err
	})
	if err != nil {
		return Redeemed{}, nil, fmt.Errorf("cloud pairing: %w", err)
	}
	redeemed, err := s.Redeem(ctx, link.Token, "", label, true)
	redeemed.OtherWorkspaces = len(real) > 1
	return redeemed, nil, err
}

// CloudWorkspaces lists the workspaces where the verified cloud email is an active agent, sorted by slug:
// the same lookup and choices as ExchangeCloud's, so a person signed in to one workspace can switch to
// another. The email must come from a verified identity token, never from a session's agent.
func (s *Service) CloudWorkspaces(ctx context.Context, email string) ([]WorkspaceChoice, error) {
	agents, err := s.cloudAgents(ctx, email)
	if err != nil {
		return nil, err
	}
	return workspaceChoices(agents), nil
}

// TrialUsed says whether the mailbox of the verified cloud email already had its one trial: the lookup sign-up
// refuses a second one with. An address sign-up cannot use counts as used, since it would be refused too.
func (s *Service) TrialUsed(ctx context.Context, email string) (bool, error) {
	key, err := domain.TrialEmailKey(email)
	if err != nil {
		return true, nil
	}
	var used bool
	err = s.db.Privileged(ctx, database.PrivilegeCloudIdentity, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM cloud_signups WHERE email_hash=$1)`, s.keyedHash(key)).Scan(&used)
	})
	if err != nil {
		return false, fmt.Errorf("check a used trial: %w", err)
	}
	return used, nil
}

func workspaceChoices(agents []cloudAgent) []WorkspaceChoice {
	choices := make([]WorkspaceChoice, 0, len(agents))
	for _, agent := range agents {
		choices = append(choices, WorkspaceChoice{Slug: agent.WorkspaceSlug, Name: agent.WorkspaceName, Roles: agent.Roles, Sandbox: agent.Sandbox})
	}
	return choices
}

// cloudAgents lists every workspace where the verified cloud email is an agent, so the person can
// choose one; this is the only lookup by email across workspaces.
func (s *Service) cloudAgents(ctx context.Context, email string) ([]cloudAgent, error) {
	var agents []cloudAgent
	err := s.db.Privileged(ctx, database.PrivilegeCloudIdentity, func(tx pgx.Tx) error {
		var err error
		agents, err = listCloudAgents(ctx, tx, email)
		return err
	})
	return agents, err
}

func listCloudAgents(ctx context.Context, tx pgx.Tx, email string) ([]cloudAgent, error) {
	rows, err := tx.Query(ctx, `SELECT w.id::text,w.slug,w.name,a.id::text,a.email,
		COALESCE((SELECT array_agg(r.name ORDER BY CASE r.system WHEN 'admin' THEN 0 WHEN 'agent' THEN 1 ELSE 2 END, lower(r.name), r.id)
			FROM agent_roles ar JOIN roles r ON r.workspace_id=ar.workspace_id AND r.id=ar.role_id
			WHERE ar.workspace_id=a.workspace_id AND ar.agent_id=a.id AND r.deleted_at IS NULL),'{}'),
		w.sandbox_of IS NOT NULL
		FROM agents a JOIN workspaces w ON w.id=a.workspace_id
		WHERE lower(a.email)=lower($1) AND a.deactivated_at IS NULL
		AND (w.sandbox_of IS NULL OR EXISTS (SELECT 1 FROM agents p
			WHERE p.workspace_id=w.sandbox_of AND p.email=a.email AND p.deactivated_at IS NULL))
		ORDER BY w.slug`, strings.TrimSpace(email))
	if err != nil {
		return nil, fmt.Errorf("find cloud agents: %w", err)
	}
	defer rows.Close()
	agents := make([]cloudAgent, 0)
	for rows.Next() {
		var agent cloudAgent
		if err := rows.Scan(&agent.WorkspaceID, &agent.WorkspaceSlug, &agent.WorkspaceName, &agent.AgentID, &agent.Email, &agent.Roles, &agent.Sandbox); err != nil {
			return nil, fmt.Errorf("scan cloud agent: %w", err)
		}
		agents = append(agents, agent)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate cloud agents: %w", err)
	}
	return agents, nil
}
