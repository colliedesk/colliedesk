package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/colliedesk/colliedesk/server/internal/workspacehost"
	"github.com/jackc/pgx/v5"
)

// A sandbox is a workspace of its own that copies one workspace (workspaces.sandbox_of), where replies
// look sent and reach nobody. Its members come only from that workspace: opening it adds the person with
// the role they hold there. Signing in to a sandbox never gives anything in the real workspace.

// WorkspaceRef names a sandbox or the workspace it copies: all that leaves the lookup across them.
type WorkspaceRef struct{ ID, Slug, Name string }

// SandboxLink is where a browser goes to enter a sandbox or to leave it.
type SandboxLink struct {
	URL string `json:"url"`
	// ExpiresAt is when a one-time link stops working; nil for a plain address, which grants nothing.
	ExpiresAt *time.Time `json:"expires_at"`
	Opens     string     `json:"opens"`
}

// What a SandboxLink opens.
const (
	OpensSandbox   = "sandbox"
	OpensWorkspace = "workspace"
)

// ErrNoSandbox: the workspace has no sandbox to open.
var ErrNoSandbox = errors.New("the workspace has no sandbox")

// ErrNoWayBack: nothing this browser holds may sign it in to the workspace the sandbox copies.
var ErrNoWayBack = errors.New("no way back to the workspace from this session")

const (
	sandboxNameSuffix = " sandbox"
	sandboxSlugSuffix = "-sandbox"
	sandboxGrantedBy  = "sandbox"
	// maxSlugLabel is the longest host label, so <slug>.<domain> stays a host name.
	maxSlugLabel = 63
	// sandboxLifetime keeps the access of a sandbox from ever running out: it is no trial.
	sandboxLifetime = 100 * 365 * 24 * time.Hour
)

// SandboxOf finds the sandbox of a workspace.
func (s *Service) SandboxOf(ctx context.Context, workspaceID string) (WorkspaceRef, bool, error) {
	return s.sandboxRef(ctx, `SELECT id::text,slug,name FROM workspaces WHERE sandbox_of=$1`, workspaceID)
}

// ParentOfSandbox finds the workspace a sandbox copies; none when workspaceID is no sandbox.
func (s *Service) ParentOfSandbox(ctx context.Context, workspaceID string) (WorkspaceRef, bool, error) {
	return s.sandboxRef(ctx, `SELECT p.id::text,p.slug,p.name FROM workspaces w JOIN workspaces p ON p.id=w.sandbox_of WHERE w.id=$1`, workspaceID)
}

func (s *Service) sandboxRef(ctx context.Context, query, workspaceID string) (WorkspaceRef, bool, error) {
	var ref WorkspaceRef
	err := s.db.Privileged(ctx, database.PrivilegeSandbox, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, query, workspaceID).Scan(&ref.ID, &ref.Slug, &ref.Name)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkspaceRef{}, false, nil
	}
	if err != nil {
		return WorkspaceRef{}, false, fmt.Errorf("find sandbox: %w", err)
	}
	return ref, true, nil
}

// SandboxURL is the address of a sandbox's desk, or of the workspace it copies.
func (s *Service) SandboxURL(slug string) string {
	return workspacehost.Origin(s.origin, s.domain, slug)
}

