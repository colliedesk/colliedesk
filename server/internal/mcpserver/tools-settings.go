package mcpserver

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

type restMember struct {
	ID            string        `json:"id"`
	Email         string        `json:"email"`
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
	MailThroughMailbox      bool   `json:"mail_through_mailbox"`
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

// mySettingsSet changes each personal setting it is given, one REST call each, and answers the stored values.
func mySettingsSet(c *call, arguments map[string]any) (any, error) {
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
	_, displayName := arguments["display_name"]
	if _, publicName := arguments["public_name"]; displayName || publicName {
		out, err := myDisplayNameSet(c, arguments)
		if err != nil {
			return nil, err
		}
		maps.Copy(answer, out.(map[string]any))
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
		return nil, &toolError{"Nothing to change. Give timezone, display_name, public_name, sla_alert_email, mention_email, results_email or trial_emails."}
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

// myDisplayNameSet sends display_name and public_name, each only when given, in one call; it answers
// the names given.
func myDisplayNameSet(c *call, arguments map[string]any) (any, error) {
	body, answer := map[string]any{}, map[string]any{}
	for _, key := range []string{"display_name", "public_name"} {
		if value, given := arguments[key]; given {
			body[key] = value
		}
	}
	var agent restAgent
	if err := c.send(http.MethodPatch, "/api/v1/agents/me/display-name", body, &agent); err != nil {
		return nil, err
	}
	if _, given := body["display_name"]; given {
		answer["your_display_name"] = agent.DisplayName
	}
	if _, given := body["public_name"]; given {
		answer["your_public_name"] = agent.PublicName
	}
	return answer, nil
}

// memberByEmailOrID finds a team member of this workspace, deactivated ones included, by id, email
// or display name. A display name two members share is refused with their emails, so a call never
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
		if member.DisplayName != "" && strings.EqualFold(member.DisplayName, value) {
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
	return map[string]any{"id": member.ID, "email": member.Email, "display_name": member.DisplayName,
		"roles": roleNames(member.Roles), "active": member.DeactivatedAt == nil, "public_name": member.PublicName}
}

func teamMemberUpdate(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		Member      string  `json:"member"`
		DisplayName *string `json:"display_name"`
		Active      *bool   `json:"active"`
		ReassignTo  string  `json:"reassign_to"`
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
	publicName, withPublicName := arguments["public_name"]
	if args.DisplayName == nil && args.Active == nil && !withPublicName {
		if withRoles {
			return memberRolesSet(c, arguments)
		}
		return nil, &toolError{"Nothing to change. Give display_name, public_name, active, roles, add_roles or remove_roles."}
	}
	member, err := c.memberByEmailOrID(args.Member)
	if err != nil {
		return nil, err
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
	body := map[string]any{}
	if args.DisplayName != nil {
		body["display_name"] = *args.DisplayName
	}
	if withPublicName {
		body["public_name"] = publicName
	}
	if args.Active != nil {
		body["active"] = *args.Active
	}
	if args.ReassignTo != "" {
		target, err := c.memberByEmailOrID(args.ReassignTo)
		if err != nil {
			return nil, err
		}
		body["reassign_to"] = target.ID
	}
	c.notFound = "No team member " + args.Member + " in this workspace. List them with colliedesk_agents_list."
	var updated restMember
	if err := c.send(http.MethodPatch, "/api/v1/agents/"+url.PathEscape(member.ID), body, &updated); err != nil {
		return nil, err
	}
	return map[string]any{"member": memberView(updated)}, nil
}

func inviteView(invite restInvite) map[string]any {
	state := "pending"
	switch {
	case invite.UsedAt != nil:
		state = "accepted"
	case invite.RevokedAt != nil:
		state = "revoked"
	case !invite.ExpiresAt.After(time.Now()):
		state = "expired"
	}
	return map[string]any{"id": invite.ID, "email": invite.Email, "roles": roleNames(invite.Roles), "state": state,
		"invited_by": invite.CreatedByEmail, "created_at": utc(invite.CreatedAt), "expires_at": utc(invite.ExpiresAt)}
}

func invitesList(c *call, _ map[string]any) (any, error) {
	var page struct {
		Items []restInvite `json:"items"`
	}
	if err := c.get("/api/v1/auth/invites", nil, &page); err != nil {
		return nil, err
	}
	invites := make([]map[string]any, len(page.Items))
	for index, invite := range page.Items {
		invites[index] = inviteView(invite)
	}
	return map[string]any{"invites": invites}, nil
}

func inviteCreate(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		Email string   `json:"email"`
		Roles []string `json:"roles"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"email": strings.TrimSpace(args.Email)}
	if len(args.Roles) > 0 {
		body["roles"] = args.Roles
	}
	var created struct {
		Invite restInvite `json:"invite"`
		URL    string     `json:"url"`
	}
	if err := c.send(http.MethodPost, "/api/v1/auth/invites", body, &created); err != nil {
		return nil, err
	}
	return map[string]any{"invite": inviteView(created.Invite), "url": created.URL,
		"next": "The url is a one-time sign-in link for " + created.Invite.Email + " only, shown this once: give it to them privately, never in a conversation, note or reply. " +
			"Revoke the invite with colliedesk_invite_revoke if it went to the wrong person."}, nil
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
		"mail_through_mailbox": settings.MailThroughMailbox, "answers_before_forwarding": settings.AnswersBeforeForwarding}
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
