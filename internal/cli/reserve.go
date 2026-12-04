package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/bcollard/marina/internal/config"
	"github.com/bcollard/marina/internal/fleet"
	"github.com/bcollard/marina/internal/guest"
	"github.com/bcollard/marina/internal/hostlock"
	"github.com/bcollard/marina/internal/kind"
)

// Cluster creation reserves its name and num with host locks, so several
// `marina cluster create` (or `fleet create`) commands can run at the same
// time against one VM.
//
// A num is free when no live control-plane container publishes port 70<num>
// AND no other marina command holds its lock. The live check runs again once
// the lock is held: a command that held the num a moment ago may have finished,
// and its container is then the evidence. Locks are held until the create
// finishes, by which time the container exists.

// otherCommandOwner stands in for a num another marina command is creating.
const otherCommandOwner = "<another marina command>"

func clusterLockDir(cfg *config.Config) string {
	return filepath.Join(MarinaHome(), "locks", cfg.VM.Name)
}

func nameLockPath(cfg *config.Config, name string) string {
	return filepath.Join(clusterLockDir(cfg), "cluster-"+name+".lock")
}

func numLockPath(cfg *config.Config, num int) string {
	return filepath.Join(clusterLockDir(cfg), fmt.Sprintf("num-%d.lock", num))
}

// lockClusterName takes the lock on a cluster name, failing when another
// marina command is creating a cluster with that name.
func lockClusterName(cfg *config.Config, name string) (*hostlock.Lock, error) {
	path := nameLockPath(cfg, name)
	l, ok, err := hostlock.TryAcquire(path, "creating cluster "+name)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("cluster %q is already being created by another marina command (%s)", name, hostlock.Owner(path))
	}
	return l, nil
}

// reserveClusterNum reserves the name and the lowest free num for one cluster.
// The caller releases the returned locks once the cluster is created (or failed).
func reserveClusterNum(ctx context.Context, g *guest.Client, cfg *config.Config, name string) (int, hostlock.Set, error) {
	var held hostlock.Set
	nameLock, err := lockClusterName(cfg, name)
	if err != nil {
		return 0, nil, err
	}
	held = append(held, nameLock)

	used, err := kind.DetectUsedNums(ctx, g)
	if err != nil {
		held.Release()
		return 0, nil, fmt.Errorf("detecting used cluster nums: %w", err)
	}
	for n := 1; n <= 99; n++ {
		if _, taken := used[n]; taken {
			continue
		}
		l, ok, err := hostlock.TryAcquire(numLockPath(cfg, n), "creating cluster "+name)
		if err != nil {
			held.Release()
			return 0, nil, err
		}
		if !ok {
			continue // another command is creating a cluster on n
		}
		// Re-check now that n is ours: the previous holder may have finished.
		if used, err = kind.DetectUsedNums(ctx, g); err != nil {
			l.Release()
			held.Release()
			return 0, nil, fmt.Errorf("detecting used cluster nums: %w", err)
		}
		if _, taken := used[n]; taken {
			l.Release()
			continue
		}
		return n, append(held, l), nil
	}
	held.Release()
	return 0, nil, fmt.Errorf("no free cluster num available (all 1-99 are in use or being created)")
}

// reserveFleetPlan resolves the fleet against live clusters and reserves the
// name and num of every cluster it will create. Nums held by other marina
// commands are treated as taken, and the plan is resolved again.
func reserveFleetPlan(ctx context.Context, g *guest.Client, cfg *config.Config, cs *fleet.Fleet) (*fleet.Plan, hostlock.Set, error) {
	busy := map[int]string{}
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		existing, err := kind.DetectUsedNums(ctx, g)
		if err != nil {
			return nil, nil, fmt.Errorf("detecting existing clusters: %w", err)
		}
		withBusy := make(map[int]string, len(existing)+len(busy))
		for n, owner := range busy {
			withBusy[n] = owner
		}
		for n, name := range existing {
			withBusy[n] = name
		}
		plan, err := cs.Resolve(withBusy)
		if err != nil {
			return nil, nil, err
		}

		var held hostlock.Set
		retry := false
		for _, pc := range plan.ToCreate() {
			nameLock, err := lockClusterName(cfg, pc.Name)
			if err != nil {
				held.Release()
				return nil, nil, err
			}
			held = append(held, nameLock)
			l, ok, err := hostlock.TryAcquire(numLockPath(cfg, pc.Num), "creating cluster "+pc.Name)
			if err != nil {
				held.Release()
				return nil, nil, err
			}
			if !ok {
				busy[pc.Num] = otherCommandOwner
				retry = true
				break
			}
			held = append(held, l)
		}
		if retry {
			held.Release()
			continue
		}

		// Every planned num is locked; make sure none became a live cluster
		// between the detection above and the locks.
		live, err := kind.DetectUsedNums(ctx, g)
		if err != nil {
			held.Release()
			return nil, nil, fmt.Errorf("detecting existing clusters: %w", err)
		}
		for _, pc := range plan.ToCreate() {
			if owner, taken := live[pc.Num]; taken && owner != pc.Name {
				retry = true
			}
		}
		if retry {
			held.Release()
			continue
		}
		return plan, held, nil
	}
	return nil, nil, fmt.Errorf("could not reserve cluster nums: other marina commands kept taking them")
}
