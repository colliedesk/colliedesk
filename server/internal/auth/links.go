package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/colliedesk/colliedesk/server/internal/workspacehost"
	"github.com/jackc/pgx/v5"
)

type Redeemed struct {
	Token     string           `json:"token,omitempty"`
	Agent     domain.Agent     `json:"agent"`
	Workspace domain.Workspace `json:"workspace"`
	// ContinueURL is where a browser that signed in on APP_ORIGIN continues: its workspace's own host,
	// signed in there by a one-time token in the address's fragment. Absent everywhere else.
	ContinueURL *string `json:"continue_url,omitempty"`
	// OtherWorkspaces is true when a cloud sign-in's verified email is also an active agent of another
	// workspace: APP_ORIGIN then asks which workspace to open instead of sending the browser to this one.
	OtherWorkspaces bool `json:"-"`
}

// ErrLinkRefused marks every error of Redeem that is about the link or its person: it does not sign in, now
// or on another try. An error without it (the database failed) says nothing about the link.
var ErrLinkRefused = errors.New("the link does not sign in")

// refuseLink marks reason, which stays readable with errors.Is and errors.As, as a refusal of the link.
func refuseLink(reason error) error {
	return fmt.Errorf("redeem link: %w: %w", ErrLinkRefused, reason)
}

// ErrLinkOfAnotherWorkspace refuses a one-time link on the host of a workspace it does not belong to.
var ErrLinkOfAnotherWorkspace = errors.New("the link belongs to another workspace")

// ErrHandoffOffItsHost refuses a hand-off redeemed anywhere but as a cookie session on its workspace's
// own host: it carries a browser's sign-in across, never a token a client keeps.
var ErrHandoffOffItsHost = errors.New("a hand-off signs in only as a cookie session on its workspace's host")

// expiredHandoffsPerSweep bounds how many expired hand-offs one new hand-off deletes, so a page load
// never waits on a large delete; every hand-off sweeps again.
const expiredHandoffsPerSweep = 100

// Handoff makes a one-time link that signs the principal's agent in on the workspace's own host with
// the same role, valid for a minute. It returns the token only: the caller puts it in the address's
// fragment, which no server receives or logs. It also deletes some of the workspace's expired
// hand-offs: they are worth nothing after their minute, and every page load can make one.
func (s *Service) Handoff(ctx context.Context, principal Principal) (string, error) {
	var link createdLink
	err := s.db.InWorkspace(ctx, principal.Workspace.ID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM pairing_links WHERE id IN (SELECT id FROM pairing_links
			WHERE workspace_id=$1 AND kind='handoff' AND expires_at<=$2 LIMIT $3)`, principal.Workspace.ID, s.now(), expiredHandoffsPerSweep); err != nil {
			return fmt.Errorf("delete expired hand-offs: %w", err)
		}
		var err error
		// A session limited to the Agent role hands that limit on (role ceiling agent); any other is whole.
		ceiling := "admin"
		if principal.LimitedTo != nil {
			ceiling = "agent"
		}
		link, err = s.createLinkFor(ctx, tx, principal.Workspace.ID, principal.Agent.ID, principal.Agent.Email, "handoff", ceiling, nil, handoffLifetime)
		return err
	})
	if err != nil {
		return "", err
	}
	return link.Token, nil
}

type createdLink struct {
	Token     string
	URL       string
	ID        string
	CreatedAt time.Time
}

func (s *Service) createLinkTx(ctx context.Context, tx pgx.Tx, workspaceID, agentID, email, kind, ceiling string, creatorID *string) (createdLink, error) {
	return s.createLinkFor(ctx, tx, workspaceID, agentID, email, kind, ceiling, creatorID, linkLifetime)
}

func (s *Service) createLinkFor(ctx context.Context, tx pgx.Tx, workspaceID, agentID, email, kind, ceiling string, creatorID *string, lifetime time.Duration) (createdLink, error) {
	token, hash, err := newToken()
	if err != nil {
		return createdLink{}, err
	}
	var nullableAgent any
	if agentID != "" {
		nullableAgent = agentID
	}
	var linkID, slug string
	var createdAt time.Time
	err = tx.QueryRow(ctx, `INSERT INTO pairing_links(workspace_id,agent_id,email,kind,role_ceiling,token_hash,created_by_agent_id,expires_at)
		VALUES($1,$2,lower($3),$4,$5,$6,$7,$8) RETURNING id::text, (SELECT slug FROM workspaces WHERE id=$1), created_at`,
		workspaceID, nullableAgent, email, kind, ceiling, hash, creatorID, s.now().Add(lifetime)).Scan(&linkID, &slug, &createdAt)
	if err != nil {
		return createdLink{}, fmt.Errorf("create %s link: %w", kind, err)
	}
	return createdLink{Token: token, URL: s.redeemURL(token, slug), ID: linkID, CreatedAt: createdAt}, nil
}

// ErrInviteLapsed: the person responsible for the invite can no longer give what it gives.
var ErrInviteLapsed = errors.New("the invite no longer works")

// linkOfToken is the SQL condition that the pairing link p is the one the token hash in param opens: through
// one of an invite's links (invite_link_tokens), else the hash on the link itself.
func linkOfToken(param string) string {
	return `p.id = COALESCE((SELECT t.link_id FROM invite_link_tokens t WHERE t.token_hash=` + param + `),
		(SELECT o.id FROM pairing_links o WHERE o.token_hash=` + param + `))`
}

// linkOf finds the workspace and kind of the one-time link with token. A link's workspace is unknown
// until its hash is looked up, so this is the one lookup that crosses workspaces; everything after it
// runs scoped to that workspace. ErrUnknownLink when no link has the token.
func (s *Service) linkOf(ctx context.Context, token string) (string, string, error) {
	var workspaceID, kind string
	err := s.db.Privileged(ctx, database.PrivilegeLinkToken, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT p.workspace_id::text, p.kind FROM pairing_links p WHERE `+linkOfToken("$1"), tokenHash(token)).Scan(&workspaceID, &kind)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrUnknownLink
	}
	if err != nil {
		return "", "", fmt.Errorf("find link: %w", err)
	}
	return workspaceID, kind, nil
}

