package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/colliedesk/colliedesk/server/internal/workspacehost"
	"github.com/jackc/pgx/v5"
)

// ErrInvalidCredential wraps every refusal of a credential: missing, unknown, revoked, expired, an agent
// token past its maximum age, or an agent token sent as a cookie. Any other error from Authenticate is a
// failure of the system, and a caller must not tell the client its credential is bad.
var ErrInvalidCredential = errors.New("invalid credential")

// ErrSessionRevoked is the refusal of a browser's session cookie whose session was revoked or whose person was
// deactivated, on its own workspace's host or APP_ORIGIN. It is an ErrInvalidCredential too. The web app ends
// the sign-in provider's session on it, as on Sign out, so a revoked browser needs a new code.
var ErrSessionRevoked = fmt.Errorf("%w: the session was revoked", ErrInvalidCredential)

// lastSeenInterval is how old last_seen_at must be before a request writes it again. One agent tool call
// authenticates several times in a moment; writing the row each time made those requests queue on it.
const lastSeenInterval = time.Minute

// goneFromParent is true for the session s of a sandbox w whose person is not an active member of the
// workspace the sandbox copies. It is false, and reads nothing more, for every other workspace.
const goneFromParent = `w.sandbox_of IS NOT NULL AND NOT EXISTS (SELECT 1 FROM agents sa
	JOIN agents pa ON pa.workspace_id=w.sandbox_of AND pa.email=sa.email AND pa.deactivated_at IS NULL
	WHERE sa.workspace_id=s.workspace_id AND sa.id=s.agent_id)`

