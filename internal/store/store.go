// Package store keeps evidence bundles, snapshots and caches in one
// directory (by default .trysquare in the repository), which ignores itself
// in git.
package store

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

// Store is a run store directory.
type Store struct{ Dir string }

// EvidenceFile is the source of truth in each run directory.
const EvidenceFile = "evidence.json"

// Open creates the store directory if needed and makes it ignore itself.
// It refuses a store that is, or holds, a symlink where trysquare keeps
// its own data, so a planted link cannot send writes or reads elsewhere.
func Open(dir string) (*Store, error) {
	if err := CheckLinks(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	gi := filepath.Join(dir, ".gitignore")
	if b, err := os.ReadFile(gi); err != nil || string(b) != "*\n" {
		if err := os.WriteFile(gi, []byte("*\n"), 0o644); err != nil {
			return nil, err
		}
	}
	return &Store{Dir: dir}, nil
}

// CheckLinks reports an error if dir, or one of the entries trysquare
// keeps in it, is a symlink.
func CheckLinks(dir string) error {
	for _, p := range []string{dir, filepath.Join(dir, "runs"), filepath.Join(dir, "snapshots"), filepath.Join(dir, "cache"), filepath.Join(dir, "lock"), filepath.Join(dir, ".gitignore")} {
		if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("run store %s: %s is a symlink; trysquare will not use it (remove it, or pass --store)", dir, p)
		}
	}
	return nil
}

// ReadRunFile reads a file of a stored run. It reads only a regular file
// in a real run directory, never through a symlink.
func (s *Store) ReadRunFile(id, name string) ([]byte, error) {
	if err := validID(id); err != nil {
		return nil, err
	}
	if name != filepath.Base(name) || name == "." || name == ".." {
		return nil, fmt.Errorf("invalid run file name %q", name)
	}
	if err := CheckLinks(s.Dir); err != nil {
		return nil, err
	}
	for _, p := range []string{s.RunDir(id), filepath.Join(s.RunDir(id), name)} {
		fi, err := os.Lstat(p)
		if err != nil {
			return nil, err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("run %s: %s is a symlink; trysquare will not read it", id, p)
		}
	}
	f, err := os.OpenFile(filepath.Join(s.RunDir(id), name), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("run %s: %s is not a regular file", id, name)
	}
	return io.ReadAll(f)
}

// NewRunID names a run by its start time and head fingerprint, e.g.
// "run_20261205T181203Z_9b7e".
func NewRunID(t time.Time, fingerprint string) string {
	hex := strings.TrimPrefix(fingerprint, "sha256:")
	if len(hex) > 4 {
		hex = hex[:4]
	}
	return "run_" + t.UTC().Format("20060102T150405Z") + "_" + hex
}

// FreeRunID returns id, or id with "_2", "_3"... appended when a run with
// that ID is already stored (two runs of one tree started in the same
// second). Call it while holding the store's lock. It fails when the store
// cannot be read or after maxRunIDTries taken IDs.
func (s *Store) FreeRunID(id string) (string, error) {
	free := id
	for n := 2; n <= maxRunIDTries+1; n++ {
		_, err := os.Lstat(s.RunDir(free))
		if errors.Is(err, fs.ErrNotExist) {
			return free, nil
		}
		if err != nil {
			return "", fmt.Errorf("choose a run ID: %w", err)
		}
		free = fmt.Sprintf("%s_%d", id, n)
	}
	return "", fmt.Errorf("choose a run ID: %d runs named %s already exist", maxRunIDTries, id)
}

const maxRunIDTries = 1000

// RunDir is the directory of one run's bundle.
func (s *Store) RunDir(id string) string { return filepath.Join(s.Dir, "runs", id) }

// SnapshotDir is where a snapshot of the given kind ("head" or "base") and
// key is kept.
func (s *Store) SnapshotDir(kind, key string) string {
	return filepath.Join(s.Dir, "snapshots", kind+"-"+key)
}

// CachePath is a file in the cache directory.
func (s *Store) CachePath(name string) string { return filepath.Join(s.Dir, "cache", name) }

func digest(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }

// writeFile writes atomically: a temporary file, then a rename.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Save writes the bundle files, records their digests in e.Files, and
// writes evidence.json last, so a run directory with evidence.json is whole.
func (s *Store) Save(e *evidence.Evidence, files map[string][]byte) error {
	if err := validID(e.RunID); err != nil {
		return err
	}
	dir := s.RunDir(e.RunID)
	if e.Files == nil {
		e.Files = map[string]string{}
	}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if n == EvidenceFile || n != filepath.Base(n) || strings.HasPrefix(n, ".") {
			return fmt.Errorf("bad bundle file name %q", n)
		}
		if err := writeFile(filepath.Join(dir, n), files[n]); err != nil {
			return err
		}
		e.Files[n] = digest(files[n])
	}
	b, err := evidence.JSON(e)
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(dir, EvidenceFile), b)
}

var idPattern = regexp.MustCompile(`^run_[0-9A-Za-z_]+$`)

func validID(id string) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("invalid run id %q", id)
	}
	return nil
}

// ErrNoRuns means the store holds no runs.
var ErrNoRuns = errors.New("no stored runs")

// Load reads one run's evidence. The id "latest" means the newest run.
func (s *Store) Load(id string) (*evidence.Evidence, error) {
	if id == "latest" {
		all, err := s.List()
		if err != nil {
			return nil, err
		}
		if len(all) == 0 {
			return nil, ErrNoRuns
		}
		return all[0], nil
	}
	if err := validID(id); err != nil {
		return nil, err
	}
	e, err := s.readEvidence(id)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("no run %s in %s; see trysquare runs", id, s.Dir)
	}
	if err != nil {
		return nil, err
	}
	if e.RunID != id {
		return nil, fmt.Errorf("run %s: its evidence names run %q", id, e.RunID)
	}
	return e, nil
}

func (s *Store) readEvidence(id string) (*evidence.Evidence, error) {
	b, err := s.ReadRunFile(id, EvidenceFile)
	if err != nil {
		return nil, err
	}
	var e evidence.Evidence
	if err := json.Unmarshal(b, &e); err != nil {
		return nil, fmt.Errorf("run %s: %s: %w", id, EvidenceFile, err)
	}
	return &e, nil
}

// List returns every whole run, newest first. Runs that cannot be read, or
// whose evidence names a run other than their directory, are skipped, so
// nothing acts on a path taken from a file's content.
func (s *Store) List() ([]*evidence.Evidence, error) {
	entries, err := os.ReadDir(filepath.Join(s.Dir, "runs"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*evidence.Evidence
	for _, ent := range entries {
		if !ent.IsDir() || validID(ent.Name()) != nil {
			continue
		}
		e, err := s.readEvidence(ent.Name())
		if err != nil || e.RunID != ent.Name() {
			continue // unreadable, or its content names another run
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].StartedAt.Equal(out[j].StartedAt) {
			return out[i].StartedAt.After(out[j].StartedAt)
		}
		return out[i].RunID > out[j].RunID
	})
	return out, nil
}
