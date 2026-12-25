# Changelog

Colliedesk follows [Semantic Versioning](https://semver.org) from `1.0.0`: a breaking change needs
a new major version. Every release ships the migrations to upgrade from the previous one. Back up
before upgrading ([data to back up](docs/self-host/database.md#data-to-back-up)). What general
availability guarantees: [docs/general-availability.md](docs/general-availability.md).

From 0.0.2, the notes of each release are on the
[releases page](https://github.com/colliedesk/colliedesk/releases), generated from the merged pull
requests. This file keeps the first release.

What changed for people who use Colliedesk, one entry per change, is at
[colliedesk.com/changelog](https://colliedesk.com/changelog), written in [docs/changelog](docs/changelog/README.md).

## Unreleased

**Breaking for MCP clients: 53 tools merged into the tools they belonged with.** Tools on one
resource with the same effect and the same permissions are now one tool, as `colliedesk_rule_save` and
`colliedesk_rule_trash` already were: create and change become `*_save`, delete and restore become
`*_trash` with `action`, other same-effect actions take `action`, and the trash lists are the list tool
with `trash` true. `/mcp?toolsets=all` lists 277 tools instead of 315; the default `inbox` toolset lists
55 instead of 57. No permission, route or hint changes: a token can do exactly what it could before. A
script or prompt that calls an old name gets "unknown tool"; use the new one:

| Old tool | New tool | How |
|---|---|---|
| `colliedesk_saved_reply_delete` | `colliedesk_saved_reply_trash` | action delete |
| `colliedesk_saved_reply_undelete` | `colliedesk_saved_reply_trash` | action restore |
| `colliedesk_saved_replies_trash` | `colliedesk_saved_replies_list` | trash true |
| `colliedesk_saved_view_delete` | `colliedesk_saved_view_trash` | action delete |
| `colliedesk_saved_view_restore` | `colliedesk_saved_view_trash` | action restore |
| `colliedesk_kb_collections_trash` | `colliedesk_kb_collections_list` | trash true |
| `colliedesk_kb_article_delete` | `colliedesk_kb_article_trash` | action delete |
| `colliedesk_kb_article_undelete` | `colliedesk_kb_article_trash` | action restore |
| `colliedesk_kb_articles_trash` | `colliedesk_kb_articles_search` | trash true |
| `colliedesk_kb_translation_delete` | `colliedesk_kb_translation_trash` | action delete |
| `colliedesk_kb_translation_undelete` | `colliedesk_kb_translation_trash` | action restore |
| `colliedesk_kb_translations_trash` | `colliedesk_kb_translations_list` | trash true |
| `colliedesk_kb_template_create` | `colliedesk_kb_template_save` | without template_id |
| `colliedesk_kb_template_update` | `colliedesk_kb_template_save` | with template_id |
| `colliedesk_kb_template_delete` | `colliedesk_kb_template_trash` | action delete |
| `colliedesk_kb_template_undelete` | `colliedesk_kb_template_trash` | action restore |
| `colliedesk_kb_article_ai_exclude` | `colliedesk_kb_article_ai_exclusion` | action exclude |
| `colliedesk_kb_article_ai_include` | `colliedesk_kb_article_ai_exclusion` | action include |
| `colliedesk_kb_review_approve` | `colliedesk_kb_review_decide` | action approve |
| `colliedesk_kb_review_request_changes` | `colliedesk_kb_review_decide` | action request_changes |
| `colliedesk_kb_media_undelete` | `colliedesk_kb_media_trash` | action restore (delete is action delete) |
| `colliedesk_kb_media_trash_list` | `colliedesk_kb_media_list` | trash true |
| `colliedesk_my_kb_editor_set` | `colliedesk_my_kb_settings_set` | editor |
| `colliedesk_my_kb_list_columns_set` | `colliedesk_my_kb_settings_set` | columns |
| `colliedesk_kb_article_ask_withdraw` | `colliedesk_kb_article_ask` | withdraw true |
| `colliedesk_contact_unmerge` | `colliedesk_contact_merge` | merge_id |
| `colliedesk_role_create` | `colliedesk_role_save` | without role |
| `colliedesk_role_update` | `colliedesk_role_save` | with role |
| `colliedesk_member_roles_set` | `colliedesk_team_member_update` | roles, add_roles, remove_roles |
| `colliedesk_my_timezone_set` | `colliedesk_my_settings_set` | timezone |
| `colliedesk_my_display_name_set` | `colliedesk_my_settings_set` | display_name |
| `colliedesk_my_sla_alerts_set` | `colliedesk_my_settings_set` | sla_alert_email (was email) |
| `colliedesk_my_mention_email_set` | `colliedesk_my_settings_set` | mention_email (was email) |
| `colliedesk_results_email_set` | `colliedesk_my_settings_set` | results_email (was weekly) |
| `colliedesk_trial_emails_set` | `colliedesk_my_settings_set` | trial_emails (was subscribed) |
| `colliedesk_workspace_rename` | `colliedesk_workspace_settings_update` | name |
| `colliedesk_import_person_unlink` | `colliedesk_import_person_link` | action unlink (link is action link) |
| `colliedesk_fix_mark_deployed` | `colliedesk_fix_update` | action mark_deployed |
| `colliedesk_fix_unmark_deployed` | `colliedesk_fix_update` | action unmark_deployed |
| `colliedesk_fix_pr_link` | `colliedesk_fix_update` | action link_pr |
| `colliedesk_fix_pr_unlink` | `colliedesk_fix_update` | action unlink_pr |
| `colliedesk_coding_agent_enable` | `colliedesk_coding_agent_set` | enabled true |
| `colliedesk_coding_agent_disable` | `colliedesk_coding_agent_set` | enabled false |
| `colliedesk_autofix_repo_notes_include_set` | `colliedesk_autofix_repo_update` | include_notes true |
| `colliedesk_autofix_repo_notes_exclude` | `colliedesk_autofix_repo_update` | include_notes false |
| `colliedesk_conversation_fixes_list` | `colliedesk_fixes_list` | conversation_id |
| `colliedesk_channels_create` | `colliedesk_channels_save` | without channel_id |
| `colliedesk_channels_update` | `colliedesk_channels_save` | with channel_id |
| `colliedesk_ai_triage_accept` | `colliedesk_ai_triage_decide` | action accept |
| `colliedesk_ai_triage_dismiss` | `colliedesk_ai_triage_decide` | action dismiss |
| `colliedesk_ai_triage_undo` | `colliedesk_ai_triage_decide` | action undo |
| `colliedesk_ai_source_consent_remove` | `colliedesk_ai_source_consent_set` | consent false (giving it: consent true) |
| `colliedesk_help_center_domain_remove` | `colliedesk_help_center_domain_set` | hostname null |

**MCP lists the daily inbox tools unless the connector URL asks for more.** `/mcp` now lists the 57
tools of the `inbox` toolset: conversations, replies, notes, drafts, customers, tags, saved replies to
use, reading the knowledge base and the first-run setup. The other areas are toolsets an app adds in
its URL, for example `https://<your-colliedesk>/mcp?toolsets=kb,help_center`; `?toolsets=all` lists
every tool. Schemas and permissions do not change, and a tool outside the listed
toolsets still answers a call by its name. After you upgrade, an app connected to `/mcp` (including
the Claude directory connector and the Claude Code and Cursor plugins on Colliedesk Cloud) lists fewer
tools: add `?toolsets=all`, or the toolsets it needs, to its URL to keep the full list. `colliedesk_whoami` names the toolsets and how to add one.
See [Toolsets](docs/user/mcp.md#toolsets).

**Breaking for self-hosting: Colliedesk needs PostgreSQL 19 or newer.** Releases after v1.0.1 do not
start on PostgreSQL 16, 17 or 18: `collie serve`, `collie migrate` and every other command that reads
or writes the database stop before they change anything, and the log names the version found, the
version needed and how to upgrade. Move a bundled database first with `upgrade-postgres.sh`: it dumps
the old volume, restores it into a new `postgres19-data` volume, switches `compose.yaml` and starts
Colliedesk; the old volume is kept and `sh upgrade-postgres.sh --rollback` goes back to it (with the
earlier release in `COLLIE_DESK_IMAGE`). The installer stops on a bundled database older than 19 and
names those commands. An external database must be upgraded the way its provider says. See
[PostgreSQL versions](docs/self-host/upgrade.md#postgresql-versions).

**Workspace host names: each workspace's desk runs on its own host.** With `HELP_CENTER_DOMAIN`
(for example `example.com`), the team works at `https://<slug>.example.com`: the app, its API and MCP
run there, and the help center moves to `https://<slug>.example.com/help` (its old addresses on that
host move there with a 301). A session belongs to the host that made it, and a workspace host acts for
its own workspace only. `APP_ORIGIN` keeps sign-up, finding your workspace and the fixed provider
callbacks; a browser signed in there continues on its workspace's host. Agent links (invites, emails,
payment returns) name the workspace host. Custom domains keep the help center at their root. Without
`HELP_CENTER_DOMAIN` nothing changes. See
[workspace host names](docs/self-host/running-behind-proxy.md#workspace-host-names).

**Operators: the reverse proxy must send the visitor's `Host` header.** The server now answers the app,
the API, MCP and attachments only when the `Host` of the request is `APP_ORIGIN`'s host, `localhost` or
an IP address (health checks, the proxy's certificate question). Every other host name gets the help
center, or the help center's 404. Caddy keeps the `Host` header by default. With nginx, set
`proxy_set_header Host $host;`; a proxy that rewrites it to an internal name such as `colliedesk:8080`
now gets 404 for everything. See [running behind a proxy](docs/self-host/running-behind-proxy.md#the-host-header).

**The workspace app can no longer be framed by another site.** Its pages send
`Content-Security-Policy: frame-ancestors 'self'`, `X-Frame-Options: SAMEORIGIN`, `X-Content-Type-Options: nosniff`
and `Referrer-Policy: strict-origin-when-cross-origin`, so no other origin can load a signed-in agent's inbox in a
hidden frame. Help centers and the chat widget keep their own framing rules.

API changes in the email view (the full notes will be on the releases page):

- `GET /contacts/{id}` no longer embeds `conversations` (an unpaged list). It returns
  `conversation_count`, `merged_into` and `merges`; read the history with `GET /conversations?contact={id}`.
  `Contact` has a new field, `merged_into_id`. Contact searches leave merged contacts out.
- `POST /conversations` takes an optional `body` (and `cc`, or `multipart/form-data` with files) to start
  the conversation by emailing the contact.

- `MessageOrigin.kind` in message responses has a new value, `automated_response`: an automatic reply that
  Freshdesk flagged. A client that rejects unknown enum values must accept it. Tickets imported before this
  change keep `incoming`; import them again to get the new value.
- `Attachment` has a new required boolean, `inline`: true when the file's bytes are embedded in the
  message's `body_html`. Existing attachments are `false`.
- For a signed-in person, `body_html` in `GET /conversations/{id}/messages` has its remote images rewritten
  to the new `GET /api/v1/mail-image` route; an agent token still reads the HTML as stored.
- `EmailChannel` has a new required field, `sender_name`: the name customers see in the From and
  Reply-To lines of every reply. `PUT /channels/email` takes it as an optional field (1 to 100
  characters, no control characters). The upgrade sets each existing channel to its workspace name, so
  mail does not change until an admin edits it; replies no longer use the workspace name.
- New route `PATCH /workspace/name` (admin) renames the workspace: 1 to 100 characters, no control
  characters. It does not change any email channel's `sender_name`.
- New operator command `collie email sender-name [--by <name>] <workspace slug> <name>` sets a sender
  name that the brand check of Colliedesk Cloud refuses through the API, for the brand's owner. It
  checks the name as the API does and skips only the brand check.
- New route `PUT /kb/order` (`send` tier; MCP `colliedesk_kb_order_set`) sets the order of the collections
  and articles directly under one parent; a list that is not exactly the parent's live children is 409
  `order_stale` with the current lists. Article answers have a new required field, `position`.
  `GET /kb/articles` takes `sort` (`recent` or `manual`); with `collection_id` and no `q` it now lists the
  collection's articles in their order (by title until ordered by hand) instead of most recently updated first.
- The help center can serve on a custom domain: `GET`, `PUT`, `DELETE /help-center/domain` and `POST
  /help-center/domain/check` (MCP `colliedesk_help_center_domain_get`, `_set`, `_check`, `_remove`).
  While it is active, `HelpCenter.url` and every article `url` name it, the slug addresses answer 301 to it,
  and `tls-ask` answers for it. The export's `help-center.ndjson` has `custom_domain`, `custom_domain_status`
  and `custom_domain_verified_at`. The `CNAME` target is the claim's own `hc-<claim>.<HELP_CENTER_DOMAIN>`;
  slugs of exactly that shape are reserved. An active domain that no check proves for 7 days goes back to
  `pending`, and another workspace that proves the host name while its records do not takes it over
  (`HelpCenterDomain.failing_since`, `pending_reason`). Checks are limited to 10 an hour per workspace.
- The help center theme takes `custom_css` (`PUT /help-center/theme`, `/check`, `/preview`; MCP
  `colliedesk_help_center_theme_update` and `_check`), served after the brand on every public page;
  CSS that could load anything is 422 `custom_css_refused` with its line and column. `HelpCenterTheme`
  answers have a new required field, `custom_css`, and the export's `help-center.ndjson` carries it.
  `PUT /help-center/theme` requires `custom_css` (null or `""` clears it): a save without it is 422
  `validation_failed` and an agent request without it is not filed, so an older client cannot clear it.
  The brand sheet's name is now `brand-<32 hex digits>.css`.
  Under a parent ordered by hand, `POST /kb/collections` without `position` or with 0 puts the collection
  last (an explicit 0 used to be kept); a created, moved, imported or restored article or collection goes last too.

## 0.0.1

First tagged release. Everything built so far:

- Passwordless sign-in with one-time pairing and invite links, revocable sessions, and cloud
  sign-in through Clerk on Colliedesk Cloud.
- Shared inbox: replies, private notes, status, priority, assignee, tags, search, bulk actions,
  saved replies, attachments (10 MiB per file, 10 files per message), live updates and browser
  notifications.
- Email channel: inbound and outbound mail, threading, spoof and loop protection.
- Freshdesk importer: tickets including archived ones, replies, notes, checksummed attachments,
  tags, contacts, companies, time entries and canned responses, with a reconcile report and undo.
- Team settings: invite, deactivate and reactivate agents.
- Workspace isolation, per-workspace timezone with per-agent override, full workspace export.
- One-command install with a signed container image. The installer now defaults to `latest`
  (the newest release) instead of `edge`.
- Colliedesk Cloud: 14-day free trial, Team and Founding plans; a workspace whose trial ended is
  locked and can still export everything.
