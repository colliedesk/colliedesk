# Roadmap

We share what we are building and in what order. Dates are targets, not promises.
Feature details live in [docs/feature-spec.md](docs/feature-spec.md). Releases are listed in the
[changelog](CHANGELOG.md).

## Now: generally available (1.x)

Released from `1.0.0` under Semantic Versioning and running on Colliedesk Cloud. Upgrades keep your
data; [what general availability guarantees](docs/general-availability.md) covers export, backups,
uptime and self-hosted installs.

- Passwordless sign-in: one-time pairing and invite links, role ceilings, revocable sessions;
  cloud sign-in through Clerk.
- Shared inbox: replies, private notes, status, priority, assignee, tags, search, pagination,
  bulk actions, saved replies, attachments, Cc on replies, live updates and browser notifications.
- **New conversation from the inbox**: email a contact first, and see a contact's history with
  merged duplicates.
- **Email channel**: inbound and outbound, threading, spoof and loop protection.
- **Freshdesk importer**: tickets (including archived), replies, notes, attachments
  (checksummed), tags, contacts, companies, time entries and canned responses, with a reconcile
  report. In the app or from the command line; in the app, recent tickets come first and the
  Freshdesk agents can be invited and linked.
- **Help Scout importer**: conversations of one inbox, replies, notes, attachments (checksummed),
  inline images, tags and customers, with a reconcile report and undo.
- **Knowledge base and public help center**: Markdown articles in collections with history and a
  trash, a media library with images and videos, a public help center that works without scripts,
  your Freshdesk solution articles imported, and article links in replies. Articles end with a
  helpful vote, a still-need-help step and related articles.
- Team settings: invite, deactivate and reactivate agents.
- **MCP server** so your AI agent (Claude, Codex, Cursor) can work the queue: search, read and
  triage conversations, add private notes, draft and send replies. An agent token follows a role or
  holds a fixed list of permissions, never more than its maker holds. Without the permission to
  send, its replies stay drafts until a person sends them.
- Workspace isolation, per-workspace timezone with per-agent override, full workspace export.
- A sandbox workspace with sample conversations, where replies look sent and reach nobody, for trying an
  AI agent safely.
- **One-command install** and a signed container image.
- **Tested upgrades**: every release is upgraded from the previous one on real-shaped data before it
  ships, with an upgrade guide, rollback from a backup and a one-workspace restore.
- **Colliedesk Cloud**: 14-day free trial, then Team or Founding; a workspace whose trial ended is
  locked and can still export everything.
- **AI included**: reply drafts and triage suggestions from your own knowledge base and solved
  tickets, with their sources shown; your own provider key or the server's; optionally a draft for
  every customer message and suggestions that apply themselves (with Undo). AI sends a reply by itself
  only where an admin turned on Auto, and only from articles that earned it.
- **Customer data in drafts**: reply drafts look up plans, orders or invoices through your own MCP
  servers, only with the read-only tools you allow; a draft that looked something up is always sent by a
  person.
- **Procedures for reply drafts**: write once how your team handles a kind of request, or let AI
  suggest some from your resolved conversations; try it on past
  conversations, and drafts follow the one that fits, with only the tools it names; a person sends every
  reply that follows one.
- **Auto-answer**: off until an admin turns it on; AI sends a reply by itself only from articles whose
  drafts a person sent as written 10 times and, with imported history, after a check on past
  conversations found none wrong; every reply waits 5 minutes with Stop, is checked by a person at
  first, and tells the customer how to reach a person.
- **Help chat**: an AI on your help center (its chat page, every article, and your own site) that
  answers customers only from your published articles, shows its sources, and hands the chat to
  your team as a conversation; with its own monthly limit and every transcript kept for the team.
- **Results**: your numbers in Colliedesk next to the history you imported from Freshdesk (first
  response, time to resolve, reopens, volume, AI drafts), each opening the conversations it counts,
  with a share link and a weekly email to admins.
- **No Colliedesk branding on anything your customers see**: emails, help center, help chat and
  rating page. [What your customers see](docs/user/workspace.md#what-your-customers-see) lists the
  addresses on Colliedesk Cloud that can still show it.
- **Time logging**: log minutes on a conversation, billable or not, and see and export the time of a
  period per company.
- **Conversation fields**: text, number, dropdown and date fields on every conversation, needed to
  resolve if you say so, filtered in saved views, and brought over from Freshdesk with their values.
- **Groups**: Billing, Technical and other parts of the team each get their own queue, in the sidebar,
  filters and rules, and brought over from Freshdesk with their people.

## Next

- Connect a Gmail / Google Workspace or Microsoft 365 mailbox with one click (OAuth); replies
  leave from your own address. Forwarding keeps working ([#95](https://github.com/colliedesk/colliedesk/issues/95)).
- A first team that moved from Freshdesk and works in Colliedesk every day.

## Then: AI included

- Usage metering; bring your own AI key.

## Later

- Slack notifications ([#102](https://github.com/colliedesk/colliedesk/issues/102)).
- Procedures, further: steps that change data waiting for a person's approval, and replies AI may send by itself under one ([#825](https://github.com/colliedesk/colliedesk/issues/825)).
- Importer for Zendesk ([#122](https://github.com/colliedesk/colliedesk/issues/122)).

How items get here: ideas start in [Discussions → Ideas](https://github.com/colliedesk/colliedesk/discussions/categories/ideas),
where upvotes show how many teams need them. An idea we agree with becomes an issue labelled
`accepted`; when we commit to it, it is labelled `planned` and listed under Next or Then. A CI check
keeps this page in step with those labels.

Have a need that is not here? Share it in [Ideas](https://github.com/colliedesk/colliedesk/discussions/categories/ideas).
