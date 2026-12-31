#!/bin/sh
# Fails on a TODO comment without an issue number. Dead Go functions: dead-functions.sh; unused web files
# and exports: knip (web/knip.json).
set -eu
cd "$(dirname "$0")/../.."

failed=0
report() {
    [ -z "$2" ] && return 0
    printf '%s\n%s\n\n' "$1" "$2" >&2
    failed=1
}

# Only a comment that starts with an uppercase TODO or FIXME. A type named Todo, context.TODO() and a
# status called 'TODO' are code.
todos() { # MARKERS FILE...
    markers=$1
    shift
    git grep -nIE "((^|[[:space:]{;])($markers)|^[[:space:]]*\*)[[:space:]]*(TODO|FIXME)([^[:alnum:]_]|\$)" -- "$@" |
        grep -vE '(TODO|FIXME)[[:space:]:]*\(?[[:alnum:]_./-]*#[0-9]+|/issues/[0-9]+' || true
}
report 'A TODO needs an issue number, like TODO(#12). Do it now, file an issue, or delete it:' "$(
    todos '//|/\*|<!--' '*.go' '*.ts' '*.tsx' '*.js' '*.jsx' '*.mjs' '*.css' '*.html'
    todos '--|/\*' '*.sql'
    todos '#' '*.sh' '*.yml' '*.yaml' '*.py' ':!.github/scripts/no-leftovers.sh'
)"
exit "$failed"