// Authenticate finds the principal of a session or agent token. On a workspace's own host name
// (workspacehost.Slug) only that workspace's sessions and tokens are valid: a cookie is bound to the
// host it was set on, and a request there acts on that workspace and no other.
// A session refused on another workspace's host is refused before it is refreshed, so it is not extended.
func (s *Service) Authenticate(ctx context.Context, raw string, viaCookie bool) (Principal, error) {
	if raw == "" {
		return Principal{}, fmt.Errorf("%w: missing credential", ErrInvalidCredential)
	}
	// A code or a refresh token is only ever sent to the token endpoint, never as a bearer.
	if isOAuthCredential(raw) && !strings.HasPrefix(raw, oauthAccessPrefix) {
		return Principal{}, fmt.Errorf("%w: not an access token", ErrInvalidCredential)
	}
	oauthAccess := strings.HasPrefix(raw, oauthAccessPrefix)
	now := s.now()
	hash := credentialHash(raw)
	// Only the token-to-workspace lookup crosses workspaces; the session checks run scoped. An OAuth
	// access token is found in oauth_tokens, which names its grant (the session).
	var workspaceID, grantID string
	var gone bool
	err := s.db.Privileged(ctx, database.PrivilegeSessionToken, func(tx pgx.Tx) error {
		if oauthAccess {
			return tx.QueryRow(ctx, `SELECT s.workspace_id::text,t.session_id::text,`+goneFromParent+`
				FROM oauth_tokens t JOIN sessions s ON s.workspace_id=t.workspace_id AND s.id=t.session_id
				JOIN workspaces w ON w.id=s.workspace_id WHERE t.hash=$1 AND t.kind='access'`, hash).Scan(&workspaceID, &grantID, &gone)
		}
		return tx.QueryRow(ctx, `SELECT s.workspace_id::text,`+goneFromParent+`
			FROM sessions s JOIN workspaces w ON w.id=s.workspace_id WHERE s.token_hash=$1`, hash).Scan(&workspaceID, &gone)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, fmt.Errorf("%w: no such session", ErrInvalidCredential)
	}
	if err != nil {
		return Principal{}, fmt.Errorf("authenticate session: %w", err)
	}
	// A sandbox is for the people of its workspace: whoever is deactivated there is out of it at once.
	if gone {
		if viaCookie && !oauthAccess {
			return Principal{}, ErrSessionRevoked
		}
		return Principal{}, fmt.Errorf("%w: the person is no longer in the workspace of this sandbox", ErrInvalidCredential)
	}
	principal := Principal{ViaCookie: viaCookie}
	var trialEndsAt, createdAt, lastSeenAt time.Time
	var trialExtended, legacy bool
	var activeAgents int
	var scope string
	var tokenPermissions []string
	var roles []roleRow
	var limit roleRow
	// The active agents are counted only where plan limits apply, for the seat pause below.
	countAgents := "0"
	if s.planLimits {
		countAgents = "(SELECT count(*) FROM agents x WHERE x.workspace_id=s.workspace_id AND x.deactivated_at IS NULL)"
	}
	// The session is matched by its own token hash, or, for an OAuth access token, by its grant and an
	// access token of that grant that has not expired.
	match, args := `s.token_hash=$1`, []any{hash, now, workspaceID}
	if oauthAccess {
		match = `s.id=$4::uuid AND s.scope='oauth' AND EXISTS (SELECT 1 FROM oauth_tokens t
			WHERE t.workspace_id=s.workspace_id AND t.session_id=s.id AND t.hash=$1 AND t.kind='access' AND t.expires_at>$2)`
		args = append(args, grantID)
	}
	err = s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		// One query: the session, its person's roles (with their permissions) and the role the session is
		// limited to or follows. The permissions are worked out from these in Go (principalFrom).
		err := tx.QueryRow(ctx, `SELECT w.id::text,w.slug,w.name,w.timezone,w.sandbox_of IS NOT NULL,a.id::text,a.email,a.first_name,a.last_name,a.display_name,
			a.name_asked_at IS NOT NULL,a.timezone_override,a.setup_guide_hidden,a.trial_emails_off,a.kb_list_columns,a.kb_editor,s.id::text,w.trial_ends_at,COALESCE(s.scope,''),s.permissions,s.legacy,
			w.trial_extended_at IS NOT NULL,s.created_at,s.last_seen_at,`+countAgents+`,
			`+personRolesColumn+`,
			COALESCE(sr.id::text,''),COALESCE(sr.name,''),sr.system,sr.permissions,COALESCE(s.oauth_resource,''),a.public_name
			FROM sessions s JOIN agents a ON a.id=s.agent_id AND a.workspace_id=s.workspace_id JOIN workspaces w ON w.id=s.workspace_id
			LEFT JOIN roles sr ON sr.workspace_id=s.workspace_id AND sr.id=s.role_id
			WHERE s.workspace_id=$3 AND `+match+` AND s.revoked_at IS NULL AND s.expires_at>$2 AND a.deactivated_at IS NULL`, args...).
			Scan(&principal.Workspace.ID, &principal.Workspace.Slug, &principal.Workspace.Name, &principal.Workspace.Timezone, &principal.Workspace.Sandbox,
				&principal.Agent.ID, &principal.Agent.Email, &principal.Agent.FirstName, &principal.Agent.LastName, &principal.Agent.DisplayName,
				&principal.Agent.NameAsked, &principal.Agent.TimezoneOverride, &principal.Agent.SetupGuideHidden, &principal.Agent.TrialEmailsOff, &principal.Agent.KBListColumns, &principal.Agent.KBEditor, &principal.SessionID, &trialEndsAt, &scope, &tokenPermissions, &legacy,
				&trialExtended, &createdAt, &lastSeenAt, &activeAgents, &roles, &limit.ID, &limit.Name, &limit.System, &limit.Permissions, &principal.Resource, &principal.Agent.PublicName)
		if errors.Is(err, pgx.ErrNoRows) {
			if viaCookie && !oauthAccess {
				revoked, err := sessionRevokedHere(ctx, tx, workspaceID, hash)
				if err != nil {
					return err
				}
				if revoked {
					return ErrSessionRevoked
				}
			}
			return fmt.Errorf("%w: session revoked, expired or not found", ErrInvalidCredential)
		}
		if err != nil {
			return fmt.Errorf("authenticate session: %w", err)
		}
		// A grant authenticates only through its access tokens (its token_hash is of a value nobody holds).
		if (scope == ScopeOAuth) != oauthAccess {
			return fmt.Errorf("%w: session revoked, expired or not found", ErrInvalidCredential)
		}
		principal.setAccess(roles, limit, scope, tokenPermissions, legacy)
		// A browser attaches cookies by itself; an agent token is only ever sent on purpose, as a bearer.
		if viaCookie && principal.IsToken() {
			return fmt.Errorf("%w: agent tokens are not accepted as cookies", ErrInvalidCredential)
		}
		if slug, ok := workspacehost.Slug(ctx); ok && principal.Workspace.Slug != slug {
			return fmt.Errorf("%w: the session belongs to another workspace's host", ErrInvalidCredential)
		}
		expires := now.Add(sessionLifetime)
		// A grant expires only when unused, like a browser session; the app connects again in one step.
		if principal.IsToken() && !principal.IsOAuth() {
			// A token that is used every day still ends one year after its creation.
			limit := createdAt.Add(agentTokenMaxAge)
			if !now.Before(limit) {
				return fmt.Errorf("%w: agent token is older than its maximum age", ErrInvalidCredential)
			}
			if limit.Before(expires) {
				expires = limit
			}
		}
		if sinceSeen := now.Sub(lastSeenAt); sinceSeen < 0 || sinceSeen >= lastSeenInterval {
			if _, err := tx.Exec(ctx, `UPDATE sessions SET last_seen_at=$2,expires_at=$3 WHERE id=$1 AND workspace_id=$4`,
				principal.SessionID, now, expires, workspaceID); err != nil {
				return fmt.Errorf("refresh session: %w", err)
			}
		}
		if s.planLimits {
			subscriptions, err := store.LoadSubscriptions(ctx, tx, workspaceID)
			if err != nil {
				return fmt.Errorf("load subscriptions: %w", err)
			}
			principal.Access = domain.NewAccess(subscriptions, trialEndsAt, now)
			principal.Access.TrialExtended = trialExtended
			// After a move to a smaller plan the newest agents beyond the cap are paused. The rank is
			// read only then, so a workspace that fits pays one count in the query above.
			if limit := domain.LimitsFor(principal.Access.Plan).Agents; !principal.Access.Locked && activeAgents > limit {
				principal.Access.AgentsOver = activeAgents - limit
				rank, err := store.AgentSeatRank(ctx, tx, workspaceID, principal.Agent.ID)
				if err != nil {
					return fmt.Errorf("rank agent seat: %w", err)
				}
				principal.Access.SeatPaused = rank > limit
			}
		}
		return nil
	})
	if err != nil {
		return Principal{}, err
	}
	return principal, nil
}