// CreateSandbox makes the sandbox of the caller's workspace, empty, with the caller in it; created is
// false when there already was one. Asked from inside a sandbox it answers that sandbox. It records no
// sign-up, trial, milestone or funnel event: a sandbox is no customer.
func (s *Service) CreateSandbox(ctx context.Context, who Principal) (WorkspaceRef, bool, error) {
	if who.Workspace.Sandbox {
		return WorkspaceRef{ID: who.Workspace.ID, Slug: who.Workspace.Slug, Name: who.Workspace.Name}, false, nil
	}
	var ref WorkspaceRef
	var created bool
	err := s.db.Privileged(ctx, database.PrivilegeSandbox, func(tx pgx.Tx) error {
		// Two requests that arrive together make one sandbox: the second waits, then finds it.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('sandbox:'||$1,0))`, who.Workspace.ID); err != nil {
			return fmt.Errorf("lock sandbox: %w", err)
		}
		err := tx.QueryRow(ctx, `SELECT id::text,slug,name FROM workspaces WHERE sandbox_of=$1`, who.Workspace.ID).Scan(&ref.ID, &ref.Slug, &ref.Name)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var parentSlug, parentName string
		if err := tx.QueryRow(ctx, `SELECT slug,name FROM workspaces WHERE id=$1 AND sandbox_of IS NULL FOR SHARE`, who.Workspace.ID).
			Scan(&parentSlug, &parentName); err != nil {
			return fmt.Errorf("load workspace: %w", err)
		}
		slugs, err := s.sandboxSlugs(parentSlug)
		if err != nil {
			return err
		}
		for _, slug := range slugs {
			err := tx.QueryRow(ctx, `INSERT INTO workspaces(slug,name,timezone,timezone_chosen_at,trial_ends_at,sandbox_of)
				SELECT $2,$3,p.timezone,p.timezone_chosen_at,$4,p.id FROM workspaces p WHERE p.id=$1
				ON CONFLICT (slug) DO NOTHING RETURNING id::text,slug,name`,
				who.Workspace.ID, slug, sandboxName(parentName), s.now().Add(sandboxLifetime)).Scan(&ref.ID, &ref.Slug, &ref.Name)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return fmt.Errorf("create sandbox: %w", err)
			}
			created = true
			break
		}
		if !created {
			return ErrSlugUnavailable
		}
		// The complimentary plan keeps the sandbox open with seats for the whole team.
		if _, err := tx.Exec(ctx, `INSERT INTO workspace_comp_plans(workspace_id,plan,granted_by,granted_at) VALUES($1,$2,$3,$4)`,
			ref.ID, domain.PlanTeam25, sandboxGrantedBy, s.now()); err != nil {
			return fmt.Errorf("sandbox plan: %w", err)
		}
		if _, err := tx.Exec(ctx, `SELECT kb_seed_starter_templates($1)`, ref.ID); err != nil {
			return fmt.Errorf("add starter article templates: %w", err)
		}
		return nil
	})
	if err != nil {
		return WorkspaceRef{}, false, err
	}
	err = s.db.InWorkspace(ctx, ref.ID, func(tx pgx.Tx) error {
		_, err := joinSandbox(ctx, tx, ref.ID, who)
		return err
	})
	if err != nil {
		return WorkspaceRef{}, false, err
	}
	return ref, created, nil
}

// Member is the active member of a workspace with this email, as a person signed in with all their
// roles; an empty email names the longest-standing Admin. It is for the operator's command line, which
// acts without a session.
func (s *Service) Member(ctx context.Context, workspaceSlug, email string) (Principal, error) {
	workspaceID, err := s.db.WorkspaceIDBySlug(ctx, workspaceSlug)
	if err != nil {
		return Principal{}, fmt.Errorf("find workspace %q: %w", workspaceSlug, err)
	}
	var who Principal
	err = s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var roles []roleRow
		err := tx.QueryRow(ctx, `SELECT w.id::text,w.slug,w.name,w.sandbox_of IS NOT NULL,a.id::text,a.email,a.first_name,a.last_name,a.display_name,a.public_name,a.timezone_override,`+personRolesColumn+`
			FROM agents a JOIN workspaces w ON w.id=a.workspace_id
			WHERE a.workspace_id=$1 AND a.deactivated_at IS NULL AND (a.email=lower($2) OR ($2='' AND EXISTS (SELECT 1 FROM agent_roles ar
				JOIN roles r ON r.id=ar.role_id WHERE ar.agent_id=a.id AND r.system=$3)))
			ORDER BY a.created_at,a.id LIMIT 1`, workspaceID, strings.TrimSpace(email), domain.SystemRoleAdmin).
			Scan(&who.Workspace.ID, &who.Workspace.Slug, &who.Workspace.Name, &who.Workspace.Sandbox, &who.Agent.ID, &who.Agent.Email,
				&who.Agent.FirstName, &who.Agent.LastName, &who.Agent.DisplayName, &who.Agent.PublicName, &who.Agent.TimezoneOverride, &roles)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("no active agent %q in workspace %q", email, workspaceSlug)
		}
		for _, role := range roles {
			who.Agent.Roles = append(who.Agent.Roles, domain.RoleRef{ID: role.ID, Name: role.Name, System: role.System})
		}
		return err
	})
	return who, err
}

