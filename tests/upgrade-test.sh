#!/bin/sh
# Upgrade test: an install of the previous release, filled with the fixture in tests/upgrade/fixture,
# is upgraded to a candidate image. It fails when the candidate's migrations lose or change a row, a
# column or a stored file, or link a row to another workspace, or when the upgraded server does not
# boot and serve each workspace its own inbox and nothing else. It also tests the two recovery paths
# of docs/self-host/upgrade.md: restoring one workspace (restore-workspace.sh, twice) and rolling the
# whole install back to the backup and the previous image. Needs Docker with Compose v2 and curl.
# See docs/internals/upgrades.md.
#   sh tests/upgrade-test.sh PREVIOUS_IMAGE CANDIDATE_IMAGE
#   sh tests/upgrade-test.sh "$(sh .github/scripts/previous-release.sh)" colliedesk:ci
# UPGRADE_TEST_RESTORE=after (default) tests the restores on the upgraded install: one workspace
#   from the older backup, then the rollback. =before tests them on the previous release, before
#   the upgrade, so they need no candidate image: CI runs them while the image builds.
# UPGRADE_TEST_WAIT=N waits up to N seconds for the candidate image to exist.
# UPGRADE_TEST_KEEP=1 leaves the install running for a look.
set -eu

ROOT=$(CDPATH='' cd -- "$(dirname "$0")/.." && pwd)
PREVIOUS=${1:?usage: upgrade-test.sh PREVIOUS_IMAGE CANDIDATE_IMAGE}
CANDIDATE=${2:?usage: upgrade-test.sh PREVIOUS_IMAGE CANDIDATE_IMAGE}
DOCKER=${DOCKER:-docker}
WAIT=${UPGRADE_TEST_WAIT:-0}
RESTORE=${UPGRADE_TEST_RESTORE:-after}
case $RESTORE in before | after) ;; *) echo 'UPGRADE_TEST_RESTORE is before or after' >&2; exit 2 ;; esac
# Ports and names derive from the checkout path, so two checkouts on one host do not collide.
PORT=${COLLIEDESK_UPGRADE_PORT:-$((19700 + $(printf '%s' "$ROOT" | cksum | cut -d" " -f1) % 800))}
TMP=$(mktemp -d "${TMPDIR:-/tmp}/colliedesk-upgrade.XXXXXX")
COMPOSE_PROJECT_NAME=colliedesk-upgrade-$$
FIXTURE=$ROOT/tests/upgrade
CHECK_DB=colliedesk
tab=$(printf '\t')
export COMPOSE_PROJECT_NAME

started=$(date +%s)
step() { printf 'upgrade test [%ss]: %s\n' "$(($(date +%s) - started))" "$1"; }

cleanup() {
  status=$?
  if [ "$status" != 0 ] && [ -f "$TMP/compose.yaml" ]; then
    (cd "$TMP" && "$DOCKER" compose logs --no-color --tail 80 server >&2 2>&1) || :
  fi
  if [ "${UPGRADE_TEST_KEEP:-}" = 1 ]; then
    echo "kept: cd $TMP && COMPOSE_PROJECT_NAME=$COMPOSE_PROJECT_NAME docker compose ps" >&2
  else
    if [ -f "$TMP/compose.yaml" ]; then
      (cd "$TMP" && "$DOCKER" compose down -v --remove-orphans >/dev/null 2>&1) || :
    fi
    rm -rf "$TMP"
  fi
  exit "$status"
}
trap cleanup EXIT HUP INT TERM

fail() {
  printf 'upgrade test: %s\n' "$1" >&2
  exit 1
}

dc() { (cd "$TMP" && "$DOCKER" compose "$@"); }
# psql in the postgres container, reading SQL from stdin: psql_as USER DATABASE [psql options].
psql_as() {
  user=$1 db=$2
  shift 2
  dc exec -T postgres psql -X -q -v ON_ERROR_STOP=1 -U "$user" -d "$db" "$@"
}
# One shell command in the image of .env, with the install's settings and attachments volume.
server_run() { dc run --rm --no-deps -T server "$@"; }
# A migrate that prints exactly "migrations applied", as both releases do.
migrate() { server_run '/app/collie migrate' 2>/dev/null | grep -qx 'migrations applied'; }

# The install as the previous release's install.sh laid it out: its compose file, which still passes
# the settings to the server in its environment, and its database users, generated passwords. The
# upgrade keeps that compose file, as an operator who only changes the image does: the candidate
# imports the settings into its database and warns that they are still in the environment.
# PREVIOUS_INSTALL_SH names the file instead (a local image without a release tag).
previous_tag=${PREVIOUS##*:}
# Images are tagged 0.0.N, the release tags v0.0.N.
case "$previous_tag" in
  [0-9]*) previous_tag=v$previous_tag ;;
esac
if [ -n "${PREVIOUS_INSTALL_SH:-}" ]; then
  cp "$PREVIOUS_INSTALL_SH" "$TMP/install.sh"
