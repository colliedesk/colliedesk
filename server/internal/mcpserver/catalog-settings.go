package mcpserver

// The tools below read and change workspace settings: the workspace timezone, your own timezone and
// display name, the team, invites, sessions, the web form, the email channel and the plan. Invite
// links, tokens and the inbound secret are never in a list; an invite's link and a new inbound secret
// come back once, to the caller that made them.

const (
	memberProperty = `"member":{"type":"string","minLength":1,"maxLength":254,"description":"The team member's email, name or id (see colliedesk_agents_list)."}`

	inviteSchema = `{"type":"object","required":["id","email","roles","state"],"properties":{"id":{"type":"string"},"email":{"type":"string"},` +
		`"roles":{"type":"array","items":{"type":"string"},"description":"Names of the roles the person gets on joining."},` +
		`"state":{"type":"string","enum":["sending","sent","not_sent","link_made","opened","joined","expired","revoked"],` +
		`"description":"sending, sent (the mail relay took it; delivery is never known) or not_sent: the latest email; link_made: no email, someone passes the link on; opened: they opened their link; joined."},` +
		`"invited_by":{"type":"string"},"created_at":{"type":"string"},"expires_at":{"type":"string"},` +
		`"sent_at":{"type":"string"},"opened_at":{"type":"string"},"send_error":{"type":"string","description":"With not_sent: refused (the address), gave_up (the mail server) or inviter_changed (the inviter lost the role: resend)."}}}`

	sessionSchema = `{"type":"object","required":["id","label","owner","state"],"properties":{"id":{"type":"string"},"label":{"type":"string"},` +
		`"owner":{"type":"string","description":"Email of the team member it acts as"},"owner_name":{"type":"string"},` +
		`"token":{"type":["object","null"],"description":"null for a person's sign-in. kind role (follows the role named in role), custom (a list picked when it was made) legacy (made before roles) or oauth (an AI app connected with OAuth: label is the app, it has what its person holds); given is what it was given; stopped says why a role token does nothing now.",` +
		`"properties":{"kind":{"type":"string","enum":["role","custom","legacy","oauth"]},"role":{"type":["string","null"]},"given":{"type":"array","items":{"type":"string"}},"legacy_tier":{"type":"string"},"stopped":{"type":"string"}}},` +
		`"permissions":{"type":"array","items":{"type":"string"},"description":"What an agent token was given (resource:action); empty for a person's sign-in"},` +
		`"this_token":{"type":"boolean"},"state":{"type":"string","enum":["active","revoked","expired"]},"last_seen_at":{"type":"string"},"expires_at":{"type":"string"},` +
		`"app":{"type":"object","description":"Only for an AI app connected with OAuth (label is its name): the browser it was allowed from, when, and whether it must sign in again (disconnected or expired).",` +
		`"properties":{"user_agent":{"type":"string"},"connected_at":{"type":"string"},"needs_reconnecting":{"type":"boolean"}}}}}`

	// emailChannelInput names one email channel of several; without it a tool acts on the default one.
	emailChannelInput  = `{"type":"object","additionalProperties":false,"properties":{"channel_id":{"type":"string",` + uuid + `,"description":"One email channel of several, from colliedesk_channels_list. Leave out for the default one (is_default in colliedesk_channels_list)."}}}`
	emailChannelChoice = `A workspace may have several email channels: give channel_id for one of them, or leave it out for the default one (is_default).`

	memberSchema = `{"type":"object","required":["id","email","display_name","roles","active"],"properties":{"id":{"type":"string"},"email":{"type":"string"},"first_name":{"type":"string"},"last_name":{"type":"string"},"display_name":{"type":"string"},` +
		`"roles":{"type":"array","items":{"type":"string"},"description":"Names of the roles they hold."},"active":{"type":"boolean"},` + publicNameAnswer + `}}`

	webFormSchema = `{"type":"object","required":["enabled","allowed_origins","submit_path"],"properties":{"enabled":{"type":"boolean"},` +
		`"allowed_origins":{"type":"array","items":{"type":"string"}},"submit_path":{"type":"string"}}}`

	emailChannelSchema = `{"type":"object","required":["connected"],"properties":{"connected":{"type":"boolean"},"channel_id":{"type":"string"},"support_address":{"type":"string"},` +
		`"sender_name":{"type":"string","description":"The name customers see in the From line of every reply."},` +
		`"inbound_secret_set":{"type":"boolean","description":"The secret itself is never shown to an agent."},"inbound_url":{"type":"string"},"hosted_address":{"type":["string","null"]},` +
		`"kb_address":{"type":["string","null"],"description":"The workspace's knowledge base address: a member who may write articles forwards or BCCs a mail there and it becomes a draft article in the first collection. Only mail whose From domain the receiving server verified counts. Null where the server does not offer it."},` +
		`"kb_address_drops":{"type":["array","null"],"description":"Mail to kb_address dropped over an hourly cap (reason sender_hourly_cap or workspace_hourly_cap) in the last 7 days, newest first: sender {id,name}, limit, count, first_at, last_at.",` +
		`"items":{"type":"object"}},` +
		`"domain":{"type":"string"},"domain_verified":{"type":"boolean"},"dns_record_name":{"type":"string"},"dns_record_value":{"type":"string"},` +
		`"smtp_configured":{"type":"boolean"},"sending_from":{"type":["string","null"]},` +
		`"mail_through_mailbox":{"type":"boolean","description":"Whether customer mail has arrived through the support mailbox. Until it has, new customer mail may still arrive in the team's old help desk; a test message does not count, a forwarding check that came back does. On Colliedesk Cloud a person moves the mail by forwarding the support mailbox to hosted_address. A mailbox cannot forward to inbound_url, an HTTP address: a self-hosted server needs a forwarder that posts each mail to inbound_url with the channel's inbound secret (docs/self-host/email.md)."},` +
		`"forwarding_check":{"type":"object","required":["available","sent_at","arrived_at"],"description":"The latest colliedesk_email_forwarding_check_send: arrived_at is set once it (or a customer's email after it) came through the support mailbox, usually within a minute, which proves the forwarding. available false: this server cannot send one, or the support address has no mailbox to forward.",` +
		`"properties":{"available":{"type":"boolean"},"sent_at":{"type":["string","null"]},"arrived_at":{"type":["string","null"]}}},` +
		`"mail_switch":{"type":"object","required":["imported","mailboxes"],"description":"The workspace's support mailboxes whose customer mail does not arrive here yet, the same for every email channel; the inbox shows one line while mailboxes is not empty. A hosted forwarding address has no mailbox to move and is never listed.",` +
		`"properties":{"imported":{"type":"boolean","description":"Whether the workspace finished an import from another help desk (not undone)."},` +
		`"mailboxes":{"type":"array","items":{"type":"object","required":["channel_id","name","support_address","old_help_desk"],"properties":{"channel_id":{"type":"string"},"name":{"type":"string"},"support_address":{"type":"string"},` +
		`"old_help_desk":{"type":"boolean","description":"Whether new customer mail to this mailbox still arrives in the old help desk: the channel was added before the finished import. False for a mailbox added after it."}}}}}},` +
		`"answers_before_forwarding":{"type":"string","enum":["colliedesk","support_mailbox"],"description":"Where a customer's answer to a reply goes while mail_through_mailbox is false: colliedesk (it joins the conversation) or support_mailbox (this server cannot receive it; it reaches Colliedesk only once the mailbox forwards here)."},` +
		`"gmail":{"type":"object","description":"Gmail connected for sending: replies go out from address through Gmail. status failed means replies fail until a person reconnects (colliedesk_gmail_connect). inbox says whether new inbox mail also comes in by itself.",` +
		`"required":["available","connected","reads_inbox"],"properties":{"available":{"type":"boolean","description":"Whether this server can connect Gmail."},"connected":{"type":"boolean"},` +
		`"reads_inbox":{"type":"boolean","description":"Whether this server reads connected Gmail inboxes; then colliedesk_gmail_connect also asks Google to read email."},` +
		`"address":{"type":"string"},"status":{"type":"string","enum":["connected","failed"]},"error":{"type":["string","null"]},` +
		`"inbox":{"type":"object","description":"Only when connected. state reading: new inbox mail comes in without forwarding; not_granted or refused: connect Gmail again (colliedesk_gmail_connect) and allow reading; off: the server does not read inboxes. message says the next step.",` +
		`"required":["state","message"],"properties":{"state":{"type":"string","enum":["reading","not_granted","refused","off"]},"read_at":{"type":["string","null"]},"message":{"type":"string"}}}}},` +
		`"microsoft":{"type":"object","description":"Microsoft 365 connected for sending: replies go out from address through Microsoft. A channel has one mailbox connection, Gmail or Microsoft 365. status failed means replies fail until a person reconnects (colliedesk_microsoft_connect); server_credentials_refused means replies wait for the server's administrator and reconnecting does not help.",` +
		`"required":["available","connected"],"properties":{"available":{"type":"boolean","description":"Whether this server can connect Microsoft 365."},"connected":{"type":"boolean"},` +
		`"address":{"type":"string"},"status":{"type":"string","enum":["connected","failed"]},"error":{"type":["string","null"]},` +
		`"admin_consent_url":{"type":["string","null"],"description":"Where an organization's Microsoft 365 admin approves Colliedesk when a person's sign-in needs it; give it to a person, never open it."},` +
		`"server_credentials_refused":{"type":"boolean"}}}}}`
)

