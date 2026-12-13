#!/usr/bin/env bash
# attach-to-draft.sh TAG FILE...: add files to the GitHub release for TAG,
# creating it as a DRAFT if no job has yet. Three jobs (Mac, Windows, Linux)
# do this at about the same time, so a "create" that loses the race is
# retried as an upload. Needs GH_TOKEN and GITHUB_REPOSITORY (set in CI).
#
# A beta tag (anything with a "-", like v0.4.2-beta.1) makes the draft a
# PRE-RELEASE: once published it's listed on the Releases page, but it never
# becomes the "latest" release that the README's download link points to.
set -euo pipefail
tag=$1; shift
title="LucidType $tag"
# (The ${kind[@]+...} form below keeps an empty list from tripping set -u
# on the Mac's old bash 3.2.)
kind=()
case "$tag" in
  *-*) kind=(--prerelease); title="LucidType $tag (beta)" ;;
esac
for attempt in 1 2 3 4 5; do
  if gh release view "$tag" -R "$GITHUB_REPOSITORY" >/dev/null 2>&1; then
    gh release upload "$tag" "$@" -R "$GITHUB_REPOSITORY" --clobber && exit 0
  else
    gh release create "$tag" "$@" -R "$GITHUB_REPOSITORY" --draft ${kind[@]+"${kind[@]}"} --title "$title" \
      --notes "Draft. Add the release notes before publishing." && exit 0
  fi
  echo "attempt $attempt failed; trying again in 10 s"
  sleep 10
done
echo "could not attach to release $tag" >&2
exit 1
