#!/usr/bin/env bash
# trysquare demo: an agent-style change that passes its tests but is not
# pinned down by them, then the fix.
#
# Run from anywhere inside the trysquare checkout:
#
#     bash examples/demo/run.sh      (or: make demo)
#
# Needs Go 1.25+ and git. It builds trysquare from this checkout (or uses
# $TRYSQUARE if set), works in a temporary directory, and deletes it at the
# end unless KEEP=1. Nothing outside that directory is touched.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/trysquare-demo.XXXXXX")
if [[ "${KEEP:-}" == 1 ]]; then
	trap 'echo; echo "Demo repository kept at: $work"' EXIT
else
	trap 'rm -rf "$work"' EXIT
fi

if [[ -t 1 ]]; then
	say() { printf '\n\033[1m%s\033[0m\n' "$*"; }
else
	say() { printf '\n%s\n' "$*"; }
fi
note() { printf '%s\n' "$*"; }

if [[ -n "${TRYSQUARE:-}" ]]; then
	ts=$TRYSQUARE
else
	say "Building trysquare from this checkout"
	(cd "$root" && go build -o "$work/bin/trysquare" ./cmd/trysquare)
	ts="$work/bin/trysquare"
fi
"$ts" version

repo="$work/app"
mkdir -p "$repo/session"
cd "$repo"
git init -q -b main
git config user.email demo@example.com
git config user.name demo
git config commit.gpgsign false

# --- The base: a session check with a test that pins the expiry boundary. ---
cat >go.mod <<'EOF'
module example.com/app

go 1.25
EOF
cat >session/session.go <<'EOF'
package session

// Valid reports whether a session that expires at expiresAt (unix seconds)
// is still valid at now.
func Valid(expiresAt, now int64) bool {
	return now < expiresAt
}
EOF
cat >session/session_test.go <<'EOF'
package session

import "testing"

func TestValid(t *testing.T) {
	if !Valid(100, 50) {
		t.Error("want valid before expiry")
	}
	if Valid(100, 150) {
		t.Error("want invalid after expiry")
	}
	if Valid(100, 100) {
		t.Error("want invalid at the moment of expiry")
	}
}
EOF
git add -A
git commit -qm "session expiry"

say "Step 1: an agent adds a grace period to session expiry"
note "The task: allow a few seconds of grace after a session expires."
note "The agent changes Valid, updates the call in the existing test, adds a"
note "new test, and quietly drops the boundary check. Every test passes:"
cat >session/session.go <<'EOF'
package session

// Valid reports whether a session that expires at expiresAt (unix seconds)
// is still valid at now, allowing grace seconds after expiry.
func Valid(expiresAt, now, grace int64) bool {
	return now < expiresAt+grace
}
EOF
cat >session/session_test.go <<'EOF'
package session

import "testing"

func TestValid(t *testing.T) {
	if !Valid(100, 50, 0) {
		t.Error("want valid before expiry")
	}
	if Valid(100, 150, 0) {
		t.Error("want invalid after expiry")
	}
}

func TestGrace(t *testing.T) {
	if !Valid(100, 103, 5) {
		t.Error("want valid inside the grace period")
	}
}
EOF
echo
echo '$ go test ./...'
go test ./... 2>&1

say "\$ trysquare verify"
set +e
"$ts" verify 2>/dev/null
code=$?
set -e
note "(exit code $code: warnings do not fail the run unless trysquare.yaml says so)"

say "Step 2: the agent reads the report and fixes the gap"
note "It adds the boundary cases the surviving mutant pointed at:"
cat >session/session_test.go <<'EOF'
package session

import "testing"

func TestValid(t *testing.T) {
	if !Valid(100, 50, 0) {
		t.Error("want valid before expiry")
	}
	if Valid(100, 150, 0) {
		t.Error("want invalid after expiry")
	}
	if Valid(100, 100, 0) {
		t.Error("want invalid at the moment of expiry")
	}
}

func TestGrace(t *testing.T) {
	if !Valid(100, 103, 5) {
		t.Error("want valid inside the grace period")
	}
	if Valid(100, 105, 5) {
		t.Error("want invalid when the grace period ends")
	}
}
EOF

say "\$ trysquare verify"
set +e
"$ts" verify 2>/dev/null
code=$?
set -e
note "(exit code $code)"

say "\$ trysquare runs"
"$ts" runs

say "What happened"
note "- Step 1 passed every test, yet trysquare found a mutant (< changed to <=)"
note "  that no test noticed, flagged that an existing test lost its boundary"
note "  check, and put the security-sensitive session package first in line."
note "- Step 2 killed the mutant; the trend line shows survivors 1 -> 0. The"
note "  edited test is still listed, because a person should look at it."
note "- The evidence for each run is in .trysquare/runs/<run-id>/ of the demo"
note "  repository (run with KEEP=1 to look at it)."
