.PHONY: test build e2e e2e-cross-browser eval-chat eval-mcp dev clean docs-mcp

TEST_DATABASE_URL ?= postgres://colliedesk:colliedesk@127.0.0.1:55442/colliedesk_test?sslmode=disable

test:
	sh tests/mail-pipe-test.sh
	node --test infra/mail/cloud-inbound-worker/worker.test.mjs
	sh tests/install-test.sh
	test -z "$$(gofmt -l server docs)" || { gofmt -l server docs; echo 'gofmt: format the files above' >&2; exit 1; }
	cd server && go vet ./... ../docs/...
	sh .github/scripts/dead-functions.sh
	cd server && TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test ./...
	cd web && corepack pnpm typecheck
	cd web && corepack pnpm test
	cd web && corepack pnpm build
	cd web && corepack pnpm bundle:check

build:
	cd web && corepack pnpm build
	mkdir -p .cache
	cd server && go build -o ../.cache/collie ./cmd/collie

# e2e needs PostgreSQL and Mailpit: docker compose --profile test up -d test-postgres mailpit
# E2E_ARGS selects tests, for example E2E_ARGS='--grep @onboarding'.
e2e:
	cd web && corepack pnpm build
	cd web && TEST_DATABASE_URL='$(TEST_DATABASE_URL)' corepack pnpm e2e --project=chromium $(E2E_ARGS)

# The core journeys on WebKit (Safari's engine) and Firefox, as the daily cross-browser workflow runs them.
# First time: cd web && corepack pnpm exec playwright install --with-deps webkit firefox
e2e-cross-browser:
	cd web && corepack pnpm build
	cd web && TEST_DATABASE_URL='$(TEST_DATABASE_URL)' corepack pnpm e2e --project=webkit --project=firefox $(E2E_ARGS)

# The AI chat eval asks Claude the questions of server/internal/ai/testdata/chat-eval.json with the real
# prompt (a few cents; never in CI). It needs PostgreSQL and ANTHROPIC_API_KEY; AI_CHAT_EVAL_MODEL picks
# another model. Each run ends with its tokens, cache hit rate and cost. Record the results in
# docs/internals/ai-chat.md.
eval-chat:
	cd server && AI_CHAT_EVAL=1 TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test ./internal/ai -run TestChatEval -count=1 -v
	cd server && AI_CHAT_EVAL=1 TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test ./internal/httpapi -run TestHelpChatAgainstClaude -count=1 -v

# The MCP task eval calls the Claude API (it costs money); see docs/internals/mcp-task-eval.md.
eval-mcp:
	cd server && MCP_TASK_EVAL=1 TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test ./internal/mcpserver -run TestMCPTaskEval -count=1 -v -timeout 60m

# The tool table of docs/user/mcp.md, the host guides docs/user/connect-*.md and the web app's
# connect-snippets.generated.ts come from the MCP tool catalog (server/internal/mcpserver/docgen).
# Run this after changing a tool or a guide template; a Go test fails when they are stale.
docs-mcp:
	cd server && go test ./internal/mcpserver/docgen -run TestGeneratedDocs -count=1 -update

dev:
	docker compose up --build

clean:
	$(RM) -r .cache server/internal/webui/static/build web/dist