else
  # upgrade-postgres-test.sh fetches into the same shallow checkout at the same time: a fetch that
  # finds .git/shallow.lock taken fails, so wait a second and look again.
  fetches=0
  until git -C "$ROOT" show "$previous_tag:install.sh" >"$TMP/install.sh" 2>/dev/null; do
    fetches=$((fetches + 1))
    [ "$fetches" -le 10 ] ||
      fail "cannot read install.sh of $previous_tag ($(cat "$TMP/fetch.err")); set PREVIOUS_INSTALL_SH"
    git -C "$ROOT" fetch -q --depth 1 origin "refs/tags/$previous_tag:refs/tags/$previous_tag" 2>"$TMP/fetch.err" || sleep 1
  done
fi
# From 1.0.0 install.sh writes compose.yaml.next and then moves it over compose.yaml.
# A release that picks the PostgreSQL image at run time writes @POSTGRES_IMAGE@ and sets it for a fresh install.
previous_postgres=$(sed -n 's/^POSTGRES_IMAGE=//p' "$TMP/install.sh" | head -n 1)
# Colliedesk runs on PostgreSQL 19 or newer, and an install on an older major moves its database first
# (upgrade-postgres.sh, proved by tests/upgrade-postgres-test.sh): the previous release runs here on the
# PostgreSQL this checkout pins, its data where 17 kept it, as that script leaves the compose file.
pinned_postgres=$(sed -n 's/^POSTGRES_IMAGE=//p' "$ROOT/install.sh")
sed -n "/^cat >\"\$TARGET_DIR\/compose\.yaml\(\.next\)\{0,1\}\" <<'COMPOSE'$/,/^COMPOSE$/p" "$TMP/install.sh" | sed '1d;$d' |
  sed "s|@POSTGRES_IMAGE@|$previous_postgres|" |
  awk -v image="$pinned_postgres" '
    /^  postgres:$/ { b = 1; print; next }
    b && (/^  [^ ]/ || /^[^ ]/) { b = 0 }
    b && /^    image: / { print "    image: " image; next }
    b && /^      PGDATA:/ { next }
    b && $0 == "    environment:" { print; print "      PGDATA: /var/lib/postgresql/data"; next }
    { print }' >"$TMP/compose.yaml"
grep -qxF "    image: $pinned_postgres" "$TMP/compose.yaml" && grep -qx '      PGDATA: /var/lib/postgresql/data' "$TMP/compose.yaml" ||
  fail "could not run the compose file of $previous_tag on $pinned_postgres"
mkdir -p "$TMP/initdb"
sed -n "/^cat >\"\$TARGET_DIR\/initdb\/10-colliedesk-owner.sh\" <<'INITDB'$/,/^INITDB$/p" "$TMP/install.sh" | sed '1d;$d' >"$TMP/initdb/10-colliedesk-owner.sh"
chmod 755 "$TMP/initdb/10-colliedesk-owner.sh"
grep -q '^services:' "$TMP/compose.yaml" && grep -q 'CREATE ROLE colliedesk' "$TMP/initdb/10-colliedesk-owner.sh" ||
  fail 'could not read the compose file and database setup from install.sh'
secret() { od -An -N16 -tx1 /dev/urandom | tr -d ' \n'; }
owner_password=$(secret)
{
  echo 'POSTGRES_USER=postgres'
  echo "POSTGRES_PASSWORD=$(secret)"
  echo "COLLIEDESK_OWNER_PASSWORD=$owner_password"
  echo "DATABASE_URL=postgres://colliedesk:$owner_password@postgres:5432/colliedesk?sslmode=disable"
  echo "DATABASE_REQUEST_URL=postgres://colliedesk_request:$(secret)@postgres:5432/colliedesk?sslmode=disable"
  echo "COLLIE_DESK_IMAGE=$PREVIOUS"
  echo "COLLIE_DESK_PORT=$PORT"
  echo "APP_ORIGIN=http://localhost:$PORT"
  echo 'DISABLE_TELEMETRY=true'
  # Settings an older release read from the environment: the candidate imports them.
  echo 'SMTP_HOST=smtp.invalid'
  echo 'SMTP_PORT=2525'
  echo 'TRUSTED_PROXIES=127.0.0.0/8,10.9.0.0/16'
} >"$TMP/.env"
use_image() {
  sed "s#^COLLIE_DESK_IMAGE=.*#COLLIE_DESK_IMAGE=$1#" "$TMP/.env" >"$TMP/.env.next" && mv "$TMP/.env.next" "$TMP/.env"
}

"$DOCKER" image inspect "$PREVIOUS" >/dev/null 2>&1 || "$DOCKER" pull -q "$PREVIOUS" >/dev/null || fail "cannot pull $PREVIOUS"
step "previous release $PREVIOUS ($("$DOCKER" run --rm "$PREVIOUS" version))"
dc up -d --wait postgres >/dev/null 2>&1 || fail 'postgres did not start'

