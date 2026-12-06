// Package config reads trysquare.yaml.
//
// The file is optional: with none, trysquare runs with defaults. When there
// is one, it is read from the base commit, not from the change being
// verified, so a change cannot loosen the rules it is judged by. Edits to the
// file in the change are reported instead.
package config

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/gitx"
	"github.com/ravistakumar/trysquare/internal/risk"
)

// FileName is the config file at the root of the repository.
const FileName = "trysquare.yaml"

// Duration is a time.Duration written like "10m" or "90s".
type Duration time.Duration

// UnmarshalYAML parses a Go duration string.
func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	var s string
	if err := n.Decode(&s); err != nil {
		return err
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("line %d: %w", n.Line, err)
	}
	*d = Duration(v)
	return nil
}

// Config is the content of trysquare.yaml.
type Config struct {
	Version int      `yaml:"version"`
	Ignore  []string `yaml:"ignore"`
	Test    struct {
		Flags   []string `yaml:"flags"`
		Timeout Duration `yaml:"timeout"`
	} `yaml:"test"`
	Mutation struct {
		MaxPerRun int      `yaml:"max_per_run"`
		Timeout   Duration `yaml:"timeout"`
		Disable   []string `yaml:"disable"`
	} `yaml:"mutation"`
	FailOn struct {
		Survivors      bool   `yaml:"survivors"`
		TestEdits      bool   `yaml:"test_edits"`
		UncoveredLines bool   `yaml:"uncovered_lines"`
		Risk           string `yaml:"risk"`
	} `yaml:"fail_on"`
	Risk struct {
		Paths []struct {
			Pattern string `yaml:"pattern"`
			Level   string `yaml:"level"`
			Reason  string `yaml:"reason"`
		} `yaml:"paths"`
	} `yaml:"risk"`
}

// Default returns the configuration used when there is no file.
func Default() Config {
	var c Config
	c.Version = 1
	c.Test.Timeout = Duration(10 * time.Minute)
	c.Mutation.MaxPerRun = 40
	c.Mutation.Timeout = Duration(15 * time.Minute)
	return c
}

// Operators that mutation.disable may name.
var operators = map[string]bool{"ROR_BOUNDARY": true, "ROR_NEGATE": true, "ERR": true, "LCR": true, "UOI": true, "AOR": true, "SBR": true}

// Flags trysquare sets itself and a config may not override.
var reservedFlags = map[string]bool{"run": true, "json": true, "overlay": true, "coverprofile": true, "count": true}

// Parse reads a config file, applying defaults for missing keys. Unknown
// keys are errors, so a typo cannot silently disable a check.
func Parse(data []byte) (Config, error) {
	c := Default()
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return Config{}, fmt.Errorf("%s: %w", FileName, readable(err))
	}
	if err := c.validate(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", FileName, err)
	}
	return c, nil
}

// unknownField matches the YAML decoder's message for an unknown key, which
// names a Go type that means nothing to someone editing trysquare.yaml.
var unknownField = regexp.MustCompile(`^line (\d+): field (\S+) not found in type .*$`)

// readable rewrites unknown-key errors as "line N: unknown key "k"".
func readable(err error) error {
	var te *yaml.TypeError
	if !errors.As(err, &te) {
		return err
	}
	msgs := make([]string, len(te.Errors))
	for i, m := range te.Errors {
		msgs[i] = unknownField.ReplaceAllString(m, `line $1: unknown key "$2"`)
	}
	return errors.New(strings.Join(msgs, "; "))
}

func (c Config) validate() error {
	if c.Version != 1 {
		return fmt.Errorf("version must be 1, got %d", c.Version)
	}
	if c.Mutation.MaxPerRun < 1 || c.Mutation.MaxPerRun > 500 {
		return fmt.Errorf("mutation.max_per_run must be between 1 and 500, got %d", c.Mutation.MaxPerRun)
	}
	if c.Test.Timeout <= 0 || c.Mutation.Timeout <= 0 {
		return errors.New("test.timeout and mutation.timeout must be positive")
	}
	for _, op := range c.Mutation.Disable {
		if !operators[op] {
			return fmt.Errorf("mutation.disable: unknown operator %q", op)
		}
	}
	if c.FailOn.Risk != "" {
		if _, err := evidence.ParseLevel(c.FailOn.Risk); err != nil {
			return fmt.Errorf("fail_on.risk: %w", err)
		}
	}
	for i, p := range c.Risk.Paths {
		if p.Pattern == "" {
			return fmt.Errorf("risk.paths[%d].pattern is empty", i)
		}
		if _, err := evidence.ParseLevel(p.Level); err != nil {
			return fmt.Errorf("risk.paths[%d].level: %w", i, err)
		}
	}
	for _, f := range c.Test.Flags {
		name := strings.TrimLeft(f, "-")
		name = strings.TrimPrefix(name, "test.")
		if i := strings.IndexByte(name, '='); i >= 0 {
			name = name[:i]
		}
		if strings.HasPrefix(f, "-") && reservedFlags[name] {
			return fmt.Errorf("test.flags may not set %s; trysquare sets it", f)
		}
	}
	return nil
}

// Rules returns the built-in path rules followed by the configured ones.
func (c Config) Rules() []risk.PathRule {
	rules := append([]risk.PathRule(nil), risk.DefaultRules...)
	for _, p := range c.Risk.Paths {
		level, _ := evidence.ParseLevel(p.Level)
		reason := p.Reason
		if reason == "" {
			reason = "marked as " + string(level) + " risk in " + FileName
		}
		rules = append(rules, risk.PathRule{Kind: "configured", Patterns: []string{p.Pattern}, Level: level, Reason: reason})
	}
	return rules
}

// Loaded is a config and where it came from.
type Loaded struct {
	Config        Config
	Source        string // base or default
	Digest        string // sha256 of the bytes used
	ChangedInHead bool   // the work tree's file differs from the base's
}

func digest(b []byte) string {
	h := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(h[:])
}

// Load reads the config from the base commit. With none there, the defaults
// apply; a config added by the change itself is validated and reported as
// ChangedInHead but not used.
func Load(ctx context.Context, r gitx.Repo, base evidence.Base) (Loaded, error) {
	baseBytes, inBase, err := r.ReadAt(ctx, base.SHA, FileName)
	if err != nil {
		return Loaded{}, err
	}
	headBytes, err := os.ReadFile(filepath.Join(r.Root, FileName))
	inHead := err == nil
	if err != nil && !os.IsNotExist(err) {
		return Loaded{}, err
	}
	switch {
	case inBase:
		c, err := Parse(baseBytes)
		if err != nil {
			return Loaded{}, fmt.Errorf("config at base %s: %w", short(base.SHA), err)
		}
		return Loaded{Config: c, Source: "base", Digest: digest(baseBytes), ChangedInHead: !inHead || !bytes.Equal(baseBytes, headBytes)}, nil
	case inHead:
		// A config that exists only in the change is reported, never applied:
		// the rules a change is judged by must come from before the change.
		if _, err := Parse(headBytes); err != nil {
			return Loaded{}, err
		}
		return Loaded{Config: Default(), Source: "default", Digest: digest([]byte("default")), ChangedInHead: true}, nil
	default:
		return Loaded{Config: Default(), Source: "default", Digest: digest([]byte("default"))}, nil
	}
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}
