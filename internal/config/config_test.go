package config

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/gitx"
	"github.com/ravistakumar/trysquare/internal/testrepo"
)

func TestParseUnknownKey(t *testing.T) {
	_, err := Parse([]byte("version: 1\nmutaton:\n  max_per_run: 3\n"))
	if err == nil || !strings.Contains(err.Error(), "mutaton") {
		t.Fatalf("got %v, want an error naming mutaton", err)
	}
}

func TestParseFailOnRisk(t *testing.T) {
	c, err := Parse([]byte("fail_on:\n  risk: high\n  survivors: true\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.FailOn.Risk != "high" || !c.FailOn.Survivors {
		t.Fatalf("got fail_on %+v, want risk high and survivors true", c.FailOn)
	}
}

func TestParseValidation(t *testing.T) {
	for _, bad := range []struct{ yaml, key string }{
		{"mutation:\n  max_per_run: 0\n", "max_per_run"},
		{"version: 2\n", "version"},
		{"fail_on:\n  risk: extreme\n", "fail_on.risk"},
		{"risk:\n  paths:\n    - pattern: a/**\n      level: huge\n", "risk.paths[0].level"},
		{"test:\n  flags: [\"-run=TestX\"]\n", "test.flags"},
		{"test:\n  flags: [\"-count\", \"3\"]\n", "test.flags"},
	} {
		if _, err := Parse([]byte(bad.yaml)); err == nil || !strings.Contains(err.Error(), bad.key) {
			t.Errorf("Parse(%q) = %v, want an error naming %s", bad.yaml, err, bad.key)
		}
	}
}

func TestParseDefaults(t *testing.T) {
	c, err := Parse([]byte("ignore: [\"vendor/**\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Mutation.MaxPerRun != 40 || time.Duration(c.Test.Timeout) != 10*time.Minute || time.Duration(c.Mutation.Timeout) != 15*time.Minute || c.Version != 1 {
		t.Fatalf("defaults not applied: %+v", c)
	}
	if len(c.Ignore) != 1 {
		t.Fatalf("got ignore %v", c.Ignore)
	}
	if rules := c.Rules(); len(rules) == 0 {
		t.Fatal("Rules() returned nothing")
	}
}

func TestParseDuration(t *testing.T) {
	c, err := Parse([]byte("test:\n  timeout: 90s\n"))
	if err != nil {
		t.Fatal(err)
	}
	if time.Duration(c.Test.Timeout) != 90*time.Second {
		t.Fatalf("got %v, want 90s", time.Duration(c.Test.Timeout))
	}
}

func load(t *testing.T, r *testrepo.Repo) Loaded {
	t.Helper()
	g, err := gitx.Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := gitx.ResolveBase(context.Background(), g, "")
	if err != nil {
		t.Fatal(err)
	}
	l, err := Load(context.Background(), g, b)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return l
}

func TestLoadPrefersBase(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "trysquare.yaml", "mutation:\n  max_per_run: 5\n")
	r.Commit(t, "base")
	r.Write(t, "trysquare.yaml", "mutation:\n  max_per_run: 1\n")
	l := load(t, r)
	if l.Source != "base" || l.Config.Mutation.MaxPerRun != 5 || !l.ChangedInHead {
		t.Fatalf("got source %q max %d changed %v, want base, 5, true", l.Source, l.Config.Mutation.MaxPerRun, l.ChangedInHead)
	}
	if !strings.HasPrefix(l.Digest, "sha256:") {
		t.Fatalf("digest %q lacks sha256: prefix", l.Digest)
	}
}

func TestLoadDefault(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "a.txt", "x")
	r.Commit(t, "base")
	l := load(t, r)
	if l.Source != "default" || l.ChangedInHead || l.Config.Mutation.MaxPerRun != 40 {
		t.Fatalf("got %+v, want defaults from source default", l)
	}
}

func TestLoadIgnoresHeadOnlyConfig(t *testing.T) {
	// A config that exists only in the change being verified must not be
	// applied: otherwise a change could switch off its own checks.
	r := testrepo.New(t)
	r.Write(t, "trysquare.yaml", "ignore: [\"**\"]\nmutation:\n  max_per_run: 7\n")
	l := load(t, r)
	if l.Source != "default" || l.Config.Mutation.MaxPerRun != 40 || len(l.Config.Ignore) != 0 || !l.ChangedInHead {
		t.Fatalf("got source %q max %d ignore %v changed %v, want default, 40, none, true", l.Source, l.Config.Mutation.MaxPerRun, l.Config.Ignore, l.ChangedInHead)
	}
}

func TestRulesIncludeConfigured(t *testing.T) {
	c, err := Parse([]byte("risk:\n  paths:\n    - pattern: internal/billing/**\n      level: high\n      reason: money movement\n"))
	if err != nil {
		t.Fatal(err)
	}
	last := c.Rules()[len(c.Rules())-1]
	if last.Kind != "configured" || last.Level != evidence.LevelHigh || last.Reason != "money movement" {
		t.Fatalf("got %+v, want the configured rule", last)
	}
}

// An unknown key is reported in the config's own terms, not as a Go type.
func TestParseUnknownKeyIsReadable(t *testing.T) {
	_, err := Parse([]byte("version: 1\nfail_on:\n  survivor: true\n"))
	want := `trysquare.yaml: line 3: unknown key "survivor"`
	if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "struct") {
		t.Fatalf("got %v, want an error containing %q and no Go type", err, want)
	}
}
