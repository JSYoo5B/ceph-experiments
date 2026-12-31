package auth_caps_as_string_aborts_mon

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestAuthCapsAsString sends an "auth add" command with its caps in one string instead of a
// list.
func TestAuthCapsAsString(t *testing.T) {
	// Given three monitors in quorum, which create an entity if the caps are a list.
	lab := harness.Start(t)
	requireQuorum(lab, 3)
	requireAccepted(t, authAdd(lab, "client.list", `["mon", "allow r"]`))
	requireCaps(lab, "client.list", "mon", "allow r")

	// When the same command has the caps as one string.
	reply := authAdd(lab, "client.string", `"mon 'allow r'"`)

	// Then the monitor refuses the command. The defect is reproduced if it aborts on the type
	// of the caps instead. The command then gets no answer, because the client also sends it
	// to the next monitor.
	mons := readMonitors(lab)
	requireNoOtherEnd(t, mons)
	switch {
	case count(mons, monitor.abortedOnType) > 0 && !reply.Answered:
		lab.Reproduced("a monitor aborted on an uncaught ceph::common::bad_cmd_get and the command got no answer")
	case count(mons, monitor.inQuorumOfThree) == 3 && reply.refusedForCaps():
		lab.NotReproduced()
	default:
		t.Fatalf("neither an abort without an answer nor a refusal by a quorum of three: %+v, monitors %+v", reply, mons)
	}
}
