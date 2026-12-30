#!/bin/sh
# Fails when nothing, not even a test, calls a Go function. go vet does not look for these.
set -eu
cd "$(dirname "$0")/../../server"
dead=$(go run golang.org/x/tools/cmd/deadcode@v0.54.0 -test ./...)
[ -z "$dead" ] && exit 0
echo "$dead"
echo 'Nothing calls the functions above: delete them.' >&2
exit 1