func workspaceSettingsGetSpec() Spec {
	return Spec{
		Name:  "colliedesk_workspace_settings_get",
		Title: "Show the workspace settings",
		Description: `Show the workspace's name, address (slug), timezone and ratings, and your own timezone and knowledge base list columns (the team member this token acts as). ` +
			`Times are stored in UTC; the timezone decides how they show and what "today" means.`,
		REST:  []string{"GET /api/v1/auth/me"},
		Input: noArguments,
		Output: `{"type":"object","required":["workspace","your_timezone"],"properties":{"workspace":{"type":"object","properties":{"name":{"type":"string"},"slug":{"type":"string"},"timezone":{"type":"string"}}},` +
			`"your_timezone":{"type":"string"},"your_timezone_is_the_workspace_default":{"type":"boolean"},"your_kb_list_columns":` + kbListColumnsSchema + `,"ratings":` + ratingsSchema + `}}`,
		run: workspaceSettingsGet,
	}
}

// ratingsSchema is the workspace's rating settings (#120) as the settings tools answer them.
const ratingsSchema = `{"type":"object","description":"blocked_reason says why nothing is sent."}`

func workspaceSettingsUpdateSpec() Spec {
	return Spec{
		Name:  "colliedesk_workspace_settings_update",
		Title: "Change the workspace name, timezone or ratings",
		Description: `Set the workspace name (2 to 60 characters, no line breaks): the team sees it in Colliedesk; customers see it as the help center title while the help center ` +
			`has no title of its own. Replies never carry it: each email channel sends with its own sender name (colliedesk_email_channel_update). On Colliedesk Cloud a name with a well-known brand in it is refused. ` +
			`Set the workspace timezone (an IANA name such as Europe/Berlin): how members without their own timezone see times. ` +
			`ratings turns the rating email after a resolve on or off. Give any of them. Safe to repeat.`,
		Idempotent: true,
		REST:       []string{"PATCH /api/v1/workspace/name", "PATCH /api/v1/workspace/timezone", "PATCH /api/v1/workspace/satisfaction"},
		Input: `{"type":"object","additionalProperties":false,"properties":{"name":{"type":"string","minLength":2,"maxLength":60,"description":"Spaces at the ends are removed."},` +
			`"timezone":{"type":"string","minLength":1,"maxLength":64},"ratings":{"type":"boolean"}}}`,
		Output: `{"type":"object","properties":{"workspace":{"type":"object","properties":{"name":{"type":"string"},"slug":{"type":"string"},"timezone":{"type":"string"}}},` +
			`"ratings":{"type":"object"}}}`,
		run: workspaceSettingsUpdate,
	}
}

