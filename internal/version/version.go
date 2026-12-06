// Package version holds the build version of trysquare. Release builds set
// Version with -ldflags "-X github.com/ravistakumar/trysquare/internal/version.Version=v1.2.3".
// A binary from "go install github.com/ravistakumar/trysquare/cmd/trysquare@v1.2.3"
// gets its version from the module instead.
package version

import (
	"regexp"
	"runtime/debug"
	"sync"
)

// Version is the release version set at link time, or "dev". Read the
// version through String, which also knows about go install.
var Version = "dev"

// String returns the release version: the one set at link time, else the
// module version that go install recorded, else "dev".
var String = sync.OnceValue(func() string {
	module := ""
	if bi, ok := debug.ReadBuildInfo(); ok {
		module = bi.Main.Version
	}
	return resolve(Version, module)
})

var (
	semver = regexp.MustCompile(`^v\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)
	// Go's pseudo-versions end in a UTC timestamp and a 12-character
	// commit hash; they name an untagged commit, not a release.
	pseudo = regexp.MustCompile(`\d{14}-[0-9a-f]{12}$`)
)

func resolve(ldflags, module string) string {
	if ldflags != "" && ldflags != "dev" {
		return ldflags
	}
	if semver.MatchString(module) && !pseudo.MatchString(module) {
		return module
	}
	return "dev"
}
