package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/bcollard/marina/internal/hostlock"
)

// lockKubeconfig serializes marina's read-modify-write of ~/.kube/config across
// every marina process. The lock is per user, not per VM: two VMs share the file.
// kubectl does not take this lock; its own writes are short and rare during a
// create, and the atomic rename below keeps a reader from seeing half a file.
func lockKubeconfig() (*hostlock.Lock, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return hostlock.Acquire(ctx, filepath.Join(MarinaHome(), "locks", "kubeconfig.lock"), "updating ~/.kube/config")
}

// defaultKubeconfigPath returns ~/.kube/config, following a symlink so the
// atomic rename replaces the target file rather than the link.
func defaultKubeconfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding home directory: %w", err)
	}
	p := filepath.Join(home, ".kube", "config")
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved, nil
	}
	return p, nil
}

// writeFileAtomic writes data to a temporary file in path's directory and
// renames it over path, so no reader ever sees a partial file.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
