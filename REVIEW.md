# Reviewing a pull request

The worst a bug can do here is one of five things: show or write one workspace's data in another
(or one help center's, or one customer's, in another); send mail to people who should not get it;
leave a workspace on the wrong plan, so a paying team is locked or its seats are paused; lose what
an import, an undo, a migration or an upgrade should have kept; or let a token read or change more
than its permissions allow. A finding of one of these kinds is always Important, however unlikely
the path looks. `AGENTS.md` holds the rules for writing code; this file is only about reviewing it.

## Rules

- A claim about behaviour names the file and the line that show it. Without them, read the code
  again or drop the claim.
- When a bug is one case of a pattern, say so and list the other places, so every case is fixed
  and not only the one in the diff.
- When the public help center or help chat changes, check that knowledge base reads and writes
  scoped to a help center run as the help center reader. A public-site store method on the app
  role needs its reason in `appRoleStoreMethods` and in the table of reviewed routes in
  `docs/internals/workspace-isolation.md`; a new row there is a security review, not a detail.
- When contact matching or merging changes, check that an address nobody verified, such as one
  typed in a chat, never changes where a contact's replies go and never merges a contact away.
- When outbound mail, its limits or its delivery events change, check that every person a reply
  reaches is counted (the contact and each Cc), and that a bounce event fails only the reply it
  names, once, also when the relay sends the event again.
- When the billing webhook or plan access changes, check a redelivered event, an older event
  that arrives late, and two subscriptions on one workspace; check that the web app judges a
  plan from the same facts as the server.
- When an API answer or an MCP tool gains a field, check that field against what the token may
  read, not only the route's permission; check that a call refused halfway saves nothing.
- When an import, its rerun or its undo changes, check that it keeps what a person changed or
  put to use after the import (an edited translation, a help center a channel now serves).
- Skip `go.sum`, `web/pnpm-lock.yaml`, `web/src/api/generated.ts` (`check:api` rebuilds it) and
  `connect-snippets.generated.ts` (`TestGeneratedDocsMatchTheCatalog`). Skip what
  the `ci-ok` jobs already decide: `gofmt`, `go vet`, `migration-check` (pairs, names, an edited
  applied migration), the web type check with its API contract check, the bundle size budget,
  the upgrade test from the previous release (no row or file lost), the dependency scan, and
  the product name and private terms checks. Report these only when the check itself is wrong.
- Style and naming are a Nit. Report five Nits at most, the ones a reader would trip on.