func mySettingsSetSpec() Spec {
	return Spec{
		Name:  "colliedesk_my_settings_set",
		Title: "Change your own settings",
		Description: `Change settings of the team member this token acts as; give any of them in one call, the others stay. ` +
			`timezone: an IANA name, or null to follow the workspace timezone; it changes only how times are shown to them. ` +
			`first_name, last_name: the team sees the first name in the assignee list. display_name: the full name, shown instead of the email address in the team list and on notes; empty, it becomes first and last name together. An empty string clears a name (at most 80 characters, no line breaks). ` +
			`public_name: the name customers see on help center articles they wrote when the help center shows authors; null or empty uses display_name; never an email address. ` +
			`sla_alert_email: the reminder and overdue emails of response targets (colliedesk_response_targets_get shows my_alert_email). ` +
			`mention_email: the email about each note mentioning them (on at first; off, mentions still reach colliedesk_mentions_list). ` +
			`results_email: the weekly results email, Mondays at 8:00 in the workspace's timezone, only for people who hold results:share. ` +
			`trial_emails: the emails from Chinh about the trial (false stops all of them but the notice two days before the trial ends); works on a locked workspace too. ` +
			`Each answer is the stored value. It is safe to repeat.`,
		Idempotent: true,
		REST: []string{"PATCH /api/v1/agents/me/timezone", "PATCH /api/v1/agents/me/display-name", "PATCH /api/v1/agents/me/sla-alerts",
			"PATCH /api/v1/agents/me/mention-email", "PATCH /api/v1/agents/me/results-email", "PUT /api/v1/agents/me/trial-emails"},
		Input: `{"type":"object","additionalProperties":false,"properties":{"timezone":{"type":["string","null"],"maxLength":64,"description":"null follows the workspace timezone."},` +
			personNameProperties + `,` + publicNameProperty + `,"ask_name":{"type":"boolean","description":"false: the web app stops asking them for a name."},"sla_alert_email":{"type":"boolean"},"mention_email":{"type":"boolean"},"results_email":{"type":"boolean"},"trial_emails":{"type":"boolean"}}}`,
		Output: `{"type":"object","properties":{"your_timezone":{"type":["string","null"]},"your_first_name":{"type":"string"},"your_last_name":{"type":"string"},"your_display_name":{"type":"string","description":"Empty when cleared."},"your_public_name":{"type":["string","null"]},"ask_name":{"type":"boolean"},` +
			`"sla_alert_email":{"type":"boolean"},"mention_email":{"type":"boolean"},"results_email":{"type":"boolean"},"trial_emails":{"type":"boolean"}}}`,
		run: mySettingsSet,
	}
}

