package health_mute_bad_ttl_abort

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestHealthMuteBadTTL mutes a health alert for a duration in an unknown unit.
func TestHealthMuteBadTTL(t *testing.T) {
	// Given three monitors in quorum, which accept a mute for one hour. It is sticky, because
	// no OSD is down.
	lab := harness.Start(t)
	leader := requireQuorum(lab, 3)
	requireAccepted(t, healthMute(lab, "OSD_DOWN", "1h", "--sticky"))
	requireMuted(lab, "OSD_DOWN")

	// When the same mute has the unknown unit "zz".
	reply := healthMute(lab, "OSD_DOWN", "1zz", "--sticky")

	// Then the leader refuses the command. The defect is reproduced if it aborts on the
	// exception of the duration parser instead. The command then gets no answer, because the
	// client also sends it to the next leader, which can abort too.
	mons := readMonitors(lab)
	requireNoOtherEnd(t, mons)
	switch {
	case mons[leader].abortedOnDuration() && !reply.Answered:
		lab.Reproduced("the leading monitor aborted on an uncaught std::invalid_argument and the mute got no answer")
	case allInQuorumOfThree(mons) && reply.refusedFor("invalid duration: 1zz"):
		lab.NotReproduced()
	default:
		t.Fatalf("neither an abort of the leader mon.%s without an answer nor a refusal by a quorum of three: %+v, monitors %+v", leader, reply, mons)
	}
}
