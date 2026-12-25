---
title: Self-hosting needs PostgreSQL 19 or newer
summary: A self-hosted server stops on a PostgreSQL older than 19, and upgrade-postgres.sh moves a bundled database to 19 with a way back.
areas: [self-hosting]
stage: breaking
docs: [../self-host/upgrade.md]
prs: [711, 713, 720, 724]
---

Releases after v1.0.1 do not start on PostgreSQL 16, 17 or 18. Every command that reads or writes the database stops before it changes anything, and the log names the version found, the version needed and how to upgrade.

- Move a bundled database with `upgrade-postgres.sh`. It dumps the old volume, restores it into a new `postgres19-data` volume and starts Colliedesk. The old volume is kept.
- `sh upgrade-postgres.sh --rollback` goes back to the old volume, with the earlier release.
- Upgrade an external database the way its provider says.

Colliedesk Cloud needs nothing from you. See [PostgreSQL versions](../self-host/upgrade.md#postgresql-versions).
