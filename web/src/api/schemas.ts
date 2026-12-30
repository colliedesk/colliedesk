import { z } from 'zod';
import type { components, operations } from './generated';

export type Generated<Name extends keyof components['schemas']> = components['schemas'][Name];
export type JsonResponse<Operation extends keyof operations, Status extends keyof operations[Operation]['responses']> =
  operations[Operation]['responses'][Status] extends { content: { 'application/json': infer Body } } ? Body : never;

const nullableDate = z.string().datetime().nullable();
export const statusSchema = z.enum(['open', 'pending', 'resolved', 'closed', 'spam']);
// The statuses a status change sets: Spam is set and left with its own action (markSpam).
export type SettableStatus = Exclude<z.infer<typeof statusSchema>, 'spam'>;
export const prioritySchema = z.enum(['low', 'normal', 'high', 'urgent']);
// How a conversation started: the values known today, which the filters offer, and any other channel type the
// server's registry names (a chat type), which the inbox shows by its name instead of failing to load.
export const knownChannels = ['email', 'web_form', 'help_chat', 'help_center_request', 'zalo', 'imported', 'agent', 'problem_report', 'article_feedback'] as const;
export const channelSchema = z.string().regex(/^[a-z_]{1,40}$/);
export const conversationSortSchema = z.enum(['updated_desc', 'updated_asc', 'created_desc', 'created_asc', 'priority', 'waiting_longest', 'due']);

// A flag an older server does not send.
const flag = z.boolean().catch(false);

