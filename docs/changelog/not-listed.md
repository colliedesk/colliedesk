# Not listed

Pull requests merged from 2026-11-09 to 2026-12-20 that have no changelog entry, and why.

| PR | Title | Why not listed |
|---|---|---|
| [#439](https://github.com/colliedesk/colliedesk/pull/439) | README links to the compare, pricing, migration and self-hosting pages | docs only |
| [#502](https://github.com/colliedesk/colliedesk/pull/502) | OAuth discovery links the MCP docs page instead of a 404 | fix to the OAuth metadata links, nothing to act on |
| [#503](https://github.com/colliedesk/colliedesk/pull/503) | chore(mcp): list an icon in the MCP Registry and show the mcptry badge | listing in the MCP Registry |
| [#504](https://github.com/colliedesk/colliedesk/pull/504) | Docs: connect Colliedesk from the Claude directory | docs only |
| [#508](https://github.com/colliedesk/colliedesk/pull/508) | Drop test databases that killed test runs left behind | test |
| [#513](https://github.com/colliedesk/colliedesk/pull/513) | feat(signup): keep the site that linked to the sign-in page with a cloud trial | internal: trial attribution |
| [#518](https://github.com/colliedesk/colliedesk/pull/518) | A help chat question reaches the AI provider 20 ms sooner | speed, nothing to act on |
| [#521](https://github.com/colliedesk/colliedesk/pull/521) | Trial offers: an operator sends a one-time link, and an admin who accepts it gets 14 more days | internal: a trial extension our team sends by hand, nothing to turn on |
| [#523](https://github.com/colliedesk/colliedesk/pull/523) | build: use the default Go cache and module paths in make targets | build |
| [#534](https://github.com/colliedesk/colliedesk/pull/534) | No page of the app goes blank while it loads, and links load their page ahead | speed, nothing to act on |
| [#537](https://github.com/colliedesk/colliedesk/pull/537) | MCP tool hints follow what their routes do | internal: MCP tool hints |
| [#549](https://github.com/colliedesk/colliedesk/pull/549) | Log MCP requests with a request id, like API requests | internal: server logs |
| [#555](https://github.com/colliedesk/colliedesk/pull/555) | Allow reading other projects' source for ideas; never copy their code | docs only |
| [#557](https://github.com/colliedesk/colliedesk/pull/557) | Log one line per MCP tool call with workspace, tool and outcome | internal: server logs |
| [#558](https://github.com/colliedesk/colliedesk/pull/558) | Telemetry: say which trials came through an AI app's connector, and whether email really reaches each workspace | internal: telemetry |
| [#559](https://github.com/colliedesk/colliedesk/pull/559) | CI: pin Postgres to 17.11, the version Colliedesk Cloud runs | CI |
| [#570](https://github.com/colliedesk/colliedesk/pull/570) | ci(pr-body): refuse descriptions that retell review rounds | CI |
| [#571](https://github.com/colliedesk/colliedesk/pull/571) | ci(agent-context): refuse pull requests that grow AGENTS.md or CLAUDE.md | CI |
| [#588](https://github.com/colliedesk/colliedesk/pull/588) | The quiet-copy list may hold 81 lines, down from 244 | internal: copy check |
| [#596](https://github.com/colliedesk/colliedesk/pull/596) | The e2e identity provider answers whatever the test workers are doing | test |
| [#597](https://github.com/colliedesk/colliedesk/pull/597) | Record each MCP tool call of a workspace in the Cloud usage funnel | internal: usage telemetry |
| [#603](https://github.com/colliedesk/colliedesk/pull/603) | Run the core journeys on Firefox and WebKit daily; keep the Tags menu open after Create tag in Firefox | test |
| [#604](https://github.com/colliedesk/colliedesk/pull/604) | Record workspace milestones once in an append-only log | internal: telemetry |
| [#624](https://github.com/colliedesk/colliedesk/pull/624) | Move the Go module to the repository root so the server embeds the user guides directly | internal: refactor |
| [#625](https://github.com/colliedesk/colliedesk/pull/625) | Keep latency gates measuring the code, not the runner | test |
| [#626](https://github.com/colliedesk/colliedesk/pull/626) | test(e2e): check that the setup step's requests leave together by their order, not the clock | test |
| [#628](https://github.com/colliedesk/colliedesk/pull/628) | Inbox fixes: mentions, live list, details errors, filter menu | fixes to the inbox |
| [#640](https://github.com/colliedesk/colliedesk/pull/640) | docs(user): group the guides by task and retire the agent requests page | docs only |
| [#644](https://github.com/colliedesk/colliedesk/pull/644) | Inbox: the open conversation no longer blanks out when a reply or a change moves it out of the list | fix to the inbox |
| [#645](https://github.com/colliedesk/colliedesk/pull/645) | Roles: a role's live tokens and invites are counted with the server clock (fixes a test that started failing on 16 Nov) | test |
| [#646](https://github.com/colliedesk/colliedesk/pull/646) | docs: keep API and MCP detail in a closing section of each user guide | docs only |
| [#656](https://github.com/colliedesk/colliedesk/pull/656) | docs(design): keys and paper on colliedesk.com | docs only |
| [#658](https://github.com/colliedesk/colliedesk/pull/658) | feat(signup): record the AI app that started a sign-up | internal: trial attribution |
| [#659](https://github.com/colliedesk/colliedesk/pull/659) | Docs: recipes for AI agents at work | docs only |
| [#660](https://github.com/colliedesk/colliedesk/pull/660) | MCP task eval: measure how a model finishes support tasks through MCP | internal: eval |
| [#663](https://github.com/colliedesk/colliedesk/pull/663) | Task eval: three Haiku rounds per build, and what the search and hint changes did | internal: eval |
| [#666](https://github.com/colliedesk/colliedesk/pull/666) | docs(mcp): interleaved Haiku rounds for the query name and the argument hints | internal: eval |
| [#671](https://github.com/colliedesk/colliedesk/pull/671) | Ask the trial question from the trial strip instead of a card in the inbox | internal: our feedback question to teams in a trial |
| [#682](https://github.com/colliedesk/colliedesk/pull/682) | fix(ci): show docker compose up output when the compose smoke fails | CI |
| [#683](https://github.com/colliedesk/colliedesk/pull/683) | ci: split e2e shards by whole files and measured time | CI |
| [#684](https://github.com/colliedesk/colliedesk/pull/684) | test(e2e): stop waiting for product timers on the wall clock | test |
| [#688](https://github.com/colliedesk/colliedesk/pull/688) | Keep the sweep test's databases out of other packages' sweeps | test |
| [#690](https://github.com/colliedesk/colliedesk/pull/690) | chore(db): run CI and the dev stack on PostgreSQL 19.0 | CI |
| [#691](https://github.com/colliedesk/colliedesk/pull/691) | ci: refresh the Go test timings and fail when they go stale | CI |
| [#693](https://github.com/colliedesk/colliedesk/pull/693) | ci: run web unit tests as two Vitest shards and refresh e2e timings | CI |
| [#696](https://github.com/colliedesk/colliedesk/pull/696) | ci: run the type check and go vet after web and Go tests, off the last e2e shard | CI |
| [#697](https://github.com/colliedesk/colliedesk/pull/697) | perf(web): cache hashed assets for a year and revalidate the page | speed, nothing to act on |
| [#698](https://github.com/colliedesk/colliedesk/pull/698) | ci(e2e): run the prebuilt test-server binaries instead of go run | CI |
| [#699](https://github.com/colliedesk/colliedesk/pull/699) | ci: build the e2e test servers without cgo so main's Go cache fits Ubuntu 24.04 | CI |
| [#701](https://github.com/colliedesk/colliedesk/pull/701) | docs(ci): cgo-on cache reported packages stale, not compiled; measure the cgo-off cache | docs only |
| [#702](https://github.com/colliedesk/colliedesk/pull/702) | ci: refresh e2e shard timings and drop the last-shard delay | CI |
| [#706](https://github.com/colliedesk/colliedesk/pull/706) | feat(mcp): list each shared output shape once | internal: MCP tool list size |
| [#708](https://github.com/colliedesk/colliedesk/pull/708) | Read new mail of a connected Gmail inbox (off until the operator turns it on) | off on Colliedesk Cloud until Google approves it |
| [#710](https://github.com/colliedesk/colliedesk/pull/710) | ci: run every migration on PostgreSQL 16 and 17, the oldest supported majors | CI |
| [#712](https://github.com/colliedesk/colliedesk/pull/712) | CI: run the PostgreSQL 16 and 17 checks in three processes, within the job time budget | CI |
| [#716](https://github.com/colliedesk/colliedesk/pull/716) | Boot the image test on the PostgreSQL the installer pins | test |
| [#725](https://github.com/colliedesk/colliedesk/pull/725) | Find-or-create in one statement with ON CONFLICT DO SELECT | internal: refactor |
| [#726](https://github.com/colliedesk/colliedesk/pull/726) | Secure a new table with one call, and stop the app role deleting history and roles | internal: database policies |
| [#729](https://github.com/colliedesk/colliedesk/pull/729) | fix(database): let a workspace whose articles list files be deleted | fix to workspace deletion |
| [#730](https://github.com/colliedesk/colliedesk/pull/730) | Migrations are easy to read, and migration-check keeps them that way | internal: migration layout |
| [#735](https://github.com/colliedesk/colliedesk/pull/735) | refactor(migrations): readable layout for the knowledge base tags, author change and saved view area | internal: migration layout |
| [#736](https://github.com/colliedesk/colliedesk/pull/736) | Score how close a copied help center is to the old one | internal: tooling |
| [#743](https://github.com/colliedesk/colliedesk/pull/743) | Check a list of daily-use journeys like the onboarding ones | test |
| [#744](https://github.com/colliedesk/colliedesk/pull/744) | fix(inbox): the search palette opens the conversation chosen while another one is open | fix to the search palette |
| [#760](https://github.com/colliedesk/colliedesk/pull/760) | fix(kb): fit the default columns in a collection's order view | fix to the article list |
| [#779](https://github.com/colliedesk/colliedesk/pull/779) | Switch workspace from a dialog in the account menu, and a clearer sign-in workspace chooser | refinement of workspace switching |
| [#781](https://github.com/colliedesk/colliedesk/pull/781) | Knowledge base Filters: group titles span the menu, From and To dates share one row | fix to the article list filters |
| [#782](https://github.com/colliedesk/colliedesk/pull/782) | A page opened in a tab from before a deploy loads the app again by itself instead of "could not be loaded" | fix to loading after an update |
| [#783](https://github.com/colliedesk/colliedesk/pull/783) | One checkbox for the whole app, drawn the same on every browser and theme | visual polish, nothing to act on |
| [#802](https://github.com/colliedesk/colliedesk/pull/802) | Autofix: coming back from installing the GitHub App opens Settings → Autofix, not Page not found | fix to Autofix, which is in preview |
| [#808](https://github.com/colliedesk/colliedesk/pull/808) | Offer Solo to a one-person workspace while Founding is open | pricing offer |
| [#826](https://github.com/colliedesk/colliedesk/pull/826) | docs(roadmap): list procedures with allowed tools under Later | docs only |
| [#827](https://github.com/colliedesk/colliedesk/pull/827) | docs(readme): say AI reply drafts are included, not ticket answering | docs only |
| [#828](https://github.com/colliedesk/colliedesk/pull/828) | Load the sign-in page from its own chunk | speed, nothing to act on |
| [#844](https://github.com/colliedesk/colliedesk/pull/844) | Inline images in a received email stay within their size limit | fix to inbound email limits |
| [#845](https://github.com/colliedesk/colliedesk/pull/845) | A live chat email never moves an existing customer to another contact | fix to live chat contacts |
| [#846](https://github.com/colliedesk/colliedesk/pull/846) | Trial email tests no longer depend on today's date | test |
| [#849](https://github.com/colliedesk/colliedesk/pull/849) | Help center custom domain: the state says what visitors get, and Check now shows its result | fix to the custom domain status |
| [#850](https://github.com/colliedesk/colliedesk/pull/850) | Add a ClawHub listing for OpenClaw users | listing on ClawHub |
| [#851](https://github.com/colliedesk/colliedesk/pull/851) | Count trials started from OpenClaw as OpenClaw | internal: trial attribution |
| [#852](https://github.com/colliedesk/colliedesk/pull/852) | Say customer support in the ClawHub listing summary | listing on ClawHub |
| [#853](https://github.com/colliedesk/colliedesk/pull/853) | fix(clawhub): put customer support inbox in the listing name | listing on ClawHub |
| [#856](https://github.com/colliedesk/colliedesk/pull/856) | Inbox docs: the Send and resolve line no longer links to a missing anchor | docs only |
| [#859](https://github.com/colliedesk/colliedesk/pull/859) | Measure knowledge base writing in the MCP task eval | internal: eval |
| [#863](https://github.com/colliedesk/colliedesk/pull/863) | Changelog: one entry per change, 50 entries since 1.0.0 | the changelog itself |
| [#864](https://github.com/colliedesk/colliedesk/pull/864) | Changelog: no merged pull request falls out, security fixes wait for a release | the changelog itself |
| [#866](https://github.com/colliedesk/colliedesk/pull/866) | Empty help center search: contact link reads "Contact us", not the workspace name | fix to a help center search link |
| [#869](https://github.com/colliedesk/colliedesk/pull/869) | Tablet width: Help no longer covers the search field, and the bulk bar never scrolls sideways | fix to the layout at tablet width |
| [#874](https://github.com/colliedesk/colliedesk/pull/874) | Changelog: through 2026-12-06 | the changelog itself |
| [#878](https://github.com/colliedesk/colliedesk/pull/878) | test: drop three tests that other tests already cover | test |
| [#881](https://github.com/colliedesk/colliedesk/pull/881) | Local tests use an in-memory PostgreSQL without fsync | internal: test setup |
| [#886](https://github.com/colliedesk/colliedesk/pull/886) | Email test reads a long attachment name the way mail clients do (Go 1.27.5) | test |
| [#889](https://github.com/colliedesk/colliedesk/pull/889) | Upgrade test: help center fixtures, a second workspace's help centers and a published article's address | test |
| [#890](https://github.com/colliedesk/colliedesk/pull/890) | Help center: log searches as the help center reader, not the app's full database role | internal: database roles, nothing to act on |
| [#894](https://github.com/colliedesk/colliedesk/pull/894) | Knowledge base: the tab row holds still while Reviews loads, and fades at the edge with more tabs | fix to the tab layout |
| [#895](https://github.com/colliedesk/colliedesk/pull/895) | CI: fix two recurring failures (report period test after 17:00 UTC, too many PostgreSQL clients in e2e) | CI |
| [#896](https://github.com/colliedesk/colliedesk/pull/896) | Knowledge base: the out-of-date flag box goes at once when the flag is cleared | fix to the article editor |
| [#898](https://github.com/colliedesk/colliedesk/pull/898) | Knowledge gaps: drafting from an unknown gap answers 404, whatever the AI settings | fix to an error answer |
| [#900](https://github.com/colliedesk/colliedesk/pull/900) | Knowledge gaps: test the one-minute signal path and the MCP publish refusal | test |
| [#901](https://github.com/colliedesk/colliedesk/pull/901) | Request article: no stray gaps request after Request, and abandoned requests log as 499 | fix to a stray request and server logs |
| [#902](https://github.com/colliedesk/colliedesk/pull/902) | README: list what Colliedesk does today, with a link per feature | docs only |
| [#903](https://github.com/colliedesk/colliedesk/pull/903) | Changelog: the first-alpha entry points to general availability | the changelog itself |
| [#911](https://github.com/colliedesk/colliedesk/pull/911) | Send MCP tool calls in PostHog's MCP Analytics shape | internal: telemetry |
| [#912](https://github.com/colliedesk/colliedesk/pull/912) | Pin the Polar API version on every request | internal: billing provider version |
| [#915](https://github.com/colliedesk/colliedesk/pull/915) | CI refuses business metrics in files, pull request text and commit messages | CI |
| [#916](https://github.com/colliedesk/colliedesk/pull/916) | Help center many-links layout test gets room for its 16 page loads | test |
| [#918](https://github.com/colliedesk/colliedesk/pull/918) | CI refuses customer names in files, pull request text and commit messages | CI |
| [#924](https://github.com/colliedesk/colliedesk/pull/924) | REVIEW.md: what a reviewer of a pull request looks for | docs only |
