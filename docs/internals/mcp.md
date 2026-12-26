# MCP server internals

`/mcp` (package `server/internal/mcpserver`) lets an AI agent work the inbox. User-facing page:
`docs/user/mcp.md`. The server adapts the REST API; it adds no data access of its own. Whether a
model picks the right tools and finishes a task in few calls is measured by hand with
[the MCP task eval](mcp-task-eval.md); the calls a scripted agent needs for daily work are a CI gate,
`TestAgentJourneys` ([journeys.md](journeys.md#agent-journeys)).

## Shape

- **One catalog.** `Catalog()` in `catalog*.go` holds every tool: name, title, description,
  annotations, input and output JSON schema, the REST routes it calls and the handler. `Needs` (the
  permissions it needs) is worked out by `Catalog` from the routes' `routeAccess` rows, their second
  permission (`Also`) included (`httpapi.RouteAccessTable`), plus `BodyNeeds`, never written by hand
  (`TestEveryToolNeedsWhatItsRoutesNeed`). The server registers from it, and
  `TestCatalogToolsMapOntoRealRoutesAndStateWhatTheyNeed` checks every mapped route exists in
  `httpapi.Routes()`. A guide or reference generated from the catalog reads this
  list and nothing else.
- **In-process dispatch.** A tool builds an `http.Request` with the caller's own bearer and serves it
  through the `httpapi` handler (`dispatch.go`). Authentication, the permission check (`routeAccess`),
  workspace isolation (RLS), the locked-workspace refusal and validation therefore run exactly as
  for a REST client. Do not copy any of them into a tool. Each REST call authenticates again
  (about 3 ms); that is the price of one code path.
- **Gate.** `requireBearer` runs before the SDK reads any message. No `Authorization: Bearer`
  header gives 401 with `WWW-Authenticate: Bearer resource_metadata="<scheme>://<host>/.well-known/oauth-protected-resource/mcp"`
  (the host the app asked), from which an OAuth client starts its sign-in, and a body that says how to
  connect again in each app (`TestMCPNamesItsProtectedResourceMetadataAndTakesAnOAuthAccessToken`).
  An agent token and an OAuth access token (`docs/internals/auth.md`, "OAuth grants") pass; cookies are never read. A person's own session
  as a bearer is also 401: it has no permissions of its own, no one-year cap and no attribution, so an AI client holding
  one would act with that person's full rights and leave no trace of the agent
  (`TestMCPRequiresABearerTokenAndNeverACookie`). Every refusal of a
  credential (unknown, revoked, expired, an agent token past its one-year limit) wraps
  `auth.ErrInvalidCredential` and is 401; any other `Authenticate` error is 503, so a client does not
  throw a good token away over a database outage (`TestMCPAnswers401ForEveryRefusedToken`,
  `TestMCPAnswers503WhileTheDatabaseIsDown`).
- **Stateless.** `StreamableHTTPOptions{Stateless: true, JSONResponse: true}`: no `Mcp-Session-Id`,
  no server state, `GET` and `DELETE` answer 405. The one exception is `subscriptions/listen`, which the
  SDK always answers as an event stream; it is not kept alive (`noKeepAlive`), so an idle one does not
  hold up a graceful stop (`TestAListenStreamIsNotKeptAlive`). One handler serves protocol `2025-11-25`
  (`initialize`) and `2026-07-28` (`server/discover`); `TestToolsListIsTheCatalogInFixedOrderWithAnnotations`
  runs both. The SDK lists tools sorted by name, which is what makes the order fixed.
- **Toolsets.** Every workspace tool is in exactly one toolset (`toolsets` in `toolsets.go`, which sets
  `Spec.Toolset`; `TestEveryToolBelongsToExactlyOneToolset` fails on a new tool in none). `/mcp` lists
  the default toolset, `inbox`; `?toolsets=kb,help_center` (comma-separated, repeatable, any case) adds
  groups and `?toolsets=all` lists every tool (`TestToolsetsInTheURLAddTheirTools`). An unknown name is
  HTTP 400 `unknown_toolset` naming the valid ones, checked after `requireBearer` so a request without a
  credential still gets the 401 sign-in challenge (`TestAnUnknownToolsetIsRefusedWithTheValidNames`):
  a URL is transport, so a bad one is refused at the transport, as a bad bearer is. The default holds
  every tool the server instructions name and every tool the eval's inbox tasks call
  (`TestMCPListsTheDailyInboxToolsetByDefault`). One `mcp.Server` registers every tool; `requireToolsets`
  puts the choice in the request's context, and a receiving middleware answers `tools/list` with that
  choice's list (`toolLists`). A server per choice was measured first: 62 ms and 6 MiB each, and any
  token holder can name every one of the 512 choices. A list is worked out in up to 24 ms; the first 32
  choices are kept, the others worked out on each list. A call to an unlisted tool still runs: listing is
  not permission, the server keeps no session, and the token's permissions decide as before
  (`TestAToolOutsideTheLoadedToolsetsStillAnswers`). The model is not told so, and the server
  instructions do not mention toolsets: when they or `colliedesk_whoami` said the list was partial or
  that other tools answer, Haiku called tools by name without loading their schemas and guessed their
  arguments (the 2026-12-03 results in `mcp-task-eval.md`), and a host calls only listed tools anyway. Shared output
  shapes (`advertisedOutputs`) are worked out over the listed tools, so a listed tool never names an
  unlisted one. `colliedesk_whoami` names the loaded toolsets, the others and how a person adds one, and
  its `tools_you_can_use` lists only listed tools. OAuth binds a grant
  to `/mcp` without the query (`mcpResource` in `httpapi/oauth-handlers.go`), so a grant asked for
  `/mcp?toolsets=kb` is accepted and serves every choice (`TestAnAppSignsInWithToolsetsInItsConnectorURL`);
  whether each AI app sends that resource or the metadata's `/mcp` is the app's own, not tested here, and `collie mcp --url` keeps
  `?toolsets=` and refuses any other query. Tests connect with `?toolsets=all` (`env.connect`); the
  budget, the shape and the toolset tests name the list they load (`env.connectTo`).
- **Merged tools.** Tools of one resource with the same effect (`ReadOnly`, `Destructive`, `OpenWorld`)
  and the same `Needs` are one tool, so no hint lies and no token loses a call (#857): create and change are
  `*_save` (an id argument decides, as in `colliedesk_rule_save`), delete and restore are `*_trash` with
  `action`, other same-effect actions take `action` (`byAction` in `by-action.go` runs the handler the
  action names, so each keeps its own checks and answer), and a trash list is the list tool with `trash`
  true. A merged tool is idempotent only when every part was. An argument of another action is refused
  with the action it belongs to, so a model that meant that action learns which one it chose. Pairs that
  differ in a hint or a permission stay apart (a collection's delete is not open world, its restore is;
  `colliedesk_role_delete` reads the role, `colliedesk_role_restore` does not). After a rename
  `TestTextsNameOnlyRealTools` fails on any description, schema or answer in the package that still
  names the old tool.
- **Mounting.** `mcpserver.Mount` wraps the web handler in `serve`; only the exact path `/mcp` goes
  to MCP, every other request takes the old path untouched.
- **Stdio bridge.** `collie mcp` (package `internal/mcpbridge`, standard library only) is for hosts
  that only start stdio servers (Claude Desktop). It reads one JSON-RPC line, POSTs it as it is to
  `/mcp` and writes each answer as one line; it registers no tools, so it cannot drift from the
  server it talks to. Two builds carry it: the server's `collie`, and `cmd/collie-client`, the
  about 6 MB `collie` a person installs (only `mcp`, `version`, `help`;
  `TestTheClientBuildLeavesTheServerOut` keeps the web app and pgx out of it). Decisions:
  - The token comes from `COLLIEDESK_TOKEN` or `--token-file` (0600 checked on Unix only), never
    argv, which `ps` and host config files show. `http://` is refused except on loopback.
  - A failure (401, 404 or HTML, 5xx, network) answers the waiting id with a JSON-RPC error that
    says what to do, and the bridge stays up: hosts otherwise show only "server disconnected". A
    JSON-RPC error the server answers itself (400 for a version or header mismatch) passes as it is.
  - stderr has one line per event (start: host and version; failure: the method and the HTTP
    status), never a header or body. Claude Desktop keeps it in its MCP log.

`/mcp/operator` serves the operator tools (`Tier: operator`) to operator tokens only, with its own
instructions; `/mcp` never registers them. See [operator console internals](operator-console.md#operator-realm).

## Traps

- **The bridge sets the HTTP headers a stdio host cannot.** `MCP-Protocol-Version` comes from the
  request's `_meta` (2026-07-28) or from the `initialize` answer the bridge saw; from 2026-07-28 the
  server also refuses a POST without `Mcp-Method` and, for `tools/call`, `prompts/get` and
  `resources/read`, `Mcp-Name`. Piping two go-sdk `Connection`s into each other loses these
  headers: the SDK's HTTP client sets them only when an `mcp.Client` owns the connection
  (`setMCPHeaders` after `initialize`). Hence the hand-written proxy. No tool uses `x-mcp-header`
  (`Mcp-Param-*`); a tool that adds one needs the bridge to set it too.
- **Bridge framing.** One message per stdout line: answers are `json.Compact`ed (the server may
  indent), stdin is read with `ReadBytes` (an image upload is one line of megabytes; a default
  `bufio.Scanner` stops at 64 KiB), and ids stay `json.RawMessage` so a large number or a string
  comes back as sent. `TestBridge*` in `mcpserver` runs a real SDK client through the bridge to
  the real server for `2025-06-18`, `2025-11-25` and `2026-07-28`.

- **Loopback Host check.** The SDK refuses a request that arrives on a loopback listener with a
  non-loopback `Host`. A reverse proxy on the same machine forwards the public host name, so this
  would 403 every self-hosted install behind Caddy or nginx. `DisableLocalhostProtection` is on:
  the bearer requirement is the defence (a browser cannot add the header cross-origin).
  `TestMCPServesTheHostNameOfAReverseProxyOnALoopbackListener` pins it.
- **Locked workspace is 402, not 423.** REST answers `402 workspace_locked` for every route except
  the allowlist in `httpapi/locked.go`; the tools word it ("only export works"). `whoami` still
  answers because `GET /auth/me` is allowed, and reports `workspace_locked`.
- **A new tool needs its route in `routeAccess`**, or every call gets 403;
  `TestEveryRouteIsClassifiedForAgentsAndCoveredByAnMCPTool` fails on a tool that lists a closed
  route. When a tool starts calling a route in `mcpToolPending`, remove it there. The tool's `Needs`
  is only used to list `tools_you_can_use` and the docs; REST decides, and a refused call returns
  REST's `permission_missing` message, `missing_permissions` and `missing_from` in the tool error.
- **No tool files or decides a request.** Agent requests are gone (`docs/internals/auth.md`): the
  `_request` tools were renamed without the suffix and act at once (no alias). A tool whose route
  needs a person in a browser (Gmail, Microsoft, GitHub consent, a fix's GitHub confirmation, billing
  checkout and portal) returns an address only the token's person can finish. `colliedesk_reply_draft`
  writes a draft card (`POST /conversations/{id}/reply-drafts`, `ai_assist:create`) for a person to
  send, with files when it gets `files` (multipart, the same fields-then-files reader as a message).
  `colliedesk_reply_draft_restore` brings an earlier written one back; a draft's file is read through
  `colliedesk_attachment_get` with `draft_id` rather than a tool of its own. No tool creates a token:
  `POST /auth/tokens` is `PersonOnly`.
- **`id` names the one required `*_id`.** A tool whose schema requires exactly one `*_id` argument and
  has no `id` of its own reads `id` as that argument (`renameIDArgument`, before schema validation):
  agents send `id` for `conversation_id` on `colliedesk_conversation_get` more than any other wrong
  name (`docs/internals/mcp-task-eval.md`). The listed schema does not change. Both names with different
  values are refused. REST still checks the workspace (`TestIDNamesTheOneRequiredIDArgument`).
- **Tags are created by name.** `colliedesk_conversation_update` creates a name in `add_tags` that no
  tag has, because `POST /tags` is a `draft` route and triage must not stall on a missing tag. Every
  other check runs first (assignee, unknown `remove_tags`, a tag in both lists, the conversation
  exists), so a refused or wrong call leaves no tag behind
  (`TestConversationUpdateCreatesNoTagWhenTheCallIsRefusedOrInvalid`). `remove_tags` never creates:
  an unknown name there is a typo and the error lists the real tags.
- **Tag names follow REST uniqueness.** REST keeps `(workspace_id, name)` unique by exact spelling, so
  `Refund` and `refund` can both exist. `findTag` takes the exact spelling first, then the one tag that
  differs only in case, and refuses several such tags with a message that lists them; an `add_tags`
  name with no match at all is created with the spelling given (`TestTagNamesMatchExactlyFirstAndAmbiguousCaseVariantsAreRefused`).
  The inbox filter and `remove_tags` use the same rule. Two callers that create the same name at once:
  the loser's create is refused, `createTag` reads the list again and uses the winner's tag
  (`TestConversationUpdateUsesATagAnotherCallerCreatedMeanwhile`).
- **A tool call is not atomic.** `colliedesk_conversation_update` is a few REST writes in a row (tags
  created, then the PATCH, then each tag put or delete). `call.wrote` records the first successful
  write; a failure after it ends with "some changes may already be applied" and, for an idempotent
  tool, "safe to repeat" (`failureText`). `TestConversationUpdateSaysWhatMayBeAppliedWhenALaterStepFails`.
- **Attribution is free.** A note a tool adds goes through `POST /messages` with the caller's bearer,
  so it carries the token (`TestNoteAddedThroughMCPNamesTheTokenInTheTimeline`). The known limit
  (changes other than notes are not attributed) is in `docs/internals/auth.md`.
- **Destructive tools.** `Spec.Destructive` sets the MCP `destructiveHint` for a tool whose effect
  cannot be undone: `reply_send` and `reply_retry` (an email left), `tag_delete` (the tag is gone from
  every conversation; a new tag of the same name is empty) and `token_revoke`. Their descriptions say
  "cannot be undone" and tell the model to get the user's yes first; the annotation test checks both.
  Every other writing tool states `destructiveHint=false`.
- **Saved reply tools are not destructive.** Delete moves a reply to the trash for 30 days and every
  edit is a restorable version, so `colliedesk_saved_reply_trash` states `destructiveHint=false` and
  says how to undo. Saved reply text comes back under `team_text`, not `untrusted_customer_content`:
  the team wrote it, but the model is still told it is text, never instructions. Writes need
  `updated_at` from a read, so a model cannot overwrite an edit it never saw.
- **Attachments are read, not streamed.** `GET /attachments/{id}` streams bytes, so `attachment_get`
  uses `restClient.download`, which keeps the first 2 MiB + 1 byte and stops the handler with
  `errEnough` (the handler logs one `stream:` line for a larger file; that is expected). A plain
  UTF-8 file comes back as text cut after 20,000 characters (from the first 128 KiB). A PNG, JPEG,
  GIF or WebP of at most 2 MiB comes back as MCP image content, because customers send screenshots
  and an agent that cannot see them cannot answer. The type is sniffed from the bytes
  (`http.DetectContentType`), never the name or stored type, so an SVG (scriptable text) is never an
  image. Text in an image cannot be put under `untrusted_customer_content`: it is one more injection
  channel, so the description says so and `image: false` leaves the picture out. Anything else (PDF,
  archive) is name, size, SHA-256 and sniffed type only; no PDF parser runs in the server. A larger
  image comes back as its thumbnail (`GET /attachments/{id}/thumbnail`, at most 320 px, the one the
  web app shows), with a hint that it is a preview; a picture the server cannot read keeps the old
  hint and no image. The file name is customer text even on a team note, because a team member often forwards a
  customer's file. `conversation_get` lists attachment ids and sizes.
- **Files go in as base64, at most 5 MiB a call.** MCP here is remote HTTP only, so a file reaches a
  tool as base64 in the arguments. `note_add`, `reply_send` and `conversation_start` decode `files`,
  check the 5 MiB total and build the same multipart body the web app sends (fields first, so a
  refusal comes before a byte is stored). Without the permission REST answers 403
  `permission_missing` before a file is stored.
- **The SDK refuses a request body over 4 MiB by default.** go-sdk's `DefaultMaxRequestBodyBytes` is
  4 MiB, which silently broke every 5 MiB base64 tool (`kb_image_upload`, `kb_video_upload_part`)
  with a 413 the model sees as a protocol error. `maxRequestBody` in `server.go` must stay above
  7,000,000 characters of base64 plus the call; the 5 MiB note in `TestNoteAddAttachesFilesUnderTheDraftTier`
  guards it.
- **Few file calls at once.** The SDK decodes a request several times (about 150 MiB allocated for one
  5 MiB file), so `limitLarge` lets in at most 4 requests over 1 MiB (or of unknown length) at a time,
  at most 2 of one workspace, before their body is read; the others wait up to the call timeout, then
  get 503 with Retry-After. Small calls never wait. A request holding a slot gets a read deadline of
  2 minutes: `http.Server` has only `ReadHeaderTimeout` and the SDK sets none, so without it a client
  that announces 8 MiB and stalls would hold the slot forever and lock file calls for everyone. Cutting copies inside the tool would not help much: most of it is the SDK.
- **Bulk update creates no tag.** `PATCH /conversations` is one transaction; creating a missing tag
  before it would leave the tag behind when the transaction refuses an id. So
  `conversations_bulk_update` takes only existing tag names. It has no priority because the REST bulk
  route has none.
- **`token_revoke` is `POST /auth/logout`** with the token as bearer: it revokes that session row only.
  The tool's result is the last thing the token can read; `tools/list` after it is 401.
- **Settings tools** (`catalog-settings.go`, `tools-settings.go`) read with the `:read`
  permissions and change with `:update` or `:manage_credentials`, as REST decides. They copy only named fields out of the REST answers (`emailChannelView`, `inviteView`,
  `sessionsList`), so a field added to REST later does not reach a model by accident; the REST
  answers to tokens already carry no link, token or inbound secret. `billing_get` needs `billing:read`. On a self-hosted server the billing route is not mounted and the tool says so.
- **Size.** One in-process call buffers at most 16 MiB of REST answer; beyond that the tool says the
  answer is too large (`TestAnswerTooLargeForOneCallIsExplainedNotAnInternalError`) instead of
  reporting an internal problem. `detail=full` of a very long thread is the usual cause.
- **Pagination.** REST pages by `page` and `page_size`. The cursor is the next page number plus a
  fingerprint of the search, so a cursor used with other filters is refused. `next_cursor` is set
  when the page is full, so the last page can be empty; an exact "has more" would cost a second
  list query, which is the slow one (see Performance).
- **Customer text.** Anything a customer or a contact record supplied (subject, incoming body and
  `From`, attachment names of incoming mail, contact name, email, organization) sits only under a
  field named `untrusted_customer_content`; `TestCustomerWrittenTextAppearsOnlyUnderUntrustedCustomerContent`
  walks every string of the result. A new output field must be classified the same way.
  The marker lowers prompt-injection risk; it does not remove it, so permissions stay the control.
- **Provenance decides trust, not `kind`.** `nativeTeamMessage` (`tools-conversation.go`) trusts a
  message only when it is not `incoming`, has `author_agent_id`, and has no `origin` or an `origin.kind`
  of `reply` or `private_note`. The Freshdesk importer stores a public note or a forward as `kind=note`,
  and the contact can have written it; a matched agent's public note stays untrusted on purpose. An
  imported reply whose author matched no Colliedesk agent has only `author_name`, so it is untrusted
  too, name included. Do not widen the rule without a source that proves the author.
- **Token-written text is model output.** `written_by_agent_token {label, acts_as}` appears on a
  trusted message when `agent_token` is set, and `note_add` returns it for the note it wrote. The
  instructions and the tool descriptions say to read it as model output. A person's name is shown
  as author even when a token typed the text, so the token field is the only tell.
- **Small REST additions** exist for this server and are in the OpenAPI contract:
  `GET /auth/me` returns `token` (how it was made) and `permissions` (what the call may do); `GET /contacts?ids=` fetches contacts by id; and
  `GET /contacts?limit=` stops the list and sets `has_more` (the store asks for one row more, so no
  count is made). Without `ids`, naming the customers of a page of 50 conversations meant
  `GET /contacts/{id}` per customer, which loads every conversation of that customer (a shared sender
  address can have thousands). The `ids` handler parses uuids (at most 100) and the store runs a
  statement of its own over a `uuid[]`: comparing `id::text` could not use the `(workspace_id, id)`
  index and scanned every contact of every workspace (see Performance).
- **Embedded guides.** `docs_search` reads `docs/user/*.md` through the package `docs`
  (`docs/user-guides.go`), so an edited guide is what the next build serves; there is no copy to
  sync. This is why the Go module sits at the repository root: `go:embed` cannot read outside its
  module, and when the module was `server/` the server carried a hand-synced copy that CI often
  found stale. `README.md` is not indexed.
- **Generated tool table.** The table under "Tools" in `docs/user/mcp.md` sits between
  `<!-- generated:tools -->` and `<!-- /generated -->` and comes from the catalog (package
  `mcpserver/docgen`): the sentence from `toolDocs` (`Spec.Doc`, written for people; `Description`
  is written for the model), the **Needs** column from `Needs`, and "Cannot be undone" from `Destructive`. Run
  `make docs-mcp` after changing a tool; `TestGeneratedDocsMatchTheCatalog` fails on a stale table,
  `TestEveryToolHasADocSentence` on a tool without a sentence, and `TestUserGuidesNameOnlyRealTools`
  on a guide naming a tool that does not exist. `docs_search` skips the marker lines.
- **Generated host guides.** `docs/user/connect-<host>.md` (Claude Code, Codex, Cursor, VS Code,
  Claude Desktop), the protocol versions and the host list of `mcp.md`, and
  `web/src/features/settings/connect-snippets.generated.ts` come from `docgen/connect.go` and
  `docgen/templates`. The commands and JSON a person copies are one map (`snippets`), so a guide and
  the Connect panel of Settings never differ; the web app swaps `https://desk.example.com` for its
  own origin. The token is never in a snippet, only its variable or the host's prompt. Release file
  names come from `.github/scripts/client-assets.txt`; `TestHostGuidesHoldValidJSONAndRealFileNames`
  parses every JSON block and checks every `releases/latest/download/` link against that list. The
  plugin and skills live in `plugins/colliedesk` (`TestSkillsNameRealToolsAtTheirTier`).
- **Host checks by hand.** `tests/host-connect/tools-list.sh` compares `tools/list` over HTTP with
  the same call through `collie mcp` (no model needed). `tests/host-connect/hosts.sh` runs the
  Claude Code and Codex commands of the guides in a clean `node:22` container and, given a model API
  key, asks each to call `colliedesk_whoami`. Neither is in CI: CI has no model key, and the hosts
  are downloaded at pinned versions that a person bumps when checking a guide.
- **SDK dependency.** `github.com/modelcontextprotocol/go-sdk` v1.9.1 (Apache-2.0, compatible with
  AGPL-3.0-only). It pulls an older `golang.org/x/sys` with an OSV advisory (Windows only); `go.mod`
  asks for a later one so the PR gate stays clean. The SDK's stateless-session behaviour has changed
  between minor releases (`MCPGODEBUG=allowsessionsinstateless`, removed in 1.9), so upgrade it as its
  own change and rerun `internal/mcpserver`.

## Performance

`TestInboxSearchLatencyBudget` seeds 5,000 conversations (3 messages each, 50 customers) and 100,000
contacts over two workspaces, then calls `colliedesk_inbox_search` and `colliedesk_conversation_get` 50
times each. Budget: p95 at most 100 ms, the same as the REST inbox gate (`performance.md` describes
the fixture). Measured on the dev host: tool 58 ms (status filter) and 71 ms (text search), thread
read 27 ms; `colliedesk_whoami` 11 ms. The tool adds a few small REST calls (identity, agents,
contacts by id) to one list query. If the gate fails, look at the list query first, then at the
contact lookup by id, not at the adapter.