// ListSessions lists the caller's own sessions and tokens, and everyone's with team:revoke.
func (s *Service) ListSessions(ctx context.Context, principal Principal) ([]domain.Session, error) {
	// A grant whose code no app exchanged yet is not a connection.
	query := `SELECT ` + sessionColumns + sessionFrom + ` WHERE s.workspace_id=$1 AND (s.scope IS DISTINCT FROM 'oauth' OR s.oauth_connected_at IS NOT NULL)`
	args := []any{principal.Workspace.ID}
	if !principal.Can(PermTeamRevoke) {
		query += " AND s.agent_id=$2"
		args = append(args, principal.Agent.ID)
	}
	query += " ORDER BY s.last_seen_at DESC"
	var sessions []domain.Session
	err := s.db.InWorkspace(ctx, principal.Workspace.ID, func(tx pgx.Tx) error {
		var err error
		sessions, err = listSessions(ctx, tx, query, args)
		return err
	})
	now := s.now()
	for index := range sessions {
		sessions[index].Current = sessions[index].ID == principal.SessionID
		if app := sessions[index].App; app != nil {
			app.NeedsReconnecting = sessions[index].RevokedAt != nil || !sessions[index].ExpiresAt.After(now)
		}
	}
	return sessions, err
}

// sessionColumns is the select list scanSession reads, from sessionFrom.
const sessionColumns = `s.id::text,s.agent_id::text,a.email,COALESCE(NULLIF(btrim(a.display_name),''),a.email),s.label,COALESCE(s.scope,''),s.permissions,s.legacy,
	COALESCE(sr.id::text,''),COALESCE(sr.name,''),sr.system,sr.permissions,
	` + personRolesColumn + `,
	s.created_at,s.last_seen_at,s.expires_at,s.revoked_at,COALESCE(s.oauth_client_id,''),COALESCE(s.user_agent,''),s.oauth_connected_at`

