#!/bin/sh
# Cut a release: bump the version, write the CHANGELOG section, run the checks, commit and tag. It never pushes.
#
#   scripts/release.sh patch|minor|major|X.Y.Z [--dry-run]
#
# The notes come from the "## Unreleased" section of CHANGELOG.md when it has text; otherwise from the commit
# subjects since the last tag. Edit CHANGELOG.md first if you want better notes, or amend after:
# `git commit --amend` and `git tag -f -a vX.Y.Z -F <notes>` before you push.
#
# Publishing is `git push origin main vX.Y.Z`: the tag starts .github/workflows/release.yml, which builds the
# four binaries and creates the GitHub release with this CHANGELOG section as its notes.
set -eu

cd "$(dirname "$0")/.."

usage() { echo "usage: scripts/release.sh patch|minor|major|X.Y.Z [--dry-run]" >&2; exit 2; }
die() { echo "release: $*" >&2; exit 1; }

[ $# -ge 1 ] || usage
LEVEL=$1
DRY=0
[ "${2:-}" = "--dry-run" ] && DRY=1

branch=$(git rev-parse --abbrev-ref HEAD)
[ "$branch" = "main" ] || die "run it on main (you are on $branch)"
[ -z "$(git status --porcelain --untracked-files=no)" ] || die "the working tree has uncommitted changes"
if git remote get-url origin >/dev/null 2>&1 && git fetch -q origin main 2>/dev/null; then
	[ "$(git rev-parse HEAD)" = "$(git rev-parse origin/main)" ] || die "main differs from origin/main: pull or push first"
fi

LAST=$(git describe --tags --abbrev=0 --match 'v[0-9]*' 2>/dev/null || true)
cur=${LAST#v}
[ -n "$cur" ] || cur=0.0.0
IFS=. read -r MA MI PA <<EOF
$cur
EOF
case $LEVEL in
major) NEXT=$((MA + 1)).0.0 ;;
minor) NEXT=$MA.$((MI + 1)).0 ;;
patch) NEXT=$MA.$MI.$((PA + 1)) ;;
[0-9]*.[0-9]*.[0-9]*) NEXT=$LEVEL ;;
*) usage ;;
esac
TAG=v$NEXT
git rev-parse -q --verify "refs/tags/$TAG" >/dev/null && die "$TAG already exists"
RANGE=${LAST:+$LAST..}HEAD
[ -n "$(git log --format=%h "$RANGE")" ] || die "no commits since $LAST"

# Notes: the Unreleased section, or the commit subjects.
unreleased=$(awk '/^## Unreleased/{on=1;next} /^## /{on=0} on' CHANGELOG.md | sed '/./,$!d')
if [ -n "$(printf '%s' "$unreleased" | tr -d '[:space:]')" ]; then
	notes=$unreleased
	from="CHANGELOG.md (Unreleased)"
else
	notes=$(git log --no-merges --format='- %s' "$RANGE" | grep -v '^- Release v')
	from="commit subjects since ${LAST:-the first commit}"
fi

# Skills ship separately (npx skills update): a changed skill needs a new `version` in its frontmatter.
stale=
if [ -n "$LAST" ]; then
	for d in $(git diff --name-only "$LAST" HEAD -- skills | cut -d/ -f2 | sort -u); do
		[ -f "skills/$d/SKILL.md" ] || continue
		git diff "$LAST" HEAD -- "skills/$d/SKILL.md" | grep -q '^+version:' || stale="$stale $d"
	done
fi

echo "release $TAG (previous: ${LAST:-none}), notes from $from:"
echo
printf '%s\n' "$notes"
echo
[ -z "$stale" ] || echo "warning: these skills changed without a version bump:$stale"
[ "$DRY" -eq 0 ] || { echo "(dry run: nothing changed)"; exit 0; }

command -v just >/dev/null 2>&1 && just check || { go vet ./... && go test ./...; }

today=$(date +%Y-%m-%d)
tmp=$(mktemp)
trap 'rm -f "$tmp" "$tmp.notes"' EXIT
printf '%s\n' "$notes" >"$tmp.notes"
awk -v head="## $TAG ($today)" -v notes="$tmp.notes" '
	BEGIN { done = 0 }
	/^## Unreleased/ && !done {
		print; print ""; print head; print ""
		while ((getline l < notes) > 0) print l
		print ""; skip = 1; done = 1; next
	}
	skip && /^## / { skip = 0 }
	!skip { print }
' CHANGELOG.md >"$tmp"
mv "$tmp" CHANGELOG.md

git add CHANGELOG.md
git commit -q -m "Release $TAG"
{ echo "$TAG"; echo; cat "$tmp.notes"; } | git tag -a "$TAG" -F -
echo "committed and tagged $TAG. Check it: git show $TAG"
echo "publish: git push origin main $TAG"