// personNameProperties are the three names a team member has: first, last and the full one.
const personNameProperties = `"first_name":{"type":"string","maxLength":80},"last_name":{"type":"string","maxLength":80},"display_name":{"type":"string","maxLength":80,"description":"Shown instead of the email address. Spaces at the ends are removed; an empty string clears it."}`

// publicNameProperty is the name customers see on the help center articles a member wrote.
const publicNameProperty = `"public_name":{"type":["string","null"],"maxLength":80,"description":"Shown to customers on articles they wrote when the help center shows authors. No @; null or an empty string uses display_name."}`

const publicNameAnswer = `"public_name":{"type":["string","null"],"description":"Null: customers see display_name on their articles."}`

func teamMemberUpdateSpec() Spec {
	return Spec{
		Name:  "colliedesk_team_member_update",
		Title: "Change a team member's name or access",
		Description: `Change a team member's first, last or display name (an empty string clears one) or public name (public_name, what customers see on their articles; null clears it), deactivate or reactivate them, or set which roles they hold; any of them in one call. ` +
			`Deactivating ends their sessions and tokens and moves their open and pending conversations to reassign_to, or leaves them unassigned; reactivating lets them sign in again ` +
			`with a new link and gives back the roles they held. The last active member holding the Admin role cannot be deactivated, and you cannot change someone who holds a permission you lack. ` +
			`Roles, by name: the whole list in roles, or add_roles and remove_roles to change only those. Everyone keeps at least one role. You may give or take only roles whose every permission ` +
			`you hold; the last active member with Admin keeps it. Agent tokens of the member that follow a role taken away stop at once, and start again when it is given back.`,
		REST: []string{"PATCH /api/v1/agents/{id}", "PUT /api/v1/agents/{id}/roles", "GET /api/v1/agents"},
		Input: `{"type":"object","additionalProperties":false,"required":["member"],"properties":{` + memberProperty + `,` + personNameProperties + `,` + publicNameProperty + `,` +
			`"active":{"type":"boolean"},` +
			`"reassign_to":{"type":"string","maxLength":254,"description":"With active false: the email, name or id of the member who takes over the open conversations."},` +
			`"roles":{"type":"array","minItems":1,"maxItems":50,"items":{"type":"string","minLength":1,"maxLength":60},"description":"The whole list of role names they should hold."},` +
			`"add_roles":{"type":"array","minItems":1,"maxItems":50,"items":{"type":"string","minLength":1,"maxLength":60},"description":"Role names to give, keeping the others."},` +
			`"remove_roles":{"type":"array","minItems":1,"maxItems":50,"items":{"type":"string","minLength":1,"maxLength":60},"description":"Role names to take away, keeping the others."}}}`,
		Output: `{"type":"object","required":["member"],"properties":{"member":` + memberSchema + `}}`,
		run:    teamMemberUpdate,
	}
}

