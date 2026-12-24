# Let a coding agent investigate your server

Something is wrong on a Colliedesk server you run yourself, and you would rather not collect versions,
logs and settings by hand. A coding agent such as Claude Code or Codex can look at the machine, find
the likely cause and write the issue for you. You approve what it does and what it sends.

On Colliedesk Cloud there is no server for you to look at: use [Report a problem](problem-reports.md).

## Ask your agent

Open the agent on the server, or on a computer that reaches it, and give it this:

> Follow https://github.com/colliedesk/colliedesk/blob/main/.github/triage/PLAYBOOK.md to find out
> what is wrong with my Colliedesk install.

It asks what happened first. The commands it runs are in
[Troubleshooting](../self-host/troubleshooting.md#let-a-coding-agent-investigate).

## What you approve

- Each change to your server, one at a time. It changes nothing by itself.
- The whole text of the issue and its title, before it is created. The issue is **public**.

## What the context file holds

The agent reads a file that `collie triage` writes:

- the Colliedesk version and the image's digest;
- whether the address is `localhost`, private or public, and whether the database is the bundled one;
- which containers run, whether the server and database answer, and pending migrations;
- whether the mail server accepts a sign-in (no message is sent), and how much mail waits or failed;
- the warnings and errors of the server log, **rebuilt**: only the words Colliedesk itself writes,
  numbers, which part of the app was asked (without its ids) and kinds of failure such as
  `connection refused`.

It never holds a password or key, a host name or address, a workspace, person or customer, or the
text of a message. A value it does not know is left out. Read it before you let anything leave your
machine: it is a text file you can open.

## For developers and AI agents

`collie triage` has no API route or MCP tool: it runs on the server, and is most needed when the
server is down.
