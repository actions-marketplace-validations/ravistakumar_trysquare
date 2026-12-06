package gotool

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ravistakumar/trysquare/internal/procx"
)

// Runner runs the go command in one directory.
//
// The go command matches -overlay paths textually against paths it derives
// from the working directory, and it reads the working directory from PWD
// when PWD names the same place. Runner therefore resolves symlinks in Dir
// once and passes the result as both the working directory and PWD, so that
// overlay keys built from the same resolved root always match.
type Runner struct {
	Dir   string
	GoBin string   // default "go"
	Env   []string // nil means os.Environ()
}

func (r Runner) cmd(args []string) (procx.Cmd, error) {
	dir := r.Dir
	if dir != "" {
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return procx.Cmd{}, fmt.Errorf("resolve %s: %w", dir, err)
		}
		dir = resolved
	}
	bin := r.GoBin
	if bin == "" {
		bin = "go"
	}
	env := r.Env
	if env == nil {
		env = os.Environ()
	}
	return procx.Cmd{Name: bin, Args: args, Dir: dir, Env: hideCIControls(env)}, nil
}

// hideCIControls drops what lets code under test steer a CI job: the GitHub
// Actions command files (step outputs, summary, later steps' environment
// and PATH) and the runner's ACTIONS_* service tokens and URLs. The tests
// still run with the user's permissions; this only keeps them from
// rewriting trysquare's own outputs through the runner.
func hideCIControls(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		switch {
		case k == "GITHUB_OUTPUT", k == "GITHUB_ENV", k == "GITHUB_PATH", k == "GITHUB_STATE", k == "GITHUB_STEP_SUMMARY":
		case strings.HasPrefix(k, "ACTIONS_"):
		default:
			out = append(out, kv)
		}
	}
	return out
}

// Test runs `go test -json <args>` and returns its events, how it ended and
// its stderr. The error is non-nil only if go could not be started.
func (r Runner) Test(ctx context.Context, args []string) ([]Event, procx.Result, []byte, error) {
	c, err := r.cmd(append([]string{"test", "-json"}, args...))
	if err != nil {
		return nil, procx.Result{}, nil, err
	}
	stdout, stderr, res, err := procx.Output(ctx, c)
	if err != nil {
		return nil, res, stderr, err
	}
	var evs []Event
	_ = ParseEvents(bytes.NewReader(stdout), func(e Event) { evs = append(evs, e) })
	// Older toolchains print compiler errors on stderr; keep them as text
	// events so Collect can still see the build failure.
	_ = ParseEvents(bytes.NewReader(stderr), func(e Event) {
		if e.Action == "text" {
			evs = append(evs, e)
		}
	})
	return evs, res, stderr, nil
}

// Output runs `go <args>` and returns stdout. A non-zero exit is an error
// that carries stderr.
func (r Runner) Output(ctx context.Context, args ...string) ([]byte, error) {
	c, err := r.cmd(args)
	if err != nil {
		return nil, err
	}
	stdout, stderr, res, err := procx.Output(ctx, c)
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return stdout, fmt.Errorf("go %s: %s", strings.Join(args, " "), strings.TrimSpace(string(stderr)))
	}
	return stdout, nil
}

// Version returns the toolchain version, such as "go1.27.0".
func (r Runner) Version(ctx context.Context) (string, error) {
	out, err := r.Output(ctx, "env", "GOVERSION")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
