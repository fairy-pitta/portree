package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/fairy-pitta/portree/internal/git"
	"github.com/fairy-pitta/portree/internal/logging"
	"github.com/fairy-pitta/portree/internal/port"
	"github.com/fairy-pitta/portree/internal/process"
	"github.com/fairy-pitta/portree/internal/state"
	"github.com/spf13/cobra"
)

var (
	downAll     bool
	downService string
	downPrune   bool
)

var downCmd = &cobra.Command{
	Use:   "down",
	Short: "Stop dev servers for the current worktree",
	Long:  "Stops all running services (or a specific one) for the current worktree, or all worktrees with --all.",
	RunE: func(cmd *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("getting current directory: %w", err)
		}

		stateDir := filepath.Join(stateRoot, ".portree")
		store, err := state.NewFileStore(stateDir)
		if err != nil {
			return fmt.Errorf("creating state store: %w", err)
		}

		// Handle --prune: remove orphaned state entries.
		if downPrune {
			return pruneOrphanedState(store, cwd)
		}

		if downService != "" {
			if _, ok := cfg.Services[downService]; !ok {
				return unknownServiceError(cfg, downService)
			}
		}

		registry := port.NewRegistry(store, cfg)
		mgr := process.NewManager(cfg, store, registry)

		var trees []git.Worktree
		if downAll {
			trees, err = git.ListWorktrees(cwd)
			if err != nil {
				return fmt.Errorf("listing worktrees: %w", err)
			}
		} else {
			tree, err := git.CurrentWorktree(cwd)
			if err != nil {
				return fmt.Errorf("detecting worktree: %w", err)
			}
			trees = []git.Worktree{*tree}
		}

		totalStopped := 0
		if downAll {
			// Services of removed worktrees are not in `trees`, but "--all"
			// should still stop them rather than leave them holding ports.
			totalStopped += stopOrphanedServices(store, activeBranchSet(trees))
		}
		for _, tree := range trees {
			if tree.IsBare {
				continue
			}
			results := mgr.StopServices(&tree, downService)
			for _, r := range results {
				switch {
				case r.Err != nil:
					logging.Error("stopping %s/%s: %v", r.Branch, r.Service, r.Err)
				case r.WasRunning:
					logging.Info("Stopping %s for %s ...", r.Service, r.Branch)
					totalStopped++
				}
			}
		}

		// Saying "stopped" for services that were already idle makes the output
		// useless for telling whether anything was actually running.
		if totalStopped == 0 {
			if downAll {
				logging.Info("No running services to stop.")
			} else {
				logging.Info("No running services to stop for %s.", trees[0].Branch)
			}
			return nil
		}

		noun := "services"
		if totalStopped == 1 {
			noun = "service"
		}
		if downAll {
			logging.Info("✓ %d %s stopped", totalStopped, noun)
		} else {
			logging.Info("✓ %d %s stopped for %s", totalStopped, noun, trees[0].Branch)
		}

		return nil
	},
}

// pruneOrphanedState removes state entries for branches whose worktrees no longer exist.
func pruneOrphanedState(store *state.FileStore, cwd string) error {
	trees, err := git.ListWorktrees(cwd)
	if err != nil {
		return fmt.Errorf("listing worktrees: %w", err)
	}

	activeBranches := activeBranchSet(trees)

	// Stop anything still running for removed worktrees first: pruning drops
	// the only record of their PIDs.
	stopOrphanedServices(store, activeBranches)

	var pruned []string
	if err := store.WithLock(func() error {
		st, e := store.Load()
		if e != nil {
			return e
		}

		for _, branch := range state.OrphanedBranches(st, activeBranches) {
			pruned = append(pruned, branch)
			delete(st.Services, branch)
		}

		// Clean up port assignments for pruned branches.
		for key := range st.PortAssignments {
			branch, _ := state.ParsePortKey(key)
			if !activeBranches[branch] {
				delete(st.PortAssignments, key)
			}
		}

		return store.Save(st)
	}); err != nil {
		return fmt.Errorf("pruning state: %w", err)
	}

	if len(pruned) > 0 {
		logging.Info("Pruned %d orphaned branch(es): %s", len(pruned), strings.Join(pruned, ", "))
	} else {
		logging.Info("No orphaned state entries found.")
	}

	return nil
}

// activeBranchSet returns the branches of the given non-bare worktrees.
func activeBranchSet(trees []git.Worktree) map[string]bool {
	active := make(map[string]bool, len(trees))
	for _, t := range trees {
		if !t.IsBare {
			active[t.Branch] = true
		}
	}
	return active
}

// stopOrphanedServices stops services still running for removed worktrees,
// logs each one, and returns how many were stopped.
func stopOrphanedServices(store *state.FileStore, active map[string]bool) int {
	stopped := 0
	for _, r := range process.StopOrphanedServices(store, active) {
		if r.Err != nil {
			logging.Error("stopping %s/%s (worktree removed, pid %d): %v", r.Branch, r.Service, r.PID, r.Err)
			continue
		}
		logging.Info("Stopping %s for %s (worktree removed, pid %d) ...", r.Service, r.Branch, r.PID)
		stopped++
	}
	return stopped
}

func init() {
	downCmd.Flags().BoolVar(&downAll, "all", false, "Stop services for all worktrees")
	downCmd.Flags().StringVar(&downService, "service", "", "Stop only a specific service")
	downCmd.Flags().BoolVar(&downPrune, "prune", false, "Remove state entries for deleted worktrees")
	rootCmd.AddCommand(downCmd)
}
