package mcpserver

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

type restMember struct {
	ID            string        `json:"id"`
	Email         string        `json:"email"`
	FirstName     string        `json:"first_name"`
	LastName      string        `json:"last_name"`
	DisplayName   string        `json:"display_name"`
	Roles         []restRoleRef `json:"roles"`
	DeactivatedAt *time.Time    `json:"deactivated_at"`
	PublicName    *string       `json:"public_name"`
}

type restInvite struct {
	ID             string        `json:"id"`
	Email          string        `json:"email"`
	Roles          []restRoleRef `json:"roles"`
	CreatedByEmail string        `json:"created_by_email"`
	CreatedAt      time.Time     `json:"created_at"`
	ExpiresAt      time.Time     `json:"expires_at"`
	UsedAt         *time.Time    `json:"used_at"`
	RevokedAt      *time.Time    `json:"revoked_at"`
	State          string        `json:"state"`
	SentAt         *time.Time    `json:"sent_at"`
	OpenedAt       *time.Time    `json:"opened_at"`
	SendError      *string       `json:"send_error"`
}

type restSession struct {
	ID          string          `json:"id"`
	AgentEmail  string          `json:"agent_email"`
	AgentName   string          `json:"agent_name"`
	Label       string          `json:"label"`
	Token       *restTokenGrant `json:"token"`
	Permissions []string        `json:"permissions"`
	Current     bool            `json:"current"`
	LastSeenAt  time.Time       `json:"last_seen_at"`
	ExpiresAt   time.Time       `json:"expires_at"`
	RevokedAt   *time.Time      `json:"revoked_at"`
	App         *struct {
		UserAgent         string    `json:"user_agent"`
		ConnectedAt       time.Time `json:"connected_at"`
		NeedsReconnecting bool      `json:"needs_reconnecting"`
	} `json:"app"`
}

type restEmailSettings struct {
	Channel *struct {
		ChannelID        string     `json:"channel_id"`
		SupportAddress   string     `json:"support_address"`
		SenderName       string     `json:"sender_name"`
		SecretSet        bool       `json:"secret_set"`
		Domain           string     `json:"domain"`
		DomainVerifiedAt *time.Time `json:"domain_verified_at"`
		DNSRecordName    string     `json:"dns_record_name"`
		DNSRecordValue   string     `json:"dns_record_value"`
	} `json:"channel"`
	InboundURL string `json:"inbound_url"`
	SMTP       struct {
		Configured bool `json:"configured"`
	} `json:"smtp"`
	SendingFrom   *string `json:"sending_from"`
	HostedAddress *string `json:"hosted_address"`
	KBAddress     *string `json:"kb_address"`
	// KBAddressDrops passes through as the REST answer has it.
	KBAddressDrops json.RawMessage `json:"kb_address_drops"`
	Gmail          struct {
		Available  bool `json:"available"`
		ReadsInbox bool `json:"reads_inbox"`
		Connection *struct {
			Address string  `json:"address"`
			Status  string  `json:"status"`
			Error   *string `json:"error"`
		} `json:"connection"`
		Inbox *struct {
			State   string  `json:"state"`
			ReadAt  *string `json:"read_at"`
			Message string  `json:"message"`
		} `json:"inbox"`
	} `json:"gmail"`
	Microsoft struct {
		Available         bool    `json:"available"`
		AdminConsentURL   *string `json:"admin_consent_url"`
		ServerCredentials bool    `json:"server_credentials_refused"`
		Connection        *struct {
			Address string  `json:"address"`
			Status  string  `json:"status"`
			Error   *string `json:"error"`
		} `json:"connection"`
	} `json:"microsoft"`
	MailThroughMailbox bool `json:"mail_through_mailbox"`
	ForwardingCheck    struct {
		Available bool    `json:"available"`
		SentAt    *string `json:"sent_at"`
		ArrivedAt *string `json:"arrived_at"`
	} `json:"forwarding_check"`
	AnswersBeforeForwarding string `json:"answers_before_forwarding"`
	MailSwitch              struct {
		Imported  bool `json:"imported"`
		Mailboxes []struct {
			ChannelID      string `json:"channel_id"`
			Name           string `json:"name"`
			SupportAddress string `json:"support_address"`
			OldHelpDesk    bool   `json:"old_help_desk"`
		} `json:"mailboxes"`
	} `json:"mail_switch"`
}

