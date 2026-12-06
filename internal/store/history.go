package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

// Find returns the newest complete run with this key: the same head tree,
// base, config and options need not be verified again.
func (s *Store) Find(k evidence.RunKey) (*evidence.Evidence, bool) {
	all, err := s.List()
	if err != nil {
		return nil, false
	}
	for _, e := range all {
		if e.Key == k && e.Verdict.Status == evidence.StatusComplete {
			return e, true
		}
	}
	return nil, false
}

// Previous returns the newest run of a series that started before the
// given time and whose status is complete or incomplete.
func (s *Store) Previous(series string, before time.Time) (*evidence.Evidence, bool) {
	all, err := s.List()
	if err != nil {
		return nil, false
	}
	for _, e := range all {
		if e.Series != series || !e.StartedAt.Before(before) {
			continue
		}
		if e.Verdict.Status == evidence.StatusComplete || e.Verdict.Status == evidence.StatusIncomplete {
			return e, true
		}
	}
	return nil, false
}

// Lock takes the store's lock, waiting while another live process holds it,
// until ctx ends. The lock is an flock on <dir>/lock, so a holder that dies
// releases it; the file names the holder's pid and start time for people.
func (s *Store) Lock(ctx context.Context) (func(), error) {
	path := filepath.Join(s.Dir, "lock")
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			f.Close()
			return nil, fmt.Errorf("lock %s: %w", path, err)
		}
		select {
		case <-ctx.Done():
			holder, _ := os.ReadFile(path)
			f.Close()
			return nil, fmt.Errorf("another trysquare run holds %s (%s): %w", path, strings.Join(strings.Fields(string(holder)), " "), ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
	_ = f.Truncate(0)
	_, _ = f.WriteAt([]byte(fmt.Sprintf("pid %d\nstarted %s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339))), 0)
	return func() {
		_ = f.Truncate(0)
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}

// Prune keeps the newest keep runs and removes the rest, the snapshots no
// kept run uses, caches not used since before the oldest kept run, and the
// work directory. Call it holding the lock.
func (s *Store) Prune(keep int) error {
	all, err := s.List()
	if err != nil {
		return err
	}
	if len(all) > keep {
		for _, e := range all[keep:] {
			if err := os.RemoveAll(s.RunDir(e.RunID)); err != nil {
				return err
			}
		}
		all = all[:keep]
	}
	used := map[string]bool{}
	var oldest time.Time
	for _, e := range all {
		if fp := strings.TrimPrefix(e.Key.Fingerprint, "sha256:"); len(fp) >= 16 {
			used["head-"+fp[:16]] = true
		}
		if len(e.Base.SHA) >= 12 {
			used["base-"+e.Base.SHA[:12]] = true
		}
		if oldest.IsZero() || e.StartedAt.Before(oldest) {
			oldest = e.StartedAt
		}
	}
	snaps, _ := os.ReadDir(filepath.Join(s.Dir, "snapshots"))
	for _, d := range snaps {
		if !used[d.Name()] {
			if err := os.RemoveAll(filepath.Join(s.Dir, "snapshots", d.Name())); err != nil {
				return err
			}
		}
	}
	caches, _ := os.ReadDir(filepath.Join(s.Dir, "cache"))
	for _, c := range caches {
		info, err := c.Info()
		if err == nil && (len(all) == 0 || info.ModTime().Before(oldest)) {
			_ = os.Remove(filepath.Join(s.Dir, "cache", c.Name()))
		}
	}
	return os.RemoveAll(filepath.Join(s.Dir, "work"))
}

// Touch marks a cache file as used now, so Prune keeps it.
func Touch(path string) {
	now := time.Now()
	_ = os.Chtimes(path, now, now)
}
