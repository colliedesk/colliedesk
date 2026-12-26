package database

// Privilege names why a transaction must see more than one workspace. The list is closed: each
// value is one reviewed path, documented in docs/internals/workspace-isolation.md, and a guard test
// pins every call site. Keep a privileged transaction to the lookup that finds the workspace, then
// continue in InWorkspace.
type Privilege string

const (
	// PrivilegeMigrate applies schema migrations.
	PrivilegeMigrate Privilege = "migrate"
	// PrivilegeCreateWorkspace inserts a new workspace with its first admin and pairing link.
	PrivilegeCreateWorkspace Privilege = "create-workspace"
	// PrivilegeSignupSweep clears the old client address hashes of cloud_signups.
	PrivilegeSignupSweep Privilege = "signup-sweep"
	// PrivilegeAgentRequestPrune clears the call and answer of agent requests decided more than 90
	// days ago, in every workspace; the audit rows stay.
	PrivilegeAgentRequestPrune Privilege = "agent-request-prune"
	// PrivilegeIntakeReasonPrune erases, in every workspace, the reason AI gave for an intake decision
	// more than 90 days ago; the decision stays.
	PrivilegeIntakeReasonPrune Privilege = "intake-reason-prune"
	// PrivilegeSavedReplyPurge deletes, in every workspace, the saved replies that have been in the
	// trash for more than 30 days, with their history.
	PrivilegeSavedReplyPurge Privilege = "saved-reply-purge"
	// PrivilegeKBPurge deletes, in every workspace, the knowledge base articles and collections that
	// have been in the trash for more than 30 days, and the library items the purge rule names; and it
	// finds the images the backfill has not read yet. Only workspace ids, item ids and storage keys
	// leave the transaction; bytes go through the scoped DiscardObject, and the backfill reads and
	// writes each image in its own workspace.
	PrivilegeKBPurge Privilege = "kb-purge"
	// PrivilegeKBUploadDisk sums, over every workspace, the uploads of videos in progress and the bytes
	// they still need, so a new upload's disk check counts what the other workspaces reserved. Only a
	// count and a byte total leave the transaction.
	PrivilegeKBUploadDisk Privilege = "kb-upload-disk"
	// PrivilegeRetention finds locked workspaces, records the trial_ended milestone of the ones whose
	// trial ran out unpaid, records and sends their deletion notice, and deletes the ones locked for a
	// year with their attachment files.
	PrivilegeRetention Privilege = "retention"
	// PrivilegeWorkspaceBySlug resolves the workspace a CLI command names (pair, import, undo).
	PrivilegeWorkspaceBySlug Privilege = "workspace-by-slug"
	// PrivilegeSessionToken resolves the workspace of a session from its token hash, and for a session of
	// a sandbox whether its person is still active in the workspace it copies (a yes or no).
	PrivilegeSessionToken Privilege = "session-token"
	// PrivilegeLinkToken resolves the workspace of a pairing or invite link from its token hash.
	PrivilegeLinkToken Privilege = "link-token"
	// PrivilegeCloudIdentity lists the workspaces where a verified cloud email is an agent, with that
	// agent's role names there, and says whether that email already had its trial (cloud_signups); only slugs,
	// names, ids, role names and that yes or no leave the transaction.
	PrivilegeCloudIdentity Privilege = "cloud-identity"
	// PrivilegeReplyToken resolves the workspace of inbound mail from the reply token in its address.
	PrivilegeReplyToken Privilege = "reply-token"
	// PrivilegeInboundSecret resolves the workspace that owns an inbound email secret.
	PrivilegeInboundSecret Privilege = "inbound-secret"
	// PrivilegeRequestLogin creates the request login role and lets it switch to the app role.
	PrivilegeRequestLogin Privilege = "request-login"
	// PrivilegeOutboxClaim leases due outbox rows of every workspace for the email worker.
	PrivilegeOutboxClaim Privilege = "outbox-claim"
	// PrivilegeWebhookClaim leases, in every workspace, the webhook deliveries that are due (stamping on
	// each webhook when its turn came), marks those never tried for 3 days, and lists the webhooks turned
	// off for failing whose admins were not told yet.
	// Only workspace, webhook and delivery ids and claim tokens leave the transaction; each delivery is
	// read, sent and recorded, and each email written, in its own workspace.
	PrivilegeWebhookClaim Privilege = "webhook-claim"
	// PrivilegeWebhookPrune deletes, in every workspace, the webhook deliveries older than 30 days with
	// one DELETE; nothing leaves the transaction.
	PrivilegeWebhookPrune Privilege = "webhook-prune"
	// PrivilegeChannelRoute resolves the live channel that is an account outside (a chat account), from
	// an event a channel's webhook received, or that a public address names by its random id (a web
	// form's own address). Accounts are unique on the server; only the workspace and channel ids leave
	// the transaction. It also answers whether a live Zalo channel holds a site verification code, for
	// the public file Zalo fetches (the code is public); only the yes or no leaves.
	PrivilegeChannelRoute Privilege = "channel-route"
	// PrivilegeChannelInboundClaim leases due events of the channel journal of every workspace (received,
	// failed, or collected until their flush time) for the inbound worker; each is then processed in its
	// own workspace.
	PrivilegeChannelInboundClaim Privilege = "channel-inbound-claim"
	// PrivilegeSLAClaim lists the conversations of every workspace whose response clocks are stale, or due
	// a reminder, for the response clock worker; each is then counted or sent in its own workspace.
	PrivilegeSLAClaim Privilege = "sla-claim"
	// PrivilegeAutoCloseClaim lists the resolved conversations of every workspace whose chat channel closes
	// them by itself and whose time came, for the auto-close worker; each is then closed in its own
	// workspace.
	PrivilegeAutoCloseClaim Privilege = "auto-close-claim"
	// PrivilegeTimeRuleClaim lists the pairs of an enabled rule after a wait and a conversation of the
	// same workspace that are due (#867), for the time rule worker; each pair then runs in its own
	// workspace. Only ids and the wait leave the transaction.
	PrivilegeTimeRuleClaim Privilege = "time-rule-claim"
	// PrivilegeStatusNoticeClaim lists the conversations of every workspace a bulk status change marked to
	// tell their customers, for the status notice worker; each is then told in its own workspace.
	PrivilegeStatusNoticeClaim Privilege = "status-notice-claim"
	// PrivilegeIntakeDueClaim lists the gatherings of chat intake of every workspace past their time to
	// be decided, for the rules' decision to apply; each is then applied in its own workspace.
	PrivilegeIntakeDueClaim Privilege = "intake-due-claim"
	// PrivilegeImportJobClaim leases due in-app import jobs of every workspace for the import worker,
	// and discards previews nobody started within the hour.
	PrivilegeImportJobClaim Privilege = "import-job-claim"
	// PrivilegeVerifiedSender resolves the workspace whose support address domain the email provider
	// verified, from the From domain of a delivery event. At most one workspace holds a given name.
	PrivilegeVerifiedSender Privilege = "verified-sender"
	// PrivilegeProviderDomainSweep lists and settles the provider domains waiting to be deleted at the
	// email provider, for workspaces that no longer use them or no longer exist, and releases provider domains that stayed unverified for a week.
	PrivilegeProviderDomainSweep Privilege = "provider-domain-sweep"
	// PrivilegeTelemetry claims the install's daily usage report in the platform-level instance
	// table and reads instance-wide counts (workspaces, active agents, replies, channels in use) and,
	// on Colliedesk Cloud, the same counts per workspace id. Only aggregates leave the transaction,
	// never row content.
	PrivilegeTelemetry Privilege = "telemetry"
	// PrivilegeServerSecret reads and first creates the secrets every server process shares (the image
	// proxy's signing key) in server_secrets, which has no workspace and no grant to the app role.
	PrivilegeServerSecret Privilege = "server-secret"
	// PrivilegeMailImageSweep evicts cached email images in every workspace: those past their age, then
	// the least recently served while the cache is over its byte cap. Only keys and sizes leave the
	// transaction; the stored bytes go through the scoped DiscardObject.
	PrivilegeMailImageSweep Privilege = "mail-image-sweep"
	// PrivilegeDraftFileSweep removes, in every workspace, the files of reply drafts that were sent,
	// stopped, or whose text was erased. Only keys leave the transaction; the stored bytes go through the
	// scoped DiscardObject.
	PrivilegeDraftFileSweep Privilege = "draft-file-sweep"
	// PrivilegeKBArticleViews adds the help center article views counted in memory, for every
	// workspace, to kb_article_views in one statement; each row names its own workspace and article, a
	// count whose article is gone is skipped, and nothing leaves the transaction.
	PrivilegeKBArticleViews Privilege = "kb-article-views"
	// PrivilegeKBSearchRetention deletes, in every workspace, the help center searches older than the
	// server's kb_searches.retention_days with one DELETE; nothing leaves the transaction.
	PrivilegeKBSearchRetention Privilege = "kb-search-retention"
	// PrivilegeHelpCenterAnalytics lists the workspaces that send their help center page views to GA4 or
	// Plausible, and records in one statement, for every workspace, when a page view was last accepted
	// or refused. Only workspace ids leave the transaction; each target and its sealed API secret are
	// read in their own workspace.
	PrivilegeHelpCenterAnalytics Privilege = "help-center-analytics"
	// PrivilegeBillingReconcile reads every workspace id and every stored Polar subscription, so the
	// operator command can compare them with Polar's list. Writes go through the scoped path.
	PrivilegeBillingReconcile Privilege = "billing-reconcile"
	// PrivilegeMailboxGrantShared answers whether any other workspace still holds a Gmail connection for an
	// address, after a workspace dropped its own. Google revokes an account's whole grant to the project, so
	// the grant is revoked only when no workspace holds it. Only a yes or no leaves the transaction.
	PrivilegeMailboxGrantShared Privilege = "mailbox-grant-shared"
	// PrivilegeHelpCenterHost finds the workspace whose help center serves on a custom host name (the
	// request's Host, or the name the reverse proxy asks a certificate for), and, for the certificate
	// question, the help centers still waiting to prove they own it. Only workspace and help center ids
	// leave the transaction; the token, the check and the pages run scoped to each workspace.
	PrivilegeHelpCenterHost Privilege = "help-center-host"
	// PrivilegeInviteEmails lists, in every workspace, the invite emails that wait to be sent (workspace ids
	// and row ids only; each is claimed, written and sent in its own workspace), and counts the invite emails
	// an address got from every workspace in a day, to cap them. Only ids and numbers leave the transaction.
	PrivilegeInviteEmails Privilege = "invite-emails"
	// PrivilegeHelpCenterRequestEmails counts the emails of help center requests (confirmations and
	// sign-in links) one address got from every workspace of the server in the last hour and day, with the
	// workspace's own count and its waiting files' size, to cap them. Only the numbers leave the
	// transaction; nothing of another workspace's requests does.
	PrivilegeHelpCenterRequestEmails Privilege = "help-center-request-emails"
	// PrivilegeHelpCenterRequestSweep deletes, in every workspace, the help center requests not confirmed
	// within 7 days and the ended sessions of My requests; only the workspace ids and storage keys of the
	// deleted files leave it, each file then removed in its own workspace when nothing else uses it. It
	// also lists the emails of help center requests that wait to be sent (workspace ids and row ids only;
	// each is claimed, written and sent in its own workspace).
	PrivilegeHelpCenterRequestSweep Privilege = "help-center-request-sweep"
	// PrivilegeHelpCenterDomainTakeover moves a custom help center host name from the workspace active on
	// it to another workspace whose claim DNS proves now, when the same DNS answer does not prove the
	// holder's claim (its CNAME target or its TXT token). One transaction locks the holder's row,
	// compares its claim and token with what DNS showed inside the database, puts it back to pending and
	// activates the new claim; only the holder's workspace id leaves it, to refresh the server's cache.
	PrivilegeHelpCenterDomainTakeover Privilege = "help-center-domain-takeover"
	// PrivilegeHelpCenterDomainRecheck lists the help centers with an active custom domain for the daily
	// DNS re-check. Only workspace and help center ids leave the transaction; each check reads and
	// records in its own workspace.
	PrivilegeHelpCenterDomainRecheck Privilege = "help-center-domain-recheck"
	// PrivilegeMailboxKeepAlive lists, in every workspace, the connected mailboxes of a provider whose grant
	// was not renewed for a week, so a quiet Microsoft 365 grant is refreshed before it expires unused. Only
	// workspace and channel ids leave the transaction; each grant is read and renewed in its own workspace.
	PrivilegeMailboxKeepAlive Privilege = "mailbox-keep-alive"
	// PrivilegeMailboxInboxRead lists, in every workspace, the connected Gmail mailboxes whose grant may read
	// the inbox, least recently read first, so the inbox reader brings their new mail in. Only workspace and
	// channel ids leave the transaction; each mailbox is read and its mail stored in its own workspace.
	PrivilegeMailboxInboxRead Privilege = "mailbox-inbox-read"
	// PrivilegeAIJobClaim leases due AI tasks of every workspace for the AI worker; closes the usage rows
	// and lookups a dead process left started; erases what a draft's lookups sent and got with its text; expires AI drafts and triage suggestions nobody decided on for a week and erases the text of
	// drafts that ended 90 days ago; ends AI backtests left without a task (interrupted) and erases the texts of backtests that
	// ended 90 days ago; and claims the emails of backtests that ended. Only task ids, workspace ids and claim tokens leave the
	// task claim, and only workspace and backtest ids the email claim; each task is then read, run and recorded, and each email
	// read and sent, in its own workspace, and the sweeps return nothing.
	PrivilegeAIJobClaim Privilege = "ai-job-claim"
	// PrivilegeAIRetrievalQueue lists the workspaces that have knowledge base articles or conversations
	// queued for AI retrieval to build. Only workspace ids leave the transaction; each is built in its
	// own scope.
	PrivilegeAIRetrievalQueue Privilege = "ai-retrieval-queue"
	// PrivilegeKBGapQueue lists the workspaces that have knowledge gap signals queued for the gap
	// worker. Only workspace ids leave the transaction; each workspace's signals are read, masked and
	// grouped in its own scope.
	PrivilegeKBGapQueue Privilege = "kb-gap-queue"
	// PrivilegeKBGapTopics lists the workspaces that resolved enough conversations in the last 30 days
	// to look for recurring topics no article answers. Only workspace ids leave the transaction; each
	// workspace's conversations and articles are compared in its own scope.
	PrivilegeKBGapTopics Privilege = "kb-gap-topics"
	// PrivilegeResultsClaim adds a results_state row for every workspace without one and leases the
	// workspaces whose results page numbers are due. Only workspace ids leave the transaction; each is
	// computed and stored in its own scope.
	PrivilegeResultsClaim Privilege = "results-claim"
	// PrivilegeResultsHistoryMail lists the workspaces where an email about their history, their old help
	// desk's renewal or their plan's renewal may be due, and the active subscriptions the operator has not
	// heard of. Only workspace and subscription ids leave the transaction; each workspace is read, claimed
	// and mailed in its own scope.
	PrivilegeResultsHistoryMail Privilege = "results-history-mail"
	// PrivilegeTrialReminder lists the workspaces whose trial ends within three days, for the trial-ending
	// emails to their admins. Only workspace ids leave the transaction; each workspace's access is read, its
	// admins found, their reminders claimed and settled in its own scope.
	PrivilegeTrialReminder Privilege = "trial-reminder"
	// PrivilegeQuietMailbox lists, in every workspace, the live email channels that were busy before a
	// silence of 24 hours or more, for the quiet-mailbox warning. Only workspace ids, channel ids and the
	// time of the last email leave the transaction; each channel is checked again, its spell recorded and
	// its admins found and emailed in its own scope.
	PrivilegeQuietMailbox Privilege = "quiet-mailbox"
	// PrivilegeLifecycleEmail lists the cloud sign-ups in the trial email sequence (#242) and their setup steps,
	// for the sequence's passes and the operator console's Trials screen: workspace ids, names, slugs, times,
	// the emails' keys, status, the drafts' text and the name and address of a draft's recipient leave the transaction; each workspace's facts are read and
	// its emails claimed and settled in its own scope. It also reads, in the one workspace the operator named
	// for replies (lifecycle.reply_workspace), the sender address and time of incoming mail, to pause the
	// workspace whose recipient replied; nothing of the message leaves.
	PrivilegeLifecycleEmail Privilege = "lifecycle-email"
	// PrivilegeAutofixClaim leases the Autofix fixes in progress of every workspace whose next check is
	// due (a Cursor run to start or to read), for the Autofix worker. Only workspace ids, fix ids and
	// connectors leave the transaction; each fix is then read, sent and moved in its own workspace.
	PrivilegeAutofixClaim Privilege = "autofix-claim"
	// PrivilegeResultsShareToken resolves the workspace of a results share link from its token hash.
	// PrivilegeTrialOffer resolves the workspace of a trial offer from its token hash (to refuse the offer of
	// another workspace without naming it) or from its id (the operator's revoke). Only the workspace id
	// leaves the transaction; the offer is read, accepted or revoked in its own workspace.
	PrivilegeTrialOffer        Privilege = "trial-offer"
	PrivilegeResultsShareToken Privilege = "results-share-token"
	// PrivilegeGitHubInstallation routes the Colliedesk GitHub App's webhook: it finds the one workspace
	// that owns a GitHub installation id (unique on the server) and reads and records the delivery ids
	// already applied (autofix_webhook_deliveries, a platform table like retention_deletions). The
	// reconcile pass lists the workspaces with an installation, and old delivery ids are swept. Only
	// workspace ids, installation ids and yes or no leave the transaction; each event is then applied in
	// its own workspace.
	PrivilegeGitHubInstallation Privilege = "github-installation"
	// PrivilegeCallbackRouting finds the workspace of a provider's callback that arrived on APP_ORIGIN:
	// the workspace of a live mailbox consent or GitHub authorization state (by its hash), or of an email
	// channel id (Microsoft admin consent). Only the slug leaves the transaction, to send the browser to
	// that workspace's host, where the callback checks the session and spends the state in its workspace.
	PrivilegeCallbackRouting Privilege = "callback-routing"
	// PrivilegeServerConfig reads and writes the server's own configuration (server_config_versions and
	// _values, server_config_state, server_processes, polar_products, operator_audit, and the sign-up hash
	// key in server_secrets). None of these tables has a workspace_id or a grant to the app role; no
	// workspace row is read.
	PrivilegeServerConfig Privilege = "server-config"
	// PrivilegeOperator signs in the people who run the server (operators, operator_links,
	// operator_sessions, operator_requests) and writes their audit lines (operator_audit). None of these
	// tables has a workspace_id or a grant to the app role; no workspace row is read.
	PrivilegeOperator Privilege = "operator"
	// PrivilegeOperatorPreview counts, for the operator console's previews, what a change would do across
	// workspaces: how many lock when billing turns on, whether a workspace slug exists, and how many channels
	// and workspaces use a feature an operator switches off (mailbox connections, the server's AI), and how many of
	// the server's AI calls its provider refused for want of credit. Only a count, a time or
	// a yes or no leaves the transaction; no row is returned.
	PrivilegeOperatorPreview Privilege = "operator-preview"
	// PrivilegeMetaConversionClaim gives up the Meta Conversions API events of every workspace that are too
	// old for Meta, clears sign-up addresses and browsers no event needs any more, and leases the due events.
	// Only workspace ids and event names leave the transaction; each event is then read, sent and settled in
	// its own workspace.
	PrivilegeMetaConversionClaim Privilege = "meta-conversion-claim"
	// PrivilegeMentionEmailClaim lists the mention emails of every workspace that are queued, or left
	// sending by a stopped server, for the mention email sender. Only workspace ids and mention ids leave
	// the transaction; each email is then claimed, read, sent and settled in its own workspace.
	PrivilegeMentionEmailClaim Privilege = "mention-email-claim"
	// PrivilegeKBReviewEmailClaim lists the knowledge base review emails of every workspace (to a reviewer,
	// or to the author once decided) that are queued, or left sending by a stopped server. Only workspace,
	// review and agent ids leave the transaction; each email is then claimed, read, sent and settled in its
	// own workspace.
	PrivilegeKBReviewEmailClaim Privilege = "kb-review-email-claim"
	// PrivilegeKBConflictQueue lists the workspaces that have sent replies queued to be checked against
	// their knowledge base. Only workspace ids leave the transaction; each reply is then matched, sent to
	// the workspace's model and flagged in its own workspace.
	PrivilegeKBConflictQueue Privilege = "kb-conflict-queue"
	// PrivilegeAutoSendClaim lists the AI drafts of every workspace whose hold before AI sends them by
	// itself ended (#281). Only workspace and draft ids leave the transaction; each draft is then checked
	// again, sent or stopped in its own workspace.
	PrivilegeAutoSendClaim Privilege = "auto-send-claim"
	// PrivilegeAutoAnswerFeedback resolves the workspace and draft of a customer's feedback link (/f/<token>)
	// from the hash of its token. Only the two ids leave the transaction; the page is read and the answer
	// recorded in that workspace.
	PrivilegeAutoAnswerFeedback Privilege = "auto-answer-feedback"
	// PrivilegeAutoAnswerQuietClaim lists the replies AI sent of every workspace whose conversation stayed
	// quiet for 7 days. Only workspace, draft and conversation ids leave the transaction; each is checked
	// again and resolved in its own workspace.
	PrivilegeAutoAnswerQuietClaim Privilege = "auto-answer-quiet-claim"
	// PrivilegeSatisfactionLink resolves the workspace and survey of a customer's rating link (/r/<token>)
	// from the hash of its token (#120). Only the two ids leave the transaction; the page is read and the
	// rating recorded in that workspace.
	PrivilegeSatisfactionLink Privilege = "satisfaction-link"
	// PrivilegeSatisfactionClaim lists the rating requests of every workspace whose hour after the resolve
	// is over (#120). Only workspace and survey ids leave the transaction; each is checked again and sent
	// or cancelled in its own workspace.
	PrivilegeSatisfactionClaim Privilege = "satisfaction-claim"
	// PrivilegeSandbox finds the sandbox of a workspace or the workspace a sandbox copies, and creates a
	// sandbox. Only ids, slugs and names leave the transaction; members, content and links are read and
	// written in one workspace's scope.
	PrivilegeSandbox Privilege = "sandbox"
	// PrivilegeTriage counts, over every workspace, the mail waiting and failed in each direction and the
	// age of the oldest one waiting, for the operator's `collie triage`. Only numbers leave the
	// transaction.
	PrivilegeTriage Privilege = "triage"
)