func workspaceSettingsGet(c *call, _ map[string]any) (any, error) {
	me, err := c.me()
	if err != nil {
		return nil, err
	}
	yours, isDefault := me.Workspace.Timezone, true
	if me.Agent.TimezoneOverride != nil {
		yours, isDefault = *me.Agent.TimezoneOverride, false
	}
	return map[string]any{"workspace": map[string]any{"name": me.Workspace.Name, "slug": me.Workspace.Slug, "timezone": me.Workspace.Timezone},
		"your_timezone": yours, "your_timezone_is_the_workspace_default": isDefault, "your_kb_list_columns": me.KBListColumns,
		"ratings": me.Satisfaction}, nil
}

func workspaceSettingsUpdate(c *call, arguments map[string]any) (any, error) {
	var workspace struct {
		Name     string `json:"name"`
		Slug     string `json:"slug"`
		Timezone string `json:"timezone"`
	}
	_, named := arguments["name"]
	_, timezone := arguments["timezone"]
	ratings, rated := arguments["ratings"]
	if !named && !timezone && !rated {
		return nil, &toolError{"Nothing to change. Give timezone (an IANA name such as Europe/Berlin), ratings (true or false), name, or several."}
	}
	if err := refusedValue(arguments); err != nil {
		return nil, err
	}
	out := map[string]any{}
	if named {
		if err := c.send(http.MethodPatch, "/api/v1/workspace/name", map[string]any{"name": arguments["name"]}, &workspace); err != nil {
			return nil, err
		}
		out["workspace"] = workspace
	}
	if timezone {
		if err := c.send(http.MethodPatch, "/api/v1/workspace/timezone", map[string]any{"timezone": arguments["timezone"]}, &workspace); err != nil {
			return nil, err
		}
		out["workspace"] = workspace
	}
	if rated {
		var settings domain.SatisfactionSettings
		if err := c.send(http.MethodPatch, "/api/v1/workspace/satisfaction", map[string]any{"enabled": ratings}, &settings); err != nil {
			return nil, err
		}
		out["ratings"] = settings
	}
	return out, nil
}

// refusedValue checks the names and the timezone of a call that takes several requests, by the API's own rules,
// before the first one: a value the API would refuse then leaves everything else in the call unsaved too.
func refusedValue(arguments map[string]any) error {
	for _, field := range []string{"first_name", "last_name", "display_name"} {
		if value, typed := arguments[field].(string); typed {
			if _, refusal := domain.PersonName(field, value); refusal != "" {
				return &toolError{refusal}
			}
		}
	}
	if value, typed := arguments["public_name"].(string); typed {
		if _, refusal := domain.PublicName(value); refusal != "" {
			return &toolError{refusal}
		}
	}
	if zone, typed := arguments["timezone"].(string); typed && !domain.ValidTimezone(zone) {
		return &toolError{"timezone must be a valid IANA name, such as Europe/Berlin."}
	}
	return nil
}