// joinSandbox adds the caller to the sandbox if they are not in it and gives them the role they hold in
// the workspace: Admin when they are one there, else Agent.
func joinSandbox(ctx context.Context, tx pgx.Tx, sandboxID string, who Principal) (string, error) {
	system := domain.SystemRoleAgent
	if slices.ContainsFunc(who.Agent.Roles, func(role domain.RoleRef) bool {
		return role.System != nil && *role.System == domain.SystemRoleAdmin
	}) {
		system = domain.SystemRoleAdmin
	}
	var agentID, roleID string
	var inserted bool
	err := tx.QueryRow(ctx, `INSERT INTO agents(workspace_id,email,role,first_name,last_name,display_name,public_name,timezone_override)
		VALUES($1,lower($2),$3,$4,$5,$6,$7,$8)
		ON CONFLICT (workspace_id,email) DO UPDATE SET deactivated_at=NULL
		RETURNING id::text,(xmax=0)`,
		sandboxID, who.Agent.Email, system, who.Agent.FirstName, who.Agent.LastName, who.Agent.DisplayName, who.Agent.PublicName, who.Agent.TimezoneOverride).Scan(&agentID, &inserted)
	if err != nil {
		return "", fmt.Errorf("join sandbox: %w", err)
	}
	if err := tx.QueryRow(ctx, `SELECT id::text FROM roles WHERE workspace_id=$1 AND system=$2`, sandboxID, system).Scan(&roleID); err != nil {
		return "", fmt.Errorf("sandbox role: %w", err)
	}
	// true replaces whatever roles they hold in the sandbox with this one.
	if err := store.GiveRolesOnJoin(ctx, tx, sandboxID, agentID, []string{roleID}, true, nil); err != nil {
		return "", fmt.Errorf("sandbox role: %w", err)
	}
	return agentID, nil
}

// OpenSandbox makes a one-time link that signs the caller in to their workspace's sandbox. The session
// is never wider than the caller: an agent token, or a session limited to the Agent role, opens one
// limited to it.
func (s *Service) OpenSandbox(ctx context.Context, who Principal) (SandboxLink, error) {
	sandbox, found, err := s.SandboxOf(ctx, who.Workspace.ID)
	if err != nil {
		return SandboxLink{}, err
	}
	if !found {
		return SandboxLink{}, ErrNoSandbox
	}
	ceiling := "admin"
	if who.IsToken() || who.LimitedTo != nil {
		ceiling = "agent"
	}
	var link createdLink
	expires := s.now().Add(linkLifetime)
	err = s.db.InWorkspace(ctx, sandbox.ID, func(tx pgx.Tx) error {
		agentID, err := joinSandbox(ctx, tx, sandbox.ID, who)
		if err != nil {
			return err
		}
		link, err = s.createLinkTx(ctx, tx, sandbox.ID, agentID, who.Agent.Email, "pairing", ceiling, nil)
		return err
	})
	if err != nil {
		return SandboxLink{}, fmt.Errorf("open sandbox: %w", err)
	}
	return SandboxLink{URL: oneClick(link.URL), ExpiresAt: &expires, Opens: OpensSandbox}, nil
}

// oneClick is a sign-in link that signs in as it opens, with no second press: the token sits in the
// fragment, which the web app redeems and no server receives or logs.
func oneClick(link string) string {
	return strings.Replace(link, "/sign-in?token=", "/sign-in#handoff=", 1)
}

// wayBack is the session of the workspace a browser came from when it opened the sandbox on the one
// origin both share, where the sandbox's cookie replaced it.
type wayBack struct {
	parent         WorkspaceRef
	ownHost        bool
	agentID, email string
	limited        bool
}

func (s *Service) wayBack(ctx context.Context, who Principal) (wayBack, error) {
	parent, found, err := s.ParentOfSandbox(ctx, who.Workspace.ID)
	if err != nil {
		return wayBack{}, err
	}
	if !found {
		return wayBack{}, ErrNoWayBack
	}
	back := wayBack{parent: parent}
	// Each on its own host, the workspace's cookie is still on its host: its address is enough.
	if s.SandboxURL(parent.Slug) != s.SandboxURL(who.Workspace.Slug) {
		back.ownHost = true
		return back, nil
	}
	if who.IsToken() {
		return wayBack{}, ErrNoWayBack
	}
	var from *string
	err = s.db.InWorkspace(ctx, who.Workspace.ID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT opened_from_session_id::text FROM sessions WHERE workspace_id=$1 AND id=$2`,
			who.Workspace.ID, who.SessionID).Scan(&from)
	})
	if err != nil {
		return wayBack{}, fmt.Errorf("way back: %w", err)
	}
	if from == nil {
		return wayBack{}, ErrNoWayBack
	}
	err = s.db.InWorkspace(ctx, parent.ID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT a.id::text,a.email,s.role_id IS NOT NULL FROM sessions s
			JOIN agents a ON a.workspace_id=s.workspace_id AND a.id=s.agent_id
			WHERE s.workspace_id=$1 AND s.id=$2 AND s.scope IS NULL AND s.revoked_at IS NULL AND s.expires_at>$3
			AND a.deactivated_at IS NULL`, parent.ID, *from, s.now()).Scan(&back.agentID, &back.email, &back.limited)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return wayBack{}, ErrNoWayBack
	}
	if err != nil {
		return wayBack{}, fmt.Errorf("way back: %w", err)
	}
	return back, nil
}

