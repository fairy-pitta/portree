package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"text/tabwriter"

	"github.com/fairy-pitta/portree/internal/config"
	"github.com/fairy-pitta/portree/internal/git"
	"github.com/fairy-pitta/portree/internal/logging"
	"github.com/fairy-pitta/portree/internal/process"
	"github.com/fairy-pitta/portree/internal/state"
	"github.com/spf13/cobra"
)

type lsEntry struct {
	Worktree string `json:"worktree"`
	Service  string `json:"service"`
	Port     int    `json:"port"`
	Status   string `json:"status"`
	PID      int    `json:"pid"`
	// URL is the proxy URL for this service. It is always populated, since it
	// follows from the config alone; ProxyRunning reports whether anything is
	// currently listening on it.
	URL          string `json:"url,omitempty"`
	DirectURL    string `json:"direct_url,omitempty"`
	ProxyRunning bool   `json:"proxy_running"`
}

var lsCmd = &cobra.Command{
	Use:   "ls",
	Short: "List all worktrees and their services",
	Long: `List all git worktrees and the status of each configured service.

Displays a table with worktree branch, service name, allocated port,
running status, and PID for each service.

Use --json to output the result as a JSON array for scripting and automation.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("getting current directory: %w", err)
		}

		trees, err := git.ListWorktrees(cwd)
		if err != nil {
			return fmt.Errorf("listing worktrees: %w", err)
		}

		// Load state for runtime info.
		stateDir := filepath.Join(stateRoot, ".portree")
		store, err := state.NewFileStore(stateDir)
		if err != nil {
			return fmt.Errorf("creating state store: %w", err)
		}

		var st *state.State
		if err := store.WithLock(func() error {
			var e error
			st, e = store.Load()
			return e
		}); err != nil {
			logging.Warn("failed to load state: %v", err)
		}
		if st == nil {
			st = &state.State{
				Services:        map[string]map[string]*state.ServiceState{},
				PortAssignments: map[string]int{},
			}
		}

		// Sort service names for consistent output.
		serviceNames := make([]string, 0, len(cfg.Services))
		for name := range cfg.Services {
			serviceNames = append(serviceNames, name)
		}
		sort.Strings(serviceNames)

		entries := buildLsEntries(trees, serviceNames, st, cfg, &st.Proxy)

		// Detect orphaned branches: in state but not in worktree list.
		activeBranches := make(map[string]bool, len(trees))
		for _, t := range trees {
			if !t.IsBare {
				activeBranches[t.Branch] = true
			}
		}
		orphanBranches := state.OrphanedBranches(st, activeBranches)
		sort.Strings(orphanBranches)
		for _, branch := range orphanBranches {
			for _, svcName := range serviceNames {
				entries = append(entries, orphanLsEntry(st, branch, svcName))
			}
		}

		jsonFlag, _ := cmd.Flags().GetBool("json")
		if jsonFlag {
			return json.NewEncoder(os.Stdout).Encode(entries)
		}

		return printLsTable(os.Stdout, entries)
	},
}

func buildLsEntries(trees []git.Worktree, serviceNames []string, st *state.State, c *config.Config, proxy *state.ProxyState) []lsEntry {
	// Determine proxy scheme and whether the proxy is actually serving. A PID
	// left behind by a crashed proxy must not read as running.
	proxyRunning := proxy != nil && proxy.Status == state.StatusRunning &&
		proxy.PID > 0 && process.IsProcessRunning(proxy.PID)
	scheme := "http"
	if proxy != nil && proxy.HTTPS {
		scheme = "https"
	}

	entries := make([]lsEntry, 0)
	for _, tree := range trees {
		if tree.IsBare {
			continue
		}
		branch := tree.Branch
		if branch == "" {
			branch = "(detached)"
		}

		slug := tree.Slug()

		for _, svcName := range serviceNames {
			e := lsEntry{
				Worktree: branch,
				Service:  svcName,
				Status:   state.StatusStopped,
			}

			ss := state.GetServiceState(st, tree.Branch, svcName)
			if ss != nil {
				e.Port = ss.Port
				switch {
				case ss.PID > 0 && process.IsProcessRunning(ss.PID):
					e.Status = state.StatusRunning
					e.PID = ss.PID
				case ss.Status == state.StatusRunning && ss.PID > 0:
					e.Status = state.StatusStopped // stale
				default:
					e.Status = ss.Status
				}
			}

			// Build URLs. The proxy URL is derivable from the config, so emit it
			// whether or not the proxy is up and let ProxyRunning carry that fact.
			e.ProxyRunning = proxyRunning
			if c != nil {
				if svc, ok := c.Services[svcName]; ok {
					e.URL = fmt.Sprintf("%s://%s.localhost:%d", scheme, slug, svc.ProxyPort)
				}
			}
			if e.Port > 0 {
				e.DirectURL = fmt.Sprintf("http://localhost:%d", e.Port)
			}

			entries = append(entries, e)
		}
	}
	return entries
}

func printLsTable(w io.Writer, entries []lsEntry) error {
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	_, _ = fmt.Fprintln(tw, "WORKTREE\tSERVICE\tPORT\tSTATUS\tPID\tURL")

	for _, e := range entries {
		portStr := "—"
		pidStr := "—"
		if e.Port > 0 {
			portStr = fmt.Sprintf("%d", e.Port)
		}
		if e.PID > 0 {
			pidStr = fmt.Sprintf("%d", e.PID)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", e.Worktree, e.Service, portStr, e.Status, pidStr, tableURL(e))
	}

	return tw.Flush()
}

// tableURL is the address to reach a service at right now: the proxy URL when
// the proxy is up, otherwise the direct localhost URL. Stopped services show
// "—" so the column never suggests a URL that would not respond.
func tableURL(e lsEntry) string {
	if e.Status != state.StatusRunning {
		return "—"
	}
	if e.ProxyRunning && e.URL != "" {
		return e.URL
	}
	if e.DirectURL != "" {
		return e.DirectURL
	}
	return "—"
}

func init() {
	lsCmd.Flags().Bool("json", false, "Output in JSON format")
	rootCmd.AddCommand(lsCmd)
}

// orphanLsEntry reports a service of a removed worktree. A server started
// before `git worktree remove` keeps running, so its real status must show
// instead of a blanket "stopped" that hides the leaked process.
func orphanLsEntry(st *state.State, branch, svcName string) lsEntry {
	e := lsEntry{
		Worktree: branch + " (orphaned)",
		Service:  svcName,
		Status:   state.StatusStopped,
	}
	if ss := state.GetServiceState(st, branch, svcName); ss != nil &&
		ss.Status == state.StatusRunning && ss.PID > 0 && process.IsProcessRunning(ss.PID) {
		e.Status = state.StatusRunning
		e.Port = ss.Port
		e.PID = ss.PID
		e.DirectURL = fmt.Sprintf("http://localhost:%d", ss.Port)
	}
	return e
}