// mySettingsSet changes each personal setting it is given, one REST call each, and answers the stored values.
func mySettingsSet(c *call, arguments map[string]any) (any, error) {
	if err := refusedValue(arguments); err != nil {
		return nil, err
	}
	steps := []struct {
		key    string
		method string
		path   string
		field  string
	}{
		{"sla_alert_email", http.MethodPatch, "/api/v1/agents/me/sla-alerts", "email"},
		{"mention_email", http.MethodPatch, "/api/v1/agents/me/mention-email", "email"},
		{"results_email", http.MethodPatch, "/api/v1/agents/me/results-email", "weekly"},
		{"trial_emails", http.MethodPut, "/api/v1/agents/me/trial-emails", "subscribed"},
	}
	answer := map[string]any{}
	if _, given := arguments["timezone"]; given {
		out, err := myTimezoneSet(c, arguments)
		if err != nil {
			return nil, err
		}
		maps.Copy(answer, out.(map[string]any))
	}
	if names := pick(arguments, "first_name", "last_name", "display_name", "public_name", "ask_name"); len(names) > 0 {
		out, err := myNamesSet(c, names)
		if err != nil {
			return nil, err
		}
		maps.Copy(answer, out)
	}
	for _, step := range steps {
		value, given := arguments[step.key]
		if !given {
			continue
		}
		var out map[string]any
		if err := c.send(step.method, step.path, map[string]any{step.field: value}, &out); err != nil {
			return nil, err
		}
		answer[step.key] = out[step.field]
	}
	if len(answer) == 0 {
		return nil, &toolError{"Nothing to change. Give timezone, first_name, last_name, display_name, public_name, ask_name, sla_alert_email, mention_email, results_email or trial_emails."}
	}
	return answer, nil
}

func myTimezoneSet(c *call, arguments map[string]any) (any, error) {
	var agent struct {
		TimezoneOverride *string `json:"timezone_override"`
	}
	if err := c.send(http.MethodPatch, "/api/v1/agents/me/timezone", map[string]any{"timezone": arguments["timezone"]}, &agent); err != nil {
		return nil, err
	}
	return map[string]any{"your_timezone": agent.TimezoneOverride}, nil
}

// pick is the arguments given among keys.
func pick(arguments map[string]any, keys ...string) map[string]any {
	picked := map[string]any{}
	for _, key := range keys {
		if value, given := arguments[key]; given {
			picked[key] = value
		}
	}
	return picked
}

// myNamesSet sends the names given in one call and answers each as stored, with the display name whenever a
// first, last or display name was given: it may have started from the other two.
func myNamesSet(c *call, names map[string]any) (map[string]any, error) {
	var agent restAgent
	if err := c.send(http.MethodPatch, "/api/v1/agents/me/display-name", names, &agent); err != nil {
		return nil, err
	}
	answer := map[string]any{}
	if len(pick(names, "first_name", "last_name", "display_name")) > 0 {
		answer["your_first_name"], answer["your_last_name"], answer["your_display_name"] = agent.FirstName, agent.LastName, agent.DisplayName
	}
	if _, given := names["public_name"]; given {
		answer["your_public_name"] = agent.PublicName
	}
	if ask, given := names["ask_name"]; given {
		answer["ask_name"] = ask
	}
	return answer, nil
}

// memberByEmailOrID finds a team member of this workspace, deactivated ones included, by id, email,
// first name or display name. A name two members share is refused with their emails, so a call never
// acts on someone other than the person it named.
func (c *call) memberByEmailOrID(value string) (restMember, error) {
	var page struct {
		Items []restMember `json:"items"`
	}
	if err := c.get("/api/v1/agents", nil, &page); err != nil {
		return restMember{}, err
	}
	value = strings.TrimSpace(value)
	var named []restMember
	for _, member := range page.Items {
		if member.ID == value || strings.EqualFold(member.Email, value) {
			return member, nil
		}
		if value != "" && (strings.EqualFold(member.DisplayName, value) || strings.EqualFold(member.FirstName, value)) {
			named = append(named, member)
		}
	}
	switch len(named) {
	case 1:
		return named[0], nil
	case 0:
		return restMember{}, &toolError{"No team member " + value + " in this workspace. List them with colliedesk_agents_list."}
	}
	emails := make([]string, len(named))
	for index, member := range named {
		emails[index] = member.Email
	}
	return restMember{}, &toolError{"Several team members are named " + value + ": " + strings.Join(emails, ", ") + ". Give the email of the one you mean."}
}

