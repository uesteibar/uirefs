#!/bin/sh
# Print the CHANGELOG.md section of a release, for the GitHub release notes.
#
#   scripts/release-notes.sh v0.1.0
set -eu
cd "$(dirname "$0")/.."
tag=${1:?usage: scripts/release-notes.sh vX.Y.Z}
out=$(awk -v t="$tag" '$0 ~ "^## " t "( |$)" {on=1; next} /^## /{on=0} on' CHANGELOG.md | sed '/./,$!d')
[ -n "$out" ] || { echo "no section for $tag in CHANGELOG.md" >&2; exit 1; }
printf '%s\n' "$out"
