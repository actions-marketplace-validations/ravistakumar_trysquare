#!/usr/bin/env bash
# Installs trysquare for the GitHub Action into $INSTALL_DIR (default:
# $RUNNER_TEMP/trysquare-bin) and prints that directory.
#
# VERSION: "latest", a release tag such as v0.1.0, or "source" to build
# from ACTION_PATH (the action's own checkout) with go build.
set -euo pipefail

version=${VERSION:-latest}
dir=${INSTALL_DIR:-${RUNNER_TEMP:-/tmp}/trysquare-bin}
repo=${TRYSQUARE_REPO:-ravistakumar/trysquare}
mkdir -p "$dir"

if [[ "$version" == "source" ]]; then
	(cd "${ACTION_PATH:?ACTION_PATH is required to build from source}" && go build -o "$dir/trysquare" ./cmd/trysquare)
	echo "$dir"
	exit 0
fi

case "$(uname -s)" in
Linux) os=linux ;;
Darwin) os=darwin ;;
*) echo "trysquare supports Linux and macOS runners, not $(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) echo "unsupported architecture $(uname -m)" >&2; exit 1 ;;
esac

if [[ "$version" == "latest" ]]; then
	url="https://github.com/$repo/releases/latest/download"
else
	url="https://github.com/$repo/releases/download/$version"
fi
archive="trysquare_${os}_${arch}.tar.gz"
work=$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/trysquare-install.XXXXXX")
trap 'rm -rf "$work"' EXIT

if ! curl -fsSL --retry 3 -o "$work/$archive" "$url/$archive"; then
	echo "no trysquare release $version with $archive at $url; check the version input, or use 'version: source' to build from the action's checkout" >&2
	exit 1
fi
curl -fsSL --retry 3 -o "$work/checksums.txt" "$url/checksums.txt"
want=$(awk -v f="$archive" '$2 == f || $2 == "*" f { print $1 }' "$work/checksums.txt")
if [[ -z "$want" ]]; then
	echo "checksums.txt has no entry for $archive" >&2
	exit 1
fi
if command -v sha256sum >/dev/null; then
	got=$(sha256sum "$work/$archive" | awk '{ print $1 }')
else
	got=$(shasum -a 256 "$work/$archive" | awk '{ print $1 }')
fi
if [[ "$got" != "$want" ]]; then
	echo "checksum mismatch for $archive: got $got, want $want" >&2
	exit 1
fi
tar -xzf "$work/$archive" -C "$work"
install -m 0755 "$work/trysquare" "$dir/trysquare"
echo "$dir"