// memberView is a team member as the tools show it: names, never only ids.
func memberView(member restMember) map[string]any {
	return map[string]any{"id": member.ID, "email": member.Email, "first_name": member.FirstName, "last_name": member.LastName, "display_name": member.DisplayName,
		"roles": roleNames(member.Roles), "active": member.DeactivatedAt == nil, "public_name": member.PublicName}
}

func teamMemberUpdate(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		Member     string `json:"member"`
		Active     *bool  `json:"active"`
		ReassignTo string `json:"reassign_to"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	withRoles := false
	for _, key := range []string{"roles", "add_roles", "remove_roles"} {
		if _, given := arguments[key]; given {
			withRoles = true
		}
	}
	if args.ReassignTo != "" && (args.Active == nil || *args.Active) {
		return nil, &toolError{"reassign_to goes with active: false: it names who takes over the conversations of a member you deactivate."}
	}
	body := pick(arguments, "first_name", "last_name", "display_name", "public_name", "active")
	if len(body) == 0 {
		if withRoles {
			return memberRolesSet(c, arguments)
		}
		return nil, &toolError{"Nothing to change. Give first_name, last_name, display_name, public_name, active, roles, add_roles or remove_roles."}
	}
	if err := refusedValue(arguments); err != nil {
		return nil, err
	}
	member, err := c.memberByEmailOrID(args.Member)
	if err != nil {
		return nil, err
	}
	if args.ReassignTo != "" {
		target, err := c.memberByEmailOrID(args.ReassignTo)
		if err != nil {
			return nil, err
		}
		if target.DeactivatedAt != nil || target.ID == member.ID {
			return nil, &toolError{"reassign_to must be another active member of this workspace. List them with colliedesk_agents_list."}
		}
		body["reassign_to"] = target.ID
	}
	if withRoles {
		// Roles first, by id: they are checked before anything is saved, so a refused role change
		// leaves the name and the active state as they were.
		roles := maps.Clone(arguments)
		roles["member"] = member.ID
		if _, err := memberRolesSet(c, roles); err != nil {
			return nil, err
		}
	}
	c.notFound = "No team member " + args.Member + " in this workspace. List them with colliedesk_agents_list."
	var updated restMember
	if err := c.send(http.MethodPatch, "/api/v1/agents/"+url.PathEscape(member.ID), body, &updated); err != nil {
		return nil, err
	}
	return map[string]any{"member": memberView(updated)}, nil
}

func inviteView(invite restInvite) map[string]any {
	view := map[string]any{"id": invite.ID, "email": invite.Email, "roles": roleNames(invite.Roles), "state": invite.State,
		"invited_by": invite.CreatedByEmail, "created_at": utc(invite.CreatedAt), "expires_at": utc(invite.ExpiresAt)}
	if invite.SentAt != nil {
		view["sent_at"] = utc(*invite.SentAt)
	}
	if invite.OpenedAt != nil {
		view["opened_at"] = utc(*invite.OpenedAt)
	}
	if invite.SendError != nil {
		view["send_error"] = *invite.SendError
	}
	return view
}

type restInvites struct {
	Items     []restInvite `json:"items"`
	CanEmail  bool         `json:"can_email"`
	SeatsLeft *int         `json:"seats_left"`
}

func invitesList(c *call, _ map[string]any) (any, error) {
	var page restInvites
	if err := c.get("/api/v1/auth/invites", nil, &page); err != nil {
		return nil, err
	}
	invites := make([]map[string]any, len(page.Items))
	for index, invite := range page.Items {
		invites[index] = inviteView(invite)
	}
	out := map[string]any{"invites": invites, "can_email": page.CanEmail}
	if page.SeatsLeft != nil {
		out["seats_left"] = *page.SeatsLeft
	}
	return out, nil
}

// How an agent goes on after an invite.
const (
	linksAreSecrets = "Each url is a one-time sign-in link for that person only, shown this once: give it to them privately, never in a conversation, note or reply. " +
		"Revoke the invite with colliedesk_invite_revoke if it went to the wrong person."
	emailsAreGoing = "Colliedesk is emailing each invited person their own link: there is nothing for you to send. colliedesk_invites_list shows whether each email went."
)

// inviteNext says what to do about an outcome with the tools; the server's message is for people.
var inviteNext = map[string]string{
	"already_invited": "Already invited. colliedesk_invite_resend emails it again or makes a new link.",
	"already_member":  "Already in the workspace. colliedesk_team_member_update changes their roles.",
	"deactivated":     "Their account is deactivated. colliedesk_team_member_update with active true brings it back.",
}

func inviteCreate(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		Emails   []string `json:"emails"`
		Email    string   `json:"email"`
		Roles    []string `json:"roles"`
		Delivery string   `json:"delivery"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	switch {
	case args.Email != "" && len(args.Emails) > 0:
		return nil, &toolError{"Send emails (several) or email (one), not both."}
	case args.Email == "" && len(args.Emails) == 0:
		return nil, &toolError{`Say who to invite: emails, a list of addresses such as ["ana@example.com"].`}
	}
	body := map[string]any{}
	if len(args.Roles) > 0 {
		body["roles"] = args.Roles
	}
	if args.Email != "" && args.Delivery == "link" {
		return inviteOneByLink(c, strings.TrimSpace(args.Email), body)
	}
	if args.Email != "" {
		args.Emails = []string{args.Email}
	}
	body["emails"] = args.Emails
	if args.Delivery != "" {
		body["delivery"] = args.Delivery
	}
	var batch struct {
		Delivery string `json:"delivery"`
		Items    []struct {
			Input   string      `json:"input"`
			Email   *string     `json:"email"`
			Outcome string      `json:"outcome"`
			Message string      `json:"message"`
			Invite  *restInvite `json:"invite"`
			URL     *string     `json:"url"`
		} `json:"items"`
		SeatsLeft *int `json:"seats_left"`
	}
	if err := c.send(http.MethodPost, "/api/v1/auth/invites/bulk", body, &batch); err != nil {
		return nil, err
	}
	people := make([]map[string]any, len(batch.Items))
	invited := 0
	for index, item := range batch.Items {
		person := map[string]any{"input": item.Input, "outcome": item.Outcome, "next": item.Message}
		if next, ok := inviteNext[item.Outcome]; ok {
			person["next"] = next
		}
		if item.Email != nil {
			person["email"] = *item.Email
		}
		if item.Invite != nil {
			person["invite"] = inviteView(*item.Invite)
		}
		if item.URL != nil {
			person["url"] = *item.URL
		}
		if item.Outcome == "invited" {
			invited++
		}
		people[index] = person
	}
	next := emailsAreGoing
	switch {
	case invited == 0:
		next = "Nobody new was invited: see next on each person."
	case batch.Delivery == "link":
		next = linksAreSecrets
	}
	out := map[string]any{"delivery": batch.Delivery, "people": people, "next": next}
	if batch.SeatsLeft != nil {
		out["seats_left"] = *batch.SeatsLeft
	}
	return out, nil
}