export const workspaceSchema = z.object({
  id: z.string().uuid(), slug: z.string(), name: z.string(), timezone: z.string(),
  // A sandbox workspace: replies look sent and reach nobody.
  sandbox: flag,
}) satisfies z.ZodType<Generated<'Workspace'>>;
export const renamedWorkspaceSchema = workspaceSchema.extend({ continue_url: z.string().url().optional() }) satisfies z.ZodType<Generated<'RenamedWorkspace'>>;
export const workspaceChoiceSchema = z.object({ slug: z.string(), name: z.string(), host: z.string().nullable(), roles: z.array(z.string()), sandbox: flag }) satisfies z.ZodType<Generated<'WorkspaceChoice'>>;
export const cloudWorkspaceChoicesSchema = z.object({ email: z.string(), workspaces: z.array(workspaceChoiceSchema), trial_available: z.boolean() }) satisfies z.ZodType<Generated<'CloudWorkspaceChoices'>>;
export const cloudWorkspacesSchema = z.object({ workspaces: z.array(workspaceChoiceSchema) }) satisfies z.ZodType<Generated<'CloudWorkspaces'>>;
export const serverFeatures = ['gmail', 'microsoft', 'autofix', 'ai_server', 'hosted_mail', 'cloud_sign_in', 'billing', 'signup', 'trial_emails'] as const;
export type ServerFeature = (typeof serverFeatures)[number];
// A feature a newer server adds is missing from an older one's answer: it reads as off.
const featureSchema = z.object({ enabled: z.boolean() }).catch({ enabled: false });
// Why a feature is not offered, never which setting; a server from before the switches reads as not set up.
const featureOffReason = z.enum(['not_set_up', 'switched_off']).nullable().default(null);
export const publicConfigSchema = z.object({
  version: z.string().optional(),
  cloud_sign_in: z.object({ enabled: z.boolean(), publishable_key: z.string().nullable() }),
  // switched_off: set up but switched off by the operator; a server from before the switches never is.
  billing: z.object({ enabled: z.boolean(), switched_off: z.boolean().default(false) }),
  signup: z.object({ enabled: z.boolean() }),
  limits: z.object({ outgoing_attachments_bytes: z.number().int(), outgoing_attachments_files: z.number().int() }),
  product_analytics: z.object({ enabled: z.boolean(), key: z.string().nullable(), host: z.string().nullable(), realm: z.enum(['cloud', 'self-hosted']).nullable() }),
  ai: z.object({ server_provider: z.boolean() }),
  // Autofix needs the server's GitHub App; a server from before Autofix reads as without it.
  autofix: z.object({ available: z.boolean(), missing_settings: z.array(z.string()), off_reason: featureOffReason })
    .default({ available: false, missing_settings: [], off_reason: 'not_set_up' }),
  // Which of the server's features run here (operator console → Features); a server from before the
  // switches reads as running none of them, and the fields above still say what it has.
  features: z.object(Object.fromEntries(serverFeatures.map((name) => [name, featureSchema])) as Record<ServerFeature, typeof featureSchema>)
    .default(Object.fromEntries(serverFeatures.map((name) => [name, { enabled: false }])) as Record<ServerFeature, { enabled: boolean }>),
  // A server from before workspace hosts runs everything on one origin.
  app_origin: z.string().default(''),
  workspace_hosts: z.boolean().default(false),
}) satisfies z.ZodType<Generated<'PublicConfig'>>;
export const checkoutPlanSchema = z.enum(['solo_monthly', 'solo_yearly', 'small_monthly', 'small_yearly', 'team_monthly', 'team_yearly', 'team25_monthly', 'team25_yearly', 'founding']);
export const planSchema = z.enum(['trial', 'solo', 'small', 'team', 'team25', 'founding', 'none']);
export const billingSchema = z.object({
  plan: planSchema, trial_ends_at: z.string().datetime(), locked: z.boolean(),
  status: z.enum(['none', 'incomplete', 'incomplete_expired', 'trialing', 'active', 'past_due', 'canceled', 'unpaid', 'paused', 'unknown']),
  current_period_end: nullableDate, cancel_at_period_end: z.boolean(), active_subscriptions: z.number().int(),
  complimentary: z.boolean(), complimentary_until: nullableDate, checkout_plans: z.array(checkoutPlanSchema),
  checkout_refusals: z.array(z.object({ plan: checkoutPlanSchema, reason: z.string() })),
  storage_upgrade_plan: z.enum(['solo', 'small', 'team', 'team25', 'founding']).nullable(),
  purchased_plan: checkoutPlanSchema.nullable(),
  migration_requested_at: nullableDate,
  limits: z.object({ agents: z.number().int(), replies_per_24h: z.number().int().nullable(), storage_bytes: z.number().int().nullable(), storage_warn_bytes: z.number().int().nullable() }),
  usage: z.object({ agents: z.number().int(), pending_invites: z.number().int(), replies_last_24h: z.number().int(), storage_bytes: z.number().int() }),
}) satisfies z.ZodType<Generated<'Billing'>>;
export const exportLinkSchema = z.object({ url: z.string().min(1), expires_in_seconds: z.number().int() }) satisfies z.ZodType<Generated<'ExportLink'>>;
// A trial offer link an operator sent, and what the signed-in person can do with it.
export const trialOfferSchema = z.object({
  id: z.string().uuid(), state: z.enum(['open', 'accepted', 'expired', 'revoked']), workspace_name: z.string(), expires_at: z.string().datetime(),
  accepted_at: z.string().datetime().nullable(), accepted_by: z.string().nullable(), revoked_at: z.string().datetime().nullable(),
  trial_ends_at: z.string().datetime(), plan: z.enum(['trial', 'solo', 'small', 'team', 'team25', 'founding', 'none']), extends_to: z.string().datetime(),
  can_accept: z.boolean(), refusal: z.enum(['accepted', 'expired', 'revoked', 'has_plan', 'not_admin']).nullable(), accept_by: z.array(z.string()),
}) satisfies z.ZodType<Generated<'TrialOffer'>>;
export type TrialOffer = z.infer<typeof trialOfferSchema>;
export const trialOfferAcceptedSchema = z.object({
  offer: trialOfferSchema, previous_trial_ends_at: z.string().datetime(), trial_ends_at: z.string().datetime(), extended: z.boolean(),
}) satisfies z.ZodType<Generated<'TrialOfferAccepted'>>;
export const migrationToolSchema = z.enum(['freshdesk', 'helpscout', 'zendesk', 'other']) satisfies z.ZodType<Generated<'MigrationTool'>>;
export type MigrationTool = z.infer<typeof migrationToolSchema>;
// An older server answers a Freshdesk request without the tool.
export const migrationRequestSchema = z.object({ tool: migrationToolSchema.catch('freshdesk'), tool_name: z.string().nullable().catch(null), freshdesk_address: z.string().nullable(), times: z.string(), requested_at: z.string().datetime() }) satisfies z.ZodType<Generated<'MigrationRequest'>>;
export const foundingSlotsSchema = z.object({ slots: z.number().int(), taken: z.number().int().nullable(), open: z.boolean() }) satisfies z.ZodType<Generated<'FoundingSlots'>>;
export const billingLinkSchema = z.object({ url: z.string().url() }) satisfies z.ZodType<JsonResponse<'createBillingPortal', 200>>;
export const roleRefSchema = z.object({ id: z.string().uuid(), name: z.string(), system: z.enum(['admin', 'agent']).nullable() }) satisfies z.ZodType<Generated<'RoleRef'>>;
export type RoleRef = z.infer<typeof roleRefSchema>;
// A server from before first and last names sends neither.
const personNames = { first_name: z.string().catch(''), last_name: z.string().catch('') };
export const agentSchema = z.object({
  id: z.string().uuid(), email: z.string(), ...personNames, display_name: z.string(),
  roles: z.array(roleRefSchema), timezone_override: z.string().nullable(), public_name: z.string().nullable(),
}) satisfies z.ZodType<Generated<'Agent'>>;
export const teamMemberSchema = z.object({
  id: z.string().uuid(), email: z.string(), ...personNames, display_name: z.string(),
  roles: z.array(roleRefSchema), manageable: z.boolean(), timezone_override: z.string().nullable(),
  deactivated_at: z.string().datetime().nullable(), last_active_at: z.string().datetime().nullable(), open_conversations: z.number().int(), public_name: z.string().nullable(),
}) satisfies z.ZodType<Generated<'TeamMember'>>;
const savedReplyPersonSchema = z.object({ agent_id: z.string().uuid().nullable(), name: z.string() }) satisfies z.ZodType<Generated<'SavedReplyPerson'>>;
const savedReplyChangeFields = {
  version: z.number().int(), kind: z.enum(['baseline', 'create', 'edit', 'delete', 'restore', 'undelete']), restored_from_version: z.number().int().nullable(),
  changed_by: savedReplyPersonSchema.nullable(), token: z.object({ id: z.string().uuid().nullable(), label: z.string() }).nullable(),
  agent_request_id: z.string().uuid().nullable(), created_at: z.string().datetime(),
};
export const savedReplyChangeSchema = z.object(savedReplyChangeFields) satisfies z.ZodType<Generated<'SavedReplyChange'>>;
// What a saved reply does on send (#117): read by the composer and Settings as the server names it.
const savedReplyActions = { actions: z.any() as z.ZodType<Generated<'SavedReplyActions'>> };
const savedReplyFields = {
  id: z.string().uuid(), title: z.string(), body: z.string(), ...savedReplyActions, created_by_agent_id: z.string().uuid().nullable(),
  created_at: z.string().datetime(), updated_at: z.string().datetime(), last_change: savedReplyChangeSchema.nullable(),
};
export const savedReplySchema = z.object(savedReplyFields) satisfies z.ZodType<Generated<'SavedReply'>>;
export const trashedSavedReplySchema = z.object({
  ...savedReplyFields, deleted_at: z.string().datetime(), deleted_by: savedReplyPersonSchema.nullable(), purges_at: z.string().datetime(),
}) satisfies z.ZodType<Generated<'TrashedSavedReply'>>;
export const savedReplyVersionSchema = z.object({ ...savedReplyChangeFields, title: z.string(), body: z.string(), ...savedReplyActions }) satisfies z.ZodType<Generated<'SavedReplyVersion'>>;
export const tagSchema = z.object({ id: z.string().uuid(), name: z.string(), color: z.string(), conversation_count: z.number().int().nonnegative().optional() }) satisfies z.ZodType<Generated<'Tag'>>;
export const contactIdentitySchema = z.object({
  channel_id: z.string().uuid(), kind: z.string(), value: z.string(), display_name: z.string().nullable(),
}) satisfies z.ZodType<Generated<'ContactIdentity'>>;
// A customer known only on a channel has no email: the whole response must still parse.
export const contactSchema = z.object({
  id: z.string().uuid(), name: z.string(), email: z.string().email().nullable(), organization: z.string().nullable(),
  merged_into_id: z.string().uuid().nullable(), created_at: z.string().datetime(), updated_at: z.string().datetime(),
  identities: z.array(contactIdentitySchema).optional(),
}) satisfies z.ZodType<Generated<'Contact'>>;
const stringList = z.array(z.string());
export const conversationOriginSchema = z.object({
  system: z.string(), external_id: z.string(), type: z.string().nullable(), source: z.string().nullable(),
  due_at: nullableDate, first_response_due_at: nullableDate, cc: stringList, forwarded_to: stringList, mailboxes: stringList.optional(),
  // Values of the source's ticket fields that fit no field here (#443).
  custom_fields: z.any(),
  // The group the ticket was in at the source (#442).
  group: z.any(),
}) satisfies z.ZodType<Generated<'ConversationOrigin'>>;
export const messageOriginSchema = z.object({
  system: z.string(), external_id: z.string(),
  kind: z.enum(['description', 'reply', 'incoming', 'automated_response', 'private_note', 'public_note', 'forward', 'forwarded_email', 'other']),
  from: z.string().nullable(), to: stringList, cc: stringList, bcc: stringList,
}) satisfies z.ZodType<Generated<'MessageOrigin'>>;
// A conversation's response targets (docs/user/response-targets.md): its clocks as the server counts them in
// business hours. null when targets are off, its channel is left out, or it was imported.
const slaClockSchema = z.object({
  state: z.enum(['running', 'paused', 'stopped', 'met']), due_at: z.string().datetime().nullable(), warn_at: z.string().datetime().nullable(),
  met_at: z.string().datetime().nullable(), breached_at: z.string().datetime().nullable(), due_soon: z.boolean(), overdue: z.boolean(),
  business_minutes_left: z.number().int().nullable(),
}) satisfies z.ZodType<Generated<'SLAClock'>>;
export const slaSchema = z.object({
  state: z.enum(['ok', 'due_soon', 'overdue', 'met', 'paused', 'stopped']), first_response: slaClockSchema.nullable(), resolution: slaClockSchema.nullable(),
  alerts: z.array(z.object({ clock: z.enum(['first_response', 'resolution']), threshold: z.enum(['reminder', 'overdue']), due_at: z.string().datetime(),
    status: z.enum(['sending', 'sent', 'rejected', 'nobody']), recipients: z.number().int(), at: z.string().datetime() })).optional(),
}) satisfies z.ZodType<Generated<'ConversationSLA'>>;
export type SLA = z.infer<typeof slaSchema>;
export type SLAClock = z.infer<typeof slaClockSchema>;
// A rating request (docs/user/satisfaction.md) and the customer's last answer, read as the contract types it: the
// first bundle carries no schema of its fields (the lines that show it load on their own), and a state or reason a
// newer server adds draws no line.
export const satisfactionSchema = z.any() as z.ZodType<Generated<'Satisfaction'> | null | undefined>;
const settableList = z.array(statusSchema.exclude(['spam'])).optional();
export type Satisfaction = Generated<'Satisfaction'>;
export type MessageList = z.infer<typeof messageListSchema>;
const ruleRuns = z.custom<Generated<'ArrivalRuleRun'>[]>((value) => Array.isArray(value)).optional().catch(undefined);
export const conversationSchema = z.object({
  id: z.string().uuid(), contact_id: z.string().uuid(), contact_name: z.string(),
  // An older server sends none.
  contact_organization: z.string().nullable().optional(), subject: z.string(),
  status: statusSchema, priority: prioritySchema, assignee_id: z.string().uuid().nullable(),
  tags: z.array(tagSchema),
  // The group it is in (#442), read as the contract types it: the parts that draw it load on their own.
  group: z.any() as z.ZodType<Generated<'ConversationGroup'> | null | undefined>, channel: channelSchema, origin: conversationOriginSchema.nullable(), created_at: z.string().datetime(), updated_at: z.string().datetime(),
  latest_reply_number: z.number().int().nonnegative(),
  number: z.number().int().positive().optional(), number_series: z.string().optional(), display_ref: z.string().optional(),
  // An older server sends none.
  sla: slaSchema.nullable().optional(),
  // Who set the status last when it was not a person on the team; an older server sends none.
  last_status_change: z.object({ to: statusSchema, at: z.string().datetime(), by: z.enum(['agent', 'token', 'customer', 'command', 'auto_close', 'import', 'auto_answer', 'auto_answer_silent', 'customer_feedback', 'rule']), name: z.string().optional() }).nullable().optional()
    // One a newer server tells of in a way this app does not know is left out, not a failed conversation.
    .catch(null),
  // The arrival rules that ran when the customer opened it (only on the conversation itself). Read only where the timeline
  // draws them, which skips what it does not know, so a newer server's action fails nothing here.
  arrival_rules: ruleRuns,
  // The rules after a wait that ran on it, each with its wait; read the same way.
  time_rules: ruleRuns,
  // The statuses that, set now, would tell the customer in its chat (only on the conversation itself).
  status_notices: settableList,
  // Whether a status the team sets now may tell its customer (any status); on every conversation, lists too.
  may_tell_customer: z.boolean().optional(),
  // The statuses that, set now, would ask the customer for a rating by email (only on the conversation itself), and
  // of status_notices the ones its chat would tell.
  rating_on: settableList,
  chat_notices: settableList,
  // The newest rating request and its answer; null when none was asked. An older server sends none.
  satisfaction: satisfactionSchema,
  channel_ref: z.object({ id: z.string(), type: z.string(), name: z.string(), enabled: z.boolean(), deleted: z.boolean(),
    // A server from before chat channels sends no type: its replies always left by email.
    replies_via: z.object({ id: z.string(), type: z.string().catch('email'), name: z.string(), enabled: z.boolean(),
      instead_of: z.object({ id: z.string(), name: z.string() }).nullable().optional() }).nullable() }).nullable().optional(),
  // What the customer wrote last, one line: lists only, and missing when the customer never wrote.
  latest_customer_message: z.object({ excerpt: z.string(), created_at: z.string().datetime() }).optional(),
  // The help center it came in through (a web form or help chat); null for one that came through none. An
  // older server sends none.
  help_center: z.object({ id: z.string().uuid(), name: z.string(), handle: z.string(), primary: z.boolean() }).nullable().default(null),
  // freshdesk while an import keeps it in sync and the team answers there (#98): only on the conversation itself.
  synced_from: z.enum(['freshdesk']).nullable().optional(),
  // Why the trial would refuse a reply now; null when it would not (only on the conversation itself).
  trial_reply_refusal: z.any() as z.ZodType<Generated<'TrialReplyRefusal'> | null | undefined>,
}) satisfies z.ZodType<Generated<'Conversation'>>;
export const deliveryStatusSchema = z.enum(['queued', 'sent', 'failed']);
export const messageDeliverySchema = z.object({
  status: deliveryStatusSchema, attempts: z.number().int().min(0), last_error: z.string().nullable(), sent_at: nullableDate, reason_code: z.string().nullable().optional(), retryable: z.boolean().optional(),
  // A reply in a sandbox: it looks sent and reached nobody.
  simulated: flag,
  // A help chat reply: into the open chat or by email, and why by email. Other conversations and an older server send none.
  // Read only where they are shown (presence-view), which knows every value and ignores others.
  via: z.custom<Generated<'MessageDelivery'>['via']>().optional(), via_reason: z.custom<Generated<'MessageDelivery'>['via_reason']>().optional(),
}) satisfies z.ZodType<Generated<'MessageDelivery'>>;
export const emailAuthenticationSchema = z.enum(['pass', 'fail', 'none']);
export const incomingEmailSchema = z.object({
  from: z.string(), authentication: emailAuthenticationSchema, via: z.enum(['platform', 'workspace', 'gmail', 'web_form', 'help_center']).optional(),
  cc: z.array(z.string()).optional(),
  // A confirmed help center request: when the visitor sent the form (the message is dated when they confirmed it).
  submitted_at: z.string().datetime().optional(),
  attachments: z.array(z.object({ filename: z.string(), content_type: z.string() })),
  original_attachment_id: z.string().uuid().nullable(),
}) satisfies z.ZodType<Generated<'IncomingEmail'>>;
export const attachmentSchema = z.object({
  id: z.string().uuid(), message_id: z.string().uuid(), filename: z.string(), content_type: z.string(),
  size: z.number().int().nonnegative(), sha256: z.string().regex(/^[0-9a-f]{64}$/), inline: z.boolean(), created_at: z.string().datetime(),
}) satisfies z.ZodType<Generated<'Attachment'>>;
export type TokenPermission = Generated<'TokenPermission'>;
const tokenPermissionSchema = z.string() as z.ZodType<TokenPermission>;
// What an agent token was given: it follows one role of its person, or holds a fixed list; legacy ones
// were made before roles.
export const tokenGrantSchema = z.object({
  kind: z.enum(['role', 'custom', 'legacy', 'oauth']), role: roleRefSchema.nullable(), role_held: z.boolean(),
  permissions: z.array(tokenPermissionSchema), legacy_tier: z.enum(['read', 'draft', 'send', 'admin', 'custom']).nullable(),
}) satisfies z.ZodType<Generated<'TokenGrant'>>;
export type TokenGrant = z.infer<typeof tokenGrantSchema>;
export const messageAgentTokenSchema = z.object({
  id: z.string().uuid(), label: z.string(), agent_name: z.string(),
}) satisfies z.ZodType<Generated<'MessageAgentToken'>>;
export const noteMentionSchema = z.object({
  agent_id: z.string().uuid(), name: z.string(), by_email: z.boolean(), read_at: z.string().datetime().nullable(),
}) satisfies z.ZodType<Generated<'NoteMention'>>;
export const messageSchema = z.object({
  id: z.string().uuid(), conversation_id: z.string().uuid(), author_agent_id: z.string().uuid().nullable(),
  author_name: z.string().nullable(), agent_token: messageAgentTokenSchema.nullable(), agent_request_id: z.string().uuid().nullable(),
  // An older server sends no draft id.
  ai_draft_id: z.string().uuid().nullable().catch(null),
  ai_draft_outcome: z.enum(['sent_unchanged', 'sent_edited', 'auto_sent']).nullable().catch(null),
  ai_draft_source: z.enum(['ai', 'written']).nullable().catch(null),
  drafted_by: messageAgentTokenSchema.nullable().catch(null),
  kind: z.enum(['incoming', 'outgoing', 'note']), body: z.string(),
  body_html: z.string().nullable(), origin: messageOriginSchema.nullable(),
  attachments: z.array(attachmentSchema), cc: z.array(z.string()), created_at: z.string().datetime(),
  delivery: messageDeliverySchema.nullable(), email: incomingEmailSchema.nullable(), reply_number: z.number().int().positive().nullable(),
  // A customer message moved in from another contact's conversation; an older server sends nothing.
  other_contact_id: z.string().uuid().nullable().optional(),
  intake_reply_kind: z.enum(['substantive', 'acknowledgement']).nullable().optional(),
  notice_kind: z.string().nullable().optional(),
  // What the channel knows beyond the envelope (a help chat hand-off's AI chat, a live chat line); read where it is shown.
  channel_meta: z.custom<Generated<'Message'>['channel_meta']>().optional(),
  // On a rating request (notice_kind satisfaction_survey): the request and the customer's answer.
  satisfaction: satisfactionSchema,
  // The teammates a note asks; an older server sends none.
  mentions: z.array(noteMentionSchema).optional(),
  // A reply AI sent by itself: the articles it cited and its check. An older server sends nothing.
  auto_answer: z.object({
    draft_id: z.string().uuid(), check: z.enum(['needed', 'not_needed']), verdict: z.enum(['right', 'wrong']).nullable(),
    checked_by_name: z.string().nullable(), checked_at: z.string().datetime().nullable(),
    articles: z.array(z.object({ id: z.string().uuid(), number: z.number().int(), title: z.string() })),
    // The customer's one-tap answer and how the answer was confirmed (helped, or 7 quiet days).
    feedback: z.enum(['helped', 'didnt']).nullable(), feedback_at: z.string().datetime().nullable(), feedback_changed_from: z.enum(['helped']).nullable(),
    feedback_unassigned: z.boolean(), resolution: z.enum(['helped', 'silent']).nullable(), resolved_at: z.string().datetime().nullable(),
  }).nullable().optional(),
}) satisfies z.ZodType<Generated<'Message'>>;
export const mentionSchema = z.object({
  id: z.string().uuid(), conversation_id: z.string().uuid(), message_id: z.string().uuid(), subject: z.string(), display_ref: z.string(),
  excerpt: z.string(), author_agent_id: z.string().uuid().nullable(), author_name: z.string().nullable(), agent_token: messageAgentTokenSchema.nullable(),
  created_at: z.string().datetime(), read_at: z.string().datetime().nullable(),
}) satisfies z.ZodType<Generated<'Mention'>>;
export const mentionListSchema = z.object({
  items: z.array(mentionSchema), unread: z.number().int(), email: z.boolean(), next_before: z.string().uuid().nullable(),
}) satisfies z.ZodType<Generated<'MentionList'>>;
export type Mention = z.infer<typeof mentionSchema>;
export type NoteMention = z.infer<typeof noteMentionSchema>;
export const markMentionsResultSchema = z.object({ changed: z.number().int(), unread: z.number().int() });
export const mentionEmailSchema = z.object({ email: z.boolean() });
export const emailDnsRecordSchema = z.object({
  record: z.string(), type: z.string(), name: z.string(), value: z.string(), priority: z.number().int().nullable(), status: z.string(),
}) satisfies z.ZodType<Generated<'EmailDNSRecord'>>;
export const emailChannelSchema = z.object({
  channel_id: z.string().uuid().optional(), support_address: z.string().email(), sender_name: z.string(), secret_set: z.boolean(), secret_rotated_at: nullableDate,
  domain: z.string(), domain_verified_at: nullableDate, dns_record_name: z.string(), dns_record_value: z.string(),
  dns_records: z.array(emailDnsRecordSchema), dns_records_expired_at: nullableDate, created_at: z.string().datetime(), updated_at: z.string().datetime(),
}) satisfies z.ZodType<Generated<'EmailChannel'>>;
export const mailboxConnectionSchema = z.object({
  provider: z.enum(['google', 'microsoft']), address: z.string().email(), status: z.enum(['connected', 'failed']),
  error_code: z.enum(['revoked', 'permission', 'mailbox_unavailable']).nullable(), error: z.string().nullable(),
  failed_at: nullableDate, connected_at: z.string().datetime(),
}) satisfies z.ZodType<Generated<'MailboxConnection'>>;
export const gmailInboxSchema = z.object({
  state: z.enum(['reading', 'not_granted', 'refused', 'off']), read_at: nullableDate, message: z.string(),
}) satisfies z.ZodType<Generated<'GmailInbox'>>;
export const gmailSettingsSchema = z.object({
  available: z.boolean(),
  // A server from before inbox reading sends neither: it reads nothing.
  reads_inbox: z.boolean().catch(false), inbox: gmailInboxSchema.nullable().catch(null),
  missing_settings: z.array(z.enum(['GOOGLE_OAUTH_CLIENT_ID', 'GOOGLE_OAUTH_CLIENT_SECRET', 'MAILBOX_TOKEN_KEYS'])),
  off_reason: featureOffReason,
  redirect_uri: z.string().url(), connection: mailboxConnectionSchema.nullable(), address_matches: z.boolean().optional(),
}) satisfies z.ZodType<Generated<'GmailSettings'>>;
export const microsoftSettingsSchema = z.object({
  available: z.boolean(),
  missing_settings: z.array(z.enum(['MICROSOFT_OAUTH_CLIENT_ID', 'MICROSOFT_OAUTH_CLIENT_SECRET', 'MAILBOX_TOKEN_KEYS'])),
  off_reason: featureOffReason,
  redirect_uri: z.string().url(), admin_consent_redirect_uri: z.string().url(), admin_consent_url: z.string().url().nullable(),
  large_attachment_bytes: z.number().int().nonnegative(), server_credentials_refused: z.boolean(),
  connection: mailboxConnectionSchema.nullable(), address_matches: z.boolean().optional(),
}) satisfies z.ZodType<Generated<'MicrosoftSettings'>>;
export const consentLinkSchema = z.object({ url: z.string().url() }) satisfies z.ZodType<JsonResponse<'connectGmail', 200>>;
// How many live channels each type has: the inbox says which mailbox a reply leaves from once there are two.
// The whole list and its schemas load with Settings, not with the inbox.
// The sidebar lists the channels from the same answer, by name, so it reads only what it shows of each.
export const channelCountsSchema = z.object({ types: z.array(z.object({ type: z.string(), count: z.number(), default_channel_id: z.string().nullish() })),
  // last_inbound_at and the reason tell a channel that has a problem from one still being set up (features/settings/channel-problem.ts).
  items: z.array(z.object({ id: z.string(), type: z.string(), name: z.string(), status: z.object({ state: z.string(), reason_code: z.string().nullish() }), last_inbound_at: z.string().nullish() })).catch([]) });
