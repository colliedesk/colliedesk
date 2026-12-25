---
name: verify
description: Prove that a change works for the person who uses it. Use after a bug fix or a change people can see, before you say it is done. Starts the app locally, picks the flow, runs it in a browser, and says what counts as proof.
---

# Verify a flow

Rules: [AGENTS.md](../../../AGENTS.md) (Verifying, Journeys, Testing on Colliedesk Cloud). Everything here
is local; never use `app.colliedesk.com`. Run every command from the root of your worktree.

## 1. Start

You need Docker, Go, Node 22 with corepack, `psql` and Google Chrome at `/usr/bin/google-chrome`
(or run `corepack pnpm exec playwright install --only-shell chromium` in `web/`).

```sh
docker compose --profile test ps    # note what already runs: you did not start it
docker compose --profile test up -d --no-recreate --wait test-postgres mailpit
(cd web && corepack pnpm install --frozen-lockfile)
```

All worktrees share these two containers; if they already run, you use them. Without `--no-recreate`, a
changed `compose.yaml` replaces the database under someone else's run. `make e2e` starts the servers.

If the run stops with `PostgreSQL 19 or newer is required` (an old container) or `too many clients already`
(another worktree runs e2e), start a database of your own and add its `TEST_DATABASE_URL` to every `make` below:

```sh
TEST_POSTGRES_HOST_PORT=55452 docker compose -p "verify-$(basename "$PWD")" --profile test up -d --wait test-postgres
make e2e TEST_DATABASE_URL='postgres://colliedesk:colliedesk@127.0.0.1:55452/colliedesk_test?sslmode=disable' E2E_ARGS='...'
```

## 2. Pick the flow

1. Write one sentence: who does what, from which state, and what they see. For a diff, find the screen that
   uses each file in `git diff --name-only --merge-base origin/main` (for a server file, search `web/src` for its API path).
2. Find that sentence in [journeys.md](../../../docs/internals/journeys.md), or search the specs for
   words on the screen: `grep -rl 'Send and resolve' web/e2e --include='*.spec.ts'`.
3. Read the spec. It must do your steps and check what the person sees. Look for what it leaves out: a comment
   ("not part of this check"), a list it cuts, a wait before the first check. If none does your steps, add the step to the
   nearest journey, or write a new spec with the setup of a near one. For a change only AI agents use, run
   `TestAgentJourneys` (command in journeys.md).

## 3. Run it and look

```sh
make e2e E2E_ARGS='/reply-draft-persists.spec.ts --trace on'
find "${TMPDIR:-/tmp}/colliedesk-e2e-$(printf %s "$PWD" | shasum -a 256 | cut -c1-8)/results" -type f
```

- The output must show your test by name with `✓`, and `passed`. The leading `/` in the file name keeps
  `/review.spec.ts` from also matching `knowledge-base-review.spec.ts`.
- Pictures: add two temporary lines to the spec, run again, and open the PNG files. At the top:
  `test.use({ screenshot: 'only-on-failure' });` (gives `test-failed-1.png`). After the check that matters:
  `await page.screenshot({ path: test.info().outputPath('after-reload.png') });` (kept after a pass too).
- Every step: `cd web && corepack pnpm exec playwright show-trace <trace.zip>`. Page text after a failure: `error-context.md`.
- The next run deletes these files.

## 4. Prove it

Run the same spec on the code before the fix, in a second worktree. If the fix is merged, use `<fix commit>^` as the base.

```sh
git worktree add --detach "$PWD-before" "$(git merge-base origin/main HEAD)"
cp -R web/e2e/. "$PWD-before/web/e2e/"
(cd "$PWD-before/web" && corepack pnpm install --frozen-lockfile)
make -C "$PWD-before" e2e E2E_ARGS='/reply-draft-persists.spec.ts --trace on'
```

- Proof: it fails there at the step from the report, passes on your code, and the pictures show the difference.
  Put both outputs in the pull request and say what each picture shows. If there is no "before", break
  the product code in the second worktree and see it fail.
- It passes there too: the spec does not show the bug. Write the steps of the report, in the state the person was
  in (data, window size, mouse or touch), as a spec. If that passes there as well, the answer is "not reproduced"
  with what you tried, never "fixed".
- Not proof: unit tests alone; a skipped test (Go tests skip without `TEST_DATABASE_URL` and print `ok`); a failure
  in setup; a loading page (often the last frame in `trace.zip`); `pnpm e2e` without `make` (it runs the last build).

## 5. Clean up

```sh
db() { docker compose --profile test exec -T test-postgres psql -qAt -U colliedesk -d postgres; }
for dir in "$PWD-before" "$PWD"; do
  id=$(printf %s "$dir" | shasum -a 256 | cut -c1-8); rm -rf "${TMPDIR:-/tmp}/colliedesk-e2e-$id"
  echo "select format('drop database %I with (force)', datname) from pg_database
    where starts_with(datname, 'colliedesk_test_${id}_') \gexec" | db
done
git worktree remove --force "$PWD-before"
echo "select distinct datname from pg_stat_activity where datname <> 'postgres'" | db
```

Delete the temporary spec and lines you added; `git status` shows them. If the last command lists no database and
the containers were not `Up` in step 1: `docker compose --profile test stop test-postgres mailpit`.
A database of your own goes with its data: `docker compose -p "verify-$(basename "$PWD")" --profile test down -v`.
