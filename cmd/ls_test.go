package cmd

import (
	"os"
	"testing"

	"github.com/fairy-pitta/portree/internal/state"
)

func TestOrphanLsEntryReportsLiveProcess(t *testing.T) {
	st := &state.State{Services: map[string]map[string]*state.ServiceState{}, PortAssignments: map[string]int{}}
	// Our own PID is guaranteed to be alive.
	state.SetServiceState(st, "feature/gone", "web", &state.ServiceState{Port: 3150, PID: os.Getpid(), Status: state.StatusRunning})

	got := orphanLsEntry(st, "feature/gone", "web")
	if got.Status != state.StatusRunning || got.Port != 3150 || got.PID != os.Getpid() {
		t.Errorf("orphanLsEntry() = %+v, want running on 3150 with our pid", got)
	}

	idle := orphanLsEntry(st, "feature/gone", "api")
	if idle.Status != state.StatusStopped || idle.PID != 0 {
		t.Errorf("orphanLsEntry() for unknown service = %+v, want stopped", idle)
	}
}