// A row of mail to the knowledge base address dropped over an hourly cap: one sender, reason and hour.
const kbAddressDropSchema = z.object({
  reason: z.enum(['sender_hourly_cap', 'workspace_hourly_cap']),
  sender: z.object({ id: z.string().uuid(), name: z.string() }).nullable(),
  limit: z.number().int().positive(), count: z.number().int().positive(),
  first_at: z.string().datetime(), last_at: z.string().datetime(),
}) satisfies z.ZodType<Generated<'KBAddressDrop'>>;
const mailboxToMoveSchema = z.object({ channel_id: z.string().uuid(), name: z.string(), support_address: z.string(), old_help_desk: z.boolean() });
export const emailChannelSettingsSchema = z.object({
  channel: emailChannelSchema.nullable(), inbound_url: z.string().url(), gmail: gmailSettingsSchema, microsoft: microsoftSettingsSchema,
  from_policy: z.enum(['verified', 'any']), sending_from: z.string().nullable(), hosted_address: z.string().nullable(),
  // An older server has no knowledge base address: nothing is shown.
  kb_address: z.string().nullable().catch(null),
  // An older server sends no list: nothing is shown. A row this app cannot read (a newer reason) is left out alone.
  kb_address_drops: z.array(z.unknown()).nullable().transform((items) => items && items.flatMap((item) => {
    const parsed = kbAddressDropSchema.safeParse(item);
    return parsed.success ? [parsed.data] : [];
  })).catch(null),
  domain_verification: z.enum(['txt', 'provider']),
  sending_pause: z.object({ paused_at: z.string().datetime(), reason: z.string() }).nullable(),
  smtp: z.object({ configured: z.boolean(), host: z.string(), port: z.number().int(), starttls: z.boolean(), authenticated: z.boolean() }),
  // An older server says nothing of forwarding: the inbox then says nothing of the old help desk.
  mail_through_mailbox: z.boolean().catch(true),
  // An older server cannot check: no button.
  forwarding_check: z.object({ available: z.boolean(), sent_at: z.string().datetime().nullable(), arrived_at: z.string().datetime().nullable() })
    .catch({ available: false, sent_at: null, arrived_at: null }),
  answers_before_forwarding: z.enum(['colliedesk', 'support_mailbox']).catch('colliedesk'),
  // A malformed mailbox is dropped alone, so the line still names the others.
  mail_switch: z.object({
    imported: z.boolean(),
    mailboxes: z.array(z.unknown()).transform((items) => items.flatMap((item) => {
      const parsed = mailboxToMoveSchema.safeParse(item);
      return parsed.success ? [parsed.data] : [];
    })),
  }).catch({ imported: false, mailboxes: [] }),
}) satisfies z.ZodType<Generated<'EmailChannelSettings'>>;
export const webFormSettingsSchema = z.object({
  channel_id: z.string().uuid().optional(), enabled: z.boolean(), allowed_origins: z.array(z.string()), submit_path: z.string(), legacy_slug: z.boolean().optional(),
  // The form's page may show articles while a visitor writes (the Embed code).
  request_suggestions: z.boolean(),
}) satisfies z.ZodType<Generated<'WebFormSettings'>>;
export const testMessageResultSchema = z.object({ conversation_id: z.string(), message_id: z.string(), sent_to: z.string() }) satisfies z.ZodType<JsonResponse<'sendEmailTestMessage', 201>>;
export const inboundSecretSchema = z.object({ inbound_secret: z.string().min(1), inbound_url: z.string().url() }) satisfies z.ZodType<JsonResponse<'rotateEmailInboundSecret', 200>>;
export const connectedAppSchema = z.object({
  client_id: z.string(), user_agent: z.string(), connected_at: z.string().datetime(), needs_reconnecting: z.boolean(),
}) satisfies z.ZodType<Generated<'ConnectedApp'>>;
export const sessionSchema = z.object({
  id: z.string().uuid(), agent_id: z.string().uuid(), agent_email: z.string(), agent_name: z.string(), label: z.string(),
  token: tokenGrantSchema.nullable(), role: roleRefSchema.nullable(), permissions: z.array(z.string()), current: z.boolean(),
  created_at: z.string().datetime(), last_seen_at: z.string().datetime(), expires_at: z.string().datetime(), revoked_at: nullableDate,
  // An older server sends no app: every row of it is a person's session or an API token.
  app: connectedAppSchema.nullable().default(null),
}) satisfies z.ZodType<Generated<'Session'>>;
// The AI app a consent page shows, and the redirect it may be sent back to.
export const oauthClientSchema = z.object({
  client_id: z.string(), name: z.string(), redirect_uri: z.string(), host: z.string(), client_host: z.string().default(''), verified: z.boolean(),
}) satisfies z.ZodType<Generated<'OAuthClient'>>;
export type OAuthClient = z.infer<typeof oauthClientSchema>;
export const oauthAllowedSchema = z.object({ redirect_to: z.string() }) satisfies z.ZodType<JsonResponse<'allowOAuthClient', 200>>;
export const errorSchema = z.object({ error: z.object({ code: z.string(), message: z.string() }) }) satisfies z.ZodType<Generated<'Error'>>;
// What an invite link is, read without using it (GET /api/v1/auth/invite-preview).
export const invitePreviewSchema = z.object({
  state: z.enum(['pending', 'expired', 'revoked', 'used']), workspace_name: z.string(), invited_by: z.string().nullable(), email: z.string(),
  roles: z.array(z.string()), expires_at: z.string().datetime(),
}) satisfies z.ZodType<Generated<'InvitePreview'>>;
export type InvitePreview = z.infer<typeof invitePreviewSchema>;
export const redeemedSchema = z.object({ token: z.string().optional(), agent: agentSchema, workspace: workspaceSchema, continue_url: z.string().url().optional() }) satisfies z.ZodType<Generated<'Redeemed'>>;
export const onboardingGoalSchema = z.enum(['leave_helpdesk', 'shared_inbox', 'lower_cost', 'ai_agents', 'other']) satisfies z.ZodType<Generated<'OnboardingGoal'>>;
const setupStepKeys = ['email', 'import', 'ai_drafts', 'reply_targets', 'agent', 'invite', 'saved_replies', 'tags', 'first_reply'] as const;
export type SetupStepKey = (typeof setupStepKeys)[number];
const presetTargetSchema = z.object({ first_response_minutes: z.number().int().nullable().optional(), resolution_minutes: z.number().int().nullable().optional() });
const replyTargetPresetKeySchema = z.enum(['within_the_hour', 'same_day', 'next_business_day']);
// A step a newer server adds is left out, and a state or status it adds reads as not done, so a tab still running an
// earlier web app keeps its setup guide through a deploy.
const setupStepSchema = z.object({ key: z.enum(setupStepKeys), name: z.string(), state: z.string(), detail: z.string().nullable(),
  status: z.enum(['not_started', 'running', 'done', 'needs_attention', 'dismissed']).catch('not_started'), progress: z.object({ done: z.number(), total: z.number() }).nullable().catch(null) });
