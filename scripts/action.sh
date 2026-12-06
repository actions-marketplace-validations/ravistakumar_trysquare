#!/usr/bin/env bash
# Runs trysquare verify for the GitHub Action and writes the step outputs.
#
# Environment: TRYSQUARE_BIN (default: trysquare), BASE, SERIES (the
# branch, for the trend), ARGS (extra verify flags, split on spaces), COMMENT, IS_FORK, GITHUB_OUTPUT,
# GITHUB_STEP_SUMMARY. Exits 0 for pass, warn and fail verdicts; the
# action's last step decides whether a fail fails the job. Exits non-zero
# only when trysquare could not do its job.
set -euo pipefail

bin=${TRYSQUARE_BIN:-trysquare}
summary=${GITHUB_STEP_SUMMARY:-/dev/null}
output=${GITHUB_OUTPUT:-/dev/null}

args=(verify --in-place --json --summary-file "$summary")
if [[ -n "${BASE:-}" ]]; then
	args+=(--base "$BASE")
fi
if [[ -n "${SERIES:-}" ]]; then
	args+=(--series "$SERIES")
fi
# ARGS is a list of flags, split on spaces on purpose; globbing is off so a
# "*" or "[x]" in it reaches trysquare as written.
set -f
# shellcheck disable=SC2206
extra=(${ARGS:-})
set +f

json=$(mktemp "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/trysquare-summary.XXXXXX")
trap 'rm -f "$json"' EXIT

code=0
# ${extra[@]+...}: bash 3.2 (macOS) treats an empty array as unset under set -u.
"$bin" "${args[@]}" ${extra[@]+"${extra[@]}"} >"$json" || code=$?
if [[ $code -ne 0 && $code -ne 1 ]]; then
	echo "trysquare could not verify this change (exit $code)" >&2
	exit "$code"
fi

# The JSON summary is indented one key per line; read the top-level strings.
field() {
	sed -n "s/^  \"$1\": \"\\(.*\\)\",\\{0,1\\}\$/\\1/p" "$json" | head -n 1
}
verdict=$(field verdict)
if [[ -z "$verdict" ]]; then
	echo "trysquare printed no verdict (exit $code); see the log above" >&2
	exit 2
fi
{
	echo "verdict=$verdict"
	echo "status=$(field status)"
	echo "run-id=$(field run_id)"
	echo "report-path=$(field report_path)"
} >>"$output"

if [[ "${COMMENT:-true}" == "true" && "${IS_FORK:-false}" == "true" ]]; then
	printf '\n> comment skipped: pull request from a fork (the token cannot write to the base repository)\n' >>"$summary"
fi
