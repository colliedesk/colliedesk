#!/bin/sh
# Checks the local test database in compose.yaml: tests run against `test-postgres`, which keeps its
# data in memory and skips fsync, since every test clones and drops databases and those fsyncs
# saturate a shared machine's disk. The `postgres` service is what a self-hosted server started from
# a clone keeps its data in, so it must stay crash-safe and must not start the test database.
set -eu

ROOT=$(CDPATH='' cd -- "$(dirname "$0")/.." && pwd)
cd "$ROOT"

fail() { echo "FAIL: $*" >&2; exit 1; }

docker compose --profile test config --format json >"${TMPDIR:-/tmp}/compose-test-$$.json"
default_services=$(docker compose config --services)
python3 -I - "${TMPDIR:-/tmp}/compose-test-$$.json" <<'EOF' || fail "compose.yaml test database"
import json, sys
services = json.load(open(sys.argv[1]))["services"]
settings = ("fsync=off", "synchronous_commit=off", "full_page_writes=off")
test = services.get("test-postgres")
if test is None:
    sys.exit("no test-postgres service under the test profile")
missing = [s for s in settings if s not in test.get("command", [])]
if missing:
    sys.exit(f"test-postgres keeps {missing}")
if not any(t.startswith("/var/lib/postgresql/data") for t in test.get("tmpfs", [])):
    sys.exit("test-postgres data is not on a tmpfs")
if [p.get("published") for p in test.get("ports", [])] != ["55442"]:
    sys.exit(f"test-postgres publishes {test.get('ports')}, expected 55442")
kept = " ".join(services["postgres"].get("command", []))
if any(s in kept for s in settings):
    sys.exit("postgres (self-hosted data) skips fsync")
EOF
rm -f "${TMPDIR:-/tmp}/compose-test-$$.json"

echo "$default_services" | grep -qx test-postgres && fail "docker compose up starts test-postgres without --profile test"

url='postgres://colliedesk:colliedesk@127.0.0.1:55442/colliedesk_test?sslmode=disable'
grep -qF "TEST_DATABASE_URL ?= $url" Makefile || fail "Makefile TEST_DATABASE_URL is not test-postgres"
grep -qF "'$url'" web/e2e/support/cli.ts || fail "web/e2e TEST_DATABASE_URL default is not test-postgres"

echo "compose-test-postgres-test: ok"
