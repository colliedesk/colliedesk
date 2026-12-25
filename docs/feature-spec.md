# Colliedesk feature spec

Status: v0.1 scope defined 2026-10-14; generally available from release 1.0.0. Owner: HC Labs.

## Product

Open-source helpdesk (AGPL-3.0) for small support teams (1–10 agents: MSPs, IT teams, customer
support) leaving Freshdesk. Hosted cloud is the paid product; self-hosting is free.

Positioning: "Leave Freshdesk with all your data. AI that actually answers tickets is included,
not an add-on. Flat price, no per-agent fees."

## Market

International from day one. Target customers are in the US, EU, UK and Australia, not Vietnam.
- English is the default and only UI language in v0.1, but every UI string goes through one
  messages module so more locales can be added without touching components.
- Each workspace has an IANA timezone (default `UTC`) and each agent may override it. The server
  stores and returns UTC; the UI formats dates with `Intl` in the agent's effective timezone.
- No country-specific defaults (currency, phone format, timezone, holidays) in code.
- Data residency: hosted regions will be US and EU; nothing in the design may assume one region.

## Learning from other projects

Feature ideas may come from other helpdesks (Freshdesk, Zendesk, Help Scout, open-source ones):
their product descriptions and, for open-source ones, their source code. Ideas only: never copy,
translate or port code line by line from a copyleft-licensed project or from code under a
non-open-source license. Everything here is written from this spec. The rule is in AGENTS.md
("Learning from other projects").

## Authentication (modelled on T3 Code's environment auth)

Reference: T3 Code (MIT, github.com/pingdotgg/t3code), `docs/internals/environment-auth.md` and
`docs/user/remote-access.md`. T3 Code is MIT-licensed, so studying it is fine; any code copied from
it must keep its MIT notice in `THIRD-PARTY-NOTICES.md`.

1. **No passwords.** Nobody sets or types a password in Colliedesk.
2. **Bootstrap like `t3 pair`.** `collie create-workspace --name <n> --admin-email <e>` prints a
   one-time pairing URL. `collie pair --workspace <slug> --email <e>` prints a fresh one for an
   existing agent (new device or lost session). Links are single use, expire after 15 minutes (an invite of someone
   with no account: 7 days) and
   are stored only as a SHA-256 hash; the raw link is shown once, at creation.
3. **Invites carry roles.** Someone with `team:invite` creates an invite link that gives one or more
   roles, each holding only permissions they hold themselves; the person gets them on joining, added
   to any they hold. Up to 50 people are invited at once; Colliedesk emails each their link, or the
   inviter passes the links on. The invite list shows metadata (who, roles, expiry, used or not), never the secret.
4. **Sessions.** Redeeming a link creates a session: an HttpOnly, Secure, SameSite=Lax cookie for
   browsers, or a bearer token for API and CLI clients. Sessions are stored hashed with a label
   (browser/OS), created and last-seen times, 30-day sliding expiry, and can be revoked. A
   **Sessions** settings page lists the agent's own sessions (with `team:revoke`: the whole workspace) with
   Revoke. A rejected credential never falls back to another credential. An **agent token** is a
   session for an AI agent that follows one of its person's roles or holds a fixed list of their
   permissions, never more than the person holds now: bearer only (`cdk_agent_` prefix), checked on
   every route, 30-day sliding expiry and a one-year limit from creation (`docs/internals/auth.md`).
5. **Every route declares its permission.** Permissions are `resource:action` (62, listed in
   `docs/user/roles-and-permissions.md`); a role is a set of them, and a person holds one or more roles.
   `channels:inbound` marks channel routes authenticated by a channel secret instead of a session. A test
   enumerates every registered API route and fails if one has no declared permission.
