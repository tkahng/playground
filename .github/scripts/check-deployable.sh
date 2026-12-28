#!/usr/bin/env bash
# Succeeds only if the commit is the newest on main, came from a merged pull
# request, and has exactly the files that passed the tests there.
#
# Only reads from GitHub, so it can be run by hand:
#   GITHUB_REPOSITORY=tkahng/playground GITHUB_SHA=<full sha> .github/scripts/check-deployable.sh
set -euo pipefail

repo="repos/$GITHUB_REPOSITORY"

refuse() {
  echo "::error::Not deploying $GITHUB_SHA: $1"
  exit 1
}

# The last commit of the pull request that was merged as this commit.
head=$(gh api "$repo/commits/$GITHUB_SHA/pulls" --jq "
  [.[] | select(.merged_at and .base.ref == \"main\" and .merge_commit_sha == \"$GITHUB_SHA\")][0].head.sha // empty")
[ -n "$head" ] || refuse "it is not a pull request merged into main."

# The same tree means the same files.
tree=$(gh api "$repo/git/commits/$GITHUB_SHA" --jq .tree.sha)
tested_tree=$(gh api "$repo/git/commits/$head" --jq .tree.sha)
[ "$tree" = "$tested_tree" ] || refuse "its files differ from the tested commit $head."

# The job names in test.yml. App 15368 is GitHub Actions.
for check in "Backend tests" "Frontend tests"; do
  passed=$(gh api --method GET "$repo/commits/$head/check-runs" \
    -f check_name="$check" -F app_id=15368 -f filter=latest \
    --jq '[.check_runs[].conclusion] | length > 0 and all(. == "success")')
  [ "$passed" = true ] || refuse "\"$check\" has not passed on $head."
done

# A run that waited or was started again may have an older commit.
newest=$(gh api "$repo/git/ref/heads/main" --jq .object.sha)
[ "$GITHUB_SHA" = "$newest" ] || refuse "main is now at $newest."

echo "$GITHUB_SHA has the files that passed the tests on $head."