# Which migrations the previous release has, and the schema it makes on its own.
echo 'CREATE DATABASE reference OWNER colliedesk;' | psql_as postgres postgres
dc run --rm --no-deps -T -e DATABASE_URL="postgres://colliedesk:$owner_password@postgres:5432/reference?sslmode=disable" \
  -e DATABASE_REQUEST_URL= server '/app/collie migrate' >/dev/null 2>&1 || fail "$PREVIOUS could not migrate an empty database"
echo 'SELECT name FROM schema_migrations ORDER BY name;' | psql_as postgres reference -At >"$TMP/previous-migrations"
[ -s "$TMP/previous-migrations" ] || fail "$PREVIOUS applied no migrations"

# The fixture database: the previous release's migrations one by one, as the owner and with the
# setting `collie migrate` uses, each followed by its fixture file. An applied migration may be
# edited for readability when it builds the same schema (docs/internals/migrations.md), so the files
# come from the previous release's tag, not this checkout; the schema comparison below proves they
# are the files it ran. An image that is not a release (no vX.Y.Z version) uses this checkout's.
previous_version=$("$DOCKER" run --rm "$PREVIOUS" version)
previous_tree=
if printf '%s\n' "$previous_version" | grep -qxE 'v[0-9]+\.[0-9]+\.[0-9]+'; then
  git -C "$ROOT" rev-parse -q --verify "refs/tags/$previous_version^{commit}" >/dev/null ||
    git -C "$ROOT" fetch -q --no-tags --depth=1 origin "refs/tags/$previous_version:refs/tags/$previous_version" ||
    fail "cannot fetch the tag $previous_version of $PREVIOUS"
  previous_tree=$previous_version
fi
previous_migration() {
  if [ -n "$previous_tree" ]; then
    git -C "$ROOT" show "$previous_tree:server/migrations/$1"
  else
    cat "$ROOT/server/migrations/$1"
  fi
}
step "building the fixture on $(grep -c . "$TMP/previous-migrations") migrations"
echo 'CREATE TABLE schema_migrations (name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now());' | psql_as colliedesk colliedesk
blocks=0
while read -r name; do
  previous_migration "$name" >"$TMP/migration.sql" 2>/dev/null ||
    fail "migration $name of $PREVIOUS is not in ${previous_tree:-this checkout}"
  { echo "SELECT set_config('app.privileged', 'on', true) \\g /dev/null"
    cat "$TMP/migration.sql"
    echo
    echo "INSERT INTO schema_migrations(name) VALUES ('$name');"
  } | psql_as colliedesk colliedesk -1 >/dev/null || fail "migration $name failed on the fixture"
  block=$FIXTURE/fixture/${name%.up.sql}.sql
  if [ -f "$block" ]; then
    psql_as postgres colliedesk -1 <"$block" >/dev/null || fail "fixture file ${block#"$ROOT"/} failed"
    blocks=$((blocks + 1))
  fi
done <"$TMP/previous-migrations"
[ "$blocks" -gt 0 ] || fail 'no fixture file matched a migration of the previous release'
# The files the rows point at, written by the server image so they belong to its user.
psql_as postgres colliedesk -At -F "$tab" <"$FIXTURE/files.sql" |
  server_run "while IFS='$tab' read -r key content; do mkdir -p \"/data/attachments/\${key%/*}\" && printf '%s' \"\$content\" >\"/data/attachments/\$key\"; done" 2>/dev/null ||
  fail 'could not write the fixture files'

# The previous release takes the fixture as its own: nothing left to migrate, the same schema.
migrate || fail "$PREVIOUS did not accept the fixture database"
schema() {
  dc exec -T postgres pg_dump -U postgres --schema-only --no-owner "$1" |
    grep -v -e '^--' -e '^$' -e '^SET ' -e '^SELECT pg_catalog.set_config' -e '^\\restrict' -e '^\\unrestrict' |
    sed "s/colliedesk_app_$1/colliedesk_app_DB/g"
}
schema reference >"$TMP/reference.schema"
schema colliedesk >"$TMP/fixture.schema"
diff "$TMP/reference.schema" "$TMP/fixture.schema" >"$TMP/schema.diff" || {
  cat "$TMP/schema.diff" >&2
  fail "the fixture database's schema differs from the one $PREVIOUS makes"
}

