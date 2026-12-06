// Package mcpserver serves trysquare's tools over the Model Context
// Protocol. It is the only package that imports the MCP SDK.
package mcpserver

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/gitx"
	"github.com/ravistakumar/trysquare/internal/pipeline"
	"github.com/ravistakumar/trysquare/internal/store"
)

// RunFunc runs the pipeline; pipeline.Run in production.
type RunFunc func(ctx context.Context, o pipeline.Options) (*evidence.Evidence, error)

// Run statuses besides the verdict's complete, incomplete and stale.
const (
	StatusRunning = "running"
	StatusFailed  = "failed"
)

// keepFinished is how long a finished run stays in memory; after that it is
// read back from its store.
const keepFinished = time.Hour

// State is what a caller learns about a run.
type State struct {
	RunID    string             `json:"run_id"`
	Status   string             `json:"status"` // running, complete, incomplete, stale or failed
	Progress *pipeline.Progress `json:"progress,omitempty"`
	Evidence *evidence.Evidence `json:"-"`
	Err      string             `json:"error,omitempty"`
}

type job struct {
	id, key  string
	done     chan struct{}
	progress *pipeline.Progress
	ev       *evidence.Evidence
	err      error
	finished time.Time
	subs     map[int]chan pipeline.Progress
}

// maxRunning is how many runs may be in progress at once. Each runs go test
// in the background, so a client must not be able to start them without
// limit.
const maxRunning = 2

// Manager runs verifications in the background, on its own context, so a
// cancelled or timed-out tool call leaves the run going. The same tree is
// never verified twice at once.
type Manager struct {
	ctx    context.Context
	run    RunFunc
	now    func() time.Time
	mu     sync.Mutex
	jobs   map[string]*job // by run ID, including IDs the pipeline reused
	keys   map[string]*job
	dirOf  map[string]string // run ID -> store dir
	stores map[string]bool   // store directories seen, for runs no longer in memory
	nextID int
}

// NewManager makes a manager whose runs live as long as ctx.
func NewManager(ctx context.Context, run RunFunc) *Manager {
	return &Manager{ctx: ctx, run: run, now: time.Now, jobs: map[string]*job{}, keys: map[string]*job{}, stores: map[string]bool{}, dirOf: map[string]string{}}
}

// Start starts a run, or returns the run already started (or finished)
// for the same repository, base, head tree and options.
func (m *Manager) Start(o pipeline.Options) (State, error) {
	if o.RepoDir == "" {
		o.RepoDir = "."
	}
	repo, err := gitx.Open(m.ctx, o.RepoDir)
	if err != nil {
		return State{}, err
	}
	fp, err := gitx.Fingerprint(m.ctx, repo)
	if err != nil {
		return State{}, err
	}
	dir, err := pipeline.StoreDir(m.ctx, o)
	if err != nil {
		return State{}, err
	}
	o.StoreDir = dir
	key := fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%t\x00%d\x00%s\x00%t", repo.Root, o.Base, fp, dir, o.NoMutation, o.MaxMutants, o.Timeout, o.InPlace)

	m.mu.Lock()
	defer m.mu.Unlock()
	m.evict()
	m.stores[dir] = true
	if j, ok := m.keys[key]; ok && j.reusable() {
		return j.state(), nil
	}
	running := 0
	for id, j := range m.jobs {
		if id == j.id && j.finished.IsZero() {
			running++
		}
	}
	if running >= maxRunning {
		return State{}, fmt.Errorf("%d runs are in progress; wait for one with get_run before starting another", running)
	}
	o.RunID = store.NewRunID(m.now(), fp)
	for m.jobs[o.RunID] != nil {
		m.nextID++
		o.RunID = store.NewRunID(m.now(), fp) + strconv.Itoa(m.nextID)
	}
	j := &job{id: o.RunID, key: key, done: make(chan struct{}), subs: map[int]chan pipeline.Progress{}}
	m.jobs[j.id] = j
	m.dirOf[j.id] = dir
	m.keys[key] = j
	o.Progress = func(p pipeline.Progress) { m.report(j, p) }
	go m.execute(j, o)
	return j.state(), nil
}

