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
	smtpmail "github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/milestones"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// ErrInvalidInviteEmail: an invite needs an email address.
var ErrInvalidInviteEmail = errors.New("an invite needs an email address")

// Refusals of sending an invite again.
var (
	ErrInviteNotFound    = errors.New("no such invite")
	ErrInviteJoined      = errors.New("the person joined")
	ErrInviteRevoked     = errors.New("the invite was revoked")
	ErrEmailNotAvailable = errors.New("this server cannot send email")
	// ErrAddressNotSendable: the invite's address is not one mail can be sent to.
	ErrAddressNotSendable = errors.New("this address cannot be emailed")
)

// ResendTooSoonError: an invite was emailed less than inviteResendWait ago; Wait is what is left of it.
type ResendTooSoonError struct{ Wait time.Duration }

func (e *ResendTooSoonError) Error() string { return "this invite was emailed less than a minute ago" }

// InviteEmailLimitError: a daily cap of invite emails is reached; Wait is until one leaves the window. It
// never says which cap, so nobody learns that another workspace invited an address.
type InviteEmailLimitError struct{ Wait time.Duration }

func (e *InviteEmailLimitError) Error() string { return emailLimitMessage }

// How invite links reach people: the server emails each, or the caller sends them.
const (
	DeliveryEmail = "email"
	DeliveryLink  = "link"
)

// The limits of invite emails. The daily caps apply on the hosted cloud only; the minute between two emails
// of one invite applies everywhere.
const (
	inviteEmailsPerWorkspacePerDay = 50
	inviteEmailsPerAddressPerDay   = 5
	inviteEmailWindow              = 24 * time.Hour
	inviteResendWait               = time.Minute
	// maxLinksPerInvite only stops the links of an invite from growing without end.
	maxLinksPerInvite = 20
)

const emailLimitMessage = "We cannot email this address right now. Make a link and send it yourself."

// InviteAddress is one address as it was typed (Input) and the address read from it, lower case; Email is
// empty when Input is not an address.
type InviteAddress struct{ Input, Email string }

// NewInvites is a batch of invites with one set of roles.
type NewInvites struct {
	Addresses []InviteAddress
	RoleIDs   []string
	RoleNames []string
	// Delivery is DeliveryEmail, DeliveryLink or "" (email when CanEmail, else link).
	Delivery string
	CanEmail bool
}

// The outcomes of one address of a batch.
const (
	OutcomeInvited        = "invited"
	OutcomeAlreadyInvited = "already_invited"
	OutcomeAlreadyMember  = "already_member"
	OutcomeDeactivated    = "deactivated"
	OutcomeInvalidEmail   = "invalid_email"
	OutcomeNoSeat         = "no_seat"
	OutcomeEmailLimit     = "email_limit"
)

// InviteMember is who an address that is already in the workspace belongs to. RoleIDs is nil for a caller
// who may not read the team.
type InviteMember struct {
	ID      string   `json:"id"`
	RoleIDs []string `json:"role_ids"`
}

// InviteOutcome is what happened to one address.
type InviteOutcome struct {
	Input   string         `json:"input"`
	Email   *string        `json:"email"`
	Outcome string         `json:"outcome"`
	Message string         `json:"message"`
	Invite  *domain.Invite `json:"invite"`
	URL     *string        `json:"url"`
	Member  *InviteMember  `json:"member"`
}

// InviteBatch is the answer to a batch: what happened to each address, in order.
type InviteBatch struct {
	Delivery  string          `json:"delivery"`
	Items     []InviteOutcome `json:"items"`
	SeatsLeft *int            `json:"seats_left"`
}