# Every stored file as "file<TAB>storage key<TAB>sha256<TAB>size".
files() {
  server_run 'cd /data/attachments && find . -type f ! -path "./.incoming/*" | sort | while read -r f; do
    printf "file\t%s\t%s\t%s\n" "${f#./}" "$(sha256sum <"$f" | cut -d" " -f1)" "$(stat -c %s "$f")"; done' 2>/dev/null
}
# check MODE OUT WORKSPACE [INPUT...]: tests/upgrade/check.sql on $CHECK_DB with the files stored now
# and the input lines given (kind<TAB>a<TAB>b<TAB>c). OUT gets the snapshot; problems go to stderr.
check() {
  mode=$1 out=$2 workspace=$3
  shift 3
  files >"$TMP/files.now"
  { echo "SET upgrade.mode = '$mode'; SET upgrade.workspace = '$workspace'; SET upgrade.allow = 'allow';"
    echo 'CREATE TEMP TABLE input (kind text, a text, b text, c text);'
    echo 'COPY input FROM stdin;'
    cat "$TMP/files.now" "$@"
    printf '\\.\n'
    cat "$FIXTURE/check.sql"
  } | psql_as postgres "$CHECK_DB" >"$out.raw" 2>"$out.err"
  result=$?
  grep -v '^problem' "$out.raw" >"$out" || :
  if [ "$result" != 0 ]; then
    grep '^problem' "$out.raw" | cut -f2- >&2 || :
    grep -v '^psql' "$out.err" >&2 || :
    return 1
  fi
}
workspace_id() { echo "SELECT id FROM workspaces WHERE slug = '$1';" | psql_as postgres colliedesk -At; }
acme=$(workspace_id acme) beta=$(workspace_id beta) cobalt=$(workspace_id cobalt)
[ -n "$acme" ] && [ -n "$beta" ] && [ -n "$cobalt" ] || fail 'the fixture has no acme, beta and cobalt workspaces'

check snapshot "$TMP/before" '' || fail 'the fixture database fails its own check'
cp "$TMP/files.now" "$TMP/files.before"
step "snapshot: $(grep -c '^rows' "$TMP/before") tables, $(awk -F "$tab" '$1 == "rows" { n += $3 } END { print n }' "$TMP/before") rows, $(grep -c . "$TMP/files.now") files"

# The check must catch what it is for: lost rows and a row linked to another workspace.
{ echo 'BEGIN;'
  echo "DELETE FROM messages WHERE id = md5('msg-beta-2-note')::uuid OR id = md5('msg-acme-60-3')::uuid;"
  echo "UPDATE saved_replies SET created_by_agent_id = md5('agent-beta-cy')::uuid WHERE id = md5('reply-acme-2')::uuid;"
  # A policy that lets the request role read every workspace's conversations.
  echo "DO \$\$ BEGIN EXECUTE format('CREATE POLICY upgrade_selftest_leak ON conversations FOR SELECT TO %I USING (true)',
    (SELECT roles[1] FROM pg_policies WHERE tablename = 'workspaces' AND policyname = 'workspace_isolation')); END \$\$;"
  echo "SET upgrade.mode = 'compare'; SET upgrade.workspace = ''; SET upgrade.allow = 'allow';"
  echo 'CREATE TEMP TABLE input (kind text, a text, b text, c text);'
  echo 'COPY input FROM stdin;'
  cat "$TMP/before" "$TMP/files.now"
  printf '\\.\n'
  cat "$FIXTURE/check.sql"
} | psql_as postgres colliedesk >"$TMP/selftest" 2>&1 && fail 'the check passed a database that lost rows'
grep -q '^problem.messages: [0-9]* rows, had [0-9]*' "$TMP/selftest" &&
  grep -q 'saved_replies_created_by_agent_id_fkey: 1 rows of saved_replies point at a row of agents in another workspace' "$TMP/selftest" &&
  grep -q "^problem.conversations: the request role in workspace $acme reads [0-9]* rows of other workspaces" "$TMP/selftest" ||
  { cat "$TMP/selftest" >&2; fail 'the check missed deliberately lost rows, a cross-workspace link or a leaking policy'; }

# The backup, exactly as docs/self-host/upgrade.md tells an operator to take it.
step 'backup'
(cd "$TMP" && "$DOCKER" compose exec -T postgres sh -c 'pg_dump -U "$POSTGRES_USER" --format=custom colliedesk' >colliedesk.dump) ||
  fail 'pg_dump failed'
(cd "$TMP" && "$DOCKER" compose run --rm --no-deps -T server 'tar -C /data/attachments -cf - .' >attachments.tar 2>/dev/null) ||
  fail 'could not archive the attachments'

