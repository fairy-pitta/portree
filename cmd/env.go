package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/fairy-pitta/portree/internal/git"
	"github.com/fairy-pitta/portree/internal/port"
	"github.com/fairy-pitta/portree/internal/process"
	"github.com/fairy-pitta/portree/internal/state"
	"github.com/spf13/cobra"
)

var (
	envService string
	envJSON    bool
)

var envCmd = &cobra.Command{
	Use:   "env",
	Short: "Print the environment portree injects for the current worktree",
	Long: `Print the variables portree injects into a service of the current worktree:
PORT, PT_BRANCH, PT_BRANCH_SLUG, PT_SERVICE, PT_<SVC>_PORT, PT_<SVC>_URL and the
[env] values from .portree.toml (with ${VAR} interpolation).

Use it to run one-off commands (tests, migrations, scripts) against the same
ports and URLs the dev servers use:

  eval "$(portree env)"
  portree env --service backend --json

By default the default_service (or the first service alphabetically) is used.
Ports are assigned exactly as "portree up" would assign them.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("getting current directory: %w", err)
		}
		tree, err := git.CurrentWorktree(cwd)
		if err != nil {
			return fmt.Errorf("detecting worktree: %w", err)
		}
		if tree.IsBare {
			return fmt.Errorf("cannot compute the environment for a bare worktree")
		}

		svcName := envService
		if svcName == "" {
			svcName = cfg.DefaultServiceName()
		}
		if _, ok := cfg.Services[svcName]; !ok {
			return unknownServiceError(cfg, svcName)
		}

		store, err := state.NewFileStore(filepath.Join(stateRoot, ".portree"))
		if err != nil {
			return fmt.Errorf("creating state store: %w", err)
		}
		mgr := process.NewManager(cfg, store, port.NewRegistry(store, cfg))
		env, err := mgr.ServiceEnv(tree, svcName)
		if err != nil {
			return err
		}

		out := cmd.OutOrStdout()
		if envJSON {
			enc := json.NewEncoder(out)
			enc.SetIndent("", "  ")
			return enc.Encode(env)
		}
		return writeShellExports(out, env)
	},
}

// writeShellExports writes `export KEY='value'` lines sorted by key, quoted so
// that `eval "$(portree env)"` is safe for any value.
func writeShellExports(w io.Writer, env map[string]string) error {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if _, err := fmt.Fprintf(w, "export %s=%s\n", k, shellQuote(env[k])); err != nil {
			return err
		}
	}
	return nil
}

// shellQuote single-quotes s for POSIX shells.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func init() {
	envCmd.Flags().StringVarP(&envService, "service", "s", "", "Service whose environment to print (default: default_service)")
	envCmd.Flags().BoolVar(&envJSON, "json", false, "Output a JSON object instead of shell exports")
	rootCmd.AddCommand(envCmd)
}