// Redeem spends a one-time link for a new session; cookie tells whether the session will be a browser's
// cookie (true) or a bearer token the client keeps. A link that does not sign in is ErrLinkRefused, one the
// plan holds back its own error (domain.PlanLimitError, domain.LockedError); any other error is a failure.
func (s *Service) Redeem(ctx context.Context, token, requestedRole, label string, cookie bool) (Redeemed, error) {
	return s.RedeemLink(ctx, Redemption{Token: token, RequestedRole: requestedRole, Label: label, Cookie: cookie})
}

// Redemption is what a client sends to spend a one-time link.
type Redemption struct {
	Token         string
	RequestedRole string
	Label         string
	// Cookie tells whether the session will be a browser's cookie or a bearer token the client keeps.
	Cookie bool
	// Current is the session cookie the browser already holds, "" for none.
	Current string
	// Names are the first and last name of the person who joins with an invite; other links ignore them.
	Names store.AgentNames
}

// RedeemLink is Redeem with everything a client may send. A link into a sandbox remembers the session of
// the workspace it was opened from (Current), so the same browser can go back.
func (s *Service) RedeemLink(ctx context.Context, in Redemption) (Redeemed, error) {
	token, requestedRole, label, cookie, current := in.Token, in.RequestedRole, in.Label, in.Cookie, in.Current
	// The redemption itself, with its checks and the row lock, runs scoped to the link's workspace.
	linkWorkspace, _, err := s.linkOf(ctx, token)
	if errors.Is(err, ErrUnknownLink) {
		return Redeemed{}, refuseLink(err)
	}
	if err != nil {
		return Redeemed{}, fmt.Errorf("redeem link: %w", err)
	}
	// Read before the redemption's transaction starts, so no request holds two connections.
	var openedFrom *string
	if current != "" {
		from, err := s.openedFrom(ctx, linkWorkspace, token, current)
		// The link was deleted since it was found.
		if errors.Is(err, pgx.ErrNoRows) {
			return Redeemed{}, refuseLink(err)
		}
		if err != nil {
			return Redeemed{}, fmt.Errorf("redeem link: %w", err)
		}
		if from != "" {
			openedFrom = &from
		}
	}
	tx, err := s.db.BeginWorkspace(ctx, linkWorkspace)
	if err != nil {
		return Redeemed{}, fmt.Errorf("begin redeem: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	now := s.now()
	var linkID, workspaceID, email, kind, ceiling, slug string
	var agentID *string
	err = tx.QueryRow(ctx, `SELECT p.id::text,p.workspace_id::text,p.agent_id::text,p.email,p.kind,p.role_ceiling,w.slug FROM pairing_links p
		JOIN workspaces w ON w.id=p.workspace_id
		WHERE `+linkOfToken("$1")+` AND p.used_at IS NULL AND p.revoked_at IS NULL AND p.expires_at>$2
			AND NOT EXISTS (SELECT 1 FROM invite_link_tokens t WHERE t.token_hash=$1 AND t.expires_at<=$2)
		FOR UPDATE OF p`, tokenHash(token), now).
		Scan(&linkID, &workspaceID, &agentID, &email, &kind, &ceiling, &slug)
	// Used, revoked or expired.
	if errors.Is(err, pgx.ErrNoRows) {
		return Redeemed{}, refuseLink(err)
	}
	if err != nil {
		return Redeemed{}, fmt.Errorf("redeem link: %w", err)
	}
	// On a workspace's own host only that workspace's links sign in; the link stays unused.
	hostSlug, onWorkspaceHost := workspacehost.Slug(ctx)
	if onWorkspaceHost && hostSlug != slug {
		return Redeemed{}, refuseLink(ErrLinkOfAnotherWorkspace)
	}
	if kind == "handoff" && (!onWorkspaceHost || !cookie) {
		return Redeemed{}, refuseLink(ErrHandoffOffItsHost)
	}
	// A pairing or hand-off link with the agent ceiling, or a sign-in that asks for the agent role (older
	// clients), limits the session to the Agent role; an invite's ceiling only records its roles.
	limited := kind != "invite" && ceiling == "agent"
	if requestedRole != "" {
		if requestedRole != "agent" && requestedRole != "admin" {
			return Redeemed{}, refuseLink(errors.New("invalid requested role"))
		}
		if limited && requestedRole == "admin" {
			return Redeemed{}, refuseLink(errors.New("requested role exceeds invite ceiling"))
		}
		limited = limited || requestedRole == "agent"
	}
	err = requireActiveAgent(ctx, tx, workspaceID, agentID, email)
	if errors.Is(err, domain.ErrAgentDeactivated) {
		return Redeemed{}, refuseLink(err)
	}
	if err != nil {
		return Redeemed{}, err
	}
	if kind == "invite" {
		if s.planLimits {
			if err := store.CheckAgentSeat(ctx, tx, workspaceID, now, email, linkID, s.plansOnSale); err != nil {
				return Redeemed{}, err
			}
		}
		// The invited person gets the invite's roles, added to any they hold; someone new holds only them.
		var created string
		var inserted bool
		if err := tx.QueryRow(ctx, `INSERT INTO agents(workspace_id,email,role) VALUES($1,lower($2),$3)
			ON CONFLICT(workspace_id,email) DO UPDATE SET email=EXCLUDED.email
			RETURNING id::text,(xmax=0)`, workspaceID, email, ceiling).Scan(&created, &inserted); err != nil {
			return Redeemed{}, fmt.Errorf("create invited agent: %w", err)
		}
		var invitedBy *string
		if err := tx.QueryRow(ctx, `SELECT created_by_agent_id::text FROM pairing_links WHERE workspace_id=$1 AND id=$2`, workspaceID, linkID).Scan(&invitedBy); err != nil {
			return Redeemed{}, fmt.Errorf("invite creator: %w", err)
		}
		// An invite signs in as an existing member only when it was made for that member, and only while
		// its creator may still change their roles; a link made for someone new signs in no one who
		// joined since.
		// Someone new joins only while the person responsible for the invite could still give its roles.
		if inserted {
			may, err := store.InviterMayStillGive(ctx, tx, workspaceID, linkID)
			if err != nil {
				return Redeemed{}, err
			}
			if !may {
				return Redeemed{}, refuseLink(ErrInviteLapsed)
			}
		} else {
			if agentRef(agentID) != created {
				return Redeemed{}, refuseLink(domain.ErrAlreadyMember)
			}
			inviter, err := store.MemberCallerTx(ctx, tx, workspaceID, invitedBy)
			if err != nil {
				return Redeemed{}, err
			}
			err = store.RequireMayReinviteTx(ctx, tx, workspaceID, inviter, created)
			if errors.As(err, new(*domain.ExceedsYoursError)) {
				return Redeemed{}, refuseLink(err)
			}
			if err != nil {
				return Redeemed{}, fmt.Errorf("redeem link: %w", err)
			}
		}
		var roleIDs []string
		rows, err := tx.Query(ctx, `SELECT i.role_id::text FROM invite_roles i WHERE i.workspace_id=$1 AND i.link_id=$2`, workspaceID, linkID)
		if err != nil {
			return Redeemed{}, fmt.Errorf("invite roles: %w", err)
		}
		if roleIDs, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return Redeemed{}, fmt.Errorf("invite roles: %w", err)
		}
		err = store.GiveRolesOnJoin(ctx, tx, workspaceID, created, roleIDs, inserted, invitedBy)
		if errors.Is(err, store.ErrInviteRolesGone) {
			return Redeemed{}, refuseLink(err)
		}
		if err != nil {
			return Redeemed{}, err
		}
		if err := store.RenameAgent(ctx, tx, workspaceID, created, in.Names); err != nil {
			return Redeemed{}, err
		}
		agentID = &created
	}
	if agentID == nil {
		return Redeemed{}, refuseLink(errors.New("pairing link has no agent"))
	}
	// Older clients may ask for admin: only a person who holds the Admin role gets it.
	if requestedRole == "admin" {
		var admin bool
		if err := tx.QueryRow(ctx, `SELECT `+store.HoldsAdminRole+` FROM agents a WHERE a.workspace_id=$1 AND a.id=$2`, workspaceID, *agentID).Scan(&admin); err != nil {
			return Redeemed{}, fmt.Errorf("requested role: %w", err)
		}
		if !admin {
			return Redeemed{}, refuseLink(errors.New("requested role admin: the person does not hold the Admin role"))
		}
	}
	// Joining an invite shows the person opened it, even when the page never said so.
	if _, err := tx.Exec(ctx, `UPDATE pairing_links SET used_at=$2,
		opened_at=CASE WHEN kind='invite' THEN COALESCE(opened_at,$2) ELSE opened_at END WHERE id=$1`, linkID, now); err != nil {
		return Redeemed{}, fmt.Errorf("consume link: %w", err)
	}
	sessionToken, sessionHash, err := newToken()
	if err != nil {
		return Redeemed{}, err
	}
	if label == "" {
		label = "Browser session"
	}
	// role_ceiling is kept for a rollback; role_id is what limits the session now.
	if _, err := tx.Exec(ctx, `INSERT INTO sessions(workspace_id,agent_id,token_hash,role_ceiling,label,expires_at,role_id,opened_from_session_id)
		SELECT $1,a.id,$3,CASE WHEN NOT $6 AND `+store.HoldsAdminRole+` THEN 'admin' ELSE 'agent' END,$4,$5,
			CASE WHEN $6 THEN (SELECT r.id FROM roles r WHERE r.workspace_id=$1 AND r.system='agent') END,$7
		FROM agents a WHERE a.workspace_id=$1 AND a.id=$2`, workspaceID, *agentID, sessionHash, label, now.Add(sessionLifetime), limited, openedFrom); err != nil {
		return Redeemed{}, fmt.Errorf("create session: %w", err)
	}
	result, err := scanRedeemed(ctx, tx, workspaceID, *agentID)
	if err != nil {
		return Redeemed{}, err
	}
	result.Token = sessionToken
	if err := tx.Commit(ctx); err != nil {
		return Redeemed{}, fmt.Errorf("commit redeem: %w", err)
	}
	return result, nil
}

func scanRedeemed(ctx context.Context, tx pgx.Tx, workspaceID, agentID string) (Redeemed, error) {
	var result Redeemed
	err := tx.QueryRow(ctx, `SELECT w.id::text,w.slug,w.name,w.timezone,w.sandbox_of IS NOT NULL,a.id::text,a.email,a.first_name,a.last_name,a.display_name,`+store.AgentRolesColumn+`,a.timezone_override,a.public_name
		FROM workspaces w JOIN agents a ON a.workspace_id=w.id WHERE w.id=$1 AND a.id=$2`, workspaceID, agentID).
		Scan(&result.Workspace.ID, &result.Workspace.Slug, &result.Workspace.Name, &result.Workspace.Timezone, &result.Workspace.Sandbox,
			&result.Agent.ID, &result.Agent.Email, &result.Agent.FirstName, &result.Agent.LastName, &result.Agent.DisplayName, &result.Agent.Roles, &result.Agent.TimezoneOverride, &result.Agent.PublicName)
	if err != nil {
		return Redeemed{}, fmt.Errorf("load redeemed identity: %w", err)
	}
	return result, nil
}

// requireActiveAgent returns domain.ErrAgentDeactivated when the link belongs to a deactivated agent:
// the agent a pairing link names, or the agent that already has the invited address.
func requireActiveAgent(ctx context.Context, tx pgx.Tx, workspaceID string, agentID *string, email string) error {
	// FOR SHARE makes this check and the session insert one step against a deactivation: that holds the
	// row exclusively until it commits, so a redeem that started first finishes first and its session is
	// revoked afterwards, and one that starts later sees the flag.
	var deactivated bool
	err := tx.QueryRow(ctx, `SELECT deactivated_at IS NOT NULL FROM agents WHERE workspace_id=$1
		AND (id::text=$2 OR ($2='' AND email=lower($3))) FOR SHARE`, workspaceID, agentRef(agentID), email).Scan(&deactivated)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check agent state: %w", err)
	}
	if deactivated {
		return domain.ErrAgentDeactivated
	}
	return nil
}

func agentRef(agentID *string) string {
	if agentID == nil {
		return ""
	}
	return *agentID
}
