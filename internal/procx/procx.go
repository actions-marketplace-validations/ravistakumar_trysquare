// Package procx runs child processes so that they can always be stopped.
//
// trysquare runs `go test` on code it did not write, including deliberately
// broken mutants that may hang or spawn their own children. Each child is
// started in its own process group. When the context ends the whole group is
// sent SIGTERM and then SIGKILL, and when the child exits anything left in
// its group is killed, so nothing outlives a run.
package procx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// ErrNotFound reports that the executable is not on PATH.
var ErrNotFound = errors.New("executable not found on PATH")

// Cmd describes a child process.
type Cmd struct {
	Name  string
	Args  []string
	Dir   string    // working directory, also exported to the child as PWD
	Env   []string  // full environment; nil means os.Environ()
	Stdin io.Reader // nil means no input
	// Grace is how long the group gets between SIGTERM and SIGKILL once the
	// context is done. Zero means 2 seconds.
	Grace time.Duration
}

// Result is how a child process ended.
type Result struct {
	ExitCode int  // -1 if it was ended by a signal
	Killed   bool // true if procx killed it because the context ended
}

// Run starts c, copies its output to stdout and stderr (either may be nil),
// and waits for it. The error is non-nil only when the process could not be
// started; a non-zero exit is reported in Result.
func Run(ctx context.Context, c Cmd, stdout, stderr io.Writer) (Result, error) {
	path, err := exec.LookPath(c.Name)
	if err != nil {
		return Result{}, fmt.Errorf("%s: %w", c.Name, ErrNotFound)
	}
	grace := c.Grace
	if grace <= 0 {
		grace = 2 * time.Second
	}

	cmd := exec.Command(path, c.Args...)
	cmd.Dir = c.Dir
	env := c.Env
	if env == nil {
		env = os.Environ()
	}
	if c.Dir != "" {
		env = append(append([]string(nil), env...), "PWD="+c.Dir)
	}
	cmd.Env = env
	cmd.Stdin = c.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// A grandchild holding our pipes open must not block Wait forever.
	cmd.WaitDelay = grace + time.Second

	if err := cmd.Start(); err != nil {
		return Result{}, fmt.Errorf("start %s: %w", c.Name, err)
	}

	pgid := cmd.Process.Pid
	stop := make(chan struct{})
	killed := make(chan bool, 1)
	go func() {
		select {
		case <-stop:
			killed <- false
		case <-ctx.Done():
			_ = syscall.Kill(-pgid, syscall.SIGTERM)
			select {
			case <-stop:
			case <-time.After(grace):
			}
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
			killed <- true
		}
	}()

	waitErr := cmd.Wait()
	close(stop)
	wasKilled := <-killed
	// Whatever the leader left in its group (a helper a passing test never
	// stopped, or a process that ignored SIGTERM) must not outlive it.
	_ = syscall.Kill(-pgid, syscall.SIGKILL)

	res := Result{ExitCode: cmd.ProcessState.ExitCode(), Killed: wasKilled}
	var exitErr *exec.ExitError
	if waitErr != nil && !errors.As(waitErr, &exitErr) && !errors.Is(waitErr, exec.ErrWaitDelay) {
		return res, fmt.Errorf("wait %s: %w", c.Name, waitErr)
	}
	return res, nil
}

// Output runs c and returns everything it wrote to stdout and stderr.
func Output(ctx context.Context, c Cmd) (stdout, stderr []byte, res Result, err error) {
	var o, e bytes.Buffer
	res, err = Run(ctx, c, &o, &e)
	return o.Bytes(), e.Bytes(), res, err
}