func invitesListSpec() Spec {
	return Spec{
		Name:  "colliedesk_invites_list",
		Title: "List invites",
		Description: `List the workspace's invites, newest first, with their state: whether each email went, whether the person opened it or joined. ` +
			`Also whether this server can email invites and how many seats are left. The one-time link of an invite is never shown.`,
		REST:  []string{"GET /api/v1/auth/invites"},
		Input: noArguments,
		Output: `{"type":"object","required":["invites","can_email"],"properties":{"invites":{"type":"array","items":` + inviteSchema + `},` +
			`"can_email":{"type":"boolean"},"seats_left":{"type":"integer"}}}`,
		run: invitesList,
	}
}

const deliveryProperty = `"delivery":{"type":"string","enum":["email","link"],"description":"email: Colliedesk emails each person their link. link: you get the links to pass on. Leave out to email when this server can."}`

func inviteCreateSpec() Spec {
	return Spec{
		Name:  "colliedesk_invite_create",
		Title: "Invite team members",
		Description: `Invite up to 50 people by email in one call, with one set of roles by name (the Agent role when you give none). ` +
			`Colliedesk emails each their own link when it can, else the answer holds the links. ` +
			`Each address gets its own outcome: invited, already_invited, already_member, deactivated, invalid_email, no_seat or email_limit, with what to do next. ` +
			`You can only give roles whose every permission you hold. On the hosted cloud a pending invite takes a seat. ` +
			`A link is a credential, shown once: give it only to its person, privately.`,
		REST: []string{"POST /api/v1/auth/invites/bulk", "POST /api/v1/auth/invites"},
		Input: `{"type":"object","additionalProperties":false,"properties":{` +
			`"emails":{"type":"array","minItems":1,"maxItems":50,"items":{"type":"string","minLength":1,"maxLength":320},"description":"Addresses, each a@b or Name <a@b>."},` +
			`"email":{"type":"string","minLength":3,"maxLength":254,"description":"One address; use emails for several."},` +
			`"roles":{"type":"array","minItems":1,"maxItems":50,"items":{"type":"string","minLength":1,"maxLength":60},"description":"Role names (colliedesk_roles_list), any case. Leave out for Agent."},` +
			deliveryProperty + `}}`,
		Output: `{"type":"object","required":["delivery","people","next"],"properties":{"delivery":{"type":"string","enum":["email","link"]},` +
			`"people":{"type":"array","items":{"type":"object","required":["input","outcome","next"],"properties":{"input":{"type":"string"},"email":{"type":"string"},` +
			`"outcome":{"type":"string","enum":["invited","already_invited","already_member","deactivated","invalid_email","no_seat","email_limit"]},` +
			`"next":{"type":"string"},"url":{"type":"string"},"invite":` + inviteSchema + `}}},` +
			`"seats_left":{"type":"integer"},"next":{"type":"string"}}}`,
		run: inviteCreate,
	}
}