# One workspace back from the backup with restore-workspace.sh, server stopped: acme is damaged first,
# must come back exactly as the backup has it (brought to the running schema), twice the same,
# with every session revoked, while beta and cobalt do not change.
restore_one_workspace() {
  step "restoring workspace acme from the backup ($1)"
  dc stop server >/dev/null 2>&1
  check snapshot "$TMP/acme.expected-count" "$acme" || fail 'acme fails its check before the restore'
  check snapshot "$TMP/beta.before" "$beta" || fail 'beta fails its check before the restore'
  check snapshot "$TMP/cobalt.before" "$cobalt" || fail 'cobalt fails its check before the restore'
  conversations=$(awk -F "$tab" -v id="$acme" '$1 == "owner" && $2 == "conversations" && $3 == id { print $4 }' "$TMP/acme.expected-count")
  echo "DELETE FROM conversations WHERE workspace_id = '$acme' AND subject LIKE 'Imported ticket #10_%';" | psql_as postgres colliedesk
  server_run "rm -f /data/attachments/$acme/*/*" 2>/dev/null
  # A group the workspace loses comes back with its members and its conversations.
  if echo "SELECT to_regclass('agent_groups') IS NOT NULL;" | psql_as postgres colliedesk -At | grep -qx t; then
    echo "UPDATE conversations SET group_id = NULL WHERE workspace_id = '$acme'; UPDATE arrival_rules SET group_id = NULL WHERE workspace_id = '$acme';
      DELETE FROM agent_groups WHERE workspace_id = '$acme';" | psql_as postgres colliedesk
  fi
  (cd "$TMP" && sh "$ROOT/restore-workspace.sh" --workspace acme --database colliedesk.dump --attachments attachments.tar >"$TMP/restore.out" 2>&1) &&
    fail 'restore-workspace.sh replaced an existing workspace without --replace'
  grep -q -- 'add --replace' "$TMP/restore.out" || { cat "$TMP/restore.out" >&2; fail 'restore-workspace.sh did not say why it refused'; }
  # The restore keeps the live lifecycle log (it outlives the workspace and is append-only): it may hold
  # more milestones than the backup, and rows the scratch database wrote when it migrated the backup.
  printf 'allow\tworkspace_events\t*\trestore-workspace.sh keeps the live log\n' >"$TMP/restore.allowed"
  for run in 1 2; do
    (cd "$TMP" && sh "$ROOT/restore-workspace.sh" --workspace acme --database colliedesk.dump --attachments attachments.tar --replace --keep-scratch >"$TMP/restore.out" 2>&1) ||
      { cat "$TMP/restore.out" >&2; fail "restore-workspace.sh failed (run $run)"; }
    CHECK_DB=colliedesk_restore
    check snapshot "$TMP/acme.backup" "$acme" || fail 'the scratch copy of the backup fails its check'
    CHECK_DB=colliedesk
    check compare "$TMP/acme.after" "$acme" "$TMP/acme.backup" "$TMP/restore.allowed" || fail "acme after restore-workspace.sh (run $run) differs from the backup"
    grep -qx "owner${tab}conversations${tab}$acme${tab}$conversations" "$TMP/acme.after" ||
      fail "acme has not got its $conversations conversations back"
    check compare "$TMP/beta.after" "$beta" "$TMP/beta.before" || fail "restoring acme changed beta (run $run)"
    check compare "$TMP/cobalt.after" "$cobalt" "$TMP/cobalt.before" || fail "restoring acme changed cobalt (run $run)"
  done
  echo "SELECT count(*) FROM sessions WHERE workspace_id = '$acme' AND revoked_at IS NULL;" | psql_as postgres colliedesk -At | grep -qx 0 ||
    fail 'a restored session of acme is still valid'
  if echo "SELECT to_regclass('ai_lookup_servers') IS NOT NULL;" | psql_as postgres colliedesk -At | grep -qx t; then
    echo "SELECT count(*) FROM ai_lookup_servers WHERE workspace_id = '$acme' AND enabled;" | psql_as postgres colliedesk -At | grep -qx 0 ||
      fail 'a restored lookup server of acme is turned on'
  fi
  if echo "SELECT to_regclass('ai_procedures') IS NOT NULL;" | psql_as postgres colliedesk -At | grep -qx t; then
    echo "SELECT count(*) FROM ai_procedures WHERE workspace_id = '$acme' AND live_version IS NOT NULL;" | psql_as postgres colliedesk -At | grep -qx 0 ||
      fail 'a restored procedure of acme is live'
  fi
  if echo "SELECT to_regclass('webhooks') IS NOT NULL;" | psql_as postgres colliedesk -At | grep -qx t; then
    echo "SELECT count(*) FROM webhooks WHERE workspace_id = '$acme' AND enabled;" | psql_as postgres colliedesk -At | grep -qx 0 ||
      fail 'a restored webhook of acme is turned on'
    echo "SELECT count(*) FROM webhook_deliveries WHERE workspace_id = '$acme' AND status = 'queued';" | psql_as postgres colliedesk -At | grep -qx 0 ||
      fail 'a restored delivery of acme still waits to be sent'
  fi
  echo "DROP DATABASE colliedesk_restore;" | psql_as postgres postgres
  step 'acme restored twice the same; beta and cobalt untouched'
}

# The whole install back to the backup and the previous image, as docs/self-host/upgrade.md says.
roll_back() {
  step "rolling back to $PREVIOUS from the backup"
  (cd "$TMP" && "$DOCKER" compose stop server >/dev/null 2>&1 &&
    "$DOCKER" compose exec -T postgres sh -c 'dropdb -U "$POSTGRES_USER" colliedesk && createdb -U "$POSTGRES_USER" -O colliedesk colliedesk' &&
    "$DOCKER" compose exec -T postgres sh -c 'pg_restore -U "$POSTGRES_USER" -d colliedesk --exit-on-error' <colliedesk.dump &&
    "$DOCKER" compose run --rm --no-deps -T server 'find /data/attachments -mindepth 1 -delete && tar -C /data/attachments -xf -' <attachments.tar 2>/dev/null) ||
    fail 'the documented restore failed'
  use_image "$PREVIOUS"
  # The installer kept the compose file it replaced: the previous image reads its settings from the
  # environment again (docs/self-host/upgrade.md).
  if [ -f "$TMP/compose.yaml.bak" ]; then mv "$TMP/compose.yaml.bak" "$TMP/compose.yaml"; fi
  migrate || fail "$PREVIOUS did not take its restored database"
  check compare "$TMP/rolled-back" '' "$TMP/before" || fail 'the restored install differs from the backup'
  step 'the install is the backup again'
}

