// Package hostlock provides exclusive locks shared by every marina process on
// the Mac, built on flock(2).
//
// The kernel releases a flock when the process holding it exits, crashed or
// not, so a killed `marina cluster create` never leaves a stale lock behind.
// The lock file itself stays on disk; its presence means nothing.
//
// flock locks belong to an open file description, not to a process: two
// Acquire calls on the same path from one process conflict like two processes
// would. In-process callers therefore need no extra mutex.
package hostlock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// pollInterval is how often Acquire retries a busy lock.
const pollInterval = 100 * time.Millisecond

// Lock is a held exclusive lock. Release it exactly once.
type Lock struct {
	f    *os.File
	path string
}

// TryAcquire takes the lock at path without waiting. ok is false when another
// holder has it. owner is written into the file once the lock is held, so a
// busy caller can say who holds it (see Owner).
func TryAcquire(path, owner string) (l *Lock, ok bool, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, false, fmt.Errorf("creating lock dir: %w", err)
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, false, fmt.Errorf("opening lock %s: %w", path, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("locking %s: %w", path, err)
	}
	// Best-effort: the owner text is informational only.
	if err := f.Truncate(0); err == nil {
		_, _ = f.WriteAt([]byte(fmt.Sprintf("pid %d: %s\n", os.Getpid(), owner)), 0)
	}
	return &Lock{f: f, path: path}, true, nil
}

// Acquire takes the lock at path, waiting until it is free or ctx is done.
func Acquire(ctx context.Context, path, owner string) (*Lock, error) {
	for {
		l, ok, err := TryAcquire(path, owner)
		if err != nil || ok {
			return l, err
		}
		select {
		case <-ctx.Done():
			holder := Owner(path)
			if holder == "" {
				holder = "another marina command"
			}
			return nil, fmt.Errorf("waiting for lock %s (held by %s): %w", path, holder, ctx.Err())
		case <-time.After(pollInterval):
		}
	}
}

// Owner returns the owner text last written into the lock file at path, or ""
// when there is none. It reads the file without locking, so on a free lock it
// returns the previous holder.
func Owner(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Release drops the lock. Safe on a nil Lock.
func (l *Lock) Release() {
	if l == nil || l.f == nil {
		return
	}
	_ = syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
	_ = l.f.Close()
	l.f = nil
}

// Set is a group of held locks released together.
type Set []*Lock

// Release drops every lock in the set.
func (s *Set) Release() {
	for _, l := range *s {
		l.Release()
	}
	*s = nil
}
