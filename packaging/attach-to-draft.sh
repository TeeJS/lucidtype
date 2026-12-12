#!/usr/bin/env bash
# attach-to-draft.sh TAG FILE...: add files to the GitHub release for TAG,
# creating it as a DRAFT if no job has yet. Three jobs (Mac, Windows, Linux)
# do this at about the same time, so a "create" that loses the race is
# retried as an upload. Needs GH_TOKEN and GITHUB_REPOSITORY (set in CI).
set -euo pipefail
tag=$1; shift
for attempt in 1 2 3 4 5; do
  if gh release view "$tag" -R "$GITHUB_REPOSITORY" >/dev/null 2>&1; then
    gh release upload "$tag" "$@" -R "$GITHUB_REPOSITORY" --clobber && exit 0
  else
    gh release create "$tag" "$@" -R "$GITHUB_REPOSITORY" --draft --title "LucidType $tag" \
      --notes "Draft. Add the release notes before publishing." && exit 0
  fi
  echo "attempt $attempt failed; trying again in 10 s"
  sleep 10
done
echo "could not attach to release $tag" >&2
exit 1