func inviteResendSpec() Spec {
	return Spec{
		Name:  "colliedesk_invite_resend",
		Title: "Send an invite again",
		Description: `Email a pending or expired invite again, or make a new link of it, when the person did not get it or their link expired. ` +
			`The invite stays one and earlier links work until one is used. At most one email a minute per invite.`,
		REST: []string{"POST /api/v1/auth/invites/{id}/resend", "GET /api/v1/auth/invites"},
		Input: `{"type":"object","additionalProperties":false,"required":["invite"],"properties":{` +
			`"invite":{"type":"string","minLength":3,"maxLength":254,"description":"The invited email, or the invite id from colliedesk_invites_list."},` + deliveryProperty + `}}`,
		Output: `{"type":"object","required":["invite","next"],"properties":{"invite":` + inviteSchema + `,"url":{"type":"string"},"next":{"type":"string"}}}`,
		run:    inviteResend,
	}
}

func inviteRevokeSpec() Spec {
	return Spec{
		Name:  "colliedesk_invite_revoke",
		Title: "Revoke an invite",
		Description: `Revoke a pending invite, so its links stop working and its seat is free. It cannot be undone: a new invite is needed. ` +
			`An invite the person joined with is refused (invite_joined): deactivate the member to end their access. ` + confirmFirst,
		REST:   []string{"DELETE /api/v1/auth/invites/{id}"},
		Input:  `{"type":"object","additionalProperties":false,"required":["invite_id"],"properties":{"invite_id":{"type":"string",` + uuid + `,"description":"From colliedesk_invites_list."}}}`,
		Output: `{"type":"object","required":["revoked"],"properties":{"revoked":{"type":"boolean"}}}`,
		run:    inviteRevoke,
	}
}

func sessionsListSpec() Spec {
	return Spec{
		Name:  "colliedesk_sessions_list",
		Title: "List sessions and agent tokens",
		Description: `List sign-ins and agent tokens, most recently used first: whose they are, how each token got its permissions (a role it follows, or a list picked when it was made), and whether they are active. ` +
			`With team:revoke you see the whole workspace; otherwise only those of the person this token acts as. No token value is ever shown.`,
		REST:   []string{"GET /api/v1/auth/sessions"},
		Input:  noArguments,
		Output: `{"type":"object","required":["sessions"],"properties":{"sessions":{"type":"array","items":` + sessionSchema + `}}}`,
		run:    sessionsList,
	}
}

func sessionRevokeSpec() Spec {
	return Spec{
		Name:  "colliedesk_session_revoke",
		Title: "Revoke a session or agent token",
		Description: `Sign out a session or revoke an agent token of the workspace, for example a lost laptop or a leaked token. It cannot be undone: the person signs in again, ` +
			`or makes a new token. Your own person's sessions and tokens need nothing more; another person's need team:revoke, and you cannot sign out someone who holds a permission you lack. ` +
			`To revoke the token you use now, call colliedesk_token_revoke. ` + confirmFirst,
		REST:   []string{"DELETE /api/v1/auth/sessions/{id}"},
		Input:  `{"type":"object","additionalProperties":false,"required":["session_id"],"properties":{"session_id":{"type":"string",` + uuid + `,"description":"From colliedesk_sessions_list."}}}`,
		Output: `{"type":"object","required":["revoked"],"properties":{"revoked":{"type":"boolean"}}}`,
		run:    sessionRevoke,
	}
}

func webFormGetSpec() Spec {
	return Spec{
		Name:        "colliedesk_web_form_get",
		Title:       "Show the web form settings",
		Description: `Show whether the website contact form is on, which website origins may post to it, and the path they post to.`,
		REST:        []string{"GET /api/v1/channels/web-form"},
		Input:       noArguments,
		Output:      `{"type":"object","required":["web_form"],"properties":{"web_form":` + webFormSchema + `}}`,
		run:         webFormGet,
	}
}