api() { curl -fsS "http://localhost:$PORT$1" -H "Authorization: Bearer $2"; }
sign_in() {
  link=$(dc exec -T server /app/collie pair --workspace "$1" --email "$2" 2>/dev/null | grep -E '^http' | tail -n 1)
  [ -n "$link" ] || fail "collie pair printed no link for $2 in $1"
  curl -fsS -X POST "http://localhost:$PORT/api/v1/auth/redeem" -H 'Content-Type: application/json' \
    -d "{\"token\":\"${link#*token=}\",\"session_type\":\"bearer\",\"label\":\"upgrade test\"}" |
    sed -n 's/.*"token":"\([^"]*\)".*/\1/p'
}
ids() { echo "SELECT id FROM $1 WHERE workspace_id = (SELECT id FROM workspaces WHERE slug = '$2');" | psql_as postgres colliedesk -At; }
# The inbox of a workspace lists its conversations and no conversation or contact of another, and
# another workspace's conversation is not found.
check_inbox() {
  slug=$1 email=$2
  token=$(sign_in "$slug" "$email")
  [ -n "$token" ] || fail "could not sign in to $slug"
  inbox=$(api /api/v1/conversations "$token") || fail "the inbox of $slug did not load"
  # Every id in the answer, one per line.
  printf '%s\n' "$inbox" | tr -c '0-9a-f-' '\n' | grep -E '^[0-9a-f-]{36}$' | sort -u >"$TMP/inbox-$slug.ids"
  ids conversations "$slug" >"$TMP/own"
  found=$(grep -cxF -f "$TMP/own" "$TMP/inbox-$slug.ids" || :)
  [ "$found" -gt 0 ] || fail "the inbox of $slug shows none of its conversations: $inbox"
  for other in acme beta cobalt; do
    [ "$other" = "$slug" ] && continue
    { ids conversations "$other"; ids contacts "$other"; } >"$TMP/foreign"
    if grep -qxF -f "$TMP/foreign" "$TMP/inbox-$slug.ids"; then fail "the inbox of $slug shows rows of $other"; fi
    status=$(curl -sS -o /dev/null -w '%{http_code}' "http://localhost:$PORT/api/v1/conversations/$(head -n 1 "$TMP/foreign")" -H "Authorization: Bearer $token")
    [ "$status" = 404 ] || fail "$slug reading a conversation of $other answered $status, want 404"
  done
  step "$slug: the inbox lists $found of its conversations and nothing of the other workspaces"
}
# help_page HOST PATH: the status and the redirect of a help center page asked of HOST; the page goes
# to $TMP/page.html.
help_page() {
  curl -sS -o "$TMP/page.html" -w '%{http_code} %{redirect_url}' -H "Host: $1" "http://localhost:$PORT$2" || echo 'no answer'
}
# expect_page HOST PATH ANSWER [HEADING]: the page answers ANSWER (status and redirect) and shows HEADING.
expect_page() {
  answer=$(help_page "$1" "$2")
  [ "$answer" = "$3" ] || fail "$1$2 answered '$answer', want '$3'"
  [ -z "${4:-}" ] || grep -qF "<h1>$4" "$TMP/page.html" || fail "$1$2 does not show $4"
}
# Each help center keeps its address through the upgrade with no action and serves its published
# articles there: acme's path moves to its active custom domain, which serves the article; beta's,
# whose custom domain is still pending, serves at the path. An article three collections below beta's
# team-only collection stays off, and no help center serves another workspace's article. beta's second
# help center (a fixture after 1.1.0) shows its own collection and not the primary's.
check_help_center() {
  app=localhost:$PORT
  expect_page "$app" /help/acme/a/1-reset-your-password "301 http://help.acme.example:$PORT/a/1-reset-your-password"
  expect_page help.acme.example /a/1-reset-your-password '200 ' 'Reset your password'
  expect_page help.acme.example /a/3-internal-refund-rules '404 '
  expect_page "$app" /help/beta/a/3-internal-refund-rules '200 ' 'Internal refund rules'
  expect_page "$app" /help/beta/a/4-chargeback-playbook '404 '
  if [ "$(echo "SELECT count(*) FROM help_centers WHERE workspace_id = '$beta' AND handle = 'mobile';" | psql_as postgres colliedesk -At)" = 1 ]; then
    expect_page "$app" /help/beta/mobile/a/5-install-the-app '200 ' 'Install the app'
    expect_page "$app" /help/beta/mobile/a/3-internal-refund-rules '404 '
    expect_page "$app" /help/beta/a/5-install-the-app '404 '
  fi
  step 'help centers keep their address and their own rows'
}

