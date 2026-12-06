package version

import "testing"

func TestResolve(t *testing.T) {
	cases := []struct {
		name, ldflags, module, want string
	}{
		{"release build sets the version", "v0.1.0", "", "v0.1.0"},
		{"release build wins over the module", "v0.1.0", "v0.0.9", "v0.1.0"},
		{"go install module@v0.1.0", "dev", "v0.1.0", "v0.1.0"},
		{"prerelease tag", "dev", "v0.2.0-rc.1", "v0.2.0-rc.1"},
		{"local build", "dev", "(devel)", "dev"},
		{"no build info", "dev", "", "dev"},
		{"pseudo-version from an untagged commit", "dev", "v0.1.1-0.20261206120000-abcdef123456", "dev"},
		{"pseudo-version on a prerelease base", "dev", "v0.2.0-rc.1.0.20261206120000-abcdef123456", "dev"},
		{"dirty working tree", "dev", "v0.1.0+dirty", "dev"},
		{"not a version", "dev", "main", "dev"},
	}
	for _, c := range cases {
		if got := resolve(c.ldflags, c.module); got != c.want {
			t.Errorf("%s: resolve(%q, %q) = %q, want %q", c.name, c.ldflags, c.module, got, c.want)
		}
	}
}

func TestStringInTestsIsDev(t *testing.T) {
	if got := String(); got != "dev" {
		t.Fatalf("String() = %q in a test binary, want dev", got)
	}
}