export type SetupStep = z.infer<typeof setupStepSchema>;
export const onboardingAnswersSchema = z.object({
  agent_count: z.number().int().nullable(), current_tool: z.enum(['freshdesk', 'helpscout', 'zendesk', 'email_only', 'other']).nullable(),
  tickets_per_month: z.enum(['under_100', '100_500', '500_2000', 'over_2000']).nullable(), renewal_month: z.string().nullable(),
  pain: z.enum(['cost', 'slow_replies', 'too_complex', 'missing_features', 'switching_effort', 'other']).nullable(), answered_at: z.string().nullable(),
}) satisfies z.ZodType<Generated<'OnboardingAnswers'>>;
export type OnboardingAnswers = z.infer<typeof onboardingAnswersSchema>;
type SetupProgressRead = Omit<Generated<'SetupProgress'>, 'steps'> & { steps: (Omit<Generated<'SetupStep'>, 'state'> & { state: string })[] };
export const setupProgressSchema = z.object({
  steps: z.array(z.unknown()).transform((items) => items.flatMap((item) => {
    const parsed = setupStepSchema.safeParse(item);
    return parsed.success ? [parsed.data] : [];
  })),
  // The plan's steps in order (#242), the answers said back, the answers, and the latest Move my data for me.
  plan: z.array(z.unknown()).transform((items) => items.flatMap((item) => (setupStepKeys.includes(item as SetupStepKey) ? [item as SetupStepKey] : []))),
  summary: z.string().nullable(), answers: onboardingAnswersSchema,
  migration_request: z.object({ tool: migrationToolSchema, tool_name: z.string().nullable(), requested_at: z.string() }).nullable(),
  complete: z.boolean(),
  recommended: z.enum(['email', 'import', 'invite', 'agent']).nullable().catch(null),
  reply_target_presets: z.array(z.object({ key: replyTargetPresetKeySchema, name: z.string(),
    targets: z.object({ urgent: presetTargetSchema, high: presetTargetSchema, normal: presetTargetSchema, low: presetTargetSchema }) })),
  // The hours a preset applies with, and one business day of them in minutes.
  reply_target_hours: z.object({ kept: z.boolean(), day_minutes: z.number().int().positive(),
    hours: z.array(z.object({ day: z.enum(['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun']), open: z.boolean(), from: z.string().optional(), to: z.string().optional() })) }),
  // Null once targets are on, or for someone who may not change them.
  reply_target_suggestion: z.object({ preset: replyTargetPresetKeySchema, basis: z.enum(['history', 'no_history', 'import_running']), median_first_reply_minutes: z.number().int().nullable() }).nullable(),
}) satisfies z.ZodType<SetupProgressRead>;
export type SetupProgress = z.infer<typeof setupProgressSchema>;
export type ReplyTargetPreset = SetupProgress['reply_target_presets'][number];
export type ReplyTargetPresetKey = ReplyTargetPreset['key'];
export const setupGuideHiddenSchema = z.object({ hidden: z.boolean() }) satisfies z.ZodType<JsonResponse<'setSetupGuideHidden', 200>>;
export const kbListColumnSchema = z.enum(['status', 'collection', 'author', 'tags', 'languages', 'created', 'updated', 'votes']) satisfies z.ZodType<Generated<'KBListColumn'>>;
export type KBListColumn = z.infer<typeof kbListColumnSchema>;
export const kbEditorSchema = z.enum(['visual', 'markdown']);
export type KBEditor = z.infer<typeof kbEditorSchema>;
export const kbEditorChoiceSchema = z.object({ editor: kbEditorSchema }) satisfies z.ZodType<JsonResponse<'setKBEditor', 200>>;
export const meSchema = z.object({
  agent: agentSchema, workspace: workspaceSchema, timezone: z.string(), token: tokenGrantSchema.nullable(), permissions: z.array(tokenPermissionSchema).catch([]),
  // An older server sends no goal; a goal this client does not know yet orders nothing.
  onboarding_goal: onboardingGoalSchema.nullable().catch(null),
  // An older server has no setup guide to hide.
  setup_guide_hidden: z.boolean().catch(false),
  // Whether to ask this person for their name once (ask-name-page.tsx).
  ask_name: z.boolean().catch(false),
  // Whether this person gets the emails from Chinh about the trial (#242).
  trial_emails: z.boolean().catch(true),
  // Null until the member chooses; the article editor then opens in visual mode.
  kb_editor: kbEditorSchema.nullable().catch(null),
  // An older server offers no AI feature.
  ai_features: z.object({ triage: z.boolean(), draft: z.boolean() }).catch({ triage: false, draft: false }),
  // An older server stores no columns: the list shows the default ones.
  kb_list_columns: z.object({ columns: z.array(kbListColumnSchema), default: z.boolean() }).catch({ columns: ['status', 'author', 'updated'], default: true }),
  // Whether the workspace asks customers for a rating after a resolve; an older server asks none.
  satisfaction: z.any() as z.ZodType<Generated<'SatisfactionSettings'> | undefined>,
  plan: z.object({ plan: planSchema, trial_ends_at: z.string().datetime(), locked: z.boolean(), trial_extended: z.boolean(), agents_over: z.number().int(), seat_paused: z.boolean(), internal: z.boolean(), admins: z.array(z.string()).optional() }).nullable(),
}) satisfies z.ZodType<Generated<'Me'>>;
export const sessionListSchema = z.object({ items: z.array(sessionSchema) }) satisfies z.ZodType<JsonResponse<'listSessions', 200>>;
// The raw token is in this answer only; the client keeps it in no cache. A repeat of the same press (200)
// answers the session without it.
export const agentTokenSchema = z.object({ token: z.string().startsWith('cdk_agent_').optional(), session: sessionSchema }) satisfies z.ZodType<JsonResponse<'createAgentToken', 201> | JsonResponse<'createAgentToken', 200>>;
export const conversationPageSchema = z.object({ items: z.array(conversationSchema), page: z.number(), page_size: z.number(),
  // The order the rows are in: due comes back as waiting_longest while the workspace's reply targets are off.
  sort: conversationSortSchema.optional(),
  // How many each status holds under the other filters (counts=true): the status picker's numbers.
  status_counts: z.object({ open: z.number(), pending: z.number(), resolved: z.number(), closed: z.number(), spam: z.number() }).optional() }) satisfies z.ZodType<Generated<'ConversationPage'>>;
