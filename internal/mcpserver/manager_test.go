package mcpserver

import (
	"context"
	"fmt"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/pipeline"
	"github.com/ravistakumar/trysquare/internal/store"
	"github.com/ravistakumar/trysquare/internal/testrepo"
)

func repo(t *testing.T) *testrepo.Repo {
	r := testrepo.New(t)
	r.Write(t, "a.txt", "a\n")
	r.Commit(t, "base")
	r.Write(t, "a.txt", "b\n")
	return r
}

// fake is a RunFunc that reports one progress event, waits for release
// (closed by default) and returns complete evidence.
type fake struct {
	calls   atomic.Int32
	release chan struct{}
	err     error
	ctxSeen chan context.Context
}

func newFake() *fake {
	f := &fake{release: make(chan struct{}), ctxSeen: make(chan context.Context, 4)}
	close(f.release)
	return f
}

func (f *fake) run(ctx context.Context, o pipeline.Options) (*evidence.Evidence, error) {
	f.calls.Add(1)
	f.ctxSeen <- ctx
	o.Progress(pipeline.Progress{Stage: "tests-head", Message: "running head tests"})
	select {
	case <-f.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if f.err != nil {
		return nil, f.err
	}
	return &evidence.Evidence{RunID: o.RunID, Verdict: evidence.Verdict{Result: evidence.ResultPass, Status: evidence.StatusComplete}}, nil
}

func opts(r *testrepo.Repo, t *testing.T) pipeline.Options {
	return pipeline.Options{RepoDir: r.Dir, StoreDir: filepath.Join(t.TempDir(), "store")}
}

func TestStartWaitComplete(t *testing.T) {
	f := newFake()
	m := NewManager(context.Background(), f.run)
	st, err := m.Start(opts(repo(t), t))
	if err != nil {
		t.Fatal(err)
	}
	if st.RunID == "" {
		t.Fatal("no run id")
	}
	st, err = m.Wait(context.Background(), st.RunID, 5*time.Second)
	if err != nil || st.Status != "complete" || st.Evidence == nil || st.Evidence.RunID != st.RunID {
		t.Fatalf("Wait = %+v, %v", st, err)
	}
}

func TestStartSameKeyOnce(t *testing.T) {
	f := newFake()
	f.release = make(chan struct{})
	m := NewManager(context.Background(), f.run)
	r := repo(t)
	o := opts(r, t)
	a, err := m.Start(o)
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.Start(o)
	if err != nil {
		t.Fatal(err)
	}
	if a.RunID != b.RunID {
		t.Fatalf("same tree started twice: %s, %s", a.RunID, b.RunID)
	}
	close(f.release)
	m.Wait(context.Background(), a.RunID, 5*time.Second)
	c, _ := m.Start(o)
	if c.RunID != a.RunID || f.calls.Load() != 1 {
		t.Fatalf("finished run not reused: %s vs %s, %d calls", c.RunID, a.RunID, f.calls.Load())
	}
	o.NoMutation = true
	d, _ := m.Start(o)
	if d.RunID == a.RunID {
		t.Error("different options shared a run")
	}
}

func TestWaitTimesOutWithProgress(t *testing.T) {
	f := newFake()
	f.release = make(chan struct{})
	defer close(f.release)
	m := NewManager(context.Background(), f.run)
	st, _ := m.Start(opts(repo(t), t))
	time.Sleep(20 * time.Millisecond)
	start := time.Now()
	st, err := m.Wait(context.Background(), st.RunID, 50*time.Millisecond)
	if err != nil || st.Status != "running" || st.Progress == nil || st.Progress.Stage != "tests-head" {
		t.Fatalf("Wait = %+v, %v", st, err)
	}
	if time.Since(start) > 2*time.Second {
		t.Error("Wait did not return after its duration")
	}
}

func TestCancelledWaitLeavesRunGoing(t *testing.T) {
	f := newFake()
	f.release = make(chan struct{})
	m := NewManager(context.Background(), f.run)
	st, _ := m.Start(opts(repo(t), t))
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	m.Wait(ctx, st.RunID, 10*time.Second)
	runCtx := <-f.ctxSeen
	if runCtx.Err() != nil {
		t.Fatal("cancelling the wait cancelled the run")
	}
	close(f.release)
	st, err := m.Wait(context.Background(), st.RunID, 5*time.Second)
	if err != nil || st.Status != "complete" {
		t.Fatalf("Wait = %+v, %v", st, err)
	}
}

func TestRunErrorFails(t *testing.T) {
	f := newFake()
	f.err = errors.New("boom")
	m := NewManager(context.Background(), f.run)
	r := repo(t)
	o := opts(r, t)
	st, _ := m.Start(o)
	st, err := m.Wait(context.Background(), st.RunID, 5*time.Second)
	if err != nil || st.Status != "failed" || st.Err != "boom" {
		t.Fatalf("Wait = %+v, %v", st, err)
	}
	f.err = nil
	again, _ := m.Start(o)
	if again.RunID == st.RunID && f.calls.Load() < 2 {
		t.Error("a failed run was reused instead of retried")
	}
}

func TestSubscribe(t *testing.T) {
	f := newFake()
	f.release = make(chan struct{})
	m := NewManager(context.Background(), f.run)
	st, _ := m.Start(opts(repo(t), t))
	ch, stop := m.Subscribe(st.RunID)
	defer stop()
	close(f.release)
	m.Wait(context.Background(), st.RunID, 5*time.Second)
	// The progress event may have been sent before the subscription; the
	// channel must close when the run ends.
	for range ch {
	}
}

func TestWaitLoadsFromStore(t *testing.T) {
	r := repo(t)
	o := opts(r, t)
	s, err := store.Open(o.StoreDir)
	if err != nil {
		t.Fatal(err)
	}
	e := &evidence.Evidence{RunID: "run_20261205T000000Z_aa", Verdict: evidence.Verdict{Result: "pass", Status: "complete"}}
	if err := s.Save(e, nil); err != nil {
		t.Fatal(err)
	}
	m := NewManager(context.Background(), newFake().run)
	m.Start(o) // makes the store known
	st, err := m.Wait(context.Background(), e.RunID, time.Second)
	if err != nil || st.Status != "complete" || st.Evidence == nil {
		t.Fatalf("stored run not loaded: %+v, %v", st, err)
	}
	if _, err := m.Wait(context.Background(), "run_nope", time.Millisecond); err == nil {
		t.Error("unknown run id accepted")
	}
}

func TestStaleRunNotReused(t *testing.T) {
	f := newFake()
	stale := true
	m := NewManager(context.Background(), func(ctx context.Context, o pipeline.Options) (*evidence.Evidence, error) {
		e, err := f.run(ctx, o)
		if e != nil && stale {
			e.Verdict.Status = evidence.StatusStale
		}
		return e, err
	})
	o := opts(repo(t), t)
	a, _ := m.Start(o)
	if st, _ := m.Wait(context.Background(), a.RunID, 5*time.Second); st.Status != evidence.StatusStale {
		t.Fatalf("first run %+v", st)
	}
	stale = false
	b, _ := m.Start(o)
	m.Wait(context.Background(), b.RunID, 5*time.Second)
	if b.RunID == a.RunID || f.calls.Load() != 2 {
		t.Fatalf("a stale run was handed back: %s, %d calls", b.RunID, f.calls.Load())
	}
}

func TestPanicFailsTheRun(t *testing.T) {
	m := NewManager(context.Background(), func(context.Context, pipeline.Options) (*evidence.Evidence, error) {
		panic("index out of range")
	})
	st, err := m.Start(opts(repo(t), t))
	if err != nil {
		t.Fatal(err)
	}
	st, err = m.Wait(context.Background(), st.RunID, 5*time.Second)
	if err != nil || st.Status != "failed" || !strings.Contains(st.Err, "index out of range") {
		t.Fatalf("Wait = %+v, %v; want failed with the panic", st, err)
	}
}

// A client cannot start runs without limit: each runs go test in the
// background, so only maxRunning may be in progress at once.
func TestStartLimitsRunsInProgress(t *testing.T) {
	f := &fake{release: make(chan struct{}), ctxSeen: make(chan context.Context, 16)}
	m := NewManager(context.Background(), f.run)
	r := repo(t)
	o := opts(r, t)
	var ids []string
	for i := 0; i < maxRunning; i++ {
		o.Base = fmt.Sprintf("base%d", i)
		st, err := m.Start(o)
		if err != nil {
			t.Fatalf("start %d: %v", i, err)
		}
		ids = append(ids, st.RunID)
	}
	o.Base = "one-more"
	if _, err := m.Start(o); err == nil || !strings.Contains(err.Error(), "in progress") {
		t.Fatalf("Start beyond the limit = %v, want an error", err)
	}
	close(f.release)
	for _, id := range ids {
		m.Wait(context.Background(), id, 5*time.Second)
	}
	if _, err := m.Start(o); err != nil {
		t.Fatalf("Start after runs finished: %v", err)
	}
}
