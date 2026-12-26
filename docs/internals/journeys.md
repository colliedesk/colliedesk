# Journeys

End-to-end tests of what people do in Colliedesk. They run the real server, CLI, PostgreSQL and a
browser; only external services are local stand-ins (Freshdesk API, identity provider JWKS, Mailpit as
the SMTP relay). The rules are in AGENTS.md (`## Journeys`). `corepack pnpm test` fails when a list
below and the tests carrying its tag in `web/e2e/` differ (`web/scripts/check-journeys.mjs`).

## Onboarding journeys

Customers leaving Freshdesk judge Colliedesk in their first hour. Tag `@onboarding`; CI jobs
`onboarding` and `install-smoke`.

- `self-host first run: fresh database, create-workspace, pairing link, empty inbox that explains the next step` (`web/e2e/onboarding-self-host.spec.ts`)
- `invite teammate: admin invites, teammate joins with the Agent role, admin revokes, revoked session refused` (`web/e2e/onboarding-invite.spec.ts`)
- `invite five teammates by email: each gets a working link, one joins, one is sent again` (`web/e2e/onboarding-invite.spec.ts`)
- `email channel: forwarded mail opens a conversation, the reply is delivered by SMTP with threading headers, the customer reply threads back` (`web/e2e/onboarding-email.spec.ts`)
- `freshdesk import: reconcile OK with exact counts, tickets searchable with original timestamps, undo removes exactly the import` (`web/e2e/onboarding-freshdesk-import.spec.ts`)
- `freshdesk import: an account without canned responses still migrates its tickets and says so` (`web/e2e/onboarding-freshdesk-import.spec.ts`)
- `freshdesk import: a wrong API key stops before writing anything and says why` (`web/e2e/onboarding-freshdesk-import.spec.ts`)
- `freshdesk import: an archive refused with 403 is reported UNVERIFIED, never OK` (`web/e2e/onboarding-freshdesk-import.spec.ts`)
- `drafts after an import: Knowledge gaps offers the import's most asked questions with their cost, a person chooses three and drafts them in one press, and nothing is published` (`web/e2e/kb-import-drafts.spec.ts`)
- `in-app freshdesk import: an admin reads the account, imports it in the background, reconcile OK with exact counts, and undoes it` (`web/e2e/onboarding-in-app-import.spec.ts`)
- `in-app freshdesk sync: changes made in Freshdesk come over, replies wait for I have switched, then the switch ends with reconcile OK` (`web/e2e/onboarding-in-app-import.spec.ts`)
- `cloud sign-in: a verified identity of an existing agent gets a Colliedesk session; every other token is refused` (`web/e2e/onboarding-cloud-sign-in.spec.ts`)
- `cloud signup: a verified identity starts a trial, the same email cannot start a second one, the expired trial is locked and still exports` (`web/e2e/onboarding-cloud-signup.spec.ts`)
- `start free trial: a person with two workspaces opens one or creates a new one, and is offered no second trial` (`web/e2e/onboarding-second-workspace.spec.ts`)
- `start free trial: a person with one workspace opens it or creates a new one, and is offered no second trial` (`web/e2e/onboarding-second-workspace.spec.ts`)
- `golden path: a new team signs up on the cloud, imports Freshdesk in the app, reconcile OK, answers its first conversation by email` (`web/e2e/onboarding-golden-path.spec.ts`; after the baseline, the first AI backtest of #99: drafts were off at the import, so it is run from Results, then its report and one conversation side by side)
- `link errors: expired, reused, revoked, mistyped, missing and another workspace's link explain themselves` (`web/e2e/onboarding-link-errors.spec.ts`)
- `test message: a new cloud workspace sends itself a test message from the empty inbox, answers it on the trial, and the reply is delivered` (`web/e2e/onboarding-test-message.spec.ts`)
- `check forwarding: the email to the support address comes back through the mailbox, and the step says that forwarding works` (`web/e2e/onboarding-test-message.spec.ts`)
- `operator console: the installer's operator link signs in, the operator sets SMTP and sends a test, the change applies without a restart, history restores the previous version` (`web/e2e/onboarding-operator-console.spec.ts`)
- `setup plan: sign-up answers shape the plan, import, invite, a saved reply and tags, the first answer, and the plan is complete` (`web/e2e/onboarding-setup-plan.spec.ts`)
- `Move my data for me asks tickets, renewal and what hurts most, and the request to support carries them` (`web/e2e/onboarding-setup-plan.spec.ts`)

Also: `tests/install-smoke.sh` (real `install.sh` with Docker against the image built from the
commit; the printed link must sign in) and `tests/install-test.sh` (installer with stubbed Docker).
Run the installer smoke locally:
`docker build -t colliedesk:smoke -f server/Dockerfile . && COLLIE_DESK_IMAGE=colliedesk:smoke sh tests/install-smoke.sh`.

## Daily-use journeys

What a team does every day after its first hour: answer and route conversations, find one again,
work together, keep the knowledge base. Tag `@journey`; CI job `e2e`.

- `redeems a CLI pairing link and completes the inbox workflow` (`web/e2e/inbox-workflow.spec.ts`)
- `a sandbox on one address: try a reply, reset, go back` (`web/e2e/sandbox.spec.ts`)
- `the sandbox has its own host, and the workspace is still signed in on the way back` (`web/e2e/sandbox.spec.ts`)
- `a tab left in the sandbox sends nothing once another tab went back` (`web/e2e/sandbox.spec.ts`)
- `a conversation opens at its newest message from the list, from its address and when another one is picked` (`web/e2e/thread-newest-message.spec.ts`)
- `an opened conversation takes the screen, and Back or the browser back returns to the list where it was` (`web/e2e/phone-thread.spec.ts`)
- `with no conversations on a phone, every choice of Filter, Views and Status can be reached, and a view saved` (`web/e2e/inbox-phone-menus.spec.ts`)
- `with one conversation on a phone, every choice of Filter, Views and Status can be reached, and a view saved` (`web/e2e/inbox-phone-menus.spec.ts`)
- `the open conversation stays on screen with its reply box while an action moves it out of the list` (`web/e2e/open-conversation-stays.spec.ts`)
- `send and resolve opens the next conversation in the same view; Undo, a kept draft, a full page and the last one` (`web/e2e/send-and-next.spec.ts`)
- `on a phone, Send and resolve opens the next conversation, the toast sits above the reply box, and Back returns to the list` (`web/e2e/send-and-next.spec.ts`)
- `trial: a reply that cannot go says why before it is written, a note goes, and the reply goes once the domain is verified` (`web/e2e/trial-reply-notice.spec.ts`)
- `trial on a phone: the reason a reply cannot go, the box and its button share the screen, and the reply goes once the domain is verified` (`web/e2e/trial-reply-notice.spec.ts`)
- `an unsent reply survives a reload and the browser Back, and is gone once sent` (`web/e2e/reply-draft-persists.spec.ts`)
- `selects conversations with the keyboard and resolves them in one action` (`web/e2e/bulk-actions.spec.ts`)
- `ticket fields: an admin adds a field needed to resolve, an agent is stopped at Resolve and at Send and resolve, fills it and resolves, and finds the conversation by its value` (`web/e2e/conversation-fields.spec.ts`)
- `bulk select at 1280, 1024, 768 and 390 px, with a mouse and a fingertip: nothing in the top bar overlaps, the workspace stays readable and the bulk bar never scrolls sideways` (`web/e2e/bulk-actions.spec.ts`)
- `two people on one conversation: who is writing, a warning before a second reply, and leaving` (`web/e2e/collision.spec.ts`)
- `time on a ticket: a customer gets a company, time is logged, edited, deleted and undone, and Reports totals it by company with its CSV` (`web/e2e/time-entries.spec.ts`; at 1280, then 390)
- `a private note asks a teammate with @: Mentions counts it, opening it marks it read, the writer sees it was seen` (`web/e2e/mentions.spec.ts`)
- `review: the rail counts the cards, a person opens one as a conversation, sets one aside and puts it back` (`web/e2e/review.spec.ts`)
- `search palette: from an open conversation, ⌘K and choosing another conversation (Recent or typed) opens it` (`web/e2e/frame-search-quick-start.spec.ts`)
- `a tab from before a deploy opens Mentions: the app loads again by itself at Mentions and shows it, with no error` (`web/e2e/stale-chunk-recovery.spec.ts`)
- `a chunk that still fails after that one reload is shown with Reload the page, and the app never reloads in a loop` (`web/e2e/stale-chunk-recovery.spec.ts`)
- `knowledge base: a collection, an article written in the Markdown editor with a pasted image, published, edited, restored from history, deleted and restored from the trash` (`web/e2e/knowledge-base.spec.ts`)
- `knowledge base out of date: an editor clears the flag of a published article and the box and the list mark go at once, without a reload` (`web/e2e/knowledge-base-out-of-date.spec.ts`)
- `knowledge base out of date on a phone: clearing the flag in Details takes the box away and keeps the sheet open with the focus in it` (`web/e2e/knowledge-base-out-of-date.spec.ts`)
- `knowledge base list: tags set in the editor, a hidden column stays hidden after a reload, and a saved view opens its filters again` (`web/e2e/knowledge-base-list.spec.ts`)
- `knowledge base Filters: a date group's title spans the menu and From and To share a row (1440 px)` (`web/e2e/knowledge-base-filters-layout.spec.ts`)
- `knowledge base Filters: a date group's title spans the menu and From and To share a row (390 px)` (`web/e2e/knowledge-base-filters-layout.spec.ts`)
- `knowledge base collections that fail to load: a phone says so in the place of the picker, and Try again brings the picker (390 px)` (`web/e2e/knowledge-base-collections-error.spec.ts`)
- `knowledge base collections that fail to load: a wide window says so once in the collections column, and Try again brings the tree (1280 px)` (`web/e2e/knowledge-base-collections-error.spec.ts`)
- `knowledge base search: the icon sits inside the field on Articles, Media and the media picker (1280 px)` (`web/e2e/knowledge-base-search-icon.spec.ts`)
- `knowledge base search: the icon sits inside the field on Articles, Media and the media picker (390 px)` (`web/e2e/knowledge-base-search-icon.spec.ts`)
- `knowledge base search: a typed query does not make Articles or Media scroll sideways (700 px)` (`web/e2e/knowledge-base-search-icon.spec.ts`)
- `knowledge base search: a typed query does not make Articles or Media scroll sideways (390 px)` (`web/e2e/knowledge-base-search-icon.spec.ts`)
- `kb article list: at desktop width with 1, 4 and 8 columns, with bulk select and in a collection's order view, the head lines up with the cells, the title keeps the free width, the open button stays on its row` (`web/e2e/knowledge-base-list-grid.spec.ts`)
- `kb article list: on a narrow window the head still lines up with the cells and the chosen columns give way in order` (`web/e2e/knowledge-base-list-grid.spec.ts`)
- `kb article list: on a phone the status shows beside the title whichever column the person put first` (`web/e2e/knowledge-base-list-grid.spec.ts`)
- `kb languages: at desktop width the articles of a language keep the title wide and the Translate button on its row` (`web/e2e/knowledge-base-list-grid.spec.ts`)
- `knowledge base review: the author sends a draft for review, the reviewer approves it from Reviews, the author publishes it` (`web/e2e/knowledge-base-review.spec.ts`)
- `knowledge base tab row at 390 px with texts waiting for me: Reviews shows with its count, no tab moves on a reload or a move inside the app, and the row fades at the edge with more` (`web/e2e/knowledge-base-tab-row.spec.ts`)
- `knowledge base tab row at 390 px with nothing that asks approval: Reviews does not show, no tab moves on a reload or a move inside the app, and the row fades at the edge with more` (`web/e2e/knowledge-base-tab-row.spec.ts`)
- `auto-answer in shadow: a person sends an automatic draft unchanged, the timeline says AI would have sent it, Settings shows the ready article, and Reports counts it and opens that conversation` (`web/e2e/ai-shadow-auto-answer.spec.ts`)
- `help center custom domain: an admin sets it in Settings, the DNS check makes it active, the help center serves on it and nothing else, the old address moves there, a check that finds the old helpdesk on it says so in the state and in view at 1440 and 375 px, and Remove reverses it` (`web/e2e/help-center-custom-domain.spec.ts`)
- `articles that lead to requests: a reader asks the help chat from an article's Still need help?, hands it to the team, and Results shows the article led to one request that opens the conversation` (`web/e2e/help-center-article-requests.spec.ts`)
- `auto-answer: an admin lets AI send; a held reply is stopped and sent by a person; the next one AI sends by email, and a person checks it right from the list to check; the customer says it did not help and the conversation goes back to a person, and Knowledge gaps has it for an article` (`web/e2e/ai-auto-send.spec.ts`)
- `ratings: an agent answers and resolves, an hour later the customer rates Bad with a comment from the email, and the team sees it on the conversation and in Reports` (`web/e2e/satisfaction.spec.ts`)
- `ratings on a help chat: an agent answers a visitor live and resolves while they are still on the page, the rating request still goes by email with its links, and the visitor rates Good` (`web/e2e/satisfaction.spec.ts`)
- `team report: a team lead reads the last 7 days per agent, opens one agent’s resolved conversations, comes back to the same days, reads the tags and downloads the CSV` (`web/e2e/team-report.spec.ts`; at 1280, then the same rows as cards at 390)
- `auto-answer check: imported history locks Auto until a check on past conversations; with none wrong Auto opens, and a newer check with one wrong keeps AI from sending and links the wrong answer` (`web/e2e/ai-auto-answer-replay.spec.ts`)
- `procedures: an admin writes one with a tool, tries it on past conversations, makes it live, and the next draft follows it and shows what it looked up` (`web/e2e/ai-procedures.spec.ts`)
- `live chat: a visitor asks for a person, an agent answers live in the inbox, the visitor leaves and the next reply arrives by email` (`web/e2e/live-chat.spec.ts`)
- `live chat on a trial: the reply in the chat is delivered, and the email after the visitor leaves is refused with the trial reason` (`web/e2e/live-chat.spec.ts`)
- `help chat goes live in one step: the admin opens Help chat, tests an answer with its source, turns it on, a customer is answered, Undo puts it all back, and the switch pauses it` (`web/e2e/help-chat-live.spec.ts`)
- `arrival rules: an admin adds a rule, mail from that domain arrives assigned, tagged and urgent with the rule named on its timeline; turned off, the next mail arrives untouched` (`web/e2e/arrival-rules.spec.ts`)
- `help center requests: an admin turns them on in one click, a customer submits with two files, confirms from the email and sees the trial team's reply in My requests; another browser sees nothing (1280 px)` (`web/e2e/help-center-request.spec.ts`)
- `help center requests on a phone: the same at 390 px, and no page scrolls sideways` (`web/e2e/help-center-request.spec.ts`)
- `requests avoided: a customer writing a request sees an article first, says it answered them, and Results and the article count one request avoided` (`web/e2e/requests-avoided.spec.ts`)
- `in your history: a trial reads its Freshdesk history in hours, opens what a number counts, keeps the workspace and starts the switch` (`web/e2e/results-history.spec.ts`; at 1280, then 390)
- `lookups: an admin connects an MCP server and allows one tool, a draft shows what was looked up, and when the server is down the draft says the lookup failed` (`web/e2e/ai-lookups.spec.ts`)
- `a group of three: the admin moves a conversation into Billing, and a person of Billing finds it and assigns it among the three` (`web/e2e/groups.spec.ts`)

## Agent journeys

The same daily work done by an AI agent through MCP, each in a budget of tool calls (#374).
`TestAgentJourneys` (`server/internal/mcpserver/agent_journeys_test.go`) runs a real MCP client against
the real server and PostgreSQL, with the narrowest token tier that can do the work and the default
toolset. The agent is a fixed script, not a model: it is given only what a person would say, takes every
id from an earlier answer, and follows the shortest path the tool descriptions allow. Each journey also
seeds a second workspace with rows that would fit better, and asserts they are never seen or changed.

- `triage` (3 calls, draft token; given a tag): find the oldest open unassigned conversation, read it with its customer, tag it and assign it to me.
- `answer` (5 calls, send token; given a code like #3): find it, read it, search the knowledge base, read the article, send the reply and resolve.
- `follow_up` (5 calls with two conversations due, send token; given 3 days): list pending conversations waiting on the customer for more than 3 days, read each and send a reminder that keeps it pending.
- `report` (2 calls, read token, `?toolsets=workspace`; given "today"): read the workspace timezone, then the team report for today, created and resolved per tag.
- `sandbox_reply` (4 calls, a token made in the sandbox): learn that it is a sandbox, find the urgent open conversation, read it, reply and see the reply was only simulated.
- `freshdesk_workflow` (7 calls, send token; given a tag): take the open ticket with the tag, read it, read the refund policy, leave a note, tag it, make it urgent and mine, answer and keep it pending. It is the example on `docs/user/freshdesk-mcp-map.md`, and fails when the page shows other calls (#375).
- `log_time` (3 calls, draft token; given a code and the minutes): find the conversation, log the time, give this period's time per company (#119).
- `resolve_with_fields` (2 calls, draft token; given a conversation): resolve it, be told which required field is empty and what it takes, send the value with the resolve (#443).
- `invite_team` (1 call, an admin token; given five addresses): invite them all, each with their own outcome (#444).
- `group_queue` (2 calls, draft token; given a group's name): find the oldest open conversation of the group that nobody owns, take it (#442).

The budgets are in `server/internal/mcpserver/testdata/agent-journeys.json`. A journey must make exactly
its budget, counted by the test and by the server's `mcp tool call` log lines. When a tool or field saves a
call, lower the budget in the same PR. A budget is never raised and a journey never dropped or renamed:
`.github/scripts/agent-journey-budget-check.py` fails the pull request (job `roadmap`). Calls that could be
saved next: `latest_reply_number` on an inbox row (one call per follow-up), and a `today` period for
`colliedesk_results_report`. Run them:
`cd server && TEST_DATABASE_URL=… go test ./internal/mcpserver/ -run TestAgentJourneys`.

## Running them

Ports, databases and temp files derive from the checkout path (`web/e2e/support/checkout.ts`), so two
checkouts can run them at once; `COLLIEDESK_E2E_PORT_BASE` overrides the ports. Each test server
(main, mail, cloud) runs on a new database of its own, named after `TEST_DATABASE_URL`'s.