export const conversationViewerSchema = z.object({
  agent_id: z.string().uuid(), name: z.string(), writing: z.boolean(), writing_since: z.string().datetime().nullable(), edited_at: z.string().datetime().nullable(),
  agent_token: messageAgentTokenSchema.nullable(),
}) satisfies z.ZodType<Generated<'ConversationViewer'>>;
export const inboxActivitySchema = z.object({
  now: z.string().datetime(),
  new_conversations: z.array(z.object({ id: z.string().uuid(), subject: z.string(), contact_name: z.string(), created_at: z.string().datetime() })),
  assigned_to_me: z.array(z.object({ id: z.string().uuid(), subject: z.string(), contact_name: z.string(), assigned_at: z.string().datetime(), by_ai: z.boolean().catch(false) })),
  updated: z.array(z.object({ id: z.string().uuid(), subject: z.string(), contact_name: z.string(), assignee_id: z.string().uuid().nullable(), updated_at: z.string().datetime(), incoming_at: z.string().datetime().nullable() })),
  viewing: z.array(z.object({ conversation_id: z.string().uuid(), viewers: z.array(conversationViewerSchema) })),
  // A help chat channel answers live: the app holds a wait for live chats (an older server sends none).
  live_chat: z.boolean().catch(false),
}) satisfies z.ZodType<Generated<'InboxActivity'>>;
// The messages read carries the rules that ran on the conversation too, so a ticket opened from its list row (which has
// none, and makes no detail read) shows their lines with its messages.
export const messageListSchema = z.object({ items: z.array(messageSchema), arrival_rules: ruleRuns, time_rules: ruleRuns }) satisfies z.ZodType<JsonResponse<'listMessages', 200>>;
export const contactListSchema = z.object({ items: z.array(contactSchema), has_more: z.boolean().optional() }) satisfies z.ZodType<JsonResponse<'listContacts', 200>>;
export const agentListSchema = z.object({ items: z.array(teamMemberSchema) }) satisfies z.ZodType<JsonResponse<'listAgents', 200>>;
export const savedReplyListSchema = z.object({ items: z.array(savedReplySchema) }) satisfies z.ZodType<JsonResponse<'listSavedReplies', 200>>;
export const trashedSavedReplyListSchema = z.object({ items: z.array(trashedSavedReplySchema), next_cursor: z.string().nullable() }) satisfies z.ZodType<JsonResponse<'listTrashedSavedReplies', 200>>;
export const savedReplyVersionListSchema = z.object({ items: z.array(savedReplyVersionSchema), next_before_version: z.number().int().nullable() }) satisfies z.ZodType<JsonResponse<'listSavedReplyVersions', 200>>;
export const bulkUpdateResultSchema = z.object({ updated: z.number().int(), told: z.number().int().optional(), unassigned: z.number().int().optional() }) satisfies z.ZodType<JsonResponse<'bulkUpdateConversations', 200>>;
export const tagListSchema = z.object({ items: z.array(tagSchema) }) satisfies z.ZodType<JsonResponse<'listTags', 200>>;
// 204: no body; parsed like a body, so a refusal keeps its reason (requestNoContent drops it).
export const noContentSchema = z.undefined();
export const spamResultSchema = z.object({ updated: z.number().int(), senders: z.array(z.object({ id: z.string().uuid(), name: z.string(), email: z.string() })) }) satisfies z.ZodType<JsonResponse<'markConversationsSpam', 200>>;
export type SpamResult = z.infer<typeof spamResultSchema>;

