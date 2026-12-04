package hostlock

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTryAcquireConflictsWithinOneProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "a.lock")

	l1, ok, err := TryAcquire(path, "first")
	if err != nil || !ok {
		t.Fatalf("first TryAcquire: ok=%v err=%v", ok, err)
	}
	if got := Owner(path); !strings.Contains(got, "first") {
		t.Errorf("Owner = %q, want it to name the holder", got)
	}

	if _, ok, err := TryAcquire(path, "second"); err != nil || ok {
		t.Fatalf("second TryAcquire while held: ok=%v err=%v, want busy", ok, err)
	}

	l1.Release()
	l2, ok, err := TryAcquire(path, "second")
	if err != nil || !ok {
		t.Fatalf("TryAcquire after release: ok=%v err=%v", ok, err)
	}
	l2.Release()
	l2.Release() // double release is harmless
}

func TestAcquireWaitsThenTimesOut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "b.lock")
	held, ok, _ := TryAcquire(path, "holder")
	if !ok {
		t.Fatal("setup: could not take the lock")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	if _, err := Acquire(ctx, path, "waiter"); err == nil || !strings.Contains(err.Error(), "holder") {
		t.Fatalf("Acquire on a held lock: err=%v, want a timeout naming the holder", err)
	}

	go func() {
		time.Sleep(150 * time.Millisecond)
		held.Release()
	}()
	l, err := Acquire(context.Background(), path, "waiter")
	if err != nil {
		t.Fatalf("Acquire after release: %v", err)
	}
	l.Release()
}
