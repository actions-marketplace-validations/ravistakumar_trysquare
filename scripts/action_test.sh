#!/usr/bin/env bash
# Tests scripts/action.sh against a fixture repository with a regression.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
root=$(dirname "$here")
tmp=$(mktemp -d "${TMPDIR:-/tmp}/trysquare-action.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

(cd "$root" && go build -o "$tmp/trysquare" ./cmd/trysquare)

repo="$tmp/repo"
mkdir -p "$repo"
git -C "$repo" init -q -b main
git -C "$repo" config user.email test@example.com
git -C "$repo" config user.name test
git -C "$repo" config commit.gpgsign false
printf 'module example.com/calc\n\ngo 1.25\n' >"$repo/go.mod"
printf 'package calc\n\nfunc Add(a, b int) int { return a + b }\n' >"$repo/calc.go"
printf 'package calc\n\nimport "testing"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 {\n\t\tt.Fatal("bad")\n\t}\n}\n' >"$repo/calc_test.go"
git -C "$repo" add -A
git -C "$repo" commit -qm base
base=$(git -C "$repo" rev-parse HEAD)
printf 'package calc\n\nfunc Add(a, b int) int { return a - b }\n' >"$repo/calc.go"

fail() { echo "FAIL: $*" >&2; exit 1; }

# The shell that runs action.sh: SHELL_FOR_ACTION, else bash. macOS's
# /bin/bash is 3.2, which treats an empty array under set -u as unset.
run_case() { # name, extra env...
	local name=$1; shift
	: >"$tmp/$name.summary"; : >"$tmp/$name.output"
	(cd "$repo" && env TRYSQUARE_BIN="$tmp/trysquare" BASE="$base" ARGS="--no-mutation --store $tmp/$name.store" \
		GITHUB_STEP_SUMMARY="$tmp/$name.summary" GITHUB_OUTPUT="$tmp/$name.output" "$@" \
		"${SHELL_FOR_ACTION:-bash}" "$root/scripts/action.sh") >"$tmp/$name.log" 2>&1 || { local code=$?; cat "$tmp/$name.log" >&2; fail "$name: action.sh exited $code"; }
}

run_case plain COMMENT=true IS_FORK=false
grep -qx 'verdict=fail' "$tmp/plain.output" || fail "plain: no verdict=fail in GITHUB_OUTPUT: $(cat "$tmp/plain.output")"
grep -qx 'status=complete' "$tmp/plain.output" || fail "plain: no status=complete"
grep -q '^run-id=run_' "$tmp/plain.output" || fail "plain: no run-id"
grep -q '^report-path=.*report.md$' "$tmp/plain.output" || fail "plain: no report-path"
grep -q '## trysquare: fail' "$tmp/plain.summary" || fail "plain: summary lacks the report"
if grep -q 'comment skipped' "$tmp/plain.summary"; then fail "plain: comment skipped on a same-repo pull request"; fi

run_case fork COMMENT=true IS_FORK=true
grep -q 'comment skipped: pull request from a fork' "$tmp/fork.summary" || fail "fork: no skip note in the summary"

# No extra flags (the action's default), under every bash at hand.
for sh in bash /bin/bash; do
	command -v "$sh" >/dev/null || continue
	SHELL_FOR_ACTION=$sh run_case noargs COMMENT=false IS_FORK=false ARGS=
	grep -qx 'verdict=fail' "$tmp/noargs.output" || fail "noargs ($sh): no verdict=fail in GITHUB_OUTPUT: $(cat "$tmp/noargs.output")"
	rm -rf "$repo/.trysquare"
done

# The series comes from the branch, not from git: pull request checkouts are
# detached, and every pull request would otherwise share one series.
run_case series COMMENT=false IS_FORK=false SERIES=feat/x
ev=$(dirname "$(sed -n 's/^report-path=//p' "$tmp/series.output")")/evidence.json
grep -q '"series": "feat/x"' "$ev" || fail "series: evidence does not record series feat/x: $(grep series "$ev")"

# Cache keys: a ref cannot contain ":", so the restore prefix of branch feat
# cannot match the keys of branch feat-2.
grep -q "key: 'trysquare:\${{ github.head_ref || github.ref_name }}:\${{ github.run_id }}'" "$root/action.yml" || fail "cache key is not trysquare:<ref>:<run id>"
grep -q "restore-keys: 'trysquare:\${{ github.head_ref || github.ref_name }}:'\$" "$root/action.yml" || fail "restore-keys is not trysquare:<ref>:"
if command -v ruby >/dev/null; then
	ruby -ryaml -e 'YAML.load_file(ARGV[0])' "$root/action.yml" || fail "action.yml is not valid YAML"
fi
if grep -q -- '--edit-last' "$root/action.yml"; then fail "action.yml still edits the last comment instead of trysquare's own"; fi

# The sticky comment: with a fake gh that records its calls.
mkdir -p "$tmp/bin"
cat >"$tmp/bin/gh" <<'GH'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"$GH_LOG"
for a in "$@"; do
	case $a in body=@*) cp "${a#body=@}" "$GH_LOG.body" ;; esac
done
if [[ " $* " == *" --jq "* ]]; then printf '%s' "${FAKE_IDS:-}"; fi
GH
chmod +x "$tmp/bin/gh"
printf '## trysquare: pass\n' >"$tmp/report.md"
comment_case() { # name, fake ids
	: >"$tmp/$1.gh"
	env PATH="$tmp/bin:$PATH" GH_LOG="$tmp/$1.gh" FAKE_IDS="$2" GH_REPO=o/r PR=7 REPORT="$tmp/report.md" \
		bash "$root/scripts/comment.sh" >"$tmp/$1.log" 2>&1 || { cat "$tmp/$1.log" >&2; fail "$1: comment.sh failed"; }
}
comment_case comment-new ''
grep -q '^api repos/o/r/issues/7/comments -F body=@' "$tmp/comment-new.gh" || fail "comment-new: no new comment posted: $(cat "$tmp/comment-new.gh")"
grep -qx '<!-- trysquare -->' "$tmp/comment-new.gh.body" || fail "comment-new: body lacks the marker"
grep -q 'trysquare: pass' "$tmp/comment-new.gh.body" || fail "comment-new: body lacks the report"
grep -q 'user.type == "Bot"' "$tmp/comment-new.gh" || fail "comment-new: lookup does not keep to bot comments"
comment_case comment-edit $'42\n99'
grep -q '^api -X PATCH repos/o/r/issues/comments/42 -F body=@' "$tmp/comment-edit.gh" || fail "comment-edit: marked comment 42 not edited: $(cat "$tmp/comment-edit.gh")"
if grep -q 'issues/7/comments -F' "$tmp/comment-edit.gh"; then fail "comment-edit: posted a second comment"; fi

echo ok
