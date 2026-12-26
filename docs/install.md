# Install

Linux or macOS. trysquare runs your tests, so it needs git and Go 1.25 or
later either way.

With Go:

```bash
go install github.com/ravistakumar/trysquare/cmd/trysquare@latest
```

If `trysquare` is then not found, add Go's bin directory to your `PATH`: it
is `$(go env GOBIN)` when that is set, otherwise `$(go env GOPATH)/bin`, for
example `export PATH="$PATH:$(go env GOPATH)/bin"`.

Or a prebuilt binary from the [releases](https://github.com/ravistakumar/trysquare/releases),
checked against the release's checksums:

```bash
version=v0.1.0
os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
url=https://github.com/ravistakumar/trysquare/releases/download/$version
curl -fsSLO "$url/trysquare_${os}_${arch}.tar.gz"
curl -fsSLO "$url/checksums.txt"
shasum -a 256 --ignore-missing -c checksums.txt
tar -xzf "trysquare_${os}_${arch}.tar.gz" trysquare
sudo install trysquare /usr/local/bin/    # or any directory on your PATH
```

Each archive also has a signed build provenance record; with the GitHub CLI,
`gh attestation verify trysquare_${os}_${arch}.tar.gz --repo ravistakumar/trysquare`
checks that it was built by this repository's release workflow.

To see it work first, `git clone https://github.com/ravistakumar/trysquare`
and run `make demo` in the clone: the story above, in a temporary repo.
