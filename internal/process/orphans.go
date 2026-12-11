package process

import (
	"sort"

	"github.com/fairy-pitta/portree/internal/logging"
	"github.com/fairy-pitta/portree/internal/state"
)

// StopOrphanedServices stops services that are still running for branches
// whose worktree no longer exists (e.g. `git worktree remove` while `portree up`
// was running).
//
// It must run before orphaned state is pruned: the state file is the only
// record of those PIDs, so pruning first leaks the process, which then keeps
// holding its port with nothing in portree able to stop it.
//
// activeBranches must come from a successful `git worktree list`; an empty set
// is treated as "unknown" and nothing is stopped.
func StopOrphanedServices(store *state.FileStore, activeBranches map[string]bool) []ServiceResult {
	if len(activeBranches) == 0 {
		return nil
	}

	var targets []ServiceResult
	if err := store.WithLock(func() error {
		st, e := store.Load()
		if e != nil {
			return e
		}
		for branch, services := range st.Services {
			if activeBranches[branch] {
				continue
			}
			for svc, ss := range services {
				if ss != nil && ss.Status == state.StatusRunning && ss.PID > 0 && IsProcessRunning(ss.PID) {
					targets = append(targets, ServiceResult{Branch: branch, Service: svc, Port: ss.Port, PID: ss.PID})
				}
			}
		}
		return nil
	}); err != nil {
		logging.Warn("failed to read state for orphaned services: %v", err)
		return nil
	}
	if len(targets) == 0 {
		return nil
	}
	sort.Slice(targets, func(i, j int) bool {
		if targets[i].Branch != targets[j].Branch {
			return targets[i].Branch < targets[j].Branch
		}
		return targets[i].Service < targets[j].Service
	})

	// Stop outside the lock: StopPID can take a few seconds per process.
	for i := range targets {
		targets[i].WasRunning = true
		targets[i].Err = StopPID(targets[i].PID)
	}

	if err := store.WithLock(func() error {
		st, e := store.Load()
		if e != nil {
			return e
		}
		for _, t := range targets {
			if t.Err == nil {
				state.SetServiceState(st, t.Branch, t.Service, state.StoppedServiceState(t.Port))
			}
		}
		return store.Save(st)
	}); err != nil {
		logging.Warn("failed to update state after stopping orphaned services: %v", err)
	}
	return targets
}