if [ "$RESTORE" = before ]; then
  restore_one_workspace "$PREVIOUS"
  roll_back
fi

# The upgrade: the candidate's migrate, then the same snapshot over the previous release's columns.
if [ "$WAIT" -gt 0 ]; then
  waited=0
  until "$DOCKER" image inspect "$CANDIDATE" >/dev/null 2>&1; do
    [ "$waited" -lt "$WAIT" ] || fail "candidate image $CANDIDATE did not appear within ${WAIT}s"
    sleep 1
    waited=$((waited + 1))
  done
fi
step "upgrading to $CANDIDATE ($("$DOCKER" run --rm "$CANDIDATE" version))"
use_image "$CANDIDATE"
server_run '/app/collie migrate' >"$TMP/migrate.out" 2>&1 || { cat "$TMP/migrate.out" >&2; fail "$CANDIDATE could not migrate the previous release's database"; }
echo 'SELECT name FROM schema_migrations ORDER BY name;' | psql_as postgres colliedesk -At >"$TMP/candidate-migrations"
grep -vxF -f "$TMP/previous-migrations" "$TMP/candidate-migrations" >"$TMP/new-migrations" || :
# Declared changes count only when the migration that makes them is part of this upgrade.
: >"$TMP/allowed"
grep -v -e '^#' -e '^$' "$FIXTURE/allowed-changes.tsv" >"$TMP/declared" || :
while IFS="$tab" read -r table column migration reason; do
  [ -n "$reason" ] || fail "allowed-changes.tsv: $table $column has no migration and reason"
  if grep -qxF "$migration" "$TMP/new-migrations"; then
    printf 'allow\t%s\t%s\t%s\n' "$table" "$column" "$migration" >>"$TMP/allowed"
  fi
done <"$TMP/declared"
step "$(grep -c . "$TMP/new-migrations" || :) new migrations, $(grep -c . "$TMP/allowed" || :) declared changes"
check compare "$TMP/after" '' "$TMP/before" "$TMP/allowed" || fail "upgrading to $CANDIDATE lost or changed data (above)"
diff "$TMP/files.before" "$TMP/files.now" >&2 || fail 'the upgrade changed stored files (above)'
# The help center check must catch a reader that reads another workspace's help centers.
{ echo 'BEGIN;'
  echo 'ALTER POLICY help_center_isolation ON help_centers USING (true);'
  echo "DO \$\$ BEGIN EXECUTE format('CREATE POLICY upgrade_selftest_reader_leak ON help_centers FOR SELECT TO %I USING (true)',
    (SELECT roles[1] FROM pg_policies WHERE schemaname = current_schema() AND tablename = 'help_centers' AND policyname = 'help_center_isolation')); END \$\$;"
  echo "SET upgrade.mode = 'snapshot'; SET upgrade.workspace = ''; SET upgrade.allow = 'allow';"
  echo 'CREATE TEMP TABLE input (kind text, a text, b text, c text);'
  echo "INSERT INTO input (kind) VALUES ('nofiles');"
  cat "$FIXTURE/check.sql"
} | psql_as postgres colliedesk >"$TMP/selftest" 2>&1 && fail 'the check passed a help center that reads another workspace'
grep -q '^problem.help_centers: the reader of help center [0-9a-f-]* reads [0-9]* rows of other workspaces' "$TMP/selftest" ||
  { cat "$TMP/selftest" >&2; fail 'the check missed a help center that reads another workspace'; }

# The upgraded server boots and serves each workspace its own inbox.
step 'serving the upgraded install'
dc up -d --wait server >/dev/null 2>&1 || fail "$CANDIDATE did not become healthy on the upgraded database"
check_inbox acme owner@acme.example
check_inbox beta admin@beta.example
check_help_center