// sessionFrom joins a session to its person and its role.
const sessionFrom = ` FROM sessions s` + sessionJoins

const sessionJoins = ` JOIN agents a ON a.id=s.agent_id AND a.workspace_id=s.workspace_id
	LEFT JOIN roles sr ON sr.workspace_id=s.workspace_id AND sr.id=s.role_id`

func scanSession(row pgx.Row) (domain.Session, error) {
	var session domain.Session
	var scope string
	var permissions []string
	var legacy bool
	var role roleRow
	var personRoles []roleRow
	var clientID, userAgent string
	var connectedAt *time.Time
	if err := row.Scan(&session.ID, &session.AgentID, &session.AgentEmail, &session.AgentName, &session.Label, &scope, &permissions, &legacy,
		&role.ID, &role.Name, &role.System, &role.Permissions, &personRoles,
		&session.CreatedAt, &session.LastSeenAt, &session.ExpiresAt, &session.RevokedAt, &clientID, &userAgent, &connectedAt); err != nil {
		return domain.Session{}, fmt.Errorf("scan session: %w", err)
	}
	session.CreatedAt = domain.UTC(session.CreatedAt)
	session.LastSeenAt = domain.UTC(session.LastSeenAt)
	session.ExpiresAt = domain.UTC(session.ExpiresAt)
	session.RevokedAt = domain.UTCOptional(session.RevokedAt)
	session.Permissions = []string{}
	switch {
	case scope == "" && role.ID != "":
		ref := role.ref()
		session.Role = &ref
	case scope == "":
	case scope == ScopeOAuth:
		// An AI app's grant: everything its person holds now, limited like the session that allowed it.
		given := rolesPermissions(personRoles)
		var limited *domain.RoleRef
		if role.ID != "" {
			ref := role.ref()
			limited = &ref
			given = given.Intersect(role.permissions())
		}
		session.Token = &domain.TokenGrant{Kind: domain.TokenKindOAuth, Role: limited, RoleHeld: true, Permissions: given.Sorted()}
		app := domain.ConnectedApp{ClientID: clientID, UserAgent: userAgent, ConnectedAt: session.CreatedAt}
		if connectedAt != nil {
			app.ConnectedAt = domain.UTC(*connectedAt)
		}
		session.App = &app
	case legacy:
		tier := scope
		session.Token = &domain.TokenGrant{Kind: domain.TokenKindLegacy, LegacyTier: &tier, Permissions: legacyGiven(scope, permissions).Sorted()}
	case scope == ScopeRole:
		ref := role.ref()
		given := role.permissions()
		session.Token = &domain.TokenGrant{Kind: domain.TokenKindRole, Role: &ref, RoleHeld: rolesPermissions(personRoles).HoldsAll(given), Permissions: given.Sorted()}
	default:
		session.Token = &domain.TokenGrant{Kind: domain.TokenKindCustom, Permissions: NewPermissionSet(permissions).Sorted()}
	}
	if session.Token != nil {
		session.Permissions = session.Token.Permissions
	}
	return session, nil
}