func (m *Manager) execute(j *job, o pipeline.Options) {
	ev, err := m.runSafely(o)
	m.mu.Lock()
	defer m.mu.Unlock()
	j.ev, j.err, j.finished = ev, err, m.now()
	if ev != nil && ev.RunID != "" && ev.RunID != j.id {
		m.jobs[ev.RunID] = j // the pipeline reused a stored run
		m.dirOf[ev.RunID] = m.dirOf[j.id]
	}
	for k, ch := range j.subs {
		close(ch)
		delete(j.subs, k)
	}
	close(j.done)
}

// runSafely runs the pipeline and turns a panic into a failed run, so one
// bad run cannot take down the server and the agent sees why.
func (m *Manager) runSafely(o pipeline.Options) (ev *evidence.Evidence, err error) {
	defer func() {
		if p := recover(); p != nil {
			ev, err = nil, fmt.Errorf("internal error: %v", p)
		}
	}()
	return m.run(m.ctx, o)
}

func (m *Manager) report(j *job, p pipeline.Progress) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j.progress = &p
	for _, ch := range j.subs {
		select {
		case ch <- p:
		default: // a slow subscriber misses events, never blocks the run
		}
	}
}

// Wait returns when the run finishes, after d, or when ctx ends, whichever
// is first; ending ctx does not stop the run.
func (m *Manager) Wait(ctx context.Context, id string, d time.Duration) (State, error) {
	m.mu.Lock()
	m.evict()
	j, ok := m.jobs[id]
	m.mu.Unlock()
	if !ok {
		return m.load(id)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	var err error
	select {
	case <-j.done:
	case <-t.C:
	case <-ctx.Done():
		err = ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return j.state(), err
}

// load reads a finished run from one of the stores this manager has used.
func (m *Manager) load(id string) (State, error) {
	m.mu.Lock()
	dirs := make([]string, 0, len(m.stores))
	for d := range m.stores {
		dirs = append(dirs, d)
	}
	m.mu.Unlock()
	for _, d := range dirs {
		if e, err := (&store.Store{Dir: d}).Load(id); err == nil {
			m.mu.Lock()
			m.dirOf[e.RunID] = d
			m.mu.Unlock()
			return State{RunID: e.RunID, Status: e.Verdict.Status, Evidence: e}, nil
		}
	}
	return State{}, fmt.Errorf("unknown run %q", id)
}

// addStore makes a store's runs reachable by ID.
func (m *Manager) addStore(dir string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stores[dir] = true
}

// storeOf is the store directory a run was saved in.
func (m *Manager) storeOf(id string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.dirOf[id]
	return d, ok
}

// Subscribe streams a run's progress until it finishes; the channel is
// closed then. stop ends the subscription early.
func (m *Manager) Subscribe(id string) (<-chan pipeline.Progress, func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ch := make(chan pipeline.Progress, 16)
	j, ok := m.jobs[id]
	if !ok || j.finishedLocked() {
		close(ch)
		return ch, func() {}
	}
	m.nextID++
	k := m.nextID
	j.subs[k] = ch
	return ch, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if c, ok := j.subs[k]; ok {
			close(c)
			delete(j.subs, k)
		}
	}
}

// evict drops runs finished more than keepFinished ago. Call with mu held.
func (m *Manager) evict() {
	cut := m.now().Add(-keepFinished)
	for id, j := range m.jobs {
		if j.finishedLocked() && j.finished.Before(cut) {
			delete(m.jobs, id)
			delete(m.dirOf, id)
			if m.keys[j.key] == j {
				delete(m.keys, j.key)
			}
		}
	}
}

// reusable reports whether a job may answer a new Start: one still
// running, or one that finished complete. A failed, stale or incomplete
// run is started afresh. Call with mu held.
func (j *job) reusable() bool {
	if !j.finishedLocked() {
		return true
	}
	return j.err == nil && j.ev != nil && j.ev.Verdict.Status == evidence.StatusComplete
}

// finishedLocked reports whether the job has finished. Call with mu held.
func (j *job) finishedLocked() bool { return !j.finished.IsZero() }

// state describes the job. Call with mu held.
func (j *job) state() State {
	s := State{RunID: j.id, Status: StatusRunning, Progress: j.progress}
	if !j.finishedLocked() {
		return s
	}
	switch {
	case j.err != nil:
		s.Status, s.Err = StatusFailed, j.err.Error()
	case j.ev != nil:
		s.RunID, s.Status, s.Evidence = j.ev.RunID, j.ev.Verdict.Status, j.ev
	default:
		s.Status, s.Err = StatusFailed, "the run returned no evidence"
	}
	return s
}
