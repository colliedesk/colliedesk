---
title: Colliedesk 1.0.0 is generally available
summary: From 1.0.0, versions follow Semantic Versioning, with a live status page, continuous backups and a written list of what general availability guarantees.
areas: [account, self-hosting]
stage: ga
prs: []
guid: colliedesk-v1.0.0
---

Colliedesk is generally available. From this release on, versions follow Semantic Versioning: a breaking change to the API, the CLI or the export format comes only in a new major version. [What general availability guarantees](https://github.com/colliedesk/colliedesk/blob/main/docs/general-availability.md) is written down: upgrades keep your data, full export at any time, and how Colliedesk Cloud is backed up and restored.

- **Live status.** [status.colliedesk.com](https://status.colliedesk.com) shows the app and API, help centers, incoming email and outgoing email, checked from several regions outside our servers.
- **Backups.** Every change to a Cloud database is copied continuously, encrypted, to a second data centre in the EU; we test a restore every week.
- **Terms.** The Availability section describes the status page and the backups. A written uptime commitment for paid plans will be added there and noted here.

Release notes for each version: [GitHub releases](https://github.com/colliedesk/colliedesk/releases).