func webFormUpdateSpec() Spec {
	return Spec{
		Name:  "colliedesk_web_form_update",
		Title: "Change the web form settings",
		Description: `Turn the website contact form on or off and set the exact origins (such as https://example.com) whose pages may post to it. ` +
			`allowed_origins replaces the whole list. It is safe to repeat.`,
		Idempotent: true,
		REST:       []string{"PUT /api/v1/channels/web-form"},
		Input: `{"type":"object","additionalProperties":false,"required":["enabled","allowed_origins"],"properties":{"enabled":{"type":"boolean"},` +
			`"allowed_origins":{"type":"array","maxItems":20,"items":{"type":"string","maxLength":200}}}}`,
		Output: `{"type":"object","required":["web_form"],"properties":{"web_form":` + webFormSchema + `}}`,
		run:    webFormUpdate,
	}
}

func emailChannelGetSpec() Spec {
	return Spec{
		Name:  "colliedesk_email_channel_get",
		Title: "Show the email channel",
		Description: `Show an email channel: the support address, whether an inbound secret is set (never the secret), where to forward mail, ` +
			`the DNS record that verifies the sending domain, and the address replies are sent from. ` + emailChannelChoice,
		REST:   []string{"GET /api/v1/channels/email", "GET /api/v1/channels/{id}/email"},
		Input:  emailChannelInput,
		Output: `{"type":"object","required":["email_channel"],"properties":{"email_channel":` + emailChannelSchema + `}}`,
		run:    emailChannelGet,
	}
}

func emailChannelUpdateSpec() Spec {
	return Spec{
		Name:  "colliedesk_email_channel_update",
		Title: "Connect or change the email channel",
		Description: `Set the support address customers write to (a plain address such as support@example.com), the sender name customers see in the From line, or both. ` +
			`support_address connects the channel when it is not connected; a new domain needs verifying again (colliedesk_email_domain_verify). ` +
			`To rename the sender only, send sender_name alone: the address and its domain verification stay. A new channel starts with the workspace name as its sender name. ` +
			`On Colliedesk Cloud a name with a well-known brand in it is refused. It is safe to repeat.`,
		Idempotent: true,
		REST:       []string{"PUT /api/v1/channels/email"},
		Input: `{"type":"object","additionalProperties":false,"minProperties":1,"properties":{"support_address":{"type":"string","minLength":3,"maxLength":254,` +
			`"description":"Required to connect the channel; leave it out to keep the current address."},` +
			`"sender_name":{"type":"string","minLength":1,"maxLength":100,"description":"Spaces at the ends are removed; no line breaks or other control characters. Leave it out to keep the current name."}}}`,
		Output: `{"type":"object","required":["email_channel"],"properties":{"email_channel":` + emailChannelSchema + `}}`,
		run:    emailChannelUpdate,
	}
}

func emailTestMessageSendSpec() Spec {
	return Spec{
		Name:  "colliedesk_email_test_message_send",
		Title: "Send yourself a test email",
		Description: `Deliver one test email from your own agent's address to an email channel, the way a customer's mail arrives: it opens a conversation ` +
			`"Test message from Colliedesk" in the inbox. Answer it with colliedesk_reply_send to see the whole loop; the reply is emailed to your agent's address ` +
			`(allowed on a trial, because it reaches only you; a Cc to anyone else is refused). Five per workspace an hour. ` + emailChannelChoice,

		REST:   []string{"POST /api/v1/channels/email/test-message", "POST /api/v1/channels/{id}/email/test-message"},
		Input:  emailChannelInput,
		Output: `{"type":"object","required":["conversation_id","message_id","sent_to"],"properties":{"conversation_id":{"type":"string"},"message_id":{"type":"string"},"sent_to":{"type":"string"}}}`,
		run:    emailTestMessageSend,
	}
}

