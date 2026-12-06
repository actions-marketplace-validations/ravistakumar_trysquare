#!/usr/bin/env bash
# Builds the release archives and checksums.txt into OUTDIR (default dist).
#
#   scripts/release.sh v0.1.0 [OUTDIR]
#
# One archive per platform, trysquare_<os>_<arch>.tar.gz, holding the
# trysquare binary, LICENSE and README.md at the top level: the layout
# scripts/install.sh (the GitHub Action's installer) expects. The binary is
# static (CGO_ENABLED=0), built with -trimpath, and reports VERSION from
# "trysquare version". Nothing is uploaded; the release workflow does that.
set -euo pipefail

version=${1:?usage: release.sh VERSION [OUTDIR]}
out=${2:-dist}
targets=${TARGETS:-"linux/amd64 linux/arm64 darwin/amd64 darwin/arm64"}

case $version in
-* | *[!A-Za-z0-9.+-]*) echo "release.sh: bad version $version" >&2; exit 2 ;;
esac

root=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p "$out"
out=$(cd "$out" && pwd)
stage=$(mktemp -d "${TMPDIR:-/tmp}/trysquare-release.XXXXXX")
trap 'rm -rf "$stage"' EXIT

sha256() {
	if command -v sha256sum >/dev/null; then sha256sum "$@"; else shasum -a 256 "$@"; fi
}

archives=()
for target in $targets; do
	os=${target%/*} arch=${target#*/}
	name="trysquare_${os}_${arch}"
	mkdir -p "$stage/$name"
	(cd "$root" && CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \
		-ldflags "-s -w -X github.com/ravistakumar/trysquare/internal/version.Version=$version" \
		-o "$stage/$name/trysquare" ./cmd/trysquare)
	cp "$root/LICENSE" "$root/README.md" "$stage/$name/"
	chmod 0755 "$stage/$name/trysquare"
	chmod 0644 "$stage/$name/LICENSE" "$stage/$name/README.md"
	# Fixed times, owner, order and no gzip timestamp: the same commit and
	# toolchain give the same archive bytes on the same tar implementation.
	touch -t 200001010000 "$stage/$name"/*
	tar_flags=(--format ustar)
	if tar --version 2>/dev/null | grep -q 'GNU tar'; then
		tar_flags+=(--owner 0 --group 0 --numeric-owner)
	else
		tar_flags+=(--uid 0 --gid 0 --uname root --gname root --no-xattrs --no-mac-metadata)
	fi
	COPYFILE_DISABLE=1 tar "${tar_flags[@]}" -C "$stage/$name" -cf - trysquare LICENSE README.md | gzip -n -9 >"$out/$name.tar.gz"
	archives+=("$name.tar.gz")
done

(cd "$out" && sha256 "${archives[@]}" >checksums.txt)
echo "$out"
