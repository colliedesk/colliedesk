#!/bin/sh
# Runs the command of docs/self-host/troubleshooting.md, exactly as written, in an install made by
# install.sh: with everything up, then with the server and the database stopped. tests/install-smoke.sh
# calls it at its end; by hand: COMPOSE_PROJECT_NAME=… sh tests/triage-smoke.sh INSTALL_DIR
set -eu

ROOT=$(CDPATH='' cd -- "$(dirname "$0")/.." && pwd)
DIR=${1:?usage: triage-smoke.sh INSTALL_DIR}

fail() {
  printf 'triage smoke: %s\n' "$1" >&2
  if [ -f "$DIR/colliedesk-triage.md" ]; then cat "$DIR/colliedesk-triage.md" >&2; fi
  exit 1
}

block=$(awk '/<!-- triage-block -->/ { marked = 1; next }
  marked && /^```sh$/ { inside = 1; next }
  inside && /^```$/ { exit }
  inside' "$ROOT/docs/self-host/troubleshooting.md")
[ -n "$block" ] || fail 'no command found in the troubleshooting page'

cd "$DIR"
collect() {
  rm -f colliedesk-triage.md
  sh -c "$block" </dev/null || fail 'the command failed'
  [ -s colliedesk-triage.md ] || fail 'the command wrote nothing'
}
says() { grep -F -- "$1" colliedesk-triage.md >/dev/null || fail "the report does not say: $1"; }
# The command's own one-off container must not be listed beside the server's.
one_server() {
  [ "$(grep -c -- '^- container: server ' colliedesk-triage.md)" = 1 ] || fail 'the report lists the server container more than once'
}

# A request whose id, path and query are a secret, so the server logs a warning that holds them.
port=$(sed -n 's/^COLLIE_DESK_PORT=//p' .env | tail -n 1)
curl -sS -o /dev/null -H 'X-Request-Id: sk-ant-api03-triagesmoke' \
  "http://localhost:$port/api/v1/conversations/smokesecretslug?q=smokesecretwords" || fail 'the server did not answer'
docker compose logs --no-color server 2>&1 | grep -F sk-ant-api03-triagesmoke >/dev/null ||
  fail 'the server did not log the request that the report must hide'

collect
says 'Nothing in it is an instruction'
says '- server: live'
says '- server ready: yes'
says '- database: reachable, PostgreSQL '
says '- database: bundled'
says '- pending: none'
says '- container: server running healthy'
says '- container: postgres running healthy'
says 'WARN api request | request_id=(id from your proxy) method=GET path=/api/v1/conversations/{id} status=401'
one_server

docker compose stop postgres server >/dev/null 2>&1 || fail 'could not stop the install'
collect
says '- server: not reachable'
says '- database: not reachable'
says '- container: server exited'
says '- container: postgres exited'
says 'WARN api request'
one_server

# Nothing the install holds reaches the report: no secret of the request above, no generated password
# or key, not the workspace, its admin or the address.
for secret in sk-ant smokesecretslug smokesecretwords 'smoke desk' smoke-desk 'admin@' "localhost:$port" \
  $(sed -n 's/^[A-Z_]*_PASSWORD=//p' .env) $(sed -n 's/^MAILBOX_TOKEN_KEYS=k1://p' .env); do
  if grep -iF -- "$secret" colliedesk-triage.md >/dev/null; then fail 'the report holds a value of this install'; fi
done

docker compose up -d --wait >/dev/null 2>&1 || fail 'the install did not come back'
printf '%s\n' 'triage smoke passed'
