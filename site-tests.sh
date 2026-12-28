#!/bin/bash
# Tests the website in Chrome and Safari's engine on your own Mac, and notes in .github/site-tested that it passed:
#   ./site-tests.sh
# Commit that file with your change. The workflow then doesn't wait for one of GitHub's Macs to test the same again.
#
# The note is a hash of the folder site/, so it doesn't count after any other change there. The setup guide isn't in it:
# the site only has a copy, which no test looks at.
#   ./site-tests.sh check    whether the last commit has a note that fits
set -euo pipefail
cd "$(dirname "$0")"
note=.github/site-tested

if [ "${1:-}" = check ]; then
  [ "$(grep -v '^#' "$note" 2>/dev/null)" = "$(git rev-parse HEAD:site)" ]
  exit
fi
[ $# = 0 ] || { echo "site-tests: unknown command: $1" >&2; exit 1; }
[ "$(uname -s)" = Darwin ] || { echo "site-tests: this needs a Mac, for Safari's engine with its own video player" >&2; exit 1; }

# The hash that git will give site/ once everything in it is committed.
index=$(mktemp -d)
trap 'rm -rf "$index"' EXIT
hash() {
  rm -f "$index/i"
  GIT_INDEX_FILE=$index/i git read-tree HEAD
  GIT_INDEX_FILE=$index/i git add -A site
  GIT_INDEX_FILE=$index/i git write-tree --prefix=site/
}

before=$(hash)
(cd site && npm ci --no-audit --no-fund && npx playwright install webkit && npm test)
[ "$(hash)" = "$before" ] || { echo "site-tests: site/ changed during the tests; run them again" >&2; exit 1; }
printf '# Written by ./site-tests.sh when all tests passed, for this version of site/.\n%s\n' "$before" > "$note"
echo "passed; commit $note with your change"
