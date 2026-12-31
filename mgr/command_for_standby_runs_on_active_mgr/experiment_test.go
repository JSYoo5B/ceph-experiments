package command_for_standby_runs_on_active_mgr

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestCommand sends a command to a standby manager by its name.
func TestCommand(t *testing.T) {
	// Given an active manager and a standby. As the control, the active one answers a command
	// that names it.
	lab := harness.Start(t)
	startStandby(lab)
	active := waitStandby(lab)
	if got := ask(lab, active); !got.from(active) {
		t.Fatalf("control not established: mgr.%s did not answer its command: %+v", active, got)
	}

	// When a client with a session names the standby.
	got := ask(lab, standby)
	requireSameRoles(lab, active)

	// Then the command waits, because a standby takes no commands from clients. The defect is
	// reproduced if the active manager runs it and answers for the standby.
	switch {
	case got.from(active):
		lab.Reproduced("the active manager answered a command for the standby")
	case !got.Answered:
		lab.NotReproduced()
	default:
		t.Fatalf("neither the active manager answered nor did the command wait: %+v", got)
	}
}