# The settings the previous release read from the environment are in the database now, imported once,
# and the doctor says they can go from the environment (exit 1: warnings, no error). From 1.0.0 the
# installer's compose file no longer passes them, so a previous release from then on already keeps
# them in its database: the operator set SMTP there, which the new installer below must keep.
if grep -q 'SMTP_HOST' "$TMP/compose.yaml"; then
  [ "$(dc exec -T server /app/collie config get smtp.host 2>/dev/null)" = 'smtp.host=smtp.invalid' ] ||
    fail 'the candidate did not import SMTP_HOST into its database'
  [ "$(dc exec -T server /app/collie config get trusted_proxies 2>/dev/null)" = 'trusted_proxies=127.0.0.0/8,10.9.0.0/16' ] ||
    fail 'the candidate did not import TRUSTED_PROXIES into its database'
  imports=$(echo "SELECT count(*) FROM operator_audit WHERE action = 'env.import';" | psql_as postgres colliedesk -At)
  [ "$imports" -ge 1 ] || fail 'the import from the environment left no audit line'
  doctor_status=0
  dc exec -T server /app/collie config doctor >"$TMP/doctor.out" 2>&1 || doctor_status=$?
  [ "$doctor_status" = 1 ] && grep -q 'SMTP_HOST is still set in the environment and equals' "$TMP/doctor.out" ||
    { cat "$TMP/doctor.out" >&2; fail "collie config doctor exited $doctor_status, want 1 naming SMTP_HOST still in the environment"; }
  dc logs --no-color server 2>/dev/null | grep -q 'a setting is still in the environment' ||
    fail 'the candidate did not warn that settings are still in the environment'
  dc restart server >/dev/null 2>&1 && dc up -d --wait server >/dev/null 2>&1 || fail "$CANDIDATE did not restart"
  [ "$(echo "SELECT count(*) FROM operator_audit WHERE action = 'env.import';" | psql_as postgres colliedesk -At)" = "$imports" ] ||
    fail 'a restart imported the environment again'
  step 'settings imported from the environment once; the doctor names the leftovers'
else
  dc exec -T server /app/collie config set smtp.host=smtp.invalid >/dev/null 2>&1 ||
    fail 'collie config set smtp.host failed on the upgraded install'
  step 'the previous release passed no settings in the environment; SMTP set in the database'
fi

# The operator then runs the new installer on the same directory: it keeps the compose file it replaces as
# compose.yaml.bak, passes only the bootstrap variables, imports the settings .env still holds through
# --stdin (a group the database lacks; the others are kept) and keeps the workspaces it already made.
step 'running the new installer again on the upgraded install'
cp "$TMP/compose.yaml" "$TMP/compose.previous"
touch "$TMP/.initialized"
# PostgreSQL cannot open data another major wrote, so the installer must keep the major the volume holds.
pg_major() { echo 'SHOW server_version_num;' | psql_as postgres postgres -At | cut -c1-2; }
major_before=$(pg_major)
echo 'INTERNAL_SIGNUP_EMAILS=@upgrade.example' >>"$TMP/.env"
echo 'SMTP_HOST=smtp.changed.invalid' >>"$TMP/.env"
rerun=$(COLLIE_DESK_IMAGE=$CANDIDATE sh "$ROOT/install.sh" --dir "$TMP" --name 'Upgrade Desk' --email owner@acme.example </dev/null 2>&1) ||
  { printf '%s\n' "$rerun" >&2; fail 'the new installer failed on the upgraded install'; }
printf '%s\n' "$rerun" | grep -q 'Existing workspace initialization was kept' || { printf '%s\n' "$rerun" >&2; fail 'the installer did not keep the existing install'; }
if printf '%s\n' "$rerun" | grep -q 'Operator console (one-time link)'; then fail 'the installer printed an operator link again'; fi
# A compose file the installer writes the same stays as it is, with no backup.
if cmp -s "$TMP/compose.previous" "$TMP/compose.yaml"; then
  [ ! -e "$TMP/compose.yaml.bak" ] || fail 'the installer kept a backup of a compose file it did not change'
else
  cmp -s "$TMP/compose.previous" "$TMP/compose.yaml.bak" || fail 'the installer did not keep the compose file it replaced as compose.yaml.bak'
fi
if grep -q 'SMTP_HOST' "$TMP/compose.yaml"; then fail 'the new compose file still passes SMTP_HOST'; fi
[ "$(pg_major)" = "$major_before" ] || fail "the installer moved the database off PostgreSQL $major_before"
grep -Eq "^    image: postgres:${major_before}[.-]" "$TMP/compose.yaml" ||
  fail "the new compose file does not run PostgreSQL $major_before, the major of the database volume"
[ "$(dc exec -T server /app/collie config get internal_signup.emails 2>/dev/null)" = 'internal_signup.emails=@upgrade.example' ] ||
  fail 'the installer did not import INTERNAL_SIGNUP_EMAILS from .env'
[ "$(dc exec -T server /app/collie config get smtp.host 2>/dev/null)" = 'smtp.host=smtp.invalid' ] ||
  fail 'the installer replaced a group the database already held'
dc exec -T server /app/collie config doctor >"$TMP/doctor.out" 2>&1 || :
if grep -q 'SMTP_HOST' "$TMP/doctor.out"; then cat "$TMP/doctor.out" >&2; fail 'with the new compose file the doctor still names SMTP_HOST'; fi
check_inbox acme owner@acme.example
check_help_center
step 'the installer moved the settings and kept the install and the old compose file'

if [ "$RESTORE" = after ]; then
  restore_one_workspace "$CANDIDATE"
  roll_back
  dc up -d --wait server >/dev/null 2>&1 || fail "$PREVIOUS did not become healthy after the rollback"
  check_inbox acme owner@acme.example
fi

step "passed: $PREVIOUS -> $CANDIDATE keeps every row and file; both restores work"