// inviteOneByLink invites one address and answers its link.
func inviteOneByLink(c *call, email string, body map[string]any) (any, error) {
	body["email"] = email
	var created struct {
		Invite restInvite `json:"invite"`
		URL    string     `json:"url"`
	}
	if err := c.send(http.MethodPost, "/api/v1/auth/invites", body, &created); err != nil {
		return nil, err
	}
	return map[string]any{"delivery": "link", "next": linksAreSecrets, "people": []map[string]any{{
		"input": email, "email": created.Invite.Email, "outcome": "invited", "url": created.URL, "invite": inviteView(created.Invite),
		"next": "Give them their link yourself."}}}, nil
}

func inviteResend(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		Invite   string `json:"invite"`
		Delivery string `json:"delivery"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	wanted := strings.TrimSpace(args.Invite)
	missing := "No invite " + wanted + " in this workspace. List them with colliedesk_invites_list."
	id := wanted
	if strings.Contains(wanted, "@") {
		var page restInvites
		if err := c.get("/api/v1/auth/invites", nil, &page); err != nil {
			return nil, err
		}
		// Newest first: the invite of this address that has not been used or revoked.
		found := slices.IndexFunc(page.Items, func(invite restInvite) bool {
			return strings.EqualFold(invite.Email, wanted) && invite.UsedAt == nil && invite.RevokedAt == nil
		})
		if found < 0 {
			if slices.ContainsFunc(page.Items, func(invite restInvite) bool { return strings.EqualFold(invite.Email, wanted) && invite.UsedAt != nil }) {
				return nil, &toolError{wanted + " already joined this workspace, so nothing was sent. Change their roles with colliedesk_team_member_update."}
			}
			return nil, &toolError{missing}
		}
		id = page.Items[found].ID
	}
	body := map[string]any{}
	if args.Delivery != "" {
		body["delivery"] = args.Delivery
	}
	var sent struct {
		Invite restInvite `json:"invite"`
		URL    *string    `json:"url"`
	}
	c.notFound = missing
	if err := c.send(http.MethodPost, "/api/v1/auth/invites/"+url.PathEscape(id)+"/resend", body, &sent); err != nil {
		return nil, err
	}
	out := map[string]any{"invite": inviteView(sent.Invite), "next": "Colliedesk is emailing " + sent.Invite.Email + " a new link: there is nothing for you to send."}
	if sent.URL != nil {
		out["url"], out["next"] = *sent.URL, linksAreSecrets
	}
	return out, nil
}

func inviteRevoke(c *call, arguments map[string]any) (any, error) {
	id, _ := arguments["invite_id"].(string)
	c.notFound = "No invite " + id + " in this workspace. List them with colliedesk_invites_list."
	if err := c.send(http.MethodDelete, "/api/v1/auth/invites/"+url.PathEscape(id), nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"revoked": true}, nil
}

func sessionsList(c *call, _ map[string]any) (any, error) {
	var page struct {
		Items []restSession `json:"items"`
	}
	if err := c.get("/api/v1/auth/sessions", nil, &page); err != nil {
		return nil, err
	}
	sessions := make([]map[string]any, len(page.Items))
	for index, session := range page.Items {
		state := "active"
		switch {
		case session.RevokedAt != nil:
			state = "revoked"
		case !session.ExpiresAt.After(time.Now()):
			state = "expired"
		}
		sessions[index] = map[string]any{"id": session.ID, "label": session.Label, "owner": session.AgentEmail, "owner_name": session.AgentName, "token": sessionToken(session.Token), "permissions": session.Permissions,
			"this_token": session.Current, "state": state, "last_seen_at": utc(session.LastSeenAt), "expires_at": utc(session.ExpiresAt)}
		if app := session.App; app != nil {
			sessions[index]["app"] = map[string]any{"user_agent": app.UserAgent, "connected_at": utc(app.ConnectedAt), "needs_reconnecting": app.NeedsReconnecting}
		}
	}
	return map[string]any{"sessions": sessions}, nil
}

// tokenStopped says why a token that follows a role does nothing (role_held false) and how to start it.
const tokenStopped = "Its person no longer holds every permission of this role, so the token can do nothing until they hold them again (giving them the role does it)."

// sessionToken is how an agent token got its permissions, by role name; nil for a person's sign-in.
func sessionToken(grant *restTokenGrant) map[string]any {
	if grant == nil {
		return nil
	}
	out := map[string]any{"kind": grant.Kind, "role": nil, "given": grant.Permissions}
	if grant.Role != nil {
		out["role"] = grant.Role.Name
		if grant.RoleHeld != nil && !*grant.RoleHeld {
			out["stopped"] = tokenStopped
		}
	}
	if grant.LegacyTier != nil {
		out["legacy_tier"] = *grant.LegacyTier
	}
	return out
}

func sessionRevoke(c *call, arguments map[string]any) (any, error) {
	id, _ := arguments["session_id"].(string)
	c.notFound = "No session " + id + " in this workspace. List them with colliedesk_sessions_list."
	if err := c.send(http.MethodDelete, "/api/v1/auth/sessions/"+url.PathEscape(id), nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"revoked": true}, nil
}

func webFormGet(c *call, _ map[string]any) (any, error) {
	var form json.RawMessage
	if err := c.get("/api/v1/channels/web-form", nil, &form); err != nil {
		return nil, err
	}
	return map[string]any{"web_form": form}, nil
}

func webFormUpdate(c *call, arguments map[string]any) (any, error) {
	var form json.RawMessage
	if err := c.send(http.MethodPut, "/api/v1/channels/web-form", arguments, &form); err != nil {
		return nil, err
	}
	return map[string]any{"web_form": form}, nil
}

// kbAddressDrops is the REST answer's kb_address_drops: null when it is null or absent.
func kbAddressDrops(drops json.RawMessage) json.RawMessage {
	if len(drops) == 0 {
		return json.RawMessage("null")
	}
	return drops
}

// emailChannelView keeps only what an agent needs; the REST answer has no secret, and this view has
// no room for one either.
func emailChannelView(settings restEmailSettings) map[string]any {
	view := map[string]any{"connected": settings.Channel != nil, "inbound_url": settings.InboundURL, "hosted_address": settings.HostedAddress,
		"kb_address": settings.KBAddress, "kb_address_drops": kbAddressDrops(settings.KBAddressDrops), "smtp_configured": settings.SMTP.Configured, "sending_from": settings.SendingFrom,
		"mail_through_mailbox": settings.MailThroughMailbox, "answers_before_forwarding": settings.AnswersBeforeForwarding,
		"forwarding_check": map[string]any{"available": settings.ForwardingCheck.Available, "sent_at": settings.ForwardingCheck.SentAt, "arrived_at": settings.ForwardingCheck.ArrivedAt}}
	mailboxes := make([]map[string]any, 0, len(settings.MailSwitch.Mailboxes))
	for _, mailbox := range settings.MailSwitch.Mailboxes {
		mailboxes = append(mailboxes, map[string]any{"channel_id": mailbox.ChannelID, "name": mailbox.Name, "support_address": mailbox.SupportAddress, "old_help_desk": mailbox.OldHelpDesk})
	}
	view["mail_switch"] = map[string]any{"imported": settings.MailSwitch.Imported, "mailboxes": mailboxes}
	gmail := map[string]any{"available": settings.Gmail.Available, "connected": false, "reads_inbox": settings.Gmail.ReadsInbox}
	if connection := settings.Gmail.Connection; connection != nil {
		gmail["connected"], gmail["address"], gmail["status"], gmail["error"] = true, connection.Address, connection.Status, connection.Error
		if inbox := settings.Gmail.Inbox; inbox != nil {
			gmail["inbox"] = map[string]any{"state": inbox.State, "read_at": inbox.ReadAt, "message": inbox.Message}
		}
	}
	view["gmail"] = gmail
	microsoft := map[string]any{"available": settings.Microsoft.Available, "connected": false, "admin_consent_url": settings.Microsoft.AdminConsentURL,
		"server_credentials_refused": settings.Microsoft.ServerCredentials}
	if connection := settings.Microsoft.Connection; connection != nil {
		microsoft["connected"], microsoft["address"], microsoft["status"], microsoft["error"] = true, connection.Address, connection.Status, connection.Error
	}
	view["microsoft"] = microsoft
	if channel := settings.Channel; channel != nil {
		view["channel_id"], view["support_address"], view["sender_name"] = channel.ChannelID, channel.SupportAddress, channel.SenderName
		view["inbound_secret_set"], view["domain"] = channel.SecretSet, channel.Domain
		view["domain_verified"], view["dns_record_name"], view["dns_record_value"] = channel.DomainVerifiedAt != nil, channel.DNSRecordName, channel.DNSRecordValue
	}
	return view
}

// emailChannelPath is the path of an email channel route: of the channel_id given, else of the default channel.
func emailChannelPath(c *call, arguments map[string]any, suffix string) string {
	id, _ := arguments["channel_id"].(string)
	if id == "" {
		return "/api/v1/channels/email" + suffix
	}
	c.notFound = "No email channel " + id + " in this workspace. List them with colliedesk_channels_list."
	return "/api/v1/channels/" + url.PathEscape(id) + "/email" + suffix
}

func emailChannelGet(c *call, arguments map[string]any) (any, error) {
	var settings restEmailSettings
	if err := c.get(emailChannelPath(c, arguments, ""), nil, &settings); err != nil {
		return nil, err
	}
	return map[string]any{"email_channel": emailChannelView(settings)}, nil
}

func emailChannelUpdate(c *call, arguments map[string]any) (any, error) {
	var settings restEmailSettings
	if err := c.send(http.MethodPut, "/api/v1/channels/email", arguments, &settings); err != nil {
		return nil, err
	}
	return map[string]any{"email_channel": emailChannelView(settings)}, nil
}

func emailDomainVerify(c *call, arguments map[string]any) (any, error) {
	c.notFound = "The email channel is not connected. Connect it first with colliedesk_email_channel_update."
	var settings restEmailSettings
	if err := c.send(http.MethodPost, emailChannelPath(c, arguments, "/domain-verification"), nil, &settings); err != nil {
		return nil, err
	}
	return map[string]any{"email_channel": emailChannelView(settings)}, nil
}

func emailTestMessageSend(c *call, arguments map[string]any) (any, error) {
	c.notFound = "The email channel is not connected. Connect it first with colliedesk_email_channel_update."
	var sent map[string]any
	if err := c.send(http.MethodPost, emailChannelPath(c, arguments, "/test-message"), nil, &sent); err != nil {
		return nil, err
	}
	return sent, nil
}

func emailForwardingCheckSend(c *call, arguments map[string]any) (any, error) {
	id, _ := arguments["channel_id"].(string)
	c.notFound = "No email channel " + id + " in this workspace. List them with colliedesk_channels_list."
	var sent map[string]any
	if err := c.send(http.MethodPost, "/api/v1/channels/"+url.PathEscape(id)+"/email/forwarding-check", nil, &sent); err != nil {
		return nil, err
	}
	return sent, nil
}

func emailForwardingConfirmationGet(c *call, arguments map[string]any) (any, error) {
	id, _ := arguments["channel_id"].(string)
	c.notFound = "No forwarding confirmation reached email channel " + id + " in the last 24 hours (or it is not an email channel of this workspace: list them with colliedesk_channels_list)."
	var confirmation map[string]any
	if err := c.get("/api/v1/channels/"+url.PathEscape(id)+"/email/forwarding-confirmation", nil, &confirmation); err != nil {
		return nil, err
	}
	return confirmation, nil
}

func billingGet(c *call, _ map[string]any) (any, error) {
	c.notFound = "This Colliedesk server has no billing (it is self-hosted), so there is no plan to show."
	var billing map[string]any
	if err := c.get("/api/v1/billing", nil, &billing); err != nil {
		return nil, err
	}
	delete(billing, "checkout_plans")
	return map[string]any{"billing": billing}, nil
}