func emailForwardingCheckSendSpec() Spec {
	return Spec{
		Name:  "colliedesk_email_forwarding_check_send",
		Title: "Check that the support mailbox forwards",
		Description: `After the person turned on forwarding, email a short check to the channel's support address. If the mailbox forwards, it comes back by itself: ` +
			`read forwarding_check.arrived_at with colliedesk_email_channel_get about a minute later. Still null after two minutes: ask the person to look in that mailbox, also in spam, ` +
			`for "Colliedesk forwarding check". There: the mailbox does not forward yet. Not there: the support address is misspelled. It opens no conversation. Five per workspace an hour.`,
		REST:   []string{"POST /api/v1/channels/{id}/email/forwarding-check"},
		Input:  `{"type":"object","additionalProperties":false,"required":["channel_id"],"properties":{"channel_id":{"type":"string",` + uuid + `,"description":"The email channel: channel_id in colliedesk_email_channel_get (or colliedesk_channels_list)."}}}`,
		Output: `{"type":"object","required":["sent_to","sent_at"],"properties":{"sent_to":{"type":"string"},"sent_at":{"type":"string"}}}`,
		run:    emailForwardingCheckSend,
	}
}

func emailForwardingConfirmationGetSpec() Spec {
	return Spec{
		Name:  "colliedesk_email_forwarding_confirmation_get",
		Title: "Read Gmail's forwarding confirmation",
		Description: `When a Gmail or Google Workspace mailbox is set to forward to an email channel, Google emails a confirmation code and link to it. ` +
			`This reads the newest one that reached the channel in the last 24 hours: code, confirm_url, received_at and the conversation it opened. ` +
			`confirm_url is null unless the email passed the trusted sender check and the link is on Google's own host; give the code or link to the person who set up forwarding, never open it yourself. ` +
			`Not found when none arrived. It reads only.`,
		REST:  []string{"GET /api/v1/channels/{id}/email/forwarding-confirmation"},
		Input: `{"type":"object","additionalProperties":false,"required":["channel_id"],"properties":{"channel_id":{"type":"string",` + uuid + `,"description":"The email channel: channel_id in colliedesk_email_channel_get (or colliedesk_channels_list)."}}}`,
		Output: `{"type":"object","required":["code","confirm_url","received_at","conversation_id"],"properties":{"code":{"type":"string"},` +
			`"confirm_url":{"type":["string","null"]},"received_at":{"type":"string"},"conversation_id":{"type":"string"}}}`,
		run: emailForwardingConfirmationGet,
	}
}

func emailDomainVerifySpec() Spec {
	return Spec{
		Name:  "colliedesk_email_domain_verify",
		Title: "Verify the email domain",
		Description: `Check the DNS TXT record that proves the support address's domain is yours, so replies can be sent from it. Add the record shown by colliedesk_email_channel_get first; ` +
			`when it is not there yet the result says which record to add. A domain verified once is verified for every email channel on it. ` + emailChannelChoice + ` It is safe to repeat.`,
		Idempotent: true,
		REST:       []string{"POST /api/v1/channels/email/domain-verification", "POST /api/v1/channels/{id}/email/domain-verification"},
		Input:      emailChannelInput,
		Output:     `{"type":"object","required":["email_channel"],"properties":{"email_channel":` + emailChannelSchema + `}}`,
		run:        emailDomainVerify,
	}
}

func billingGetSpec() Spec {
	return Spec{
		Name:  "colliedesk_billing_get",
		Title: "Show the plan and billing status",
		Description: `Show the hosted cloud plan: trial end, whether the workspace is locked, the subscription status and period end, seats used and the limits. ` +
			`On a self-hosted server there is no plan. ` +
			`To buy a plan, open the billing portal or ask for a Freshdesk migration, use colliedesk_billing_action. migration_requested_at is when someone last asked for one (null when none did).`,
		REST:  []string{"GET /api/v1/billing"},
		Input: noArguments,
		Output: `{"type":"object","properties":{"billing":{"type":"object","properties":{"plan":{"type":"string"},"status":{"type":"string"},"locked":{"type":"boolean"},` +
			`"trial_ends_at":{"type":"string"},"current_period_end":{"type":["string","null"]},"cancel_at_period_end":{"type":"boolean"},"migration_requested_at":{"type":["string","null"]},"limits":{"type":"object"},"usage":{"type":"object"}}}},"required":["billing"]}`,
		run: billingGet,
	}
}
