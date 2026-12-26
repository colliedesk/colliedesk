#!/bin/sh
# Keeps in a Go build cache only the entries one set of builds used, so the entry main saves stops
# growing. Go itself deletes an entry only after 5 days without use, and each main run saved what it
# restored plus what it built.
#
#   go-cache-prune.sh age CACHE     before the builds: make every entry look two hours old
#   go-cache-prune.sh sweep CACHE   after them: delete every entry no build used
#
# A build that uses an entry sets its time to now, but only when that time is over an hour old
# (mtimeInterval in Go's cmd/go/internal/cache). Entries saved minutes ago need the age step first:
# without it a sweep could not tell a used entry from an unused one.
set -eu

[ $# -eq 2 ] || { echo "usage: go-cache-prune.sh age|sweep CACHE" >&2; exit 2; }
cache=$2

# Entries are <hash>-a (actions) and <hash>-d (outputs); README, trim.txt and testexpire.txt stay.
entries() {
  find "$cache" -type f \( -name '*-a' -o -name '*-d' \) "$@"
}

case "$1" in
  age)
    # A first run has no cache yet.
    [ -d "$cache" ] || exit 0
    entries -exec touch -d '2 hours ago' {} +
    ;;
  sweep)
    before=$(du -sm "$cache" | cut -f1)
    # Nothing used means the builds did not run on this cache: keep it and fail.
    if [ -z "$(entries -mmin -60 | head -n 1)" ]; then
      echo "go-cache-prune: no build used $cache since it was aged; nothing deleted" >&2
      exit 1
    fi
    entries -mmin +60 -delete
    echo "go-cache-prune: $before MB before, $(du -sm "$cache" | cut -f1) MB after"
    ;;
  *) echo "usage: go-cache-prune.sh age|sweep CACHE" >&2; exit 2 ;;
esac
