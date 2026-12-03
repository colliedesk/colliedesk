---
title: Self-hosted servers answer health checks at /livez and /readyz
summary: A load balancer or uptime monitor can ask whether the server answers and whether its database is ready.
areas: [self-hosting]
docs: [../self-host/running-behind-proxy.md]
prs: [552]
---

`/readyz` answers 503 when the database does not answer or a migration is missing. `/livez` checks only that the process answers. See [running behind a proxy](../self-host/running-behind-proxy.md).
