#!/bin/sh
# GTG release helper. Create an annotated release tag LOCALLY after all
# checks pass, then print (but never run) the push commands.
#
# Usage: scripts/release.sh v0.2.0        (stable)
#        scripts/release.sh v0.2.0-rc.1    (pre-release)
#
# The owner runs this on the main branch after the release candidate has
# been merged (fast-forward or squash) and main has been pushed. The
# release workflow then builds dist/, runs on the tag push
# (.github/workflows/release.yml), and attaches dist artifacts.
#
# This script never pushes and never creates anything on the remote.
# It tags LOCALLY and prints the commands the owner must run.

set -eu

die() {
  printf 'release: %s\n' "$1" >&2
  exit 1
}

if [ "$#" -ne 1 ]; then
  printf 'usage: scripts/release.sh vMAJOR.MINOR.PATCH[-rc.N]\n' >&2
  exit 2
fi

TAG=$1
case "$TAG" in
  *[!A-Za-z0-9.-]* | "" )
    die "tag contains illegal characters" ;;
esac
case "$TAG" in
  v[0-9]*.[0-9]*.[0-9]*) ;;
  *) die "tag must look like vMAJOR.MINOR.PATCH or vMAJOR.MINOR.PATCH-rc.N" ;;
esac
case "$TAG" in
  *-rc.*) IS_RC=1 ;;
  *) IS_RC=0 ;;
esac

command -v git >/dev/null 2>&1 || die "git not found"
ROOT=$(git rev-parse --show-toplevel 2>/dev/null) || die "not inside a git repository"
cd "$ROOT"

BRANCH=$(git symbolic-ref --quiet --short HEAD) || die "detached HEAD; check out main first"
[ "$BRANCH" = "main" ] || die "refusing to tag: branch is $BRANCH, want main (releases tag main after merge)"

if [ -n "$(git status --porcelain)" ]; then
  git status --short >&2
  die "working tree is not clean; commit or discard changes first"
fi

git fetch origin main --quiet || die "git fetch origin main failed"
HEAD_SHA=$(git rev-parse HEAD)
MAIN_SHA=$(git rev-parse FETCH_HEAD)
[ "$HEAD_SHA" = "$MAIN_SHA" ] || die "local main ($HEAD_SHA) != origin/main ($MAIN_SHA); fast-forward or push main first"

if ! command -v gh >/dev/null 2>&1; then
  die "gh CLI not found; CI on this HEAD cannot be verified automatically. Refusing to tag without green CI proof."
fi
CI_LINE=$(gh run list --branch main --commit "$HEAD_SHA" --limit 1 --json status,conclusion --jq '.[0] | .status + " " + .conclusion' 2>&1) || die "gh run list failed (auth?). Refusing to tag without green CI proof."
[ "$CI_LINE" = "completed success" ] || die "CI on HEAD is not green (got: ${CI_LINE:-no runs found}); refusing to tag"

printf 'CI on HEAD %.8s: %s\n' "$HEAD_SHA" "$CI_LINE"

printf 'zero-trace scan\n'
scripts/scan-traces.sh

printf 'go test ./... -count=1 (this may take a while)\n'
go test ./... -count=1 || die "tests failed; refusing to tag"

if git rev-parse -q --verify "refs/tags/$TAG" >/dev/null 2>&1; then
  die "tag $TAG already exists locally; delete it first if you really intend to re-tag"
fi

git tag -a "$TAG" -m "GTG $TAG"

printf '\nTag %s created LOCALLY at %s\n' "$TAG" "$HEAD_SHA"
printf 'Nothing has been pushed. Run these yourself:\n\n'
printf '  git push origin main\n'
printf '  git push origin %s\n\n' "$TAG"
if [ "$IS_RC" -eq 1 ]; then
  printf 'The pushed tag triggers .github/workflows/release.yml; the GitHub Release is created as a PRERELEASE for v*-rc.* tags.\n'
else
  printf 'The pushed tag triggers .github/workflows/release.yml; the GitHub Release is created as a stable release.\n'
fi
printf 'To attach the local tag push later instead, delete it with: git tag -d %s\n' "$TAG"
