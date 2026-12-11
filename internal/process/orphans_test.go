package process

import (
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/fairy-pitta/portree/internal/state"
)

// startDetachedSleep starts a long-running process in its own process group,
// like portree does for services, so StopPID's group kill cannot hit the test.
func startDetachedSleep(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("sleep", "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting sleep: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	return cmd
}

func waitExited(cmd *exec.Cmd, timeout time.Duration) bool {
	done := make(chan struct{})
	go func() {
		_, _ = cmd.Process.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

func TestStopOrphanedServicesStopsOnlyRemovedWorktrees(t *testing.T) {
	store, err := state.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	orphan := startDetachedSleep(t)
	live := startDetachedSleep(t)

	if err := store.WithLock(func() error {
		st, e := store.Load()
		if e != nil {
			return e
		}
		state.SetServiceState(st, "feature/gone", "web", &state.ServiceState{Port: 3150, PID: orphan.Process.Pid, Status: state.StatusRunning})
		state.SetServiceState(st, "main", "web", &state.ServiceState{Port: 3100, PID: live.Process.Pid, Status: state.StatusRunning})
		return store.Save(st)
	}); err != nil {
		t.Fatal(err)
	}

	results := StopOrphanedServices(store, map[string]bool{"main": true})

	if len(results) != 1 || results[0].Branch != "feature/gone" || results[0].Service != "web" || results[0].Err != nil {
		t.Fatalf("results = %+v, want one successful stop of feature/gone/web", results)
	}
	if !waitExited(orphan, 5*time.Second) {
		t.Error("orphaned process is still running")
	}
	if !IsProcessRunning(live.Process.Pid) {
		t.Error("process of an active worktree was stopped")
	}

	st, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if ss := state.GetServiceState(st, "feature/gone", "web"); ss == nil || ss.Status != state.StatusStopped || ss.Port != 3150 {
		t.Errorf("orphan state = %+v, want stopped on port 3150", ss)
	}
	if ss := state.GetServiceState(st, "main", "web"); ss == nil || ss.Status != state.StatusRunning {
		t.Errorf("active state = %+v, want running", ss)
	}
}

func TestStopOrphanedServicesWithEmptyActiveSetStopsNothing(t *testing.T) {
	store, err := state.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proc := startDetachedSleep(t)
	if err := store.WithLock(func() error {
		st, e := store.Load()
		if e != nil {
			return e
		}
		state.SetServiceState(st, "main", "web", &state.ServiceState{Port: 3100, PID: proc.Process.Pid, Status: state.StatusRunning})
		return store.Save(st)
	}); err != nil {
		t.Fatal(err)
	}

	if got := StopOrphanedServices(store, map[string]bool{}); len(got) != 0 {
		t.Fatalf("results = %+v, want none (unknown worktree list must not stop anything)", got)
	}
	if !IsProcessRunning(proc.Process.Pid) {
		t.Error("process was stopped despite an empty active set")
	}
}