func listSessions(ctx context.Context, tx pgx.Tx, query string, args []any) ([]domain.Session, error) {
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()
	sessions := make([]domain.Session, 0)
	for rows.Next() {
		session, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, session)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate sessions: %w", err)
	}
	return sessions, nil
}

// MissingPermissionError: the call needs a permission this principal lacks.
type MissingPermissionError struct{ Permission string }

func (e *MissingPermissionError) Error() string { return "missing permission " + e.Permission }

// RevokeSession revokes one session or token of the workspace. The caller's own always; another
// person's needs team:revoke and every permission that person holds (*domain.ExceedsYoursError). An id
// of no session of the workspace reports false.
func (s *Service) RevokeSession(ctx context.Context, principal Principal, sessionID string) (bool, error) {
	var revoked bool
	err := s.db.InWorkspace(ctx, principal.Workspace.ID, func(tx pgx.Tx) error {
		var owner string
		err := tx.QueryRow(ctx, `SELECT agent_id::text FROM sessions WHERE workspace_id=$1 AND id::text=$2`, principal.Workspace.ID, sessionID).Scan(&owner)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if owner != principal.Agent.ID {
			if !principal.Can(PermTeamRevoke) {
				return &MissingPermissionError{Permission: PermTeamRevoke}
			}
			if err := store.RequireOutranksTx(ctx, tx, principal.Workspace.ID, store.Caller{AgentID: principal.Agent.ID, Permissions: principal.Effective()}, owner); err != nil {
				return err
			}
		}
		result, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at=COALESCE(revoked_at,$3) WHERE id=$1 AND workspace_id=$2`, sessionID, principal.Workspace.ID, s.now())
		revoked = result.RowsAffected() == 1
		return err
	})
	if err != nil {
		return false, fmt.Errorf("revoke session: %w", err)
	}
	return revoked, nil
}

// EndSession revokes the session with the raw token in workspaceID: a session that was only a step on
// the way to another host (a sign-in on APP_ORIGIN that continues on the workspace's own host).
func (s *Service) EndSession(ctx context.Context, workspaceID, raw string) error {
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at=COALESCE(revoked_at,$2) WHERE workspace_id=$1 AND token_hash=$3`,
			workspaceID, s.now(), credentialHash(raw))
		return err
	})
	if err != nil {
		return fmt.Errorf("end session: %w", err)
	}
	return nil
}

func (s *Service) Logout(ctx context.Context, principal Principal) error {
	err := s.db.InWorkspace(ctx, principal.Workspace.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at=COALESCE(revoked_at,$2) WHERE id=$1 AND workspace_id=$3`,
			principal.SessionID, s.now(), principal.Workspace.ID)
		return err
	})
	if err != nil {
		return fmt.Errorf("logout: %w", err)
	}
	return nil
}

// sessionRevokedHere reports whether the person's session with hash was revoked, or its person deactivated,
// read in the session's own workspace. It is told only on that workspace's own host (or APP_ORIGIN), so a
// cookie carried to another workspace's host learns nothing there. An expired session is not revoked.
func sessionRevokedHere(ctx context.Context, tx pgx.Tx, workspaceID string, hash []byte) (bool, error) {
	var slug string
	var revoked bool
	err := tx.QueryRow(ctx, `SELECT w.slug, s.revoked_at IS NOT NULL OR a.deactivated_at IS NOT NULL
		FROM sessions s JOIN agents a ON a.id=s.agent_id AND a.workspace_id=s.workspace_id JOIN workspaces w ON w.id=s.workspace_id
		WHERE s.workspace_id=$1 AND s.token_hash=$2 AND s.scope IS NULL`, workspaceID, hash).Scan(&slug, &revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read why the session ended: %w", err)
	}
	if host, onWorkspaceHost := workspacehost.Slug(ctx); onWorkspaceHost && host != slug {
		return false, nil
	}
	return revoked, nil
}
