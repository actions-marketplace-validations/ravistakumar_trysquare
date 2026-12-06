package procx

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRunExitCode(t *testing.T) {
	res, err := Run(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "exit 3"}}, nil, nil)
	if err != nil {
		t.Fatalf("Run returned error %v", err)
	}
	if res.ExitCode != 3 {
		t.Fatalf("got exit code %d, want 3", res.ExitCode)
	}
}

func TestRunSetsPWD(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if _, err := Run(context.Background(), Cmd{Name: "sh", Args: []string{"-c", `printf %s "$PWD"`}, Dir: dir}, &out, nil); err != nil {
		t.Fatal(err)
	}
	if out.String() != dir {
		t.Fatalf("child PWD is %q, want %q", out.String(), dir)
	}
}

func TestRunKillsProcessGroup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var out syncBuffer
	done := make(chan struct{})
	var res Result
	var err error
	go func() {
		res, err = Run(ctx, Cmd{Name: "sh", Args: []string{"-c", "sleep 30 & echo $!; wait"}, Grace: 200 * time.Millisecond}, &out, nil)
		close(done)
	}()
	// Wait for the background child to report its PID.
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "\n") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return within 5s of cancellation")
	}
	if err != nil {
		t.Fatalf("Run returned error %v", err)
	}
	if !res.Killed {
		t.Fatalf("Killed is false, want true")
	}
	pid, perr := strconv.Atoi(strings.TrimSpace(out.String()))
	if perr != nil {
		t.Fatalf("child pid output %q: %v", out.String(), perr)
	}
	// The grandchild may take a moment to be reaped by init.
	for i := 0; i < 50; i++ {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("background child %d is still alive after its group was killed", pid)
}

func TestRunNotFound(t *testing.T) {
	_, err := Run(context.Background(), Cmd{Name: "trysquare-no-such-binary"}, nil, nil)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("got error %v, want ErrNotFound", err)
	}
}

func TestOutput(t *testing.T) {
	stdout, stderr, res, err := Output(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "echo out; echo err >&2; exit 1"}})
	if err != nil {
		t.Fatal(err)
	}
	if string(stdout) != "out\n" || string(stderr) != "err\n" || res.ExitCode != 1 {
		t.Fatalf("got stdout %q stderr %q exit %d, want %q %q 1", stdout, stderr, res.ExitCode, "out\n", "err\n")
	}
}

func TestRunKillsLeftoverChildren(t *testing.T) {
	// The child starts a background process and exits 0 at once, as a
	// passing test that leaks a helper does.
	out, _, res, err := Output(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "sleep 30 >/dev/null 2>&1 & echo $!"}})
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("Output = %+v, %v", res, err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	deadline := time.Now().Add(3 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("process %d left by a finished child is still running", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
