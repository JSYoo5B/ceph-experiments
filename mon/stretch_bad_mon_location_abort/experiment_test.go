package stretch_bad_mon_location_abort

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestUnknownMonLocation adds a monitor with an unknown datacenter to a stretch cluster.
func TestUnknownMonLocation(t *testing.T) {
	// Given a cluster in stretch mode with the datacenters tc-dc1 and tc-dc2, and tc-dc3 for
	// the tiebreaker. A monitor in one of them can be added. The new monitors have addresses
	// that nothing uses and never start.
	lab := harness.Start(t)
	enableStretchMode(lab)
	requireSucceeded(t, run(lab, "ceph", "mon", "add", "tc-known", "192.0.2.1", "datacenter=tc-dc1"))
	waitElections(lab)
	requireSucceeded(t, run(lab, "ceph", "status"))
	requireAllRunning(t, readMonitors(lab))

	// When a monitor is added with a datacenter that CRUSH does not have.
	added := run(lab, "ceph", "mon", "add", "tc-unknown", "192.0.2.2", "datacenter=tc-nosuch")
	waitElections(lab)
	status := run(lab, "ceph", "status")

	// Then the monitors ignore the name and answer. The defect is reproduced if the leaders
	// abort one after the other, because they look it up. Without a quorum the cluster does
	// not answer. A crash can also leave the command that adds the monitor without an answer.
	mons := readMonitors(lab)
	requireNoOtherEnd(t, mons)
	requireNotRefused(t, added)
	switch aborted := countAborted(mons); {
	case aborted > 0 && !status.Answered:
		lab.Reproduced("monitors aborted on the unknown datacenter and the cluster does not answer")
	case aborted == 0 && added == succeeded && status == succeeded:
		lab.NotReproduced()
	default:
		t.Fatalf("%d monitors aborted, the command has the result %+v and the status %+v", aborted, added, status)
	}
}