// CanReturn reports whether ReturnFromSandbox would give who a way to the workspace without signing in.
func (s *Service) CanReturn(ctx context.Context, who Principal) (bool, error) {
	_, err := s.wayBack(ctx, who)
	if errors.Is(err, ErrNoWayBack) {
		return false, nil
	}
	return err == nil, err
}

// ReturnFromSandbox is the way from a sandbox back to the workspace it copies: its bare address when it
// has a host of its own, else a one-time link for the session the sandbox was opened from, limited as
// that one is. ErrNoWayBack when there is none.
func (s *Service) ReturnFromSandbox(ctx context.Context, who Principal) (SandboxLink, error) {
	back, err := s.wayBack(ctx, who)
	if err != nil {
		return SandboxLink{}, err
	}
	if back.ownHost {
		return SandboxLink{URL: s.SandboxURL(back.parent.Slug), Opens: OpensWorkspace}, nil
	}
	ceiling := "admin"
	if back.limited {
		ceiling = "agent"
	}
	var link createdLink
	expires := s.now().Add(linkLifetime)
	err = s.db.InWorkspace(ctx, back.parent.ID, func(tx pgx.Tx) error {
		var err error
		link, err = s.createLinkTx(ctx, tx, back.parent.ID, back.agentID, back.email, "pairing", ceiling, nil)
		return err
	})
	if err != nil {
		return SandboxLink{}, fmt.Errorf("return from sandbox: %w", err)
	}
	return SandboxLink{URL: oneClick(link.URL), ExpiresAt: &expires, Opens: OpensWorkspace}, nil
}

// openedFrom is the browser's session in the workspace that linkWorkspace is the sandbox of, when the
// browser holds one (raw is its cookie) for the person the link signs in; "" otherwise.
func (s *Service) openedFrom(ctx context.Context, linkWorkspace, token, raw string) (string, error) {
	var parentID *string
	var email string
	err := s.db.InWorkspace(ctx, linkWorkspace, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT w.sandbox_of::text,p.email FROM pairing_links p JOIN workspaces w ON w.id=p.workspace_id
			WHERE p.workspace_id=$1 AND `+linkOfToken("$2"), linkWorkspace, tokenHash(token)).Scan(&parentID, &email)
	})
	if err != nil || parentID == nil {
		return "", err
	}
	var sessionID string
	err = s.db.InWorkspace(ctx, *parentID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT s.id::text FROM sessions s JOIN agents a ON a.workspace_id=s.workspace_id AND a.id=s.agent_id
			WHERE s.workspace_id=$1 AND s.token_hash=$2 AND s.scope IS NULL AND s.revoked_at IS NULL AND s.expires_at>$3
			AND a.deactivated_at IS NULL AND lower(a.email)=lower($4)`, *parentID, credentialHash(raw), s.now(), email).Scan(&sessionID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return sessionID, err
}

// sandboxName is "<workspace name> sandbox", the workspace's name cut to fit a workspace name.
func sandboxName(parent string) string {
	runes := []rune(parent)
	if most := domain.MaxWorkspaceNameRunes - len(sandboxNameSuffix); len(runes) > most {
		runes = runes[:most]
	}
	return strings.TrimSpace(string(runes)) + sandboxNameSuffix
}

// sandboxSlugs are <slug>-sandbox, then two with a random suffix for when another workspace holds it.
func (s *Service) sandboxSlugs(parent string) ([]string, error) {
	cut := func(longest int) string {
		if len(parent) <= longest {
			return parent
		}
		return strings.TrimRight(parent[:longest], "-")
	}
	var slugs []string
	if plain := cut(maxSlugLabel-len(sandboxSlugSuffix)) + sandboxSlugSuffix; email.ValidateHostedSlug(plain) == nil {
		slugs = append(slugs, plain)
	}
	for range 2 {
		suffix, err := s.slugSuffix()
		if err != nil {
			return nil, err
		}
		// Room for "-" and the four characters of the suffix.
		slugs = append(slugs, cut(maxSlugLabel-len(sandboxSlugSuffix)-5)+sandboxSlugSuffix+"-"+suffix)
	}
	return slugs, nil
}
