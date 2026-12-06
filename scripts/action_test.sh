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

# Extra flags are split on spaces but never glob-expanded: with a file
# named globx.store present, "glob[x].store" must stay as written.
mkdir -p "$tmp/globx.store"
run_case glob COMMENT=false IS_FORK=false ARGS="--no-mutation --store $tmp/glob[x].store"
[[ -d "$tmp/glob[x].store/runs" ]] || fail "glob: ARGS was glob-expanded (no runs in the literal glob[x].store)"
rm -rf "$repo/.trysquare"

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
# The lookup edits only comments posted by the workflow token's bot that
# start with the marker: not a human's, not another app's.
filter=$(sed -n 's/.* --jq \(.*\)$/\1/p' "$tmp/comment-new.gh")
if command -v jq >/dev/null; then
	got=$(printf '%s' '[{"id":1,"user":{"type":"Bot","login":"other-app[bot]"},"body":"<!-- trysquare -->\nx"},{"id":2,"user":{"type":"User","login":"someone"},"body":"<!-- trysquare -->\nx"},{"id":3,"user":{"type":"Bot","login":"github-actions[bot]"},"body":"hello"},{"id":4,"user":{"type":"Bot","login":"github-actions[bot]"},"body":"<!-- trysquare -->\nx"}]' | jq -r "$filter")
	[[ "$got" == "4" ]] || fail "comment lookup selects \"$got\", want only 4 (github-actions[bot] with the marker); filter: $filter"
fi
comment_case comment-edit $'42\n99'
grep -q '^api -X PATCH repos/o/r/issues/comments/42 -F body=@' "$tmp/comment-edit.gh" || fail "comment-edit: marked comment 42 not edited: $(cat "$tmp/comment-edit.gh")"
if grep -q 'issues/7/comments -F' "$tmp/comment-edit.gh"; then fail "comment-edit: posted a second comment"; fi

# install.sh against a release built by scripts/release.sh (this platform
# only), served by a fake curl that maps release URLs to local files.
rel="$tmp/release"
mkdir -p "$tmp/fakecurl"
case "$(uname -s)" in Linux) os=linux ;; Darwin) os=darwin ;; esac
case "$(uname -m)" in x86_64 | amd64) arch=amd64 ;; *) arch=arm64 ;; esac
TARGETS="$os/$arch" "${SHELL_FOR_ACTION:-bash}" "$root/scripts/release.sh" v0.1.0 "$rel" >/dev/null
asset="trysquare_${os}_${arch}.tar.gz"
[ "$(tar -tzf "$rel/$asset" | sort | tr '\n' ' ')" = "LICENSE README.md trysquare " ] || fail "release: $asset holds $(tar -tzf "$rel/$asset" | tr '\n' ' ')"
if command -v sha256sum >/dev/null; then sum=$(sha256sum "$rel/$asset" | awk '{print $1}'); else sum=$(shasum -a 256 "$rel/$asset" | awk '{print $1}'); fi
[ "$(cat "$rel/checksums.txt")" = "$sum  $asset" ] || fail "release: checksums.txt is $(cat "$rel/checksums.txt"), want $sum  $asset"
if "${SHELL_FOR_ACTION:-bash}" "$root/scripts/release.sh" --help "$tmp/badversion" >/dev/null 2>&1; then fail "release: accepted an option-like version"; fi
cat >"$tmp/fakecurl/curl" <<'CURL'
#!/usr/bin/env bash
# Fake curl: -o FILE URL. Serves $RELEASE_DIR/<last path element> when the URL
# matches $WANT_PREFIX, else fails like curl -f on a 404.
out= url=
while [ $# -gt 0 ]; do case $1 in -o) out=$2; shift 2 ;; -*) shift ;; *) url=$1; shift ;; esac; done
echo "$url" >>"$CURL_LOG"
case $url in "$WANT_PREFIX"/*) ;; *) echo "curl: (22) The requested URL returned error: 404" >&2; exit 22 ;; esac
f="$RELEASE_DIR/${url##*/}"
[ -f "$f" ] || { echo "curl: (22) The requested URL returned error: 404" >&2; exit 22; }
cp "$f" "$out"
CURL
chmod +x "$tmp/fakecurl/curl"

install_case() { # name, version, want-prefix; prints the install log
	local name=$1 version=$2 prefix=$3
	: >"$tmp/$name.curl"
	env PATH="$tmp/fakecurl:$PATH" CURL_LOG="$tmp/$name.curl" RELEASE_DIR="$rel" WANT_PREFIX="$prefix" \
		VERSION="$version" INSTALL_DIR="$tmp/$name.bin" RUNNER_TEMP="$tmp" \
		"${SHELL_FOR_ACTION:-bash}" "$root/scripts/install.sh" >"$tmp/$name.log" 2>&1
}

install_case latest latest https://github.com/ravistakumar/trysquare/releases/latest/download || { cat "$tmp/latest.log" >&2; fail "install latest failed"; }
[ "$(tail -1 "$tmp/latest.log")" = "$tmp/latest.bin" ] || fail "install latest: did not print the install dir: $(cat "$tmp/latest.log")"
"$tmp/latest.bin/trysquare" version | grep -q '^trysquare v0.1.0 ' || fail "install latest: installed binary reports $("$tmp/latest.bin/trysquare" version), want v0.1.0"

install_case tagged v0.1.0 https://github.com/ravistakumar/trysquare/releases/download/v0.1.0 || { cat "$tmp/tagged.log" >&2; fail "install v0.1.0 failed"; }
[ -x "$tmp/tagged.bin/trysquare" ] || fail "install v0.1.0: no binary"

cp "$rel/checksums.txt" "$tmp/checksums.good"
printf '%s  %s\n' 0000000000000000000000000000000000000000000000000000000000000000 "$asset" >"$rel/checksums.txt"
if install_case badsum latest https://github.com/ravistakumar/trysquare/releases/latest/download; then fail "install accepted a checksum mismatch"; fi
grep -q 'checksum mismatch' "$tmp/badsum.log" || fail "badsum: no mismatch message: $(cat "$tmp/badsum.log")"
[ ! -e "$tmp/badsum.bin/trysquare" ] || fail "badsum: binary installed anyway"
printf '%s  %s\n' "$sum" other.tar.gz >"$rel/checksums.txt"
if install_case noentry latest https://github.com/ravistakumar/trysquare/releases/latest/download; then fail "install accepted a missing checksum entry"; fi
grep -q 'has no entry' "$tmp/noentry.log" || fail "noentry: no message: $(cat "$tmp/noentry.log")"
cp "$tmp/checksums.good" "$rel/checksums.txt"

# No release yet (or a tag that does not exist): say so and how to proceed.
if install_case norelease v9.9.9 https://example.invalid; then fail "install succeeded with no release"; fi
grep -q 'no trysquare release v9.9.9' "$tmp/norelease.log" || fail "norelease: unhelpful message: $(cat "$tmp/norelease.log")"
grep -q 'version: source' "$tmp/norelease.log" || fail "norelease: does not suggest version: source"

echo ok