6. **Later.** Email magic link (with the email channel). **Cloud sign-in through Clerk** (shipped):
   Clerk authenticates the account (Google, Microsoft, email, MFA; SAML when an enterprise needs it),
   then the Colliedesk server mints a one-time link that is redeemed for an ordinary Colliedesk session.
   Clerk never holds a Colliedesk session; self-hosted installs do not use Clerk at all; MCP clients sign in through OAuth authorization code + PKCE and receive either a
   read-only grant or an operate grant (later).

## Engineering principles (learned from T3 Code)

- **One contract.** Everything that crosses the wire is defined once in `contracts/openapi.yaml`.
  Server tests validate responses against it; web types are generated from it
  (`openapi-typescript`). A CI step fails when generated types are stale.
- **Reverse states.** Every way in has a way out and a way to see it: close/reopen, assign/unassign,
  add/remove tag, invite/revoke, sign in/revoke session.
- **Docs record decisions and traps**, not what the code already says (`docs/internals/`).
- **UI:** dense, keyboard-first, desktop-first. Layout: conversation list on the left, timeline in the
  middle, composer at the bottom, details on the right; visible focus; every action reachable by
  keyboard.

## Capability map (target product)

| Area | Capability | Milestone |
|---|---|---|
| Workspaces | Multi-tenant; every row scoped by `workspace_id`; no cross-workspace reads; admin sets workspace IANA timezone, each agent may set an override (validated IANA names) | 1.0 |
| Agents | Passwordless sign-in by one-time pairing/invite links (see Authentication), roles `admin` / `agent`, session list with revoke | 1.0 |
| Contacts | Customer records (name, email), conversation history per contact | 1.0 |
| Conversations | Subject, status (open, pending, resolved, closed), priority, assignee, tags (agents create, rename and delete tags) | 1.0 |
| Messages | Outgoing reply and private note; Markdown body; ordered timeline. Incoming messages arrive with the email channel | 1.0 |
| Inbox views | Filter by status, assignee (me / unassigned / anyone), tag; text search on subject and body | 1.0 |
| Email channel | Inbound via provider webhook, outbound SMTP/API, Message-ID threading, spoof and loop protection | 1.0 |
| Freshdesk import | Tickets, replies, notes, attachments (checksummed), tags, contacts, reconcile report | 1.0 |
| AI included | Draft reply and triage from past replies and knowledge base; auto-answer repetitive tickets; usage metering | AI included |
| Knowledge base | Articles, collections, media library, public help center, Freshdesk solutions import, article links in replies | 1.0 |
| Automation | Rules on conversation events (assign, tag, set status), macros (saved replies + actions) | later |
| SLA | First-response and resolution targets, business hours, breach alerts | later |
| Time tracking | Time entries per conversation, CSV export (MSP need) | later |
| CSAT | Rating after resolve, one click by email, on the conversation and per agent in Reports (`docs/user/satisfaction.md`) | 1.x |
| Reports per agent | Response/resolution times, volume per agent and tag ([#121](https://github.com/colliedesk/colliedesk/issues/121)) | later |
| Live chat widget | Embeddable website chat into the same inbox: Answer live on a help chat, replies into the open chat, email when the visitor leaves (`docs/user/help-chat.md`) | shipped |
| MCP + Agent Skills | Agents (Claude, Codex) work the queue through MCP with tokens that hold the permissions their person chose: `/mcp` serves read and triage tools (`docs/user/mcp.md`); every inbox action available to them later | 1.0 (MCP read and triage tools), AI included (skills, drafts) |
| Billing | 14-day free trial, then a Polar subscription; an expired workspace is locked (sign in, pay, export only) | cloud only |

## v0.1 acceptance

1. An admin creates a workspace and its first admin agent from the CLI.
2. An agent logs in, sees the inbox, filters it, opens a conversation, reads the timeline,
   replies, adds a private note, changes status, assignee and tags.
3. An agent of workspace A can never read or change data of workspace B (tested at the API).
4. `make test` runs Go tests against a real PostgreSQL and web unit tests; `make build`
   produces the server binary and the web bundle.