export type Agent = Generated<'Agent'>;
export type TeamMember = Generated<'TeamMember'>;
export type Billing = Generated<'Billing'>;
export type CheckoutPlan = Generated<'CheckoutPlan'>;
export type Me = Generated<'Me'>;
export type PublicConfig = z.infer<typeof publicConfigSchema>;
export type OnboardingGoal = Generated<'OnboardingGoal'>;
export type Attachment = Generated<'Attachment'>;
export type ConversationOrigin = Generated<'ConversationOrigin'>;
export type MessageOrigin = Generated<'MessageOrigin'>;
export type ConversationViewer = Generated<'ConversationViewer'>;
export type WorkspaceChoice = Generated<'WorkspaceChoice'>;
export type CloudWorkspaceChoices = Generated<'CloudWorkspaceChoices'>;
export type Conversation = Generated<'Conversation'>;
export type Contact = Generated<'Contact'>;
export type ContactDetail = Generated<'ContactDetail'>;
export type ContactMerge = Generated<'ContactMerge'>;
export type Invite = Generated<'Invite'>;
export type Message = Generated<'Message'>;
export type EmailChannelSettings = Generated<'EmailChannelSettings'>;
export type EmailDnsRecord = Generated<'EmailDNSRecord'>;
export type GmailSettings = Generated<'GmailSettings'>;
export type MicrosoftSettings = Generated<'MicrosoftSettings'>;
export type MailboxConnection = Generated<'MailboxConnection'>;
export type WebFormSettings = Generated<'WebFormSettings'>;
export type Session = Generated<'Session'>;
export type AgentToken = Generated<'AgentToken'>;
export type Tag = Generated<'Tag'>;
export type SavedReply = Generated<'SavedReply'>;
// An inbox view; a knowledge base view has its own type in the knowledge base feature.
export type SavedView = Generated<'SavedView'> & { area: 'inbox'; filters: Generated<'ConversationFilters'> };
export type ConversationFilters = Generated<'ConversationFilters'>;
export type SavedReplyChange = Generated<'SavedReplyChange'>;
export type TrashedSavedReply = Generated<'TrashedSavedReply'>;
export type SavedReplyVersion = Generated<'SavedReplyVersion'>;
export type SavedReplyVersionPage = z.infer<typeof savedReplyVersionListSchema>;
export type TrashedSavedReplyPage = z.infer<typeof trashedSavedReplyListSchema>;

export const roleSchema = z.object({
  id: z.string().uuid(), name: z.string(), description: z.string(), system: z.enum(['admin', 'agent']).nullable(),
  permissions: z.array(tokenPermissionSchema), default_permissions: z.array(tokenPermissionSchema).nullable(), editable: z.boolean(), deletable: z.boolean(), assignable: z.boolean(),
  members: z.array(z.object({ id: z.string().uuid(), name: z.string(), active: z.boolean() })),
  invites: z.number().int(),
  tokens: z.array(z.object({ id: z.string().uuid(), label: z.string(), owner: z.string(), owner_id: z.string().uuid() })),
  updated_by: z.string().nullable(), deleted_at: nullableDate, created_at: z.string().datetime(), updated_at: z.string().datetime(),
}) satisfies z.ZodType<Generated<'Role'>>;
export type Role = z.infer<typeof roleSchema>;
export const roleListSchema = z.object({ items: z.array(roleSchema) }) satisfies z.ZodType<JsonResponse<'listRoles', 200>>;
