#!/usr/bin/env bash
# Posts the trysquare report as a sticky pull request comment: edits the
# comment trysquare posted before (a bot comment that starts with the
# marker), or posts a new one. Other comments, the same bot's included,
# are never touched.
#
# Environment: PR (number), REPORT (markdown file), GH_REPO (owner/name),
# GH_TOKEN. Needs gh.
set -euo pipefail

marker='<!-- trysquare -->'
body=$(mktemp "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/trysquare-comment.XXXXXX")
trap 'rm -f "$body"' EXIT
{ echo "$marker"; cat "$REPORT"; } >"$body"

ids=$(gh api --paginate "repos/$GH_REPO/issues/$PR/comments" \
	--jq ".[] | select(.user.type == \"Bot\" and (.body | startswith(\"$marker\"))) | .id")
id=${ids%%$'\n'*}
if [[ -n "$id" ]]; then
	gh api -X PATCH "repos/$GH_REPO/issues/comments/$id" -F "body=@$body" >/dev/null
else
	gh api "repos/$GH_REPO/issues/$PR/comments" -F "body=@$body" >/dev/null
fi
