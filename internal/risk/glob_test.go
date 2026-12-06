package risk

import "testing"

func TestMatch(t *testing.T) {
	cases := []struct {
		pattern, path string
		want          bool
	}{
		{"**/migrations/**", "db/migrations/001.sql", true},
		{"**/migrations/**", "migrations/001.sql", true},
		{"**/migrations/**", "db/migrationsx/a", false},
		{"*.sql", "a/b/c.sql", true},
		{"*.sql", "a/b/c.sqlx", false},
		{"go.mod", "go.mod", true},
		{"go.mod", "tools/go.mod", true},
		{"go.mod", "vendor/x/go.mod.bak", false},
		{".github/workflows/**", ".github/workflows/ci.yml", true},
		{".github/workflows/**", "x/.github/workflows/ci.yml", false},
		{"docs/**", "docs/a/b.md", true},
		{"docs/**", "mydocs/a.md", false},
		{"Dockerfile.*", "build/Dockerfile.prod", true},
		{"requirements*.txt", "requirements-dev.txt", true},
		{"internal/billing/**", "internal/billing/charge.go", true},
		{"a/*/c.go", "a/b/c.go", true},
		{"a/*/c.go", "a/b/x/c.go", false},
		{"a/**/c.go", "a/c.go", true},
	}
	for _, c := range cases {
		if got := Match(c.pattern, c.path); got != c.want {
			t.Errorf("Match(%q, %q) = %v, want %v", c.pattern, c.path, got, c.want)
		}
	}
}