// CreateInvite invites email with roles (by ids or by names; the Agent role when neither is given). The
// caller must hold every permission of those roles (*domain.ExceedsYoursError). An invite to someone
// already in the workspace adds roles and signs in as them, so it needs a person who may change their
// roles (store.RequireMayReinviteTx); an agent token gets domain.ErrAlreadyMember. The link records that
// member, and it signs in no one else.
func (s *Service) CreateInvite(ctx context.Context, principal Principal, email string, roleIDs, roleNames []string) (domain.Invite, string, error) {
	email = strings.TrimSpace(email)
	if !strings.Contains(email, "@") {
		return domain.Invite{}, "", ErrInvalidInviteEmail
	}
	workspaceID := principal.Workspace.ID
	tx, err := s.db.BeginWorkspace(ctx, workspaceID)
	if err != nil {
		return domain.Invite{}, "", fmt.Errorf("begin invite: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := requireActiveAgent(ctx, tx, workspaceID, nil, strings.ToLower(email)); err != nil {
		return domain.Invite{}, "", err
	}
	var memberID string
	err = tx.QueryRow(ctx, `SELECT id::text FROM agents WHERE workspace_id=$1 AND email=lower($2)`, workspaceID, email).Scan(&memberID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return domain.Invite{}, "", fmt.Errorf("find member: %w", err)
	}
	if memberID != "" {
		if err := s.mayReinvite(ctx, tx, principal, memberID); err != nil {
			return domain.Invite{}, "", err
		}
	}
	ceiling, ids, err := inviteRoles(ctx, tx, principal, roleIDs, roleNames)
	if err != nil {
		return domain.Invite{}, "", err
	}
	if s.planLimits {
		if err := store.CheckAgentSeat(ctx, tx, workspaceID, s.now(), strings.ToLower(email), "", s.plansOnSale); err != nil {
			return domain.Invite{}, "", err
		}
	}
	address := strings.ToLower(email)
	links, err := s.insertInvitesTx(ctx, tx, principal, memberID, []string{address}, ceiling, ids)
	if err != nil {
		return domain.Invite{}, "", err
	}
	link := links[address]
	token, _, err := s.addInviteLinkTx(ctx, tx, workspaceID, link.ID, lifetimeOf(memberID))
	if err != nil {
		return domain.Invite{}, "", err
	}
	// An invite to someone who is not a member yet brings a teammate; one to a member changes their roles.
	if memberID == "" {
		if err := milestones.Record(ctx, tx, workspaceID, milestones.TeammateInvited, link.CreatedAt, map[string]any{"invite_id": link.ID}); err != nil {
			return domain.Invite{}, "", err
		}
	}
	invite, err := s.loadInvite(ctx, tx, workspaceID, link.ID)
	if err != nil {
		return domain.Invite{}, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Invite{}, "", fmt.Errorf("commit invite: %w", err)
	}
	return invite, s.redeemURL(token, principal.Workspace.Slug), nil
}

// lifetimeOf is how long an invite and each of its links work: a link into an account that already exists
// keeps the short life of a sign-in link.
func lifetimeOf(memberID string) time.Duration {
	if memberID != "" {
		return linkLifetime
	}
	return inviteLifetime
}

// mayReinvite refuses an invite that signs in as memberID unless the caller may change their roles.
func (s *Service) mayReinvite(ctx context.Context, tx pgx.Tx, principal Principal, memberID string) error {
	if principal.IsToken() {
		return domain.ErrAlreadyMember
	}
	caller := store.Caller{AgentID: principal.Agent.ID, Permissions: principal.Effective()}
	return store.RequireMayReinviteTx(ctx, tx, principal.Workspace.ID, caller, memberID)
}

// inviteRoles resolves the roles of a new invite (the Agent role when none is named) and checks that the
// caller holds all they give.
func inviteRoles(ctx context.Context, tx pgx.Tx, principal Principal, roleIDs, roleNames []string) (string, []string, error) {
	if len(roleIDs) == 0 && len(roleNames) == 0 {
		roleNames = []string{"Agent"}
		if err := tx.QueryRow(ctx, `SELECT name FROM roles WHERE workspace_id=$1 AND system='agent'`, principal.Workspace.ID).Scan(&roleNames[0]); err != nil {
			return "", nil, fmt.Errorf("find the Agent role: %w", err)
		}
	}
	roles, err := store.ResolveRoles(ctx, tx, principal.Workspace.ID, roleIDs, roleNames)
	if err != nil {
		return "", nil, err
	}
	return checkRolesWithin(ctx, tx, principal, roles)
}

// insertInvitesTx writes one invite for each address (lower case), each with the same roles, in one
// statement. The hash on an invite itself is of a token nobody has: its links are in invite_link_tokens.
// memberID is who the invite signs in as, for the one address of an existing member.
func (s *Service) insertInvitesTx(ctx context.Context, tx pgx.Tx, principal Principal, memberID string, emails []string, ceiling string, roleIDs []string) (map[string]createdLink, error) {
	hashes := make([][]byte, len(emails))
	for index := range emails {
		var err error
		if _, hashes[index], err = newToken(); err != nil {
			return nil, err
		}
	}
	var member *string
	if memberID != "" {
		member = &memberID
	}
	rows, err := tx.Query(ctx, `WITH made AS (
			INSERT INTO pairing_links(workspace_id,agent_id,email,kind,role_ceiling,token_hash,created_by_agent_id,expires_at)
			SELECT $1::uuid,$2::uuid,u.email,'invite',$3,u.hash,$4::uuid,$5::timestamptz FROM unnest($6::text[],$7::bytea[]) AS u(email,hash)
			RETURNING id,email,created_at
		), given AS (
			INSERT INTO invite_roles(workspace_id,link_id,role_id) SELECT $1::uuid,made.id,role FROM made CROSS JOIN unnest($8::uuid[]) AS role
		)
		SELECT id::text,email,created_at FROM made`,
		principal.Workspace.ID, member, ceiling, principal.Agent.ID, s.now().Add(lifetimeOf(memberID)), emails, hashes, roleIDs)
	if err != nil {
		return nil, fmt.Errorf("create invites: %w", err)
	}
	defer rows.Close()
	links := make(map[string]createdLink, len(emails))
	for rows.Next() {
		var email string
		var link createdLink
		if err := rows.Scan(&link.ID, &email, &link.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan invite: %w", err)
		}
		links[email] = link
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("create invites: %w", err)
	}
	return links, nil
}

// addFirstLinksTx makes the first link of each new invite and returns the tokens in the order of linkIDs.
func (s *Service) addFirstLinksTx(ctx context.Context, tx pgx.Tx, workspaceID string, linkIDs []string, lifetime time.Duration) ([]string, error) {
	tokens, hashes := make([]string, len(linkIDs)), make([][]byte, len(linkIDs))
	for index := range linkIDs {
		var err error
		if tokens[index], hashes[index], err = newToken(); err != nil {
			return nil, err
		}
	}
	now := s.now()
	if _, err := tx.Exec(ctx, `INSERT INTO invite_link_tokens(workspace_id,link_id,token_hash,created_at,expires_at)
		SELECT $1::uuid,u.link,u.hash,$2::timestamptz,$3::timestamptz FROM unnest($4::uuid[],$5::bytea[]) AS u(link,hash)`,
		workspaceID, now, now.Add(lifetime), linkIDs, hashes); err != nil {
		return nil, fmt.Errorf("add invite links: %w", err)
	}
	return tokens, nil
}

// addInviteLinkTx makes one more link of an invite and keeps its hash, returning both. Past
// maxLinksPerInvite the expired and then the oldest links go.
func (s *Service) addInviteLinkTx(ctx context.Context, tx pgx.Tx, workspaceID, linkID string, lifetime time.Duration) (string, []byte, error) {
	token, hash, err := newToken()
	if err != nil {
		return "", nil, err
	}
	now := s.now()
	if _, err := tx.Exec(ctx, `DELETE FROM invite_link_tokens WHERE workspace_id=$1 AND link_id=$2 AND token_hash IN (
		SELECT token_hash FROM invite_link_tokens WHERE workspace_id=$1 AND link_id=$2
		ORDER BY (expires_at>$3) DESC, created_at DESC OFFSET $4)`, workspaceID, linkID, now, maxLinksPerInvite-1); err != nil {
		return "", nil, fmt.Errorf("prune invite links: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO invite_link_tokens(workspace_id,link_id,token_hash,created_at,expires_at) VALUES($1,$2,$3,$4,$5)`,
		workspaceID, linkID, hash, now, now.Add(lifetime)); err != nil {
		return "", nil, fmt.Errorf("add invite link: %w", err)
	}
	return token, hash, nil
}

// queueInviteEmailsTx records one email of each invite to send; the sender makes its link. linkIDs and
// emails pair up.
func (s *Service) queueInviteEmailsTx(ctx context.Context, tx pgx.Tx, principal Principal, linkIDs, emails []string) error {
	if _, err := tx.Exec(ctx, `INSERT INTO invite_emails(workspace_id,link_id,email,next_attempt_at,created_by_agent_id,created_at)
		SELECT $1::uuid,u.link,u.email,$2::timestamptz,$3::uuid,$2::timestamptz FROM unnest($4::uuid[],$5::text[]) AS u(link,email)`,
		principal.Workspace.ID, s.now(), principal.Agent.ID, linkIDs, emails); err != nil {
		return fmt.Errorf("queue invite emails: %w", err)
	}
	return nil
}

// emailWindow counts the invite emails of the last day and when the oldest of them went.
type emailWindow struct {
	count  int
	oldest time.Time
}

func (w emailWindow) full(limit int, now time.Time) (time.Duration, bool) {
	if w.count < limit {
		return 0, false
	}
	return w.oldest.Add(inviteEmailWindow).Sub(now), true
}

// addressWindows counts, over every workspace of the server, the invite emails each address got in the last
// day. Only the numbers leave the transaction.
func (s *Service) addressWindows(ctx context.Context, emails []string) (map[string]emailWindow, error) {
	windows := map[string]emailWindow{}
	err := s.db.Privileged(ctx, database.PrivilegeInviteEmails, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT email, count(*), min(created_at) FROM invite_emails
			WHERE email=ANY($1) AND created_at>$2 GROUP BY email`, emails, s.now().Add(-inviteEmailWindow))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var address string
			var window emailWindow
			if err := rows.Scan(&address, &window.count, &window.oldest); err != nil {
				return err
			}
			windows[address] = window
		}
		return rows.Err()
	}, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("count invite emails: %w", err)
	}
	return windows, nil
}

func (s *Service) workspaceWindow(ctx context.Context, tx pgx.Tx, workspaceID string) (emailWindow, error) {
	var window emailWindow
	var oldest *time.Time
	if err := tx.QueryRow(ctx, `SELECT count(*), min(created_at) FROM invite_emails WHERE workspace_id=$1 AND created_at>$2`,
		workspaceID, s.now().Add(-inviteEmailWindow)).Scan(&window.count, &oldest); err != nil {
		return emailWindow{}, fmt.Errorf("count invite emails: %w", err)
	}
	if oldest != nil {
		window.oldest = *oldest
	}
	return window, nil
}

// uniqueAddresses drops the repeats of an address (or of a text that is none), whatever their case.
func uniqueAddresses(addresses []InviteAddress) []InviteAddress {
	seen := map[[2]string]bool{}
	unique := make([]InviteAddress, 0, len(addresses))
	for _, address := range addresses {
		key := [2]string{address.Email}
		if address.Email == "" {
			key[1] = strings.ToLower(address.Input)
		}
		if !seen[key] {
			seen[key] = true
			unique = append(unique, address)
		}
	}
	return unique
}

// CreateInvites invites every address that can be, with one set of roles, and says what happened to each.
// Seats go to the addresses in order. The roles are the same for all, so a caller who lacks a permission of
// them gets *domain.ExceedsYoursError and nothing is created.
func (s *Service) CreateInvites(ctx context.Context, principal Principal, request NewInvites) (InviteBatch, error) {
	delivery := request.Delivery
	if delivery == "" {
		delivery = DeliveryLink
		if request.CanEmail {
			delivery = DeliveryEmail
		}
	}
	if delivery == DeliveryEmail && !request.CanEmail {
		return InviteBatch{}, ErrEmailNotAvailable
	}
	workspaceID := principal.Workspace.ID
	addresses := uniqueAddresses(request.Addresses)
	var emails []string
	for _, address := range addresses {
		if address.Email != "" {
			emails = append(emails, address.Email)
		}
	}
	capped := s.planLimits && delivery == DeliveryEmail
	var addressCounts map[string]emailWindow
	if capped {
		// Read before the workspace's transaction, so no request holds two connections.
		var err error
		if addressCounts, err = s.addressWindows(ctx, emails); err != nil {
			return InviteBatch{}, err
		}
	}
	tx, err := s.db.BeginWorkspace(ctx, workspaceID)
	if err != nil {
		return InviteBatch{}, fmt.Errorf("begin invites: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	// One batch at a time in a workspace, so two presses of the same list invite nobody twice.
	var seats int
	if s.planLimits {
		seats, err = store.AgentSeatsLeft(ctx, tx, workspaceID, s.now(), true)
	} else {
		err = store.LockAgentSeats(ctx, tx, workspaceID)
	}
	if err != nil {
		return InviteBatch{}, err
	}
	ceiling, roleIDs, err := inviteRoles(ctx, tx, principal, request.RoleIDs, request.RoleNames)
	if err != nil {
		return InviteBatch{}, err
	}
	members, err := membersByEmail(ctx, tx, workspaceID, emails)
	if err != nil {
		return InviteBatch{}, err
	}
	waiting, err := s.queryInvites(ctx, tx, workspaceID, `AND p.email=ANY($2) AND p.used_at IS NULL AND p.revoked_at IS NULL AND p.expires_at>$3`, emails, s.now())
	if err != nil {
		return InviteBatch{}, err
	}
	var workspaceCount emailWindow
	if capped {
		if workspaceCount, err = s.workspaceWindow(ctx, tx, workspaceID); err != nil {
			return InviteBatch{}, err
		}
	}
	readRoles := len(principal.Missing([]string{PermTeamRead})) == 0
	batch := InviteBatch{Delivery: delivery, Items: make([]InviteOutcome, len(addresses))}
	// First say what happens to each address; the new invites are written together after.
	var made []int
	var invited []string
	for index, address := range addresses {
		item := InviteOutcome{Input: address.Input}
		if address.Email == "" {
			item.Outcome, item.Message = OutcomeInvalidEmail, "This is not an email address."
			batch.Items[index] = item
			continue
		}
		email := address.Email
		item.Email = &email
		member, isMember := members[email]
		invite := slices.IndexFunc(waiting, func(i domain.Invite) bool { return i.Email == email })
		switch {
		case isMember && member.deactivated:
			item.Outcome, item.Message = OutcomeDeactivated, "Their account is deactivated. Reactivate them instead of inviting them again."
		case isMember:
			item.Outcome, item.Message = OutcomeAlreadyMember, "Already in the workspace. Change their roles, or make them a sign-in link."
			item.Member = &InviteMember{ID: member.id}
			if readRoles {
				item.Member.RoleIDs = member.roleIDs
			}
		case invite >= 0:
			item.Outcome, item.Message = OutcomeAlreadyInvited, "Already invited. Resend their invite or copy a new link."
			item.Invite = &waiting[invite]
		case s.planLimits && seats == 0:
			item.Outcome, item.Message = OutcomeNoSeat, "No seat left on your plan. Revoke an invite, remove a member or upgrade."
		default:
			if capped {
				_, workspaceFull := workspaceCount.full(inviteEmailsPerWorkspacePerDay, s.now())
				_, addressFull := addressCounts[email].full(inviteEmailsPerAddressPerDay, s.now())
				if workspaceFull || addressFull {
					item.Outcome, item.Message = OutcomeEmailLimit, emailLimitMessage
					break
				}
				workspaceCount.count++
			}
			item.Outcome = OutcomeInvited
			made, invited = append(made, index), append(invited, email)
			seats--
		}
		batch.Items[index] = item
	}
	if len(made) > 0 {
		if err := s.writeBatchTx(ctx, tx, principal, &batch, made, invited, ceiling, roleIDs); err != nil {
			return InviteBatch{}, err
		}
	}
	if s.planLimits {
		left := max(seats, 0)
		batch.SeatsLeft = &left
	}
	if err := tx.Commit(ctx); err != nil {
		return InviteBatch{}, fmt.Errorf("commit invites: %w", err)
	}
	return batch, nil
}

// writeBatchTx makes the invites of the addresses invited (the items of batch at made), with a link or a
// waiting email for each, and fills those items.
func (s *Service) writeBatchTx(ctx context.Context, tx pgx.Tx, principal Principal, batch *InviteBatch, made []int, invited []string, ceiling string, roleIDs []string) error {
	workspaceID := principal.Workspace.ID
	links, err := s.insertInvitesTx(ctx, tx, principal, "", invited, ceiling, roleIDs)
	if err != nil {
		return err
	}
	ids := make([]string, len(invited))
	for index, email := range invited {
		ids[index] = links[email].ID
	}
	var tokens []string
	if batch.Delivery == DeliveryLink {
		if tokens, err = s.addFirstLinksTx(ctx, tx, workspaceID, ids, inviteLifetime); err != nil {
			return err
		}
	} else if err := s.queueInviteEmailsTx(ctx, tx, principal, ids, invited); err != nil {
		return err
	}
	if err := milestones.Record(ctx, tx, workspaceID, milestones.TeammateInvited, links[invited[0]].CreatedAt, map[string]any{"invite_id": ids[0]}); err != nil {
		return err
	}
	invites, err := s.queryInvites(ctx, tx, workspaceID, `AND p.id=ANY($2::uuid[])`, ids)
	if err != nil {
		return err
	}
	byID := make(map[string]*domain.Invite, len(invites))
	for index := range invites {
		byID[invites[index].ID] = &invites[index]
	}
	for position, index := range made {
		item := &batch.Items[index]
		if item.Invite = byID[ids[position]]; item.Invite == nil {
			return fmt.Errorf("load invite %s", ids[position])
		}
		if batch.Delivery == DeliveryLink {
			url := s.redeemURL(tokens[position], principal.Workspace.Slug)
			item.URL, item.Message = &url, "Invited. Send them their link yourself: it works once, for 7 days."
		} else {
			item.Message = "Invited. The email is on its way."
		}
	}
	return nil
}

type invitee struct {
	id          string
	deactivated bool
	roleIDs     []string
}

func membersByEmail(ctx context.Context, tx pgx.Tx, workspaceID string, emails []string) (map[string]invitee, error) {
	rows, err := tx.Query(ctx, `SELECT a.email, a.id::text, a.deactivated_at IS NOT NULL,
		ARRAY(SELECT ar.role_id::text FROM agent_roles ar JOIN roles r ON r.workspace_id=ar.workspace_id AND r.id=ar.role_id
			WHERE ar.workspace_id=a.workspace_id AND ar.agent_id=a.id AND r.deleted_at IS NULL ORDER BY ar.role_id)
		FROM agents a WHERE a.workspace_id=$1 AND a.email=ANY($2)`, workspaceID, emails)
	if err != nil {
		return nil, fmt.Errorf("find members: %w", err)
	}
	defer rows.Close()
	members := map[string]invitee{}
	for rows.Next() {
		var email string
		var member invitee
		if err := rows.Scan(&email, &member.id, &member.deactivated, &member.roleIDs); err != nil {
			return nil, fmt.Errorf("scan member: %w", err)
		}
		members[email] = member
	}
	return members, rows.Err()
}

// ResendInvite emails an invite again or makes another link of it (delivery "" picks email when canEmail),
// keeping the invite and every link it has, and starting its expiry again. The caller is checked as for a
// new invite of the same person with the same roles.
func (s *Service) ResendInvite(ctx context.Context, principal Principal, inviteID, delivery string, canEmail bool) (domain.Invite, string, error) {
	workspaceID := principal.Workspace.ID
	var email string
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT email FROM pairing_links WHERE workspace_id=$1 AND id::text=$2 AND kind='invite'`, workspaceID, inviteID).Scan(&email)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Invite{}, "", ErrInviteNotFound
	}
	if err != nil {
		return domain.Invite{}, "", fmt.Errorf("find invite: %w", err)
	}
	// An invite made by the single route may hold what no mail reaches.
	sendable := smtpmail.PlainAddress(email)
	if delivery == "" {
		delivery = DeliveryLink
		if canEmail && sendable {
			delivery = DeliveryEmail
		}
	}
	var addressCounts map[string]emailWindow
	if s.planLimits && delivery == DeliveryEmail && canEmail {
		if addressCounts, err = s.addressWindows(ctx, []string{email}); err != nil {
			return domain.Invite{}, "", err
		}
	}
	tx, err := s.db.BeginWorkspace(ctx, workspaceID)
	if err != nil {
		return domain.Invite{}, "", fmt.Errorf("begin resend: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	now := s.now()
	var linkedAgent *string
	var expires time.Time
	var used, revoked bool
	var hash []byte
	err = tx.QueryRow(ctx, `SELECT agent_id::text, expires_at, used_at IS NOT NULL, revoked_at IS NOT NULL, token_hash
		FROM pairing_links WHERE workspace_id=$1 AND id::text=$2 AND kind='invite' FOR UPDATE`, workspaceID, inviteID).
		Scan(&linkedAgent, &expires, &used, &revoked, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Invite{}, "", ErrInviteNotFound
	}
	if err != nil {
		return domain.Invite{}, "", fmt.Errorf("lock invite: %w", err)
	}
	if used {
		return domain.Invite{}, "", ErrInviteJoined
	}
	if revoked {
		return domain.Invite{}, "", ErrInviteRevoked
	}
	if err := requireActiveAgent(ctx, tx, workspaceID, nil, email); err != nil {
		return domain.Invite{}, "", err
	}
	var memberID string
	err = tx.QueryRow(ctx, `SELECT id::text FROM agents WHERE workspace_id=$1 AND email=$2`, workspaceID, email).Scan(&memberID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return domain.Invite{}, "", fmt.Errorf("find member: %w", err)
	}
	if memberID != "" {
		// An invite made for someone new signs in no one who joined since.
		if agentRef(linkedAgent) != memberID {
			return domain.Invite{}, "", domain.ErrAlreadyMember
		}
		if err := s.mayReinvite(ctx, tx, principal, memberID); err != nil {
			return domain.Invite{}, "", err
		}
	}
	var roleIDs []string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(array_agg(role_id::text),'{}') FROM invite_roles WHERE workspace_id=$1 AND link_id=$2`, workspaceID, inviteID).Scan(&roleIDs); err != nil {
		return domain.Invite{}, "", fmt.Errorf("invite roles: %w", err)
	}
	if _, _, err := inviteRoles(ctx, tx, principal, roleIDs, nil); err != nil {
		return domain.Invite{}, "", err
	}
	if s.planLimits {
		// A locked workspace changes nothing; an expired invite gave its seat up and takes one again.
		if _, err := store.AgentSeatsLeft(ctx, tx, workspaceID, now, true); err != nil {
			return domain.Invite{}, "", err
		}
		if !expires.After(now) {
			if err := store.CheckAgentSeat(ctx, tx, workspaceID, now, email, inviteID, s.plansOnSale); err != nil {
				return domain.Invite{}, "", err
			}
		}
	}
	if delivery == DeliveryEmail {
		if !canEmail {
			return domain.Invite{}, "", ErrEmailNotAvailable
		}
		if !sendable {
			return domain.Invite{}, "", ErrAddressNotSendable
		}
		var last *time.Time
		if err := tx.QueryRow(ctx, `SELECT max(created_at) FROM invite_emails WHERE workspace_id=$1 AND link_id=$2`, workspaceID, inviteID).Scan(&last); err != nil {
			return domain.Invite{}, "", fmt.Errorf("last invite email: %w", err)
		}
		if last != nil && last.Add(inviteResendWait).After(now) {
			return domain.Invite{}, "", &ResendTooSoonError{Wait: last.Add(inviteResendWait).Sub(now)}
		}
		if s.planLimits {
			window, err := s.workspaceWindow(ctx, tx, workspaceID)
			if err != nil {
				return domain.Invite{}, "", err
			}
			if wait, full := window.full(inviteEmailsPerWorkspacePerDay, now); full {
				return domain.Invite{}, "", &InviteEmailLimitError{Wait: wait}
			}
			if wait, full := addressCounts[email].full(inviteEmailsPerAddressPerDay, now); full {
				return domain.Invite{}, "", &InviteEmailLimitError{Wait: wait}
			}
		}
	}
	// An invite made before invite_link_tokens holds its link's hash itself. It moves there with its own
	// expiry, so starting the invite's expiry again never brings an old link back.
	moved, err := tx.Exec(ctx, `INSERT INTO invite_link_tokens(workspace_id,link_id,token_hash,expires_at)
		SELECT $1,$2,$3,$4 WHERE NOT EXISTS (SELECT 1 FROM invite_link_tokens WHERE workspace_id=$1 AND link_id=$2)
			AND NOT EXISTS (SELECT 1 FROM invite_emails WHERE workspace_id=$1 AND link_id=$2)`, workspaceID, inviteID, hash, expires)
	if err != nil {
		return domain.Invite{}, "", fmt.Errorf("keep the invite's link: %w", err)
	}
	if moved.RowsAffected() == 1 {
		_, unused, err := newToken()
		if err != nil {
			return domain.Invite{}, "", err
		}
		if _, err := tx.Exec(ctx, `UPDATE pairing_links SET token_hash=$3 WHERE workspace_id=$1 AND id=$2`, workspaceID, inviteID, unused); err != nil {
			return domain.Invite{}, "", fmt.Errorf("retire the invite's own hash: %w", err)
		}
	}
	lifetime := lifetimeOf(memberID)
	// Who sends it again answers for it from now: they were just checked as for a new invite.
	if _, err := tx.Exec(ctx, `UPDATE pairing_links SET expires_at=$3, created_by_agent_id=$4 WHERE workspace_id=$1 AND id=$2`, workspaceID, inviteID, now.Add(lifetime), principal.Agent.ID); err != nil {
		return domain.Invite{}, "", fmt.Errorf("renew invite: %w", err)
	}
	var link string
	if delivery == DeliveryLink {
		token, _, err := s.addInviteLinkTx(ctx, tx, workspaceID, inviteID, lifetime)
		if err != nil {
			return domain.Invite{}, "", err
		}
		link = s.redeemURL(token, principal.Workspace.Slug)
	} else {
		// A waiting email is replaced by this one, so the person gets one, not two.
		if _, err := tx.Exec(ctx, `UPDATE invite_emails SET status='cancelled' WHERE workspace_id=$1 AND link_id=$2 AND status='queued'`, workspaceID, inviteID); err != nil {
			return domain.Invite{}, "", fmt.Errorf("replace waiting invite email: %w", err)
		}
		if err := s.queueInviteEmailsTx(ctx, tx, principal, []string{inviteID}, []string{email}); err != nil {
			return domain.Invite{}, "", err
		}
	}
	invite, err := s.loadInvite(ctx, tx, workspaceID, inviteID)
	if err != nil {
		return domain.Invite{}, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Invite{}, "", fmt.Errorf("commit resend: %w", err)
	}
	return invite, link, nil
}

// InviteOverview is the workspace's invites, and what a new one can use.
type InviteOverview struct {
	Invites []domain.Invite
	// SeatsLeft is nil where no plan limits apply.
	SeatsLeft *int
}

func (s *Service) ListInvites(ctx context.Context, workspaceID string) ([]domain.Invite, error) {
	overview, err := s.InviteOverview(ctx, workspaceID)
	return overview.Invites, err
}

// InviteOverview lists the invites, newest first, with the seats left.
func (s *Service) InviteOverview(ctx context.Context, workspaceID string) (InviteOverview, error) {
	var overview InviteOverview
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var err error
		if overview.Invites, err = s.queryInvites(ctx, tx, workspaceID, ""); err != nil {
			return err
		}
		if s.planLimits {
			left, err := store.AgentSeatsLeft(ctx, tx, workspaceID, s.now(), false)
			if err != nil {
				return err
			}
			overview.SeatsLeft = &left
		}
		return nil
	})
	return overview, err
}

// queryInvites reads the invites of the workspace matching where (whose parameters start at $2), newest
// first, each with the state the server knows.
func (s *Service) queryInvites(ctx context.Context, tx pgx.Tx, workspaceID, where string, args ...any) ([]domain.Invite, error) {
	rows, err := tx.Query(ctx, `SELECT `+inviteColumns+`, p.opened_at, latest.status, latest.error_code, latest.created_at, sent.at
		FROM pairing_links p JOIN agents a ON a.id=p.created_by_agent_id AND a.workspace_id=p.workspace_id
		LEFT JOIN LATERAL (SELECT e.status, e.error_code, e.created_at FROM invite_emails e WHERE e.workspace_id=p.workspace_id AND e.link_id=p.id
			ORDER BY e.created_at DESC, e.id DESC LIMIT 1) latest ON true
		LEFT JOIN LATERAL (SELECT max(e.sent_at) AS at FROM invite_emails e WHERE e.workspace_id=p.workspace_id AND e.link_id=p.id) sent ON true
		WHERE p.workspace_id=$1 AND p.kind='invite' `+where+` ORDER BY p.created_at DESC, p.email`,
		append([]any{workspaceID}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("list invites: %w", err)
	}
	defer rows.Close()
	now := s.now()
	invites := make([]domain.Invite, 0)
	for rows.Next() {
		var invite domain.Invite
		var mailStatus, mailError *string
		var mailAt *time.Time
		if err := rows.Scan(&invite.ID, &invite.Email, &invite.Roles, &invite.CreatedByEmail, &invite.CreatedAt, &invite.ExpiresAt, &invite.UsedAt, &invite.RevokedAt,
			&invite.OpenedAt, &mailStatus, &mailError, &mailAt, &invite.SentAt); err != nil {
			return nil, fmt.Errorf("scan invite: %w", err)
		}
		invite.State = inviteState(invite, deref(mailStatus), mailAt, now)
		if invite.State == domain.InviteStateNotSent {
			invite.SendError = mailError
		}
		normalizeInvite(&invite)
		invites = append(invites, invite)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate invites: %w", err)
	}
	return invites, nil
}

// inviteState says what the server knows of an invite; mailStatus and mailAt are those of its latest email
// ("" for none). Joining is for good; an email sent after the person opened the page says what became of it.
func inviteState(invite domain.Invite, mailStatus string, mailAt *time.Time, now time.Time) string {
	switch {
	case invite.UsedAt != nil:
		return domain.InviteStateJoined
	case invite.RevokedAt != nil:
		return domain.InviteStateRevoked
	case !invite.ExpiresAt.After(now):
		return domain.InviteStateExpired
	case invite.OpenedAt != nil && (mailStatus == "" || mailStatus == "cancelled" || !mailAt.After(*invite.OpenedAt)):
		return domain.InviteStateOpened
	case mailStatus == "queued" || mailStatus == "sending":
		return domain.InviteStateSending
	case mailStatus == "sent":
		return domain.InviteStateSent
	case mailStatus == "failed":
		return domain.InviteStateNotSent
	}
	return domain.InviteStateLinkMade
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (s *Service) loadInvite(ctx context.Context, tx pgx.Tx, workspaceID, linkID string) (domain.Invite, error) {
	invites, err := s.queryInvites(ctx, tx, workspaceID, `AND p.id=$2`, linkID)
	if err != nil {
		return domain.Invite{}, err
	}
	if len(invites) != 1 {
		return domain.Invite{}, fmt.Errorf("load invite %s", linkID)
	}
	return invites[0], nil
}

// inviteColumns reads an invite (pairing_links p, its creator a) with the roles it gives.
const inviteColumns = `p.id::text,p.email,COALESCE((SELECT json_agg(json_build_object('id',r.id,'name',r.name,'system',r.system)
		ORDER BY CASE r.system WHEN 'admin' THEN 0 WHEN 'agent' THEN 1 ELSE 2 END, lower(r.name), r.id)
	FROM invite_roles i JOIN roles r ON r.workspace_id=i.workspace_id AND r.id=i.role_id
	WHERE i.workspace_id=p.workspace_id AND i.link_id=p.id),'[]'::json),a.email,p.created_at,p.expires_at,p.used_at,p.revoked_at`

// checkRolesWithin refuses roles holding a permission the principal lacks; it returns the legacy role
// ceiling to record (admin when the Admin role is among them) and the role ids.
func checkRolesWithin(ctx context.Context, tx pgx.Tx, principal Principal, roles []domain.RoleRef) (string, []string, error) {
	ceiling := "agent"
	ids := make([]string, len(roles))
	var wanted []string
	for index, role := range roles {
		ids[index] = role.ID
		if role.IsAdmin() {
			ceiling = "admin"
			wanted = append(wanted, AllPermissions()...)
			continue
		}
		var permissions []string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(permissions,'{}') FROM roles WHERE workspace_id=$1 AND id=$2`, principal.Workspace.ID, role.ID).Scan(&permissions); err != nil {
			return "", nil, fmt.Errorf("role permissions: %w", err)
		}
		wanted = append(wanted, permissions...)
	}
	if missing := principal.Missing(wanted); len(missing) > 0 {
		return "", nil, &domain.ExceedsYoursError{Missing: missing}
	}
	return ceiling, ids, nil
}

func normalizeInvite(invite *domain.Invite) {
	invite.CreatedAt = domain.UTC(invite.CreatedAt)
	invite.ExpiresAt = domain.UTC(invite.ExpiresAt)
	invite.UsedAt = domain.UTCOptional(invite.UsedAt)
	invite.RevokedAt = domain.UTCOptional(invite.RevokedAt)
	invite.SentAt = domain.UTCOptional(invite.SentAt)
	invite.OpenedAt = domain.UTCOptional(invite.OpenedAt)
}

// RevokeInvite ends an invite: every link of it stops working and a waiting email is not sent. An invite
// the person joined with is ErrInviteJoined: deactivating them ends their access.
func (s *Service) RevokeInvite(ctx context.Context, workspaceID, inviteID string) (bool, error) {
	var found bool
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var used bool
		err := tx.QueryRow(ctx, `SELECT used_at IS NOT NULL FROM pairing_links WHERE id=$1 AND workspace_id=$2 AND kind='invite' FOR UPDATE`, inviteID, workspaceID).Scan(&used)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if used {
			return ErrInviteJoined
		}
		found = true
		if _, err := tx.Exec(ctx, `UPDATE pairing_links SET revoked_at=COALESCE(revoked_at,$3) WHERE id=$1 AND workspace_id=$2`, inviteID, workspaceID, s.now()); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE invite_emails SET status='cancelled' WHERE workspace_id=$1 AND link_id=$2 AND status='queued'`, workspaceID, inviteID)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("revoke invite: %w", err)
	}
	return found, nil
}
